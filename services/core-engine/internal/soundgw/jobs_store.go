package soundgw

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// 任务内部的阶段。每次对外调用之前，先把「正要调用」落库。
const (
	pReserve    = "reserve"    // 正在冻结，可以重复调用（同一订单幂等）
	pFrozen     = "frozen"     // 已冻结，排队等名额，还没调用过供应商
	pGenerating = "generating" // 生成请求已经或正要发出：重启后按不确定处理
	pGenerated  = "generated"  // 完整音轨已落盘，拆分请求还没发出
	pSplitting  = "splitting"  // 拆分请求已经或正要发出：重启后按不确定处理
	pSettle     = "settle"     // 等结算，可以重复调用
	pRefund     = "refund"     // 等退款，可以重复调用
	pDone       = "done"
)

type record struct {
	Job
	Order       Order
	Prompt      string
	Phase       string
	Fingerprint string
	Reservation string
	Outcome     Status
	Fail        *JobError
	Media       bool // 画面或待拆声音还在磁盘上
	SplitTries  int
	Review      bool
	CostE6      int64
	FinishedMs  int64
	Gone        bool // 声音已删除
}

func (r *record) view() Job {
	j := r.Job
	j.Tracks, j.Empty, j.Error = []JobTrack{}, nil, nil
	switch r.Phase {
	case pReserve, pFrozen:
		j.Status = Queued
	case pGenerating:
		j.Status = Generating
	case pGenerated, pSplitting:
		j.Status = Splitting
	case pSettle, pRefund:
		j.Status = Settling
	default:
		j.Status, j.Error = r.Outcome, r.Fail
		if r.Outcome != Failed {
			j.Tracks, j.Empty = r.Tracks, r.Empty
		}
	}
	return j
}

type jobStore struct {
	db   *sql.DB
	aead cipher.AEAD
	dir  string
}

func openStore(dir string, key []byte) (*jobStore, error) {
	if len(key) != 32 {
		return nil, errors.New("声音设计任务库需要 32 字节的密钥")
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	s := &jobStore{aead: aead, dir: filepath.Join(dir, "sound-audio")}
	if err = os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	if s.db, err = sql.Open("sqlite", filepath.Join(dir, "sound.sqlite")); err != nil {
		return nil, err
	}
	s.db.SetMaxOpenConns(1)
	_, err = s.db.Exec(`PRAGMA secure_delete=ON; PRAGMA synchronous=FULL; PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS jobs(seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT UNIQUE NOT NULL, req TEXT UNIQUE NOT NULL,
  user TEXT NOT NULL, phase TEXT NOT NULL, finished INTEGER NOT NULL DEFAULT 0, audio INTEGER NOT NULL DEFAULT 0, failed INTEGER NOT NULL DEFAULT 0,
  review INTEGER NOT NULL DEFAULT 0, payload BLOB NOT NULL);
 CREATE INDEX IF NOT EXISTS jobs_phase ON jobs(phase);
 CREATE INDEX IF NOT EXISTS jobs_user ON jobs(user);
 CREATE TABLE IF NOT EXISTS stage_ms(stage TEXT NOT NULL, ms INTEGER NOT NULL)`)
	if err != nil {
		s.db.Close()
		return nil, err
	}
	return s, nil
}

func hash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		n := sha256.Sum256([]byte(p))
		h.Write(n[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *jobStore) seal(plain []byte, aad string) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return s.aead.Seal(nonce, nonce, plain, []byte(aad))
}
func (s *jobStore) unseal(b []byte, aad string) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(b) < n {
		return nil, errors.New("声音设计的数据损坏")
	}
	out, err := s.aead.Open(nil, b[:n], b[n:], []byte(aad))
	if err != nil {
		return nil, errors.New("声音设计的数据无法解密")
	}
	return out, nil
}

func (s *jobStore) insert(r *record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	res, err := s.db.Exec("INSERT INTO jobs(id,req,user,phase,payload) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING",
		r.ID, hash(r.Order.UserID, r.RequestID), hash(r.Order.UserID), r.Phase, s.seal(b, r.ID))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

// save 只在库里仍是 from 阶段时才写，防止两处同时推进同一个任务。
func (s *jobStore) save(r *record, from string) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	audio := 0
	if r.Phase == pDone && r.Outcome != Failed && !r.Gone {
		audio = 1
	}
	res, err := s.db.Exec("UPDATE jobs SET phase=?,finished=?,audio=?,failed=?,review=?,payload=? WHERE id=? AND phase=?",
		r.Phase, r.FinishedMs, audio, r.Phase == pDone && r.Outcome == Failed, r.Review, s.seal(b, r.ID), r.ID, from)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errStale
	}
	return nil
}

var errStale = errors.New("任务状态已经变化")

func (s *jobStore) one(where string, args ...any) (*record, error) {
	rows, err := s.many(where, args...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return rows[0], nil
}

func (s *jobStore) many(where string, args ...any) ([]*record, error) {
	rows, err := s.db.Query("SELECT id,phase,payload FROM jobs WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*record
	for rows.Next() {
		var id, phase string
		var sealed []byte
		if err = rows.Scan(&id, &phase, &sealed); err != nil {
			return nil, err
		}
		b, err := s.unseal(sealed, id)
		if err != nil {
			return nil, err
		}
		r := &record{}
		if json.Unmarshal(b, r) != nil || r.ID != id || r.Phase != phase {
			return nil, errors.New("声音设计的任务记录损坏")
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type rowRef struct{ id, user string }

func (s *jobStore) refs(where string, args ...any) ([]rowRef, error) {
	rows, err := s.db.Query("SELECT id,user FROM jobs WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rowRef
	for rows.Next() {
		var r rowRef
		if err = rows.Scan(&r.id, &r.user); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const mediaName = "media"

func (s *jobStore) file(id, name string) string { return filepath.Join(s.dir, id+"."+name) }

// writeFile：加密，先写临时文件并落盘，再改名。改名前崩溃留下的临时文件在启动时清掉。
func (s *jobStore) writeFile(id, name string, data []byte) error {
	tmp := s.file(id, name) + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(s.seal(data, id+"."+name))
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, s.file(id, name))
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
func (s *jobStore) readFile(id, name string) ([]byte, error) {
	b, err := os.ReadFile(s.file(id, name))
	if err != nil {
		return nil, err
	}
	return s.unseal(b, id+"."+name)
}
func (s *jobStore) removeFile(id, name string) error {
	err := os.Remove(s.file(id, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

var fileName = regexp.MustCompile(`^([A-Za-z0-9_-]{1,128})\.([a-z]+)$`)

// sweep 删掉没有任务需要的、至少存在了 age 的文件。
func (s *jobStore) sweep(age time.Duration) error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	cache := map[string]*record{}
	for _, e := range entries {
		if info, err := e.Info(); age > 0 && (err != nil || time.Since(info.ModTime()) < age) {
			continue
		}
		m := fileName.FindStringSubmatch(e.Name())
		if m != nil {
			r, ok := cache[m[1]]
			if !ok {
				if r, err = s.one("id=?", m[1]); err != nil && !errors.Is(err, ErrNotFound) {
					return err
				}
				cache[m[1]] = r
			}
			if r != nil && slices.Contains(r.files(), m[2]) {
				continue
			}
		}
		if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (r *record) files() []string {
	var out []string
	if r.Media {
		out = append(out, mediaName)
	}
	if !r.Gone {
		for _, t := range r.Tracks {
			out = append(out, string(t.Kind))
		}
	}
	return out
}

func (s *jobStore) addTiming(stage string, ms int64) {
	_, _ = s.db.Exec("INSERT INTO stage_ms VALUES(?,?)", stage, ms)
	_, _ = s.db.Exec("DELETE FROM stage_ms WHERE stage=? AND rowid NOT IN (SELECT rowid FROM stage_ms WHERE stage=? ORDER BY rowid DESC LIMIT 20)", stage, stage)
}

// timing 返回最近 20 次的中位数，没有历史时返回 0。
func (s *jobStore) timing(stage string) int64 {
	rows, err := s.db.Query("SELECT ms FROM stage_ms WHERE stage=? ORDER BY ms", stage)
	if err != nil {
		return 0
	}
	defer rows.Close()
	var all []int64
	for rows.Next() {
		var v int64
		if rows.Scan(&v) == nil {
			all = append(all, v)
		}
	}
	if len(all) == 0 {
		return 0
	}
	return all[len(all)/2]
}

func mediaDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func fingerprint(o Order, prompt string, media []byte) string {
	kinds := make([]string, len(o.Kinds))
	for i, k := range o.Kinds {
		kinds[i] = string(k)
	}
	d, _ := json.Marshal(o.DurationUs)
	return hash(string(d), string(o.Action), strings.Join(kinds, ","), prompt, mediaDigest(media))
}
