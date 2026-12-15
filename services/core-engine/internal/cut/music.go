package cut

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/creation"
	"huahua-toolbox/core-engine/internal/ecosystem"
)

// 音乐音效：接入花花工具箱已有的两样东西，不另做一套。
//
//   - 音乐音效库：工具箱的本地索引（%LOCALAPPDATA%\HuahuaToolbox\音乐音效索引只读缓存.json 等，
//     由 creation.Service 读取，支持 NAS 双节点切换和云端镜像回退），可搜索、试听、加入时间线。
//   - 洛雪音乐：工具箱自带的 tools\lx-music。花花剪辑里可以直接唤起它搜歌；在洛雪里下载的歌
//     （下载目录读它的配置）会出现在「洛雪音乐」一栏，点一下加入时间线。
//
// AI（对话改片、MCP）通过 search_music / import_music 两个工具用同一套搜索和导入。

type MusicItem struct {
	Tags        []string `json:"tags,omitempty"`
	SyncUs      int64    `json:"syncUs,omitempty"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"` // 音乐 | 音效 | 待识别
	Category    string   `json:"category,omitempty"`
	DurationSec float64  `json:"durationSec"`
	BPM         int      `json:"bpm,omitempty"`
	Source      string   `json:"source"` // library | lx
}

type MusicPage struct {
	Items []MusicItem    `json:"items"`
	Total int            `json:"total"`
	Page  int            `json:"page"`
	Meta  map[string]any `json:"meta"`
}

type MusicLib struct {
	e         *Engine
	teamNotes map[string]sfxNote
	tagsMu    sync.Mutex
	notes     map[string]sfxNote
	once      sync.Once
	lib       *creation.Service
	libErr    error
	eco       *ecosystem.Service
	mu        sync.Mutex
	lx        map[string]string // id → 洛雪下载的本机文件
	lxScan    time.Time
	lxItems   []MusicItem
}

func newMusicLib(e *Engine) *MusicLib { return &MusicLib{e: e, lx: map[string]string{}} }

func (m *MusicLib) init() {
	m.once.Do(func() {
		dir := filepath.Join(m.e.DataDir, "toolbox-link")
		m.lib, m.libErr = creation.NewService(creation.Config{Mode: "local", DataDir: dir, AudioIndexPath: toolboxAudioIndex()})
		m.eco, _ = ecosystem.NewService(ecosystem.Config{Mode: "local", DataDir: dir})
	})
}

// toolboxAudioIndex：工具箱数据目录里的音乐音效索引（主索引 %LOCALAPPDATA%\HuahuaToolbox\… 由 creation 自己找）。
func toolboxAudioIndex() string {
	if p := strings.TrimSpace(os.Getenv("HUAHUA_AUDIO_INDEX_PATH")); p != "" {
		return p
	}
	la := os.Getenv("LOCALAPPDATA")
	if la == "" {
		return ""
	}
	for _, p := range []string{
		filepath.Join(la, "HuahuaToolboxV6", "data", "audio-library", "audio-index.json"),
		filepath.Join(la, "HuahuaToolboxV6", "data", "creation_v6", "audio-index.json"),
	} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// Search 在音乐音效库 / 洛雪下载里搜。kind：音乐 | 音效 | lx（洛雪下载）| 空 = 库里全部。
func (m *MusicLib) Search(query, kind string, page, size int) MusicPage {
	m.init()
	if page < 1 || page > 10000000 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 40
	}
	if kind == "lx" {
		all := m.lxDownloads(false)
		q := strings.ToLower(strings.TrimSpace(query))
		var hit []MusicItem
		for _, it := range all {
			if q == "" || strings.Contains(strings.ToLower(it.Name), q) {
				hit = append(hit, it)
			}
		}
		out := MusicPage{Total: len(hit), Page: page, Meta: m.lxMeta()}
		if a := (page - 1) * size; a < len(hit) {
			out.Items = hit[a:min(len(hit), a+size)]
		}
		return out
	}
	out := MusicPage{Page: page, Meta: map[string]any{}}
	if m.lib == nil {
		out.Meta["error"] = "音乐音效库不可用"
		if m.libErr != nil {
			out.Meta["error"] = m.libErr.Error()
		}
		return out
	}
	k := "全部"
	if kind == "音乐" || kind == "音效" {
		k = kind
	}
	opts := creation.AudioQueryOptions{Query: query, Kind: k, Page: page, PageSize: size}
	var notes map[string]sfxNote
	if k == "音效" {
		notes, _ = m.sfxNotes()
		opts.Query = ""
		opts.Match = sfxMatch(query, notes)
	}
	pg := m.lib.QueryAudioLibraryPaged(opts)
	for _, it := range pg.Items {
		note, edited := notes[sfxNoteKey(&it)]
		if k == "音效" && !edited {
			note.Tags = autoSFXTags(it.Name + " " + it.Category)
		}
		out.Items = append(out.Items, MusicItem{Tags: note.Tags, SyncUs: note.SyncUs, ID: it.ID, Name: it.Name, Kind: it.Kind, Category: it.Category, DurationSec: it.DurationSeconds, BPM: it.BPM, Source: "library"})
	}
	out.Total = pg.Total
	out.Meta = pg.Meta
	if out.Meta == nil {
		out.Meta = map[string]any{}
	}
	return out
}

// ServeStream 试听：库里的走工具箱的流（支持 Range），洛雪下载的直接读文件。
func (m *MusicLib) ServeStream(w http.ResponseWriter, r *http.Request, id string) error {
	m.init()
	if strings.HasPrefix(id, "lx_") {
		m.mu.Lock()
		path := m.lx[id]
		m.mu.Unlock()
		if path == "" {
			return errors.New("找不到这首歌")
		}
		http.ServeFile(w, r, path)
		return nil
	}
	if m.lib == nil {
		return errors.New("音乐音效库不可用")
	}
	return m.lib.ServeLibraryAudioStream(w, r, id)
}

// Import 把一首歌 / 一个音效放进草稿的素材库，返回素材。库里的先复制到花花剪辑的缓存（NAS 上的文件也能用）。
func (m *MusicLib) Import(ctx context.Context, pid string, actor Actor, id string) (*Media, error) {
	m.init()
	var path string
	if strings.HasPrefix(id, "lx_") {
		m.mu.Lock()
		path = m.lx[id]
		m.mu.Unlock()
		if path == "" {
			m.lxDownloads(true)
			m.mu.Lock()
			path = m.lx[id]
			m.mu.Unlock()
		}
		if path == "" {
			return nil, errors.New("找不到这首歌（洛雪音乐的下载目录里没有了）")
		}
	} else {
		if m.lib == nil {
			return nil, errors.New("音乐音效库不可用")
		}
		res, err := m.lib.CopyAudioToDir(id, filepath.Join(m.e.DataDir, "music-cache"))
		if err != nil {
			return nil, errors.New("取不到这个音频：" + err.Error())
		}
		path, _ = res["destPath"].(string)
	}
	_, added, _, err := m.e.ImportPaths(ctx, pid, actor, []string{path})
	if err != nil {
		return nil, err
	}
	if len(added) == 0 {
		return nil, errors.New("导入失败")
	}
	return added[0], nil
}

// ---------- 洛雪音乐 ----------

var audioExts = map[string]bool{".mp3": true, ".flac": true, ".wav": true, ".m4a": true, ".aac": true, ".ogg": true, ".ape": true, ".wma": true}

// lxDownloadDirs：洛雪的下载目录（config_v2.json / config.json 里的 download.savePath），没配过时是它的默认目录（桌面）。
func (m *MusicLib) lxDownloadDirs() []string {
	var cfgDirs []string
	if st := m.lxStatus(); st.DataDir != "" {
		cfgDirs = append(cfgDirs, filepath.Join(st.DataDir, "LxDatas"))
		if st.ExePath != "" {
			cfgDirs = append(cfgDirs, filepath.Join(filepath.Dir(st.ExePath), "portable", "LxDatas"))
		}
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		cfgDirs = append(cfgDirs, filepath.Join(ad, "lx-music-desktop", "LxDatas"))
	}
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" || seen[strings.ToLower(d)] {
			return
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			seen[strings.ToLower(d)] = true
			out = append(out, d)
		}
	}
	for _, d := range cfgDirs {
		for _, f := range []string{"config_v2.json", "config.json"} {
			b, err := os.ReadFile(filepath.Join(d, f))
			if err != nil {
				continue
			}
			var doc map[string]any
			if json.Unmarshal(b, &doc) != nil {
				continue
			}
			add(lxSavePath(doc))
		}
	}
	if len(out) == 0 {
		if home, err := os.UserHomeDir(); err == nil {
			add(filepath.Join(home, "Desktop"))
			add(filepath.Join(home, "Music", "lx-music"))
		}
	}
	return out
}

func lxSavePath(doc map[string]any) string {
	if v, ok := doc["download.savePath"].(string); ok {
		return v
	}
	for _, k := range []string{"setting", "settings"} {
		if sm, ok := doc[k].(map[string]any); ok {
			if v, ok := sm["download.savePath"].(string); ok {
				return v
			}
			if dl, ok := sm["download"].(map[string]any); ok {
				if v, ok := dl["savePath"].(string); ok {
					return v
				}
			}
		}
	}
	return ""
}

// lxDownloads 列出洛雪下载目录里的歌（最新的在前），30 秒内复用上次的结果。
func (m *MusicLib) lxDownloads(force bool) []MusicItem {
	m.mu.Lock()
	if !force && time.Since(m.lxScan) < 30*time.Second {
		items := m.lxItems
		m.mu.Unlock()
		return items
	}
	m.mu.Unlock()
	type f struct {
		path string
		mod  time.Time
	}
	var files []f
	for _, d := range m.lxDownloadDirs() {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, en := range ents {
			if en.IsDir() || !audioExts[strings.ToLower(filepath.Ext(en.Name()))] {
				continue
			}
			if fi, err := en.Info(); err == nil {
				files = append(files, f{filepath.Join(d, en.Name()), fi.ModTime()})
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	items := make([]MusicItem, 0, len(files))
	ids := map[string]string{}
	for _, x := range files {
		h := sha1.Sum([]byte(strings.ToLower(x.path)))
		id := "lx_" + hex.EncodeToString(h[:8])
		ids[id] = x.path
		name := strings.TrimSuffix(filepath.Base(x.path), filepath.Ext(x.path))
		items = append(items, MusicItem{ID: id, Name: name, Kind: "音乐", Category: "洛雪下载", Source: "lx"})
	}
	m.mu.Lock()
	m.lx, m.lxItems, m.lxScan = ids, items, time.Now()
	m.mu.Unlock()
	return items
}

func (m *MusicLib) lxStatus() ecosystem.LxMusicStatus {
	m.init()
	if m.eco == nil {
		return ecosystem.LxMusicStatus{}
	}
	return m.eco.GetLxMusicStatus()
}

func (m *MusicLib) lxMeta() map[string]any {
	st := m.lxStatus()
	return map[string]any{"lxDetected": st.Detected, "lxDirs": m.lxDownloadDirs()}
}

// OpenLX 唤起本机洛雪音乐并搜索 query（与工具箱的唤起方式一致）。
func (m *MusicLib) OpenLX(query string) error {
	m.init()
	if m.eco == nil {
		return errors.New("洛雪音乐不可用")
	}
	spec, err := m.eco.BuildLxMusicLaunchSpec()
	if err != nil {
		return err
	}
	q := strings.TrimSpace(query)
	args := []string{}
	if q != "" {
		args = append(args, "-search="+q)
	}
	cmd := exec.Command(spec.ExePath, args...)
	cmd.Dir = spec.WorkDir
	cmd.Env = os.Environ()
	for k, v := range spec.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if q != "" {
		cmd.Env = append(cmd.Env, "HUAHUA_MUSIC_SEARCH="+q)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	m.mu.Lock()
	m.lxScan = time.Time{} // 回来时重新扫下载目录
	m.mu.Unlock()
	return nil
}
