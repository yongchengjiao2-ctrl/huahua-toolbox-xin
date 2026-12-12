package editing

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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

	"huahua-toolbox/core-engine/internal/runtimehub"
	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// Unified Local Tools Discovery (drama-roughcut / overseas-roughcut / speech-vad /
// jianying-draft-split / jianying-draft-library / Photoshop / NVENC)
// ============================================================================

type RoughCutToolInfo struct {
	Available       bool     `json:"available"`
	RootDir         string   `json:"rootDir"`
	ToolsRoot       string   `json:"toolsRoot"`
	PythonExe       string   `json:"pythonExe"`
	RoughCutScript  string   `json:"roughcutScript"`
	OverseasScript  string   `json:"overseasScript"`
	OverseasReady   bool     `json:"overseasReady"`
	ModelsDir       string   `json:"modelsDir"`
	DetectedModels  []string `json:"detectedModels"`
	FunASRReady     bool     `json:"funasrReady"`
	WhisperReady    bool     `json:"whisperReady"`
	Hint            string   `json:"hint"`
}

type SpeechVADToolInfo struct {
	Available bool   `json:"available"`
	ExePath   string `json:"exePath"`
	ModelPath string `json:"modelPath"`
	RootDir   string `json:"rootDir"`
}

type DraftSplitToolInfo struct {
	Available     bool                       `json:"available"`
	RootDir       string                     `json:"rootDir"`
	SplitScript   string                     `json:"splitScript"`
	DraftScript   string                     `json:"draftScript"`
	Codec         timeline.JianyingCodecInfo `json:"codec"`
}

type DraftLibraryToolInfo struct {
	Available     bool   `json:"available"`
	ScriptPath    string `json:"scriptPath"`
	PythonExe     string `json:"pythonExe"`
	DraftSplitDir string `json:"draftSplitDir"`
}

type PhotoshopToolInfo struct {
	Available bool   `json:"available"`
	ExePath   string `json:"exePath"`
	Source    string `json:"source"` // running | known_path | registry | custom
}

type EditingToolsEnvironment struct {
	FFmpegAvailable    bool                 `json:"ffmpegAvailable"`
	FFmpegPath         string               `json:"ffmpegPath,omitempty"`
	FFprobePath        string               `json:"ffprobePath,omitempty"`
	NVENCAvailable     bool                 `json:"nvencAvailable"`
	RoughCut           RoughCutToolInfo     `json:"roughcut"`
	SpeechVAD          SpeechVADToolInfo    `json:"speechVad"`
	DraftSplit         DraftSplitToolInfo   `json:"draftSplit"`
	DraftLibrary       DraftLibraryToolInfo `json:"draftLibrary"`
	Photoshop          PhotoshopToolInfo    `json:"photoshop"`
	JianyingDrafts     string               `json:"jianyingDrafts,omitempty"`
	JianyingDraftRoots []string             `json:"jianyingDraftRoots,omitempty"`
	JianyingExe        string               `json:"jianyingExe,omitempty"`
}

var (
	nvencProbeMu     sync.Mutex
	nvencProbeCached map[string]bool
)

// collectToolSearchRoots returns candidate parent directories that may contain `tools/<toolName>` or `runtime-links.json`.
func collectToolSearchRoots(extraDirs ...string) []string {
	seen := make(map[string]bool)
	var roots []string
	add := func(dir string) {
		d := strings.TrimSpace(dir)
		if d == "" {
			return
		}
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			d = strings.ReplaceAll(d, "%LOCALAPPDATA%", localApp)
		}
		d = os.ExpandEnv(d)
		cleaned := filepath.Clean(d)
		key := strings.ToLower(cleaned)
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, cleaned)
	}

	if envTools := strings.TrimSpace(os.Getenv("HUAHUA_TOOLS_ROOT")); envTools != "" {
		add(envTools)
		add(filepath.Dir(envTools))
	}
	for _, d := range extraDirs {
		if strings.TrimSpace(d) == "" {
			continue
		}
		add(d)
		add(filepath.Dir(filepath.Clean(d)))
	}
	if exe, err := os.Executable(); err == nil {
		cur := filepath.Dir(exe)
		for i := 0; i < 4; i++ {
			add(cur)
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if wd, err := os.Getwd(); err == nil {
		cur := wd
		for i := 0; i < 6; i++ {
			add(cur)
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		add(filepath.Join(localApp, "花花的工具箱"))
		add(filepath.Join(localApp, "HuahuaToolboxV6"))
	}

	// Read runtime-links.json / config/source-links.json from discovered roots to pick up mounted tool roots
	initial := append([]string(nil), roots...)
	for _, r := range initial {
		for _, cfgRel := range []string{
			"runtime-links.json",
			filepath.Join("config", "runtime-links.json"),
			filepath.Join("config", "source-links.json"),
		} {
			cfgPath := filepath.Join(r, cfgRel)
			raw, err := os.ReadFile(cfgPath)
			if err != nil {
				continue
			}
			var parsed map[string]any
			if json.Unmarshal(raw, &parsed) != nil {
				continue
			}
			extractLinkedPaths(parsed, r, add)
		}
	}
	return roots
}

func extractLinkedPaths(m map[string]any, baseDir string, add func(string)) {
	for _, v := range m {
		switch tv := v.(type) {
		case string:
			s := strings.TrimSpace(tv)
			if s == "" || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
				continue
			}
			if strings.ContainsAny(s, `/\`) {
				p := s
				if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
					p = strings.ReplaceAll(p, "%LOCALAPPDATA%", localApp)
				}
				p = os.ExpandEnv(p)
				if !filepath.IsAbs(p) {
					p = filepath.Join(baseDir, p)
				}
				add(p)
				add(filepath.Dir(p))
			}
		case map[string]any:
			extractLinkedPaths(tv, baseDir, add)
		}
	}
}

func findSubpathInRoots(roots []string, relCandidates ...string) string {
	for _, root := range roots {
		for _, rel := range relCandidates {
			p := filepath.Join(root, rel)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return filepath.Clean(p)
			}
		}
	}
	return ""
}

func findDirInRoots(roots []string, relCandidates ...string) string {
	for _, root := range roots {
		for _, rel := range relCandidates {
			p := filepath.Join(root, rel)
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				return filepath.Clean(p)
			}
		}
	}
	return ""
}

// DiscoverEditingTools probes all real local engines and external tools installed on the host.
func (s *Service) DiscoverEditingTools() EditingToolsEnvironment {
	tc := s.Toolchain()
	env := EditingToolsEnvironment{
		FFmpegAvailable: tc.Available,
		FFmpegPath:      tc.FFmpegPath,
		FFprobePath:     tc.FFprobePath,
	}
	if s.sandbox.IsServerMode() {
		// In multi-tenant cloud server mode, never expose host local paths.
		env.FFmpegPath = ""
		env.FFprobePath = ""
		env.RoughCut.Hint = "云端隔离模式：使用 FFmpeg 语音活动切分引擎与标准 7.2 剧本对齐"
		return env
	}

	roots := collectToolSearchRoots(s.stateDir)
	env.NVENCAvailable = tc.Available && ProbeFFmpegNVENC(tc.FFmpegPath)
	env.JianyingDraftRoots = timeline.DiscoverAllJianyingDraftRoots()
	if len(env.JianyingDraftRoots) > 0 {
		env.JianyingDrafts = env.JianyingDraftRoots[0]
	} else {
		env.JianyingDrafts = timeline.DiscoverJianyingDraftRoot()
	}
	env.JianyingExe = timeline.DiscoverJianyingProExe()

	// 1. drama-roughcut & overseas-roughcut
	rcDir := ""
	if hubDir, ok := runtimehub.ResolveRoughcutDir(); ok && isRegularFile(filepath.Join(hubDir, "roughcut.py")) {
		rcDir = hubDir
	} else {
		rcDir = findDirInRoots(roots, filepath.Join("tools", "drama-roughcut"), "drama-roughcut")
	}
	if rcDir != "" {
		pyExe := filepath.Join(rcDir, "runtime", "python.exe")
		rcPy := filepath.Join(rcDir, "roughcut.py")
		modelsDir := filepath.Join(rcDir, "models")
		var detectedModels []string
		funasrReady := false
		whisperReady := false
		if entries, err := os.ReadDir(modelsDir); err == nil {
			for _, e := range entries {
				name := e.Name()
				lower := strings.ToLower(name)
				detectedModels = append(detectedModels, name)
				if strings.Contains(lower, "paraformer") || strings.Contains(lower, "funasr") || strings.Contains(lower, "fsmn") || strings.Contains(lower, "ct-punc") {
					funasrReady = true
				}
				if strings.Contains(lower, "whisper") {
					if isRegularFile(filepath.Join(modelsDir, name, "model.bin")) || isRegularFile(filepath.Join(modelsDir, name)) {
						whisperReady = true
					}
				}
			}
		}
		if !funasrReady && isRegularFile(filepath.Join(rcDir, "funasr_backend.py")) {
			// Also check nested model directories (e.g. models/funasr/...)
			_ = filepath.WalkDir(modelsDir, func(p string, d os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				ln := strings.ToLower(d.Name())
				if strings.Contains(ln, "paraformer") || strings.Contains(ln, "model.pt") || strings.Contains(ln, "model_quant.onnx") {
					funasrReady = true
					return io.EOF
				}
				return nil
			})
		}
		ovScript := findSubpathInRoots(roots,
			filepath.Join("tools", "overseas-roughcut", "overseas.py"),
			filepath.Join("overseas-roughcut", "overseas.py"),
		)
		toolsRoot := filepath.Dir(filepath.Dir(rcDir))
		if !strings.EqualFold(filepath.Base(filepath.Dir(rcDir)), "tools") {
			toolsRoot = filepath.Dir(rcDir)
		}
		rcReady := isRegularFile(pyExe) && isRegularFile(rcPy)
		ovReady := rcReady && ovScript != "" && whisperReady
		hint := "已就绪本地 Python 粗剪引擎"
		if rcReady {
			var caps []string
			if funasrReady {
				caps = append(caps, "FunASR Paraformer-ZH")
			}
			if whisperReady {
				caps = append(caps, "Whisper")
			}
			if len(caps) > 0 {
				hint = "已检测到本机真实引擎：" + strings.Join(caps, " + ")
			} else {
				hint = "检测到 roughcut.py，但 models/ 下未检测到权重文件，将按需提示或降级 FFmpeg 语音分段"
			}
		} else {
			hint = "未检测到本机 drama-roughcut Python 环境，自动降级为 FFmpeg 真实语音切分对齐"
		}
		env.RoughCut = RoughCutToolInfo{
			Available:      rcReady,
			RootDir:        rcDir,
			ToolsRoot:      toolsRoot,
			PythonExe:      pyExe,
			RoughCutScript: rcPy,
			OverseasScript: ovScript,
			OverseasReady:  ovReady,
			ModelsDir:      modelsDir,
			DetectedModels: detectedModels,
			FunASRReady:    funasrReady,
			WhisperReady:   whisperReady,
			Hint:           hint,
		}
	} else {
		env.RoughCut.Hint = "本机未安装 tools/drama-roughcut（FunASR + Whisper），当前使用 FFmpeg silencedetect / Silero VAD 真实语音切分降级模式"
	}

	// 2. speech-vad (whisper-vad-speech-segments.exe + silero-v5.1.2.bin)
	vadExe := findSubpathInRoots(roots,
		filepath.Join("tools", "speech-vad", "whisper-vad-speech-segments.exe"),
		filepath.Join("speech-vad", "whisper-vad-speech-segments.exe"),
	)
	if vadExe != "" {
		vadDir := filepath.Dir(vadExe)
		vadModel := filepath.Join(vadDir, "silero-v5.1.2.bin")
		env.SpeechVAD = SpeechVADToolInfo{
			Available: isRegularFile(vadModel),
			ExePath:   vadExe,
			ModelPath: vadModel,
			RootDir:   vadDir,
		}
	}

	// 3. jianying-draft-split (split.py + draft.py + codec/jy-draftc.exe)
	splitPy := findSubpathInRoots(roots,
		filepath.Join("tools", "jianying-draft-split", "split.py"),
		filepath.Join("jianying-draft-split", "split.py"),
	)
	draftPy := findSubpathInRoots(roots,
		filepath.Join("tools", "jianying-draft-split", "draft.py"),
		filepath.Join("jianying-draft-split", "draft.py"),
	)
	codecInfo := timeline.DiscoverJianyingDraftCodec(roots...)
	splitDir := ""
	if splitPy != "" {
		splitDir = filepath.Dir(splitPy)
	} else if draftPy != "" {
		splitDir = filepath.Dir(draftPy)
	}
	env.DraftSplit = DraftSplitToolInfo{
		Available:   splitPy != "" && draftPy != "",
		RootDir:     splitDir,
		SplitScript: splitPy,
		DraftScript: draftPy,
		Codec:       codecInfo,
	}

	// 4. jianying-draft-library (library.py)
	libPy := findSubpathInRoots(roots,
		filepath.Join("tools", "jianying-draft-library", "library.py"),
		filepath.Join("jianying-draft-library", "library.py"),
	)
	pyForLib := env.RoughCut.PythonExe
	if pyForLib == "" || !isRegularFile(pyForLib) {
		if p, err := exec.LookPath("python.exe"); err == nil {
			pyForLib = p
		} else if p, err := exec.LookPath("python"); err == nil {
			pyForLib = p
		}
	}
	env.DraftLibrary = DraftLibraryToolInfo{
		Available:     libPy != "" && pyForLib != "" && isRegularFile(pyForLib),
		ScriptPath:    libPy,
		PythonExe:     pyForLib,
		DraftSplitDir: splitDir,
	}

	// 5. Photoshop
	env.Photoshop = DiscoverPhotoshop("")
	return env
}

// DiscoverPhotoshop probes running Photoshop processes, common Adobe installation paths
// (including F:\文件\ps\Adobe Photoshop 2025\Photoshop.exe), and Windows Registry App Paths.
func DiscoverPhotoshop(customPath string) PhotoshopToolInfo {
	if p := strings.TrimSpace(customPath); p != "" && isRegularFile(p) {
		return PhotoshopToolInfo{Available: true, ExePath: filepath.Clean(p), Source: "custom"}
	}
	if envP := strings.TrimSpace(os.Getenv("HUAHUA_PHOTOSHOP_PATH")); envP != "" && isRegularFile(envP) {
		return PhotoshopToolInfo{Available: true, ExePath: filepath.Clean(envP), Source: "env"}
	}

	known := []string{
		`F:\文件\ps\Adobe Photoshop 2025\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2026\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2025\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2024\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2023\Photoshop.exe`,
		`C:\Program Files\Adobe\Adobe Photoshop 2022\Photoshop.exe`,
		`D:\Program Files\Adobe\Adobe Photoshop 2025\Photoshop.exe`,
		`D:\Program Files\Adobe\Adobe Photoshop 2024\Photoshop.exe`,
	}
	for _, cand := range known {
		if isRegularFile(cand) {
			return PhotoshopToolInfo{Available: true, ExePath: cand, Source: "known_path"}
		}
	}

	if runtime.GOOS == "windows" {
		// Check Windows Registry App Paths & Adobe Photoshop ApplicationPath
		regQueries := [][]string{
			{"query", `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\Photoshop.exe`, "/ve"},
			{"query", `HKLM\SOFTWARE\Adobe\Photoshop`, "/s", "/v", "ApplicationPath"},
		}
		for _, q := range regQueries {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			out, err := exec.CommandContext(ctx, "reg", q...).CombinedOutput()
			cancel()
			if err != nil {
				continue
			}
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				if !strings.Contains(line, "REG_SZ") {
					continue
				}
				idx := strings.Index(line, "REG_SZ")
				val := strings.TrimSpace(strings.Trim(line[idx+len("REG_SZ"):], `"`))
				if val == "" {
					continue
				}
				cand := val
				if !strings.HasSuffix(strings.ToLower(cand), ".exe") {
					cand = filepath.Join(cand, "Photoshop.exe")
				}
				if isRegularFile(cand) {
					return PhotoshopToolInfo{Available: true, ExePath: filepath.Clean(cand), Source: "registry"}
				}
			}
		}
	}

	return PhotoshopToolInfo{Available: false}
}

// ProbeFFmpegNVENC checks if the given ffmpeg binary actually supports and can initialize h264_nvenc on this GPU.
func ProbeFFmpegNVENC(ffmpegPath string) bool {
	if !isRegularFile(ffmpegPath) {
		return false
	}
	nvencProbeMu.Lock()
	if nvencProbeCached != nil {
		if v, ok := nvencProbeCached[ffmpegPath]; ok {
			nvencProbeMu.Unlock()
			return v
		}
	}
	nvencProbeMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ffmpegPath, "-hide_banner", "-encoders").CombinedOutput()
	supported := false
	if err == nil && strings.Contains(string(out), "h264_nvenc") {
		// Dry-run 1 frame encode into null muxer to confirm NVIDIA driver/GPU can actually run NVENC!
		tCtx, tCancel := context.WithTimeout(context.Background(), 6*time.Second)
		testCmd := exec.CommandContext(tCtx, ffmpegPath,
			"-hide_banner", "-nostdin", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=black:s=256x256:r=30:d=0.1",
			"-frames:v", "1",
			"-c:v", "h264_nvenc", "-preset", "p1", "-f", "null", "-",
		)
		if testCmd.Run() == nil {
			supported = true
		}
		tCancel()
	}

	nvencProbeMu.Lock()
	if nvencProbeCached == nil {
		nvencProbeCached = make(map[string]bool)
	}
	nvencProbeCached[ffmpegPath] = supported
	nvencProbeMu.Unlock()
	return supported
}

// ============================================================================
// Speech VAD Engine: Silero v5.1.2 (whisper-vad-speech-segments.exe) + FFmpeg silencedetect fallback
// ============================================================================

type SpeechVADResult struct {
	Engine          string       `json:"engine"` // "silero_vad" | "ffmpeg_silencedetect" | "none"
	DurationUs      int64        `json:"durationUs"`
	SpeechSpansMs   []TimeSpanMs `json:"speechSpansMs"`
	SilenceSpansMs  []TimeSpanMs `json:"silenceSpansMs"`
	SafeCutPointsMs []int64      `json:"safeCutPointsMs"`
	Note            string       `json:"note"`
}

var (
	reSileroSpeechSeg = regexp.MustCompile(`Speech segment \d+:\s*start\s*=\s*([\d.]+),\s*end\s*=\s*([\d.]+)`)
	reFFSilenceStart  = regexp.MustCompile(`silence_start:\s*([\d.]+)`)
	reFFSilenceEnd    = regexp.MustCompile(`silence_end:\s*([\d.]+)`)
	reFFScenePts      = regexp.MustCompile(`pts_time:(\d+(?:\.\d+)?)`)
	reFFMeanVolume    = regexp.MustCompile(`mean_volume:\s*(-?\d+(?:\.\d+)?)\s*dB`)
)

// DetectSpeechSegments runs real Silero VAD (via whisper-vad-speech-segments.exe + silero-v5.1.2.bin) when installed,
// or smoothly falls back to real FFmpeg silencedetect audio analysis.
// Uses an ASCII temporary working directory so C++ whisper-vad never fails on non-ASCII Windows paths.
func DetectSpeechSegments(ctx context.Context, tc FFmpegToolchain, mediaPath string, vad SpeechVADToolInfo) (*SpeechVADResult, error) {
	if !isRegularFile(mediaPath) {
		return nil, fmt.Errorf("待分析媒体文件不存在: %s", filepath.Base(mediaPath))
	}
	pm, err := ProbeMediaFile(ctx, tc, mediaPath)
	if err != nil {
		return nil, err
	}
	durUs := pm.DurationUs
	if durUs <= 0 {
		durUs = 1_000_000
	}
	res := &SpeechVADResult{
		DurationUs: durUs,
		Engine:     "none",
	}
	if !tc.Available {
		res.Note = "FFmpeg 未就绪，无法执行音频人声分析"
		return res, nil
	}
	if !pm.HasAudio {
		res.Engine = "no_audio"
		res.SilenceSpansMs = []TimeSpanMs{{StartMs: 0, EndMs: durUs / 1000, Label: "无音轨静默"}}
		res.Note = "源视频无音轨，全段可安全切分"
		return res, nil
	}

	// Attempt Priority 1: Real Silero v5.1.2 VAD via whisper-vad-speech-segments.exe
	if vad.Available && isRegularFile(vad.ExePath) && isRegularFile(vad.ModelPath) {
		if speechMs, vErr := runSileroVADProcess(ctx, tc.FFmpegPath, mediaPath, vad); vErr == nil {
			res.Engine = "silero_vad"
			res.SpeechSpansMs = speechMs
			res.SilenceSpansMs, res.SafeCutPointsMs = deriveSilencesAndSafeCuts(speechMs, durUs/1000)
			res.Note = fmt.Sprintf("Silero v5.1.2 VAD 检测到 %d 段人声活动与 %d 处防切嘴安全间隙", len(res.SpeechSpansMs), len(res.SilenceSpansMs))
			return res, nil
		}
	}

	// Fallback Priority 2: Real FFmpeg silencedetect audio analysis
	speechMs, silencesMs, fErr := runFFmpegSilenceSpeechDetect(ctx, tc.FFmpegPath, mediaPath, durUs/1000)
	if fErr != nil {
		return nil, fErr
	}
	res.Engine = "ffmpeg_silencedetect"
	res.SpeechSpansMs = speechMs
	res.SilenceSpansMs = silencesMs
	for _, sil := range silencesMs {
		if sil.EndMs-sil.StartMs >= 360 {
			res.SafeCutPointsMs = append(res.SafeCutPointsMs, (sil.StartMs+sil.EndMs)/2)
		}
	}
	res.Note = fmt.Sprintf("FFmpeg silencedetect 检测到 %d 段人声活动与 %d 处安全静音间隙", len(res.SpeechSpansMs), len(res.SilenceSpansMs))
	return res, nil
}

func runSileroVADProcess(ctx context.Context, ffmpegPath, mediaPath string, vad SpeechVADToolInfo) ([]TimeSpanMs, error) {
	// Always use a clean ASCII temp dir to avoid Windows ANSI path encoding bugs in C++ whisper-vad!
	workDir, err := os.MkdirTemp("", "hhvad-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(workDir)

	wavPath := filepath.Join(workDir, "voice.wav")
	extCtx, extCancel := context.WithTimeout(ctx, 90*time.Second)
	extCmd := exec.CommandContext(extCtx, ffmpegPath,
		"-y", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-i", mediaPath,
		"-map", "0:a:0",
		"-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le",
		wavPath,
	)
	extOut, extErr := extCmd.CombinedOutput()
	extCancel()
	if extErr != nil || !isRegularFile(wavPath) {
		return nil, fmt.Errorf("提取 16kHz VAD 音频失败: %v (%s)", extErr, strings.TrimSpace(string(extOut)))
	}

	modelDst := filepath.Join(workDir, "vad.bin")
	if err := copyFileBuffer8MB(vad.ModelPath, modelDst); err != nil {
		return nil, fmt.Errorf("准备 Silero 模型副本失败: %w", err)
	}

	vadCtx, vadCancel := context.WithTimeout(ctx, 120*time.Second)
	defer vadCancel()
	cmd := exec.CommandContext(vadCtx, vad.ExePath,
		"-f", "voice.wav",
		"-vm", "vad.bin",
		"-t", "2",
		"-vt", "0.5",
		"-vsd", "100",
		"-vp", "30",
		"-np",
	)
	cmd.Dir = workDir
	outBytes, runErr := cmd.CombinedOutput()
	outText := string(outBytes)
	if runErr != nil {
		return nil, fmt.Errorf("whisper-vad-speech-segments 执行失败: %w (%s)", runErr, strings.TrimSpace(outText))
	}
	if !strings.Contains(strings.ToLower(outText), "speech segments") {
		return nil, fmt.Errorf("Silero VAD 未返回有效人声段输出: %s", strings.TrimSpace(outText))
	}

	// Output timestamps from whisper-vad-speech-segments.exe are in centiseconds (1/100 s -> * 10 = ms)!
	var spans []TimeSpanMs
	for _, m := range reSileroSpeechSeg.FindAllStringSubmatch(outText, -1) {
		a, err1 := strconv.ParseFloat(m[1], 64)
		b, err2 := strconv.ParseFloat(m[2], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		stMs := int64(math.Round(a * 10.0))
		edMs := int64(math.Round(b * 10.0))
		if edMs > stMs {
			spans = append(spans, TimeSpanMs{StartMs: stMs, EndMs: edMs, Label: "Silero VAD 人声"})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].StartMs < spans[j].StartMs })
	return spans, nil
}

func runFFmpegSilenceSpeechDetect(ctx context.Context, ffmpegPath, mediaPath string, durMs int64) (speech []TimeSpanMs, silences []TimeSpanMs, err error) {
	runCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, ffmpegPath,
		"-hide_banner", "-nostdin", "-i", mediaPath,
		"-vn", "-af", "silencedetect=noise=-35dB:d=0.25",
		"-f", "null", "-",
	)
	outBytes, runErr := cmd.CombinedOutput()
	if runErr != nil && len(outBytes) == 0 {
		return nil, nil, fmt.Errorf("FFmpeg silencedetect 分析失败: %w", runErr)
	}
	logText := string(outBytes)

	var starts []float64
	var ends []float64
	for _, line := range strings.Split(logText, "\n") {
		if m := reFFSilenceStart.FindStringSubmatch(line); m != nil {
			if v, e := strconv.ParseFloat(m[1], 64); e == nil {
				starts = append(starts, v)
			}
		}
		if m := reFFSilenceEnd.FindStringSubmatch(line); m != nil {
			if v, e := strconv.ParseFloat(m[1], 64); e == nil {
				ends = append(ends, v)
			}
		}
	}

	for i, stSec := range starts {
		stMs := int64(math.Round(stSec * 1000))
		edMs := durMs
		if i < len(ends) {
			edMs = int64(math.Round(ends[i] * 1000))
		}
		if stMs < 0 {
			stMs = 0
		}
		if edMs > durMs {
			edMs = durMs
		}
		if edMs > stMs+50 {
			silences = append(silences, TimeSpanMs{StartMs: stMs, EndMs: edMs, Label: "静音间隙"})
		}
	}

	// Complement of silences = active speech spans
	cursor := int64(0)
	for _, sil := range silences {
		if sil.StartMs > cursor+80 {
			speech = append(speech, TimeSpanMs{StartMs: cursor, EndMs: sil.StartMs, Label: "语音活动段"})
		}
		if sil.EndMs > cursor {
			cursor = sil.EndMs
		}
	}
	if durMs > cursor+80 {
		speech = append(speech, TimeSpanMs{StartMs: cursor, EndMs: durMs, Label: "语音活动段"})
	}
	return speech, silences, nil
}

func deriveSilencesAndSafeCuts(speech []TimeSpanMs, totalMs int64) (silences []TimeSpanMs, safeCuts []int64) {
	cursor := int64(0)
	for _, sp := range speech {
		if sp.StartMs-cursor >= 180 {
			silences = append(silences, TimeSpanMs{StartMs: cursor, EndMs: sp.StartMs, Label: "VAD 人声间隙"})
			// Same 0.65s pause / 0.18s edge clearance preference as original split.py
			if sp.StartMs-cursor >= 360 {
				safeCuts = append(safeCuts, (cursor+sp.StartMs)/2)
			}
		}
		if sp.EndMs > cursor {
			cursor = sp.EndMs
		}
	}
	if totalMs-cursor >= 180 {
		silences = append(silences, TimeSpanMs{StartMs: cursor, EndMs: totalMs, Label: "片尾静默"})
	}
	return silences, safeCuts
}

// ============================================================================
// Real FFmpeg Media Analysis Helpers (Scene Cuts + 16kHz PCM RMS Onsets/Beats)
// ============================================================================

// DetectVideoSceneCuts runs real FFmpeg `select='gt(scene,threshold)',showinfo` to extract shot boundaries (seconds).
func DetectVideoSceneCuts(ctx context.Context, ffmpegPath, mediaPath string, threshold float64) ([]float64, error) {
	if !isRegularFile(ffmpegPath) {
		return nil, errors.New("FFmpeg 未就绪")
	}
	if threshold <= 0 || threshold >= 1 {
		threshold = 0.3
	}
	runCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	vf := fmt.Sprintf("scale=160:-2,select='gt(scene,%.2f)',showinfo", threshold)
	cmd := exec.CommandContext(runCtx, ffmpegPath,
		"-hide_banner", "-nostdin",
		"-i", mediaPath,
		"-an", "-vf", vf, "-fps_mode", "vfr",
		"-f", "null", "-",
	)
	outBytes, err := cmd.CombinedOutput()
	if err != nil && len(outBytes) == 0 {
		return nil, fmt.Errorf("FFmpeg 镜头切换点检测失败: %w", err)
	}
	var cuts []float64
	seen := make(map[int64]bool)
	for _, m := range reFFScenePts.FindAllStringSubmatch(string(outBytes), -1) {
		if v, e := strconv.ParseFloat(m[1], 64); e == nil && v > 0.05 {
			k := int64(math.Round(v * 100))
			if !seen[k] {
				seen[k] = true
				cuts = append(cuts, math.Round(v*1000)/1000)
			}
		}
	}
	sort.Float64s(cuts)
	return cuts, nil
}

// AnalyzeAudioPCM16kRMS decodes ANY audio/video track (mp3, wav, m4a, flac, mp4...) via FFmpeg into 16kHz mono s16le PCM
// and computes per-window RMS energy (windowSec=0.1s) plus real onset/beat timestamps (seconds).
func AnalyzeAudioPCM16kRMS(ctx context.Context, ffmpegPath, mediaPath string, maxDurationSec float64) (rmsBuckets []float64, beatTimes []float64, err error) {
	const sampleRate = 16000
	const windowSamples = 1600 // 0.1s per bucket
	var pcm []byte

	if isRegularFile(ffmpegPath) {
		runCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-i", mediaPath}
		if maxDurationSec > 0 {
			args = append(args, "-t", fmt.Sprintf("%.3f", maxDurationSec))
		}
		args = append(args, "-vn", "-ac", "1", "-ar", strconv.Itoa(sampleRate), "-f", "s16le", "pipe:1")
		cmd := exec.CommandContext(runCtx, ffmpegPath, args...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if runErr := cmd.Run(); runErr != nil {
			return nil, nil, fmt.Errorf("FFmpeg 16kHz PCM 解码失败: %w (%s)", runErr, strings.TrimSpace(stderr.String()))
		}
		pcm = stdout.Bytes()
	} else {
		// Pure-Go fallback for standard 16-bit PCM WAV files when FFmpeg is absent (clean PC test)
		raw, rErr := os.ReadFile(mediaPath)
		if rErr != nil || len(raw) <= 44 || string(raw[:4]) != "RIFF" {
			return nil, nil, errors.New("FFmpeg 未就绪且音频不是标准 PCM WAV")
		}
		pcm = raw[44:]
	}

	if len(pcm) < 4 {
		return nil, nil, nil
	}

	winBytes := windowSamples * 2
	for off := 0; off+2 <= len(pcm); off += winBytes {
		end := off + winBytes
		if end > len(pcm) {
			end = len(pcm)
		}
		var sumSq float64
		count := 0
		for j := off; j+1 < end; j += 2 {
			sample := int16(binary.LittleEndian.Uint16(pcm[j : j+2]))
			v := float64(sample)
			sumSq += v * v
			count++
		}
		if count > 0 {
			rmsBuckets = append(rmsBuckets, math.Sqrt(sumSq/float64(count)))
		}
	}

	// Real onset / beat peak picking over RMS energy flux (local window mean * 1.18, min gap 0.35s)
	lastBeat := -1.0
	for i := 1; i < len(rmsBuckets)-1; i++ {
		lo := i - 3
		if lo < 0 {
			lo = 0
		}
		hi := i + 3
		if hi >= len(rmsBuckets) {
			hi = len(rmsBuckets) - 1
		}
		var localSum float64
		localN := 0
		for k := lo; k <= hi; k++ {
			if k == i {
				continue
			}
			localSum += rmsBuckets[k]
			localN++
		}
		if localN == 0 {
			continue
		}
		localMean := localSum / float64(localN)
		t := float64(i) * 0.1
		if rmsBuckets[i] > 200 && rmsBuckets[i] > localMean*1.16 && rmsBuckets[i] >= rmsBuckets[i-1] && rmsBuckets[i] >= rmsBuckets[i+1] && t-lastBeat >= 0.35 {
			beatTimes = append(beatTimes, math.Round(t*100)/100)
			lastBeat = t
		}
	}
	return rmsBuckets, beatTimes, nil
}

// copyFileBuffer8MB copies a file using a fixed 8MB buffer (zero whole-file memory read / zero OOM on multi-GB videos).
func copyFileBuffer8MB(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + "." + newHexID(6) + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	buf := make([]byte, 8*1024*1024)
	if _, err := io.CopyBuffer(out, in, buf); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
