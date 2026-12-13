package runtimehub

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// StartDownloadAndInstall starts an asynchronous download, SHA-256 verification, and safe extraction task.
func (m *Manager) StartDownloadAndInstall(component, mirrorURL string) (*DownloadTask, error) {
	return m.StartDownloadAndInstallWithOpts(DownloadRequest{
		Component: component,
		MirrorURL: mirrorURL,
	})
}

// StartDownloadAndInstallWithOpts validates the request, registers an async background task,
// and streams the runtime package into the unified runtimeRoot.
func (m *Manager) StartDownloadAndInstallWithOpts(req DownloadRequest) (*DownloadTask, error) {
	comp, ok := normalizeComponent(req.Component)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrInvalidComponent, req.Component)
	}

	m.mu.RLock()
	mirror := strings.TrimSpace(req.MirrorURL)
	if mirror == "" {
		mirror = m.mirrorFor(comp)
	}
	root := m.runtimeRoot
	m.mu.RUnlock()

	if err := validateDownloadURL(mirror); err != nil {
		return nil, err
	}

	expSHA := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256))
	if mirror == packBase+comp+".json" {
		if pinned := officialPackSHA[comp]; pinned != "" {
			if expSHA != "" && expSHA != pinned {
				return nil, ErrSHA256Mismatch
			}
			expSHA = pinned
		}
	}
	if expSHA != "" {
		if len(expSHA) != 64 {
			return nil, fmt.Errorf("%w: expectedSha256 必须是 64 位十六进制字符串", ErrValidationFailed)
		}
		if _, err := hex.DecodeString(expSHA); err != nil {
			return nil, fmt.Errorf("%w: expectedSha256 格式非法", ErrValidationFailed)
		}
	}

	targetDir := managedDirForComponent(root, comp)
	now := time.Now()
	taskID := "rt_" + randHex(8)
	ctx, cancel := context.WithCancel(context.Background())

	task := &DownloadTask{
		TaskID:         taskID,
		Component:      comp,
		MirrorURL:      mirror,
		ExpectedSHA256: expSHA,
		TargetDir:      targetDir,
		Stage:          StageDownloading,
		StartedAt:      now,
		UpdatedAt:      now,
	}

	m.mu.Lock()
	if existingID, busy := m.activeCompTasks[comp]; busy && existingID != "" {
		cancel()
		m.mu.Unlock()
		return nil, fmt.Errorf("%w（当前任务 %s）", ErrDownloadInProgress, existingID)
	}
	m.activeCompTasks[comp] = taskID
	m.tasks[taskID] = &taskRuntime{
		task:   task,
		cancel: cancel,
	}
	if st := m.components[comp]; st != nil {
		st.Status = StatusDownloading
		st.ActiveTaskID = taskID
		st.Message = "正在后台下载运行库安装包..."
	}
	cp := cloneDownloadTask(task)
	m.mu.Unlock()

	go m.runDownloadTask(ctx, taskID, comp, root, targetDir, mirror, expSHA)
	return cp, nil
}

// GetTask returns a point-in-time snapshot of a download task.
func (m *Manager) GetTask(taskID string) (*DownloadTask, error) {
	id := strings.TrimSpace(taskID)
	m.mu.RLock()
	defer m.mu.RUnlock()
	tr, ok := m.tasks[id]
	if !ok || tr == nil || tr.task == nil {
		return nil, ErrTaskNotFound
	}
	return cloneDownloadTask(tr.task), nil
}

// ListTasks returns all recorded download tasks ordered by newest first.
func (m *Manager) ListTasks() []*DownloadTask {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*DownloadTask, 0, len(m.tasks))
	for _, tr := range m.tasks {
		if tr != nil && tr.task != nil {
			out = append(out, cloneDownloadTask(tr.task))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt.After(out[j].StartedAt)
	})
	return out
}

// CancelTask cancels a running download/extract task.
func (m *Manager) CancelTask(taskID string) (*DownloadTask, error) {
	id := strings.TrimSpace(taskID)
	m.mu.Lock()
	tr, ok := m.tasks[id]
	if !ok || tr == nil || tr.task == nil {
		m.mu.Unlock()
		return nil, ErrTaskNotFound
	}
	stage := tr.task.Stage
	if stage == StageReady || stage == StageFailed || stage == StageCancelled {
		cp := cloneDownloadTask(tr.task)
		m.mu.Unlock()
		return cp, nil
	}
	cancelFn := tr.cancel
	comp := tr.task.Component
	now := time.Now()
	tr.task.Stage = StageCancelled
	tr.task.ErrorMessage = "任务已被用户取消"
	tr.task.UpdatedAt = now
	tr.task.CompletedAt = &now
	if m.activeCompTasks[comp] == id {
		delete(m.activeCompTasks, comp)
	}
	cp := cloneDownloadTask(tr.task)
	m.mu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	return cp, nil
}

func (m *Manager) runDownloadTask(ctx context.Context, taskID, comp, root, targetDir, mirrorURL, expectedSHA string) {
	downloadsDir := filepath.Join(root, ".downloads")
	stagingDir := filepath.Join(root, ".staging", taskID)
	partFile := filepath.Join(downloadsDir, taskID+".zip.part")
	if isPackManifestURL(mirrorURL) {
		partFile = filepath.Join(downloadsDir, comp+".zip.part")
	}

	defer func() {
		if !isPackManifestURL(mirrorURL) {
			_ = os.Remove(partFile)
		}
		_ = os.RemoveAll(stagingDir)
		m.mu.Lock()
		if m.activeCompTasks[comp] == taskID {
			delete(m.activeCompTasks, comp)
		}
		m.mu.Unlock()
		m.ScanAndDetect()
	}()

	failTask := func(err error) {
		now := time.Now()
		m.mu.Lock()
		if m.activeCompTasks[comp] == taskID {
			delete(m.activeCompTasks, comp)
		}
		if tr := m.tasks[taskID]; tr != nil && tr.task != nil {
			if tr.task.Stage == StageCancelled || errors.Is(ctx.Err(), context.Canceled) {
				tr.task.Stage = StageCancelled
				if tr.task.ErrorMessage == "" {
					tr.task.ErrorMessage = "任务已被用户取消"
				}
			} else {
				tr.task.Stage = StageFailed
				tr.task.ErrorMessage = err.Error()
			}
			tr.task.UpdatedAt = now
			tr.task.CompletedAt = &now
		}
		m.mu.Unlock()
	}

	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		failTask(fmt.Errorf("无法创建下载缓存目录 %s: %w", downloadsDir, err))
		return
	}

	// Stage 1: Streaming HTTP download with live progress + inline SHA-256 hashing.
	var actualSHA string
	var err error
	if isPackManifestURL(mirrorURL) {
		actualSHA, err = m.downloadManifestPack(ctx, taskID, mirrorURL, partFile)
	} else {
		actualSHA, err = m.streamDownloadToFile(ctx, taskID, mirrorURL, partFile)
	}
	if err != nil {
		failTask(err)
		return
	}

	// Stage 2: SHA-256 verification.
	m.updateTask(taskID, func(t *DownloadTask) {
		t.Stage = StageVerifyingSHA256
		t.ActualSHA256 = actualSHA
	})
	if err := ctx.Err(); err != nil {
		failTask(err)
		return
	}
	if expectedSHA != "" && !strings.EqualFold(actualSHA, expectedSHA) {
		failTask(fmt.Errorf("%w：期望 %s，实际 %s", ErrSHA256Mismatch, expectedSHA, actualSHA))
		return
	}

	// Stage 3: Anti-ZipSlip safe extraction into isolated staging directory.
	m.updateTask(taskID, func(t *DownloadTask) {
		t.Stage = StageExtracting
	})
	if err := ctx.Err(); err != nil {
		failTask(err)
		return
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		failTask(fmt.Errorf("无法创建临时解压目录: %w", err))
		return
	}
	extractLimit := m.maxExtractBytes
	if comp == ComponentTTS || comp == ComponentTTS1 || comp == ComponentTTS2 {
		if extractLimit < DefaultTTSMaxExtractBytes {
			extractLimit = DefaultTTSMaxExtractBytes
		}
	}
	if err := extractZipSafely(ctx, partFile, stagingDir, extractLimit); err != nil {
		failTask(err)
		return
	}

	if isPackManifestURL(mirrorURL) {
		_ = os.Remove(partFile)
	}
	if strings.HasPrefix(mirrorURL, packBase) {
		if err := checkPackFiles(stagingDir, comp); err != nil {
			failTask(err)
			return
		}
	}
	// Stage 4: Component verification & atomic promotion into unified runtimeRoot.
	if err := m.installFromStaging(comp, root, stagingDir, targetDir); err != nil {
		failTask(err)
		return
	}

	// Clear stale manual link for this component and refresh runtime status BEFORE marking stage="ready"
	// so callers observing StageReady immediately get hot-updated ResolveFFmpegPath / ResolveTTSRuntime.
	m.mu.Lock()
	delete(m.linkedPaths, comp)
	if comp == ComponentLibVLC || comp == ComponentLxMusic || comp == ComponentHuahuaEdit {
		m.linkedPaths[comp] = linkedRecord{Path: targetDir, LinkedAt: time.Now()}
	}
	saveErr := m.saveConfigLocked()
	if m.activeCompTasks[comp] == taskID {
		delete(m.activeCompTasks, comp)
	}
	m.mu.Unlock()

	if saveErr != nil {
		failTask(saveErr)
		return
	}
	m.ScanAndDetect()

	m.mu.Lock()
	now := time.Now()
	if tr := m.tasks[taskID]; tr != nil && tr.task != nil {
		tr.task.Stage = StageReady
		tr.task.Percent = 100
		tr.task.ErrorMessage = ""
		tr.task.UpdatedAt = now
		tr.task.CompletedAt = &now
	}
	m.mu.Unlock()
}

func (m *Manager) streamDownloadToFile(ctx context.Context, taskID, mirrorURL, destPath string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mirrorURL, nil)
	if err != nil {
		return "", fmt.Errorf("构造下载请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "HuahuaToolbox/6.0 RuntimeHub")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载连接失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("镜像源返回 HTTP %d（%s）", resp.StatusCode, resp.Status)
	}

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("创建临时下载文件失败: %w", err)
	}
	defer out.Close()

	total := resp.ContentLength
	m.updateTask(taskID, func(t *DownloadTask) {
		t.TotalBytes = total
		t.Stage = StageDownloading
	})

	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var downloaded int64
	startTime := time.Now()
	lastReport := startTime

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, wErr := out.Write(chunk); wErr != nil {
				return "", fmt.Errorf("写入下载文件失败: %w", wErr)
			}
			_, _ = hasher.Write(chunk)
			downloaded += int64(n)

			now := time.Now()
			if now.Sub(lastReport) >= 50*time.Millisecond || rErr == io.EOF {
				elapsed := now.Sub(startTime).Seconds()
				speed := 0.0
				if elapsed > 0 {
					speed = float64(downloaded) / elapsed
				}
				pct := 0.0
				if total > 0 {
					pct = math.Min(99.0, math.Round((float64(downloaded)/float64(total))*1000)/10)
				}
				m.updateTask(taskID, func(t *DownloadTask) {
					t.DownloadedBytes = downloaded
					t.TotalBytes = total
					t.Percent = pct
					t.SpeedBytesPerSec = math.Round(speed)
				})
				lastReport = now
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return "", fmt.Errorf("读取下载流失败: %w", rErr)
		}
	}

	if err := out.Sync(); err != nil {
		return "", fmt.Errorf("落盘刷新下载文件失败: %w", err)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// extractZipSafely extracts zipPath into destDir with strict ZipSlip, symlink, and zip-bomb defenses.
func extractZipSafely(ctx context.Context, zipPath, destDir string, maxTotalBytes int64) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("压缩包格式无效或损坏（仅支持标准 .zip）: %w", err)
	}
	defer zr.Close()

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if maxTotalBytes <= 0 {
		maxTotalBytes = DefaultMaxExtractBytes
	}

	// Pre-validate every entry path before writing anything to disk.
	type validatedEntry struct {
		file     *zip.File
		destPath string
	}
	entries := make([]validatedEntry, 0, len(zr.File))
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: 禁止解压符号链接条目 %q", ErrZipSlipDetected, f.Name)
		}
		destPath, err := safeJoinZipPath(absDest, f.Name)
		if err != nil {
			return err
		}
		entries = append(entries, validatedEntry{file: f, destPath: destPath})
	}

	var totalWritten int64
	for _, item := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		f := item.file
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(item.destPath, 0o755); err != nil {
				return fmt.Errorf("创建解压子目录失败: %w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(item.destPath), 0o755); err != nil {
			return fmt.Errorf("创建解压父目录失败: %w", err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("读取压缩条目 %q 失败: %w", f.Name, err)
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		outFile, err := os.OpenFile(item.destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("写出解压文件 %q 失败: %w", f.Name, err)
		}
		remaining := maxTotalBytes - totalWritten
		if remaining < 0 {
			remaining = 0
		}
		written, copyErr := io.Copy(outFile, io.LimitReader(rc, remaining+1))
		closeOutErr := outFile.Close()
		_ = rc.Close()

		if copyErr != nil {
			return fmt.Errorf("解压条目 %q 失败: %w", f.Name, copyErr)
		}
		if closeOutErr != nil {
			return fmt.Errorf("关闭解压文件 %q 失败: %w", f.Name, closeOutErr)
		}
		totalWritten += written
		if totalWritten > maxTotalBytes {
			return fmt.Errorf("压缩包解压总大小超出安全上限（%d 字节），已中止解压", maxTotalBytes)
		}
	}
	return nil
}

// safeJoinZipPath strictly prevents ZipSlip path traversal across both Unix and Windows separators.
func safeJoinZipPath(absDestDir, rawEntryName string) (string, error) {
	if strings.TrimSpace(rawEntryName) == "" || strings.ContainsRune(rawEntryName, 0) {
		return "", fmt.Errorf("%w: 空文件名或非法控制字符", ErrZipSlipDetected)
	}
	// Reject leading slashes, Windows drive letters (e.g. "C:\..." or "C:foo"), and UNC prefixes.
	if strings.HasPrefix(rawEntryName, "/") || strings.HasPrefix(rawEntryName, `\`) || strings.Contains(rawEntryName, ":") {
		return "", fmt.Errorf("%w: 绝对路径或盘符路径 %q", ErrZipSlipDetected, rawEntryName)
	}
	// Split across BOTH '/' and '\' so Windows-style "..\evil.txt" is caught on every OS.
	normalized := strings.ReplaceAll(rawEntryName, `\`, "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: 检测到上级目录穿越条目 %q", ErrZipSlipDetected, rawEntryName)
		}
	}
	cleanRel := filepath.Clean(filepath.FromSlash(normalized))
	if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("%w: 非法相对路径 %q", ErrZipSlipDetected, rawEntryName)
	}
	target := filepath.Join(absDestDir, cleanRel)
	rel, err := filepath.Rel(absDestDir, target)
	if err != nil {
		return "", fmt.Errorf("%w: 路径校验异常 %q", ErrZipSlipDetected, rawEntryName)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("%w: 解压路径逃逸目标目录 %q", ErrZipSlipDetected, rawEntryName)
	}
	return target, nil
}

func (m *Manager) installFromStaging(comp, root, stagingDir, targetDir string) error {
	switch comp {
	case ComponentFFmpeg:
		ext := exeExt()
		ffName := "ffmpeg" + ext
		fpName := "ffprobe" + ext
		var foundFF, foundFP string
		_ = filepath.WalkDir(stagingDir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			lower := strings.ToLower(d.Name())
			if lower == ffName && foundFF == "" {
				foundFF = p
			}
			if lower == fpName && foundFP == "" {
				foundFP = p
			}
			return nil
		})
		if foundFF == "" {
			return fmt.Errorf("%w: 解压包中未找到 %s 可执行文件", ErrValidationFailed, ffName)
		}
		if _, err := m.verifyFFmpegFn(foundFF); err != nil {
			return fmt.Errorf("%w: 新下载的 FFmpeg 自检失败 (%v)", ErrValidationFailed, err)
		}

		binDir := filepath.Join(root, "ffmpeg", "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			return fmt.Errorf("创建 FFmpeg 目标目录失败: %w", err)
		}
		if err := copyFileAtomic(foundFF, filepath.Join(binDir, ffName), 0o755); err != nil {
			return fmt.Errorf("安装 ffmpeg 失败: %w", err)
		}
		if foundFP != "" {
			if err := copyFileAtomic(foundFP, filepath.Join(binDir, fpName), 0o755); err != nil {
				return fmt.Errorf("安装 ffprobe 失败: %w", err)
			}
		}
		// Copy companion shared libraries (.dll / .so / .dylib) from ffmpeg's directory if present.
		srcBinDir := filepath.Dir(foundFF)
		if entries, err := os.ReadDir(srcBinDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				eExt := strings.ToLower(filepath.Ext(e.Name()))
				if eExt == ".dll" || eExt == ".so" || eExt == ".dylib" {
					_ = copyFileAtomic(filepath.Join(srcBinDir, e.Name()), filepath.Join(binDir, e.Name()), 0o755)
				}
			}
		}
		return nil

	case ComponentTTS, ComponentTTS1, ComponentTTS2:
		srcRoot := unwrapSingleTopDir(stagingDir)
		// Validate extracted TTS payload before replacing managed dir.
		valid := false
		if comp == ComponentTTS {
			_, ok1 := inspectTTSDirectory(ComponentTTS1, filepath.Join(srcRoot, "tts1"))
			_, ok2 := inspectTTSDirectory(ComponentTTS2, filepath.Join(srcRoot, "tts2"))
			_, okRoot := inspectTTSDirectory(ComponentTTS, srcRoot)
			valid = ok1 || ok2 || okRoot
		} else {
			_, valid = inspectTTSDirectory(comp, srcRoot)
		}
		if !valid {
			return fmt.Errorf("%w: 解压包中未找到有效的 TTS 入口脚本或模型文件", ErrValidationFailed)
		}

		// Ensure unified TTS subdirectories exist (models/ and voices/ preserved across updates).
		ttsRoot := filepath.Join(root, "tts")
		for _, d := range []string{ttsRoot, filepath.Join(ttsRoot, "models"), filepath.Join(ttsRoot, "voices"), targetDir} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return fmt.Errorf("创建 TTS 统一目录失败: %w", err)
			}
		}
		if comp == ComponentTTS1 || comp == ComponentTTS2 {
			if entries, e := os.ReadDir(targetDir); e == nil && len(entries) == 0 {
				if os.Remove(targetDir) == nil && os.Rename(srcRoot, targetDir) == nil {
					InvalidateDirSizeCache(targetDir)
					return nil
				}
			}
		}
		if err := copyDirRecursive(srcRoot, targetDir); err != nil {
			return fmt.Errorf("安装 TTS 运行库文件失败: %w", err)
		}
		InvalidateDirSizeCache(targetDir)
		return nil

	case ComponentYingce:
		srcRoot := unwrapSingleTopDir(stagingDir)
		insp, ok := inspectYingceDirectory(srcRoot)
		if !ok {
			return fmt.Errorf("%w: 解压包中未找到有效的影策个人版运行时（需要 runtime\\node\\node.exe 以及 runtime\\canvas-backend.exe 或 web\\dist\\index.html）", ErrValidationFailed)
		}
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return fmt.Errorf("创建影策目标目录失败: %w", err)
		}
		if err := copyDirRecursive(insp.dir, targetDir); err != nil {
			return fmt.Errorf("安装影策个人版文件失败: %w", err)
		}
		return nil

	case ComponentLxMusic:
		var foundExe string
		_ = filepath.WalkDir(stagingDir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.EqualFold(d.Name(), "lx-music-desktop.exe") && foundExe == "" {
				foundExe = p
			}
			return nil
		})
		if foundExe == "" {
			return fmt.Errorf("%w: 解压包中未找到 lx-music-desktop.exe", ErrValidationFailed)
		}
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return fmt.Errorf("创建洛雪音乐目标目录失败: %w", err)
		}
		if err := copyDirRecursive(filepath.Dir(foundExe), targetDir); err != nil {
			return fmt.Errorf("安装洛雪音乐文件失败: %w", err)
		}
		return nil

	case ComponentLibVLC:
		var foundDll string
		_ = filepath.WalkDir(stagingDir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.EqualFold(d.Name(), "libvlc.dll") && foundDll == "" {
				foundDll = p
			}
			return nil
		})
		if foundDll == "" {
			return fmt.Errorf("%w: 解压包中未找到 libvlc.dll", ErrValidationFailed)
		}
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return fmt.Errorf("创建 LibVLC 目标目录失败: %w", err)
		}
		if err := copyDirRecursive(filepath.Dir(foundDll), targetDir); err != nil {
			return fmt.Errorf("安装 LibVLC 文件失败: %w", err)
		}
		return nil

	case ComponentHuahuaEdit, ComponentPetPack, ComponentArcade, ComponentRoughcut:
		srcDir := unwrapSingleTopDir(stagingDir)
		if _, err := os.Stat(targetDir); os.IsNotExist(err) && os.Rename(srcDir, targetDir) == nil {
			return nil
		}
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return fmt.Errorf("创建组件目标目录失败: %w", err)
		}
		if err := copyDirRecursive(srcDir, targetDir); err != nil {
			return fmt.Errorf("安装组件文件失败: %w", err)
		}
		return nil

	default:
		return fmt.Errorf("%w: %s", ErrInvalidComponent, comp)
	}
}

func (m *Manager) updateTask(taskID string, mutate func(t *DownloadTask)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if tr := m.tasks[taskID]; tr != nil && tr.task != nil {
		mutate(tr.task)
		tr.task.UpdatedAt = time.Now()
	}
}

func validateDownloadURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fmt.Errorf("%w: 未配置下载地址，请填写国内镜像源或 AWS S3/CloudFront 下载链接", ErrInvalidURL)
	}
	if strings.ContainsAny(s, "\r\n\t ") {
		return fmt.Errorf("%w: 下载地址包含非法空白字符", ErrInvalidURL)
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%w: 下载地址格式无效", ErrInvalidURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: 仅允许 http:// 或 https:// 协议下载（已拦截 %s://）", ErrInvalidURL, scheme)
	}
	return nil
}

func managedDirForComponent(root, comp string) string {
	switch comp {
	case ComponentFFmpeg:
		return filepath.Join(root, "ffmpeg")
	case ComponentTTS:
		return filepath.Join(root, "tts")
	case ComponentTTS1:
		return filepath.Join(root, "tts", "tts1")
	case ComponentTTS2:
		return filepath.Join(root, "tts", "tts2")
	case ComponentYingce:
		return filepath.Join(root, "yingce")
	case ComponentLxMusic:
		return filepath.Join(root, "lx-music")
	case ComponentLibVLC:
		return filepath.Join(root, "libvlc", "win-x64")
	default:
		return filepath.Join(root, comp)
	}
}

func unwrapSingleTopDir(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		return dir
	}
	return filepath.Join(dir, entries[0].Name())
}

func copyFileAtomic(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + "." + randHex(4) + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		// On Windows, replacing an existing file can sometimes need explicit remove first.
		_ = os.Remove(dst)
		if rErr := os.Rename(tmp, dst); rErr != nil {
			_ = os.Remove(tmp)
			return rErr
		}
	}
	return nil
}

func copyDirRecursive(srcDir, dstDir string) error {
	return filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dstDir, 0o755)
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		return copyFileAtomic(p, target, perm)
	})
}
