package runtimehub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type taskRuntime struct {
	task   *DownloadTask
	cancel context.CancelFunc
}

// Manager coordinates unified runtime root layout, auto-detection, manual linking,
// and on-demand verified downloads for FFmpeg, TTS (tts1 / tts2 / unified tts),
// and external native components (yingce / lx-music / libvlc).
type Manager struct {
	mu                      sync.RWMutex
	runtimeRoot             string
	stateDir                string
	configFile              string
	runtimeLinksFile        string
	runtimeLinksModTime     time.Time
	httpClient              *http.Client
	defaultMirrors          map[string]string
	extraFFmpegDirs         []string
	extraTTSDirs            []string
	extraYingceDirs         []string
	extraLxMusicDirs        []string
	extraLibVLCDirs         []string
	disableSystemPathLookup bool
	disableCommonDirs       bool
	disableLocalPortProbe   bool
	maxExtractBytes         int64
	verifyFFmpegFn          func(string) (string, error)

	linkedPaths   map[string]linkedRecord
	customMirrors map[string]string
	components    map[string]*ComponentStatus
	ttsInfo       TTSRuntimeInfo
	lastScannedAt time.Time

	tasks           map[string]*taskRuntime
	activeCompTasks map[string]string // component -> taskID
}

var (
	defaultMgrMu sync.RWMutex
	defaultMgr   *Manager
)

// DefaultRuntimeRoot returns the unified single-root directory for all managed runtimes.
func DefaultRuntimeRoot() string {
	if envRoot := strings.TrimSpace(os.Getenv("HUAHUA_RUNTIME_ROOT")); envRoot != "" {
		return filepath.Clean(envRoot)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		return filepath.Join(localAppData, "HuahuaToolboxV6", "runtimes")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "HuahuaToolboxV6", "runtimes")
	}
	abs, err := filepath.Abs(filepath.Join(".", "runtimes"))
	if err == nil {
		return abs
	}
	return filepath.Join(".", "runtimes")
}

// SetDefaultManager registers the process-wide runtimehub Manager used by ResolveFFmpegPath / ResolveTTSRuntime / RegisterRoutes.
func SetDefaultManager(m *Manager) {
	defaultMgrMu.Lock()
	defaultMgr = m
	defaultMgrMu.Unlock()
}

// DefaultManager returns the global runtimehub Manager, lazily initializing a default instance if needed.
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
	created, err := NewManager(ManagerOptions{})
	if err == nil {
		defaultMgr = created
	}
	return defaultMgr
}

// ResolveFFmpegPath returns the active FFmpeg and FFprobe executable paths from the global Manager.
// Safe for concurrent calls from editing, creation, and media workers.
func ResolveFFmpegPath() (ffmpeg, ffprobe string, ok bool) {
	m := DefaultManager()
	if m == nil {
		return "", "", false
	}
	return m.ResolveFFmpegPath()
}

// ResolveTTSRuntime returns the unified TTS runtime info from the global Manager.
// Safe for concurrent calls from creation and studio modules.
func ResolveTTSRuntime() TTSRuntimeInfo {
	m := DefaultManager()
	if m == nil {
		return TTSRuntimeInfo{
			Status:  StatusMissingNeedDownload,
			Message: "运行库管理中心尚未初始化",
		}
	}
	return m.ResolveTTSRuntime()
}

// ResolveRoughcutDir returns the active speech-recognition rough-cut pack directory (contains roughcut.py).
func ResolveRoughcutDir() (string, bool) {
	m := DefaultManager()
	if m == nil {
		return "", false
	}
	m.mu.RLock()
	st := m.components[ComponentRoughcut]
	m.mu.RUnlock()
	if st == nil || strings.TrimSpace(st.ActivePath) == "" {
		return "", false
	}
	return st.ActivePath, true
}

// ResolveYingceDir returns the active Yingce Canvas directory from the global Manager.
func ResolveYingceDir() (string, bool) {
	m := DefaultManager()
	if m == nil {
		return "", false
	}
	return m.ResolveYingceDir()
}

// ResolveLxMusicPath returns the active LX Music executable path from the global Manager.
func ResolveLxMusicPath() (string, bool) {
	m := DefaultManager()
	if m == nil {
		return "", false
	}
	return m.ResolveLxMusicPath()
}

// ResolveLibVLCDir returns the active libvlc directory (containing libvlc.dll) from the global Manager.
func ResolveLibVLCDir() (string, bool) {
	m := DefaultManager()
	if m == nil {
		return "", false
	}
	return m.ResolveLibVLCDir()
}

// NewManager creates a new runtimehub Manager, loads persisted linkedPaths.json if present,
// and executes an initial ScanAndDetect.
func NewManager(opts ManagerOptions) (*Manager, error) {
	root := strings.TrimSpace(opts.RuntimeRoot)
	if root == "" {
		root = DefaultRuntimeRoot()
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}

	stateDir := strings.TrimSpace(opts.StateDir)
	if stateDir == "" && strings.TrimSpace(opts.DataDir) != "" {
		stateDir = filepath.Join(strings.TrimSpace(opts.DataDir), "runtimehub")
	}
	if stateDir == "" {
		stateDir = filepath.Join(root, ".meta")
	}
	if abs, err := filepath.Abs(stateDir); err == nil {
		stateDir = abs
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, fmt.Errorf("create runtimehub state dir: %w", err)
	}

	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 0, // Per-request context controls streaming download timeouts.
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				TLSHandshakeTimeout:   15 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
				ExpectContinueTimeout: 2 * time.Second,
			},
		}
	}

	mirrors := map[string]string{
		ComponentFFmpeg:   DefaultFFmpegMirrorURL,
		ComponentTTS:      "",
		ComponentTTS1:     "",
		ComponentTTS2:     "",
		ComponentYingce:   DefaultYingceMirrorURL,
		ComponentLxMusic:  "",
		ComponentLibVLC:   "",
		ComponentRoughcut: firstNonEmptyTrimmed(os.Getenv("HUAHUA_ROUGHCUT_PACK_URL"), DefaultRoughcutMirrorURL),
	}
	for _, key := range []string{ComponentFFmpeg, ComponentTTS1, ComponentTTS2, ComponentHuahuaEdit, ComponentLxMusic, ComponentLibVLC} {
		mirrors[key] = packBase + key + ".json"
	}
	for k, v := range opts.DefaultMirrors {
		if norm, ok := normalizeComponent(k); ok && strings.TrimSpace(v) != "" {
			mirrors[norm] = strings.TrimSpace(v)
		}
	}

	maxExtract := opts.MaxExtractBytes
	if maxExtract <= 0 {
		maxExtract = DefaultMaxExtractBytes
	}

	verifyFn := opts.VerifyFFmpegFunc
	if verifyFn == nil {
		verifyFn = verifyFFmpegExecutable
	}

	linksFile := resolveRuntimeLinksFilePath(opts, root, stateDir)

	m := &Manager{
		runtimeRoot:             root,
		stateDir:                stateDir,
		configFile:              filepath.Join(stateDir, "linkedPaths.json"),
		runtimeLinksFile:        linksFile,
		httpClient:              client,
		defaultMirrors:          mirrors,
		extraFFmpegDirs:         append([]string(nil), opts.ExtraFFmpegDirs...),
		extraTTSDirs:            append([]string(nil), opts.ExtraTTSDirs...),
		extraYingceDirs:         append([]string(nil), opts.ExtraYingceDirs...),
		extraLxMusicDirs:        append([]string(nil), opts.ExtraLxMusicDirs...),
		extraLibVLCDirs:         append([]string(nil), opts.ExtraLibVLCDirs...),
		disableSystemPathLookup: opts.DisableSystemPathLookup,
		disableCommonDirs:       opts.DisableCommonDirs,
		disableLocalPortProbe:   opts.DisableLocalPortProbe,
		maxExtractBytes:         maxExtract,
		verifyFFmpegFn:          verifyFn,
		linkedPaths:             make(map[string]linkedRecord),
		customMirrors:           make(map[string]string),
		components:              make(map[string]*ComponentStatus),
		tasks:                   make(map[string]*taskRuntime),
		activeCompTasks:         make(map[string]string),
	}

	_ = m.loadConfig()
	m.syncFromRuntimeLinksFile(true)
	m.ScanAndDetect()
	return m, nil
}

func resolveRuntimeLinksFilePath(opts ManagerOptions, root, stateDir string) string {
	if explicit := strings.TrimSpace(opts.RuntimeLinksFile); explicit != "" {
		if abs, err := filepath.Abs(explicit); err == nil {
			return abs
		}
		return filepath.Clean(explicit)
	}
	// When StateDir is explicitly supplied (e.g. isolated unit tests), keep runtime-links.json inside stateDir.
	if strings.TrimSpace(opts.StateDir) != "" {
		return filepath.Join(stateDir, "runtime-links.json")
	}
	// Production core-engine passes --data-dir "<dataRoot>\data": place runtime-links.json at "<dataRoot>\runtime-links.json"
	// so HuahuaToolbox.exe and HuahuaFilm.exe read/write the exact same file.
	if dataDir := strings.TrimSpace(opts.DataDir); dataDir != "" {
		cleanData := filepath.Clean(dataDir)
		if abs, err := filepath.Abs(cleanData); err == nil {
			cleanData = abs
		}
		if strings.EqualFold(filepath.Base(cleanData), "data") {
			return filepath.Join(filepath.Dir(cleanData), "runtime-links.json")
		}
		return filepath.Join(cleanData, "runtime-links.json")
	}
	if envData := strings.TrimSpace(os.Getenv("HUAHUA_DATA_DIR")); envData != "" {
		return filepath.Join(filepath.Clean(envData), "runtime-links.json")
	}
	return filepath.Join(filepath.Dir(root), "runtime-links.json")
}

// ResolveFFmpegPath returns the active FFmpeg and FFprobe paths in a thread-safe manner.
func (m *Manager) ResolveFFmpegPath() (ffmpeg, ffprobe string, ok bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.components[ComponentFFmpeg]
	if st == nil || strings.TrimSpace(st.FFmpegPath) == "" {
		return "", "", false
	}
	if st.Status != StatusReady && st.Status != StatusLinkedExisting {
		return "", "", false
	}
	return st.FFmpegPath, st.FFprobePath, true
}

// ResolveTTSRuntime returns a snapshot of the unified TTS runtime configuration.
func (m *Manager) ResolveTTSRuntime() TTSRuntimeInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.ttsInfo
}

// ResolveYingceDir returns the active Yingce Canvas installation directory if ready or linked.
func (m *Manager) ResolveYingceDir() (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.components[ComponentYingce]
	if st == nil || strings.TrimSpace(st.ActivePath) == "" {
		return "", false
	}
	if st.Status != StatusReady && st.Status != StatusLinkedExisting {
		return "", false
	}
	return st.ActivePath, true
}

// ResolveLxMusicPath returns the active lx-music-desktop executable path if ready or linked.
func (m *Manager) ResolveLxMusicPath() (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.components[ComponentLxMusic]
	if st == nil || strings.TrimSpace(st.ActivePath) == "" {
		return "", false
	}
	if st.Status != StatusReady && st.Status != StatusLinkedExisting {
		return "", false
	}
	return st.ActivePath, true
}

// ResolveLibVLCDir returns the active libvlc directory (containing libvlc.dll) if ready or linked.
func (m *Manager) ResolveLibVLCDir() (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := m.components[ComponentLibVLC]
	if st == nil || strings.TrimSpace(st.ActivePath) == "" {
		return "", false
	}
	if st.Status != StatusReady && st.Status != StatusLinkedExisting {
		return "", false
	}
	return st.ActivePath, true
}

// GetStatus returns the latest cached runtime status snapshot.
func (m *Manager) GetStatus() *RuntimeStatusSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.buildSnapshotLocked()
}

// SetRuntimeRoot updates the unified single runtime root (e.g. D:\HuahuaRuntimes),
// initializes standard subdirectories, persists linkedPaths.json, and rescans.
func (m *Manager) SetRuntimeRoot(newRoot string) (*RuntimeStatusSnapshot, error) {
	clean := strings.TrimSpace(newRoot)
	if clean == "" || strings.ContainsRune(clean, 0) {
		return nil, fmt.Errorf("%w: 运行库根目录不能为空", ErrInvalidPath)
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return nil, fmt.Errorf("%w: 无法解析目录 %q (%v)", ErrInvalidPath, clean, err)
	}
	if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() {
		return nil, fmt.Errorf("%w: 目标路径 %q 是文件而非文件夹", ErrInvalidPath, abs)
	}

	// Ensure standard unified runtime directory skeleton is writable.
	dirs := []string{
		abs,
		filepath.Join(abs, "ffmpeg", "bin"),
		filepath.Join(abs, "tts"),
		filepath.Join(abs, "tts", "tts1"),
		filepath.Join(abs, "tts", "tts2"),
		filepath.Join(abs, "tts", "models"),
		filepath.Join(abs, "tts", "voices"),
		filepath.Join(abs, "yingce"),
		filepath.Join(abs, "lx-music"),
		filepath.Join(abs, "libvlc", "win-x64"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, fmt.Errorf("%w: 无法创建运行库目录 %s (%v)", ErrInvalidPath, d, err)
		}
	}

	m.mu.Lock()
	m.runtimeRoot = abs
	if err := m.saveConfigLocked(); err != nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("保存运行库根目录配置失败: %w", err)
	}
	m.mu.Unlock()

	return m.ScanAndDetect(), nil
}

// ScanAndDetect runs the full detection pipeline:
// 1. Saved manual linked paths (linkedPaths.json + shared runtime-links.json)
// 2. Unified managed root (<runtimeRoot>\ffmpeg, tts, yingce, lx-music, libvlc)
// 3. System PATH + Windows common directories (pure existence probe, never hard-failing)
func (m *Manager) ScanAndDetect() *RuntimeStatusSnapshot {
	// Pick up any manual links written externally by HuahuaToolbox.exe or HuahuaFilm.exe.
	m.syncFromRuntimeLinksFile(false)

	m.mu.RLock()
	root := m.runtimeRoot
	linkedCopy := make(map[string]linkedRecord, len(m.linkedPaths))
	for k, v := range m.linkedPaths {
		linkedCopy[k] = v
	}
	activeCopy := make(map[string]string, len(m.activeCompTasks))
	for k, v := range m.activeCompTasks {
		activeCopy[k] = v
	}
	m.mu.RUnlock()

	ffStatus := m.detectFFmpeg(root, linkedCopy[ComponentFFmpeg], activeCopy[ComponentFFmpeg])
	tts1Status := m.detectTTSComponent(ComponentTTS1, root, linkedCopy, activeCopy[ComponentTTS1])
	tts2Status := m.detectTTSComponent(ComponentTTS2, root, linkedCopy, activeCopy[ComponentTTS2])
	ttsUnifiedStatus, ttsInfo := m.buildUnifiedTTSStatus(root, linkedCopy[ComponentTTS], tts1Status, tts2Status, activeCopy[ComponentTTS])
	huahuaEditStatus := m.detectHuahuaEdit(root, linkedCopy[ComponentHuahuaEdit], activeCopy[ComponentHuahuaEdit])
	yingceStatus := m.detectYingce(root, linkedCopy[ComponentYingce], activeCopy[ComponentYingce])
	lxMusicStatus := m.detectLxMusic(root, linkedCopy[ComponentLxMusic], activeCopy[ComponentLxMusic])
	libvlcStatus := m.detectLibVLC(root, linkedCopy[ComponentLibVLC], activeCopy[ComponentLibVLC])
	petPackStatus := m.detectPackDir(ComponentPetPack, "花花桌宠图集扩展包 (469 角色)", "pet-library", "catalog.json", root, linkedCopy[ComponentPetPack], activeCopy[ComponentPetPack])
	roughcutStatus := m.detectPackDir(ComponentRoughcut, "语音识别粗剪包（FunASR 中文 + Whisper 英文）", "drama-roughcut", "roughcut.py", root, linkedCopy[ComponentRoughcut], activeCopy[ComponentRoughcut])
	arcadeStatus := m.detectPackDir(ComponentArcade, "单机怀旧游戏库 (FC/街机扩展包)", "arcade", "", root, linkedCopy[ComponentArcade], activeCopy[ComponentArcade])

	now := time.Now()
	ffStatus.UpdatedAt = now
	tts1Status.UpdatedAt = now
	tts2Status.UpdatedAt = now
	ttsUnifiedStatus.UpdatedAt = now
	huahuaEditStatus.UpdatedAt = now
	yingceStatus.UpdatedAt = now
	lxMusicStatus.UpdatedAt = now
	libvlcStatus.UpdatedAt = now
	petPackStatus.UpdatedAt = now
	arcadeStatus.UpdatedAt = now
	roughcutStatus.UpdatedAt = now

	m.mu.Lock()
	m.components[ComponentFFmpeg] = ffStatus
	m.components[ComponentTTS] = ttsUnifiedStatus
	m.components[ComponentTTS1] = tts1Status
	m.components[ComponentTTS2] = tts2Status
	m.components[ComponentHuahuaEdit] = huahuaEditStatus
	m.components[ComponentYingce] = yingceStatus
	m.components[ComponentLxMusic] = lxMusicStatus
	m.components[ComponentLibVLC] = libvlcStatus
	m.components[ComponentPetPack] = petPackStatus
	m.components[ComponentArcade] = arcadeStatus
	m.components[ComponentRoughcut] = roughcutStatus
	m.ttsInfo = ttsInfo
	m.lastScannedAt = now
	snap := m.buildSnapshotLocked()
	m.mu.Unlock()
	return snap
}

// LinkExistingRuntime validates an existing FFmpeg or TTS installation on the user's machine,
// persists it in linkedPaths.json, and hot-updates status without re-downloading.
func (m *Manager) LinkExistingRuntime(component, targetPath string) (*ComponentStatus, error) {
	return m.LinkExistingRuntimeWithEndpoint(component, targetPath, "")
}

// LinkExistingRuntimeWithEndpoint validates either a local filesystem path or a local loopback TTS endpoint.
func (m *Manager) LinkExistingRuntimeWithEndpoint(component, targetPath, endpointURL string) (*ComponentStatus, error) {
	comp, ok := normalizeComponent(component)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidComponent, component)
	}
	rawPath := strings.TrimSpace(targetPath)
	rawEndpoint := strings.TrimSpace(endpointURL)

	// Allow users to pass a localhost HTTP endpoint directly in targetPath for TTS components.
	isTTS := comp == ComponentTTS || comp == ComponentTTS1 || comp == ComponentTTS2
	if isTTS && rawEndpoint == "" && (strings.HasPrefix(strings.ToLower(rawPath), "http://") || strings.HasPrefix(strings.ToLower(rawPath), "https://")) {
		rawEndpoint = rawPath
		rawPath = ""
	}

	var rec linkedRecord
	switch comp {
	case ComponentFFmpeg:
		if rawPath == "" {
			return nil, fmt.Errorf("%w: 请提供本机 FFmpeg 可执行文件或目录路径", ErrInvalidPath)
		}
		ffExe, _, _, err := m.resolveAndValidateFFmpegAt(rawPath)
		if err != nil {
			return nil, err
		}
		rec = linkedRecord{
			Path:     ffExe,
			LinkedAt: time.Now(),
		}

	case ComponentTTS, ComponentTTS1, ComponentTTS2:
		if rawPath == "" && rawEndpoint == "" {
			return nil, fmt.Errorf("%w: 请提供本机 TTS 目录路径或本地服务地址（如 http://127.0.0.1:7860）", ErrInvalidPath)
		}
		if rawEndpoint != "" {
			normEp, err := validateLoopbackEndpoint(rawEndpoint)
			if err != nil {
				return nil, err
			}
			rawEndpoint = normEp
			// When linking purely by endpoint URL (no local directory), require live probe success.
			if rawPath == "" {
				if !m.probeLocalHTTPEndpoint(rawEndpoint) {
					return nil, fmt.Errorf("%w: 本地 TTS 服务 %s 当前未响应，请先启动服务或改为选择本地 TTS 目录", ErrValidationFailed, rawEndpoint)
				}
			}
		}
		if rawPath != "" {
			resolvedDir, err := m.validateTTSDir(comp, rawPath)
			if err != nil {
				return nil, err
			}
			rawPath = resolvedDir
		}
		rec = linkedRecord{
			Path:        rawPath,
			EndpointURL: rawEndpoint,
			LinkedAt:    time.Now(),
		}

	case ComponentYingce:
		if rawPath == "" {
			return nil, fmt.Errorf("%w: 请提供本机影策个人版目录路径", ErrInvalidPath)
		}
		insp, err := validateYingceDir(rawPath)
		if err != nil {
			return nil, err
		}
		rec = linkedRecord{
			Path:     insp.dir,
			LinkedAt: time.Now(),
		}

	case ComponentLxMusic:
		if rawPath == "" {
			return nil, fmt.Errorf("%w: 请提供本机洛雪音乐目录或 lx-music-desktop.exe 路径", ErrInvalidPath)
		}
		exePath, err := validateLxMusicPath(rawPath)
		if err != nil {
			return nil, err
		}
		rec = linkedRecord{
			Path:     exePath,
			LinkedAt: time.Now(),
		}

	case ComponentLibVLC:
		if rawPath == "" {
			return nil, fmt.Errorf("%w: 请提供本机 libvlc/VLC 目录或 libvlc.dll 路径", ErrInvalidPath)
		}
		vlcDir, err := validateLibVLCPath(rawPath)
		if err != nil {
			return nil, err
		}
		rec = linkedRecord{
			Path:     vlcDir,
			LinkedAt: time.Now(),
		}

	case ComponentHuahuaEdit, ComponentPetPack, ComponentArcade, ComponentRoughcut:
		if rawPath == "" {
			return nil, fmt.Errorf("%w: 请提供本机组件目录路径", ErrInvalidPath)
		}
		cleanDir := filepath.Clean(rawPath)
		if abs, aErr := filepath.Abs(cleanDir); aErr == nil {
			cleanDir = abs
		}
		fi, sErr := os.Stat(cleanDir)
		if sErr != nil || !fi.IsDir() {
			return nil, fmt.Errorf("%w: 组件目录不存在或不是文件夹: %s", ErrInvalidPath, cleanDir)
		}
		if comp == ComponentRoughcut {
			if _, mErr := os.Stat(filepath.Join(cleanDir, "roughcut.py")); mErr != nil {
				return nil, fmt.Errorf("%w: 所选文件夹里没有 roughcut.py，请选择粗剪包根目录（含 runtime、models、roughcut.py）", ErrInvalidPath)
			}
		}
		rec = linkedRecord{
			Path:     cleanDir,
			LinkedAt: time.Now(),
		}
	}

	m.mu.Lock()
	m.linkedPaths[comp] = rec
	if err := m.saveConfigLocked(); err != nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("保存手动链接配置失败: %w", err)
	}
	m.mu.Unlock()

	snap := m.ScanAndDetect()
	return snap.Components[comp], nil
}

// UnlinkRuntime removes a previously saved manual link for component and re-runs auto-detection.
func (m *Manager) UnlinkRuntime(component string) (*RuntimeStatusSnapshot, error) {
	comp, ok := normalizeComponent(component)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidComponent, component)
	}
	m.mu.Lock()
	delete(m.linkedPaths, comp)
	if err := m.saveConfigLocked(); err != nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("保存解绑配置失败: %w", err)
	}
	m.mu.Unlock()
	return m.ScanAndDetect(), nil
}

func (m *Manager) detectFFmpeg(root string, linked linkedRecord, activeTaskID string) *ComponentStatus {
	managedDir := filepath.Join(root, "ffmpeg")
	st := &ComponentStatus{
		Component:          ComponentFFmpeg,
		DisplayName:        "FFmpeg 音视频处理运行库",
		Status:             StatusMissingNeedDownload,
		ManagedDir:         managedDir,
		LinkedPath:         linked.Path,
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(ComponentFFmpeg),
	}

	type searchProbe struct {
		path   string
		source string
	}
	var probes []searchProbe

	// 1. Saved manual linked path
	if strings.TrimSpace(linked.Path) != "" {
		probes = append(probes, searchProbe{path: linked.Path, source: SourceLinked})
	}
	// 2. Unified managed directory
	probes = append(probes,
		searchProbe{path: filepath.Join(managedDir, "bin"), source: SourceManagedRoot},
		searchProbe{path: managedDir, source: SourceManagedRoot},
	)
	// 3. Extra configured search dirs (used in tests or custom deployments)
	for _, d := range m.extraFFmpegDirs {
		if strings.TrimSpace(d) != "" {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}
	// 4. System PATH
	if !m.disableSystemPathLookup {
		if envDir := strings.TrimSpace(os.Getenv("HUAHUA_FFMPEG_DIR")); envDir != "" {
			probes = append(probes, searchProbe{path: envDir, source: SourceSystemPath})
		}
		if lp, err := exec.LookPath("ffmpeg" + exeExt()); err == nil && lp != "" {
			probes = append(probes, searchProbe{path: lp, source: SourceSystemPath})
		}
	}
	// 5. Common Windows tool locations (existence probe only; never hard-required)
	if !m.disableCommonDirs {
		for _, d := range commonFFmpegDirs() {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}

	seenExe := make(map[string]bool)
	var brokenLinkErr string

	for _, p := range probes {
		ffExe, fpExe, ver, err := m.resolveAndValidateFFmpegAt(p.path)
		if err != nil {
			if p.source == SourceLinked {
				brokenLinkErr = err.Error()
			}
			continue
		}
		normKey := strings.ToLower(filepath.Clean(ffExe))
		if seenExe[normKey] {
			continue
		}
		seenExe[normKey] = true

		cand := DetectedCandidate{
			Path:        ffExe,
			Source:      p.source,
			Version:     ver,
			FFprobePath: fpExe,
		}
		if fpExe == "" {
			cand.Notes = "已检测到 ffmpeg，未在同目录检测到 ffprobe"
		}
		st.DetectedCandidates = append(st.DetectedCandidates, cand)

		if st.ActivePath == "" {
			st.ActivePath = ffExe
			st.FFmpegPath = ffExe
			st.FFprobePath = fpExe
			st.Version = ver
			st.Source = p.source
			if p.source == SourceManagedRoot || isPathInsideDir(ffExe, managedDir) {
				st.Status = StatusReady
				st.Message = fmt.Sprintf("已在统一运行库目录 %s 就绪（%s）", ffExe, ver)
				st.ActionHint = "无需重复下载，剪辑/去字幕/音频工具已自动接入"
			} else {
				st.Status = StatusLinkedExisting
				st.Message = fmt.Sprintf("已在 %s 检测到已有 FFmpeg（%s），已自动链接，无需重复下载！", ffExe, ver)
				st.ActionHint = "已自动复用本机 FFmpeg；如需迁移也可点击更换路径或改用统一目录"
			}
		}
	}

	if activeTaskID != "" {
		st.Status = StatusDownloading
		st.Message = "正在下载并安装 FFmpeg 到统一运行库目录..."
		st.ActionHint = "请等待下载校验与安全解压完成"
	} else if st.ActivePath == "" {
		st.Status = StatusMissingNeedDownload
		if brokenLinkErr != "" {
			st.Message = fmt.Sprintf("本机未检测到可用 FFmpeg（原手动链接 %s 已失效：%s）", linked.Path, brokenLinkErr)
		} else {
			st.Message = "本机未检测到 FFmpeg，点击一键自动下载到统一运行库目录，或手动选择已有文件夹链接位置"
		}
		st.ActionHint = "点击「一键下载安装」或「我已有 FFmpeg，手动链接位置」"
	}

	return st
}

func (m *Manager) detectTTSComponent(comp, root string, linked map[string]linkedRecord, activeTaskID string) *ComponentStatus {
	ttsRoot := filepath.Join(root, "tts")
	managedDir := filepath.Join(ttsRoot, comp)
	modelsDir := filepath.Join(ttsRoot, "models")
	voicesDir := filepath.Join(ttsRoot, "voices")

	displayName := "TTS 1 配音引擎（Index-TTS2 · 7860）"
	defaultPort := DefaultTTS1Port
	if comp == ComponentTTS2 {
		displayName = "TTS 2 情感克隆引擎（VoxCPM2 · 8808）"
		defaultPort = DefaultTTS2Port
	}

	rec := linked[comp]
	unifiedRec := linked[ComponentTTS]

	st := &ComponentStatus{
		Component:          comp,
		DisplayName:        displayName,
		Status:             StatusMissingNeedDownload,
		ManagedDir:         managedDir,
		LinkedPath:         rec.Path,
		ModelsDir:          modelsDir,
		VoicesDir:          voicesDir,
		EndpointURL:        fmt.Sprintf("http://127.0.0.1:%d", defaultPort),
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(comp),
	}

	type searchProbe struct {
		path     string
		endpoint string
		source   string
	}
	var probes []searchProbe

	// 1. Saved manual linked path (component-specific first, then unified tts link)
	if rec.Path != "" || rec.EndpointURL != "" {
		probes = append(probes, searchProbe{path: rec.Path, endpoint: rec.EndpointURL, source: SourceLinked})
	}
	if unifiedRec.Path != "" {
		probes = append(probes,
			searchProbe{path: filepath.Join(unifiedRec.Path, comp), endpoint: unifiedRec.EndpointURL, source: SourceLinked},
			searchProbe{path: unifiedRec.Path, endpoint: unifiedRec.EndpointURL, source: SourceLinked},
		)
	} else if unifiedRec.EndpointURL != "" {
		probes = append(probes, searchProbe{endpoint: unifiedRec.EndpointURL, source: SourceLinked})
	}

	// 2. High-priority native cache roots (tts-cache-root.txt and <Drive>:\HuahuaToolboxCache\<user>\tts[2-runtime])
	if !m.disableCommonDirs {
		if cfgRoot := ReadTTSCacheRootConfig(); cfgRoot != "" {
			if comp == ComponentTTS1 {
				probes = append(probes, searchProbe{path: cfgRoot, source: SourceCommonDir})
			} else if comp == ComponentTTS2 {
				parent := filepath.Dir(cfgRoot)
				probes = append(probes,
					searchProbe{path: filepath.Join(parent, "tts2-runtime"), source: SourceCommonDir},
					searchProbe{path: filepath.Join(parent, "VoxCPM"), source: SourceCommonDir},
					searchProbe{path: filepath.Join(parent, "voxcpm"), source: SourceCommonDir},
					searchProbe{path: filepath.Join(parent, "VoxCPM2"), source: SourceCommonDir},
					searchProbe{path: filepath.Join(parent, "TTS2运行环境"), source: SourceCommonDir},
					searchProbe{path: filepath.Join(cfgRoot, "tts2-runtime"), source: SourceCommonDir},
					searchProbe{path: filepath.Join(cfgRoot, "VoxCPM"), source: SourceCommonDir},
				)
			}
		}
		if runtime.GOOS == "windows" {
			users := SanitizedUserNames()
			for _, drv := range EnumerateNonSystemFixedDrives() {
				for _, u := range users {
					if comp == ComponentTTS1 {
						probes = append(probes, searchProbe{path: filepath.Join(drv.Root, "HuahuaToolboxCache", u, "tts"), source: SourceCommonDir})
					} else {
						probes = append(probes, searchProbe{path: filepath.Join(drv.Root, "HuahuaToolboxCache", u, "tts2-runtime"), source: SourceCommonDir})
					}
				}
			}
		}
	}

	// 3. Unified managed directory (<runtimeRoot>\tts\tts1 or tts2)
	probes = append(probes,
		searchProbe{path: managedDir, source: SourceManagedRoot},
	)

	// 4. Extra configured search dirs (tests / custom)
	for _, d := range m.extraTTSDirs {
		if strings.TrimSpace(d) != "" {
			probes = append(probes,
				searchProbe{path: filepath.Join(d, comp), source: SourceCommonDir},
				searchProbe{path: d, source: SourceCommonDir},
			)
		}
	}

	// 5. Environment variables & common directories (D:\voxcpm, Index-TTS2*, etc.)
	if !m.disableSystemPathLookup {
		envKeys := []string{"HUAHUA_TTS_DIR"}
		if comp == ComponentTTS1 {
			envKeys = append([]string{"HUAHUA_INDEXTTS_DIR", "HUAHUA_TTS1_DIR"}, envKeys...)
		} else {
			envKeys = append([]string{"HUAHUA_VOXCPM_DIR", "HUAHUA_TTS2_DIR"}, envKeys...)
		}
		for _, k := range envKeys {
			if v := strings.TrimSpace(os.Getenv(k)); v != "" {
				probes = append(probes, searchProbe{path: v, source: SourceSystemPath})
			}
		}
	}
	if !m.disableCommonDirs {
		for _, d := range commonTTSDirs(comp) {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}

	seenKey := make(map[string]bool)
	var brokenLinkErr string
	activeComplete := false

	for _, p := range probes {
		if p.path != "" {
			if isTTSPatchDir(p.path) {
				if p.source == SourceLinked && p.path == rec.Path {
					brokenLinkErr = "tts-patches 仅是 26KB 补丁脚本目录，不是完整的 Index-TTS2 运行环境"
				}
				continue
			}
			info, ok := inspectTTSDirectory(comp, p.path)
			if !ok {
				if p.source == SourceLinked && p.path == rec.Path {
					brokenLinkErr = "目录不存在或未识别到有效的 TTS 入口脚本/权重文件"
				}
				continue
			}
			key := "dir:" + strings.ToLower(filepath.Clean(info.dir))
			if seenKey[key] {
				continue
			}
			seenKey[key] = true

			preflight := InspectTTSPreflight(comp, info.dir)
			ep := p.endpoint
			if ep == "" {
				ep = fmt.Sprintf("http://127.0.0.1:%d", defaultPort)
			}
			alive := false
			if !m.disableLocalPortProbe || p.endpoint != "" {
				alive = m.probeLocalHTTPEndpoint(ep)
			}

			notes := info.notes
			if preflight != nil && preflight.Summary != "" {
				notes = preflight.Summary
			}
			entryScript := info.entryScript
			if preflight != nil && preflight.EntryScript != "" {
				entryScript = preflight.EntryScript
			}

			cand := DetectedCandidate{
				Path:          info.dir,
				Source:        p.source,
				EntryScript:   entryScript,
				EndpointURL:   ep,
				EndpointAlive: alive,
				Complete:      preflight != nil && preflight.Complete,
				TotalSizeGB:   0,
				Notes:         notes,
			}
			if preflight != nil {
				cand.TotalSizeGB = preflight.TotalSizeGB
				if len(preflight.MissingItems) > 0 {
					cand.MissingItems = append([]string(nil), preflight.MissingItems...)
				}
			}
			st.DetectedCandidates = append(st.DetectedCandidates, cand)

			candComplete := preflight != nil && preflight.Complete
			shouldPromote := st.ActivePath == "" || (!activeComplete && candComplete)
			if shouldPromote {
				activeComplete = candComplete
				st.ActivePath = info.dir
				st.EntryScript = entryScript
				st.EndpointURL = ep
				st.EndpointAlive = alive
				st.Source = p.source
				st.Preflight = preflight
				if preflight != nil {
					st.PythonPath = preflight.PythonPath
					st.TotalSizeGB = preflight.TotalSizeGB
					if preflight.ModelDir != "" {
						st.ModelsDir = preflight.ModelDir
					}
				}
				if info.modelsDir != "" && (preflight == nil || preflight.ModelDir == "") {
					st.ModelsDir = info.modelsDir
				}
				if info.voicesDir != "" {
					st.VoicesDir = info.voicesDir
				}

				if preflight != nil && !preflight.IntegrityVerified {
					st.Status = StatusError
					st.Message = fmt.Sprintf("检测到 %s 目录 %s，但安全校验未通过：%s", displayName, info.dir, preflight.IntegrityError)
					st.ActionHint = "请勿使用损坏的运行环境，请挂载健康目录或重新同步官方完整环境"
				} else if p.source == SourceManagedRoot || isPathInsideDir(info.dir, ttsRoot) {
					st.Status = StatusReady
					if candComplete {
						st.Message = fmt.Sprintf("已在统一运行库目录 %s 完整就绪（%.2f GB）", info.dir, preflight.TotalSizeGB)
					} else {
						st.Message = fmt.Sprintf("已在统一运行库目录 %s 就绪", info.dir)
					}
					st.ActionHint = "已自动接入统一 TTS 运行库配置"
				} else {
					st.Status = StatusLinkedExisting
					if candComplete {
						st.Message = fmt.Sprintf("已命中完整本机 %s 环境：%s（%.2f GB），无需重复下载！", displayName, info.dir, preflight.TotalSizeGB)
						st.ActionHint = "核心模型与虚拟环境体检全部通过，可直接一键启动真模型服务"
					} else if preflight != nil && len(preflight.MissingItems) > 0 {
						st.Message = fmt.Sprintf("在 %s 检测到 %s 目录，但缺少 %d 项文件（%s）", info.dir, displayName, len(preflight.MissingItems), strings.Join(firstNStrings(preflight.MissingItems, 3), "、"))
						st.ActionHint = "请挂载完整模型目录或通过离线包/局域网共享补齐缺失权重"
					} else {
						st.Message = fmt.Sprintf("已在 %s 检测到已有 %s，已自动链接，无需重复下载！", info.dir, displayName)
						st.ActionHint = "已自动接入统一 TTS 运行库配置"
					}
				}
			}
		} else if p.endpoint != "" {
			key := "ep:" + strings.ToLower(p.endpoint)
			if seenKey[key] {
				continue
			}
			seenKey[key] = true
			alive := m.probeLocalHTTPEndpoint(p.endpoint)
			if !alive {
				if p.source == SourceLinked {
					brokenLinkErr = fmt.Sprintf("本地服务端点 %s 未响应", p.endpoint)
				}
				continue
			}
			cand := DetectedCandidate{
				Path:          p.endpoint,
				Source:        SourceLocalHTTP,
				EndpointURL:   p.endpoint,
				EndpointAlive: true,
				Complete:      true,
				Notes:         "检测到运行中的本地 TTS HTTP 服务",
			}
			st.DetectedCandidates = append(st.DetectedCandidates, cand)
			if st.ActivePath == "" {
				st.ActivePath = p.endpoint
				st.EndpointURL = p.endpoint
				st.EndpointAlive = true
				st.Source = SourceLocalHTTP
				st.Status = StatusLinkedExisting
				st.Message = fmt.Sprintf("已检测到运行中的本地 %s 服务（%s），已自动链接！", displayName, p.endpoint)
			}
		}
	}

	// Probe default local port (7860 for TTS1, 8808 for TTS2) if nothing found on disk yet.
	if st.ActivePath == "" && !m.disableLocalPortProbe {
		ep := fmt.Sprintf("http://127.0.0.1:%d", defaultPort)
		if m.probeLocalHTTPEndpoint(ep) {
			cand := DetectedCandidate{
				Path:          ep,
				Source:        SourceLocalHTTP,
				EndpointURL:   ep,
				EndpointAlive: true,
				Complete:      true,
				Notes:         "本机端口探活成功",
			}
			st.DetectedCandidates = append(st.DetectedCandidates, cand)
			st.ActivePath = ep
			st.EndpointURL = ep
			st.EndpointAlive = true
			st.Source = SourceLocalHTTP
			st.Status = StatusLinkedExisting
			st.Message = fmt.Sprintf("已在本机端口 %s 检测到运行中的 %s 服务，已自动链接！", ep, displayName)
		}
	}

	if activeTaskID != "" {
		st.Status = StatusDownloading
		st.Message = fmt.Sprintf("正在下载并安装 %s 到统一运行库目录...", displayName)
		st.ActionHint = "请等待下载校验与安全解压完成"
	} else if st.ActivePath == "" {
		st.Status = StatusMissingNeedDownload
		if st.Preflight == nil {
			st.Preflight = InspectTTSPreflight(comp, "")
		}
		if brokenLinkErr != "" {
			st.Message = fmt.Sprintf("本机未检测到可用 %s（原链接已失效：%s）", displayName, brokenLinkErr)
		} else {
			st.Message = fmt.Sprintf("本机未检测到 %s，请挂载已有模型目录或从局域网共享/离线包同步到非系统盘", displayName)
		}
		st.ActionHint = "点击「选择本地目录挂载」或前往 TTS 配音工作台查看 4 项环境体检"
	}

	return st
}

func (m *Manager) buildUnifiedTTSStatus(root string, linked linkedRecord, tts1, tts2 *ComponentStatus, activeTaskID string) (*ComponentStatus, TTSRuntimeInfo) {
	ttsRoot := filepath.Join(root, "tts")
	modelsDir := filepath.Join(ttsRoot, "models")
	voicesDir := filepath.Join(ttsRoot, "voices")

	unified := &ComponentStatus{
		Component:          ComponentTTS,
		DisplayName:        "TTS 统一语音运行库（TTS1 + TTS2 + 模型 + 音色）",
		Status:             StatusMissingNeedDownload,
		ManagedDir:         ttsRoot,
		LinkedPath:         linked.Path,
		ModelsDir:          modelsDir,
		VoicesDir:          voicesDir,
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(ComponentTTS),
	}

	seen := make(map[string]bool)
	appendCands := func(list []DetectedCandidate) {
		for _, c := range list {
			k := strings.ToLower(c.Path)
			if !seen[k] {
				seen[k] = true
				unified.DetectedCandidates = append(unified.DetectedCandidates, c)
			}
		}
	}
	appendCands(tts1.DetectedCandidates)
	appendCands(tts2.DetectedCandidates)

	info := TTSRuntimeInfo{
		UnifiedRoot:   ttsRoot,
		ModelsDir:     modelsDir,
		VoicesDir:     voicesDir,
		TTS1Path:      tts1.ActivePath,
		TTS1Script:    tts1.EntryScript,
		TTS1Endpoint:  tts1.EndpointURL,
		TTS1Alive:     tts1.EndpointAlive,
		TTS1Complete:  tts1.Preflight != nil && tts1.Preflight.Complete,
		TTS1Preflight: cloneTTSPreflight(tts1.Preflight),
		TTS2Path:      tts2.ActivePath,
		TTS2Script:    tts2.EntryScript,
		TTS2Endpoint:  tts2.EndpointURL,
		TTS2Alive:     tts2.EndpointAlive,
		TTS2Complete:  tts2.Preflight != nil && tts2.Preflight.Complete,
		TTS2Preflight: cloneTTSPreflight(tts2.Preflight),
	}

	tts1OK := tts1.Status == StatusReady || tts1.Status == StatusLinkedExisting
	tts2OK := tts2.Status == StatusReady || tts2.Status == StatusLinkedExisting

	switch {
	case activeTaskID != "" || tts1.Status == StatusDownloading || tts2.Status == StatusDownloading:
		unified.Status = StatusDownloading
		unified.Message = "正在下载并安装 TTS 运行库到统一目录..."
		info.Status = StatusDownloading
		info.Message = unified.Message

	case tts1OK || tts2OK:
		info.Available = true
		if tts2OK && (tts2.EndpointAlive || !tts1OK) {
			info.PreferredEngine = ComponentTTS2
			info.PreferredEndpoint = tts2.EndpointURL
			unified.ActivePath = tts2.ActivePath
			unified.EntryScript = tts2.EntryScript
			unified.EndpointURL = tts2.EndpointURL
			unified.EndpointAlive = tts2.EndpointAlive
			unified.Source = tts2.Source
		} else {
			info.PreferredEngine = ComponentTTS1
			info.PreferredEndpoint = tts1.EndpointURL
			unified.ActivePath = tts1.ActivePath
			unified.EntryScript = tts1.EntryScript
			unified.EndpointURL = tts1.EndpointURL
			unified.EndpointAlive = tts1.EndpointAlive
			unified.Source = tts1.Source
		}
		if (tts1OK && tts1.Status == StatusReady) || (tts2OK && tts2.Status == StatusReady) {
			unified.Status = StatusReady
		} else {
			unified.Status = StatusLinkedExisting
		}
		var parts []string
		if tts1OK {
			parts = append(parts, "TTS1("+tts1.ActivePath+")")
		}
		if tts2OK {
			parts = append(parts, "TTS2("+tts2.ActivePath+")")
		}
		unified.Message = "统一 TTS 运行库已就绪：" + strings.Join(parts, " · ") + "，无需重复下载！"
		unified.ActionHint = "模型与参考音色统一收纳于 " + ttsRoot
		info.Status = unified.Status
		info.Message = unified.Message

	default:
		unified.Status = StatusMissingNeedDownload
		unified.Message = "本机未检测到 TTS 1 / TTS 2（VoxCPM），点击一键下载到统一目录 " + ttsRoot + "，或手动链接已有文件夹位置"
		unified.ActionHint = "点击「一键下载安装」或「我已有 TTS，手动选择文件夹链接」"
		info.Status = StatusMissingNeedDownload
		info.Message = unified.Message
	}

	return unified, info
}

func (m *Manager) buildSnapshotLocked() *RuntimeStatusSnapshot {
	comps := make(map[string]*ComponentStatus, len(m.components))
	for k, v := range m.components {
		comps[k] = cloneComponentStatus(v)
	}
	var tasks []*DownloadTask
	for _, tr := range m.tasks {
		if tr != nil && tr.task != nil {
			tasks = append(tasks, cloneDownloadTask(tr.task))
		}
	}
	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].StartedAt.After(tasks[j].StartedAt)
	})
	return &RuntimeStatusSnapshot{
		RuntimeRoot:      m.runtimeRoot,
		FFmpegManagedDir: filepath.Join(m.runtimeRoot, "ffmpeg"),
		TTSManagedDir:    filepath.Join(m.runtimeRoot, "tts"),
		TTSModelsDir:     filepath.Join(m.runtimeRoot, "tts", "models"),
		TTSVoicesDir:     filepath.Join(m.runtimeRoot, "tts", "voices"),
		ConfigFile:       m.configFile,
		RuntimeLinksFile: m.runtimeLinksFile,
		ScannedAt:        m.lastScannedAt,
		FFmpeg:           comps[ComponentFFmpeg],
		TTS:              m.ttsInfo,
		HuahuaEdit:       comps[ComponentHuahuaEdit],
		Yingce:           comps[ComponentYingce],
		LxMusic:          comps[ComponentLxMusic],
		LibVLC:           comps[ComponentLibVLC],
		PetPack:          comps[ComponentPetPack],
		Arcade:           comps[ComponentArcade],
		Roughcut:         comps[ComponentRoughcut],
		Components:       comps,
		ActiveTasks:      tasks,
	}
}

func (m *Manager) resolveAndValidateFFmpegAt(rawPath string) (ffmpegExe, ffprobeExe, version string, err error) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		return "", "", "", fmt.Errorf("%w: FFmpeg 路径为空", ErrInvalidPath)
	}
	abs, aErr := filepath.Abs(clean)
	if aErr == nil {
		clean = abs
	}
	info, statErr := os.Stat(clean)
	if statErr != nil {
		return "", "", "", fmt.Errorf("%w: 路径 %s 不存在", ErrInvalidPath, clean)
	}

	ext := exeExt()
	var candidates []string
	if info.IsDir() {
		candidates = []string{
			filepath.Join(clean, "ffmpeg"+ext),
			filepath.Join(clean, "bin", "ffmpeg"+ext),
		}
	} else {
		baseLower := strings.ToLower(filepath.Base(clean))
		if baseLower != "ffmpeg"+ext && baseLower != "ffmpeg" {
			return "", "", "", fmt.Errorf("%w: 选择的文件 %s 不是 ffmpeg 可执行程序", ErrValidationFailed, filepath.Base(clean))
		}
		candidates = []string{clean}
	}

	for _, c := range candidates {
		if !isRegularFile(c) {
			continue
		}
		ver, vErr := m.verifyFFmpegFn(c)
		if vErr != nil {
			return "", "", "", fmt.Errorf("%w: 执行 %s -version 校验失败 (%v)", ErrValidationFailed, c, vErr)
		}
		fp := filepath.Join(filepath.Dir(c), "ffprobe"+ext)
		if !isRegularFile(fp) {
			fp = ""
		}
		return c, fp, ver, nil
	}
	return "", "", "", fmt.Errorf("%w: 目录 %s 下未找到 ffmpeg%s 可执行文件", ErrInvalidPath, clean, ext)
}

func verifyFFmpegExecutable(ffmpegPath string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpegPath, "-version")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	firstLine := strings.TrimSpace(strings.Split(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n")[0])
	if !strings.Contains(strings.ToLower(firstLine), "ffmpeg") {
		return "", fmt.Errorf("输出未包含 ffmpeg 版本标识: %q", firstLine)
	}
	return firstLine, nil
}

type inspectedTTS struct {
	dir         string
	entryScript string
	modelsDir   string
	voicesDir   string
	notes       string
}

func (m *Manager) validateTTSDir(comp, rawPath string) (string, error) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		return "", fmt.Errorf("%w: TTS 路径不能为空", ErrInvalidPath)
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return "", fmt.Errorf("%w: 无法解析路径 %q", ErrInvalidPath, clean)
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("%w: 路径 %s 不存在", ErrInvalidPath, abs)
	}
	dir := abs
	if !fi.IsDir() {
		dir = filepath.Dir(abs)
	}
	insp, ok := inspectTTSDirectory(comp, dir)
	if !ok {
		return "", fmt.Errorf("%w: 目录 %s 未识别到有效的 TTS 入口脚本（如 webui.py / api.py / server.py / run.bat）或模型权重", ErrValidationFailed, dir)
	}
	return insp.dir, nil
}

func inspectTTSDirectory(comp, rawDir string) (inspectedTTS, bool) {
	clean := strings.TrimSpace(rawDir)
	if clean == "" {
		return inspectedTTS{}, false
	}
	abs, err := filepath.Abs(clean)
	if err == nil {
		clean = abs
	}
	if isTTSPatchDir(clean) {
		return inspectedTTS{}, false
	}
	fi, err := os.Stat(clean)
	if err != nil || !fi.IsDir() {
		return inspectedTTS{}, false
	}

	// Avoid falsely matching tts1's directory as tts2 or vice versa.
	baseLower := strings.ToLower(filepath.Base(clean))
	if comp == ComponentTTS2 && (strings.Contains(baseLower, "indextts") || strings.Contains(baseLower, "index-tts") || baseLower == "tts-patches" || baseLower == "tts1" || baseLower == "tts-runtime") {
		return inspectedTTS{}, false
	}
	if comp == ComponentTTS1 && (strings.Contains(baseLower, "voxcpm") || baseLower == "tts2" || baseLower == "tts2-runtime") {
		return inspectedTTS{}, false
	}

	// Layout-aware detection for real TTS1 (Index-TTS2) cache_bundle: <root>\tts-runtime\webui.py + <root>\tts-models
	if comp == ComponentTTS1 || comp == ComponentTTS {
		if baseLower == "tts-runtime" {
			parent := filepath.Dir(clean)
			if isDir(filepath.Join(parent, "tts-models")) || isDir(filepath.Join(parent, "tts-hf-cache")) {
				clean = parent
				baseLower = strings.ToLower(filepath.Base(clean))
			}
		}
		if isDir(filepath.Join(clean, "tts-runtime")) || isDir(filepath.Join(clean, "tts-models")) {
			entry := firstRegularFile(filepath.Join(clean, "tts-runtime", "webui.py"))
			models := firstExistingDir(filepath.Join(clean, "tts-models"), filepath.Join(clean, "tts-runtime", "checkpoints"))
			voices := firstExistingDir(filepath.Join(clean, "tts-runtime", "prompts"), filepath.Join(clean, "prompts"))
			if entry != "" || (models != "" && hasTTSWeightFiles(models)) {
				return inspectedTTS{
					dir:         clean,
					entryScript: entry,
					modelsDir:   models,
					voicesDir:   voices,
					notes:       "已识别 Index-TTS2 本机缓存运行环境",
				}, true
			}
		}
	}

	// Layout-aware detection for real TTS2 (VoxCPM2) portable_bundle: python\ + packages\ + VoxCPM\app.py + models\VoxCPM2
	if comp == ComponentTTS2 || comp == ComponentTTS {
		if baseLower == "voxcpm" {
			parent := filepath.Dir(clean)
			if isDir(filepath.Join(parent, "packages")) ||
				isDir(filepath.Join(parent, "models")) ||
				isRegularFile(filepath.Join(parent, "python", "python.exe")) ||
				isRegularFile(filepath.Join(parent, "python", "python")) {
				clean = parent
				baseLower = strings.ToLower(filepath.Base(clean))
			}
		}
		voxApp := firstRegularFile(filepath.Join(clean, "VoxCPM", "app.py"))
		voxModel := firstExistingDir(filepath.Join(clean, "models", "VoxCPM2"), filepath.Join(clean, "models", "voxcpm2"))
		if voxApp != "" || voxModel != "" {
			voices := firstExistingDir(filepath.Join(clean, "VoxCPM", "examples"), filepath.Join(clean, "voices"))
			return inspectedTTS{
				dir:         clean,
				entryScript: voxApp,
				modelsDir:   voxModel,
				voicesDir:   voices,
				notes:       "已识别 VoxCPM2 便携运行环境",
			}, true
		}
	}

	// Priority entry script names for standalone IndexTTS2 (tts1) & VoxCPM (tts2) & unified TTS
	entryCandidates := []string{
		"webui.py", "api.py", "server.py", "app.py", "infer.py",
		"voxcpm_server.py", "indextts_webui.py",
		"run.bat", "start.bat", "launch.bat",
		"tts-server.exe", "voxcpm.exe", "indextts.exe",
	}
	var foundScript string
	for _, name := range entryCandidates {
		p := filepath.Join(clean, name)
		if isRegularFile(p) {
			foundScript = p
			break
		}
	}

	// Component-specific heuristic if inspecting a shared parent dir (like <root>\tts)
	if comp == ComponentTTS1 && foundScript == "" {
		if sub, ok := inspectTTSDirectory(ComponentTTS1, filepath.Join(clean, "tts1")); ok {
			return sub, true
		}
		if sub, ok := inspectTTSDirectory(ComponentTTS1, filepath.Join(clean, "indextts")); ok {
			return sub, true
		}
	}
	if comp == ComponentTTS2 && foundScript == "" {
		if sub, ok := inspectTTSDirectory(ComponentTTS2, filepath.Join(clean, "tts2")); ok {
			return sub, true
		}
		if sub, ok := inspectTTSDirectory(ComponentTTS2, filepath.Join(clean, "voxcpm")); ok {
			return sub, true
		}
	}

	modelsDir := ""
	for _, mSub := range []string{"models", "checkpoints", "weights", "tts-models"} {
		cand := filepath.Join(clean, mSub)
		if isDir(cand) {
			modelsDir = cand
			break
		}
	}
	voicesDir := ""
	for _, vSub := range []string{"voices", "prompts", "speakers", "refs", "examples"} {
		cand := filepath.Join(clean, vSub)
		if isDir(cand) {
			voicesDir = cand
			break
		}
	}

	hasWeights := hasTTSWeightFiles(clean) || (modelsDir != "" && hasTTSWeightFiles(modelsDir))
	hasKnownSub := isDir(filepath.Join(clean, "indextts")) || isDir(filepath.Join(clean, "voxcpm")) || isDir(filepath.Join(clean, "VoxCPM"))

	if foundScript == "" && !hasWeights && !hasKnownSub {
		return inspectedTTS{}, false
	}

	notes := "已识别本地 TTS 运行目录"
	if foundScript != "" {
		notes = "入口脚本：" + filepath.Base(foundScript)
	} else if hasWeights {
		notes = "检测到本地 TTS 模型权重"
	}
	return inspectedTTS{
		dir:         clean,
		entryScript: foundScript,
		modelsDir:   modelsDir,
		voicesDir:   voicesDir,
		notes:       notes,
	}, true
}

func hasTTSWeightFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	weightExts := map[string]bool{
		".pth": true, ".pt": true, ".safetensors": true, ".onnx": true,
		".ckpt": true, ".bin": true, ".model": true,
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if weightExts[strings.ToLower(filepath.Ext(e.Name()))] {
			return true
		}
	}
	return false
}

func validateLoopbackEndpoint(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: 本地 TTS 服务地址格式错误", ErrInvalidURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("%w: 仅支持 http:// 或 https:// 协议", ErrInvalidURL)
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return "", fmt.Errorf("%w: 出于安全限制，手动链接的本地 TTS 端点仅允许本机回环地址（127.0.0.1 / localhost）", ErrInvalidURL)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func (m *Manager) probeLocalHTTPEndpoint(endpoint string) bool {
	if _, err := validateLoopbackEndpoint(endpoint); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	probeClient := &http.Client{
		Timeout: 300 * time.Millisecond,
		Transport: &http.Transport{
			Proxy: nil, // Never route loopback probes through system HTTP proxies.
		},
	}
	for _, suffix := range []string{"/health", "/"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+suffix, nil)
		if err != nil {
			continue
		}
		resp, err := probeClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode > 0 && resp.StatusCode < 500 {
				return true
			}
		}
	}
	return false
}

func commonFFmpegDirs() []string {
	var dirs []string
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		dirs = append(dirs,
			filepath.Join(exeDir, "tools", "ffmpeg", "bin"),
			filepath.Join(exeDir, "runtime", "ffmpeg", "bin"),
			filepath.Join(exeDir, "runtime", "ffmpeg"),
		)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		dirs = append(dirs,
			filepath.Join(localAppData, "花花的工具箱", "tools", "ffmpeg", "bin"),
			filepath.Join(localAppData, "花花的工具箱", "tools", "ffmpeg"),
			filepath.Join(localAppData, "HuahuaToolboxV6", "tools", "ffmpeg", "bin"),
		)
	}
	if runtime.GOOS == "windows" {
		dirs = append(dirs,
			`C:\ffmpeg\bin`,
			`C:\ffmpeg`,
			`D:\ffmpeg\bin`,
			`D:\ffmpeg`,
			`C:\Program Files\ffmpeg\bin`,
			`C:\Program Files (x86)\ffmpeg\bin`,
		)
	} else {
		dirs = append(dirs, "/usr/local/bin", "/usr/bin", "/opt/homebrew/bin")
	}
	return dirs
}

func commonTTSDirs(comp string) []string {
	return discoverDynamicTTSDirs(comp)
}

type inspectedYingce struct {
	dir        string
	nodeExe    string
	backendExe string
	webIndex   string
	notes      string
}

func inspectYingceDirectory(rawPath string) (inspectedYingce, bool) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		return inspectedYingce{}, false
	}
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return inspectedYingce{}, false
	}
	baseDir := clean
	if !fi.IsDir() {
		baseDir = filepath.Dir(clean)
	}

	candidates := []string{
		baseDir,
		filepath.Join(baseDir, "tools", "yingce"),
		filepath.Join(baseDir, "yingce"),
	}
	// Support Yingce 1.3.20–1.3.23 portable layout (<InstallRoot>/current.txt + <InstallRoot>/versions/<ver>)
	if curBytes, rErr := os.ReadFile(filepath.Join(baseDir, "current.txt")); rErr == nil {
		if ver := strings.TrimSpace(string(curBytes)); ver != "" && !strings.ContainsAny(ver, `/\`) {
			candidates = append(candidates, filepath.Join(baseDir, "versions", ver))
		}
	}
	if verEntries, rErr := os.ReadDir(filepath.Join(baseDir, "versions")); rErr == nil && len(verEntries) > 0 {
		var verNames []string
		for _, e := range verEntries {
			if e.IsDir() {
				verNames = append(verNames, e.Name())
			}
		}
		sort.Slice(verNames, func(i, j int) bool { return verNames[i] > verNames[j] })
		for _, vn := range verNames {
			candidates = append(candidates, filepath.Join(baseDir, "versions", vn))
		}
	}
	// If user selected <yingce>\runtime or <yingce>\runtime\node, also check parent dirs.
	parent := filepath.Dir(baseDir)
	if parent != "" && parent != baseDir {
		candidates = append(candidates, parent)
		grand := filepath.Dir(parent)
		if grand != "" && grand != parent {
			candidates = append(candidates, grand)
		}
	}

	seen := make(map[string]bool)
	for _, dir := range candidates {
		norm := strings.ToLower(filepath.Clean(dir))
		if seen[norm] || !isDir(dir) {
			continue
		}
		seen[norm] = true

		nodeExe := firstRegularFile(
			filepath.Join(dir, "runtime", "node", "node.exe"),
			filepath.Join(dir, "runtime", "node", "node"),
		)
		if nodeExe == "" {
			continue
		}
		backendExe := firstRegularFile(
			filepath.Join(dir, "runtime", "canvas-backend.exe"),
			filepath.Join(dir, "runtime", "canvas-backend"),
		)
		webIndex := firstRegularFile(filepath.Join(dir, "web", "dist", "index.html"))
		if backendExe == "" && webIndex == "" {
			continue
		}
		var parts []string
		if backendExe != "" {
			parts = append(parts, "canvas-backend")
		}
		if webIndex != "" {
			parts = append(parts, "web/dist")
		}
		return inspectedYingce{
			dir:        dir,
			nodeExe:    nodeExe,
			backendExe: backendExe,
			webIndex:   webIndex,
			notes:      "已检测到影策本地运行时（node + " + strings.Join(parts, " + ") + "）",
		}, true
	}
	return inspectedYingce{}, false
}

func validateYingceDir(rawPath string) (inspectedYingce, error) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		return inspectedYingce{}, fmt.Errorf("%w: 影策目录路径为空", ErrInvalidPath)
	}
	if _, err := os.Stat(clean); err != nil {
		return inspectedYingce{}, fmt.Errorf("%w: 路径 %s 不存在", ErrInvalidPath, clean)
	}
	insp, ok := inspectYingceDirectory(clean)
	if !ok {
		return inspectedYingce{}, fmt.Errorf("%w: 目录 %s 中未找到有效的影策运行时（需要 runtime\\node\\node.exe 以及 runtime\\canvas-backend.exe 或 web\\dist\\index.html）", ErrValidationFailed, clean)
	}
	return insp, nil
}

func validateLxMusicPath(rawPath string) (string, error) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		return "", fmt.Errorf("%w: 洛雪音乐路径为空", ErrInvalidPath)
	}
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("%w: 路径 %s 不存在", ErrInvalidPath, clean)
	}
	var candidates []string
	if fi.IsDir() {
		candidates = []string{
			filepath.Join(clean, "lx-music-desktop.exe"),
			filepath.Join(clean, "tools", "lx-music", "lx-music-desktop.exe"),
			filepath.Join(clean, "lx-music", "lx-music-desktop.exe"),
		}
	} else {
		if !strings.EqualFold(filepath.Base(clean), "lx-music-desktop.exe") {
			return "", fmt.Errorf("%w: 选择的文件 %s 不是 lx-music-desktop.exe", ErrValidationFailed, filepath.Base(clean))
		}
		candidates = []string{clean}
	}
	for _, c := range candidates {
		if isRegularFile(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("%w: 目录 %s 下未找到 lx-music-desktop.exe", ErrValidationFailed, clean)
}

func validateLibVLCPath(rawPath string) (string, error) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" {
		return "", fmt.Errorf("%w: libvlc 路径为空", ErrInvalidPath)
	}
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("%w: 路径 %s 不存在", ErrInvalidPath, clean)
	}
	var dirs []string
	if fi.IsDir() {
		dirs = []string{
			clean,
			filepath.Join(clean, "win-x64"),
			filepath.Join(clean, "libvlc", "win-x64"),
			filepath.Join(clean, "libvlc"),
		}
	} else {
		if !strings.EqualFold(filepath.Base(clean), "libvlc.dll") {
			return "", fmt.Errorf("%w: 选择的文件 %s 不是 libvlc.dll", ErrValidationFailed, filepath.Base(clean))
		}
		dirs = []string{filepath.Dir(clean)}
	}
	for _, d := range dirs {
		if isRegularFile(filepath.Join(d, "libvlc.dll")) {
			return d, nil
		}
	}
	return "", fmt.Errorf("%w: 目录 %s 下未找到 libvlc.dll", ErrValidationFailed, clean)
}

func (m *Manager) detectYingce(root string, linked linkedRecord, activeTaskID string) *ComponentStatus {
	managedDir := filepath.Join(root, "yingce")
	st := &ComponentStatus{
		Component:          ComponentYingce,
		DisplayName:        "影策个人版 · 无限画布引擎",
		Status:             StatusMissingNeedDownload,
		ManagedDir:         managedDir,
		LinkedPath:         linked.Path,
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(ComponentYingce),
	}

	type searchProbe struct {
		path   string
		source string
	}
	var probes []searchProbe
	if strings.TrimSpace(linked.Path) != "" {
		probes = append(probes, searchProbe{path: linked.Path, source: SourceLinked})
	}
	probes = append(probes, searchProbe{path: managedDir, source: SourceManagedRoot})
	for _, d := range m.extraYingceDirs {
		if strings.TrimSpace(d) != "" {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}
	if !m.disableSystemPathLookup {
		if envDir := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_DIR")); envDir != "" {
			probes = append(probes, searchProbe{path: envDir, source: SourceSystemPath})
		}
	}
	if !m.disableCommonDirs {
		for _, d := range commonYingceDirs() {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}

	seen := make(map[string]bool)
	var brokenLinkErr string
	for _, p := range probes {
		insp, ok := inspectYingceDirectory(p.path)
		if !ok {
			if p.source == SourceLinked {
				brokenLinkErr = "目录不存在或缺少 runtime\\node\\node.exe / canvas-backend.exe"
			}
			continue
		}
		key := strings.ToLower(filepath.Clean(insp.dir))
		if seen[key] {
			continue
		}
		seen[key] = true

		entry := insp.backendExe
		if entry == "" {
			entry = insp.nodeExe
		}
		st.DetectedCandidates = append(st.DetectedCandidates, DetectedCandidate{
			Path:        insp.dir,
			Source:      p.source,
			EntryScript: entry,
			Notes:       insp.notes,
		})
		if st.ActivePath == "" {
			st.ActivePath = insp.dir
			st.EntryScript = entry
			st.Source = p.source
			if p.source == SourceManagedRoot || isPathInsideDir(insp.dir, managedDir) {
				st.Status = StatusReady
				st.Message = fmt.Sprintf("影策个人版已在统一运行库目录 %s 就绪", insp.dir)
			} else {
				st.Status = StatusLinkedExisting
				st.Message = fmt.Sprintf("已在 %s 检测到影策个人版，已自动关联，可直接嵌入运行！", insp.dir)
			}
			st.ActionHint = "支持在工作台嵌入运行或一键弹出独立大窗"
		}
	}

	if activeTaskID != "" {
		st.Status = StatusDownloading
		st.Message = "正在下载并安装影策个人版到统一运行库目录..."
		st.ActionHint = "请等待下载校验与安全解压完成"
	} else if st.ActivePath == "" {
		st.Status = StatusMissingNeedDownload
		if brokenLinkErr != "" {
			st.Message = fmt.Sprintf("本机未检测到可用影策个人版（原链接 %s 已失效：%s）", linked.Path, brokenLinkErr)
		} else {
			st.Message = "本机未检测到影策个人版运行时，请手动选择已有影策目录或通过下载包安装"
		}
		st.ActionHint = "点击「选择本地影策目录」立即关联，或配置镜像包下载安装"
	}
	return st
}

func (m *Manager) detectLxMusic(root string, linked linkedRecord, activeTaskID string) *ComponentStatus {
	managedDir := filepath.Join(root, "lx-music")
	st := &ComponentStatus{
		Component:          ComponentLxMusic,
		DisplayName:        "洛雪音乐独立播放器（LX Music）",
		Status:             StatusMissingNeedDownload,
		ManagedDir:         managedDir,
		LinkedPath:         linked.Path,
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(ComponentLxMusic),
	}

	type searchProbe struct {
		path   string
		source string
	}
	var probes []searchProbe
	if strings.TrimSpace(linked.Path) != "" {
		probes = append(probes, searchProbe{path: linked.Path, source: SourceLinked})
	}
	probes = append(probes, searchProbe{path: managedDir, source: SourceManagedRoot})
	for _, d := range m.extraLxMusicDirs {
		if strings.TrimSpace(d) != "" {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}
	if !m.disableSystemPathLookup {
		if envDir := strings.TrimSpace(os.Getenv("HUAHUA_LXMUSIC_DIR")); envDir != "" {
			probes = append(probes, searchProbe{path: envDir, source: SourceSystemPath})
		}
	}
	if !m.disableCommonDirs {
		for _, d := range commonLxMusicDirs() {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}

	seen := make(map[string]bool)
	var brokenLinkErr string
	for _, p := range probes {
		exePath, err := validateLxMusicPath(p.path)
		if err != nil {
			if p.source == SourceLinked {
				brokenLinkErr = err.Error()
			}
			continue
		}
		key := strings.ToLower(filepath.Clean(exePath))
		if seen[key] {
			continue
		}
		seen[key] = true

		st.DetectedCandidates = append(st.DetectedCandidates, DetectedCandidate{
			Path:        exePath,
			Source:      p.source,
			EntryScript: exePath,
			Notes:       "已检测到洛雪音乐独立客户端",
		})
		if st.ActivePath == "" {
			st.ActivePath = exePath
			st.EntryScript = exePath
			st.Source = p.source
			if p.source == SourceManagedRoot || isPathInsideDir(exePath, managedDir) {
				st.Status = StatusReady
				st.Message = fmt.Sprintf("洛雪音乐已在统一运行库目录 %s 就绪", exePath)
			} else {
				st.Status = StatusLinkedExisting
				st.Message = fmt.Sprintf("已在 %s 检测到洛雪音乐，已自动关联，可直接独立启动！", exePath)
			}
			st.ActionHint = "支持独立窗口启动与内置 10 种音源管理"
		}
	}

	if activeTaskID != "" {
		st.Status = StatusDownloading
		st.Message = "正在下载并安装洛雪音乐到统一运行库目录..."
		st.ActionHint = "请等待下载校验与安全解压完成"
	} else if st.ActivePath == "" {
		st.Status = StatusMissingNeedDownload
		if brokenLinkErr != "" {
			st.Message = fmt.Sprintf("本机未检测到可用洛雪音乐（原链接 %s 已失效：%s）", linked.Path, brokenLinkErr)
		} else {
			st.Message = "本机未检测到洛雪音乐（lx-music-desktop.exe），请手动选择目录关联或通过镜像包下载安装"
		}
		st.ActionHint = "点击「选择本地洛雪音乐目录」立即关联，或配置下载包安装"
	}
	return st
}

func (m *Manager) detectLibVLC(root string, linked linkedRecord, activeTaskID string) *ComponentStatus {
	managedDir := filepath.Join(root, "libvlc", "win-x64")
	st := &ComponentStatus{
		Component:          ComponentLibVLC,
		DisplayName:        "LibVLC 原生解码内核（花花影视播放器）",
		Status:             StatusMissingNeedDownload,
		ManagedDir:         managedDir,
		LinkedPath:         linked.Path,
		DetectedCandidates: []DetectedCandidate{},
		ActiveTaskID:       activeTaskID,
		DefaultMirrorURL:   m.mirrorFor(ComponentLibVLC),
	}

	type searchProbe struct {
		path   string
		source string
	}
	var probes []searchProbe
	if strings.TrimSpace(linked.Path) != "" {
		probes = append(probes, searchProbe{path: linked.Path, source: SourceLinked})
	}
	probes = append(probes,
		searchProbe{path: managedDir, source: SourceManagedRoot},
		searchProbe{path: filepath.Join(root, "libvlc"), source: SourceManagedRoot},
	)
	for _, d := range m.extraLibVLCDirs {
		if strings.TrimSpace(d) != "" {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}
	if !m.disableSystemPathLookup {
		if envDir := strings.TrimSpace(os.Getenv("HUAHUA_LIBVLC_DIR")); envDir != "" {
			probes = append(probes, searchProbe{path: envDir, source: SourceSystemPath})
		}
	}
	if !m.disableCommonDirs {
		for _, d := range commonLibVLCDirs() {
			probes = append(probes, searchProbe{path: d, source: SourceCommonDir})
		}
	}

	seen := make(map[string]bool)
	var brokenLinkErr string
	for _, p := range probes {
		vlcDir, err := validateLibVLCPath(p.path)
		if err != nil {
			if p.source == SourceLinked {
				brokenLinkErr = err.Error()
			}
			continue
		}
		key := strings.ToLower(filepath.Clean(vlcDir))
		if seen[key] {
			continue
		}
		seen[key] = true

		dllPath := filepath.Join(vlcDir, "libvlc.dll")
		st.DetectedCandidates = append(st.DetectedCandidates, DetectedCandidate{
			Path:        vlcDir,
			Source:      p.source,
			EntryScript: dllPath,
			Notes:       "已检测到 libvlc.dll 原生解码库",
		})
		if st.ActivePath == "" {
			st.ActivePath = vlcDir
			st.EntryScript = dllPath
			st.Source = p.source
			if p.source == SourceManagedRoot || isPathInsideDir(vlcDir, filepath.Join(root, "libvlc")) {
				st.Status = StatusReady
				st.Message = fmt.Sprintf("LibVLC 已在统一运行库目录 %s 就绪", vlcDir)
			} else {
				st.Status = StatusLinkedExisting
				st.Message = fmt.Sprintf("已在 %s 检测到 LibVLC 解码内核，花花影视可直接调用！", vlcDir)
			}
			st.ActionHint = "独立花花影视播放器会自动加载该目录的 libvlc.dll"
		}
	}

	if activeTaskID != "" {
		st.Status = StatusDownloading
		st.Message = "正在下载并安装 LibVLC 解码内核到统一运行库目录..."
		st.ActionHint = "请等待下载校验与安全解压完成"
	} else if st.ActivePath == "" {
		st.Status = StatusMissingNeedDownload
		if brokenLinkErr != "" {
			st.Message = fmt.Sprintf("本机未检测到可用 LibVLC（原链接 %s 已失效：%s）", linked.Path, brokenLinkErr)
		} else {
			st.Message = "本机未检测到 LibVLC（libvlc.dll），花花影视可手动指定本地 VLC/libvlc 目录或按需下载"
		}
		st.ActionHint = "安装 VLC 或选择已有 libvlc\\win-x64 目录即可解锁独立花花影视播放"
	}
	return st
}

func commonYingceDirs() []string {
	var dirs []string
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		dirs = append(dirs, filepath.Join(exeDir, "tools", "yingce"))
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		dirs = append(dirs,
			filepath.Join(localAppData, "YingceCanvas"),
			filepath.Join(localAppData, "花花的工具箱", "tools", "yingce"),
			filepath.Join(localAppData, "HuahuaToolboxV6", "tools", "yingce"),
		)
	}
	if envDir := strings.TrimSpace(os.Getenv("HUAHUA_YINGCE_DIR")); envDir != "" {
		dirs = append(dirs, envDir)
	}
	if envDir2 := strings.TrimSpace(os.Getenv("YINGCE_DIR")); envDir2 != "" {
		dirs = append(dirs, envDir2)
	}
	if runtime.GOOS == "windows" {
		if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
			dirs = append(dirs, filepath.Join(pf, "YingceCanvas"))
		}
	}
	return dirs
}

func commonLxMusicDirs() []string {
	var dirs []string
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		dirs = append(dirs, filepath.Join(exeDir, "tools", "lx-music", "lx-music-desktop.exe"))
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		dirs = append(dirs,
			filepath.Join(localAppData, "花花的工具箱", "tools", "lx-music", "lx-music-desktop.exe"),
			filepath.Join(localAppData, "HuahuaToolboxV6", "tools", "lx-music", "lx-music-desktop.exe"),
			filepath.Join(localAppData, "Programs", "lx-music-desktop", "lx-music-desktop.exe"),
		)
	}
	if progFiles := strings.TrimSpace(os.Getenv("ProgramFiles")); progFiles != "" {
		dirs = append(dirs, filepath.Join(progFiles, "lx-music-desktop", "lx-music-desktop.exe"))
	}
	if runtime.GOOS == "windows" {
		dirs = append(dirs,
			`C:\Program Files\lx-music-desktop\lx-music-desktop.exe`,
			`C:\Program Files (x86)\lx-music-desktop\lx-music-desktop.exe`,
		)
	}
	return dirs
}

func commonLibVLCDirs() []string {
	var dirs []string
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		dirs = append(dirs, filepath.Join(exeDir, "libvlc", "win-x64"))
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		dirs = append(dirs,
			filepath.Join(localAppData, "花花的工具箱", "libvlc", "win-x64"),
			filepath.Join(localAppData, "HuahuaToolboxV6", "libvlc", "win-x64"),
		)
	}
	if progFiles := strings.TrimSpace(os.Getenv("ProgramFiles")); progFiles != "" {
		dirs = append(dirs, filepath.Join(progFiles, "VideoLAN", "VLC"))
	}
	if runtime.GOOS == "windows" {
		dirs = append(dirs,
			`C:\Program Files\VideoLAN\VLC`,
			`C:\Program Files (x86)\VideoLAN\VLC`,
		)
	}
	return dirs
}

func firstRegularFile(paths ...string) string {
	for _, p := range paths {
		if isRegularFile(p) {
			return p
		}
	}
	return ""
}

func (m *Manager) syncFromRuntimeLinksFile(force bool) {
	if strings.TrimSpace(m.runtimeLinksFile) == "" {
		return
	}
	fi, err := os.Stat(m.runtimeLinksFile)
	if err != nil || fi.IsDir() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !force && !fi.ModTime().After(m.runtimeLinksModTime) {
		return
	}
	raw, err := os.ReadFile(m.runtimeLinksFile)
	if err != nil {
		return
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return
	}
	for k, v := range parsed {
		comp, ok := normalizeComponent(k)
		if !ok {
			continue
		}
		strVal, isStr := v.(string)
		if !isStr {
			continue
		}
		trimmed := strings.TrimSpace(strVal)
		if trimmed == "" {
			continue
		}
		existing := m.linkedPaths[comp]
		if existing.Path != trimmed {
			existing.Path = trimmed
			existing.LinkedAt = fi.ModTime()
			m.linkedPaths[comp] = existing
		}
	}
	m.runtimeLinksModTime = fi.ModTime()
}

func (m *Manager) saveRuntimeLinksLocked() error {
	if strings.TrimSpace(m.runtimeLinksFile) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.runtimeLinksFile), 0o755); err != nil {
		return err
	}
	flat := make(map[string]string, len(m.linkedPaths)+1)
	for comp, rec := range m.linkedPaths {
		if strings.TrimSpace(rec.Path) != "" {
			flat[comp] = strings.TrimSpace(rec.Path)
		}
	}
	flat["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
	raw, err := json.MarshalIndent(flat, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.runtimeLinksFile + "." + randHex(4) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.runtimeLinksFile); err != nil {
		_ = os.Remove(m.runtimeLinksFile)
		if rErr := os.Rename(tmp, m.runtimeLinksFile); rErr != nil {
			_ = os.Remove(tmp)
			return rErr
		}
	}
	if fi, err := os.Stat(m.runtimeLinksFile); err == nil {
		m.runtimeLinksModTime = fi.ModTime()
	}
	return nil
}

func (m *Manager) mirrorFor(comp string) string {
	if v := strings.TrimSpace(m.customMirrors[comp]); v != "" {
		return v
	}
	return strings.TrimSpace(m.defaultMirrors[comp])
}

func (m *Manager) loadConfig() error {
	raw, err := os.ReadFile(m.configFile)
	if err != nil {
		return err
	}
	var cfg persistedConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.RuntimeRoot) != "" {
		if abs, aErr := filepath.Abs(strings.TrimSpace(cfg.RuntimeRoot)); aErr == nil {
			m.runtimeRoot = abs
		}
	}
	if cfg.LinkedPaths != nil {
		m.linkedPaths = cfg.LinkedPaths
	}
	if cfg.CustomMirrors != nil {
		m.customMirrors = cfg.CustomMirrors
	}
	return nil
}

func (m *Manager) saveConfigLocked() error {
	if err := os.MkdirAll(m.stateDir, 0o755); err != nil {
		return err
	}
	cfg := persistedConfig{
		RuntimeRoot:   m.runtimeRoot,
		LinkedPaths:   m.linkedPaths,
		CustomMirrors: m.customMirrors,
		UpdatedAt:     time.Now(),
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.configFile + "." + randHex(4) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.configFile); err != nil {
		_ = os.Remove(m.configFile)
		if rErr := os.Rename(tmp, m.configFile); rErr != nil {
			_ = os.Remove(tmp)
			return rErr
		}
	}
	return m.saveRuntimeLinksLocked()
}

func normalizeComponent(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ffmpeg", "ffprobe", "ffamage":
		return ComponentFFmpeg, true
	case "tts", "tts_all", "tts-all":
		return ComponentTTS, true
	case "tts1", "tts-1", "indextts", "indextts2":
		return ComponentTTS1, true
	case "tts2", "tts-2", "voxcpm":
		return ComponentTTS2, true
	case "huahua-edit", "huahua_edit", "codex-edit", "ai-edit":
		return ComponentHuahuaEdit, true
	case "yingce", "yingce-canvas", "canvas":
		return ComponentYingce, true
	case "lx-music", "lxmusic", "lx_music", "music":
		return ComponentLxMusic, true
	case "libvlc", "vlc", "huahua-film-vlc":
		return ComponentLibVLC, true
	case "pet-library", "pets", "pet-pack", "desktop-pet":
		return ComponentPetPack, true
	case "arcade", "games", "arcade-pack":
		return ComponentArcade, true
	case "drama-roughcut", "roughcut", "asr", "roughcut-asr":
		return ComponentRoughcut, true
	default:
		return "", false
	}
}

func exeExt() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func isRegularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func isPathInsideDir(target, baseDir string) bool {
	aTarget, err1 := filepath.Abs(target)
	aBase, err2 := filepath.Abs(baseDir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(aBase, aTarget)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func cloneTTSPreflight(src *TTSPreflightReport) *TTSPreflightReport {
	if src == nil {
		return nil
	}
	cp := *src
	if src.MissingItems != nil {
		cp.MissingItems = append([]string(nil), src.MissingItems...)
	} else {
		cp.MissingItems = []string{}
	}
	if src.Items != nil {
		cp.Items = append([]TTSPreflightItem(nil), src.Items...)
	} else {
		cp.Items = []TTSPreflightItem{}
	}
	return &cp
}

func cloneComponentStatus(src *ComponentStatus) *ComponentStatus {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Preflight = cloneTTSPreflight(src.Preflight)
	if src.DetectedCandidates != nil {
		cp.DetectedCandidates = make([]DetectedCandidate, len(src.DetectedCandidates))
		for i, c := range src.DetectedCandidates {
			if c.MissingItems != nil {
				c.MissingItems = append([]string(nil), c.MissingItems...)
			}
			cp.DetectedCandidates[i] = c
		}
	} else {
		cp.DetectedCandidates = []DetectedCandidate{}
	}
	return &cp
}

func cloneDownloadTask(src *DownloadTask) *DownloadTask {
	if src == nil {
		return nil
	}
	cp := *src
	if src.CompletedAt != nil {
		t := *src.CompletedAt
		cp.CompletedAt = &t
	}
	return &cp
}

func randHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
