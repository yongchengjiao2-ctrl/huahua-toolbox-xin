package runtimehub

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	DefaultTTS1Port = 7860
	DefaultTTS2Port = 8808

	// DefaultTTSMaxExtractBytes relaxes archive extraction cap to 32 GiB for large TTS1/TTS2 model bundles.
	DefaultTTSMaxExtractBytes int64 = 32 << 30
)

// DriveSpaceInfo describes a fixed non-system disk drive available for storing large TTS models.
type DriveSpaceInfo struct {
	Root       string  `json:"root"`
	Drive      string  `json:"drive"`
	FreeBytes  int64   `json:"freeBytes"`
	TotalBytes int64   `json:"totalBytes"`
	FreeGB     float64 `json:"freeGb"`
	TotalGB    float64 `json:"totalGb"`
}

// TTSPreflightItem is a single file/directory integrity verification record.
type TTSPreflightItem struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Path      string `json:"path,omitempty"`
	OK        bool   `json:"ok"`
	Required  bool   `json:"required"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// TTSPreflightReport holds the complete file-level verification result for a TTS1 or TTS2 runtime directory.
type TTSPreflightReport struct {
	Component         string             `json:"component"` // tts1 | tts2
	RootDir           string             `json:"rootDir"`
	Layout            string             `json:"layout"` // cache_bundle | standalone | portable_bundle | venv_repo | unknown
	Complete          bool               `json:"complete"`
	PythonPath        string             `json:"pythonPath,omitempty"`
	EntryScript       string             `json:"entryScript,omitempty"`
	WorkingDir        string             `json:"workingDir,omitempty"`
	ModelDir          string             `json:"modelDir,omitempty"`
	PackagesDir       string             `json:"packagesDir,omitempty"`
	HFCacheDir        string             `json:"hfCacheDir,omitempty"`
	HFHomeDir         string             `json:"hfHomeDir,omitempty"`
	WetextFstsDir     string             `json:"wetextFstsDir,omitempty"`
	TotalSizeBytes    int64              `json:"totalSizeBytes"`
	TotalSizeGB       float64            `json:"totalSizeGb"`
	IntegrityVerified bool               `json:"integrityVerified"`
	IntegrityError    string             `json:"integrityError,omitempty"`
	MissingItems      []string           `json:"missingItems"`
	Items             []TTSPreflightItem `json:"items"`
	Summary           string             `json:"summary"`
}

// Official distlib 0.4.0 launchers vendored by pip 26.1.2, verified against the PyPI wheel.
// Validated strictly per-directory so a corrupted legacy drive NEVER locks out a healthy runtime directory!
type distlibLauncherSpec struct {
	Name   string
	Size   int64
	SHA256 string
}

var officialDistlib040Launchers = []distlibLauncherSpec{
	{Name: "t32.exe", Size: 97792, SHA256: "6b4195e640a85ac32eb6f9628822a622057df1e459df7c17a12f97aeabc9415b"},
	{Name: "w32.exe", Size: 91648, SHA256: "47872cc77f8e18cf642f868f23340a468e537e64521d9a3a416c8b84384d064b"},
	{Name: "t64.exe", Size: 108032, SHA256: "81a618f21cb87db9076134e70388b6e9cb7c2106739011b6a51772d22cae06b7"},
	{Name: "w64.exe", Size: 101888, SHA256: "7a319ffaba23a017d7b1e18ba726ba6c54c53d6446db55f92af53c279894f8ad"},
	{Name: "t64-arm.exe", Size: 182784, SHA256: "ebc4c06b7d95e74e315419ee7e88e1d0f71e9e9477538c00a93a9ff8c66a6cfc"},
	{Name: "w64-arm.exe", Size: 168448, SHA256: "c5dc9884a8f458371550e09bd396e5418bf375820a31b9899f6499bf391c7b2e"},
}

var tts1RequiredHFRepos = []string{
	"models--amphion--MaskGCT",
	"models--facebook--w2v-bert-2.0",
	"models--funasr--campplus",
	"models--nvidia--bigvgan_v2_22khz_80band_256x",
}

type dirSizeCacheEntry struct {
	sizeBytes  int64
	measuredAt time.Time
}

var (
	dirSizeCacheMu sync.RWMutex
	dirSizeCache   = make(map[string]dirSizeCacheEntry)
)

// isTTSPatchDir blocks false-positive detection of the lightweight 26KB tools\tts-patches folder.
func isTTSPatchDir(dir string) bool {
	clean := strings.ToLower(filepath.ToSlash(filepath.Clean(dir)))
	base := strings.ToLower(filepath.Base(filepath.Clean(dir)))
	if base == "tts-patches" || base == "tts_patches" {
		return true
	}
	if strings.Contains(clean, "/tools/tts-patches") || strings.Contains(clean, "/tools/tts_patches") {
		return true
	}
	return false
}

// SanitizedUserNames returns candidate Windows/OS user names without hardcoding any specific machine username.
func SanitizedUserNames() []string {
	var rawNames []string
	if u := strings.TrimSpace(os.Getenv("USERNAME")); u != "" {
		rawNames = append(rawNames, u)
	}
	if u := strings.TrimSpace(os.Getenv("USER")); u != "" {
		rawNames = append(rawNames, u)
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		base := strings.TrimSpace(filepath.Base(home))
		if base != "" && base != "." && base != string(os.PathSeparator) {
			rawNames = append(rawNames, base)
		}
	}
	seen := make(map[string]bool)
	var out []string
	for _, raw := range rawNames {
		san := sanitizePathSegment(raw)
		if san == "" {
			continue
		}
		key := strings.ToLower(san)
		if !seen[key] {
			seen[key] = true
			out = append(out, san)
		}
	}
	return out
}

func sanitizePathSegment(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			if r < 32 {
				b.WriteByte('_')
			} else {
				b.WriteRune(r)
			}
		}
	}
	return strings.Trim(b.String(), " .")
}

// ReadTTSCacheRootConfig reads %LOCALAPPDATA%\HuahuaToolbox\tts-cache-root.txt if present.
func ReadTTSCacheRootConfig() string {
	localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localApp == "" {
		return ""
	}
	cfgPath := filepath.Join(localApp, "HuahuaToolbox", "tts-cache-root.txt")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return ""
	}
	content := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return filepath.Clean(trimmed)
		}
	}
	return ""
}

// InspectTTSPreflight performs real file-level integrity verification for tts1 (Index-TTS2) or tts2 (VoxCPM2).
func InspectTTSPreflight(comp, rawDir string) *TTSPreflightReport {
	if comp == ComponentTTS2 {
		return InspectTTS2Preflight(rawDir)
	}
	return InspectTTS1Preflight(rawDir)
}

// InspectTTS1Preflight verifies Index-TTS2 runtime, checkpoints, HuggingFace offline repos, and wetext FSTs.
func InspectTTS1Preflight(rawDir string) *TTSPreflightReport {
	clean := strings.TrimSpace(rawDir)
	if clean != "" {
		if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
	}
	rep := &TTSPreflightReport{
		Component:         ComponentTTS1,
		RootDir:           clean,
		Layout:            "unknown",
		IntegrityVerified: true,
		MissingItems:      []string{},
		Items:             []TTSPreflightItem{},
	}
	if clean == "" || !isDir(clean) || isTTSPatchDir(clean) {
		rep.MissingItems = append(rep.MissingItems, "未检测到有效的 Index-TTS2 运行目录")
		rep.Summary = "未检测到 Index-TTS2 本地模型与虚拟环境目录"
		return rep
	}

	// If caller pointed directly to <cacheRoot>\tts-runtime and parent has tts-models, promote root to <cacheRoot>.
	if strings.EqualFold(filepath.Base(clean), "tts-runtime") {
		parent := filepath.Dir(clean)
		if isDir(filepath.Join(parent, "tts-models")) || isDir(filepath.Join(parent, "tts-hf-cache")) {
			clean = parent
			rep.RootDir = parent
		}
	}

	var workingDir, pythonPath, entryScript, modelDir, hfCacheDir, hfHomeDir, wetextDir string

	// Detect layout: cache_bundle (tts-runtime + tts-models + tts-hf-cache) vs standalone (venv + webui.py + checkpoints)
	if isDir(filepath.Join(clean, "tts-runtime")) || isDir(filepath.Join(clean, "tts-models")) {
		rep.Layout = "cache_bundle"
		workingDir = filepath.Join(clean, "tts-runtime")
		pythonPath = firstRegularFile(
			filepath.Join(workingDir, "venv", "python.exe"),
			filepath.Join(workingDir, "venv", "Scripts", "python.exe"),
			filepath.Join(workingDir, "venv", "bin", "python"),
		)
		entryScript = firstRegularFile(filepath.Join(workingDir, "webui.py"))
		modelDir = firstExistingDir(
			filepath.Join(clean, "tts-models"),
			filepath.Join(workingDir, "checkpoints"),
			filepath.Join(clean, "checkpoints"),
		)
		hfCacheDir = firstExistingDir(
			filepath.Join(clean, "tts-hf-cache"),
			filepath.Join(modelDir, "hf_cache"),
		)
		hfHomeDir = filepath.Join(clean, "hf-home")
		wetextDir = firstExistingDir(
			filepath.Join(clean, "wetext-fsts"),
			filepath.Join(workingDir, "venv", "Lib", "site-packages", "wetext", "fsts"),
		)
	} else {
		rep.Layout = "standalone"
		workingDir = clean
		pythonPath = firstRegularFile(
			filepath.Join(clean, "venv", "python.exe"),
			filepath.Join(clean, "venv", "Scripts", "python.exe"),
			filepath.Join(clean, ".venv", "Scripts", "python.exe"),
			filepath.Join(clean, "venv", "bin", "python"),
		)
		entryScript = firstRegularFile(
			filepath.Join(clean, "webui.py"),
			filepath.Join(clean, "indextts_webui.py"),
		)
		modelDir = firstExistingDir(
			filepath.Join(clean, "checkpoints"),
			filepath.Join(clean, "tts-models"),
			filepath.Join(clean, "models"),
		)
		hfCacheDir = firstExistingDir(
			filepath.Join(modelDir, "hf_cache"),
			filepath.Join(clean, "tts-hf-cache"),
			filepath.Join(clean, "hf_cache"),
		)
		hfHomeDir = firstExistingDir(
			filepath.Join(clean, "hf-home"),
			hfCacheDir,
		)
		wetextDir = firstExistingDir(
			filepath.Join(clean, "wetext-fsts"),
			filepath.Join(clean, "venv", "Lib", "site-packages", "wetext", "fsts"),
		)
	}

	rep.WorkingDir = workingDir
	rep.PythonPath = pythonPath
	rep.EntryScript = entryScript
	rep.ModelDir = modelDir
	rep.HFCacheDir = hfCacheDir
	rep.HFHomeDir = hfHomeDir
	rep.WetextFstsDir = wetextDir

	checkFile := func(key, label, path string, required bool) {
		item := TTSPreflightItem{
			Key:      key,
			Label:    label,
			Path:     path,
			Required: required,
		}
		if path != "" {
			if fi, err := os.Stat(path); err == nil && !fi.IsDir() && fi.Size() > 0 {
				item.OK = true
				item.SizeBytes = fi.Size()
			}
		}
		if !item.OK {
			item.Detail = "文件缺失或为空"
			if required {
				rep.MissingItems = append(rep.MissingItems, label)
			}
		}
		rep.Items = append(rep.Items, item)
	}

	expectedPython := pythonPath
	if expectedPython == "" {
		expectedPython = filepath.Join(workingDir, "venv", "python.exe")
	}
	checkFile("python", "Python 虚拟环境 (venv\\python.exe)", expectedPython, true)

	expectedEntry := entryScript
	if expectedEntry == "" {
		expectedEntry = filepath.Join(workingDir, "webui.py")
	}
	checkFile("webui", "Index-TTS2 入口脚本 (webui.py)", expectedEntry, true)

	mBase := modelDir
	if mBase == "" {
		if rep.Layout == "cache_bundle" {
			mBase = filepath.Join(clean, "tts-models")
		} else {
			mBase = filepath.Join(clean, "checkpoints")
		}
	}
	checkFile("gpt", "GPT 主模型权重 (gpt.pth)", filepath.Join(mBase, "gpt.pth"), true)
	checkFile("s2mel", "S2Mel 声学模型权重 (s2mel.pth)", filepath.Join(mBase, "s2mel.pth"), true)
	checkFile("qwen_emo", "情感控制模型 (qwen0.6bemo4-merge\\model.safetensors)", filepath.Join(mBase, "qwen0.6bemo4-merge", "model.safetensors"), true)
	checkFile("bpe", "BPE 分词模型 (bpe.model)", filepath.Join(mBase, "bpe.model"), true)
	checkFile("config", "模型配置文件 (config.yaml)", filepath.Join(mBase, "config.yaml"), true)
	checkFile("w2v_stats", "语音特征统计 (wav2vec2bert_stats.pt)", filepath.Join(mBase, "wav2vec2bert_stats.pt"), true)

	// Verify 4 required offline HuggingFace repos in tts-hf-cache
	hfBase := hfCacheDir
	if hfBase == "" {
		hfBase = filepath.Join(clean, "tts-hf-cache")
	}
	for _, repo := range tts1RequiredHFRepos {
		repoDir := filepath.Join(hfBase, repo)
		ok := isDirNonEmpty(repoDir)
		item := TTSPreflightItem{
			Key:      "hf_" + repo,
			Label:    "离线缓存仓 " + repo,
			Path:     repoDir,
			OK:       ok,
			Required: true,
		}
		if !ok {
			item.Detail = "离线 HuggingFace 模型仓缺失"
			rep.MissingItems = append(rep.MissingItems, "tts-hf-cache\\"+repo)
		}
		rep.Items = append(rep.Items, item)
	}

	// Verify wetext-fsts
	wfPath := wetextDir
	if wfPath == "" {
		wfPath = filepath.Join(clean, "wetext-fsts")
	}
	wfOK := isDir(wfPath) && (isDir(filepath.Join(wfPath, "zh")) || hasFilesWithExt(wfPath, ".fst"))
	wfItem := TTSPreflightItem{
		Key:      "wetext_fsts",
		Label:    "中文文本规整字典 (wetext-fsts)",
		Path:     wfPath,
		OK:       wfOK,
		Required: true,
	}
	if !wfOK {
		wfItem.Detail = "缺少 wetext-fsts 目录或 .fst 规则文件"
		rep.MissingItems = append(rep.MissingItems, "wetext-fsts")
	}
	rep.Items = append(rep.Items, wfItem)

	rep.Complete = len(rep.MissingItems) == 0
	rep.TotalSizeBytes = cachedDirSizeBytes(clean)
	rep.TotalSizeGB = math.Round(float64(rep.TotalSizeBytes)/(1024*1024*1024)*100) / 100

	if rep.Complete {
		rep.Summary = fmt.Sprintf("Index-TTS2 全部核心文件完整通过体检（占用 %.2f GB）", rep.TotalSizeGB)
	} else {
		rep.Summary = fmt.Sprintf("Index-TTS2 缺少 %d 项核心组件：%s", len(rep.MissingItems), strings.Join(firstNStrings(rep.MissingItems, 3), "、"))
	}
	return rep
}

// InspectTTS2Preflight verifies VoxCPM2 runtime (portable bundle or .venv repo), model weights,
// and directory-bound distlib 0.4.0 SHA-256 launcher integrity.
func InspectTTS2Preflight(rawDir string) *TTSPreflightReport {
	clean := strings.TrimSpace(rawDir)
	if clean != "" {
		if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
	}
	rep := &TTSPreflightReport{
		Component:         ComponentTTS2,
		RootDir:           clean,
		Layout:            "unknown",
		IntegrityVerified: true,
		MissingItems:      []string{},
		Items:             []TTSPreflightItem{},
	}
	if clean == "" || !isDir(clean) || isTTSPatchDir(clean) {
		rep.MissingItems = append(rep.MissingItems, "未检测到有效的 VoxCPM2 运行目录")
		rep.Summary = "未检测到 VoxCPM2 本地模型与运行环境目录"
		return rep
	}

	// If caller pointed directly to <bundleRoot>\VoxCPM and parent has python/packages/models, promote root to <bundleRoot>.
	if strings.EqualFold(filepath.Base(clean), "VoxCPM") {
		parent := filepath.Dir(clean)
		if isDir(filepath.Join(parent, "packages")) ||
			isDir(filepath.Join(parent, "models")) ||
			isRegularFile(filepath.Join(parent, "python", "python.exe")) ||
			isRegularFile(filepath.Join(parent, "python", "python")) {
			clean = parent
			rep.RootDir = parent
		}
	}

	var workingDir, pythonPath, entryScript, modelDir, packagesDir, hfHomeDir string

	// Portable bundle layout: python\python.exe + packages\ + VoxCPM\app.py + models\VoxCPM2
	isPortable := isDir(filepath.Join(clean, "VoxCPM")) ||
		isDir(filepath.Join(clean, "packages")) ||
		isRegularFile(filepath.Join(clean, "python", "python.exe")) ||
		isRegularFile(filepath.Join(clean, "python", "python"))
	if isPortable {
		rep.Layout = "portable_bundle"
		pythonPath = firstRegularFile(
			filepath.Join(clean, "python", "python.exe"),
			filepath.Join(clean, "python", "python"),
		)
		entryScript = firstRegularFile(
			filepath.Join(clean, "VoxCPM", "app.py"),
			filepath.Join(clean, "app.py"),
		)
		workingDir = firstExistingDir(filepath.Join(clean, "VoxCPM"), clean)
		packagesDir = firstExistingDir(filepath.Join(clean, "packages"))
		modelDir = firstExistingDir(
			filepath.Join(clean, "models", "VoxCPM2"),
			filepath.Join(clean, "models", "voxcpm2"),
			filepath.Join(clean, "VoxCPM", "models", "VoxCPM2"),
		)
		hfHomeDir = filepath.Join(clean, "cache")
	} else {
		// Dev / uv .venv repo layout: .venv\Scripts\python.exe + app.py
		rep.Layout = "venv_repo"
		workingDir = clean
		pythonPath = firstRegularFile(
			filepath.Join(clean, ".venv", "Scripts", "python.exe"),
			filepath.Join(clean, "venv", "Scripts", "python.exe"),
			filepath.Join(clean, "venv", "python.exe"),
			filepath.Join(clean, ".venv", "bin", "python"),
			filepath.Join(clean, "venv", "bin", "python"),
		)
		entryScript = firstRegularFile(
			filepath.Join(clean, "app.py"),
			filepath.Join(clean, "voxcpm_server.py"),
			filepath.Join(clean, "webui.py"),
		)
		modelDir = firstExistingDir(
			filepath.Join(clean, "models", "VoxCPM2"),
			filepath.Join(clean, "checkpoints", "VoxCPM2"),
			filepath.Join(clean, "VoxCPM2"),
		)
		hfHomeDir = filepath.Join(clean, "cache")
	}

	rep.WorkingDir = workingDir
	rep.PythonPath = pythonPath
	rep.EntryScript = entryScript
	rep.ModelDir = modelDir
	rep.PackagesDir = packagesDir
	rep.HFHomeDir = hfHomeDir

	checkFile := func(key, label, path string, required bool) {
		item := TTSPreflightItem{
			Key:      key,
			Label:    label,
			Path:     path,
			Required: required,
		}
		if path != "" {
			if fi, err := os.Stat(path); err == nil && !fi.IsDir() && fi.Size() > 0 {
				item.OK = true
				item.SizeBytes = fi.Size()
			}
		}
		if !item.OK {
			item.Detail = "文件缺失或为空"
			if required {
				rep.MissingItems = append(rep.MissingItems, label)
			}
		}
		rep.Items = append(rep.Items, item)
	}

	expectedPython := pythonPath
	if expectedPython == "" {
		if rep.Layout == "portable_bundle" {
			expectedPython = filepath.Join(clean, "python", "python.exe")
		} else {
			expectedPython = filepath.Join(clean, ".venv", "Scripts", "python.exe")
		}
	}
	checkFile("python", "Python 运行时可执行文件", expectedPython, true)

	expectedEntry := entryScript
	if expectedEntry == "" {
		if rep.Layout == "portable_bundle" {
			expectedEntry = filepath.Join(clean, "VoxCPM", "app.py")
		} else {
			expectedEntry = filepath.Join(clean, "app.py")
		}
	}
	checkFile("entry", "VoxCPM2 入口脚本 (app.py)", expectedEntry, true)

	if rep.Layout == "portable_bundle" {
		pkgPath := packagesDir
		if pkgPath == "" {
			pkgPath = filepath.Join(clean, "packages")
		}
		pkgOK := isDirNonEmpty(pkgPath)
		pkgItem := TTSPreflightItem{
			Key:      "packages",
			Label:    "便携依赖包目录 (packages)",
			Path:     pkgPath,
			OK:       pkgOK,
			Required: true,
		}
		if !pkgOK {
			pkgItem.Detail = "缺少 packages 依赖目录"
			rep.MissingItems = append(rep.MissingItems, "packages 依赖目录")
		}
		rep.Items = append(rep.Items, pkgItem)
	}

	mBase := modelDir
	if mBase == "" {
		mBase = filepath.Join(clean, "models", "VoxCPM2")
	}
	checkFile("model_safetensors", "VoxCPM2 主模型权重 (models\\VoxCPM2\\model.safetensors)", filepath.Join(mBase, "model.safetensors"), true)
	checkFile("audiovae", "AudioVAE 声学编解码器 (models\\VoxCPM2\\audiovae.pth)", filepath.Join(mBase, "audiovae.pth"), true)
	checkFile("config_json", "VoxCPM2 配置文件 (models\\VoxCPM2\\config.json)", filepath.Join(mBase, "config.json"), true)

	// Per-directory distlib SHA-256 verification (NEVER locked by a legacy global hold file!)
	distlibOK, distlibDetail := ValidateTTS2DistlibIntegrity(clean)
	rep.IntegrityVerified = distlibOK
	if !distlibOK {
		rep.IntegrityError = distlibDetail
		rep.MissingItems = append(rep.MissingItems, "distlib 启动器安全校验未通过")
	}
	rep.Items = append(rep.Items, TTSPreflightItem{
		Key:      "distlib_sha256",
		Label:    "便携 Python distlib 0.4.0 官方 SHA-256 校验（目录绑定）",
		Path:     filepath.Join(clean, "python", "Lib", "site-packages", "pip", "_vendor", "distlib"),
		OK:       distlibOK,
		Required: true,
		Detail:   distlibDetail,
	})

	rep.Complete = len(rep.MissingItems) == 0 && rep.IntegrityVerified
	rep.TotalSizeBytes = cachedDirSizeBytes(clean)
	rep.TotalSizeGB = math.Round(float64(rep.TotalSizeBytes)/(1024*1024*1024)*100) / 100

	if rep.Complete {
		rep.Summary = fmt.Sprintf("VoxCPM2 全部核心文件与官方 SHA-256 校验通过（占用 %.2f GB）", rep.TotalSizeGB)
	} else if !rep.IntegrityVerified {
		rep.Summary = "VoxCPM2 目录安全校验未通过：" + rep.IntegrityError
	} else {
		rep.Summary = fmt.Sprintf("VoxCPM2 缺少 %d 项核心组件：%s", len(rep.MissingItems), strings.Join(firstNStrings(rep.MissingItems, 3), "、"))
	}
	return rep
}

// ValidateTTS2DistlibIntegrity verifies the PyPI official distlib 0.4.0 launcher binaries
// strictly inside the given TTS2 directory. It NEVER inspects any global lock file from other drives,
// allows non-0.4.0 pip/distlib versions, and tolerates missing unused .exe wrappers while rejecting tampered binaries.
func ValidateTTS2DistlibIntegrity(rootDir string) (bool, string) {
	distlibDir := filepath.Join(rootDir, "python", "Lib", "site-packages", "pip", "_vendor", "distlib")
	if !isDir(distlibDir) {
		return true, "精简推理环境不含 pip/distlib，校验通过"
	}
	initFile := filepath.Join(distlibDir, "__init__.py")
	rawInit, err := os.ReadFile(initFile)
	if err != nil || !strings.Contains(string(rawInit), "'0.4.0'") {
		return true, "非 distlib 0.4.0 固定版本环境，兼容放行"
	}
	verifiedCount := 0
	for _, spec := range officialDistlib040Launchers {
		target := filepath.Join(distlibDir, spec.Name)
		fi, err := os.Stat(target)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return false, "运行环境启动器状态读取异常：" + target
		}
		if fi.IsDir() {
			continue
		}
		if fi.Size() != spec.Size {
			return false, fmt.Sprintf("运行环境文件大小异常：%s（实际 %d 字节，官方 %d 字节）", target, fi.Size(), spec.Size)
		}
		actualHash, err := fileSHA256Hex(target)
		if err != nil {
			return false, "安全校验读取失败：" + err.Error()
		}
		if !strings.EqualFold(actualHash, spec.SHA256) {
			return false, fmt.Sprintf("运行环境文件 SHA-256 与官方发行版不符：%s", target)
		}
		verifiedCount++
	}
	if verifiedCount == 0 {
		return true, "精简推理环境未附带 pip 启动器外壳，校验通过"
	}
	return true, fmt.Sprintf("%d 个官方 distlib 0.4.0 启动器 SHA-256 全部一致", verifiedCount)
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func firstExistingDir(dirs ...string) string {
	for _, d := range dirs {
		if strings.TrimSpace(d) != "" && isDir(d) {
			return d
		}
	}
	return ""
}

func isDirNonEmpty(dir string) bool {
	if !isDir(dir) {
		return false
	}
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) > 0
}

func hasFilesWithExt(dir, ext string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ext) {
			return true
		}
	}
	return false
}

func firstNStrings(items []string, n int) []string {
	if len(items) <= n {
		return items
	}
	return items[:n]
}

// cachedDirSizeBytes computes recursive directory byte size with a 5-minute TTL cache
// and symlink loop protection so frequent /status polls stay sub-millisecond.
func cachedDirSizeBytes(root string) int64 {
	key := strings.ToLower(filepath.Clean(root))
	dirSizeCacheMu.RLock()
	if entry, ok := dirSizeCache[key]; ok && time.Since(entry.measuredAt) < 5*time.Minute {
		dirSizeCacheMu.RUnlock()
		return entry.sizeBytes
	}
	dirSizeCacheMu.RUnlock()

	var total int64
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			nameLower := strings.ToLower(d.Name())
			if nameLower == ".locks" || nameLower == "__pycache__" {
				return filepath.SkipDir
			}
			return nil
		}
		if info, iErr := d.Info(); iErr == nil {
			total += info.Size()
		}
		return nil
	})

	dirSizeCacheMu.Lock()
	dirSizeCache[key] = dirSizeCacheEntry{sizeBytes: total, measuredAt: time.Now()}
	dirSizeCacheMu.Unlock()
	return total
}

// InvalidateDirSizeCache clears cached size measurements for a directory (e.g., after sync or download).
func InvalidateDirSizeCache(root string) {
	key := strings.ToLower(filepath.Clean(root))
	dirSizeCacheMu.Lock()
	delete(dirSizeCache, key)
	dirSizeCacheMu.Unlock()
}

// discoverDynamicTTSDirs returns ordered candidate directories across all fixed non-system drives
// without hardcoding any machine username.
func discoverDynamicTTSDirs(comp string) []string {
	var dirs []string
	users := SanitizedUserNames()
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))

	if comp == ComponentTTS1 {
		// 1. %LOCALAPPDATA%\HuahuaToolbox\tts-cache-root.txt (legacy & current cache root pointer)
		if cfgDir := ReadTTSCacheRootConfig(); cfgDir != "" {
			dirs = append(dirs, cfgDir)
		}
		// 2. <Drive>:\HuahuaToolboxCache\<user>\tts across all fixed non-system drives (D:..Z:)
		if runtime.GOOS == "windows" {
			drives := EnumerateNonSystemFixedDrives()
			for _, drv := range drives {
				for _, u := range users {
					dirs = append(dirs, filepath.Join(drv.Root, "HuahuaToolboxCache", u, "tts"))
				}
			}
			// Common Index-TTS2 folders on non-system drives (e.g. D:\Index-TTS2*, D:\IndexTTS2)
			for _, drv := range drives {
				if matches, err := filepath.Glob(filepath.Join(drv.Root, "Index-TTS2*")); err == nil {
					sort.Strings(matches)
					dirs = append(dirs, matches...)
				}
				dirs = append(dirs,
					filepath.Join(drv.Root, "IndexTTS2"),
					filepath.Join(drv.Root, "IndexTTS"),
				)
			}
		}
		if localAppData != "" {
			dirs = append(dirs,
				filepath.Join(localAppData, "HuahuaToolbox", "TTS运行环境"),
				filepath.Join(localAppData, "花花的工具箱", "tools", "Index-TTS2_ZZDH"),
				filepath.Join(localAppData, "花花的工具箱", "tools", "tts1"),
				filepath.Join(localAppData, "IndexTTS2"),
				filepath.Join(localAppData, "IndexTTS"),
			)
		}
		if runtime.GOOS == "windows" {
			dirs = append(dirs, `C:\IndexTTS2`, `C:\IndexTTS`)
		}
	} else {
		// TTS2 (VoxCPM2):
		// 0. Sibling / child directories relative to %LOCALAPPDATA%\HuahuaToolbox\tts-cache-root.txt
		if cfgDir := ReadTTSCacheRootConfig(); cfgDir != "" {
			parent := filepath.Dir(cfgDir)
			dirs = append(dirs,
				filepath.Join(parent, "tts2-runtime"),
				filepath.Join(parent, "VoxCPM"),
				filepath.Join(parent, "voxcpm"),
				filepath.Join(parent, "VoxCPM2"),
				filepath.Join(parent, "TTS2运行环境"),
				filepath.Join(cfgDir, "tts2-runtime"),
				filepath.Join(cfgDir, "VoxCPM"),
				filepath.Join(cfgDir, "voxcpm"),
			)
		}
		// 1. <Drive>:\HuahuaToolboxCache\<user>\tts2-runtime across all fixed non-system drives
		if runtime.GOOS == "windows" {
			drives := EnumerateNonSystemFixedDrives()
			for _, drv := range drives {
				for _, u := range users {
					dirs = append(dirs,
						filepath.Join(drv.Root, "HuahuaToolboxCache", u, "tts2-runtime"),
						filepath.Join(drv.Root, "HuahuaToolboxCache", u, "VoxCPM"),
					)
				}
			}
			// 2. <Drive>:\voxcpm (supports both portable and .venv layouts)
			for _, drv := range drives {
				dirs = append(dirs,
					filepath.Join(drv.Root, "voxcpm"),
					filepath.Join(drv.Root, "VoxCPM"),
					filepath.Join(drv.Root, "VoxCPM2"),
					filepath.Join(drv.Root, "tts2-runtime"),
				)
			}
		}
		if localAppData != "" {
			dirs = append(dirs,
				filepath.Join(localAppData, "HuahuaToolbox", "TTS2运行环境"),
				filepath.Join(localAppData, "花花的工具箱", "tools", "TTS2运行环境"),
				filepath.Join(localAppData, "花花的工具箱", "tools", "voxcpm"),
				filepath.Join(localAppData, "花花的工具箱", "tools", "tts2"),
				filepath.Join(localAppData, "VoxCPM"),
			)
		}
		if runtime.GOOS == "windows" {
			dirs = append(dirs, `C:\VoxCPM`)
		}
	}
	return dirs
}

