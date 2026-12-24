package cut

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
)

type ImportFailure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// ImportPaths 探测文件，登记为草稿素材（导入到素材面板最外层）。
func (e *Engine) ImportPaths(ctx context.Context, projectID string, actor Actor, paths []string) (*Project, []*Media, []ImportFailure, error) {
	return e.ImportPathsTo(ctx, projectID, actor, paths, "")
}

// ImportPathsTo 导入到素材面板的某个文件夹。导入的文件夹会保留成同名文件夹（含子文件夹结构）。
// 默认直接引用原位置的文件；设置里开了「导入时复制一份」就先复制到素材目录再登记。
func (e *Engine) ImportPathsTo(ctx context.Context, projectID string, actor Actor, paths []string, folder string) (*Project, []*Media, []ImportFailure, error) {
	if actor.Kind == "ui" || actor.Kind == "mcp" {
		e.mu.Lock()
		pid := e.resolveID(projectID)
		err := e.planBusyLocked(pid)
		if actor.Kind == "mcp" && e.ownRunLocked(pid, actor.Name) {
			err = nil // 一边剪一边导入：先读素材，等自己的那几步做完再登记
		}
		e.mu.Unlock()
		if err != nil {
			return nil, nil, nil, err
		}
	}
	folder = cleanFolder(folder)
	var items []importItem
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		st, err := os.Stat(abs)
		if err != nil {
			items = append(items, importItem{abs, folder, filepath.Base(abs)}) // 交给探测报错
			continue
		}
		if st.IsDir() {
			base := filepath.Base(abs)
			for _, f := range mediaInDir(abs) {
				rel, _ := filepath.Rel(abs, f)
				rel = filepath.ToSlash(rel)
				items = append(items, importItem{f, joinFolder(folder, path.Join(base, path.Dir(rel))), path.Join(base, rel)})
			}
			items = append(items, importItem{"", joinFolder(folder, base), ""}) // 文件夹本身也建出来（哪怕是空的）
			continue
		}
		items = append(items, importItem{abs, folder, filepath.Base(abs)})
	}
	var dirs []string
	var files []importItem
	for _, it := range items {
		if it.path == "" {
			dirs = append(dirs, it.folder)
		} else {
			files = append(files, it)
		}
	}
	if len(files) == 0 {
		return nil, nil, nil, errors.New("没有可导入的文件")
	}
	copyMode := e.GetSettings().MediaCopy && (actor.Kind == "ui" || actor.Kind == "mcp")
	copyDir := ""
	if copyMode {
		if pr, err := e.GetProject(projectID); err == nil {
			copyDir = e.mediaCopyDir(pr.Name)
		} else {
			return nil, nil, nil, err
		}
	}
	var added []*Media
	var fails []ImportFailure
	for _, it := range files {
		src := it.path
		if copyMode {
			if _, err := os.Stat(src); err == nil {
				dst, err := copyInto(src, copyDir, it.rel)
				if err != nil {
					fails = append(fails, ImportFailure{Path: src, Error: err.Error()})
					continue
				}
				src = dst
			}
		}
		m, err := e.probe(ctx, src)
		if err != nil {
			fails = append(fails, ImportFailure{Path: it.path, Error: err.Error()})
			continue
		}
		m.Folder = it.folder
		if copyMode {
			m.Note = "原文件：" + it.path
		}
		added = append(added, m)
	}
	if len(added) == 0 {
		return nil, nil, fails, errors.New("全部文件导入失败")
	}
	p, err := e.AddMedia(projectID, actor, added, dirs...)
	if err != nil {
		return nil, nil, fails, err
	}
	if e.AutoAnalyze && actor.Kind != "agent" {
		ids := make([]string, 0, len(added))
		for _, m := range added {
			ids = append(ids, m.ID)
		}
		_, _ = e.StartAnalysis(p.ID, ids, false)
	}
	if p.Cover == "" {
		for _, m := range added {
			if m.Kind == "video" || m.Kind == "image" {
				e.SetCover(p.ID, m.ID)
				p.Cover = m.ID
				break
			}
		}
	}
	return p, added, fails, nil
}

func (e *Engine) probe(ctx context.Context, path string) (*Media, error) {
	tc := e.FFmpeg
	if !tc.Available {
		tc = editing.DiscoverFFmpeg(e.DataDir)
		e.FFmpeg = tc
	}
	if !tc.Available {
		return nil, errors.New("未找到 FFmpeg，无法识别素材")
	}
	pm, err := editing.ProbeMediaFile(ctx, tc, path)
	if err != nil {
		return nil, err
	}
	w, h := editing.DisplaySize(pm.Width, pm.Height, pm.Turn)
	return &Media{ID: newID("m"), Name: pm.Name, Path: path, Kind: pm.Kind, DurationUs: pm.DurationUs, Width: w, Height: h, HasAudio: pm.HasAudio, Source: "local"}, nil
}

func (e *Engine) cacheDir(projectID string) string {
	return filepath.Join(e.ProjectDir(projectID), "cache")
}

func (e *Engine) mediaFor(projectID, mediaID string) (*Media, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	m := p.FindMedia(mediaID)
	if m == nil {
		return nil, errors.New("素材不存在")
	}
	return m, nil
}

func cacheKey(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:8])
}

// Thumbnail 抽取 atUs 处的画面（jpg，按高度缩放），带磁盘缓存。
func (e *Engine) Thumbnail(ctx context.Context, projectID, mediaID string, atUs int64, height int) (string, error) {
	m, err := e.mediaFor(projectID, mediaID)
	if err != nil {
		return "", err
	}
	if m.Kind == "image" {
		return m.Path, nil
	}
	if m.Kind != "video" {
		return "", errors.New("音频没有画面")
	}
	if height <= 0 || height > 1080 {
		height = 180
	}
	atUs = max(0, min(atUs, m.DurationUs-1)) // 超出片尾的取最后一刻，不能取成开头
	// 量化到 0.25 秒，提高缓存命中
	atUs = atUs / (Second / 4) * (Second / 4)
	out := filepath.Join(e.cacheDir(projectID), "thumb", cacheKey(m.Path, fmt.Sprint(atUs), fmt.Sprint(height))+".jpg")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, seekTime(20*time.Second, m.DurationUs))
	defer cancel()
	tmp := strings.TrimSuffix(out, ".jpg") + "." + newID("t") + ".jpg" // 写完再改名：中途取消不会留下半张图
	defer os.Remove(tmp)
	for _, back := range []int64{0, Second / 2, 2 * Second} { // 声音比画面长时，片尾可能没有画面，往前找一点
		cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-ss", fmt.Sprintf("%.3f", float64(max(0, atUs-back))/1e6), "-i", m.Path,
			"-frames:v", "1", "-vf", fmt.Sprintf("scale=-2:%d", height), "-q:v", "4", "-y", tmp)
		hideWindow(cmd)
		if b, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("抽帧失败: %s", strings.TrimSpace(string(b)))
		}
		if _, err := os.Stat(tmp); err == nil {
			break
		}
	}
	if err := os.Rename(tmp, out); err != nil {
		if _, had := os.Stat(out); had != nil { // Windows 上别的请求可能刚写好并正在读
			return "", errors.New("抽帧失败，这一刻没有画面")
		}
	}
	return out, nil
}

func f32ToBytes(v []float32) []byte {
	b := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func bytesToF32(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}

var mediaExts = map[string]bool{
	".mp4": true, ".mov": true, ".mkv": true, ".avi": true, ".webm": true, ".m4v": true, ".flv": true, ".wmv": true, ".mts": true, ".m2ts": true, ".ts": true, ".3gp": true,
	".mp3": true, ".wav": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true, ".opus": true, ".wma": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".bmp": true, ".gif": true, ".heic": true, ".tif": true, ".tiff": true,
}

// mediaInDir 递归找出文件夹里的音视频和图片（跳过隐藏目录，最多 2000 个），按路径排序。
func mediaInDir(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != dir && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$")) {
				return filepath.SkipDir
			}
			return nil
		}
		if mediaExts[strings.ToLower(filepath.Ext(name))] && !strings.HasPrefix(name, ".") {
			out = append(out, p)
		}
		if len(out) >= 2000 {
			return filepath.SkipAll
		}
		return nil
	})
	sort.Strings(out)
	return out
}
