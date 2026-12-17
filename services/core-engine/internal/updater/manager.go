package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/siteadmin"
)

var (
	// ErrInvalidURL indicates a rejected non-HTTP(S) or malformed URL.
	ErrInvalidURL = errors.New("仅允许合法的 http:// 或 https:// 更新地址")
	// ErrDownloadInProgress indicates an update download is already running.
	ErrDownloadInProgress = errors.New("当前已有更新安装包正在下载中，请等待完成或先取消")
	// ErrInvalidPackage indicates a missing, non-.exe, non-PE, or undersized installer file.
	ErrInvalidPackage = errors.New("安装包文件无效")
	// ErrNotReadyToInstall indicates no verified installer is currently ready.
	ErrNotReadyToInstall = errors.New("当前尚未准备好已校验的安装包")
)

var (
	versionInFilenameRe = regexp.MustCompile(`(?i)(\d+\.\d+\.\d+(?:\.\d+)?(?:-(?:alpha|beta|rc|pre|dev)[0-9A-Za-z.-]*)?)`)
	sha256InBodyRe      = regexp.MustCompile(`(?i)\b([a-f0-9]{64})\b`)
)

// maxDownloadAttempts 为安装包下载（含断点续传）的最大尝试次数。
const maxDownloadAttempts = 4

// downloadRetryDelay 返回第 attempt 次尝试前的等待时间（测试中可被覆盖）。
var downloadRetryDelay = func(attempt int) time.Duration {
	return time.Duration(attempt-1) * 2 * time.Second
}

const defaultGitHubLatestReleaseAPI = "https://api.github.com/repos/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/latest"

// Manager manages update configuration, remote version checking, streaming downloads,
// PE/SHA-256 verification, and offline installer selection.
type Manager struct {
	mu                   sync.RWMutex
	dataDir              string
	updaterDir           string
	downloadsDir         string
	configPath           string
	currentVersion       string
	mode                 string
	publicURL            string
	defaultServerURL     string
	enableGitHubFallback bool
	httpClient           *http.Client
	now                  func() time.Time
	minLocalPackageBytes int64

	cfg    Config
	status UpdateStatus

	activeDownloadSeq uint64
	activeCancel      context.CancelFunc
	activePartPath    string
}

// NewManager constructs a persistent, concurrency-safe self-update manager.
func NewManager(opts ManagerOptions) (*Manager, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = "."
	}
	updaterDir := filepath.Join(dataDir, "updater")
	downloadsDir := filepath.Join(updaterDir, "downloads")
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create updater directories: %w", err)
	}

	curVer := strings.TrimSpace(opts.CurrentVersion)
	if curVer == "" {
		curVer = "6.0.0"
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "server" {
		mode = "local"
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	minBytes := opts.MinLocalPackageBytes
	if minBytes <= 0 {
		minBytes = DefaultMinLocalPackageBytes
	}

	m := &Manager{
		dataDir:              dataDir,
		updaterDir:           updaterDir,
		downloadsDir:         downloadsDir,
		configPath:           filepath.Join(updaterDir, "config.json"),
		currentVersion:       curVer,
		mode:                 mode,
		publicURL:            normalizeBaseURL(opts.PublicURL),
		defaultServerURL:     normalizeBaseURL(opts.DefaultServerURL),
		enableGitHubFallback: opts.EnableGitHubFallback,
		httpClient:           opts.HTTPClient,
		now:                  nowFn,
		minLocalPackageBytes: minBytes,
		cfg: Config{
			ServerURL:          normalizeBaseURL(os.Getenv("HUAHUA_UPDATE_SERVER_URL")),
			Channel:            ChannelStable,
			AutoCheckOnStartup: true,
		},
	}

	if err := m.loadConfigLocked(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load updater config: %w", err)
	}
	m.status = UpdateStatus{
		CurrentVersion: curVer,
		Mode:           mode,
		State:          StateIdle,
	}
	m.syncStatusConfigFieldsLocked()
	return m, nil
}

// GetConfig returns a copy of the persisted updater configuration.
func (m *Manager) GetConfig() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// UpdateConfig updates and persists updater settings at <DataDir>/updater/config.json.
func (m *Manager) UpdateConfig(req ConfigUpdateRequest) (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	next := m.cfg
	if req.ServerURL != nil {
		raw := strings.TrimSpace(*req.ServerURL)
		if raw == "" {
			next.ServerURL = ""
		} else {
			norm, err := validateHTTPURL(raw)
			if err != nil {
				return Config{}, fmt.Errorf("%w: 更新服务器地址必须以 http:// 或 https:// 开头", ErrInvalidURL)
			}
			next.ServerURL = strings.TrimRight(norm, "/")
		}
	}
	if req.Channel != nil {
		ch := strings.ToLower(strings.TrimSpace(*req.Channel))
		if ch == "" {
			ch = ChannelStable
		}
		if ch != ChannelStable && ch != ChannelBeta {
			return Config{}, errors.New("更新通道 channel 仅支持 stable 或 beta")
		}
		next.Channel = ch
	}
	if req.AutoCheckOnStartup != nil {
		next.AutoCheckOnStartup = *req.AutoCheckOnStartup
	}
	if req.IgnoredVersion != nil {
		next.IgnoredVersion = strings.TrimSpace(*req.IgnoredVersion)
	}

	if err := m.saveConfigLocked(next); err != nil {
		return Config{}, fmt.Errorf("保存更新配置失败: %w", err)
	}
	m.cfg = next
	m.syncStatusConfigFieldsLocked()
	if m.status.Release != nil {
		m.status.IsIgnored = isVersionIgnored(m.cfg.IgnoredVersion, m.status.Release.Version)
	}
	return m.cfg, nil
}

// GetStatus returns a thread-safe deep snapshot of the current update state.
func (m *Manager) GetStatus() UpdateStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cloneStatusLocked()
}

// Check queries the configured update server for the latest release and updates the state machine.
func (m *Manager) Check(ctx context.Context, req CheckRequest) (UpdateStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	m.mu.Lock()
	if m.status.State == StateDownloading || m.status.State == StateVerifying || m.status.State == StateInstalling {
		snap := m.cloneStatusLocked()
		m.mu.Unlock()
		return snap, nil
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" {
		channel = m.cfg.Channel
	}
	if channel != ChannelStable && channel != ChannelBeta {
		channel = ChannelStable
	}

	rawExplicit := strings.TrimSpace(req.ServerURL)
	if rawExplicit != "" {
		if _, err := validateHTTPURL(rawExplicit); err != nil {
			m.status.State = StateError
			m.status.ErrorMessage = "更新服务器地址无效，仅允许 http:// 或 https://"
			m.syncStatusConfigFieldsLocked()
			snap := m.cloneStatusLocked()
			m.mu.Unlock()
			return snap, fmt.Errorf("%w: %s", ErrInvalidURL, rawExplicit)
		}
	}

	baseURL := m.resolveServerURLLocked(rawExplicit)
	// v6.9.5: 客户端启动自检会把官方服务器地址作为 serverUrl 显式传入；此前这会关闭 GitHub Releases 兜底，
	// 导致官方服务器未同步新安装包（或暂时无法访问）时永远检测不到新版本。显式地址为官方默认地址时同样启用兜底并择新。
	useGitHubFallback := m.enableGitHubFallback &&
		(rawExplicit == "" || (m.defaultServerURL != "" && normalizeBaseURL(rawExplicit) == m.defaultServerURL))
	if baseURL == "" && !useGitHubFallback {
		m.status.State = StateUnconfigured
		m.status.HasUpdate = false
		m.status.IsIgnored = false
		m.status.Release = nil
		m.status.ErrorMessage = "尚未配置更新服务器地址。请填写官方/内网更新服务器地址，或直接选择本机/共享盘上的新版安装包进行离线更新。"
		m.status.LastCheckedAt = m.now().UTC().Format(time.RFC3339)
		m.syncStatusConfigFieldsLocked()
		snap := m.cloneStatusLocked()
		m.mu.Unlock()
		return snap, nil
	}

	curVersion := m.currentVersion
	ignoredVer := m.cfg.IgnoredVersion
	m.status.State = StateChecking
	m.status.ErrorMessage = ""
	m.syncStatusConfigFieldsLocked()
	m.mu.Unlock()

	var (
		rel *LatestReleaseInfo
		err error
	)
	if baseURL != "" {
		rel, err = m.fetchRemoteRelease(ctx, baseURL, curVersion, channel, req.AuthHeader)
	}
	if useGitHubFallback && !errors.Is(err, errManifest) && (rel == nil || !rel.Authoritative) {
		ghRel, ghErr := m.fetchGitHubLatestRelease(ctx, curVersion, channel)
		if ghErr == nil && ghRel != nil {
			if err != nil || rel == nil || siteadmin.CompareSemver(rel.Version, ghRel.Version) < 0 {
				rel = ghRel
				err = nil
			} else if siteadmin.CompareSemver(rel.Version, ghRel.Version) == 0 && rel.SHA256 == "" && ghRel.SHA256 != "" {
				rel.SHA256 = ghRel.SHA256
				if rel.FileSizeBytes <= 0 && ghRel.FileSizeBytes > 0 {
					rel.FileSizeBytes = ghRel.FileSizeBytes
				}
			}
		} else if err != nil && baseURL == "" {
			err = ghErr
		}
	}
	checkedAt := m.now().UTC().Format(time.RFC3339)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.status.LastCheckedAt = checkedAt
	if baseURL != "" {
		m.status.EffectiveServerURL = baseURL
	} else if rel != nil && rel.Source == "github_release" {
		m.status.EffectiveServerURL = "https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/releases"
	}

	if err != nil || rel == nil {
		m.status.Release = nil
		m.status.HasUpdate = false
		if err == nil {
			err = errors.New("未获取到可用软件更新信息")
		}
		m.status.State = StateError
		m.status.ErrorMessage = err.Error()
		m.syncStatusConfigFieldsLocked()
		return m.cloneStatusLocked(), err
	}

	hasUpdate := siteadmin.CompareSemver(curVersion, rel.Version) < 0
	ignored := hasUpdate && !rel.Mandatory && isVersionIgnored(ignoredVer, rel.Version)

	m.status.Release = rel
	m.status.HasUpdate = hasUpdate
	m.status.IsIgnored = ignored
	m.status.ErrorMessage = ""
	m.status.DownloadedBytes = 0
	m.status.TotalBytes = rel.FileSizeBytes
	m.status.Percent = 0
	m.status.SpeedBytesPerSec = 0
	m.status.ETASeconds = 0

	// Preserve ready_to_install if an already-verified file for the exact same latest version & hash exists on disk.
	if hasUpdate && m.status.LocalFilePath != "" && m.status.VerifiedSHA256 != "" &&
		(rel.SHA256 == "" || strings.EqualFold(m.status.VerifiedSHA256, rel.SHA256)) {
		if st, statErr := os.Stat(m.status.LocalFilePath); statErr == nil && st.Mode().IsRegular() {
			m.status.State = StateReadyToInstall
			m.status.DownloadedBytes = st.Size()
			m.status.TotalBytes = st.Size()
			m.status.Percent = 100
			m.syncStatusConfigFieldsLocked()
			return m.cloneStatusLocked(), nil
		}
	}

	m.status.LocalFilePath = ""
	m.status.VerifiedSHA256 = ""
	if hasUpdate {
		m.status.State = StateAvailable
	} else {
		m.status.State = StateUpToDate
	}
	m.syncStatusConfigFieldsLocked()
	return m.cloneStatusLocked(), nil
}

// StartDownload validates the download URL and asynchronously streams, tracks, and verifies the installer.
func (m *Manager) StartDownload(_ context.Context, req DownloadRequest) (UpdateStatus, error) {
	m.mu.Lock()
	if m.status.State == StateDownloading || m.status.State == StateVerifying {
		snap := m.cloneStatusLocked()
		m.mu.Unlock()
		return snap, ErrDownloadInProgress
	}

	rawURL := strings.TrimSpace(req.DownloadURL)
	version := strings.TrimSpace(req.Version)
	expectedSha := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256))
	expectedSize := req.FileSizeBytes

	if m.status.Release != nil {
		if r := m.status.Release; r.Authoritative && (!m.status.HasUpdate || rawURL != "" && rawURL != r.DownloadURL || version != "" && version != r.Version || expectedSize > 0 && expectedSize != r.FileSizeBytes || expectedSha != "" && expectedSha != r.SHA256) {
			snap := m.cloneStatusLocked()
			m.mu.Unlock()
			return snap, errManifest
		}
		if rawURL == "" {
			rawURL = strings.TrimSpace(m.status.Release.DownloadURL)
		}
		if version == "" {
			version = strings.TrimSpace(m.status.Release.Version)
		}
		if expectedSha == "" {
			expectedSha = strings.ToLower(strings.TrimSpace(m.status.Release.SHA256))
		}
		if expectedSize <= 0 {
			expectedSize = m.status.Release.FileSizeBytes
		}
	}
	if rawURL == "" {
		m.mu.Unlock()
		return m.GetStatus(), errors.New("缺少可下载的安装包链接，请先执行检查更新")
	}
	safeURL, err := validateHTTPURL(rawURL)
	if err != nil {
		m.status.State = StateError
		m.status.ErrorMessage = "拒绝不安全的下载链接：仅允许 http:// 或 https:// 协议"
		m.syncStatusConfigFieldsLocked()
		snap := m.cloneStatusLocked()
		m.mu.Unlock()
		return snap, fmt.Errorf("%w: %s", ErrInvalidURL, rawURL)
	}
	if version == "" {
		version = "latest"
	}

	safeVer := sanitizeVersionToken(version)
	if safeVer == "" {
		safeVer = "latest"
	}
	finalName := fmt.Sprintf("HuahuaToolbox-Setup-%s.exe", safeVer)
	finalPath := filepath.Join(m.downloadsDir, finalName)
	partPath := finalPath + ".part"

	dlCtx, dlCancel := context.WithCancel(context.Background())
	m.activeDownloadSeq++
	seq := m.activeDownloadSeq
	m.activeCancel = dlCancel
	m.activePartPath = partPath

	if m.status.Release == nil {
		m.status.Release = &LatestReleaseInfo{
			Version:       version,
			Channel:       m.cfg.Channel,
			FileName:      finalName,
			FileSizeBytes: expectedSize,
			SHA256:        expectedSha,
			DownloadURL:   safeURL,
			Source:        "remote",
		}
	}
	m.status.State = StateDownloading
	m.status.DownloadedBytes = 0
	m.status.TotalBytes = expectedSize
	m.status.Percent = 0
	m.status.SpeedBytesPerSec = 0
	m.status.ETASeconds = 0
	m.status.LocalFilePath = ""
	m.status.VerifiedSHA256 = ""
	m.status.ErrorMessage = ""
	m.syncStatusConfigFieldsLocked()
	snap := m.cloneStatusLocked()
	m.mu.Unlock()

	mirror := ""
	if snap.Release != nil && !snap.Release.RequireLoginToDownload && snap.Release.Version == version && snap.Release.FileName == "HuahuaToolbox-Setup-x64.exe" && len(expectedSha) == 64 && expectedSize > 0 && strings.HasPrefix(safeURL, "https://huahua-toolbox.duckdns.org/api/v1/site/download/latest?") && regexp.MustCompile(`^[0-9]+[.][0-9]+[.][0-9]+$`).MatchString(version) {
		mirror = "https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/download/v" + version + "/HuahuaToolbox-Setup-x64.exe"
	}
	go m.runDownloadWorker(dlCtx, seq, mirror, safeURL, req.AuthHeader, expectedSha, expectedSize, version, partPath, finalPath)
	return snap, nil
}

// CancelDownload aborts an active download and cleans up any partial temporary file.
func (m *Manager) CancelDownload() UpdateStatus {
	m.mu.Lock()
	cancel := m.activeCancel
	partPath := m.activePartPath
	m.activeCancel = nil
	m.activePartPath = ""
	m.activeDownloadSeq++

	if m.status.State == StateDownloading || m.status.State == StateVerifying {
		if m.status.Release != nil && m.status.HasUpdate {
			m.status.State = StateAvailable
		} else {
			m.status.State = StateIdle
		}
		m.status.DownloadedBytes = 0
		m.status.Percent = 0
		m.status.SpeedBytesPerSec = 0
		m.status.ETASeconds = 0
		m.status.ErrorMessage = ""
	}
	m.syncStatusConfigFieldsLocked()
	snap := m.cloneStatusLocked()
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if partPath != "" {
		_ = os.Remove(partPath)
	}
	return snap
}

// SelectLocalPackage verifies an offline/NAS installer (.exe, size, PE MZ magic, real SHA-256)
// and marks it ready_to_install.
func (m *Manager) SelectLocalPackage(rawPath string) (UpdateStatus, error) {
	cleaned := strings.TrimSpace(rawPath)
	if cleaned == "" {
		return m.GetStatus(), fmt.Errorf("%w: 请选择有效的 .exe 安装包路径", ErrInvalidPackage)
	}
	cleaned = strings.Trim(cleaned, `"`)
	absPath, err := filepath.Abs(cleaned)
	if err != nil {
		return m.GetStatus(), fmt.Errorf("%w: 无法解析安装包路径", ErrInvalidPackage)
	}
	if !strings.EqualFold(filepath.Ext(absPath), ".exe") {
		return m.GetStatus(), fmt.Errorf("%w: 仅支持选择 .exe 格式的花花工具箱安装包", ErrInvalidPackage)
	}
	st, err := os.Stat(absPath)
	if err != nil {
		return m.GetStatus(), fmt.Errorf("%w: 指定的安装包文件不存在或无法访问", ErrInvalidPackage)
	}
	if !st.Mode().IsRegular() {
		return m.GetStatus(), fmt.Errorf("%w: 所选路径不是常规文件", ErrInvalidPackage)
	}
	if st.Size() < m.minLocalPackageBytes {
		return m.GetStatus(), fmt.Errorf("%w: 安装包体积过小（需不少于 %d 字节），可能不完整或已损坏", ErrInvalidPackage, m.minLocalPackageBytes)
	}

	shaHex, err := verifyPEAndHashFile(absPath)
	if err != nil {
		return m.GetStatus(), err
	}

	baseName := filepath.Base(absPath)
	inferredVersion := inferVersionFromFileName(baseName)

	m.mu.Lock()
	defer m.mu.Unlock()

	// Abort any ongoing remote download before switching to local package.
	if m.activeCancel != nil {
		m.activeCancel()
		m.activeCancel = nil
		m.activeDownloadSeq++
	}
	if m.activePartPath != "" {
		_ = os.Remove(m.activePartPath)
		m.activePartPath = ""
	}

	m.status.State = StateReadyToInstall
	m.status.HasUpdate = true
	m.status.IsIgnored = false
	m.status.LocalFilePath = absPath
	m.status.VerifiedSHA256 = shaHex
	m.status.DownloadedBytes = st.Size()
	m.status.TotalBytes = st.Size()
	m.status.Percent = 100
	m.status.SpeedBytesPerSec = 0
	m.status.ETASeconds = 0
	m.status.ErrorMessage = ""
	m.status.Release = &LatestReleaseInfo{
		Version:       inferredVersion,
		Channel:       m.cfg.Channel,
		ReleaseNotes:  "离线 / 本地安装包已通过 Windows PE 文件头与 SHA-256 完整性计算，可直接一键原地升级。",
		PublishedAt:   st.ModTime().UTC().Format(time.RFC3339),
		FileName:      baseName,
		FileSizeBytes: st.Size(),
		SHA256:        shaHex,
		DownloadMode:  "local_file",
		Source:        "local_file",
	}
	m.syncStatusConfigFieldsLocked()
	return m.cloneStatusLocked(), nil
}

// MarkInstalling transitions a verified ready_to_install package into installing state before shell handoff.
func (m *Manager) MarkInstalling() (UpdateStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State != StateReadyToInstall && m.status.State != StateInstalling {
		return m.cloneStatusLocked(), ErrNotReadyToInstall
	}
	if strings.TrimSpace(m.status.LocalFilePath) == "" {
		return m.cloneStatusLocked(), ErrNotReadyToInstall
	}
	if st, err := os.Stat(m.status.LocalFilePath); err != nil || !st.Mode().IsRegular() {
		m.status.State = StateError
		m.status.ErrorMessage = "已下载的安装包文件已被移动或删除，请重新下载"
		m.syncStatusConfigFieldsLocked()
		return m.cloneStatusLocked(), errors.New(m.status.ErrorMessage)
	}
	m.status.State = StateInstalling
	m.status.ErrorMessage = ""
	m.syncStatusConfigFieldsLocked()
	return m.cloneStatusLocked(), nil
}

func (m *Manager) runDownloadWorker(
	ctx context.Context,
	seq uint64,
	mirror string,
	targetURL string,
	authHeader string,
	expectedSha string,
	expectedSize int64,
	expectedVersion string,
	partPath string,
	finalPath string,
) {
	fail := func(msg string) {
		_ = os.Remove(partPath)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.activeDownloadSeq != seq {
			return
		}
		m.activeCancel = nil
		m.activePartPath = ""
		m.status.State = StateError
		m.status.SpeedBytesPerSec = 0
		m.status.ETASeconds = 0
		m.status.LocalFilePath = ""
		m.status.VerifiedSHA256 = ""
		m.status.ErrorMessage = msg
		m.syncStatusConfigFieldsLocked()
	}

	if err := os.MkdirAll(m.downloadsDir, 0o755); err != nil {
		fail("无法创建更新下载目录: " + err.Error())
		return
	}
	_ = os.Remove(partPath)

	client := m.buildHTTPClient(0)
	outFile, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fail("创建本地临时安装包文件失败: " + err.Error())
		return
	}

	var (
		headerSha  string
		totalBytes int64
		downloaded int64
	)
	buf := make([]byte, 256*1024)
	startedAt := time.Now()
	lastUpdate := startedAt

	updateProgress := func(force bool) {
		now := time.Now()
		if !force && now.Sub(lastUpdate) < 150*time.Millisecond {
			return
		}
		lastUpdate = now
		elapsed := now.Sub(startedAt).Seconds()
		var speed float64
		if elapsed > 0.05 {
			speed = float64(downloaded) / elapsed
		}
		var pct float64
		var eta int64
		if totalBytes > 0 {
			pct = math.Min(100, math.Round((float64(downloaded)*10000.0)/float64(totalBytes))/100.0)
			if speed > 1 && totalBytes > downloaded {
				eta = int64(math.Ceil(float64(totalBytes-downloaded) / speed))
			}
		}

		m.mu.Lock()
		if m.activeDownloadSeq == seq {
			m.status.DownloadedBytes = downloaded
			if totalBytes > 0 {
				m.status.TotalBytes = totalBytes
			}
			m.status.Percent = pct
			m.status.SpeedBytesPerSec = math.Round(speed)
			m.status.ETASeconds = eta
		}
		m.mu.Unlock()
	}

	abortCanceled := func() {
		_ = outFile.Close()
		_ = os.Remove(partPath)
	}

	// v6.9.5: 网络抖动时自动断点续传重试（最多 maxDownloadAttempts 次），避免 190MB 安装包中途断开即整体失败。
	var lastErr string
	completed := false
	if mirror != "" {
		totalBytes = expectedSize
		completed = tryMirror(ctx, client, mirror, expectedSize, expectedSha, func(part []byte) error {
			n, e := outFile.Write(part)
			downloaded += int64(n)
			updateProgress(false)
			return e
		})
		if !completed && downloaded > 0 {
			if _, err := outFile.Seek(0, io.SeekStart); err != nil || outFile.Truncate(0) != nil {
				outFile.Close()
				fail("无法重置下载")
				return
			}
			downloaded = 0
			startedAt = time.Now()
			updateProgress(true)
		}
	}
	for attempt := 1; attempt <= maxDownloadAttempts && !completed; attempt++ {
		if ctx.Err() != nil {
			abortCanceled()
			return
		}
		if attempt > 1 {
			select {
			case <-ctx.Done():
				abortCanceled()
				return
			case <-time.After(downloadRetryDelay(attempt)):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			_ = outFile.Close()
			fail("构造下载请求失败: " + err.Error())
			return
		}
		req.Header.Set("User-Agent", "HuahuaToolbox-Updater/"+m.currentVersion)
		if tok := strings.TrimSpace(authHeader); tok != "" {
			req.Header.Set("Authorization", tok)
		}
		if downloaded > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", downloaded))
		}

		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				abortCanceled()
				return
			}
			lastErr = "连接更新服务器下载失败: " + err.Error()
			continue
		}

		switch {
		case resp.Header.Get("X-Huahua-Release-Version") != "" && expectedVersion != "latest" && resp.Header.Get("X-Huahua-Release-Version") != expectedVersion:
			resp.Body.Close()
			_ = outFile.Close()
			fail("下载版本与更新清单不一致")
			return
		case resp.StatusCode == http.StatusUnauthorized:
			resp.Body.Close()
			_ = outFile.Close()
			fail("更新服务器要求登录统一账号后方可下载，请先登录账号再重试")
			return
		case resp.StatusCode == http.StatusForbidden:
			resp.Body.Close()
			_ = outFile.Close()
			fail("下载被服务器安全策略拦截，请检查账号状态或稍后重试")
			return
		case resp.StatusCode == http.StatusPartialContent && downloaded > 0:
			// 服务器支持断点续传：在已下载字节后继续追加。
		case resp.StatusCode == http.StatusOK:
			if downloaded > 0 {
				// 服务器不支持 Range：从头重新下载。
				if _, err := outFile.Seek(0, io.SeekStart); err != nil {
					resp.Body.Close()
					_ = outFile.Close()
					fail("重置本地临时安装包失败: " + err.Error())
					return
				}
				if err := outFile.Truncate(0); err != nil {
					resp.Body.Close()
					_ = outFile.Close()
					fail("重置本地临时安装包失败: " + err.Error())
					return
				}
				downloaded = 0
			}
			if cl := resp.ContentLength; cl > 0 {
				totalBytes = cl
			}
			if hs := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-Huahua-SHA256"))); hs != "" {
				headerSha = hs
			}
		default:
			resp.Body.Close()
			lastErr = fmt.Sprintf("下载安装包失败，服务器返回 HTTP %d", resp.StatusCode)
			if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests {
				_ = outFile.Close()
				fail(lastErr)
				return
			}
			continue
		}
		if totalBytes <= 0 && expectedSize > 0 {
			totalBytes = expectedSize
		}

		streamErr := ""
		for {
			if ctx.Err() != nil {
				resp.Body.Close()
				abortCanceled()
				return
			}
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				if _, wErr := outFile.Write(buf[:n]); wErr != nil {
					resp.Body.Close()
					_ = outFile.Close()
					fail("写入本地安装包失败（请检查磁盘剩余空间）: " + wErr.Error())
					return
				}
				downloaded += int64(n)
				updateProgress(false)
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				if errors.Is(readErr, context.Canceled) || ctx.Err() != nil {
					resp.Body.Close()
					abortCanceled()
					return
				}
				streamErr = "下载传输中断: " + readErr.Error()
				break
			}
		}
		resp.Body.Close()
		if streamErr != "" {
			lastErr = streamErr
			continue
		}
		if totalBytes > 0 && downloaded < totalBytes {
			lastErr = fmt.Sprintf("下载传输中断：仅收到 %d / %d 字节", downloaded, totalBytes)
			continue
		}
		completed = true
	}
	if !completed {
		_ = outFile.Close()
		if lastErr == "" {
			lastErr = "下载安装包失败"
		}
		fail(fmt.Sprintf("%s（已自动重试 %d 次，可稍后再试，或在「检查更新」中选择本地安装包离线更新）", lastErr, maxDownloadAttempts))
		return
	}

	if err := outFile.Close(); err != nil {
		fail("保存临时安装包文件失败: " + err.Error())
		return
	}
	if totalBytes <= 0 {
		totalBytes = downloaded
	}
	updateProgress(true)

	// Transition to strict post-download verification stage.
	m.mu.Lock()
	if m.activeDownloadSeq != seq {
		m.mu.Unlock()
		_ = os.Remove(partPath)
		return
	}
	m.status.State = StateVerifying
	m.status.DownloadedBytes = downloaded
	m.status.TotalBytes = totalBytes
	m.status.Percent = 100
	m.status.SpeedBytesPerSec = 0
	m.status.ETASeconds = 0
	m.mu.Unlock()

	if expectedSize > 0 && downloaded != expectedSize {
		fail("安装包大小与更新清单不一致")
		return
	}
	actualSha, verifyErr := verifyPEAndHashFile(partPath)
	if verifyErr != nil {
		fail(verifyErr.Error())
		return
	}

	if expectedSha != "" && !strings.EqualFold(actualSha, expectedSha) {
		fail("安装包 SHA-256 校验失败，已自动删除防止损坏/篡改")
		return
	}
	if headerSha != "" && !strings.EqualFold(actualSha, headerSha) {
		fail("安装包 SHA-256 校验失败，已自动删除防止损坏/篡改")
		return
	}

	if err := replaceFileAtomically(partPath, finalPath); err != nil {
		fail("重命名正式安装包失败: " + err.Error())
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeDownloadSeq != seq {
		return
	}
	m.activeCancel = nil
	m.activePartPath = ""
	m.status.State = StateReadyToInstall
	m.status.DownloadedBytes = downloaded
	m.status.TotalBytes = downloaded
	m.status.Percent = 100
	m.status.SpeedBytesPerSec = 0
	m.status.ETASeconds = 0
	m.status.LocalFilePath = finalPath
	m.status.VerifiedSHA256 = actualSha
	m.status.ErrorMessage = ""
	if m.status.Release != nil {
		if m.status.Release.SHA256 == "" {
			m.status.Release.SHA256 = actualSha
		}
		if m.status.Release.FileSizeBytes <= 0 {
			m.status.Release.FileSizeBytes = downloaded
		}
	}
	m.syncStatusConfigFieldsLocked()
}

var errManifest = errors.New("发布清单不一致，请联系管理员核对安装包")

func (m *Manager) fetchRemoteRelease(ctx context.Context, baseURL, currentVersion, channel, authHeader string) (*LatestReleaseInfo, error) {
	client := m.buildHTTPClient(20 * time.Second)
	checkURL := fmt.Sprintf("%s/api/v1/site/updates/check?currentVersion=%s&channel=%s",
		baseURL, url.QueryEscape(currentVersion), url.QueryEscape(channel))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checkURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造检查更新请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "HuahuaToolbox-Updater/"+currentVersion)
	if tok := strings.TrimSpace(authHeader); tok != "" {
		req.Header.Set("Authorization", tok)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接更新服务器（%s）: %v", baseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusConflict {
		return nil, errManifest
	}
	if resp.StatusCode == http.StatusNotFound {
		// Backward-compatible fallback to /api/v1/site/public-info for older servers.
		return m.fetchRemoteReleaseFromPublicInfo(ctx, client, baseURL, currentVersion, authHeader)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("读取更新服务器响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新服务器返回异常状态 HTTP %d", resp.StatusCode)
	}

	var payload struct {
		OK                     bool   `json:"ok"`
		Authoritative          bool   `json:"authoritative"`
		CurrentVersion         string `json:"currentVersion"`
		HasUpdate              bool   `json:"hasUpdate"`
		LatestVersion          string `json:"latestVersion"`
		Mandatory              bool   `json:"mandatory"`
		Channel                string `json:"channel"`
		ReleaseNotes           string `json:"releaseNotes"`
		PublishedAt            string `json:"publishedAt"`
		FileName               string `json:"fileName"`
		FileSizeBytes          int64  `json:"fileSizeBytes"`
		SizeBytes              int64  `json:"sizeBytes"`
		SHA256                 string `json:"sha256"`
		DownloadMode           string `json:"downloadMode"`
		DownloadURL            string `json:"downloadUrl"`
		RequireLoginToDownload bool   `json:"requireLoginToDownload"`
		Error                  string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析更新检查响应 JSON 失败: %w", err)
	}
	if payload.Authoritative && (!payload.OK || strings.TrimSpace(payload.LatestVersion) == "") {
		return nil, errManifest
	}
	if !payload.OK || strings.TrimSpace(payload.LatestVersion) == "" {
		if strings.TrimSpace(payload.Error) != "" {
			return nil, errors.New(strings.TrimSpace(payload.Error))
		}
		return nil, errors.New("更新服务器未返回有效的最新版本信息")
	}

	resolvedDL, err := resolveAndValidateDownloadURL(baseURL, payload.DownloadURL, payload.Channel)
	if err != nil {
		return nil, err
	}
	sizeBytes := payload.FileSizeBytes
	if sizeBytes <= 0 {
		sizeBytes = payload.SizeBytes
	}
	relChannel := strings.TrimSpace(payload.Channel)
	if relChannel == "" {
		relChannel = channel
	}

	if payload.Authoritative {
		if payload.CurrentVersion != currentVersion || payload.HasUpdate != (siteadmin.CompareSemver(currentVersion, payload.LatestVersion) < 0) {
			return nil, errManifest
		}
		if payload.DownloadMode == "local_file" || payload.DownloadMode == "cdn_redirect" {
			u, e := url.Parse(resolvedDL)
			if e != nil || u.Query().Get("version") != payload.LatestVersion || u.Query().Get("sha256") != payload.SHA256 || u.Query().Get("channel") != relChannel {
				return nil, errManifest
			}
		}
		digest, e := hex.DecodeString(payload.SHA256)
		if e != nil || len(digest) != sha256.Size || sizeBytes <= 0 || relChannel != channel {
			return nil, errManifest
		}
	}
	return &LatestReleaseInfo{
		Authoritative:          payload.Authoritative,
		Version:                strings.TrimSpace(payload.LatestVersion),
		Channel:                relChannel,
		ReleaseNotes:           strings.TrimSpace(payload.ReleaseNotes),
		PublishedAt:            strings.TrimSpace(payload.PublishedAt),
		FileName:               defaultNonEmpty(payload.FileName, "HuahuaToolbox-Setup-x64.exe"),
		FileSizeBytes:          sizeBytes,
		SHA256:                 strings.ToLower(strings.TrimSpace(payload.SHA256)),
		DownloadMode:           defaultNonEmpty(payload.DownloadMode, "local_file"),
		DownloadURL:            resolvedDL,
		RequireLoginToDownload: payload.RequireLoginToDownload,
		Mandatory:              payload.Mandatory,
		Source:                 "remote",
	}, nil
}

func (m *Manager) fetchRemoteReleaseFromPublicInfo(ctx context.Context, client *http.Client, baseURL, currentVersion, authHeader string) (*LatestReleaseInfo, error) {
	pubURL := baseURL + "/api/v1/site/public-info"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pubURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造公开站点信息请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "HuahuaToolbox-Updater/"+currentVersion)
	if tok := strings.TrimSpace(authHeader); tok != "" {
		req.Header.Set("Authorization", tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接更新服务器回退接口失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新服务器接口不可用（HTTP %d）", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("读取公开站点信息失败: %w", err)
	}

	var wrap struct {
		OK   bool `json:"ok"`
		Site struct {
			LatestRelease *struct {
				Version                string `json:"version"`
				Channel                string `json:"channel"`
				FileName               string `json:"fileName"`
				SHA256                 string `json:"sha256"`
				SizeBytes              int64  `json:"sizeBytes"`
				ReleaseNotes           string `json:"releaseNotes"`
				DownloadMode           string `json:"downloadMode"`
				DownloadEndpoint       string `json:"downloadEndpoint"`
				RequireLoginToDownload bool   `json:"requireLoginToDownload"`
				PublishedAt            string `json:"publishedAt"`
			} `json:"latestRelease"`
		} `json:"site"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, fmt.Errorf("解析公开站点信息 JSON 失败: %w", err)
	}
	if wrap.Site.LatestRelease == nil || strings.TrimSpace(wrap.Site.LatestRelease.Version) == "" {
		return nil, errors.New("更新服务器尚未发布任何可用软件版本")
	}
	lr := wrap.Site.LatestRelease
	dlEndpoint := strings.TrimSpace(lr.DownloadEndpoint)
	if dlEndpoint == "" {
		dlEndpoint = "/api/v1/site/download/latest"
	}
	resolvedDL, err := resolveAndValidateDownloadURL(baseURL, dlEndpoint, lr.Channel)
	if err != nil {
		return nil, err
	}
	return &LatestReleaseInfo{
		Version:                strings.TrimSpace(lr.Version),
		Channel:                defaultNonEmpty(lr.Channel, ChannelStable),
		ReleaseNotes:           strings.TrimSpace(lr.ReleaseNotes),
		PublishedAt:            strings.TrimSpace(lr.PublishedAt),
		FileName:               defaultNonEmpty(lr.FileName, "HuahuaToolbox-Setup-x64.exe"),
		FileSizeBytes:          lr.SizeBytes,
		SHA256:                 strings.ToLower(strings.TrimSpace(lr.SHA256)),
		DownloadMode:           defaultNonEmpty(lr.DownloadMode, "local_file"),
		DownloadURL:            resolvedDL,
		RequireLoginToDownload: lr.RequireLoginToDownload,
		Source:                 "remote",
	}, nil
}

func (m *Manager) fetchGitHubLatestRelease(ctx context.Context, currentVersion, channel string) (*LatestReleaseInfo, error) {
	apiURL := strings.TrimSpace(os.Getenv("HUAHUA_GITHUB_RELEASE_API_URL"))
	if apiURL == "" {
		apiURL = defaultGitHubLatestReleaseAPI
	}
	client := m.buildHTTPClient(12 * time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "HuahuaToolbox-Updater/"+currentVersion)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 GitHub Releases 更新源: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub Releases 更新源返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var gh struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		Body        string `json:"body"`
		Prerelease  bool   `json:"prerelease"`
		Draft       bool   `json:"draft"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			Size               int64  `json:"size"`
			Digest             string `json:"digest"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &gh); err != nil {
		return nil, err
	}
	if gh.Draft {
		return nil, errors.New("GitHub Release 为草稿状态")
	}
	ver := strings.TrimSpace(gh.TagName)
	ver = strings.TrimPrefix(strings.TrimPrefix(ver, "v"), "V")
	if ver == "" {
		return nil, errors.New("GitHub Release 缺少有效版本号")
	}

	var (
		chosenName   string
		chosenURL    string
		chosenSize   int64
		chosenSHA256 string
	)
	for _, a := range gh.Assets {
		lowerName := strings.ToLower(strings.TrimSpace(a.Name))
		if !strings.HasSuffix(lowerName, ".exe") {
			continue
		}
		isPreferredSetup := strings.Contains(lowerName, "huahuatoolbox-setup")
		if chosenURL == "" || isPreferredSetup {
			chosenName = strings.TrimSpace(a.Name)
			chosenURL = strings.TrimSpace(a.BrowserDownloadURL)
			chosenSize = a.Size
			rawDigest := strings.ToLower(strings.TrimSpace(a.Digest))
			if strings.HasPrefix(rawDigest, "sha256:") && len(rawDigest) == 7+64 {
				chosenSHA256 = rawDigest[7:]
			}
			if isPreferredSetup {
				break
			}
		}
	}
	if chosenURL == "" {
		return nil, errors.New("GitHub Release 未包含可用的 Windows 安装包 (.exe)")
	}
	if _, err := validateHTTPURL(chosenURL); err != nil {
		return nil, err
	}
	if chosenSHA256 == "" && strings.TrimSpace(gh.Body) != "" {
		for _, line := range strings.Split(gh.Body, "\n") {
			lowerLine := strings.ToLower(line)
			if strings.Contains(lowerLine, "huahuatoolbox-setup") || strings.Contains(lowerLine, "sha256") || strings.Contains(lowerLine, "sha-256") {
				if match := sha256InBodyRe.FindStringSubmatch(line); len(match) >= 2 {
					chosenSHA256 = strings.ToLower(match[1])
					break
				}
			}
		}
	}

	relChan := channel
	if gh.Prerelease {
		relChan = ChannelBeta
	} else if relChan == "" {
		relChan = ChannelStable
	}

	return &LatestReleaseInfo{
		Version:                ver,
		Channel:                relChan,
		ReleaseNotes:           strings.TrimSpace(gh.Body),
		PublishedAt:            strings.TrimSpace(gh.PublishedAt),
		FileName:               defaultNonEmpty(chosenName, "HuahuaToolbox-Setup-x64.exe"),
		FileSizeBytes:          chosenSize,
		SHA256:                 chosenSHA256,
		DownloadMode:           "cdn_redirect",
		DownloadURL:            chosenURL,
		RequireLoginToDownload: false,
		Mandatory:              false,
		Source:                 "github_release",
	}, nil
}

func (m *Manager) buildHTTPClient(timeout time.Duration) *http.Client {
	base := m.httpClient
	if base == nil {
		return &http.Client{
			Timeout: timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("重定向次数过多")
				}
				if _, err := validateHTTPURL(req.URL.String()); err != nil {
					return fmt.Errorf("%w: 重定向目标协议不安全", ErrInvalidURL)
				}
				return nil
			},
		}
	}
	cp := *base
	cp.Timeout = timeout
	prevCheck := base.CheckRedirect
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if _, err := validateHTTPURL(req.URL.String()); err != nil {
			return fmt.Errorf("%w: 重定向目标协议不安全", ErrInvalidURL)
		}
		if prevCheck != nil {
			return prevCheck(req, via)
		}
		if len(via) >= 10 {
			return errors.New("重定向次数过多")
		}
		return nil
	}
	return &cp
}

func (m *Manager) resolveServerURLLocked(explicit string) string {
	candidates := []string{
		explicit,
		m.cfg.ServerURL,
		os.Getenv("HUAHUA_UPDATE_SERVER_URL"),
	}
	if m.mode == "server" && m.publicURL != "" {
		candidates = append(candidates, m.publicURL)
	}
	if m.defaultServerURL != "" {
		candidates = append(candidates, m.defaultServerURL)
	}
	for _, raw := range candidates {
		norm := normalizeBaseURL(raw)
		if norm != "" {
			return norm
		}
	}
	return ""
}

func (m *Manager) syncStatusConfigFieldsLocked() {
	m.status.CurrentVersion = m.currentVersion
	m.status.Mode = m.mode
	m.status.ServerURL = m.cfg.ServerURL
	m.status.EffectiveServerURL = m.resolveServerURLLocked("")
	m.status.Channel = defaultNonEmpty(m.cfg.Channel, ChannelStable)
	m.status.AutoCheckOnStartup = m.cfg.AutoCheckOnStartup
	m.status.IgnoredVersion = m.cfg.IgnoredVersion
}

func (m *Manager) cloneStatusLocked() UpdateStatus {
	cp := m.status
	if m.status.Release != nil {
		relCopy := *m.status.Release
		cp.Release = &relCopy
	}
	return cp
}

func (m *Manager) loadConfigLocked() error {
	raw, err := os.ReadFile(m.configPath)
	if err != nil {
		return err
	}
	var loaded struct {
		ServerURL          string `json:"serverUrl"`
		Channel            string `json:"channel"`
		AutoCheckOnStartup *bool  `json:"autoCheckOnStartup"`
		IgnoredVersion     string `json:"ignoredVersion"`
	}
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if norm := normalizeBaseURL(loaded.ServerURL); norm != "" {
		m.cfg.ServerURL = norm
	} else if strings.TrimSpace(loaded.ServerURL) == "" {
		m.cfg.ServerURL = ""
	}
	if ch := strings.ToLower(strings.TrimSpace(loaded.Channel)); ch == ChannelStable || ch == ChannelBeta {
		m.cfg.Channel = ch
	} else {
		m.cfg.Channel = ChannelStable
	}
	if loaded.AutoCheckOnStartup != nil {
		m.cfg.AutoCheckOnStartup = *loaded.AutoCheckOnStartup
	}
	m.cfg.IgnoredVersion = strings.TrimSpace(loaded.IgnoredVersion)
	return nil
}

func (m *Manager) saveConfigLocked(cfg Config) error {
	if err := os.MkdirAll(m.updaterDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.configPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := replaceFileAtomically(tmp, m.configPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func verifyPEAndHashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("%w: 无法读取安装包文件", ErrInvalidPackage)
	}
	defer f.Close()

	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return "", fmt.Errorf("%w: 安装包文件过小或为空", ErrInvalidPackage)
	}
	if magic[0] != 'M' || magic[1] != 'Z' {
		return "", fmt.Errorf("%w: 文件头不是有效的 Windows PE 安装程序（缺少 MZ 魔数）", ErrInvalidPackage)
	}

	h := sha256.New()
	_, _ = h.Write(magic[:])
	buf := make([]byte, 256*1024)
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return "", fmt.Errorf("计算安装包 SHA-256 失败: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", ErrInvalidURL
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return "", ErrInvalidURL
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", ErrInvalidURL
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", ErrInvalidURL
	}
	return u.String(), nil
}

func normalizeBaseURL(raw string) string {
	valid, err := validateHTTPURL(raw)
	if err != nil {
		return ""
	}
	return strings.TrimRight(valid, "/")
}

func resolveAndValidateDownloadURL(baseURL, rawDownloadURL, channel string) (string, error) {
	dl := strings.TrimSpace(rawDownloadURL)
	if dl == "" {
		dl = fmt.Sprintf("/api/v1/site/download/latest?channel=%s&surface=desktop_app", url.QueryEscape(defaultNonEmpty(channel, ChannelStable)))
	}
	if strings.HasPrefix(dl, "/") {
		dl = strings.TrimRight(baseURL, "/") + dl
	} else if !strings.Contains(dl, "://") {
		baseParsed, err := url.Parse(strings.TrimRight(baseURL, "/") + "/")
		if err != nil {
			return "", ErrInvalidURL
		}
		ref, err := url.Parse(dl)
		if err != nil {
			return "", ErrInvalidURL
		}
		dl = baseParsed.ResolveReference(ref).String()
	}
	return validateHTTPURL(dl)
}

func sanitizeVersionToken(version string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(version) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	for strings.Contains(out, "..") {
		out = strings.ReplaceAll(out, "..", ".")
	}
	return strings.Trim(out, "._-")
}

func inferVersionFromFileName(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if m := versionInFilenameRe.FindStringSubmatch(base); len(m) >= 2 {
		return m[1]
	}
	return "本地安装包"
}

func isVersionIgnored(ignoredVersion, latestVersion string) bool {
	ig := strings.TrimSpace(ignoredVersion)
	lt := strings.TrimSpace(latestVersion)
	if ig == "" || lt == "" {
		return false
	}
	return siteadmin.CompareSemver(ig, lt) == 0
}

func replaceFileAtomically(srcPath, dstPath string) error {
	if err := os.Rename(srcPath, dstPath); err == nil {
		return nil
	}
	_ = os.Remove(dstPath)
	return os.Rename(srcPath, dstPath)
}

func defaultNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}
