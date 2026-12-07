package ttsruntime

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/runtimehub"
)

const (
	maxLogLines        = 1000
	startupGraceWindow = 20 * time.Minute
)

// Options configures a ttsruntime.Manager.
type Options struct {
	RuntimeMgr          *runtimehub.Manager
	DataDir             string
	PatchesDir          string
	OutputConfigPath    string
	CacheRootConfigPath string
	Mode                string // "local" | "server"

	// Testability hooks (default to real system probes when nil)
	GPUProbeFn        func(ctx context.Context) GPUInfo
	PortProbeFn       func(endpoint string) bool
	DrivesProbeFn     func() []runtimehub.DriveSpaceInfo
	ProcessLauncherFn func(ctx context.Context, engine string, cmd *exec.Cmd, logBuf *ringLogBuffer, logFile string) (int, error)
}

type ringLogBuffer struct {
	mu    sync.RWMutex
	lines []string
	cap   int
}

func newRingLogBuffer(capacity int) *ringLogBuffer {
	if capacity <= 0 {
		capacity = maxLogLines
	}
	return &ringLogBuffer{
		lines: make([]string, 0, capacity),
		cap:   capacity,
	}
}

func (b *ringLogBuffer) Append(line string) {
	clean := strings.TrimRight(line, "\r\n")
	if clean == "" {
		return
	}
	tsLine := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), clean)
	b.mu.Lock()
	if len(b.lines) >= b.cap {
		copy(b.lines, b.lines[1:])
		b.lines[len(b.lines)-1] = tsLine
	} else {
		b.lines = append(b.lines, tsLine)
	}
	b.mu.Unlock()
}

func (b *ringLogBuffer) Snapshot(limit int) []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if len(b.lines) == 0 {
		return []string{}
	}
	if limit <= 0 || limit >= len(b.lines) {
		return append([]string(nil), b.lines...)
	}
	return append([]string(nil), b.lines[len(b.lines)-limit:]...)
}

type managedEngine struct {
	engine         string
	displayName    string
	port           int
	state          string
	reusedExternal bool
	pid            int
	cmd            *exec.Cmd
	activeDevice   string
	devicePolicy   string
	lastError      string
	startedAt      *time.Time
	logFile        string
	logs           *ringLogBuffer
	syncJob        *SyncJobState
}

// Manager orchestrates real local Index-TTS2 (7860) and VoxCPM2 (8808) lifecycles,
// GPU VRAM cooperation, hot output-dir switching, patch injection, and Gradio synthesis.
type Manager struct {
	mu                  sync.RWMutex
	runtimeMgr          *runtimehub.Manager
	dataDir             string
	patchesDir          string
	outputConfigPath    string
	cacheRootConfigPath string
	mode                string

	gpuProbeFn        func(ctx context.Context) GPUInfo
	portProbeFn       func(endpoint string) bool
	drivesProbeFn     func() []runtimehub.DriveSpaceInfo
	processLauncherFn func(ctx context.Context, engine string, cmd *exec.Cmd, logBuf *ringLogBuffer, logFile string) (int, error)

	engines     map[string]*managedEngine
	autoStartMu sync.Mutex
}

var (
	defaultMgrMu sync.RWMutex
	defaultMgr   *Manager
)

// SetDefaultManager registers the process-wide ttsruntime Manager.
func SetDefaultManager(m *Manager) {
	defaultMgrMu.Lock()
	defaultMgr = m
	defaultMgrMu.Unlock()
}

// DefaultManager returns the global ttsruntime Manager, initializing it lazily if needed.
func DefaultManager() *Manager {
	defaultMgrMu.RLock()
	m := defaultMgr
	defaultMgrMu.RUnlock()
	if m != nil {
		return m
	}
	defaultMgrMu.Lock()
	defer defaultMgrMu.Unlock()
	if defaultMgr != nil {
		return defaultMgr
	}
	defaultMgr = NewManager(Options{})
	return defaultMgr
}

// NewManager creates a new TTS runtime manager wired to runtimehub.
func NewManager(opts Options) *Manager {
	rtMgr := opts.RuntimeMgr
	if rtMgr == nil {
		rtMgr = runtimehub.DefaultManager()
	}

	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		if env := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); env != "" {
			dataDir = filepath.Join(env, "ttsruntime")
		} else if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			dataDir = filepath.Join(localApp, "HuahuaToolboxV6", "ttsruntime")
		} else {
			dataDir = filepath.Join(os.TempDir(), "HuahuaToolboxV6", "ttsruntime")
		}
	}
	_ = os.MkdirAll(dataDir, 0o755)

	outputCfg := strings.TrimSpace(opts.OutputConfigPath)
	if outputCfg == "" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			outputCfg = filepath.Join(localApp, "HuahuaToolbox", "tts-output-dir.txt")
		} else {
			outputCfg = filepath.Join(dataDir, "tts-output-dir.txt")
		}
	}

	cacheCfg := strings.TrimSpace(opts.CacheRootConfigPath)
	if cacheCfg == "" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			cacheCfg = filepath.Join(localApp, "HuahuaToolbox", "tts-cache-root.txt")
		} else {
			cacheCfg = filepath.Join(dataDir, "tts-cache-root.txt")
		}
	}

	gpuProbe := opts.GPUProbeFn
	if gpuProbe == nil {
		gpuProbe = ProbeGPU
	}
	portProbe := opts.PortProbeFn
	if portProbe == nil {
		portProbe = ProbeLocalHTTPEndpoint
	}
	drivesProbe := opts.DrivesProbeFn
	if drivesProbe == nil {
		drivesProbe = runtimehub.EnumerateNonSystemFixedDrives
	}

	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = "local"
	}

	m := &Manager{
		runtimeMgr:          rtMgr,
		dataDir:             dataDir,
		patchesDir:          strings.TrimSpace(opts.PatchesDir),
		outputConfigPath:    outputCfg,
		cacheRootConfigPath: cacheCfg,
		mode:                mode,
		gpuProbeFn:          gpuProbe,
		portProbeFn:         portProbe,
		drivesProbeFn:       drivesProbe,
		processLauncherFn:   opts.ProcessLauncherFn,
		engines: map[string]*managedEngine{
			EngineTTS1: {
				engine:       EngineTTS1,
				displayName:  "Index-TTS2 配音引擎",
				port:         runtimehub.DefaultTTS1Port,
				state:        StateStopped,
				devicePolicy: PolicyAuto,
				logFile:      filepath.Join(dataDir, "tts1-start.log"),
				logs:         newRingLogBuffer(maxLogLines),
				syncJob:      &SyncJobState{Engine: EngineTTS1, Status: SyncIdle},
			},
			EngineTTS2: {
				engine:       EngineTTS2,
				displayName:  "VoxCPM2 情感克隆引擎",
				port:         runtimehub.DefaultTTS2Port,
				state:        StateStopped,
				devicePolicy: PolicyAuto,
				logFile:      filepath.Join(dataDir, "tts2-start.log"),
				logs:         newRingLogBuffer(maxLogLines),
				syncJob:      &SyncJobState{Engine: EngineTTS2, Status: SyncIdle},
			},
		},
	}
	return m
}

func normalizeEngine(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tts1", "tts-1", "indextts", "indextts2":
		return EngineTTS1, true
	case "tts2", "tts-2", "voxcpm", "voxcpm2":
		return EngineTTS2, true
	default:
		return "", false
	}
}

// ResolveWebUIPatchPath locates tools/tts-patches/webui.py without hardcoded workstation paths.
func (m *Manager) ResolveWebUIPatchPath() string {
	var candidates []string
	if m.patchesDir != "" {
		candidates = append(candidates,
			filepath.Join(m.patchesDir, "webui.py"),
			m.patchesDir,
		)
	}
	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_TTS_PATCHES_DIR")); envDir != "" {
		candidates = append(candidates,
			filepath.Join(envDir, "webui.py"),
			envDir,
		)
	}
	walkAncestors := func(start string) {
		cur := start
		for i := 0; i < 7 && cur != ""; i++ {
			candidates = append(candidates, filepath.Join(cur, "tools", "tts-patches", "webui.py"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if exe, err := os.Executable(); err == nil {
		walkAncestors(filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		walkAncestors(wd)
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		candidates = append(candidates,
			filepath.Join(localApp, "HuahuaToolboxV6", "tools", "tts-patches", "webui.py"),
			filepath.Join(localApp, "花花的工具箱", "tools", "tts-patches", "webui.py"),
		)
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() && fi.Size() > 1000 {
			return filepath.Clean(c)
		}
	}
	return ""
}

// ApplyTTS1WebUIPatch atomically updates <workingDir>/webui.py from tools/tts-patches/webui.py if changed.
func (m *Manager) ApplyTTS1WebUIPatch(workingDir string) (patchPath string, updated bool, err error) {
	patchPath = m.ResolveWebUIPatchPath()
	if patchPath == "" {
		return "", false, nil
	}
	srcRaw, err := os.ReadFile(patchPath)
	if err != nil {
		return patchPath, false, fmt.Errorf("读取 TTS1 补丁脚本失败：%w", err)
	}
	target := filepath.Join(workingDir, "webui.py")
	if dstRaw, rErr := os.ReadFile(target); rErr == nil {
		srcSum := sha256.Sum256(srcRaw)
		dstSum := sha256.Sum256(dstRaw)
		if bytes.Equal(srcSum[:], dstSum[:]) {
			return patchPath, false, nil
		}
	}
	if err := writeFileAtomic(target, srcRaw, 0o644); err != nil {
		return patchPath, false, fmt.Errorf("应用 TTS1 webui.py 补丁失败：%w", err)
	}
	return patchPath, true, nil
}

// GetTTS1OutputDir returns the active hot-switchable TTS1 output directory.
func (m *Manager) GetTTS1OutputDir() string {
	if raw, err := os.ReadFile(m.outputConfigPath); err == nil {
		cleaned := strings.TrimSpace(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"))
		if cleaned != "" {
			return cleaned
		}
	}
	return m.defaultNonSystemOutputDir()
}

func (m *Manager) defaultNonSystemOutputDir() string {
	drives := m.sortedNonSystemDrives()
	user := "user"
	if users := runtimehub.SanitizedUserNames(); len(users) > 0 {
		user = users[0]
	}
	if len(drives) > 0 {
		return filepath.Join(drives[0].Root, "花花TTS配音", user)
	}
	return filepath.Join(m.dataDir, "outputs")
}

// SetTTS1OutputDir validates writability and atomically writes tts-output-dir.txt WITHOUT restarting TTS1.
func (m *Manager) SetTTS1OutputDir(rawDir string) (string, error) {
	clean := strings.TrimSpace(rawDir)
	if clean == "" || strings.ContainsRune(clean, 0) {
		return "", fmt.Errorf("%w: 目录路径不能为空", ErrInvalidOutputDir)
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return "", fmt.Errorf("%w: 无法解析路径 %q (%v)", ErrInvalidOutputDir, clean, err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", fmt.Errorf("%w: 无法创建目录 %s (%v)", ErrInvalidOutputDir, abs, err)
	}

	// Real writability probe matching MainForm.Tts.cs:1145-1146
	probeFile := filepath.Join(abs, ".huahua-write-test-"+randomHex(6))
	f, err := os.OpenFile(probeFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("%w: 目标目录不可写 (%v)", ErrInvalidOutputDir, err)
	}
	_, wErr := f.Write([]byte{0})
	_ = f.Close()
	_ = os.Remove(probeFile)
	if wErr != nil {
		return "", fmt.Errorf("%w: 目标目录写入测试失败 (%v)", ErrInvalidOutputDir, wErr)
	}

	if err := writeFileAtomic(m.outputConfigPath, []byte(abs), 0o600); err != nil {
		return "", fmt.Errorf("原子写入 tts-output-dir.txt 失败：%w", err)
	}

	m.mu.RLock()
	eng := m.engines[EngineTTS1]
	m.mu.RUnlock()
	if eng != nil {
		eng.logs.Append("输出目录已热切换为：" + abs + "（无需重启模型，已填台词与参考音频保持不变）")
	}
	return abs, nil
}

// GetStatus aggregates live runtimehub preflight, GPU VRAM, non-system drive space, and process/port state.
func (m *Manager) GetStatus(ctx context.Context) *StatusSnapshot {
	if ctx == nil {
		ctx = context.Background()
	}
	gpu := m.gpuProbeFn(ctx)
	drives := m.sortedNonSystemDrives()
	rtSnap := m.runtimeMgr.GetStatus()

	var comp1, comp2 *runtimehub.ComponentStatus
	if rtSnap != nil && rtSnap.Components != nil {
		comp1 = rtSnap.Components[runtimehub.ComponentTTS1]
		comp2 = rtSnap.Components[runtimehub.ComponentTTS2]
	}

	tts1Status := m.buildEngineStatus(EngineTTS1, comp1, drives, gpu)
	tts2Status := m.buildEngineStatus(EngineTTS2, comp2, drives, gpu)

	ffPath, _, ffOK := m.runtimeMgr.ResolveFFmpegPath()

	return &StatusSnapshot{
		TTS1:             tts1Status,
		TTS2:             tts2Status,
		GPU:              gpu,
		DataDrives:       drives,
		FFmpegAvailable:  ffOK,
		FFmpegPath:       ffPath,
		OutputConfigPath: m.outputConfigPath,
		CheckedAt:        time.Now(),
	}
}

func (m *Manager) buildEngineStatus(engine string, comp *runtimehub.ComponentStatus, drives []runtimehub.DriveSpaceInfo, gpu GPUInfo) *EngineStatus {
	m.mu.Lock()
	me := m.engines[engine]
	port := me.port
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", port)
	if comp != nil && strings.TrimSpace(comp.EndpointURL) != "" {
		endpoint = strings.TrimRight(strings.TrimSpace(comp.EndpointURL), "/")
	}

	alive := m.portProbeFn(endpoint)

	// Reconcile state with real HTTP port liveness
	if alive {
		if me.state != StateRunning {
			if me.cmd == nil || me.pid == 0 {
				me.reusedExternal = true
				if extPID := findListeningPIDOnPort(port); extPID > 0 {
					me.pid = extPID
				}
			}
			me.state = StateRunning
			me.lastError = ""
		}
		if me.activeDevice == "" {
			if engine == EngineTTS1 {
				if gpu.Available {
					me.activeDevice = "cuda"
				} else {
					me.activeDevice = "cpu"
				}
			} else {
				me.activeDevice = gpu.RecommendedTTS2
			}
		}
	} else {
		if me.state == StateRunning {
			me.state = StateStopped
			me.reusedExternal = false
			if me.cmd == nil {
				me.pid = 0
			}
		} else if me.state == StateStarting && me.startedAt != nil && time.Since(*me.startedAt) > startupGraceWindow {
			me.state = StateError
			if me.lastError == "" {
				me.lastError = "模型启动超过 20 分钟仍未就绪，请检查启动日志"
			}
		}
	}

	stateCopy := me.state
	reusedCopy := me.reusedExternal
	pidCopy := me.pid
	devCopy := me.activeDevice
	polCopy := me.devicePolicy
	errCopy := me.lastError
	logFileCopy := me.logFile
	var startedCopy *time.Time
	if me.startedAt != nil {
		t := *me.startedAt
		startedCopy = &t
	}
	var syncCopy *SyncJobState
	if me.syncJob != nil {
		cp := *me.syncJob
		syncCopy = &cp
	}
	displayName := me.displayName
	m.mu.Unlock()

	var preflight *runtimehub.TTSPreflightReport
	var activePath, managedDir string
	if comp != nil {
		activePath = comp.ActivePath
		managedDir = comp.ManagedDir
		if comp.Preflight != nil {
			cp := *comp.Preflight
			preflight = &cp
		}
	}
	if preflight == nil {
		preflight = runtimehub.InspectTTSPreflight(engine, activePath)
	}

	reqGB := 25
	minBytes := MinTTS1DiskBytes
	if engine == EngineTTS2 {
		reqGB = 20
		minBytes = MinTTS2DiskBytes
	}
	diskOK := false
	recDrive := ""
	if len(drives) > 0 {
		recDrive = drives[0].Drive
		if drives[0].FreeBytes >= minBytes {
			diskOK = true
		}
	}
	// If model is already completely installed on disk, disk space check passes as long as >= 2 GB free.
	if !diskOK && preflight != nil && preflight.Complete && len(drives) > 0 && drives[0].FreeBytes >= 2*1024*1024*1024 {
		diskOK = true
	}

	st := &EngineStatus{
		Engine:           engine,
		DisplayName:      displayName,
		Port:             port,
		WebUIURL:         endpoint,
		State:            stateCopy,
		PortAlive:        alive,
		ReusedExternal:   reusedCopy,
		PID:              pidCopy,
		ActiveDevice:     devCopy,
		DevicePolicy:     polCopy,
		ActivePath:       activePath,
		ManagedDir:       managedDir,
		LogFile:          logFileCopy,
		LastError:        errCopy,
		StartedAt:        startedCopy,
		Preflight:        preflight,
		Sync:             syncCopy,
		RequiredDiskGB:   reqGB,
		DiskSpaceOK:      diskOK,
		RecommendedDrive: recDrive,
	}
	if engine == EngineTTS1 {
		st.OutputDir = m.GetTTS1OutputDir()
		patchPath := m.ResolveWebUIPatchPath()
		st.PatchPath = patchPath
		st.PatchAvailable = patchPath != ""
	}
	return st
}

// StartEngine starts TTS1 (7860) or TTS2 (8808), reusing any already healthy local service.
func (m *Manager) StartEngine(ctx context.Context, rawEngine string, req StartRequest) (*StartResult, error) {
	engine, ok := normalizeEngine(rawEngine)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidEngine, rawEngine)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	m.mu.Lock()
	me := m.engines[engine]
	port := me.port
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", port)
	if req.DevicePolicy != "" {
		me.devicePolicy = normalizePolicy(req.DevicePolicy)
	}
	policy := me.devicePolicy
	m.mu.Unlock()

	// 1. Healthy reuse rule: NEVER kill or duplicate an already healthy 7860/8808 service!
	if m.portProbeFn(endpoint) {
		m.mu.Lock()
		me.state = StateRunning
		me.lastError = ""
		if me.pid == 0 {
			me.reusedExternal = true
			if extPID := findListeningPIDOnPort(port); extPID > 0 {
				me.pid = extPID
			}
		}
		me.logs.Append(fmt.Sprintf("检测到 %s (%s) 已健康运行，直接复用现有模型服务，无需重复启动。", me.displayName, endpoint))
		m.mu.Unlock()

		snap := m.GetStatus(ctx)
		es := snap.TTS1
		if engine == EngineTTS2 {
			es = snap.TTS2
		}
		return &StartResult{
			OK:           true,
			Reused:       true,
			Message:      fmt.Sprintf("%s 已在 %s 健康运行，已直接接入现有服务", me.displayName, endpoint),
			EngineStatus: es,
		}, nil
	}

	// If already starting within grace window, return idempotently.
	m.mu.RLock()
	alreadyStarting := me.state == StateStarting && me.startedAt != nil && time.Since(*me.startedAt) < startupGraceWindow
	m.mu.RUnlock()
	if alreadyStarting {
		snap := m.GetStatus(ctx)
		es := snap.TTS1
		if engine == EngineTTS2 {
			es = snap.TTS2
		}
		return &StartResult{
			OK:           true,
			Reused:       true,
			Message:      fmt.Sprintf("%s 正在后台加载模型，请稍候（可在启动日志中查看实时进度）", me.displayName),
			EngineStatus: es,
		}, nil
	}

	// Refresh runtimehub detection and verify full file-level preflight.
	rtSnap := m.runtimeMgr.ScanAndDetect()
	var comp *runtimehub.ComponentStatus
	if rtSnap != nil && rtSnap.Components != nil {
		comp = rtSnap.Components[engine]
	}
	var preflight *runtimehub.TTSPreflightReport
	if comp != nil {
		preflight = comp.Preflight
	}
	if preflight == nil || !preflight.Complete {
		detail := "未检测到完整本地模型环境"
		if preflight != nil && preflight.Summary != "" {
			detail = preflight.Summary
		}
		return nil, fmt.Errorf("%w：%s", ErrEngineNotReady, detail)
	}
	if !preflight.IntegrityVerified {
		return nil, fmt.Errorf("%w：%s", ErrEngineNotReady, preflight.IntegrityError)
	}

	gpu := m.gpuProbeFn(ctx)
	var cmd *exec.Cmd
	var chosenDevice string
	var startMsg string

	if engine == EngineTTS1 {
		// Apply output dir override if passed, or ensure current output dir exists.
		outputDir := strings.TrimSpace(req.OutputDir)
		if outputDir != "" {
			saved, err := m.SetTTS1OutputDir(outputDir)
			if err != nil {
				return nil, err
			}
			outputDir = saved
		} else {
			outputDir = m.GetTTS1OutputDir()
			if err := os.MkdirAll(outputDir, 0o755); err != nil {
				return nil, fmt.Errorf("无法准备配音输出目录 %s：%w", outputDir, err)
			}
			if _, statErr := os.Stat(m.outputConfigPath); statErr != nil {
				_, _ = m.SetTTS1OutputDir(outputDir)
			}
		}

		// Hot-apply official tools/tts-patches/webui.py before launch.
		patchPath, patched, pErr := m.ApplyTTS1WebUIPatch(preflight.WorkingDir)
		if pErr != nil {
			return nil, pErr
		}
		if patched {
			me.logs.Append("已热应用官方补丁：" + patchPath + " -> " + filepath.Join(preflight.WorkingDir, "webui.py"))
		} else if patchPath != "" {
			me.logs.Append("官方 webui.py 补丁已是最新版本：" + patchPath)
		}

		args := []string{
			"-u", preflight.EntryScript,
			"--host", "127.0.0.1",
			"--port", fmt.Sprintf("%d", port),
			"--model_dir", preflight.ModelDir,
		}
		if gpu.Available {
			chosenDevice = "cuda"
			args = append(args, "--fp16", "--cuda_kernel")
		} else {
			chosenDevice = "cpu"
		}

		cmd = exec.Command(preflight.PythonPath, args...)
		cmd.Dir = preflight.WorkingDir

		env := CleanLocalNetworkEnv(os.Environ())
		hfHome := preflight.HFHomeDir
		if hfHome == "" {
			hfHome = filepath.Join(preflight.RootDir, "hf-home")
		}
		hfCache := preflight.HFCacheDir
		if hfCache == "" {
			hfCache = filepath.Join(preflight.RootDir, "tts-hf-cache")
		}
		tempDir := filepath.Join(preflight.RootDir, "temp")
		_ = os.MkdirAll(hfHome, 0o755)
		_ = os.MkdirAll(hfCache, 0o755)
		_ = os.MkdirAll(filepath.Join(tempDir, "gradio"), 0o755)

		env = SetOrReplaceEnv(env, "HF_HOME", hfHome)
		env = SetOrReplaceEnv(env, "HUGGINGFACE_HUB_CACHE", hfCache)
		env = SetOrReplaceEnv(env, "HF_HUB_OFFLINE", "1")
		env = SetOrReplaceEnv(env, "TRANSFORMERS_OFFLINE", "1")
		env = SetOrReplaceEnv(env, "HF_HUB_DISABLE_SYMLINKS_WARNING", "1")
		if preflight.WetextFstsDir != "" {
			env = SetOrReplaceEnv(env, "HUAHUA_WETEXT_FSTS", preflight.WetextFstsDir)
		}
		localBPE := filepath.Join(preflight.ModelDir, "bpe.model")
		if _, err := os.Stat(localBPE); err == nil {
			env = SetOrReplaceEnv(env, "HUAHUA_BPE_MODEL", localBPE)
		}
		env = SetOrReplaceEnv(env, "PYTHONPATH", preflight.WorkingDir)
		env = SetOrReplaceEnv(env, "PYTHONUTF8", "1")
		env = SetOrReplaceEnv(env, "PYTHONIOENCODING", "utf-8")
		env = SetOrReplaceEnv(env, "PYTHONDONTWRITEBYTECODE", "1")
		env = SetOrReplaceEnv(env, "PYTHONNOUSERSITE", "1")
		env = SetOrReplaceEnv(env, "HUAHUA_TTS_OUTPUT_DIR", outputDir)
		env = SetOrReplaceEnv(env, "HUAHUA_TTS_OUTPUT_CONFIG", m.outputConfigPath)
		env = SetOrReplaceEnv(env, "TTS_OUTPUT_DIR", outputDir)
		env = SetOrReplaceEnv(env, "GRADIO_TEMP_DIR", filepath.Join(tempDir, "gradio"))
		env = SetOrReplaceEnv(env, "TEMP", tempDir)
		env = SetOrReplaceEnv(env, "TMP", tempDir)

		var pathParts []string
		if ffExe, _, ffOK := m.runtimeMgr.ResolveFFmpegPath(); ffOK && ffExe != "" {
			env = SetOrReplaceEnv(env, "FFMPEG_BINARY", ffExe)
			env = SetOrReplaceEnv(env, "IMAGEIO_FFMPEG_EXE", ffExe)
			pathParts = append(pathParts, filepath.Dir(ffExe))
		}
		pathParts = append(pathParts, filepath.Dir(preflight.PythonPath))
		if curPath := os.Getenv("PATH"); curPath != "" {
			pathParts = append(pathParts, curPath)
		}
		env = SetOrReplaceEnv(env, "PATH", strings.Join(pathParts, string(os.PathListSeparator)))
		cmd.Env = env
		startMsg = fmt.Sprintf("Index-TTS2 正在启动（端口 %d · 设备 %s）", port, strings.ToUpper(chosenDevice))
	} else {
		// TTS2 (VoxCPM2): GPU VRAM cooperation with TTS1
		tts1Alive := m.portProbeFn(fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS1Port))
		device, needStopTTS1, note := ResolveTTS2Device(gpu, tts1Alive, policy)
		chosenDevice = device
		me.logs.Append(note)

		if needStopTTS1 {
			me.logs.Append("正在优雅停止 Index-TTS2 (7860) 以释放显卡显存给 VoxCPM2...")
			if err := m.StopEngine(ctx, EngineTTS1); err != nil {
				me.logs.Append("停止 Index-TTS2 警告：" + err.Error())
			}
			// Wait up to 10s for port 7860 to release VRAM
			deadline := time.Now().Add(10 * time.Second)
			ep1 := fmt.Sprintf("http://127.0.0.1:%d", runtimehub.DefaultTTS1Port)
			for time.Now().Before(deadline) {
				if !m.portProbeFn(ep1) {
					break
				}
				time.Sleep(400 * time.Millisecond)
			}
		}

		args := []string{
			"-u", preflight.EntryScript,
			"--host", "127.0.0.1",
			"--port", fmt.Sprintf("%d", port),
			"--device", device,
			"--model-id", preflight.ModelDir,
		}
		cmd = exec.Command(preflight.PythonPath, args...)
		cmd.Dir = preflight.WorkingDir

		env := CleanLocalNetworkEnv(os.Environ())
		var pyPathParts []string
		if preflight.PackagesDir != "" {
			pyPathParts = append(pyPathParts, preflight.PackagesDir)
		}
		srcDir := filepath.Join(preflight.WorkingDir, "src")
		if fi, err := os.Stat(srcDir); err == nil && fi.IsDir() {
			pyPathParts = append(pyPathParts, srcDir)
		}
		if len(pyPathParts) > 0 {
			env = SetOrReplaceEnv(env, "PYTHONPATH", strings.Join(pyPathParts, string(os.PathListSeparator)))
		}
		cacheDir := preflight.HFHomeDir
		if cacheDir == "" {
			cacheDir = filepath.Join(preflight.RootDir, "cache")
		}
		tempDir := filepath.Join(preflight.RootDir, "temp")
		gradioTempDir := filepath.Join(tempDir, "gradio")
		_ = os.MkdirAll(filepath.Join(cacheDir, "modelscope"), 0o755)
		_ = os.MkdirAll(gradioTempDir, 0o755)

		env = SetOrReplaceEnv(env, "HF_HOME", cacheDir)
		env = SetOrReplaceEnv(env, "HF_HUB_OFFLINE", "1")
		env = SetOrReplaceEnv(env, "TRANSFORMERS_OFFLINE", "1")
		env = SetOrReplaceEnv(env, "HF_HUB_DISABLE_SYMLINKS_WARNING", "1")
		env = SetOrReplaceEnv(env, "MODELSCOPE_CACHE", filepath.Join(cacheDir, "modelscope"))
		env = SetOrReplaceEnv(env, "PYTHONUTF8", "1")
		env = SetOrReplaceEnv(env, "PYTHONIOENCODING", "utf-8")
		env = SetOrReplaceEnv(env, "PYTHONDONTWRITEBYTECODE", "1")
		env = SetOrReplaceEnv(env, "PYTHONNOUSERSITE", "1")
		env = SetOrReplaceEnv(env, "GRADIO_TEMP_DIR", gradioTempDir)
		env = SetOrReplaceEnv(env, "TEMP", tempDir)
		env = SetOrReplaceEnv(env, "TMP", tempDir)

		var pathParts []string
		if preflight.PackagesDir != "" {
			torchLib := filepath.Join(preflight.PackagesDir, "torch", "lib")
			if fi, err := os.Stat(torchLib); err == nil && fi.IsDir() {
				pathParts = append(pathParts, torchLib)
			}
		}
		if ffExe, _, ffOK := m.runtimeMgr.ResolveFFmpegPath(); ffOK && ffExe != "" {
			env = SetOrReplaceEnv(env, "FFMPEG_BINARY", ffExe)
			env = SetOrReplaceEnv(env, "IMAGEIO_FFMPEG_EXE", ffExe)
			pathParts = append(pathParts, filepath.Dir(ffExe))
		}
		pathParts = append(pathParts, filepath.Dir(preflight.PythonPath))
		if curPath := os.Getenv("PATH"); curPath != "" {
			pathParts = append(pathParts, curPath)
		}
		env = SetOrReplaceEnv(env, "PATH", strings.Join(pathParts, string(os.PathListSeparator)))
		cmd.Env = env
		startMsg = fmt.Sprintf("VoxCPM2 正在启动（端口 %d · 设备 %s）", port, strings.ToUpper(chosenDevice))
	}

	applyDetachedBackgroundAttrs(cmd)

	now := time.Now()
	m.mu.Lock()
	me.state = StateStarting
	me.reusedExternal = false
	me.activeDevice = chosenDevice
	me.lastError = ""
	me.startedAt = &now
	me.logs.Append(fmt.Sprintf("开始启动 %s：%s %s", me.displayName, cmd.Path, strings.Join(cmd.Args[1:], " ")))
	m.mu.Unlock()

	var pid int
	var launchErr error
	if m.processLauncherFn != nil {
		pid, launchErr = m.processLauncherFn(ctx, engine, cmd, me.logs, me.logFile)
	} else {
		pid, launchErr = m.launchAndMonitorProcess(me, cmd, endpoint)
	}
	if launchErr != nil {
		m.mu.Lock()
		me.state = StateError
		me.lastError = launchErr.Error()
		me.logs.Append("启动失败：" + launchErr.Error())
		m.mu.Unlock()
		return nil, launchErr
	}

	m.mu.Lock()
	me.pid = pid
	me.cmd = cmd
	m.mu.Unlock()

	snap := m.GetStatus(ctx)
	es := snap.TTS1
	if engine == EngineTTS2 {
		es = snap.TTS2
	}
	return &StartResult{
		OK:           true,
		Reused:       false,
		Message:      startMsg,
		EngineStatus: es,
	}, nil
}

// AutoStartAvailableEngines scans local TTS runtimes and automatically starts both TTS1 (7860)
// and TTS2 (8808, with VRAM cooperation PolicyAuto) whenever their preflight checks are complete.
func (m *Manager) AutoStartAvailableEngines(ctx context.Context) map[string]any {
	m.autoStartMu.Lock()
	defer m.autoStartMu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	rtSnap := m.runtimeMgr.ScanAndDetect()
	results := make(map[string]any, 2)

	tryStart := func(engine string, defaultPort int) {
		ep := fmt.Sprintf("http://127.0.0.1:%d", defaultPort)
		if m.portProbeFn(ep) {
			res, err := m.StartEngine(ctx, engine, StartRequest{DevicePolicy: PolicyAuto})
			if err != nil {
				results[engine] = map[string]any{"ok": false, "error": err.Error()}
			} else {
				results[engine] = res
			}
			return
		}
		var comp *runtimehub.ComponentStatus
		if rtSnap != nil && rtSnap.Components != nil {
			comp = rtSnap.Components[engine]
		}
		if comp == nil || comp.Preflight == nil || !comp.Preflight.Complete || !comp.Preflight.IntegrityVerified {
			results[engine] = map[string]any{"ok": false, "skipped": true, "reason": "preflight_incomplete"}
			return
		}
		res, err := m.StartEngine(ctx, engine, StartRequest{DevicePolicy: PolicyAuto})
		if err != nil {
			results[engine] = map[string]any{"ok": false, "error": err.Error()}
			return
		}
		results[engine] = res
	}

	tryStart(EngineTTS1, runtimehub.DefaultTTS1Port)
	tryStart(EngineTTS2, runtimehub.DefaultTTS2Port)
	return results
}

func (m *Manager) launchAndMonitorProcess(me *managedEngine, cmd *exec.Cmd, endpoint string) (int, error) {
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, fmt.Errorf("创建 stdout 日志管道失败：%w", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return 0, fmt.Errorf("创建 stderr 日志管道失败：%w", err)
	}

	_ = os.MkdirAll(filepath.Dir(me.logFile), 0o755)
	logFileHandle, _ := os.OpenFile(me.logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	var fileMu sync.Mutex
	writeLogLine := func(line string) {
		me.logs.Append(line)
		if logFileHandle != nil {
			fileMu.Lock()
			_, _ = fmt.Fprintf(logFileHandle, "[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), line)
			fileMu.Unlock()
		}
	}

	writeLogLine(fmt.Sprintf("=== 启动 %s (工作目录: %s) ===", me.displayName, cmd.Dir))
	if err := cmd.Start(); err != nil {
		if logFileHandle != nil {
			_ = logFileHandle.Close()
		}
		return 0, fmt.Errorf("拉起模型进程失败：%w", err)
	}
	pid := cmd.Process.Pid
	writeLogLine(fmt.Sprintf("后台进程已启动，PID=%d，正在加载模型权重...", pid))

	var pipeWG sync.WaitGroup
	pipeWG.Add(2)
	streamReader := func(r io.Reader) {
		defer pipeWG.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 32*1024), 1024*1024)
		for sc.Scan() {
			writeLogLine(sc.Text())
		}
	}
	go streamReader(stdoutPipe)
	go streamReader(stderrPipe)

	// Background process wait + liveness transition
	go func() {
		waitErr := cmd.Wait()
		pipeWG.Wait()
		exitMsg := "进程已退出"
		if waitErr != nil {
			exitMsg = "进程异常退出：" + waitErr.Error()
		}
		writeLogLine(exitMsg)
		if logFileHandle != nil {
			_ = logFileHandle.Close()
		}
		m.mu.Lock()
		if me.pid == pid {
			me.cmd = nil
			me.pid = 0
			if !m.portProbeFn(endpoint) {
				if waitErr != nil && me.state != StateStopped {
					me.state = StateError
					me.lastError = exitMsg
				} else {
					me.state = StateStopped
				}
			}
		}
		m.mu.Unlock()
	}()

	// Async startup readiness poller
	go func() {
		deadline := time.Now().Add(startupGraceWindow)
		for time.Now().Before(deadline) {
			time.Sleep(1500 * time.Millisecond)
			m.mu.RLock()
			stillOurs := me.pid == pid && me.state == StateStarting
			m.mu.RUnlock()
			if !stillOurs {
				return
			}
			if m.portProbeFn(endpoint) {
				m.mu.Lock()
				if me.pid == pid {
					me.state = StateRunning
					me.lastError = ""
					me.logs.Append(fmt.Sprintf("%s 已在 %s 就绪，可以开始真实配音！", me.displayName, endpoint))
				}
				m.mu.Unlock()
				return
			}
		}
	}()

	return pid, nil
}

// StopEngine stops a managed (or explicitly requested port-owning) TTS engine cleanly.
func (m *Manager) StopEngine(ctx context.Context, rawEngine string) error {
	engine, ok := normalizeEngine(rawEngine)
	if !ok {
		return fmt.Errorf("%w: %q", ErrInvalidEngine, rawEngine)
	}
	m.mu.Lock()
	me := m.engines[engine]
	pid := me.pid
	port := me.port
	me.state = StateStopped
	me.cmd = nil
	me.pid = 0
	me.reusedExternal = false
	me.lastError = ""
	me.logs.Append(fmt.Sprintf("收到停止指令，正在关闭 %s (端口 %d)...", me.displayName, port))
	m.mu.Unlock()

	if pid > 0 {
		_ = terminateProcessTree(pid)
	}
	if extPID := findListeningPIDOnPort(port); extPID > 0 && extPID != pid {
		_ = terminateProcessTree(extPID)
	}
	return nil
}

// RestartEngine stops and starts the requested TTS engine.
func (m *Manager) RestartEngine(ctx context.Context, rawEngine string, req StartRequest) (*StartResult, error) {
	if err := m.StopEngine(ctx, rawEngine); err != nil {
		return nil, err
	}
	// Brief wait for port release
	engine, _ := normalizeEngine(rawEngine)
	port := runtimehub.DefaultTTS1Port
	if engine == EngineTTS2 {
		port = runtimehub.DefaultTTS2Port
	}
	ep := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if !m.portProbeFn(ep) {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	return m.StartEngine(ctx, rawEngine, req)
}

// GetLogs returns recent real-time log lines for tts1 or tts2.
func (m *Manager) GetLogs(rawEngine string, limit int) (*LogResponse, error) {
	engine, ok := normalizeEngine(rawEngine)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidEngine, rawEngine)
	}
	m.mu.RLock()
	me := m.engines[engine]
	m.mu.RUnlock()
	if limit <= 0 {
		limit = 200
	}
	lines := me.logs.Snapshot(limit)
	// If in-memory ring is empty (e.g., reused external service), fall back to tailing the persisted log file.
	if len(lines) == 0 && me.logFile != "" {
		if raw, err := os.ReadFile(me.logFile); err == nil {
			all := strings.Split(strings.ReplaceAll(strings.TrimSpace(string(raw)), "\r\n", "\n"), "\n")
			if len(all) > limit {
				all = all[len(all)-limit:]
			}
			for _, ln := range all {
				if strings.TrimSpace(ln) != "" {
					lines = append(lines, ln)
				}
			}
		}
	}
	return &LogResponse{
		OK:      true,
		Engine:  engine,
		LogFile: me.logFile,
		Lines:   lines,
	}, nil
}

// LinkEngineDir links an existing TTS1 or TTS2 directory via runtimehub and immediately returns updated preflight status.
func (m *Manager) LinkEngineDir(ctx context.Context, rawEngine, targetPath string) (*EngineStatus, error) {
	engine, ok := normalizeEngine(rawEngine)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidEngine, rawEngine)
	}
	clean := strings.TrimSpace(targetPath)
	if clean == "" {
		return nil, errors.New("请提供有效的本机模型目录路径")
	}
	if _, err := m.runtimeMgr.LinkExistingRuntime(engine, clean); err != nil {
		return nil, err
	}
	runtimehub.InvalidateDirSizeCache(clean)
	snap := m.GetStatus(ctx)
	if engine == EngineTTS2 {
		return snap.TTS2, nil
	}
	return snap.TTS1, nil
}

// StartSyncFromShare synchronizes a model environment from an optional LAN share or offline drive
// onto the largest non-system fixed disk (NEVER C:!).
func (m *Manager) StartSyncFromShare(ctx context.Context, rawEngine string, req SyncShareRequest) (*SyncJobState, error) {
	engine, ok := normalizeEngine(rawEngine)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidEngine, rawEngine)
	}
	src := strings.TrimSpace(req.SourcePath)
	if src == "" {
		return nil, fmt.Errorf("%w: 请填写局域网共享路径或离线包本地目录", ErrInvalidSourcePath)
	}
	fi, err := os.Stat(src)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%w: 无法访问源目录 %s", ErrInvalidSourcePath, src)
	}

	// For TTS2, validate distlib SHA-256 on the source directory BEFORE copying a single byte!
	if engine == EngineTTS2 {
		if okIntegrity, detail := runtimehub.ValidateTTS2DistlibIntegrity(src); !okIntegrity {
			return nil, fmt.Errorf("源目录安全校验未通过，已拦截同步：%s", detail)
		}
	}

	minBytes := MinTTS1DiskBytes
	subFolder := "tts"
	if engine == EngineTTS2 {
		minBytes = MinTTS2DiskBytes
		subFolder = "tts2-runtime"
	}

	drives := m.sortedNonSystemDrives()
	var chosen *runtimehub.DriveSpaceInfo
	wantDrive := strings.ToUpper(strings.TrimSpace(req.TargetDrive))
	if wantDrive != "" {
		if !strings.HasSuffix(wantDrive, ":") && len(wantDrive) == 1 {
			wantDrive += ":"
		}
		if runtime.GOOS == "windows" && strings.EqualFold(wantDrive, runtimehub.SystemDriveLetter()) {
			return nil, fmt.Errorf("%w: 禁止选择系统盘 %s 存放大型语音模型，请选择 D/E/F 等非系统数据盘", ErrNoDataDriveSpace, wantDrive)
		}
		for i := range drives {
			if strings.EqualFold(drives[i].Drive, wantDrive) {
				if drives[i].FreeBytes < minBytes {
					return nil, fmt.Errorf("%w: 目标盘 %s 可用空间 %.1f GB 不足（至少需要 %d GB）",
						ErrNoDataDriveSpace, drives[i].Drive, drives[i].FreeGB, minBytes/(1024*1024*1024))
				}
				cp := drives[i]
				chosen = &cp
				break
			}
		}
		if chosen == nil {
			return nil, fmt.Errorf("%w: 未找到可用的非系统数据盘 %s", ErrNoDataDriveSpace, wantDrive)
		}
	} else {
		for i := range drives {
			if drives[i].FreeBytes >= minBytes {
				cp := drives[i]
				chosen = &cp
				break
			}
		}
		if chosen == nil {
			return nil, fmt.Errorf("%w: 请确保至少有一个非系统固定数据盘拥有 >= %d GB 可用空间", ErrNoDataDriveSpace, minBytes/(1024*1024*1024))
		}
	}

	user := "user"
	if users := runtimehub.SanitizedUserNames(); len(users) > 0 {
		user = users[0]
	}
	targetDir := filepath.Join(chosen.Root, "HuahuaToolboxCache", user, subFolder)

	m.mu.Lock()
	me := m.engines[engine]
	if me.syncJob != nil && me.syncJob.Status == SyncRunning {
		m.mu.Unlock()
		return nil, ErrSyncInProgress
	}
	now := time.Now()
	job := &SyncJobState{
		Engine:     engine,
		Status:     SyncRunning,
		SourcePath: src,
		TargetDir:  targetDir,
		Stage:      "scanning",
		Message:    fmt.Sprintf("正在统计源目录文件并准备增量同步到 %s...", targetDir),
		StartedAt:  &now,
		UpdatedAt:  &now,
	}
	me.syncJob = job
	cp := *job
	m.mu.Unlock()

	go m.runShareSyncJob(engine, src, targetDir)
	return &cp, nil
}

// GetSyncStatus returns the latest share/offline sync task state for tts1 or tts2.
func (m *Manager) GetSyncStatus(rawEngine string) (*SyncJobState, error) {
	engine, ok := normalizeEngine(rawEngine)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidEngine, rawEngine)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	me := m.engines[engine]
	if me.syncJob == nil {
		return &SyncJobState{Engine: engine, Status: SyncIdle}, nil
	}
	cp := *me.syncJob
	return &cp, nil
}

func (m *Manager) runShareSyncJob(engine, srcDir, targetDir string) {
	updateJob := func(fn func(j *SyncJobState)) {
		m.mu.Lock()
		me := m.engines[engine]
		if me != nil && me.syncJob != nil {
			fn(me.syncJob)
			now := time.Now()
			me.syncJob.UpdatedAt = &now
		}
		m.mu.Unlock()
	}

	failJob := func(err error) {
		now := time.Now()
		updateJob(func(j *SyncJobState) {
			j.Status = SyncFailed
			j.Stage = "failed"
			j.ErrorMessage = err.Error()
			j.Message = "同步失败：" + err.Error()
			j.CompletedAt = &now
		})
	}

	type fileItem struct {
		src  string
		dst  string
		size int64
	}
	var items []fileItem
	var totalBytes int64

	skipDirNames := map[string]bool{
		".git": true, ".github": true, "__pycache__": true, ".locks": true, "outputs": true,
	}

	walkErr := filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // Skip inaccessible temp files gracefully
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rErr := filepath.Rel(srcDir, p)
		if rErr != nil || rel == "." {
			return nil
		}
		if d.IsDir() {
			nameLower := strings.ToLower(d.Name())
			if skipDirNames[nameLower] || strings.HasPrefix(nameLower, "tmp") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".whl") {
			return nil
		}
		info, iErr := d.Info()
		if iErr != nil {
			return nil
		}
		items = append(items, fileItem{
			src:  p,
			dst:  filepath.Join(targetDir, rel),
			size: info.Size(),
		})
		totalBytes += info.Size()
		return nil
	})
	if walkErr != nil {
		failJob(fmt.Errorf("扫描源目录失败：%w", walkErr))
		return
	}
	if len(items) == 0 {
		failJob(errors.New("源目录中未发现可同步的模型或运行库文件"))
		return
	}

	updateJob(func(j *SyncJobState) {
		j.Stage = "copying"
		j.TotalFiles = len(items)
		j.TotalBytes = totalBytes
		j.Message = fmt.Sprintf("开始同步 %d 个文件（共 %.2f GB）到 %s", len(items), float64(totalBytes)/(1024*1024*1024), targetDir)
	})

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		failJob(fmt.Errorf("创建目标目录失败：%w", err))
		return
	}

	var copiedBytes int64
	buf := make([]byte, 2*1024*1024)
	lastReport := time.Now()

	for idx, it := range items {
		// Incremental skip if file already exists with identical byte length
		if fi, err := os.Stat(it.dst); err == nil && !fi.IsDir() && fi.Size() == it.size {
			copiedBytes += it.size
		} else {
			if err := copyFileWithRetry(it.src, it.dst, buf); err != nil {
				failJob(fmt.Errorf("复制 %s 失败：%w", filepath.Base(it.src), err))
				return
			}
			copiedBytes += it.size
		}
		if time.Since(lastReport) >= 150*time.Millisecond || idx == len(items)-1 {
			pct := 100.0
			if totalBytes > 0 {
				pct = math.Min(99.5, math.Round(float64(copiedBytes)/float64(totalBytes)*1000)/10)
			}
			updateJob(func(j *SyncJobState) {
				j.CopiedFiles = idx + 1
				j.CopiedBytes = copiedBytes
				j.Percent = pct
				j.Message = fmt.Sprintf("正在同步 (%d/%d) · %.2f / %.2f GB", idx+1, len(items),
					float64(copiedBytes)/(1024*1024*1024), float64(totalBytes)/(1024*1024*1024))
			})
			lastReport = time.Now()
		}
	}

	// Post-sync integrity verification
	updateJob(func(j *SyncJobState) {
		j.Stage = "verifying"
		j.Message = "正在执行文件级完整性体检与安全校验..."
	})
	runtimehub.InvalidateDirSizeCache(targetDir)
	if engine == EngineTTS2 {
		if okInt, detail := runtimehub.ValidateTTS2DistlibIntegrity(targetDir); !okInt {
			failJob(fmt.Errorf("同步后安全校验未通过：%s", detail))
			return
		}
	}

	// Link newly synced directory into runtimehub & record cache root for TTS1
	if _, err := m.runtimeMgr.LinkExistingRuntime(engine, targetDir); err != nil {
		// Even if link fails validation (e.g., partial source), report clearly.
		failJob(fmt.Errorf("同步完成但目录体检未完全通过：%w", err))
		return
	}
	if engine == EngineTTS1 {
		_ = writeFileAtomic(m.cacheRootConfigPath, []byte(targetDir), 0o600)
	}

	now := time.Now()
	updateJob(func(j *SyncJobState) {
		j.Status = SyncCompleted
		j.Stage = "completed"
		j.Percent = 100
		j.CopiedFiles = len(items)
		j.CopiedBytes = totalBytes
		j.Message = fmt.Sprintf("同步完成并已自动挂载至 %s！", targetDir)
		j.CompletedAt = &now
	})
}

// OpenFolder opens the validated model directory or TTS1 output directory in OS file explorer (local mode only).
func (m *Manager) OpenFolder(ctx context.Context, rawEngine, kind string) (string, error) {
	if strings.EqualFold(m.mode, "server") {
		return "", errors.New("云端多租户模式不支持打开服务器本地文件夹")
	}
	engine, ok := normalizeEngine(rawEngine)
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrInvalidEngine, rawEngine)
	}
	var target string
	if engine == EngineTTS1 && strings.EqualFold(strings.TrimSpace(kind), "output") {
		target = m.GetTTS1OutputDir()
		_ = os.MkdirAll(target, 0o755)
	} else {
		snap := m.GetStatus(ctx)
		if engine == EngineTTS1 {
			target = snap.TTS1.ActivePath
		} else {
			target = snap.TTS2.ActivePath
		}
	}
	if strings.TrimSpace(target) == "" {
		return "", errors.New("尚未检测到可打开的目录路径")
	}
	fi, err := os.Stat(target)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("目录不存在：%s", target)
	}
	if err := openFolderInOS(target); err != nil {
		return "", fmt.Errorf("打开目录失败：%w", err)
	}
	return target, nil
}

// SynthesizeGradio delegates programmatic TTS inference to the genuine local Gradio service.
func (m *Manager) SynthesizeGradio(ctx context.Context, req GradioSynthRequest) (*GradioSynthResult, error) {
	workDir := filepath.Join(m.dataDir, "tts-references")
	return SynthesizeGradio(ctx, req, workDir)
}

func (m *Manager) sortedNonSystemDrives() []runtimehub.DriveSpaceInfo {
	drives := m.drivesProbeFn()
	cp := append([]runtimehub.DriveSpaceInfo(nil), drives...)
	// Sort descending by FreeBytes
	for i := 0; i < len(cp); i++ {
		for j := i + 1; j < len(cp); j++ {
			if cp[j].FreeBytes > cp[i].FreeBytes {
				cp[i], cp[j] = cp[j], cp[i]
			}
		}
	}
	return cp
}

func normalizePolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PolicyForceCPU, "cpu":
		return PolicyForceCPU
	case PolicyForceGPU, "gpu", "cuda":
		return PolicyForceGPU
	default:
		return PolicyAuto
	}
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + "." + randomHex(4) + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(dst)
		if rErr := os.Rename(tmp, dst); rErr != nil {
			_ = os.Remove(tmp)
			return rErr
		}
	}
	return nil
}

func copyFileWithRetry(src, dst string, buf []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	var lastErr error
	for attempt := 1; attempt <= 4; attempt++ {
		part := dst + ".partial"
		in, err := os.Open(src)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(attempt) * 300 * time.Millisecond)
			continue
		}
		out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = in.Close()
			lastErr = err
			time.Sleep(time.Duration(attempt) * 300 * time.Millisecond)
			continue
		}
		_, cErr := io.CopyBuffer(out, in, buf)
		sErr := out.Sync()
		closeOutErr := out.Close()
		_ = in.Close()
		if cErr != nil || sErr != nil || closeOutErr != nil {
			_ = os.Remove(part)
			if cErr != nil {
				lastErr = cErr
			} else if sErr != nil {
				lastErr = sErr
			} else {
				lastErr = closeOutErr
			}
			time.Sleep(time.Duration(attempt) * 400 * time.Millisecond)
			continue
		}
		if err := os.Rename(part, dst); err != nil {
			_ = os.Remove(dst)
			if rErr := os.Rename(part, dst); rErr != nil {
				_ = os.Remove(part)
				lastErr = rErr
				continue
			}
		}
		return nil
	}
	return lastErr
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
