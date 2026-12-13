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
	"runtime"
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
	SHA256 string
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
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
	client := &http.Client{}
	tag, parts := vsrTag, vsrAssets(variant)
	if len(parts) == 0 {
		return "", errors.New("未找到兼容的去字幕组件")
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
		vsrSetStatus(func(st *VSRInstallStatus) { st.Message = "正在下载并校验 " + p.Name })
		cache := filepath.Join(vsrComponentsBase(s), "_downloads", p.Name)
		if !strings.EqualFold(cache, dst) {
			if err := reuseVSRCache(ctx, cache, dst, p); err != nil {
				return "", err
			}
		}
		if err := downloadVSR(ctx, client, p, dst, vsrSources(p), func(n int64) {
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
		st.Progress = 0
	})
	target := filepath.Join(base, "vsr-"+strings.TrimPrefix(tag, "v")+"-"+variant)
	tmp := target + ".partial"
	_ = os.RemoveAll(tmp)
	if err := extract7z(ctx, files[0], tmp, func(n, of int64) {
		vsrSetStatus(func(st *VSRInstallStatus) { st.BytesDone = n; st.BytesTotal = of })
	}); err != nil {
		return "", fmt.Errorf("解压失败：%v", err)
	}
	app := findVSRAppRoot(tmp)
	if app == "" || findVSRPython(app) == "" {
		return "", errors.New("安装包缺少 gui.py 或 Python，已保留原组件")
	}
	if err := prepareVSR(ctx, app, variant); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if _, err := os.Stat(target); err == nil {
		target += "-" + randHex(4)
	}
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

func prepareVSR(ctx context.Context, root, variant string) error {
	py := vsrConsolePython(findVSRPython(root))
	if py == "" {
		return errors.New("未找到组件解释器")
	}
	opt := filepath.Join(filepath.Dir(py), "..", "opt")
	packages := filepath.Join(opt, "packages")
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, py, args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "QPT_MODE=Running", "PYTHONIOENCODING=utf-8", "PIP_CONFIG_FILE="+os.DevNull, "NO_ALBUMENTATIONS_UPDATE=1")
		applyVSRHiddenAttrs(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(out) > 800 {
				out = out[len(out)-800:]
			}
			return fmt.Errorf("组件初始化失败：%w %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	vsrSetStatus(func(st *VSRInstallStatus) { st.Message = "正在离线安装模型依赖，请稍候" })
	args := []string{"-m", "pip", "--isolated", "install", "--disable-pip-version-check", "--no-index", "--no-cache-dir", "--no-build-isolation", "--no-deps", "--no-compile", "--find-links", packages, "-r", filepath.Join(opt, "requirements_dev.txt"), "torch", "torchvision", "paddlepaddle==3.0.0", "paddleocr", "jinja2", "MarkupSafe", "filelock", "fsspec"}
	if variant == "directml" {
		args = append(args, "torch-directml")
	}
	if err := run(args...); err != nil {
		return err
	}
	vsrSetStatus(func(st *VSRInstallStatus) { st.Message = "正在合并并检查模型文件" })
	return run("-c", vsrLegacy+`
from backend import main
import paddle, paddleocr, pathlib
for name in ("big-lama/big-lama.pt","sttn/infer_model.pth","video/ProPainter.pth","V4/ch_det/inference.pdiparams"):
    if (pathlib.Path("backend/models") / name).stat().st_size < 1024:
        raise RuntimeError(name + " incomplete")
load_lama(main.LamaInpaint, main.config, cpu=True)
prepare_detector(main.config)`)
}

func reuseVSRCache(ctx context.Context, cache, dst string, asset ghAsset) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if _, err := os.Stat(dst + ".part"); err == nil {
		return nil
	}
	for _, path := range []string{cache, cache + ".part"} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > asset.Size {
			continue
		}
		src, err := os.Open(path)
		if err != nil {
			continue
		}
		defer src.Close()
		out, err := os.OpenFile(dst+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		defer out.Close()
		for left := info.Size(); left > 0; {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			n, err := io.CopyN(out, src, min(left, 8<<20))
			if err != nil {
				return err
			}
			left -= n
		}
		return nil
	}
	return nil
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
		for {
			var n int64
			n, err = io.CopyN(w, rc, 4<<20)
			done += n
			onProgress(done, total)
			if err == io.EOF {
				err = nil
				break
			}
			if err != nil {
				break
			}
			if err = ctx.Err(); err != nil {
				break
			}
		}
		if closeErr := w.Close(); err == nil {
			err = closeErr
		}
		rc.Close()
		if err != nil {
			return err
		}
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
	if strings.EqualFold(filepath.Base(filepath.Clean(dir)), "resources") {
		dir = filepath.Dir(dir)
	}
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
func (s *Service) ApplyVSRPreset(id string) (map[string]any, error) { return s.applyVSRPreset(id, nil) }
func (p VSRPreset) settings(expand *int) map[string]any {
	cfg := make(map[string]any, len(p.Values))
	for k, v := range p.Values {
		cfg[k] = v
	}
	if expand != nil {
		cfg["Main.SubtitleAreaDeviationPixel"] = *expand
	}
	return cfg
}
func (s *Service) applyVSRPreset(id string, expand *int) (map[string]any, error) {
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
	for k, v := range preset.settings(expand) {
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
