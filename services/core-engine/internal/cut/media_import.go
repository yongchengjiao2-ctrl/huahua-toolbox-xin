package cut

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
)

type ImportFailure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
	// Folder：本来要放进素材面板的哪个文件夹，重试时放回原位
	Folder string `json:"folder,omitempty"`
}

// ImportItem 指定放进哪个文件夹的单个文件，重试失败的素材时用。
type ImportItem struct {
	Path   string `json:"path"`
	Folder string `json:"folder"`
}

type ImportRequest struct {
	Paths  []string     // 文件或文件夹
	Folder string       // 放进素材面板的哪个文件夹
	Items  []ImportItem // 重试
	Batch  string       // 界面给的编号，随进度事件带回
}

type ImportResult struct {
	Project  *Project
	Imported []*Media
	Failed   []ImportFailure
	Existing int      // Imported 里本来就在草稿里的
	Updated  []string // 其中文件内容换过、已经刷新的
}

// known 列出本来就在草稿里的素材编号，界面用来定位。
func (r *ImportResult) known() []string {
	out := []string{}
	for _, m := range r.Imported {
		if m.known {
			out = append(out, m.ID)
		}
	}
	return out
}

// ImportProgress 随 import.progress 事件推给界面。
type ImportProgress struct {
	Batch string `json:"batch"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Name  string `json:"name,omitempty"`
}

// importItem：要导入的一个文件，以及它在素材面板里的文件夹和（复制模式下）相对路径。
type importItem struct {
	path, folder, rel string
}

func joinFolder(a, b string) string { return cleanFolder(path.Join(a, b)) }

// ImportPaths 探测文件，登记为草稿素材（导入到素材面板最外层）。
func (e *Engine) ImportPaths(ctx context.Context, projectID string, actor Actor, paths []string) (*Project, []*Media, []ImportFailure, error) {
	return e.ImportPathsTo(ctx, projectID, actor, paths, "")
}

// ImportPathsTo 导入到素材面板的某个文件夹。
func (e *Engine) ImportPathsTo(ctx context.Context, projectID string, actor Actor, paths []string, folder string) (*Project, []*Media, []ImportFailure, error) {
	r, err := e.Import(ctx, projectID, actor, ImportRequest{Paths: paths, Folder: folder})
	return r.Project, r.Imported, r.Failed, err
}

// Import 导入素材。导入的文件夹会保留成同名文件夹（含子文件夹结构），里面一个素材都没导进来的不建。
// 默认直接引用原位置的文件；设置里开了「导入时复制一份」就先复制到素材目录再登记。
func (e *Engine) Import(ctx context.Context, projectID string, actor Actor, in ImportRequest) (res ImportResult, err error) {
	outside := actor.Kind == "ui" || actor.Kind == "mcp"
	e.mu.Lock()
	projectID = e.resolveID(projectID) // 先认准草稿：导入要花时间，中途可能切到别的草稿
	if outside {
		err = e.importBusyLocked(projectID, actor)
	}
	e.mu.Unlock()
	if err != nil {
		return
	}
	now, err := e.GetProject(projectID)
	if err != nil {
		return
	}
	files := listImport(in, &res)
	if len(files) == 0 {
		if len(res.Failed) == 1 {
			err = errors.New(res.Failed[0].Error)
		} else {
			err = errors.New("没有可导入的文件")
		}
		return
	}
	copyDir := ""
	if e.GetSettings().MediaCopy && outside {
		copyDir = e.mediaCopyDir(now.Name)
	}
	report := func(done int, name string) {
		if in.Batch != "" {
			e.Hub.Publish(Event{Type: "import.progress", ProjectID: projectID, Data: ImportProgress{in.Batch, done, len(files), name}})
		}
	}
	for i, it := range files {
		report(i, filepath.Base(it.path))
		m, ferr := e.importOne(ctx, it, copyDir)
		if err = ctx.Err(); err != nil {
			return ImportResult{}, err
		}
		if ferr != nil {
			res.Failed = append(res.Failed, ImportFailure{Path: it.path, Error: ferr.Error(), Folder: it.folder})
			continue
		}
		res.Imported = append(res.Imported, m)
	}
	report(len(files), "")
	if len(res.Imported) == 0 {
		err = errors.New("全部文件导入失败")
		if len(res.Failed) == 1 {
			err = errors.New(res.Failed[0].Error)
		}
		return
	}
	p, err := e.register(ctx, projectID, actor, res.Imported, outside)
	if err != nil {
		return
	}
	for _, m := range res.Imported {
		if m.known {
			res.Existing++
		}
		if m.renewed {
			res.Updated = append(res.Updated, m.ID)
			e.renewAnalysis(projectID, m.ID)
		}
	}
	res.Project = p
	if e.AutoAnalyze && actor.Kind != "agent" {
		ids := make([]string, 0, len(res.Imported))
		for _, m := range res.Imported {
			if a := e.analysisOf(p.ID, m.ID); !m.known || m.renewed || a == nil || a.Status != "done" {
				ids = append(ids, m.ID)
			}
		}
		if len(ids) > 0 {
			_, _ = e.StartAnalysis(p.ID, ids, false)
		}
	}
	if p.Cover == "" {
		pickCover(p)
		if p.Cover != "" {
			e.SetCover(p.ID, p.Cover)
		}
	}
	return
}

// register：人和外部工具导入时，识别期间计划开始了就直接说明，不等。计划可能一直暂停着，等下去这次导入就不会返回。
func (e *Engine) register(ctx context.Context, projectID string, actor Actor, items []*Media, outside bool) (*Project, error) {
	if !outside {
		return e.AddMedia(projectID, actor, items)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.importBusyLocked(projectID, actor); err != nil {
		return nil, err
	}
	if err := e.awaitTurnLocked(ctx, projectID, actor); err != nil {
		return nil, err
	}
	return e.addMediaLocked(projectID, actor, items, nil)
}

var errTooSlow = errors.New("读取太久没有反应。网络盘或移动硬盘可能断开了，请先确认能打开，再重试")

const fileLimit = 90 * time.Second

// limited 给一步读盘操作设时限：断开的网络盘会让系统调用一直不返回，不能连累后面的导入。
func limited[T any](ctx context.Context, d time.Duration, f func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	type reply struct {
		v   T
		err error
	}
	ch := make(chan reply, 1)
	go func() {
		v, err := f(ctx)
		ch <- reply{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		var none T
		return none, errTooSlow
	}
}

// listImport 把文件夹展开成文件；打不开的、里面没有素材的记进失败清单。
func listImport(in ImportRequest, res *ImportResult) (files []importItem) {
	items := make([]ImportItem, 0, len(in.Paths)+len(in.Items))
	for _, p := range in.Paths {
		items = append(items, ImportItem{Path: p, Folder: in.Folder})
	}
	retry := len(items) // 后面的是重试
	for i, it := range append(items, in.Items...) {
		p, folder := strings.TrimSpace(it.Path), cleanFolder(it.Folder)
		if p == "" {
			continue
		}
		miss := func(why string) {
			res.Failed = append(res.Failed, ImportFailure{Path: p, Error: why, Folder: folder})
		}
		if !networkPath(p) {
			abs, err := filepath.Abs(p)
			if err != nil {
				miss("路径无效")
				continue
			}
			p = abs
		}
		base := filepath.Base(p)
		if st, err := os.Stat(p); err != nil || !st.IsDir() { // 打不开的交给探测说明原因
			rel := base
			if i >= retry {
				rel = path.Join(folder, base) // 复制模式：放回原来的层级
			}
			files = append(files, importItem{p, folder, rel})
			continue
		}
		found, other, err := scanMedia(p)
		switch {
		case err != nil:
			miss("文件夹打不开：" + fileReason(p, err))
		case len(found) == 0 && other > 0:
			miss(fmt.Sprintf("文件夹里的 %d 个文件都不是能导入的视频、图片或音频", other))
		case len(found) == 0:
			miss("文件夹是空的")
		case len(found) >= maxFolderMedia:
			miss(fmt.Sprintf("文件夹太大，只导入了前 %d 个素材，其余请分开导入", maxFolderMedia))
		}
		for _, f := range found {
			rel, _ := filepath.Rel(p, f)
			rel = filepath.ToSlash(rel)
			files = append(files, importItem{f, joinFolder(folder, path.Join(base, path.Dir(rel))), path.Join(base, rel)})
		}
	}
	return
}

func (e *Engine) importOne(ctx context.Context, it importItem, copyDir string) (*Media, error) {
	stat := func(context.Context) (os.FileInfo, error) { return os.Stat(it.path) }
	before, err := limited(ctx, fileLimit, stat)
	if err != nil {
		if errors.Is(err, errTooSlow) {
			return nil, err
		}
		return nil, errors.New(fileReason(it.path, err))
	}
	if why := unusable(it.path, before); why != "" {
		return nil, errors.New(why)
	}
	src := it.path
	if copyDir != "" {
		if src, err = copyInto(it.path, copyDir, it.rel); err != nil {
			return nil, errors.New("没有复制成功：" + fileReason(it.path, err))
		}
	}
	m, err := limited(ctx, fileLimit, func(ctx context.Context) (*Media, error) { return e.probe(ctx, src) })
	if err != nil {
		if errors.Is(err, errTooSlow) {
			return nil, err
		}
		return nil, errors.New(probeReason(it.path, err, e.uploadRel(it.path) != ""))
	}
	// 读的过程中文件还在变：时长和画面都不可靠
	if after, err := os.Stat(it.path); err == nil && after.Size() != before.Size() {
		return nil, errors.New(stillWriting)
	}
	m.Stamp = fmt.Sprintf("%d:%d", before.Size(), before.ModTime().UnixMilli())
	made := fileTime(before) // 复制模式下也记原文件的
	m.MadeAt, m.MadeByMod = made.At, made.ByMod
	m.Folder = it.folder
	if copyDir != "" {
		m.Note = "原文件：" + it.path
	}
	return m, nil
}

var errNoFFmpeg = errors.New("没有找到 FFmpeg，识别不了素材。请重新打开花花剪辑；还不行就重新安装花花工具箱")

// toolReady：首次启动时 FFmpeg 可能还没解压好，升级以后原来的路径也会失效，所以每次都确认文件还在。
func toolReady(tc editing.FFmpegToolchain) bool {
	for _, p := range []string{tc.FFmpegPath, tc.FFprobePath} {
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			return false
		}
	}
	return tc.Available
}

func (e *Engine) probe(ctx context.Context, path string) (*Media, error) {
	if !toolReady(e.FFmpeg) {
		if tc := editing.DiscoverFFmpeg(e.DataDir); tc.Available {
			e.FFmpeg = tc
		}
	}
	tc := e.FFmpeg
	if !tc.Available {
		return nil, errNoFFmpeg
	}
	pm, err := editing.ProbeMediaFile(ctx, tc, path)
	if err != nil && ctx.Err() == nil && !e.probed.Load() {
		// 刚装好第一次运行 ffprobe，杀毒软件可能还在扫描它，会超时一次
		pm, err = editing.ProbeMediaFile(ctx, tc, path)
	}
	if err != nil {
		return nil, err
	}
	e.probed.Store(true)
	w, h := editing.DisplaySize(pm.Width, pm.Height, pm.Turn)
	return &Media{ID: newID("m"), Name: pm.Name, Path: path, Kind: pm.Kind, DurationUs: pm.DurationUs, Width: w, Height: h, HasAudio: pm.HasAudio, Source: "local"}, nil
}

// ---------- 失败原因 ----------

const stillWriting = "文件还在写入或没有拷完，等它写完再重试"

// unusable：不用探测就知道导不了的。
func unusable(p string, st os.FileInfo) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".gif":
		return "暂不支持 GIF 动图，请先转成 mp4"
	case ".heic", ".tif", ".tiff":
		return "暂不支持 HEIC 和 TIFF 图片，请先转成 jpg 或 png"
	}
	if !mediaExts[strings.ToLower(filepath.Ext(p))] {
		return "不支持这种格式。可以导入常见的视频、图片和音频"
	}
	if st.Size() == 0 {
		return "文件是空的，可能还没有拷完或下载完"
	}
	return ""
}

// fileReason 把系统错误说成人话。
func fileReason(p string, err error) string {
	switch {
	case fileInUse(err):
		return "文件正被别的程序占用，可能还在写入。等它写完再重试"
	case errors.Is(err, os.ErrPermission):
		return "没有权限读取，请检查文件夹权限"
	case networkPath(p):
		return "网络位置连不上，或文件已经移走。请先在资源管理器里确认能打开，再重试"
	case errors.Is(err, os.ErrNotExist):
		return "找不到这个文件，可能已经移动、改名，或所在的磁盘没有连接"
	}
	return "文件读不出来，请先确认它能正常打开，再重试"
}

// probeReason：staged 是浏览器里刚读入的副本，修改时间总是现在，不能当成还在写入。
func probeReason(p string, err error, staged bool) string {
	if errors.Is(err, errNoFFmpeg) {
		return err.Error()
	}
	st, serr := os.Stat(p)
	if serr != nil {
		return fileReason(p, serr)
	}
	if cloudOnly(p) {
		return "文件还在网盘云端，没有下载到这台电脑。请在资源管理器里右键它，选「始终保留在此设备上」，下载完再重试"
	}
	f, oerr := os.Open(p)
	if oerr != nil {
		return fileReason(p, oerr)
	}
	f.Close()
	if !staged && time.Since(st.ModTime()) < 30*time.Second {
		return stillWriting
	}
	if networkPath(p) {
		return "从网络位置读取太慢或中断了，请重试；还不行就先拷到这台电脑"
	}
	switch s := err.Error(); {
	case strings.Contains(s, "画面轨"):
		return "这个视频文件里没有画面"
	case strings.Contains(s, "音轨"):
		return "这个音频文件里没有声音"
	}
	return "文件损坏或编码不支持，请先确认它能正常播放"
}

const maxFolderMedia = 2000

// scanMedia 递归找出文件夹里的素材（跳过隐藏目录），按路径排序；other 是另外有多少个别的文件。
func scanMedia(dir string) (out []string, other int, err error) {
	root := dir
	// WalkDir 不跟随起点本身是链接的情况（快捷链接、挂到文件夹的磁盘），先换成真实位置
	if real, rerr := filepath.EvalSymlinks(dir); rerr == nil {
		root = real
	}
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if !mediaExts[strings.ToLower(filepath.Ext(name))] {
			other++
			return nil
		}
		if rel, rerr := filepath.Rel(root, p); rerr == nil {
			p = filepath.Join(dir, rel)
		}
		if out = append(out, p); len(out) >= maxFolderMedia {
			return filepath.SkipAll
		}
		return nil
	})
	slices.Sort(out)
	return
}

func mediaInDir(dir string) []string {
	out, _, _ := scanMedia(dir)
	return out
}
