package soundgw

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var timeNow = time.Now

// KindPrice：Micros 为 nil 表示没填价，不开放；0 表示免费。
type KindPrice struct {
	Open   bool   `json:"open"`
	Micros *int64 `json:"micros"`
}

// Cost 只用来估算成本，单位元/分钟。
type CostPrice struct {
	GenerateYuanPerMin float64 `json:"generateYuanPerMin"`
	SplitYuanPerMin    float64 `json:"splitYuanPerMin"`
}

// Settings 是后台配置里不含密钥的部分。
type Settings struct {
	Mode        Mode               `json:"mode"`
	TesterIDs   []string           `json:"testerIds"`
	Model       string             `json:"model"`
	Bucket      string             `json:"bucket"`
	BaseMicros  *int64             `json:"baseMicros"`
	SplitMicros *int64             `json:"splitMicros"`
	SplitOpen   bool               `json:"splitOpen"`
	Kinds       map[Kind]KindPrice `json:"kinds"`
	Cost        CostPrice          `json:"cost"`
}

// secrets 只在服务端内存和加密后的库里，任何接口都不返回。
type secrets struct {
	APIKey    string `json:"apiKey"`
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
}

// ProviderConfig 交给生成服务使用，每次用时现取，换密钥立即生效。不能写进日志、报错或任何接口。
type ProviderConfig struct {
	Model, APIKey                string
	Bucket, AccessKey, SecretKey string
}

// String 防止被整个打印出来。
func (ProviderConfig) String() string   { return "ProviderConfig(已隐藏)" }
func (ProviderConfig) GoString() string { return "ProviderConfig(已隐藏)" }

// snapshot 是某一版完整配置，发布后不再改动。
type snapshot struct {
	Settings
	secrets
	rev     int64
	at      int64
	actor   string
	damaged bool // 主密钥变了，保存过的密钥解不开
}

func (s *snapshot) version() string { return strconv.FormatInt(s.rev, 10) }

type store struct {
	db     *sql.DB
	aead   cipher.AEAD
	jobKey []byte // 由主密钥派生，和配置用的不是同一把
}

const schema = `
CREATE TABLE IF NOT EXISTS settings(id INTEGER PRIMARY KEY CHECK(id=1), rev INTEGER NOT NULL, public TEXT NOT NULL, secret TEXT NOT NULL, actor TEXT NOT NULL, at_ms INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS settings_history(rev INTEGER PRIMARY KEY, mode_before TEXT NOT NULL, mode_after TEXT NOT NULL, public TEXT NOT NULL, keys_changed INTEGER NOT NULL, actor TEXT NOT NULL, at_ms INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS quotes(id TEXT PRIMARY KEY, user_id TEXT NOT NULL, team_id TEXT NOT NULL, action TEXT NOT NULL, kinds TEXT NOT NULL, duration_us INTEGER NOT NULL, lines TEXT NOT NULL, total INTEGER NOT NULL, payable INTEGER NOT NULL, version TEXT NOT NULL, expires_ms INTEGER NOT NULL, request_id TEXT, order_id TEXT);
CREATE UNIQUE INDEX IF NOT EXISTS quotes_order ON quotes(order_id);
CREATE INDEX IF NOT EXISTS quotes_expires ON quotes(expires_ms) WHERE order_id IS NULL;
CREATE TABLE IF NOT EXISTS ledger(order_id TEXT PRIMARY KEY, reservation TEXT NOT NULL UNIQUE, user_id TEXT NOT NULL, team_id TEXT NOT NULL, feature TEXT NOT NULL, label TEXT NOT NULL, reserved INTEGER NOT NULL, charged INTEGER NOT NULL, state TEXT NOT NULL, created_ms INTEGER NOT NULL, updated_ms INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ledger_user ON ledger(user_id);`

func openBilling(dir, master string) (*store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	key, err := loadKey(dir, master)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "billing.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	sum := sha256.Sum256(append([]byte("jobs:"), key...))
	return &store{db: db, aead: aead, jobKey: sum[:]}, nil
}

// loadKey 用服务器主密钥；没有时在同目录生成一个只属于本机的。
func loadKey(dir, master string) ([]byte, error) {
	if m := strings.TrimSpace(master); m != "" {
		h := sha256.Sum256([]byte("huahua-sound-design:" + m))
		return h[:], nil
	}
	path := filepath.Join(dir, "secret.key")
	b, err := os.ReadFile(path)
	if err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(key) != 32 {
			return nil, errors.New("声音设计的本机密钥文件损坏")
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, os.WriteFile(path, []byte(hex.EncodeToString(key)), 0o600)
}

func (s *store) seal(plain []byte) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, []byte("settings"))), nil
}

func (s *store) unseal(sealed string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if n := s.aead.NonceSize(); err == nil && len(raw) > n {
		return s.aead.Open(nil, raw[:n], raw[n:], []byte("settings"))
	}
	return nil, errors.New("密钥数据损坏")
}

func defaultSettings() Settings {
	c := Settings{Mode: ModeOff, TesterIDs: []string{}, Kinds: map[Kind]KindPrice{}, Cost: CostPrice{GenerateYuanPerMin: 6, SplitYuanPerMin: 0.35}}
	for _, k := range Kinds {
		c.Kinds[k] = KindPrice{}
	}
	return c
}

func (s *store) loadSettings() (*snapshot, error) {
	out := &snapshot{Settings: defaultSettings()}
	var public, sealed string
	err := s.db.QueryRow("SELECT rev,public,secret,actor,at_ms FROM settings WHERE id=1").Scan(&out.rev, &public, &sealed, &out.actor, &out.at)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(public), &out.Settings); err != nil {
		return nil, fmt.Errorf("声音设计配置损坏: %w", err)
	}
	if err = out.Settings.validate(); err != nil {
		return nil, fmt.Errorf("声音设计配置损坏: %w", err)
	}
	// 解不开时照常启动，但按没有密钥处理：不接新单，等站长重新填写。
	if raw, err := s.unseal(sealed); err != nil || json.Unmarshal(raw, &out.secrets) != nil {
		out.secrets, out.damaged = secrets{}, true
	}
	return out, nil
}

var errVersion = errors.New("配置已被别人改过")

// saveSettings 以旧版本号为条件写入，同时留下审计记录。审计里没有密钥，只记「换过密钥」。
func (s *store) saveSettings(old, next *snapshot) error {
	public, err := json.Marshal(next.Settings)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(next.secrets)
	if err != nil {
		return err
	}
	sealed, err := s.seal(raw)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO settings(id,rev,public,secret,actor,at_ms) VALUES(1,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET rev=excluded.rev,public=excluded.public,secret=excluded.secret,actor=excluded.actor,at_ms=excluded.at_ms WHERE settings.rev=?`, next.rev, string(public), sealed, next.actor, next.at, old.rev)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errVersion
	}
	if _, err = tx.Exec("INSERT INTO settings_history(rev,mode_before,mode_after,public,keys_changed,actor,at_ms) VALUES(?,?,?,?,?,?,?)", next.rev, old.Mode, next.Mode, string(public), old.secrets != next.secrets, next.actor, next.at); err != nil {
		return err
	}
	return tx.Commit()
}

var (
	apiKey     = regexp.MustCompile(`^[!-~]{16,512}$`)
	safeBucket = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
	safeSecret = regexp.MustCompile(`^[!-~]{8,512}$`)
)

func validPrice(p *int64) bool { return p == nil || *p >= 0 && *p <= maxUnitMicros }
func validCost(v float64) bool { return !math.IsNaN(v) && v >= 0 && v <= 10_000 }

// validate 检查格式；能不能开放由 missing 决定。
func (c Settings) validate() error {
	if c.Mode != ModeOff && c.Mode != ModeTest && c.Mode != ModeLive {
		return errors.New("运行模式无效")
	}
	if len(c.TesterIDs) > 50 {
		return errors.New("测试账号最多 50 个")
	}
	for i, id := range c.TesterIDs {
		if id == "" || len(id) > 128 || slices.Contains(c.TesterIDs[:i], id) {
			return errors.New("测试账号无效或重复")
		}
	}
	if c.Model != "" && !modelID.MatchString(c.Model) {
		return errors.New("模型名只能包含字母、数字、横线和下划线")
	}
	if c.Bucket != "" && !safeBucket.MatchString(c.Bucket) {
		return errors.New("存储桶名称格式不对")
	}
	if !validPrice(c.BaseMicros) || !validPrice(c.SplitMicros) {
		return errors.New("单价要在 0 到 10000 积分/秒之间")
	}
	if len(c.Kinds) != len(Kinds) {
		return errors.New("声音类别不对")
	}
	for _, k := range Kinds {
		p, ok := c.Kinds[k]
		if !ok {
			return errors.New("声音类别不对")
		}
		if !validPrice(p.Micros) {
			return errors.New("单价要在 0 到 10000 积分/秒之间")
		}
	}
	if !validCost(c.Cost.GenerateYuanPerMin) || !validCost(c.Cost.SplitYuanPerMin) {
		return errors.New("成本单价无效")
	}
	return nil
}

func (s secrets) validate() error {
	if s.APIKey != "" && !apiKey.MatchString(s.APIKey) {
		return errors.New("API 密钥格式不对：至少 16 位，不能有空格、换行或中文")
	}
	for _, v := range []string{s.AccessKey, s.SecretKey} {
		if v != "" && !safeSecret.MatchString(v) {
			return errors.New("访问密钥格式不对：至少 8 位，不能有空格、换行或中文")
		}
	}
	return nil
}

// Missing 是还缺的一个条件；Code 是 key、model、storage、base、testers、billing 或 service，后台点了能跳过去。
type Missing struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// missing 列出切到 mode 还缺什么；mode 为 ModeOff 时把测试和正式的条件都列出来。
func (s *Service) missing(c *snapshot, mode Mode) []Missing {
	out := []Missing{}
	need := func(ok bool, field, msg string) {
		if !ok {
			out = append(out, Missing{field, msg})
		}
	}
	need(s.jobs != nil, "service", "生成服务还没有接入")
	need(c.APIKey != "", "key", "没有填 API 密钥")
	need(c.Model != "", "model", "没有填模型名")
	if s.opt.StorageReady == nil || !s.opt.StorageReady() {
		need(c.Bucket != "" && c.AccessKey != "" && c.SecretKey != "", "storage", "视频临时存放没有配好")
	}
	need(c.BaseMicros != nil, "base", "没有填基础价")
	if mode != ModeTest {
		// 没开积分扣费时用户不付积分，接口成本却照出。已经正式运营的也会因此停止接新单。
		need(!s.pointsOff(), "billing", "服务器没有开启积分扣费（只影响正式运营）")
	}
	if mode != ModeLive {
		need(len(c.TesterIDs) > 0, "testers", "没有选测试账号（只影响管理员测试）")
	}
	return out
}

// pointsOff：会员系统处于「首月免费」，个人不扣积分。
func (s *Service) pointsOff() bool {
	return s.opt.Members.PricingAccount("", timeNow()).NoPoints
}

// admit 说明这个账号现在能不能下新单；不能时 reason 是给用户看的一句话。
func (s *Service) admit(c *snapshot, uid string) (reason string) {
	switch {
	case c.Mode == ModeOff:
		return "声音设计还没有开放"
	case c.Mode == ModeTest && !slices.Contains(c.TesterIDs, uid):
		return "声音设计正在内部测试，还没有对外开放"
	case len(s.missing(c, c.Mode)) > 0:
		return "声音设计暂时不可用，请稍后再试"
	}
	return ""
}

// ProviderConfig 返回当前配置。关闭后仍可取到，让已经接下的单跑完。
func (s *Service) ProviderConfig() ProviderConfig {
	c := s.conf.Load()
	return ProviderConfig{Model: c.Model, APIKey: c.APIKey, Bucket: c.Bucket, AccessKey: c.AccessKey, SecretKey: c.SecretKey}
}

// cost 换算成生成服务用的整数单位。
func (s *Service) cost() Cost {
	c := s.conf.Load().Cost
	return Cost{GenerateE6: int64(math.Round(c.GenerateYuanPerMin * 1e6)), SplitE6: int64(math.Round(c.SplitYuanPerMin * 1e6))}
}
