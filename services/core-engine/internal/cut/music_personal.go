package cut

import (
	"errors"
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
	Path  string `json:"path"`
	Count int    `json:"count"`
	Kept  int    `json:"kept"` // 「生成的声音」里有几个，没绑定文件夹时也列得出来
}
type personalEntry struct {
	item       MusicItem
	path, blob string
}
type personalLibrary struct {
	scan    sync.Mutex
	loaded  bool
	retry   time.Time
	mu      sync.RWMutex
	binding personalBinding
	files   []personalEntry
	ids     map[string]int
	err     error
}

func (s *Server) registerMusicBind(api func(string, http.HandlerFunc)) {
	api("GET /api/cut/music/bind", func(w http.ResponseWriter, r *http.Request) {
		m := s.E.Music
		m.loadPersonal()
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
		}
		if !readJSON(w, r, &a) {
			return
		}
		if a.Path == nil {
			reply(w, nil, errors.New("缺少目录路径"))
			return
		}
		m := s.E.Music
		m.loadPersonal()
		if a.Preview {
			// 探测新文件夹不改变当前 MCP 正在使用的索引。
			info, err := newMusicLib(s.E).bindPersonal(*a.Path, false)
			reply(w, info, err)
			return
		}
		info, err := m.bindPersonal(*a.Path, true)
		info.Kept = len(m.keptEntries())
		reply(w, info, err)
	})
}

func (m *MusicLib) personalConfig() string {
	return filepath.Join(m.e.DataDir, "personal-music-path.txt")
}
func (m *MusicLib) loadPersonal() {
	l := &m.personal
	l.scan.Lock()
	defer l.scan.Unlock()
	if l.loaded && (l.retry.IsZero() || time.Now().Before(l.retry)) {
		return
	}
	l.loaded = true
	b, err := os.ReadFile(m.personalConfig())
	if os.IsNotExist(err) {
		return
	}
	path := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
	if err == nil {
		_, err = m.scanPersonal(path, false)
	}
	if err == nil {
		l.retry = time.Time{}
		return
	}
	// A share may still be reconnecting immediately after login. Keep the
	// binding and allow the next library request to refresh it.
	l.retry = time.Now().Add(10 * time.Second)
	l.mu.Lock()
	l.binding.Path = path
	l.err = err
	l.mu.Unlock()
}

// Only the folder explicitly picked by the user may be indexed, including
// accessible UNC shares and mapped drives. Never discover shares automatically.
func verifyLocal(path string) error {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//./") {
		return errors.New("请从文件夹选择器指定完整路径")
	}
	_, err := os.Stat(path)
	return err
}

func personalKind(name string, tags []string, size int64) string {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(name)), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if containsSound(parts[i], []string{"音效", "拟音", "环境声", "sfx", "foley", "sound effect"}) {
			return "音效"
		}
		if containsSound(parts[i], []string{"音乐", "配乐", "bgm", "music", "score", "伴奏", "歌曲"}) {
			return "音乐"
		}
	}
	if len(tags) > 0 || size < 1500000 {
		return "音效"
	}
	return "音乐"
}

func (m *MusicLib) bindPersonal(path string, save bool) (personalBinding, error) {
	l := &m.personal
	l.scan.Lock()
	defer l.scan.Unlock()
	info, err := m.scanPersonal(path, save)
	if save && err == nil {
		l.loaded = true
		l.retry = time.Time{}
	}
	return info, err
}
func (m *MusicLib) scanPersonal(path string, save bool) (personalBinding, error) {
	path = strings.TrimSpace(path)
	var files []personalEntry
	ids := map[string]int{}
	if path != "" {
		if err := verifyLocal(path); err != nil {
			return personalBinding{}, err
		}
		path = filepath.Clean(path)
		root := path
		if info, err := os.Lstat(root); err != nil {
			return personalBinding{}, err
		} else if musicLink(info) {
			root, err = filepath.EvalSymlinks(path)
			if err != nil {
				return personalBinding{}, err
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
			ids[item.ID] = len(files)
			files = append(files, personalEntry{item, file, strings.ToLower(rel + " " + strings.Join(tags, " "))})
			return nil
		})
		if err != nil {
			return personalBinding{}, err
		}
	}
	if save && path != "" && len(files) == 0 {
		return personalBinding{}, errors.New("该目录及子目录没有可用音频，请重新选择")
	}
	l := &m.personal
	l.mu.Lock()
	defer l.mu.Unlock()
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
		if err = os.Rename(tmp.Name(), m.personalConfig()); err != nil {
			return personalBinding{}, err
		}
	}
	l.binding = personalBinding{Path: path, Count: len(files)}
	l.files, l.ids, l.err = files, ids, nil
	return l.binding, nil
}

func (m *MusicLib) searchPersonal(query, kind string, page, size int) (MusicPage, bool) {
	m.loadPersonal()
	l := &m.personal
	l.mu.RLock()
	defer l.mu.RUnlock()
	kept := m.keptFor(query, kind)
	if l.binding.Path == "" && kind != "local" && len(kept) == 0 {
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
	for _, f := range slices.Concat(kept, l.files) {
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
	if err := verifyLocal(f.path); err != nil {
		return "", err
	}
	return f.path, nil
}
