package cut

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

// 编辑器只扫描用户主动绑定的个人目录，或显式提供的本地索引。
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
	personal  personalLibrary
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
		index := strings.TrimSpace(os.Getenv("HUAHUA_AUDIO_INDEX_PATH"))
		if index != "" && !strings.HasPrefix(strings.ReplaceAll(index, "\\", "/"), "//") {
			m.lib, m.libErr = creation.NewService(creation.Config{Mode: "local", DataDir: dir, AudioIndexPath: index, PrivateAudioIndex: true})
		} else {
			m.libErr = errors.New("未启用本地索引，请导入自己的音频或使用画面配音")
		}
		m.eco, _ = ecosystem.NewService(ecosystem.Config{Mode: "local", DataDir: dir})
	})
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
	if pg, ok := m.searchPersonal(query, kind, page, size); ok {
		return pg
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
	if strings.HasPrefix(id, "local_") {
		path, err := m.localPath(id, "", "")
		if err != nil {
			return err
		}
		http.ServeFile(w, r, path)
		return nil
	}
	if strings.HasPrefix(id, "lx_") {
		path, err := m.lxPath(id, "", "音乐")
		if err != nil {
			return err
		}
		http.ServeFile(w, r, path)
		return nil
	}
	if m.lib == nil {
		return errors.New("音乐音效库不可用")
	}
	return m.lib.ServeLibraryAudioStream(w, r, id)
}

// fetch 把一首歌 / 一个音效准备成本机文件，返回路径。个人库使用本地原文件。
func (m *MusicLib) fetch(id string) (string, error) {
	m.init()
	var path string
	if strings.HasPrefix(id, "local_") {
		var err error
		path, err = m.localPath(id, "", "")
		if err != nil {
			return "", err
		}
	} else if strings.HasPrefix(id, "lx_") {
		var err error
		path, err = m.lxPath(id, "", "音乐")
		if err != nil {
			return "", err
		}
	} else {
		if m.lib == nil {
			return "", errors.New("音乐音效库不可用")
		}
		res, err := m.lib.CopyAudioToDir(id, filepath.Join(m.e.DataDir, "music-cache"))
		if err != nil {
			return "", errors.New("取不到这个音频：" + err.Error())
		}
		path, _ = res["destPath"].(string)
	}
	return path, nil
}

// Import 把一首歌 / 一个音效放进草稿的素材库，返回素材。
func (m *MusicLib) Import(ctx context.Context, pid string, actor Actor, id string) (*Media, error) {
	path, err := m.fetch(id)
	if err != nil {
		return nil, err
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
	if dir := m.lxFolder(); dir != "" {
		return []string{dir}
	}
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

// Bind the selection to the indexed file, not just its display name. A
// replacement at the same path requires a new selection.
func lxFileID(path string, fi os.FileInfo) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d:%d", path, fi.Size(), fi.ModTime().UnixNano())))
	return "lx_" + hex.EncodeToString(h[:16])
}

// Resolve only indexed direct children of a current download directory.
// Neither the client-supplied name nor the ID may be interpreted as a path.
func (m *MusicLib) lxPath(id, name, kind string) (string, error) {
	changed := errors.New("洛雪下载目录或歌曲已变化，请重新选择配乐")
	if kind != "音乐" {
		return "", errors.New("洛雪歌曲仅可用于配乐")
	}
	m.lxDownloads(false)
	m.mu.Lock()
	path := m.lx[id]
	m.mu.Unlock()
	if path == "" || name != "" && strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) != name {
		return "", changed
	}
	for _, dir := range m.lxDownloadDirs() {
		if filepath.Clean(dir) != filepath.Dir(path) || !filepath.IsAbs(dir) {
			continue
		}
		root, err := os.Lstat(dir)
		if err != nil || musicLink(root) || !root.IsDir() {
			return "", changed
		}
		fi, err := os.Lstat(path)
		if err != nil || musicLink(fi) || !fi.Mode().IsRegular() || lxFileID(path, fi) != id {
			return "", changed
		}
		return path, nil
	}
	return "", changed
}

// lxDownloads 列出洛雪下载目录里的歌（最新的在前），1 秒内复用上次的结果。
func (m *MusicLib) lxDownloads(force bool) []MusicItem {
	m.mu.Lock()
	if !force && time.Since(m.lxScan) < time.Second {
		items := m.lxItems
		m.mu.Unlock()
		return items
	}
	m.mu.Unlock()
	type f struct {
		path, id string
		mod      time.Time
	}
	var files []f
	for _, d := range m.lxDownloadDirs() {
		if !filepath.IsAbs(d) || strings.HasPrefix(filepath.ToSlash(d), "//./") {
			continue
		}
		root, err := os.Lstat(d)
		if err != nil || musicLink(root) || !root.IsDir() {
			continue
		}
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, en := range ents {
			if en.IsDir() || !audioExts[strings.ToLower(filepath.Ext(en.Name()))] {
				continue
			}
			if fi, err := en.Info(); err == nil && fi.Mode().IsRegular() && !musicLink(fi) {
				path := filepath.Join(d, en.Name())
				files = append(files, f{path, lxFileID(path, fi), fi.ModTime()})
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	items := make([]MusicItem, 0, len(files))
	ids := map[string]string{}
	for _, x := range files {
		id := x.id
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
	return map[string]any{"lxDetected": st.Detected, "lxFolder": m.lxFolder(), "lxDirs": m.lxDownloadDirs()}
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
	cmd.Env = append(os.Environ(), "HUAHUA_CUT_LX_FOLDER_FILE="+m.lxFolderFile())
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
