package creation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bodgit/sevenzip"
)

// ============================================================================
// VSR one-click install (upstream YaoFANGUK/video-subtitle-remover Windows QPT
// packages) + preset collection (2D / 3D × 快速 / 均衡 / 精细).
// ============================================================================

const vsrUpstreamRepo = "YaoFANGUK/video-subtitle-remover"

// VSRInstallStatus is the progress of the background install job.
type VSRInstallStatus struct {
	State      string  `json:"state"` // idle | resolving | downloading | extracting | done | error
	Variant    string  `json:"variant"`
	Version    string  `json:"version"`
	BytesDone  int64   `json:"bytesDone"`
	BytesTotal int64   `json:"bytesTotal"`
	Progress   float64 `json:"progress"` // 0..100
	Message    string  `json:"message"`
	Dir        string  `json:"dir"`
	// TargetDir 本次安装用户选择的位置；DefaultDir 未选择时的默认位置（界面里展示给用户）。
	TargetDir  string `json:"targetDir,omitempty"`
	DefaultDir string `json:"defaultDir,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
}

var (
	vsrJobMu  sync.Mutex
	vsrJob    = VSRInstallStatus{State: "idle"}
	vsrCancel context.CancelFunc
)

func vsrSetStatus(fn func(st *VSRInstallStatus)) {
	vsrJobMu.Lock()
	fn(&vsrJob)
	if vsrJob.BytesTotal > 0 {
		p := float64(vsrJob.BytesDone) * 100 / float64(vsrJob.BytesTotal)
		if p > 100 {
			p = 100
		}
		vsrJob.Progress = float64(int(p*10)) / 10
	}
	vsrJobMu.Unlock()
}

// VSRInstallState returns a snapshot of the install job.
func (s *Service) VSRInstallState() VSRInstallStatus {
	vsrJobMu.Lock()
	st := vsrJob
	vsrJobMu.Unlock()
	st.DefaultDir = vsrComponentsBase(s)
	return st
}

// vsrInstallBase 把用户选择的目录变成实际安装根目录：始终放进单独的 HuahuaComponents 子目录，
// 避免直接把几 GB 文件散落在盘符根目录。
func vsrInstallBase(s *Service, targetDir string) (string, error) {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return vsrComponentsBase(s), nil
	}
	if !filepath.IsAbs(targetDir) {
		return "", fmt.Errorf("%w: 安装位置必须是完整路径", ErrCreationBadInput)
	}
	clean := filepath.Clean(targetDir)
	if !strings.EqualFold(filepath.Base(clean), "HuahuaComponents") {
		clean = filepath.Join(clean, "HuahuaComponents")
	}
	return clean, nil
}

var vsrVariants = []string{"nvidia-cuda-12.8", "nvidia-cuda-12.6", "nvidia-cuda-11.8", "directml", "cpu"}

// detectVSRVariant picks the upstream package that fits this machine's GPU.
func detectVSRVariant() string {
	if runtime.GOOS != "windows" {
		return "cpu"
	}
	out, err := exec.Command("nvidia-smi", "--query-gpu=compute_cap", "--format=csv,noheader").Output()
	if err == nil {
		best := 0.0
		for _, line := range strings.Split(string(out), "\n") {
			if v, err := strconv.ParseFloat(strings.TrimSpace(line), 64); err == nil && v > best {
				best = v
			}
		}
		if best >= 12.0 {
			return "nvidia-cuda-12.8" // RTX 50 series (Blackwell)
		}
		if best > 0 {
			return "nvidia-cuda-11.8"
		}
	}
	return "directml"
}

func vsrComponentsBase(s *Service) string {
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		return filepath.Join(localApp, "HuahuaToolbox", "Components")
	}
	return filepath.Join(filepath.Dir(s.stateDir), "Components")
}

type ghAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type ghRelease struct {
	TagName string    `json:"tag_name"`
	Assets  []ghAsset `json:"assets"`
}

var vsrPartRe = regexp.MustCompile(`\.7z(\.(\d{3}))?$`)

// pickVSRAssets returns the asset (or ordered volume list) for a variant.
func pickVSRAssets(rels []ghRelease, variant string) (string, []ghAsset) {
	needle := "-windows-" + variant + ".7z"
	for _, rel := range rels {
		var parts []ghAsset
		for _, a := range rel.Assets {
			if strings.Contains(a.Name, needle) && vsrPartRe.MatchString(a.Name) {
				parts = append(parts, a)
			}
		}
		if len(parts) == 0 {
			continue
		}
		// Prefer a single .7z when present, otherwise ordered .7z.001/.002...
		for _, p := range parts {
			if strings.HasSuffix(p.Name, ".7z") {
				return rel.TagName, []ghAsset{p}
			}
		}
		sort.Slice(parts, func(i, j int) bool { return parts[i].Name < parts[j].Name })
		return rel.TagName, parts
	}
	return "", nil
}

func vsrMirror(u string) string {
	if m := strings.TrimSpace(os.Getenv("HUAHUA_GITHUB_MIRROR")); m != "" {
		return strings.TrimRight(m, "/") + "/" + u
	}
	return u
}

// StartVSRInstall launches the background download + extract job (local mode only).
func (s *Service) StartVSRInstall(variant, targetDir string) (VSRInstallStatus, error) {
	if s.mode == "server" {
		return VSRInstallStatus{}, fmt.Errorf("%w: 云端模式不安装本机 VSR", ErrCreationForbidden)
	}
	variant = strings.TrimSpace(strings.ToLower(variant))
	if variant == "" || variant == "auto" {
		variant = detectVSRVariant()
	}
	ok := false
	for _, v := range vsrVariants {
		if v == variant {
			ok = true
		}
	}
	if !ok {
		return VSRInstallStatus{}, fmt.Errorf("%w: 不支持的 VSR 版本 %s", ErrCreationBadInput, variant)
	}
	base, err := vsrInstallBase(s, targetDir)
	if err != nil {
		return VSRInstallStatus{}, err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return VSRInstallStatus{}, fmt.Errorf("%w: 无法在所选位置创建目录：%v", ErrCreationBadInput, err)
	}
	vsrJobMu.Lock()
	switch vsrJob.State {
	case "resolving", "downloading", "extracting":
		st := vsrJob
		vsrJobMu.Unlock()
		return st, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	vsrCancel = cancel
	vsrJob = VSRInstallStatus{State: "resolving", Variant: variant, TargetDir: base, Message: "正在查找安装包", StartedAt: time.Now().Format(time.RFC3339)}
	st := vsrJob
	vsrJobMu.Unlock()

	go func() {
		dir, err := s.runVSRInstall(ctx, variant, base)
		vsrSetStatus(func(st *VSRInstallStatus) {
			if err != nil {
				st.State = "error"
				st.Message = err.Error()
				return
			}
			st.State = "done"
			st.Dir = dir
			st.Message = "安装完成"
			st.BytesDone = st.BytesTotal
			st.Progress = 100
		})
	}()
	return st, nil
}

// CancelVSRInstall stops a running install.
func (s *Service) CancelVSRInstall() VSRInstallStatus {
	vsrJobMu.Lock()
	if vsrCancel != nil {
		vsrCancel()
	}
	vsrJobMu.Unlock()
	return s.VSRInstallState()
}

func (s *Service) runVSRInstall(ctx context.Context, variant, base string) (string, error) {
	client := &http.Client{Timeout: 0}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+vsrUpstreamRepo+"/releases?per_page=15", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "huahua-toolbox")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("无法连接 GitHub：%v", err)
	}
	var rels []ghRelease
	err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&rels)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || err != nil {
		return "", fmt.Errorf("读取 VSR 版本列表失败（HTTP %d）", resp.StatusCode)
	}
	tag, parts := pickVSRAssets(rels, variant)
	if len(parts) == 0 && variant != "cpu" {
		variant = "cpu"
		tag, parts = pickVSRAssets(rels, variant)
	}
	if len(parts) == 0 {
		return "", errors.New("未找到可用的 VSR Windows 安装包")
	}
	var total int64
	for _, p := range parts {
		total += p.Size
	}
	vsrSetStatus(func(st *VSRInstallStatus) {
		st.State = "downloading"
		st.Variant = variant
		st.Version = tag
		st.BytesTotal = total
		st.Message = "正在下载"
	})

	dlDir := filepath.Join(base, "_downloads")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		return "", err
	}
	var done int64
	var files []string
	for _, p := range parts {
		dst := filepath.Join(dlDir, p.Name)
		if err := downloadResumable(ctx, client, vsrMirror(p.URL), dst, p.Size, func(n int64) {
			vsrSetStatus(func(st *VSRInstallStatus) { st.BytesDone = done + n })
		}); err != nil {
			return "", fmt.Errorf("下载 %s 失败：%v", p.Name, err)
		}
		done += p.Size
		files = append(files, dst)
	}

	vsrSetStatus(func(st *VSRInstallStatus) {
		st.State = "extracting"
		st.Message = "正在解压"
		st.BytesDone = 0
	})
	target := filepath.Join(base, "vsr-"+strings.TrimPrefix(tag, "v")+"-"+variant)
	tmp := target + ".partial"
	_ = os.RemoveAll(tmp)
	if err := extract7z(ctx, files[0], tmp, func(n, of int64) {
		vsrSetStatus(func(st *VSRInstallStatus) { st.BytesDone = n; st.BytesTotal = of })
	}); err != nil {
		return "", fmt.Errorf("解压失败：%v", err)
	}
	_ = os.RemoveAll(target)
	if err := os.Rename(tmp, target); err != nil {
		return "", err
	}
	root := findVSRAppRoot(target)
	if root == "" {
		return "", errors.New("安装包内未找到 gui.py")
	}
	_ = os.WriteFile(filepath.Join(root, ".ready"), []byte(tag+" "+variant+"\n"), 0o644)
	if _, err := s.writeRuntimeLink("vsr", root); err != nil {
		return "", err
	}
	for _, f := range files {
		_ = os.Remove(f)
	}
	return root, nil
}

func downloadResumable(ctx context.Context, client *http.Client, url, dst string, size int64, onProgress func(int64)) error {
	if fi, err := os.Stat(dst); err == nil && size > 0 && fi.Size() == size {
		onProgress(size)
		return nil
	}
	part := dst + ".part"
	var have int64
	if fi, err := os.Stat(part); err == nil {
		have = fi.Size()
	}
	for attempt := 0; attempt < 5; attempt++ {
		if err := ctx.Err(); err != nil {
			return errors.New("已取消")
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		req.Header.Set("User-Agent", "huahua-toolbox")
		if have > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
		}
		resp, err := client.Do(req)
		if err != nil {
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			continue
		}
		flag := os.O_CREATE | os.O_WRONLY
		switch resp.StatusCode {
		case http.StatusPartialContent:
			flag |= os.O_APPEND
		case http.StatusOK:
			have = 0
			flag |= os.O_TRUNC
		case http.StatusRequestedRangeNotSatisfiable:
			resp.Body.Close()
			if size > 0 && have >= size {
				return os.Rename(part, dst)
			}
			have = 0
			_ = os.Remove(part)
			continue
		default:
			resp.Body.Close()
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		f, err := os.OpenFile(part, flag, 0o644)
		if err != nil {
			resp.Body.Close()
			return err
		}
		buf := make([]byte, 256<<10)
		var copyErr error
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := f.Write(buf[:n]); werr != nil {
					copyErr = werr
					break
				}
				have += int64(n)
				onProgress(have)
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				copyErr = rerr
				break
			}
		}
		f.Close()
		resp.Body.Close()
		if copyErr == nil && (size <= 0 || have == size) {
			return os.Rename(part, dst)
		}
		if ctx.Err() != nil {
			return errors.New("已取消")
		}
	}
	return errors.New("多次重试后仍未完成")
}

func extract7z(ctx context.Context, archive, dest string, onProgress func(done, total int64)) error {
	r, err := sevenzip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close()
	var total int64
	for _, f := range r.File {
		total += int64(f.UncompressedSize)
	}
	destAbs, _ := filepath.Abs(dest)
	var done int64
	for _, f := range r.File {
		if ctx.Err() != nil {
			return errors.New("已取消")
		}
		name := filepath.FromSlash(strings.ReplaceAll(f.Name, `\`, "/"))
		out := filepath.Join(destAbs, name)
		if out != destAbs && !strings.HasPrefix(out, destAbs+string(os.PathSeparator)) {
			return fmt.Errorf("非法路径：%s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(out)
		if err != nil {
			rc.Close()
			return err
		}
		n, err := io.Copy(w, rc)
		w.Close()
		rc.Close()
		if err != nil {
			return err
		}
		done += n
		onProgress(done, total)
	}
	return nil
}

// findVSRAppRoot finds the directory holding gui.py (upstream QPT layout), up to 3 levels deep.
func findVSRAppRoot(dir string) string {
	var found string
	baseDepth := strings.Count(filepath.Clean(dir), string(os.PathSeparator))
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || found != "" {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if strings.Count(p, string(os.PathSeparator))-baseDepth > 3 {
				return filepath.SkipDir
			}
			low := strings.ToLower(d.Name())
			if low == "python" || low == "backend" || low == "site-packages" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(d.Name(), "gui.py") {
			found = filepath.Dir(p)
		}
		return nil
	})
	return found
}

// findVSRPython returns the embedded interpreter of an upstream QPT package.
func findVSRPython(dir string) string {
	for _, name := range []string{
		filepath.Join("Python", "pythonw.exe"),
		filepath.Join("Python", "python.exe"),
		filepath.Join("python", "pythonw.exe"),
		filepath.Join("python", "python.exe"),
	} {
		cand := filepath.Join(dir, name)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return cand
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Presets
// ---------------------------------------------------------------------------

// VSRPreset is one entry of the 2D/3D × speed preset collection.
type VSRPreset struct {
	ID        string         `json:"id"`
	Scene     string         `json:"scene"` // 2d | 3d
	Speed     string         `json:"speed"` // fast | balanced | fine
	Name      string         `json:"name"`
	Algorithm string         `json:"algorithm"`
	Detect    string         `json:"detect"`
	VRAM      string         `json:"vram"`
	Values    map[string]any `json:"-"`
}

// VSRPresets is the preset collection. 2D 动画用 LAMA（静态背景修补干净）；
// 3D / 真人用 STTN（时序一致、速度快）；大幅运动镜头用 ProPainter（最慢、最吃显存）。
var VSRPresets = []VSRPreset{
	{ID: "2d-fast", Scene: "2d", Speed: "fast", Name: "2D 动画 · 快速", Algorithm: "LAMA", Detect: "轻量 OCR", VRAM: "≥2GB",
		Values: map[string]any{"Main.InpaintMode": "lama", "Main.SubtitleDetectMode": "PP_OCRv5_MOBILE", "Main.SubtitleAreaDeviationPixel": 10}},
	{ID: "2d-balanced", Scene: "2d", Speed: "balanced", Name: "2D 动画 · 均衡", Algorithm: "LAMA", Detect: "高精 OCR", VRAM: "≥4GB",
		Values: map[string]any{"Main.InpaintMode": "lama", "Main.SubtitleDetectMode": "PP_OCRv5_SERVER", "Main.SubtitleAreaDeviationPixel": 15}},
	{ID: "2d-fine", Scene: "2d", Speed: "fine", Name: "2D 动画 · 精细", Algorithm: "LAMA", Detect: "高精 OCR", VRAM: "≥4GB",
		Values: map[string]any{"Main.InpaintMode": "lama", "Main.SubtitleDetectMode": "PP_OCRv5_SERVER", "Main.SubtitleAreaDeviationPixel": 20,
			"Main.SubtitleTimelineBackwardFrameCount": 5, "Main.subtitleTimelineForwardFrameCount": 5}},
	{ID: "3d-fast", Scene: "3d", Speed: "fast", Name: "3D / 真人 · 快速", Algorithm: "STTN 智能", Detect: "轻量 OCR", VRAM: "≥2GB",
		Values: map[string]any{"Main.InpaintMode": "sttn-auto", "Main.SubtitleDetectMode": "PP_OCRv5_MOBILE", "Main.SubtitleAreaDeviationPixel": 10,
			"Sttn.NeighborStride": 10, "Sttn.ReferenceLength": 5, "Sttn.MaxLoadNum": 30}},
	{ID: "3d-balanced", Scene: "3d", Speed: "balanced", Name: "3D / 真人 · 均衡", Algorithm: "STTN 智能", Detect: "高精 OCR", VRAM: "≥4GB",
		Values: map[string]any{"Main.InpaintMode": "sttn-auto", "Main.SubtitleDetectMode": "PP_OCRv5_SERVER", "Main.SubtitleAreaDeviationPixel": 10,
			"Sttn.NeighborStride": 5, "Sttn.ReferenceLength": 10, "Sttn.MaxLoadNum": 50}},
	{ID: "3d-fine", Scene: "3d", Speed: "fine", Name: "3D / 真人 · 精细", Algorithm: "ProPainter", Detect: "高精 OCR", VRAM: "≥8GB",
		Values: map[string]any{"Main.InpaintMode": "propainter", "Main.SubtitleDetectMode": "PP_OCRv5_SERVER", "Main.SubtitleAreaDeviationPixel": 15,
			"ProPainter.MaxLoadNum": 50}},
}

// VSRConfigDir returns the directory whose config/config.json VSR reads (its working dir).
func (s *Service) vsrAppDir() string {
	probe := s.ProbeVSRRuntime()
	for _, d := range []string{probe.ComponentDir, filepath.Dir(probe.WorkingExePath)} {
		if d == "" || d == "." {
			continue
		}
		if root := findVSRAppRoot(d); root != "" {
			return root
		}
		return d
	}
	return ""
}

// CurrentVSRPreset reports which preset matches the current config.json (empty if custom).
func (s *Service) CurrentVSRPreset() string {
	dir := s.vsrAppDir()
	if dir == "" {
		return ""
	}
	doc := map[string]map[string]any{}
	raw, err := os.ReadFile(filepath.Join(dir, "config", "config.json"))
	if err != nil || json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	for _, p := range VSRPresets {
		match := true
		for k, v := range p.Values {
			sec, key, _ := strings.Cut(k, ".")
			if fmt.Sprint(doc[sec][key]) != fmt.Sprint(v) {
				match = false
				break
			}
		}
		if match {
			return p.ID
		}
	}
	return ""
}

// ApplyVSRPreset merges a preset into VSR's config/config.json.
func (s *Service) ApplyVSRPreset(id string) (map[string]any, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端模式不支持", ErrCreationForbidden)
	}
	var preset *VSRPreset
	for i := range VSRPresets {
		if VSRPresets[i].ID == id {
			preset = &VSRPresets[i]
		}
	}
	if preset == nil {
		return nil, fmt.Errorf("%w: 未知预设 %s", ErrCreationBadInput, id)
	}
	dir := s.vsrAppDir()
	if dir == "" {
		return nil, fmt.Errorf("%w: 请先安装 VSR", ErrCreationNotFound)
	}
	cfg := filepath.Join(dir, "config", "config.json")
	doc := map[string]any{}
	if raw, err := os.ReadFile(cfg); err == nil {
		_ = json.Unmarshal(raw, &doc)
	}
	for k, v := range preset.Values {
		sec, key, _ := strings.Cut(k, ".")
		m, _ := doc[sec].(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		m[key] = v
		doc[sec] = m
	}
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		return nil, err
	}
	out, _ := json.MarshalIndent(doc, "", "    ")
	if err := os.WriteFile(cfg, out, 0o644); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "presetId": preset.ID, "configPath": cfg}, nil
}
