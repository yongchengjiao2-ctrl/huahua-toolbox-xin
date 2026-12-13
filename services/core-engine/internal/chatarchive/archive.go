// Package chatarchive 把聊天记录保存在用户自己的电脑上。
// 服务器只中转、不保存聊天内容，所以本机这份就是唯一的聊天记录：
// 用户可以自选保存位置；清除后无法找回。
package chatarchive

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	configFileName = "chat_archive_config.json"
	// 用户自选位置时，记录放在该位置下的专用子文件夹里，清除时只删这个子文件夹的内容。
	FolderName    = "花花聊天记录"
	maxMediaBytes = 200 << 20
)

var safeName = regexp.MustCompile(`[^A-Za-z0-9_.\-]+`)

// Store 是本机聊天记录库。
type Store struct {
	dataDir    string
	defaultDir string

	mu   sync.Mutex
	dir  string
	seen map[string]map[string]bool // file -> message ids
	http *http.Client
}

type config struct {
	Dir string `json:"dir"`
}

// Info 描述当前保存位置与占用。
type Info struct {
	Dir          string `json:"dir"`
	DefaultDir   string `json:"defaultDir"`
	IsDefault    bool   `json:"isDefault"`
	SizeBytes    int64  `json:"sizeBytes"`
	MessageCount int    `json:"messageCount"`
	MediaCount   int    `json:"mediaCount"`
}

// New 创建记录库；保存位置读取自 dataDir 下的配置，缺省为 dataDir/chat_archive。
func New(dataDir string) *Store {
	s := &Store{
		dataDir:    dataDir,
		defaultDir: filepath.Join(dataDir, "chat_archive"),
		seen:       map[string]map[string]bool{},
		http:       &http.Client{Timeout: 2 * time.Minute},
	}
	s.dir = s.defaultDir
	if raw, err := os.ReadFile(filepath.Join(dataDir, configFileName)); err == nil {
		var c config
		if json.Unmarshal(raw, &c) == nil && strings.TrimSpace(c.Dir) != "" && filepath.IsAbs(c.Dir) {
			s.dir = filepath.Clean(c.Dir)
		}
	}
	return s
}

func sanitize(v string) string {
	v = safeName.ReplaceAllString(strings.TrimSpace(v), "_")
	v = strings.Trim(v, "._")
	if v == "" {
		v = "_"
	}
	if len(v) > 120 {
		v = v[:120]
	}
	return v
}

func (s *Store) ownerDir(owner string) string { return filepath.Join(s.dir, sanitize(owner)) }

func (s *Store) channelFile(owner, channel string) string {
	return filepath.Join(s.ownerDir(owner), "messages", sanitize(channel)+".jsonl")
}

func (s *Store) mediaDir(owner string) string { return filepath.Join(s.ownerDir(owner), "media") }

// Dir 返回当前保存位置。
func (s *Store) Dir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dir
}

// Info 统计当前保存位置的占用。
func (s *Store) Info() Info {
	s.mu.Lock()
	dir := s.dir
	s.mu.Unlock()
	info := Info{Dir: dir, DefaultDir: s.defaultDir, IsDefault: filepath.Clean(dir) == filepath.Clean(s.defaultDir)}
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		info.SizeBytes += fi.Size()
		switch {
		case strings.HasSuffix(p, ".jsonl"):
			if f, err := os.Open(p); err == nil {
				sc := bufio.NewScanner(f)
				sc.Buffer(make([]byte, 64<<10), 8<<20)
				for sc.Scan() {
					if len(bytes.TrimSpace(sc.Bytes())) > 0 {
						info.MessageCount++
					}
				}
				_ = f.Close()
			}
		case filepath.Base(filepath.Dir(p)) == "media":
			info.MediaCount++
		}
		return nil
	})
	return info
}

// SetDir 把聊天记录搬到新位置（原位置的记录会移过去）。传空串恢复默认位置。
func (s *Store) SetDir(newDir string) (Info, error) {
	newDir = strings.TrimSpace(newDir)
	if newDir == "" {
		newDir = s.defaultDir
	}
	if !filepath.IsAbs(newDir) {
		return Info{}, errors.New("请选择一个完整的文件夹路径")
	}
	newDir = filepath.Clean(newDir)
	if newDir != filepath.Clean(s.defaultDir) && filepath.Base(newDir) != FolderName {
		newDir = filepath.Join(newDir, FolderName)
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return Info{}, fmt.Errorf("无法使用该文件夹：%v", err)
	}
	probe := filepath.Join(newDir, ".huahua-write-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return Info{}, fmt.Errorf("该文件夹不可写入：%v", err)
	}
	_ = os.Remove(probe)

	s.mu.Lock()
	old := s.dir
	if filepath.Clean(old) != newDir {
		if err := moveTree(old, newDir); err != nil {
			s.mu.Unlock()
			return Info{}, fmt.Errorf("搬移聊天记录失败：%v", err)
		}
		s.dir = newDir
		s.seen = map[string]map[string]bool{}
	}
	raw, _ := json.Marshal(config{Dir: newDir})
	_ = os.MkdirAll(s.dataDir, 0o755)
	err := os.WriteFile(filepath.Join(s.dataDir, configFileName), raw, 0o600)
	s.mu.Unlock()
	if err != nil {
		return Info{}, err
	}
	return s.Info(), nil
}

// moveTree 把 src 下的每位用户目录搬到 dst（先复制再删除，跨盘也可用）。
func moveTree(src, dst string) error {
	entries, err := os.ReadDir(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		from := filepath.Join(src, e.Name())
		to := filepath.Join(dst, e.Name())
		if err := os.Rename(from, to); err == nil {
			continue
		}
		if err := copyTree(from, to); err != nil {
			return err
		}
		if err := os.RemoveAll(from); err != nil {
			return err
		}
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}

type msgHead struct {
	ID        string `json:"id"`
	ChannelID string `json:"channelId"`
	SeqID     int64  `json:"seqId"`
	MediaURL  string `json:"mediaUrl"`
	Recalled  bool   `json:"recalled"`
}

func (s *Store) loadSeenLocked(file string) map[string]bool {
	if m, ok := s.seen[file]; ok {
		return m
	}
	m := map[string]bool{}
	if f, err := os.Open(file); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 8<<20)
		for sc.Scan() {
			var h msgHead
			if json.Unmarshal(sc.Bytes(), &h) == nil && h.ID != "" {
				m[h.ID] = true
			}
		}
		_ = f.Close()
	}
	s.seen[file] = m
	return m
}

// MediaSource 告诉本机去哪里下载附件（服务器只临时保留附件）。
type MediaSource struct {
	Base  string `json:"base"`
	Token string `json:"token"`
}

// Append 追加消息（按消息 ID 去重），返回新写入的条数。
func (s *Store) Append(owner string, messages []json.RawMessage, src *MediaSource) (int, error) {
	if strings.TrimSpace(owner) == "" {
		return 0, errors.New("缺少账号")
	}
	var toFetch []string
	added := 0

	s.mu.Lock()
	byFile := map[string][][]byte{}
	for _, raw := range messages {
		var h msgHead
		if json.Unmarshal(raw, &h) != nil || h.ID == "" || h.ChannelID == "" {
			continue
		}
		file := s.channelFile(owner, h.ChannelID)
		seen := s.loadSeenLocked(file)
		if seen[h.ID] {
			continue
		}
		seen[h.ID] = true
		compact := new(bytes.Buffer)
		if json.Compact(compact, raw) != nil {
			continue
		}
		byFile[file] = append(byFile[file], compact.Bytes())
		if h.MediaURL != "" && !h.Recalled {
			toFetch = append(toFetch, h.MediaURL)
		}
	}
	var werr error
	for file, lines := range byFile {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			werr = err
			continue
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			werr = err
			continue
		}
		for _, l := range lines {
			_, _ = f.Write(append(l, '\n'))
			added++
		}
		_ = f.Close()
	}
	mdir := s.mediaDir(owner)
	s.mu.Unlock()

	if src != nil && strings.TrimSpace(src.Base) != "" && len(toFetch) > 0 {
		go s.fetchMedia(mdir, *src, toFetch)
	}
	return added, werr
}

var mediaIDRe = regexp.MustCompile(`/api/v1/chat/media/(med_[A-Za-z0-9]+(?:\.[A-Za-z0-9]{1,8})?)`)

// MediaFileID 从附件地址里取出文件 ID。
func MediaFileID(mediaURL string) string {
	m := mediaIDRe.FindStringSubmatch(mediaURL)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func (s *Store) fetchMedia(mdir string, src MediaSource, urls []string) {
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(src.Base), "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return
	}
	_ = os.MkdirAll(mdir, 0o755)
	for _, u := range urls {
		id := MediaFileID(u)
		if id == "" {
			continue
		}
		dst := filepath.Join(mdir, id)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		req, err := http.NewRequest(http.MethodGet, base.String()+"/api/v1/chat/media/"+url.PathEscape(id), nil)
		if err != nil {
			continue
		}
		if src.Token != "" {
			req.Header.Set("Authorization", "Bearer "+src.Token)
		}
		resp, err := s.http.Do(req)
		if err != nil {
			continue
		}
		if resp.StatusCode == http.StatusOK {
			tmp := dst + ".part"
			if f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
				_, cerr := io.Copy(f, io.LimitReader(resp.Body, maxMediaBytes))
				_ = f.Close()
				if cerr == nil {
					_ = os.Rename(tmp, dst)
				} else {
					_ = os.Remove(tmp)
				}
			}
		}
		_ = resp.Body.Close()
	}
}

// MediaPath 返回本机已保存附件的路径（不存在时返回空串）。
func (s *Store) MediaPath(owner, fileID string) string {
	id := MediaFileID("/api/v1/chat/media/" + fileID)
	if id == "" || id != fileID {
		return ""
	}
	s.mu.Lock()
	p := filepath.Join(s.mediaDir(owner), id)
	s.mu.Unlock()
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p
	}
	return ""
}

// Query 读取某个会话的本机记录（按序号升序），beforeSeq>0 时只取更早的。
func (s *Store) Query(owner, channel string, beforeSeq int64, limit int) ([]json.RawMessage, bool, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	s.mu.Lock()
	file := s.channelFile(owner, channel)
	s.mu.Unlock()
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return []json.RawMessage{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	type row struct {
		seq int64
		raw json.RawMessage
	}
	var rows []row
	byID := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		var h msgHead
		if json.Unmarshal(line, &h) != nil || h.ID == "" {
			continue
		}
		if beforeSeq > 0 && h.SeqID >= beforeSeq {
			continue
		}
		if i, ok := byID[h.ID]; ok {
			rows[i] = row{h.SeqID, line}
			continue
		}
		byID[h.ID] = len(rows)
		rows = append(rows, row{h.SeqID, line})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].seq < rows[j].seq })
	more := false
	if len(rows) > limit {
		rows = rows[len(rows)-limit:]
		more = true
	}
	out := make([]json.RawMessage, len(rows))
	for i, r := range rows {
		out[i] = r.raw
	}
	return out, more, nil
}

// Recall 把本机记录中的某条消息标记为已撤回（同时删掉本机附件）。
func (s *Store) Recall(owner string, message json.RawMessage) error {
	var h msgHead
	if json.Unmarshal(message, &h) != nil || h.ID == "" || h.ChannelID == "" {
		return errors.New("撤回消息格式无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	file := s.channelFile(owner, h.ChannelID)
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	compact := new(bytes.Buffer)
	if json.Compact(compact, message) != nil {
		return errors.New("撤回消息格式无效")
	}
	var buf bytes.Buffer
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var lh msgHead
		if json.Unmarshal(line, &lh) == nil && lh.ID == h.ID {
			if id := MediaFileID(lh.MediaURL); id != "" {
				_ = os.Remove(filepath.Join(s.mediaDir(owner), id))
			}
			buf.Write(compact.Bytes())
		} else {
			buf.Write(line)
		}
		buf.WriteByte('\n')
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// Clear 永久删除聊天记录（owner 为空时删除这台电脑上所有账号的记录）。删除后无法找回。
func (s *Store) Clear(owner string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = map[string]map[string]bool{}
	if strings.TrimSpace(owner) != "" {
		return os.RemoveAll(s.ownerDir(owner))
	}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
