package cut

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The toolbox cache is metadata, not filesystem authority. Merely showing
// available collections never contacts a server in that cache. The editor
// remembers the specific collection and folder the user approved, not a
// blanket mapping of NAS servers. Only verified files under that folder may play.
type toolboxAudioItem struct {
	SourceRoot, RelativePath, FullPath, Kind string
	DurationSeconds                          float64
}
type toolboxAudioIndex struct {
	RootPath  string
	RootPaths []string
	Items     []toolboxAudioItem
}
type toolboxCollection struct {
	Source    string `json:"source"`
	Path      string `json:"path,omitempty"`
	Suggested string `json:"suggested,omitempty"`
	Indexed   int    `json:"indexed"`
	Count     int    `json:"count"`
	Missing   int    `json:"missing,omitempty"`
}
type toolboxApproval struct {
	Source string `json:"source"`
	Path   string `json:"path"`
	// IDs known to be absent at the last manual scan. The actual file is
	// checked again before decoding, previewing, or writing any selection.
	Missing []string `json:"missing,omitempty"`
}

func (m *MusicLib) toolboxConfig() string { return filepath.Join(m.e.DataDir, "personal-toolbox.json") }

func validMusicRoot(path string) bool {
	slash := filepath.ToSlash(path)
	return filepath.IsAbs(path) && !strings.HasPrefix(slash, "//.") && !strings.HasPrefix(slash, "//?") && !strings.ContainsAny(path, "\x00\r\n") && filepath.Clean(path) != "."
}

func toolboxAudioCache() string {
	if dir := os.Getenv("LOCALAPPDATA"); validMusicRoot(dir) && !strings.HasPrefix(filepath.ToSlash(dir), "//") {
		return filepath.Join(dir, "HuahuaToolbox", "音乐音效索引只读缓存.json")
	}
	return ""
}

func readToolboxAudio(file string) (*toolboxAudioIndex, error) {
	fi, err := os.Lstat(file)
	if err != nil || !fi.Mode().IsRegular() || musicLink(fi) || fi.Size() > 96<<20 {
		return nil, errors.New("本机没有可读的工具箱音乐索引，请在工具箱刷新索引，或直接绑定目录")
	}
	fd, err := os.Open(file)
	if err != nil {
		return nil, errors.New("无法打开工具箱音乐索引")
	}
	defer fd.Close()
	var idx toolboxAudioIndex
	b, err := io.ReadAll(io.LimitReader(fd, 96<<20))
	if err != nil || json.Unmarshal([]byte(strings.TrimPrefix(string(b), "\ufeff")), &idx) != nil || len(idx.Items) > 200000 {
		return nil, errors.New("工具箱索引未完整写入，请稍后刷新")
	}
	roots := map[string]bool{}
	for _, r := range append(idx.RootPaths, idx.RootPath) {
		if validMusicRoot(r) {
			roots[strings.ToLower(filepath.Clean(r))] = true
		}
	}
	// Do not accept arbitrary FullPath values or roots hidden inside items.
	idx.Items = slices.DeleteFunc(idx.Items, func(v toolboxAudioItem) bool {
		return !roots[strings.ToLower(filepath.Clean(v.SourceRoot))] || !safeToolboxItem(v)
	})
	return &idx, nil
}

func safeToolboxItem(v toolboxAudioItem) bool {
	rel := v.RelativePath
	if !filepath.IsLocal(rel) || strings.ContainsAny(rel, ":\x00\r\n") || filepath.Clean(rel) != rel || !audioExts[strings.ToLower(filepath.Ext(rel))] {
		return false
	}
	if v.FullPath != "" && !strings.EqualFold(filepath.Clean(v.FullPath), filepath.Join(v.SourceRoot, rel)) {
		return false
	}
	// Windows aliases are not distinct children of the approved folder.
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.TrimRight(part, " .") != part {
			return false
		}
	}
	return v.Kind == "音乐" || v.Kind == "音效" || v.Kind == "待识别"
}

// A NAS can move to a new host. Offer the same relative directory on an
// already bound volume, but never automatically probe that location.
func movedAudioFolder(source, bound string) string {
	a, b := filepath.VolumeName(source), filepath.VolumeName(bound)
	if a == "" || b == "" || strings.EqualFold(a, b) || !strings.HasPrefix(filepath.ToSlash(a), "//") || !strings.HasPrefix(filepath.ToSlash(b), "//") {
		return ""
	}
	_, old, ok := strings.Cut(strings.TrimPrefix(filepath.ToSlash(a), "//"), "/")
	_, now, ok2 := strings.Cut(strings.TrimPrefix(filepath.ToSlash(b), "//"), "/")
	if !ok || !ok2 || old == "" || !strings.EqualFold(old, now) {
		return ""
	}
	rel, err := filepath.Rel(a+string(filepath.Separator), source)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return ""
	}
	return filepath.Join(b+string(filepath.Separator), rel)
}

func (m *MusicLib) toolboxChoices() ([]toolboxCollection, error) {
	idx, err := readToolboxAudio(toolboxAudioCache())
	if err != nil {
		return nil, err
	}
	m.personal.mu.RLock()
	active := m.personal.binding.Collections
	bound := m.personal.binding.Path
	m.personal.mu.RUnlock()
	counts := map[string]int{}
	for _, v := range idx.Items {
		counts[v.SourceRoot]++
	}
	out := slices.Clone(active)
	for i, c := range out {
		out[i].Indexed = counts[c.Source]
		delete(counts, c.Source)
	}
	for root, n := range counts {
		out = append(out, toolboxCollection{Source: root, Indexed: n, Suggested: movedAudioFolder(root, bound)})
	}
	slices.SortFunc(out, func(a, b toolboxCollection) int { return strings.Compare(a.Source, b.Source) })
	return out, nil
}

func (m *MusicLib) readApprovals() ([]toolboxApproval, error) {
	b, err := os.ReadFile(m.toolboxConfig())
	if os.IsNotExist(err) {
		return nil, nil
	}
	var a []toolboxApproval
	if err != nil || len(b) > 24<<20 || json.Unmarshal(b, &a) != nil || len(a) > 24 {
		return nil, errors.New("工具箱音频目录配置损坏，请重新接入")
	}
	return a, nil
}

// Reject symlinks, junctions and directory substitution after the scan.
// The cache is scoped to one lookup. Stage, audition and commit all recheck.
func checkPersonalParent(root, file string, checked map[string]bool) bool {
	if !validMusicRoot(root) {
		return false
	}
	dir := filepath.Dir(file)
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) || strings.Count(filepath.ToSlash(rel), "/") > 128 {
		return false
	}
	if v, ok := checked[dir]; ok {
		return v
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || musicLink(fi) {
		checked[dir] = false
		return false
	}
	if strings.EqualFold(dir, root) {
		checked[dir] = true
		return true
	}
	// Cache successful child directories only after their parents pass.
	parent := filepath.Dir(dir)
	if parent == dir {
		return false
	}
	ok := checkPersonalParent(root, dir, checked)
	checked[dir] = ok
	return ok
}

func collectToolbox(ctx context.Context, idx *toolboxAudioIndex, approved []toolboxApproval, scan bool) ([]toolboxCollection, []personalEntry, error) {
	var roots []toolboxCollection
	var items []personalEntry
	for k, b := range approved {
		if !validMusicRoot(b.Path) || !validMusicRoot(b.Source) {
			return nil, nil, errors.New("请重新选择工具箱音乐目录")
		}
		c := toolboxCollection{Source: b.Source, Path: b.Path}
		missing := map[string]bool{}
		if !scan {
			for _, id := range b.Missing {
				missing[id] = true
			}
		}
		checked := map[string]bool{}
		folders := map[string]map[string]bool{}
		for _, v := range idx.Items {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			if !strings.EqualFold(v.SourceRoot, b.Source) {
				continue
			}
			c.Indexed++
			rel := v.RelativePath
			file := filepath.Join(b.Path, rel)
			id := "local_" + cacheKey(file)
			if scan {
				folder := filepath.Dir(file)
				names, ok := folders[folder]
				if !ok {
					names = map[string]bool{}
					if checkPersonalParent(b.Path, file, checked) {
						entries, err := os.ReadDir(folder)
						if err == nil {
							for _, d := range entries {
								if d.IsDir() || !audioExts[strings.ToLower(filepath.Ext(d.Name()))] {
									continue
								}
								if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() && !musicLink(fi) && fi.Size() > 0 {
									names[strings.ToLower(d.Name())] = true
								}
							}
						}
					}
					folders[folder] = names
				}
				if !names[strings.ToLower(filepath.Base(file))] {
					missing[id] = true
				}
			}
			if missing[id] {
				c.Missing++
				continue
			}
			name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
			tags := autoSFXTags(rel)
			folder := filepath.Dir(rel)
			if folder == "." {
				folder = filepath.Base(b.Path)
			}
			kind := v.Kind
			if kind == "待识别" {
				if inferred := namedSoundKind(rel); inferred != "" {
					kind = inferred
				}
			}
			item := MusicItem{ID: id, Name: name, Kind: kind, Tags: tags, DurationSec: v.DurationSeconds, Category: folder, Source: "library"}
			items = append(items, personalEntry{item, file, strings.ToLower(rel + " " + strings.Join(tags, " ")), b.Path})
			c.Count++
		}
		if scan {
			approved[k].Missing = nil
			for id := range missing {
				approved[k].Missing = append(approved[k].Missing, id)
			}
			slices.Sort(approved[k].Missing)
		}
		roots = append(roots, c)
	}
	return roots, items, nil
}

func (m *MusicLib) saveCollectionRoots(a []toolboxApproval) error {
	f, err := os.CreateTemp(m.e.DataDir, ".toolbox-audio-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(a)
	closed := f.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	return os.Rename(f.Name(), m.toolboxConfig())
}

func (m *MusicLib) loadCollections(ctx context.Context, scan bool) ([]toolboxCollection, []personalEntry, string) {
	a, err := m.readApprovals()
	if err != nil {
		return nil, nil, err.Error()
	}
	if len(a) == 0 {
		return nil, nil, ""
	}
	idx, err := readToolboxAudio(toolboxAudioCache())
	if err != nil {
		var collections []toolboxCollection
		for _, v := range a {
			collections = append(collections, toolboxCollection{Source: v.Source, Path: v.Path})
		}
		return collections, nil, err.Error()
	}
	roots, entries, err := collectToolbox(ctx, idx, a, scan)
	if err != nil {
		return nil, nil, err.Error()
	}
	if scan && ctx.Err() == nil {
		if err = m.saveCollectionRoots(a); err != nil {
			return roots, entries, "未能保存工具箱目录核验结果"
		}
	}
	return roots, entries, ""
}

func (m *MusicLib) bindCollection(ctx context.Context, source, path string) (personalBinding, error) {
	l := &m.personal
	l.scan.Lock()
	defer l.scan.Unlock()
	a, err := m.readApprovals()
	if err != nil {
		return personalBinding{}, err
	}
	a = slices.DeleteFunc(a, func(v toolboxApproval) bool { return strings.EqualFold(source, v.Source) })
	if path != "" {
		if !validMusicRoot(path) || !validMusicRoot(source) || len(a) >= 24 {
			return personalBinding{}, errors.New("请检查目录和已接入的库数量")
		}
		idx, err := readToolboxAudio(toolboxAudioCache())
		if err != nil {
			return personalBinding{}, err
		}
		b := []toolboxApproval{{Source: source, Path: filepath.Clean(path)}}
		roots, entries, err := collectToolbox(ctx, idx, b, true)
		if err != nil {
			return personalBinding{}, err
		}
		if len(entries) == 0 || len(roots) != 1 {
			return personalBinding{}, errors.New("找不到与索引对应的声音。请检查共享盘，或重选相同的根目录")
		}
		a = append(a, b[0])
	}
	if ctx.Err() != nil {
		return personalBinding{}, ctx.Err()
	}
	if err = m.saveCollectionRoots(a); err != nil {
		return personalBinding{}, err
	}
	roots, entries, problem := m.loadCollections(ctx, false)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.binding.Collections, l.indexed = roots, entries
	l.binding.IndexWarning = problem
	l.reindex()
	return l.binding, nil
}

func (s *Server) registerMusicCollections(api func(string, http.HandlerFunc)) {
	api("GET /api/cut/music/collections", func(w http.ResponseWriter, r *http.Request) {
		m := s.E.Music
		m.loadPersonal()
		choices, err := m.toolboxChoices()
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]any{"collections": choices}, nil)
	})
	api("POST /api/cut/music/collections", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Source string
			Path   *string
		}
		if !readJSON(w, r, &a) {
			return
		}
		if a.Source == "" || a.Path == nil {
			reply(w, nil, errors.New("请选择要接入的工具箱目录"))
			return
		}
		m := s.E.Music
		m.loadPersonal()
		info, err := m.bindCollection(r.Context(), a.Source, *a.Path)
		info.Kept = len(m.keptEntries())
		reply(w, info, err)
	})
	// A large personal library should not require hundreds of 40-item
	// requests, each one rescanning every item in the collection.
	api("GET /api/cut/music/local-list", func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 || page > 100000 {
			page = 1
		}
		pg, _ := s.E.Music.searchPersonal(r.URL.Query().Get("q"), "local", page, 1200)
		writeJSON(w, 200, pg)
	})
}
