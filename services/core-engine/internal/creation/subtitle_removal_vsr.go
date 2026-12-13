package creation

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// ============================================================================
// Real Local AI Video Subtitle Removal (VSR · 74.4MB vsr-embedded.exe + Models)
// ============================================================================

type VSRModelComponents struct {
	PyTorchCUDA     bool `json:"pytorchCuda"`
	PaddleOCR       bool `json:"paddleOcr"`
	STTN            bool `json:"sttn"`
	ProPainter      bool `json:"proPainter"`
	LaMa            bool `json:"lama"`
	ModelFilesCount int  `json:"modelFilesCount"`
}

type VSRProbeResult struct {
	Available       bool               `json:"available"`
	LocalMode       bool               `json:"localMode"`
	LauncherPath    string             `json:"launcherPath"`
	LauncherSizeMB  float64            `json:"launcherSizeMb"`
	ComponentDir    string             `json:"componentDir"`
	WorkingExePath  string             `json:"workingExePath"`
	PythonPath      string             `json:"pythonPath"`
	GuiScript       string             `json:"guiScript"`
	Version         string             `json:"version"`
	ConfigPath      string             `json:"configPath"`
	ReadyMarker     bool               `json:"readyMarker"`
	Components      VSRModelComponents `json:"components"`
	FFmpegAvailable bool               `json:"ffmpegAvailable"`
	FFmpegPath      string             `json:"ffmpegPath"`
	BillingNotice   string             `json:"billingNotice"`
	DownloadHint    string             `json:"downloadHint"`
	CheckedPaths    []string           `json:"checkedPaths"`
}

// resolveRuntimeLink reads a linked path for key from HuahuaToolboxV6 runtime-links.json.
func (s *Service) readRuntimeLink(component string) string {
	key := strings.ToLower(strings.TrimSpace(component))
	if key == "" {
		return ""
	}
	var candidates []string
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); envData != "" {
		candidates = append(candidates, filepath.Join(envData, "runtime-links.json"))
	}
	if s.stateDir != "" {
		parent := filepath.Dir(s.stateDir)
		candidates = append(candidates,
			filepath.Join(parent, "runtime-links.json"),
			filepath.Join(filepath.Dir(parent), "runtime-links.json"),
		)
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		candidates = append(candidates, filepath.Join(localApp, "HuahuaToolboxV6", "runtime-links.json"))
	}

	for _, file := range candidates {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		for k, v := range doc {
			if strings.EqualFold(k, key) {
				if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
					return strings.TrimSpace(str)
				}
			}
		}
		if nested, ok := doc["linkedPaths"].(map[string]any); ok {
			for k, v := range nested {
				if strings.EqualFold(k, key) {
					if m, ok := v.(map[string]any); ok {
						if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
							return strings.TrimSpace(p)
						}
					}
				}
			}
		}
	}
	return ""
}

func (s *Service) writeRuntimeLink(component, targetPath string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(component))
	val := strings.TrimSpace(targetPath)
	if key == "" || val == "" {
		return "", fmt.Errorf("%w: 组件名与目标路径不能为空", ErrCreationBadInput)
	}
	var linkFile string
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); envData != "" {
		linkFile = filepath.Join(envData, "runtime-links.json")
	} else if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		linkFile = filepath.Join(localApp, "HuahuaToolboxV6", "runtime-links.json")
	} else {
		linkFile = filepath.Join(filepath.Dir(s.stateDir), "runtime-links.json")
	}
	if err := os.MkdirAll(filepath.Dir(linkFile), 0o755); err != nil {
		return "", err
	}
	doc := make(map[string]any)
	if raw, err := os.ReadFile(linkFile); err == nil {
		_ = json.Unmarshal(raw, &doc)
	}
	doc[key] = filepath.Clean(val)
	rawOut, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	tmp := linkFile + ".tmp." + randHex(4)
	if err := os.WriteFile(tmp, rawOut, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, linkFile); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return linkFile, nil
}

func (s *Service) discoverAppRoots() []string {
	var roots []string
	seen := make(map[string]bool)
	addRoot := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = filepath.Clean(p)
		}
		low := strings.ToLower(abs)
		if !seen[low] {
			seen[low] = true
			roots = append(roots, abs)
		}
	}

	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		for i := 0; i < 5; i++ {
			addRoot(d)
			next := filepath.Dir(d)
			if next == d {
				break
			}
			d = next
		}
	}
	if wd, err := os.Getwd(); err == nil {
		d := wd
		for i := 0; i < 5; i++ {
			addRoot(d)
			next := filepath.Dir(d)
			if next == d {
				break
			}
			d = next
		}
	}
	if s.workspaceConfigDir != "" {
		addRoot(filepath.Dir(s.workspaceConfigDir))
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		addRoot(filepath.Join(localApp, "花花的工具箱"))
	}
	return roots
}

// ProbeVSRRuntime discovers local 74.4MB vsr-embedded.exe and AI model components
// (PyTorch CUDA + PaddleOCR PP-OCRv5 + STTN/ProPainter/LaMa). Strictly 0 credits!
func (s *Service) ProbeVSRRuntime() VSRProbeResult {
	tc := s.resolveActiveToolchain()
	res := VSRProbeResult{
		LocalMode:       s.mode == "local",
		FFmpegAvailable: tc.Available,
		FFmpegPath:      tc.FFmpegPath,
		BillingNotice:   "本地离线算力零扣费（0 积分）：AI 去字幕直连本机 vsr-embedded.exe，本地 FFmpeg delogo 兜底同样免费 0 积分。",
		DownloadHint:    `可挂载已有 VSR 组件目录（如 %LOCALAPPDATA%\HuahuaToolbox\Components\vsr-20261013 或 %LOCALAPPDATA%\花花的工具箱\tools\vsr-host），或通过内网共享盘 / 运行库中心获取组件包。`,
	}

	if s.mode == "server" {
		res.DownloadHint = "云端多租户模式不在服务端执行宿主机 VSR GUI，请在花花桌面客户端中开启本地 GPU AI 去字幕，或使用免费 FFmpeg 区域擦除。"
		return res
	}

	var checked []string
	var launcherCandidates []string
	addLauncher := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		launcherCandidates = append(launcherCandidates, p)
	}

	for _, key := range []string{"vsr-host", "vsr"} {
		if linked := s.readRuntimeLink(key); linked != "" {
			addLauncher(linked)
			addLauncher(filepath.Join(linked, "vsr-embedded.exe"))
			addLauncher(filepath.Join(linked, "vsr-embedded-5.5.38.exe"))
			addLauncher(filepath.Join(linked, "vsr-host", "vsr-embedded.exe"))
		}
	}
	for _, root := range s.discoverAppRoots() {
		addLauncher(filepath.Join(root, "tools", "vsr-host", "vsr-embedded.exe"))
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		addLauncher(filepath.Join(localApp, "花花的工具箱", "tools", "vsr-host", "vsr-embedded.exe"))
	}

	seenCand := make(map[string]bool)
	for _, cand := range launcherCandidates {
		clean := filepath.Clean(cand)
		low := strings.ToLower(clean)
		if seenCand[low] {
			continue
		}
		seenCand[low] = true
		checked = append(checked, clean)
		if fi, err := os.Stat(clean); err == nil && !fi.IsDir() && strings.HasSuffix(low, ".exe") {
			res.LauncherPath = clean
			res.LauncherSizeMB = float64(fi.Size()) / (1024.0 * 1024.0)
			res.LauncherSizeMB = float64(int(res.LauncherSizeMB*10+0.5)) / 10.0
			break
		}
	}

	// Discover component dir (%LOCALAPPDATA%\HuahuaToolbox\Components\vsr-* + linked)
	var compCandidates []string
	for _, key := range []string{"vsr", "vsr-host"} {
		if linked := s.readRuntimeLink(key); linked != "" {
			if fi, err := os.Stat(linked); err == nil {
				if fi.IsDir() {
					compCandidates = append(compCandidates, linked)
				} else {
					compCandidates = append(compCandidates, filepath.Dir(linked))
				}
			}
		}
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		compBase := filepath.Join(localApp, "HuahuaToolbox", "Components")
		checked = append(checked, compBase)
		if entries, err := os.ReadDir(compBase); err == nil {
			var names []string
			for _, e := range entries {
				if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "vsr-") && !strings.HasSuffix(e.Name(), ".partial") {
					names = append(names, e.Name())
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(names)))
			for _, name := range names {
				compCandidates = append(compCandidates, filepath.Join(compBase, name))
			}
		}
	}

	for _, dir := range compCandidates {
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			continue
		}
		checked = append(checked, dir)
		if root := findVSRAppRoot(dir); root != "" {
			if py := findVSRPython(root); py != "" {
				res.ComponentDir = filepath.Clean(root)
				res.PythonPath = py
				res.GuiScript = filepath.Join(root, "gui.py")
				res.Components = inspectVSRComponentDir(root)
				if raw, err := os.ReadFile(filepath.Join(root, ".ready")); err == nil {
					res.ReadyMarker = true
					res.Version = strings.TrimSpace(string(raw))
				}
				cfgPath := filepath.Join(root, "config", "config.json")
				if _, err := os.Stat(cfgPath); err == nil {
					res.ConfigPath = cfgPath
				}
				break
			}
		}
		comps := inspectVSRComponentDir(dir)
		workExe := findVSRWorkingExe(dir)
		if comps.PyTorchCUDA || comps.PaddleOCR || comps.STTN || comps.ProPainter || comps.LaMa || workExe != "" {
			res.ComponentDir = filepath.Clean(dir)
			res.Components = comps
			res.WorkingExePath = workExe
			if _, err := os.Stat(filepath.Join(dir, ".ready")); err == nil {
				res.ReadyMarker = true
			}
			cfgPath := filepath.Join(dir, "config", "config.json")
			if _, err := os.Stat(cfgPath); err == nil {
				res.ConfigPath = cfgPath
			}
			break
		}
	}

	if res.WorkingExePath == "" && res.LauncherPath != "" {
		res.WorkingExePath = res.LauncherPath
	}
	res.Available = res.WorkingExePath != "" || res.LauncherPath != "" || res.PythonPath != ""
	res.CheckedPaths = checked
	return res
}

func inspectVSRComponentDir(dir string) VSRModelComponents {
	var c VSRModelComponents
	dirExists := func(parts ...string) bool {
		fi, err := os.Stat(filepath.Join(append([]string{dir}, parts...)...))
		return err == nil && fi.IsDir()
	}

	c.PyTorchCUDA = dirExists("torch") || dirExists("torchvision")
	c.PaddleOCR = dirExists("paddle") || dirExists("paddleocr") || dirExists("paddlex")

	// Check models under backend/models or backend/inpaint or root
	modelRoots := []string{
		filepath.Join(dir, "backend", "models"),
		filepath.Join(dir, "backend", "inpaint"),
		filepath.Join(dir, "backend"),
	}
	for _, mr := range modelRoots {
		if fi, err := os.Stat(mr); err != nil || !fi.IsDir() {
			continue
		}
		_ = filepath.WalkDir(mr, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			low := strings.ToLower(d.Name())
			if strings.Contains(low, "sttn") {
				c.STTN = true
			}
			if strings.Contains(low, "propainter") {
				c.ProPainter = true
			}
			if strings.Contains(low, "lama") || strings.Contains(low, "big-lama") {
				c.LaMa = true
			}
			if !d.IsDir() {
				ext := strings.ToLower(filepath.Ext(low))
				if ext == ".pth" || ext == ".pt" || ext == ".onnx" || ext == ".pdmodel" || ext == ".pdiparams" || ext == ".bin" || ext == ".ckpt" {
					c.ModelFilesCount++
				}
			}
			return nil
		})
	}
	return c
}

func findVSRWorkingExe(dir string) string {
	preferred := []string{"vsr-embedded-5.5.38.exe", "vsr-embedded.exe", "vsr.exe"}
	for _, name := range preferred {
		cand := filepath.Join(dir, name)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return filepath.Clean(cand)
		}
	}
	if matches, err := filepath.Glob(filepath.Join(dir, "vsr-embedded-*.exe")); err == nil && len(matches) > 0 {
		sort.Strings(matches)
		return filepath.Clean(matches[len(matches)-1])
	}
	return ""
}

// LinkVSRPath persists a user-picked VSR component directory or vsr-embedded.exe path to runtime-links.json.
func (s *Service) LinkVSRPath(rawPath string) (VSRProbeResult, error) {
	if s.mode == "server" {
		return VSRProbeResult{}, fmt.Errorf("%w: 云端多租户模式不支持挂载宿主机 VSR 路径", ErrCreationForbidden)
	}
	clean := strings.TrimSpace(strings.Trim(rawPath, `"`))
	if clean == "" {
		return VSRProbeResult{}, fmt.Errorf("%w: 请选择有效的 VSR 目录或 vsr-embedded.exe 路径", ErrCreationBadInput)
	}
	if _, err := os.Stat(clean); err != nil {
		return VSRProbeResult{}, fmt.Errorf("%w: 所选路径不存在：%s", ErrCreationBadInput, clean)
	}
	if _, err := s.writeRuntimeLink("vsr", clean); err != nil {
		return VSRProbeResult{}, err
	}
	return s.ProbeVSRRuntime(), nil
}

// LaunchVSRStandalone starts local vsr-embedded.exe in standalone desktop mode (local mode only, 0 credits).
func (s *Service) LaunchVSRStandalone() (map[string]any, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式不支持启动宿主机 VSR 进程", ErrCreationForbidden)
	}
	probe := s.ProbeVSRRuntime()
	if !probe.Available {
		return nil, fmt.Errorf("%w: 未检测到本机 VSR，请先一键安装", ErrCreationNotFound)
	}
	var cmd *exec.Cmd
	exe := probe.WorkingExePath
	if exe == "" {
		exe = probe.LauncherPath
	}
	if exe != "" {
		cmd = exec.Command(exe)
		cmd.Dir = filepath.Dir(exe)
	} else {
		exe = probe.PythonPath
		cmd = exec.Command(exe, "gui.py")
		cmd.Dir = probe.ComponentDir
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 VSR 失败: %w", err)
	}
	return map[string]any{
		"launched":  true,
		"pid":       cmd.Process.Pid,
		"exePath":   exe,
		"workDir":   cmd.Dir,
		"probe":     probe,
		"freeLocal": true,
	}, nil
}
