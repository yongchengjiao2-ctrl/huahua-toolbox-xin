package cut

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type personalBinding struct {
	Collections  []toolboxCollection `json:"collections,omitempty"`
	Unknown      int                 `json:"unknown,omitempty"`
	IndexWarning string              `json:"indexWarning,omitempty"`
	SFXPath      string              `json:"sfxPath,omitempty"`
	Music        int                 `json:"music"`
	SFX          int                 `json:"sfx"`
	Warning      string              `json:"warning,omitempty"`
	Path         string              `json:"path"`
	Count        int                 `json:"count"`
	Kept         int                 `json:"kept"` // 「生成的声音」里有几个，没绑定文件夹时也列得出来
}
type personalEntry struct {
	item             MusicItem
	path, blob, root string
}
type personalLibrary struct {
	scan                      sync.Mutex
	loaded                    bool
	retry                     time.Time
	mu                        sync.RWMutex
	binding                   personalBinding
	primary, effects, indexed []personalEntry
	files                     []personalEntry
	ids                       map[string]int
	err                       error
}

func (s *Server) registerMusicBind(api func(string, http.HandlerFunc)) {
	s.registerMusicCollections(api)
	api("GET /api/cut/music/bind", func(w http.ResponseWriter, r *http.Request) {
		m := s.E.Music
		m.loadPersonal()
		m.personal.mu.RLock()
		info := m.personal.binding
		m.personal.mu.RUnlock()
		info.Kept = len(m.keptEntries())
		reply(w, info, nil)
	})
	api("POST /api/cut/music/rescan", func(w http.ResponseWriter, r *http.Request) {
		m := s.E.Music
		_, _ = m.refreshStudioLibrary(r.Context())
		m.personal.mu.RLock()
		info := m.personal.binding
		m.personal.mu.RUnlock()
		info.Kept = len(m.keptEntries())
		reply(w, info, nil)
	})
	api("POST /api/cut/music/bind", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Path    *string
			Preview bool
			Role    string
		}
		if !readJSON(w, r, &a) {
			return
		}
		if a.Path == nil {
			reply(w, nil, errors.New("缺少目录路径"))
			return
		}
		m := s.E.Music
		if a.Role != "" && a.Role != "sfx" {
			reply(w, nil, errors.New("请选择音乐目录或专用音效目录"))
			return
		}
		if a.Preview {
			// 探测新文件夹不改变当前 MCP 正在使用的索引。
			info, err := newMusicLib(s.E).bindFolder(*a.Path, false, a.Role == "sfx")
			reply(w, info, err)
			return
		}
		m.loadPersonal()
		info, err := m.bindFolder(*a.Path, true, a.Role == "sfx")
		info.Kept = len(m.keptEntries())
		reply(w, info, err)
	})
}

func (m *MusicLib) personalConfig() string {
	return filepath.Join(m.e.DataDir, "personal-music-path.txt")
}
func (m *MusicLib) effectsConfig() string { return filepath.Join(m.e.DataDir, "personal-sfx-path.txt") }
func (m *MusicLib) loadPersonal() {
	l := &m.personal
	l.scan.Lock()
	defer l.scan.Unlock()
	if l.loaded && (l.retry.IsZero() || time.Now().Before(l.retry)) {
		return
	}
	m.reloadPersonal(context.Background(), false)
}

// Load both roots independently. An offline NAS must not disable a working
// local effects folder. Never discover shares or silently unbind the user.
func (m *MusicLib) reloadPersonal(ctx context.Context, verify bool) {
	l := &m.personal
	l.loaded = true
	l.retry = time.Time{}
	var problems []string
	load := func(file, label string, fx bool) (string, []personalEntry) {
		raw, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			return "", nil
		}
		path := strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
		var files []personalEntry
		if err == nil {
			files, err = scanPersonalRoot(path, fx)
		}
		if err != nil {
			problems = append(problems, label+"目录暂时无法读取，请检查共享盘连接和文件夹权限")
			l.retry = time.Now().Add(10 * time.Second)
		}
		return path, files
	}
	path, primary := load(m.personalConfig(), "本机库", false)
	fxPath, extra := load(m.effectsConfig(), "专用音效", true)
	roots, indexed, indexWarning := m.loadCollections(ctx, verify)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.primary, l.effects, l.indexed = primary, extra, indexed
	l.binding = personalBinding{Collections: roots, IndexWarning: indexWarning, Path: path, SFXPath: fxPath, Warning: strings.Join(problems, "。")}
	l.reindex()
}
func (l *personalLibrary) reindex() {
	l.files = nil
	l.ids = map[string]int{}
	l.binding.Music, l.binding.SFX, l.binding.Unknown = 0, 0, 0
	// The specifically classified folder wins on nested/overlapping roots.
	for _, entries := range [][]personalEntry{l.effects, l.primary, l.indexed} {
		for _, f := range entries {
			if _, ok := l.ids[f.item.ID]; ok {
				continue
			}
			l.ids[f.item.ID] = len(l.files)
			l.files = append(l.files, f)
			switch f.item.Kind {
			case "音乐":
				l.binding.Music++
			case "音效":
				l.binding.SFX++
			default:
				l.binding.Unknown++
			}
		}
	}
	l.binding.Count = len(l.files)
	l.err = nil
	if l.binding.Count == 0 && l.binding.Warning != "" {
		l.err = errors.New(l.binding.Warning)
	}
}

// Only inspect the saved binding and the toolbox index here. Reading an
// index never grants access to the folders listed in it.
func (m *MusicLib) studioLocationHint() string {
	l := &m.personal
	l.mu.RLock()
	b := l.binding
	l.mu.RUnlock()
	if b.Count > 0 {
		return ""
	}
	if b.Warning != "" || b.IndexWarning != "" {
		return "本机库暂不可用，" + b.Warning + b.IndexWarning + "。恢复连接后请重新扫描。"
	}
	if len(b.Collections) > 0 {
		return "工具箱索引中没有可用文件。请检查共享盘连接，若已换盘，请在本机库重新指定目录。"
	}
	if b.Path != "" || b.SFXPath != "" {
		return "本机库已绑定，目录里暂未找到音频。请检查目录后重新扫描。"
	}
	if idx, err := readToolboxAudio(toolboxAudioCache()); err == nil && len(idx.Items) > 0 {
		return "检测到工具箱音乐索引，剪辑还未接入。打开「音频 → 本机库 → 接入工具箱库」，确认这台电脑上的目录。"
	}
	return "请到「音频 → 本机库」绑定音乐或专用音效文件夹。"
}

func (m *MusicLib) refreshStudioLibrary(ctx context.Context) (string, error) {
	l := &m.personal
	l.scan.Lock()
	defer l.scan.Unlock()
	m.reloadPersonal(ctx, true)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	l.mu.RLock()
	b, err := l.binding, l.err
	l.mu.RUnlock()
	if err != nil {
		return "", err
	}
	if hint := m.studioLocationHint(); hint != "" {
		return hint, nil
	}
	return fmt.Sprintf("已刷新本机库，识别到 %d 条音乐、%d 条音效。%s", b.Music, b.SFX, b.Warning+b.IndexWarning), nil
}

// Only the folder explicitly picked by the user may be indexed, including
// accessible UNC shares and mapped drives. Never discover shares automatically.
func verifyLocal(path string) error {
	if !validMusicRoot(path) {
		return errors.New("请从文件夹选择器指定完整路径")
	}
	_, err := os.Stat(path)
	return err
}

// Prefer a specific cue or subfolder over a broad category farther up.
// A mixed source folder ("音乐音效") on its own is not evidence of either role.
func namedSoundKind(name string) string {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(name)), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		fx := containsSound(parts[i], []string{"音效", "拟音", "环境声", "sfx", "foley", "sound effect"})
		bgm := containsSound(parts[i], []string{"音乐", "配乐", "bgm", "music", "score", "伴奏", "歌曲"})
		if fx && bgm {
			return ""
		}
		if fx {
			return "音效"
		}
		if bgm {
			return "音乐"
		}
	}
	return ""
}

func personalKind(name string, tags []string, size int64) string {
	if kind := namedSoundKind(name); kind != "" {
		return kind
	}
	if len(tags) > 0 || size < 1500000 {
		return "音效"
	}
	return "音乐"
}

func scanPersonalRoot(path string, effects bool) ([]personalEntry, error) {
	path = strings.TrimSpace(path)
	var files []personalEntry
	if path != "" {
		if err := verifyLocal(path); err != nil {
			return nil, err
		}
		path = filepath.Clean(path)
		root := path
		if info, err := os.Lstat(root); err != nil {
			return nil, err
		} else if musicLink(info) {
			root, err = filepath.EvalSymlinks(path)
			if err != nil {
				return nil, err
			}
		}
		err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				if file != root && errors.Is(err, fs.ErrPermission) {
					return nil
				}
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			if file != root && musicLink(fi) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if file == root {
				return errors.New("请选择文件夹")
			}
			ext := filepath.Ext(file)
			if !fi.Mode().IsRegular() || !audioExts[strings.ToLower(ext)] {
				return nil
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			folder := filepath.Dir(rel)
			if folder == "." {
				folder = filepath.Base(path)
			}
			tags := autoSFXTags(rel)
			item := MusicItem{ID: "local_" + cacheKey(file), Name: strings.TrimSuffix(d.Name(), ext), Category: folder, Kind: personalKind(filepath.Join(filepath.Base(path), rel), tags, fi.Size()), Tags: tags, Source: "library"}
			if effects {
				item.Kind = "音效"
			}
			files = append(files, personalEntry{item, file, strings.ToLower(rel + " " + strings.Join(tags, " ")), root})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}
func (m *MusicLib) bindPersonal(path string, save bool) (personalBinding, error) {
	return m.bindFolder(path, save, false)
}
func (m *MusicLib) bindFolder(path string, save, effects bool) (personalBinding, error) {
	l := &m.personal
	l.scan.Lock()
	defer l.scan.Unlock()
	path = strings.TrimSpace(path)
	if path != "" {
		path = filepath.Clean(path)
	}
	files, err := scanPersonalRoot(path, effects)
	if err != nil {
		return personalBinding{}, err
	}
	if save && path != "" && len(files) == 0 {
		return personalBinding{}, errors.New("该目录及子目录没有可用音频，请重新选择")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	dst := m.personalConfig()
	if effects {
		dst = m.effectsConfig()
	}
	if save {
		tmp, err := os.CreateTemp(m.e.DataDir, ".music-bind-*")
		if err != nil {
			return personalBinding{}, err
		}
		defer os.Remove(tmp.Name())
		_, err = tmp.WriteString(path)
		closeErr := tmp.Close()
		if err != nil {
			return personalBinding{}, err
		}
		if closeErr != nil {
			return personalBinding{}, closeErr
		}
		if err = os.Rename(tmp.Name(), dst); err != nil {
			return personalBinding{}, err
		}
	}
	if effects {
		l.binding.SFXPath, l.effects = path, files
	} else {
		l.binding.Path, l.primary = path, files
	}
	if save {
		l.loaded = true
	}
	if !l.retry.IsZero() {
		l.loaded = false
		l.retry = time.Time{}
	}
	l.binding.Warning = ""
	l.reindex()
	return l.binding, nil
}

func (m *MusicLib) searchPersonal(query, kind string, page, size int) (MusicPage, bool) {
	m.loadPersonal()
	l := &m.personal
	l.mu.RLock()
	defer l.mu.RUnlock()
	kept := m.keptFor(query, kind)
	if l.binding.Path == "" && l.binding.SFXPath == "" && len(l.binding.Collections) == 0 && kind != "local" && len(kept) == 0 {
		return MusicPage{}, false
	}
	pg := MusicPage{Items: []MusicItem{}, Meta: map[string]any{}, Page: page}
	if l.err != nil {
		pg.Meta["error"] = l.err.Error()
		if len(kept) == 0 {
			return pg, true
		}
	}
	notes, _ := m.sfxNotes()
	match := sfxMatch(query, nil)
	for _, part := range [][]personalEntry{kept, l.files} {
		for _, f := range part {
			blob := f.blob
			if note, ok := notes[f.item.ID]; ok {
				f.item.Tags = note.Tags
				f.item.SyncUs = note.SyncUs
				blob += " " + strings.ToLower(strings.Join(note.Tags, " ")+" "+note.Description)
			}
			if (kind == "音乐" || kind == "音效") && f.item.Kind != kind || !match(nil, blob) {
				continue
			}
			if pg.Total >= (page-1)*size && len(pg.Items) < size {
				pg.Items = append(pg.Items, f.item)
			}
			pg.Total++
		}
	}
	return pg, true
}

func (m *MusicLib) localPath(id, name, kind string) (string, error) {
	m.loadPersonal()
	l := &m.personal
	l.mu.RLock()
	defer l.mu.RUnlock()
	var f personalEntry
	if i, ok := l.ids[id]; ok {
		f = l.files[i]
	} else if i := slices.IndexFunc(m.keptEntries(), func(x personalEntry) bool { f = x; return x.item.ID == id }); i < 0 {
		return "", errors.New("个人库已变化，请重新选择音频")
	}
	if name != "" && f.item.Name != name || kind != "" && kind != "local" && f.item.Kind != kind {
		return "", errors.New("音频信息已变化，请重新规划")
	}
	if !checkPersonalParent(f.root, f.path, map[string]bool{}) {
		return "", errors.New("音频目录已变化，请重新扫描")
	}
	fi, err := os.Lstat(f.path)
	if err != nil || !fi.Mode().IsRegular() || musicLink(fi) || fi.Size() == 0 {
		return "", errors.New("音频当前不可用，请检查目录或共享盘后重新扫描")
	}
	return f.path, nil
}
