package studio

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// Wave 2: Full-Format Review Media Streaming, Snapshots & Multi-Format Export
// ============================================================================

type ReviewLocalVideoItem struct {
	Name        string    `json:"name"`
	RelPath     string    `json:"relPath"`
	FullPath    string    `json:"fullPath"`
	Ext         string    `json:"ext"`
	SizeBytes   int64     `json:"sizeBytes"`
	NeedsTrans  bool      `json:"needsTranscode"`
	StreamURL   string    `json:"streamUrl"`
	RawStream   string    `json:"rawStreamUrl"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

var naturalDigitRe = regexp.MustCompile(`\d+`)

func naturalSortKey(s string) string {
	return naturalDigitRe.ReplaceAllStringFunc(strings.ToLower(s), func(tok string) string {
		if len(tok) >= 12 {
			return tok
		}
		return strings.Repeat("0", 12-len(tok)) + tok
	})
}

func isBrowserNativeVideoExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp4", ".m4v", ".webm":
		return true
	default:
		return false
	}
}

func isAllowedReviewVideoExt(ext string) (string, bool) {
	mime, ok := reviewVideoMIME[strings.ToLower(strings.TrimSpace(ext))]
	return mime, ok
}

// findFFmpegBinary locates ffmpeg or ffprobe across env, app tools, original Huahua install, and PATH.
func findFFmpegBinary(binaryBase string) string {
	exeName := binaryBase
	if !strings.HasSuffix(strings.ToLower(exeName), ".exe") && os.PathSeparator == '\\' {
		exeName += ".exe"
	}
	envKeys := []string{"HUAHUA_" + strings.ToUpper(binaryBase) + "_PATH"}
	if binaryBase == "ffmpeg" {
		envKeys = append(envKeys, "FFMPEG_PATH")
	} else {
		envKeys = append(envKeys, "FFPROBE_PATH")
	}
	for _, k := range envKeys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			if fi, err := os.Stat(v); err == nil && !fi.IsDir() {
				return v
			}
			cand := filepath.Join(v, exeName)
			if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
				return cand
			}
		}
	}

	localApp := os.Getenv("LOCALAPPDATA")
	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)
	candidates := []string{
		filepath.Join(exeDir, "tools", "ffmpeg", "bin", exeName),
		filepath.Join(exeDir, "runtime", "ffmpeg", "bin", exeName),
		filepath.Join(localApp, "HuahuaToolboxV6", "runtimes", "ffmpeg", "bin", exeName),
		filepath.Join(localApp, "花花的工具箱", "tools", "ffmpeg", "bin", exeName),
		filepath.Join(`D:\ffmpeg\bin`, exeName),
		filepath.Join(`C:\ffmpeg\bin`, exeName),
	}
	for _, c := range candidates {
		if strings.TrimSpace(c) == "" {
			continue
		}
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath(exeName); err == nil && p != "" {
		return p
	}
	if p, err := exec.LookPath(binaryBase); err == nil && p != "" {
		return p
	}
	return ""
}

// ScanLocalReviewFolder scans a local or SMB folder (depth <= 2) for all supported review video formats
// and returns naturally sorted episode entries. Restricted in server mode unless within sandbox/NAS mount.
func (s *Service) ScanLocalReviewFolder(actor Actor, rawFolder string) (string, []ReviewLocalVideoItem, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return "", nil, ErrStudioForbidden
	}
	trimmed := strings.TrimSpace(rawFolder)
	if trimmed == "" {
		return "", nil, fmt.Errorf("%w: 请先选择成片文件夹路径", ErrStudioBadInput)
	}

	var absFolder string
	if s.mode == "server" {
		// In server mode only allow user sandbox subfolders or admin-approved NAS mounts
		if resolved, err := s.sandbox.ResolveStrictChildPath(actor.UserID, trimmed, ""); err == nil {
			absFolder = resolved
		} else {
			return "", nil, fmt.Errorf("%w: 云端模式仅允许浏览所属沙箱或挂载白名单目录", ErrStudioForbidden)
		}
	} else {
		// Resolve dual-active SMB path automatically when applicable
		absFolder = s.ResolveDualActivePath(trimmed)
		if absFolder == "" {
			absFolder = filepath.Clean(trimmed)
		}
	}

	fi, err := os.Stat(absFolder)
	if err != nil {
		return "", nil, fmt.Errorf("%w: 目录不存在或无法访问 (%s)", ErrStudioNotFound, absFolder)
	}
	if !fi.IsDir() {
		// If user picked a single video file, scan its parent folder
		absFolder = filepath.Dir(absFolder)
	}

	type queueEntry struct {
		dir   string
		depth int
	}
	queue := []queueEntry{{dir: absFolder, depth: 0}}
	var items []ReviewLocalVideoItem

	for len(queue) > 0 && len(items) < 2000 {
		cur := queue[0]
		queue = queue[1:]
		entries, rErr := os.ReadDir(cur.dir)
		if rErr != nil {
			continue
		}
		for _, ent := range entries {
			if strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			full := filepath.Join(cur.dir, ent.Name())
			if ent.IsDir() {
				if cur.depth < 2 {
					queue = append(queue, queueEntry{dir: full, depth: cur.depth + 1})
				}
				continue
			}
			ext := strings.ToLower(filepath.Ext(ent.Name()))
			if _, ok := isAllowedReviewVideoExt(ext); !ok {
				continue
			}
			info, iErr := ent.Info()
			if iErr != nil {
				continue
			}
			rel, _ := filepath.Rel(absFolder, full)
			relSlash := filepath.ToSlash(rel)
			needsTrans := !isBrowserNativeVideoExt(ext)
			encPath := url.QueryEscape(full)
			rawURL := "/api/v1/studio/reviews/local-stream?path=" + encPath + "&raw=1"
			playURL := "/api/v1/studio/reviews/local-stream?path=" + encPath
			if needsTrans {
				playURL += "&transcode=auto"
			}
			items = append(items, ReviewLocalVideoItem{
				Name:       ent.Name(),
				RelPath:    relSlash,
				FullPath:   full,
				Ext:        ext,
				SizeBytes:  info.Size(),
				NeedsTrans: needsTrans,
				StreamURL:  playURL,
				RawStream:  rawURL,
				UpdatedAt:  info.ModTime(),
			})
			if len(items) >= 2000 {
				break
			}
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return naturalSortKey(items[i].RelPath) < naturalSortKey(items[j].RelPath)
	})
	return absFolder, items, nil
}

// ServeLocalReviewVideo streams ANY supported review video format (.mp4/.mkv/.mov/.avi/.flv/.wmv/.webm/.ts)
// with full HTTP 206 Range support, or automatically transcodes non-browser containers via FFmpeg when requested.
func (s *Service) ServeLocalReviewVideo(w http.ResponseWriter, r *http.Request, actor Actor, rawPath string, transcodeMode string) error {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return ErrStudioForbidden
	}
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return fmt.Errorf("%w: 缺少视频文件路径", ErrStudioBadInput)
	}

	var absPath string
	if s.mode == "server" {
		resolved, err := s.sandbox.ResolveStrictChildPath(actor.UserID, trimmed, "")
		if err != nil {
			return ErrStudioForbidden
		}
		absPath = resolved
	} else {
		if strings.Contains(trimmed, "..") && !filepath.IsAbs(trimmed) {
			return ErrNASTraversal
		}
		absPath = s.ResolveDualActivePath(trimmed)
		if absPath == "" {
			absPath = filepath.Clean(trimmed)
		}
	}

	ext := strings.ToLower(filepath.Ext(absPath))
	mime, ok := isAllowedReviewVideoExt(ext)
	if !ok {
		return fmt.Errorf("%w: 不支持的审片视频格式 %s", ErrMediaInvalid, ext)
	}

	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		return ErrStudioNotFound
	}

	tm := strings.ToLower(strings.TrimSpace(transcodeMode))
	rawFlag := r.URL.Query().Get("raw") == "1" || tm == "0" || tm == "off" || tm == "raw"
	if tm == "" {
		tm = "auto"
	}
	wantTranscode := !rawFlag && (tm == "1" || tm == "force" || (tm == "auto" && !isBrowserNativeVideoExt(ext)))

	if wantTranscode && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		ffmpegExe := findFFmpegBinary("ffmpeg")
		if ffmpegExe != "" {
			if cachedMP4, cErr := s.ensureCachedCompatibleMP4(r.Context(), ffmpegExe, absPath, info); cErr == nil {
				if cf, oErr := os.Open(cachedMP4); oErr == nil {
					defer cf.Close()
					cInfo, _ := cf.Stat()
					modTime := info.ModTime()
					if cInfo != nil {
						modTime = cInfo.ModTime()
					}
					w.Header().Set("X-Content-Type-Options", "nosniff")
					w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'")
					w.Header().Set("Accept-Ranges", "bytes")
					w.Header().Set("Content-Type", "video/mp4")
					w.Header().Set("X-Review-Transcoded", "ffmpeg-faststart-cache")
					http.ServeContent(w, r, strings.TrimSuffix(filepath.Base(absPath), ext)+".mp4", modTime, cf)
					return nil
				}
			}
			if r.Method == http.MethodGet {
				if streamErr := streamFFmpegCompatibleMP4(r.Context(), w, ffmpegExe, absPath); streamErr == nil {
					return nil
				}
			}
		}
		w.Header().Set("X-Review-Transcode-Fallback", "raw")
	}

	f, err := os.Open(absPath)
	if err != nil {
		return ErrStudioNotFound
	}
	defer f.Close()

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", mime)
	http.ServeContent(w, r, filepath.Base(absPath), info.ModTime(), f)
	return nil
}

var (
	compatCacheMu    sync.Mutex
	compatCacheLocks = make(map[string]*sync.Mutex)
)

func lockForCompatCacheKey(key string) *sync.Mutex {
	compatCacheMu.Lock()
	defer compatCacheMu.Unlock()
	lk, ok := compatCacheLocks[key]
	if !ok {
		lk = &sync.Mutex{}
		compatCacheLocks[key] = lk
	}
	return lk
}

// ensureCachedCompatibleMP4 transcodes a non-browser container (.mov/.mkv/.avi/.flv/.wmv/.ts) once into
// `<stateDir>/review_compat_cache/<sha256>.mp4` with `-movflags +faststart` so HTML5 `<video>` supports
// instant HTTP 206 Range seeking and frame-accurate scrubbing!
func (s *Service) ensureCachedCompatibleMP4(ctx context.Context, ffmpegExe, absPath string, info os.FileInfo) (string, error) {
	if ffmpegExe == "" || absPath == "" || info == nil {
		return "", fmt.Errorf("invalid transcode input")
	}
	cacheDir := filepath.Join(filepath.Dir(s.stateFile), "review_compat_cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", filepath.Clean(absPath), info.Size(), info.ModTime().UnixNano())))
	keyHex := hex.EncodeToString(sum[:16])
	outFile := filepath.Join(cacheDir, keyHex+".mp4")

	if fi, err := os.Stat(outFile); err == nil && !fi.IsDir() && fi.Size() > 256 {
		return outFile, nil
	}

	lk := lockForCompatCacheKey(keyHex)
	lk.Lock()
	defer lk.Unlock()

	if fi, err := os.Stat(outFile); err == nil && !fi.IsDir() && fi.Size() > 256 {
		return outFile, nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	// Detach from short-lived initial range request cancellations while keeping a bounded 20-minute cap
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Minute)
	defer cancel()

	tmpFile := filepath.Join(cacheDir, fmt.Sprintf("%s.tmp.%s.mp4", keyHex, randHex(4)))
	defer func() { _ = os.Remove(tmpFile) }()

	cmd := exec.CommandContext(runCtx, ffmpegExe,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-i", absPath,
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "23", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k", "-ac", "2",
		"-movflags", "+faststart",
		"-f", "mp4", tmpFile,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg faststart transcode failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	fi, err := os.Stat(tmpFile)
	if err != nil || fi.Size() <= 256 {
		return "", fmt.Errorf("ffmpeg produced empty mp4 cache")
	}
	if err := os.Rename(tmpFile, outFile); err != nil {
		return "", err
	}
	return outFile, nil
}

func streamFFmpegCompatibleMP4(ctx context.Context, w http.ResponseWriter, ffmpegExe, absPath string) error {
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(runCtx, ffmpegExe,
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", absPath,
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "23", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k", "-ac", "2",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-f", "mp4", "pipe:1",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	// Peek initial chunk so we can cleanly fallback before committing HTTP headers if ffmpeg fails immediately
	firstChunk := make([]byte, 32*1024)
	n, readErr := stdout.Read(firstChunk)
	if n <= 0 && readErr != nil {
		_ = cmd.Wait()
		return readErr
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'")
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("X-Review-Transcoded", "ffmpeg-fmp4")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(firstChunk[:n])
	buf := make([]byte, 128*1024)
	_, _ = io.CopyBuffer(w, stdout, buf)
	_ = cmd.Wait()
	return nil
}

// UpdateReviewSessionLinks updates Feishu document URLs and local folder path associated with a review session.
func (s *Service) UpdateReviewSessionLinks(actor Actor, sessionID, feishuScriptURL, feishuFeedbackURL, localFolderPath, videoPath string) (*ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrStudioForbidden
	}
	sid := strings.TrimSpace(sessionID)
	if !validReviewSessionIDPattern.MatchString(sid) {
		return nil, fmt.Errorf("%w: 非法的审片会话标识", ErrStudioBadInput)
	}
	validateOptionalURL := func(raw string) (string, error) {
		u := strings.TrimSpace(raw)
		if u == "" {
			return "", nil
		}
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return "", fmt.Errorf("%w: 文档链接必须是合法的 http/https 地址", ErrStudioBadInput)
		}
		return parsed.String(), nil
	}
	cleanScript, err := validateOptionalURL(feishuScriptURL)
	if err != nil {
		return nil, err
	}
	cleanFeedback, err := validateOptionalURL(feishuFeedbackURL)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	sess, ok := s.data.ReviewSessions[sid]
	if !ok || sess == nil {
		s.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, sess) {
		s.mu.Unlock()
		return nil, ErrStudioForbidden
	}
	sess.FeishuScriptURL = cleanScript
	sess.FeishuFeedbackURL = cleanFeedback
	if strings.TrimSpace(localFolderPath) != "" {
		sess.LocalFolderPath = strings.TrimSpace(localFolderPath)
	}
	if strings.TrimSpace(videoPath) != "" {
		ext := strings.ToLower(filepath.Ext(videoPath))
		if _, ok := isAllowedReviewVideoExt(ext); !ok {
			s.mu.Unlock()
			return nil, ErrMediaInvalid
		}
		sess.VideoPath = strings.TrimSpace(videoPath)
	}
	sess.UpdatedAt = time.Now()
	_ = s.saveLocked()
	snap := cloneJSON(sess)
	s.mu.Unlock()
	return s.buildReviewSessionView(snap, actor), nil
}

// SaveReviewSnapshot stores a watermarked PNG/JPG snapshot captured during review (e.g. Ctrl+1)
// and links it to the session.
func (s *Service) SaveReviewSnapshot(actor Actor, sessionID string, timestampMs int64, note, localSavedPath, origName string, r io.Reader) (*ReviewSnapshot, *ReviewSession, error) {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return nil, nil, ErrStudioForbidden
	}
	sid := strings.TrimSpace(sessionID)
	if !validReviewSessionIDPattern.MatchString(sid) {
		return nil, nil, fmt.Errorf("%w: 非法的审片会话标识", ErrStudioBadInput)
	}
	limited := io.LimitReader(r, 20*1024*1024+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, nil, err
	}
	if len(data) == 0 {
		return nil, nil, ErrMediaInvalid
	}
	if int64(len(data)) > 20*1024*1024 {
		return nil, nil, ErrMediaTooLarge
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(origName)))
	if ext == "" {
		ext = ".png"
	}
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
		return nil, nil, ErrMediaInvalid
	}
	if !validateMemoMagicBytes(ext, data) {
		return nil, nil, ErrMediaInvalid
	}

	s.mu.Lock()
	sess, ok := s.data.ReviewSessions[sid]
	if !ok || sess == nil {
		s.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	if !canAccessReviewSession(s.mode, actor, sess) {
		s.mu.Unlock()
		return nil, nil, ErrStudioForbidden
	}
	fileID := "revshot_" + randHex(8) + ext
	dst := filepath.Join(s.reviewMediaDir, fileID)
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		s.mu.Unlock()
		return nil, nil, err
	}
	_, tc := formatFrameTimecode(timestampMs, sess.FPS)
	now := time.Now()
	shot := &ReviewSnapshot{
		ID:          "shot_" + randHex(6),
		TimestampMs: maxInt64(0, timestampMs),
		Timecode:    tc,
		FileID:      fileID,
		URL:         "/api/v1/studio/reviews/snapshot-media/" + fileID,
		LocalPath:   strings.TrimSpace(localSavedPath),
		Note:        strings.TrimSpace(note),
		AuthorName:  defaultStr(actor.DisplayName, actor.UserID),
		CreatedAt:   now,
	}
	sess.Snapshots = append(sess.Snapshots, shot)
	sess.UpdatedAt = now
	_ = s.saveLocked()
	snapSess := cloneJSON(sess)
	shotCp := cloneJSON(shot)
	s.mu.Unlock()
	return shotCp, s.buildReviewSessionView(snapSess, actor), nil
}

func (s *Service) ServeReviewSnapshotMedia(w http.ResponseWriter, r *http.Request, actor Actor, rawFileID string) error {
	if s.mode == "server" && strings.TrimSpace(actor.UserID) == "" {
		return ErrStudioForbidden
	}
	clean := strings.TrimSpace(rawFileID)
	if clean == "" || !strings.HasPrefix(clean, "revshot_") || strings.Contains(clean, "..") || strings.ContainsAny(clean, `/\:%`) {
		return ErrMediaInvalid
	}
	full := filepath.Clean(filepath.Join(s.reviewMediaDir, clean))
	if !isStrictPathWithinDir(s.reviewMediaDir, full) {
		return ErrMediaInvalid
	}
	fi, err := os.Stat(full)
	if err != nil || fi.IsDir() {
		return ErrStudioNotFound
	}
	f, err := os.Open(full)
	if err != nil {
		return ErrStudioNotFound
	}
	defer f.Close()
	ct := "image/png"
	switch strings.ToLower(filepath.Ext(clean)) {
	case ".jpg", ".jpeg":
		ct = "image/jpeg"
	case ".webp":
		ct = "image/webp"
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'")
	w.Header().Set("Content-Type", ct)
	http.ServeContent(w, r, clean, fi.ModTime(), f)
	return nil
}

// ExportReviewReport exports a review session's frame-accurate annotations as Markdown, HTML, CSV, or real OOXML DOCX.
func (s *Service) ExportReviewReport(actor Actor, sessionID, format string) (data []byte, fileName, contentType string, err error) {
	sess, err := s.GetReviewSession(actor, sessionID)
	if err != nil {
		return nil, "", "", err
	}
	safeBase := strings.NewReplacer("/", "_", `\`, "_", ":", "_", "*", "_", "?", "_", `"`, "", "<", "", ">", "", "|", "").
		Replace(fmt.Sprintf("%s_%s_审片批注报告", sess.DramaTitle, sess.EpisodeLabel))
	if strings.TrimSpace(safeBase) == "" {
		safeBase = "审片批注报告"
	}
	fmtLower := strings.ToLower(strings.TrimSpace(format))
	switch fmtLower {
	case "md", "markdown":
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("# 《%s》%s · 审片批注报告\n\n", sess.DramaTitle, sess.EpisodeLabel))
		sb.WriteString(fmt.Sprintf("- **帧率**: %d FPS\n", sess.FPS))
		sb.WriteString(fmt.Sprintf("- **视频路径**: `%s`\n", defaultStr(sess.VideoPath, "未绑定")))
		if sess.FeishuScriptURL != "" {
			sb.WriteString(fmt.Sprintf("- **飞书剧本文档**: %s\n", sess.FeishuScriptURL))
		}
		if sess.FeishuFeedbackURL != "" {
			sb.WriteString(fmt.Sprintf("- **飞书自查反馈文档**: %s\n", sess.FeishuFeedbackURL))
		}
		sb.WriteString(fmt.Sprintf("- **导出时间**: %s\n\n", time.Now().Format("2006-01-02 15:04:05")))
		sb.WriteString("| # | 时间码 | 帧号 | 分类 | 状态 | 批注意见 | 返修说明 | 批注人 |\n")
		sb.WriteString("| :-: | --- | :-: | --- | --- | --- | --- | --- |\n")
		for idx, a := range sess.Annotations {
			esc := func(v string) string { return strings.ReplaceAll(strings.ReplaceAll(v, "|", `\|`), "\n", "<br>") }
			sb.WriteString(fmt.Sprintf("| %d | `%s` | F%d | %s | %s | %s | %s | %s |\n",
				idx+1, esc(a.Timecode), a.FrameNumber, esc(a.Category), esc(a.StatusLabel),
				esc(a.Content), esc(a.RevisionNote), esc(a.AuthorName)))
		}
		return []byte(sb.String()), safeBase + ".md", "text/markdown; charset=utf-8", nil

	case "csv":
		var buf bytes.Buffer
		buf.Write([]byte{0xEF, 0xBB, 0xBF})
		cw := csv.NewWriter(&buf)
		_ = cw.Write([]string{"序号", "剧名", "集数", "时间码", "毫秒", "帧号", "分类", "状态", "批注意见", "返修说明", "批注人", "创建时间"})
		for idx, a := range sess.Annotations {
			_ = cw.Write([]string{
				strconv.Itoa(idx + 1),
				sanitizeCSVCell(sess.DramaTitle),
				sanitizeCSVCell(sess.EpisodeLabel),
				sanitizeCSVCell(a.Timecode),
				strconv.FormatInt(a.TimestampMs, 10),
				strconv.FormatInt(a.FrameNumber, 10),
				sanitizeCSVCell(a.Category),
				sanitizeCSVCell(a.StatusLabel),
				sanitizeCSVCell(a.Content),
				sanitizeCSVCell(a.RevisionNote),
				sanitizeCSVCell(a.AuthorName),
				a.CreatedAt.Format("2006-01-02 15:04:05"),
			})
		}
		cw.Flush()
		return buf.Bytes(), safeBase + ".csv", "text/csv; charset=utf-8", cw.Error()

	case "docx":
		lines := []string{
			fmt.Sprintf("剧集：《%s》 %s  |  帧率：%d FPS  |  导出时间：%s", sess.DramaTitle, sess.EpisodeLabel, sess.FPS, time.Now().Format("2006-01-02 15:04:05")),
			fmt.Sprintf("视频路径：%s", defaultStr(sess.VideoPath, "未绑定")),
		}
		if sess.FeishuScriptURL != "" {
			lines = append(lines, "飞书剧本文档："+sess.FeishuScriptURL)
		}
		if sess.FeishuFeedbackURL != "" {
			lines = append(lines, "飞书自查反馈文档："+sess.FeishuFeedbackURL)
		}
		lines = append(lines, fmt.Sprintf("共 %d 条逐帧批注：", len(sess.Annotations)))
		for idx, a := range sess.Annotations {
			line := fmt.Sprintf("%d. [%s | F%d | %s | %s] %s（批注人：%s）",
				idx+1, a.Timecode, a.FrameNumber, a.Category, a.StatusLabel, a.Content, a.AuthorName)
			if strings.TrimSpace(a.RevisionNote) != "" {
				line += " —— 返修说明：" + a.RevisionNote
			}
			lines = append(lines, line)
		}
		rawDocx, dErr := buildSimpleDocxBytes(fmt.Sprintf("《%s》%s 审片批注报告", sess.DramaTitle, sess.EpisodeLabel), lines)
		if dErr != nil {
			return nil, "", "", dErr
		}
		return rawDocx, safeBase + ".docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", nil

	default: // html
		var sb strings.Builder
		sb.WriteString("<!doctype html><html lang='zh-CN'><meta charset='utf-8'><title>")
		sb.WriteString(html.EscapeString(safeBase))
		sb.WriteString("</title><style>body{font:14px/1.6 'Microsoft YaHei',sans-serif;max-width:1160px;margin:28px auto;padding:0 20px;background:#faf8f4;color:#27221d}h1{font-size:22px;margin-bottom:8px}.meta{background:#fff;border:1px solid #e7dfd3;border-radius:10px;padding:14px 18px;margin-bottom:16px}table{width:100%;border-collapse:collapse;background:#fff;border:1px solid #e7dfd3}th,td{padding:10px 12px;border-bottom:1px solid #eee7dc;text-align:left;vertical-align:top}th{background:#f5efe4}.tc{font-family:Consolas,monospace;font-weight:700;white-space:nowrap}.st-ok{color:#15803d;font-weight:700}.st-fix{color:#1d4ed8;font-weight:700}.st-pend{color:#b45309;font-weight:700}</style><body>")
		sb.WriteString(fmt.Sprintf("<h1>《%s》%s · 审片批注报告</h1>", html.EscapeString(sess.DramaTitle), html.EscapeString(sess.EpisodeLabel)))
		sb.WriteString("<div class='meta'>")
		sb.WriteString(fmt.Sprintf("<div><b>帧率：</b>%d FPS &nbsp;·&nbsp; <b>视频：</b><code>%s</code> &nbsp;·&nbsp; <b>导出时间：</b>%s</div>",
			sess.FPS, html.EscapeString(defaultStr(sess.VideoPath, "未绑定")), time.Now().Format("2006-01-02 15:04:05")))
		if sess.FeishuScriptURL != "" {
			sb.WriteString(fmt.Sprintf("<div><b>飞书剧本文档：</b><a href='%s' target='_blank'>%s</a></div>",
				html.EscapeString(sess.FeishuScriptURL), html.EscapeString(sess.FeishuScriptURL)))
		}
		if sess.FeishuFeedbackURL != "" {
			sb.WriteString(fmt.Sprintf("<div><b>飞书自查反馈：</b><a href='%s' target='_blank'>%s</a></div>",
				html.EscapeString(sess.FeishuFeedbackURL), html.EscapeString(sess.FeishuFeedbackURL)))
		}
		sb.WriteString("</div><table><tr><th>#</th><th>时间码</th><th>分类</th><th>状态</th><th>逐帧修改意见</th><th>返修说明</th><th>批注人</th></tr>")
		for idx, a := range sess.Annotations {
			cls := "st-pend"
			if a.Status == "approved" {
				cls = "st-ok"
			} else if a.Status == "fixed" {
				cls = "st-fix"
			}
			sb.WriteString(fmt.Sprintf("<tr><td>%d</td><td class='tc'>%s</td><td>%s</td><td class='%s'>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>",
				idx+1, html.EscapeString(a.Timecode), html.EscapeString(a.Category), cls, html.EscapeString(a.StatusLabel),
				html.EscapeString(a.Content), html.EscapeString(a.RevisionNote), html.EscapeString(a.AuthorName)))
		}
		sb.WriteString("</table></body></html>")
		return []byte(sb.String()), safeBase + ".html", "text/html; charset=utf-8", nil
	}
}

// buildSimpleDocxBytes creates a 100% valid Office Open XML (.docx) archive with UTF-8 Chinese support,
// requiring zero external Word/COM dependencies.
func buildSimpleDocxBytes(title string, paragraphs []string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	writePart := func(name, body string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(body))
		return err
	}

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>`

	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

	var docXML bytes.Buffer
	docXML.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	docXML.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)

	writePara := func(text string, bold bool, szHalfPt int) {
		var esc bytes.Buffer
		_ = xml.EscapeText(&esc, []byte(text))
		docXML.WriteString(`<w:p><w:r><w:rPr><w:rFonts w:ascii="Microsoft YaHei" w:hAnsi="Microsoft YaHei" w:eastAsia="Microsoft YaHei"/>`)
		if bold {
			docXML.WriteString(`<w:b/>`)
		}
		if szHalfPt > 0 {
			docXML.WriteString(fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, szHalfPt, szHalfPt))
		}
		docXML.WriteString(`</w:rPr><w:t xml:space="preserve">`)
		docXML.Write(esc.Bytes())
		docXML.WriteString(`</w:t></w:r></w:p>`)
	}

	if strings.TrimSpace(title) != "" {
		writePara(strings.TrimSpace(title), true, 32)
	}
	for _, p := range paragraphs {
		writePara(p, false, 22)
	}
	docXML.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr></w:body></w:document>`)

	if err := writePart("[Content_Types].xml", contentTypes); err != nil {
		return nil, err
	}
	if err := writePart("_rels/.rels", rels); err != nil {
		return nil, err
	}
	if err := writePart("word/document.xml", docXML.String()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ============================================================================
// Export Review Annotations to Timeline (花花剪辑工程 / 剪映草稿标记轨)
// ============================================================================

type ExportReviewTimelineRequest struct {
	SessionID string `json:"sessionId"`
	Target    string `json:"target"`             // "huahua_edit" | "jianying_draft"
	DraftDir  string `json:"draftDir,omitempty"` // optional existing Jianying draft folder
	ProjectID string `json:"projectId,omitempty"`
}

type ExportReviewTimelineResult struct {
	OK          bool   `json:"ok"`
	Target      string `json:"target"`
	SessionID   string `json:"sessionId"`
	ProjectID   string `json:"projectId,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	DraftDir    string `json:"draftDir,omitempty"`
	DraftName   string `json:"draftName,omitempty"`
	MarkerCount int    `json:"markerCount"`
	Message     string `json:"message"`
}

func formatAnnotationMarkerText(ann *ReviewAnnotation) string {
	pinSuffix := ""
	if ann.PinX != nil && ann.PinY != nil {
		pinSuffix = fmt.Sprintf(" (坐标 %.1f%%, %.1f%%)", *ann.PinX, *ann.PinY)
	}
	return fmt.Sprintf("[%s · %s]%s %s", ann.Timecode, ann.Category, pinSuffix, ann.Content)
}

func injectReviewMarkersIntoRawJianyingDoc(doc map[string]any, anns []*ReviewAnnotation) int {
	if doc == nil {
		return 0
	}
	materials, _ := doc["materials"].(map[string]any)
	if materials == nil {
		materials = make(map[string]any)
		doc["materials"] = materials
	}
	texts, _ := materials["texts"].([]any)
	tracks, _ := doc["tracks"].([]any)

	// Remove any previous "审片批注标记" track to make repeated exports idempotent
	keptTracks := make([]any, 0, len(tracks)+1)
	for _, tr := range tracks {
		if m, ok := tr.(map[string]any); ok {
			if name, _ := m["name"].(string); name == "审片批注标记" {
				continue
			}
		}
		keptTracks = append(keptTracks, tr)
	}

	const defaultMarkerDurationUs = int64(2_500_000) // 2.5s readable marker overlay
	segments := make([]any, 0, len(anns))
	markItems := make([]any, 0, len(anns))
	var maxEndUs int64

	for idx, ann := range anns {
		if ann == nil {
			continue
		}
		startUs := ann.TimestampMs * 1000
		if startUs < 0 {
			startUs = 0
		}
		durUs := defaultMarkerDurationUs
		if idx+1 < len(anns) && anns[idx+1] != nil {
			nextStart := anns[idx+1].TimestampMs * 1000
			if gap := nextStart - startUs; gap > 300_000 && gap < durUs {
				durUs = gap
			}
		}
		if startUs+durUs > maxEndUs {
			maxEndUs = startUs + durUs
		}

		label := formatAnnotationMarkerText(ann)
		matID := "rev_txt_" + randHex(6)
		contentObj, _ := json.Marshal(map[string]any{
			"text": label,
			"styles": []map[string]any{
				{
					"range": []int{0, len([]rune(label))},
					"size":  6.0,
					"fill": map[string]any{
						"content": map[string]any{
							"solid": map[string]any{"color": []float64{1.0, 0.84, 0.2}},
						},
					},
				},
			},
		})
		texts = append(texts, map[string]any{
			"id":               matID,
			"type":             "subtitle",
			"content":          string(contentObj),
			"recognize_text":   label,
			"font_title":       "系统默认",
			"font_size":        6.0,
			"bold":             true,
			"text_color":       "#FFD633",
			"border_color":     "#000000",
			"border_width":     0.08,
			"background_color": "#000000",
			"background_alpha": 0.55,
			"alignment":        1,
			"check_flag":       7,
		})
		segments = append(segments, map[string]any{
			"id":          "rev_seg_" + randHex(6),
			"material_id": matID,
			"target_timerange": map[string]any{
				"start":    startUs,
				"duration": durUs,
			},
			"visible":      true,
			"render_index": 15000 + idx,
			"volume":       1.0,
		})
		markItems = append(markItems, map[string]any{
			"id":    "rev_mark_" + randHex(6),
			"title": label,
			"color": 3,
			"time_range": map[string]any{
				"start":    startUs,
				"duration": 0,
			},
		})
	}

	materials["texts"] = texts
	if len(segments) > 0 {
		keptTracks = append(keptTracks, map[string]any{
			"id":        "rev_track_" + randHex(6),
			"type":      "text",
			"name":      "审片批注标记",
			"attribute": 0,
			"flag":      0,
			"segments":  segments,
		})
	}
	doc["tracks"] = keptTracks
	doc["time_marks"] = map[string]any{
		"mark_items": markItems,
	}

	var curDur int64
	switch d := doc["duration"].(type) {
	case json.Number:
		curDur, _ = d.Int64()
	case float64:
		curDur = int64(d)
	case int64:
		curDur = d
	}
	if maxEndUs > curDur {
		doc["duration"] = maxEndUs
	}
	return len(segments)
}

// ExportReviewToTimeline exports all annotations on a ReviewSession directly into either a
// Huahua Edit timeline project (`target == "huahua_edit"`) or a Jianying Pro draft (`target == "jianying_draft"`).
func (s *Service) ExportReviewToTimeline(ctx context.Context, actor Actor, editSvc *editing.Service, req ExportReviewTimelineRequest) (*ExportReviewTimelineResult, error) {
	if editSvc == nil {
		return nil, fmt.Errorf("%w: 剪辑服务未就绪", ErrStudioBadInput)
	}
	sess, err := s.GetReviewSession(actor, req.SessionID)
	if err != nil {
		return nil, err
	}
	uid := defaultStr(actor.UserID, "local-admin")
	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = "huahua_edit"
	}
	switch target {
	case "huahua_edit", "huahua-edit", "edit", "project":
		target = "huahua_edit"
	case "jianying_draft", "jianying-draft", "jianying", "draft":
		target = "jianying_draft"
	default:
		return nil, fmt.Errorf("%w: 不支持的导出目标 %q（仅支持 huahua_edit 或 jianying_draft）", ErrStudioBadInput, req.Target)
	}

	fps := sess.FPS
	if fps <= 0 || fps > 120 {
		fps = 30
	}

	if target == "huahua_edit" {
		var proj *editing.EditProject
		if strings.TrimSpace(req.ProjectID) != "" {
			proj, err = editSvc.GetProject(uid, strings.TrimSpace(req.ProjectID))
			if err != nil {
				return nil, err
			}
		} else {
			projName := fmt.Sprintf("%s_%s_审片返修", sess.DramaTitle, sess.EpisodeLabel)
			proj, err = editSvc.CreateProject(uid, editing.CreateProjectRequest{
				Name:  projName,
				Ratio: "9:16",
				FPS:   strconv.Itoa(fps),
			})
			if err != nil {
				return nil, err
			}
			// Import review session video onto the timeline if accessible
			if mediaAbs, _, mErr := s.ResolveReviewMediaPath(actor, sess.ID); mErr == nil && mediaAbs != "" {
				importPath := mediaAbs
				if s.mode == "server" {
					importPath = editSvc.Sandbox().DisplayPath(uid, mediaAbs)
				}
				if updatedProj, _, iErr := editSvc.ImportProjectMedia(ctx, uid, proj.ID, []string{importPath}, true); iErr == nil && updatedProj != nil {
					proj = updatedProj
				}
			}
		}

		markerCount := 0
		for _, ann := range sess.Annotations {
			if ann == nil {
				continue
			}
			atFrames := ann.FrameNumber
			if atFrames <= 0 && ann.TimestampMs > 0 {
				atFrames = (ann.TimestampMs * int64(fps)) / 1000
			}
			if _, sErr := editSvc.CodexManageShotReview(uid, editing.ShotReviewActionRequest{
				ProjectID:   proj.ID,
				Action:      "add",
				AtFrames:    atFrames,
				Kind:        "visual",
				Description: formatAnnotationMarkerText(ann),
			}); sErr == nil {
				markerCount++
			}
		}

		projNameOut := proj.ID
		if proj.Timeline != nil && proj.Timeline.Name != "" {
			projNameOut = proj.Timeline.Name
		}
		return &ExportReviewTimelineResult{
			OK:          true,
			Target:      "huahua_edit",
			SessionID:   sess.ID,
			ProjectID:   proj.ID,
			ProjectName: projNameOut,
			MarkerCount: markerCount,
			Message:     fmt.Sprintf("已将 %d 条审片批注一键导入花花剪辑工程「%s」时间轴标记轨", markerCount, projNameOut),
		}, nil
	}

	// target == "jianying_draft"
	sb := editSvc.Sandbox()
	var absDraftDir string
	draftName := fmt.Sprintf("%s_%s_审片批注草稿", sess.DramaTitle, sess.EpisodeLabel)

	if strings.TrimSpace(req.DraftDir) != "" {
		absDraftDir, err = sb.ResolveStrictChildPath(uid, strings.TrimSpace(req.DraftDir), "")
		if err != nil {
			return nil, err
		}
		draftName = filepath.Base(absDraftDir)
	} else {
		// Create a fresh Jianying 6.0.1 draft inside discovered Jianying root (local mode) or sandbox drafts
		proj, cErr := editSvc.CreateProject(uid, editing.CreateProjectRequest{
			Name:  draftName,
			Ratio: "9:16",
			FPS:   strconv.Itoa(fps),
		})
		if cErr != nil {
			return nil, cErr
		}
		if mediaAbs, _, mErr := s.ResolveReviewMediaPath(actor, sess.ID); mErr == nil && mediaAbs != "" {
			importPath := mediaAbs
			if s.mode == "server" {
				importPath = sb.DisplayPath(uid, mediaAbs)
			}
			_, _, _ = editSvc.ImportProjectMedia(ctx, uid, proj.ID, []string{importPath}, true)
		}
		outRoot := ""
		if !sb.IsServerMode() {
			if autoRoot := timeline.DiscoverJianyingDraftRoot(); autoRoot != "" {
				outRoot = autoRoot
			}
		}
		expRes, eErr := editSvc.ExportProjectJianyingDraft(uid, editing.ExportDraftRequest{
			ProjectID:         proj.ID,
			DraftName:         draftName,
			OutputParentDir:   outRoot,
			AllowOverwrite:    true,
			AllowWhileRunning: true,
		})
		_ = editSvc.DeleteProject(uid, proj.ID)
		if eErr != nil {
			return nil, eErr
		}
		absDraftDir, err = sb.ResolveStrictChildPath(uid, expRes.DraftDir, "")
		if err != nil {
			return nil, err
		}
		draftName = expRes.DraftName
	}

	rawDraft, err := timeline.LoadRawJianyingDraft(absDraftDir)
	if err != nil {
		return nil, fmt.Errorf("读取目标剪映草稿失败: %w", err)
	}
	markerCount := injectReviewMarkersIntoRawJianyingDoc(rawDraft.Doc, sess.Annotations)
	if err := timeline.SaveRawJianyingDraft(rawDraft); err != nil {
		return nil, fmt.Errorf("写入剪映审片标记轨失败: %w", err)
	}
	parentRoot := filepath.Dir(absDraftDir)
	if _, statErr := os.Stat(filepath.Join(parentRoot, "root_meta_info.json")); statErr == nil || (!sb.IsServerMode() && timeline.DiscoverJianyingDraftRoot() == parentRoot) {
		_ = timeline.UpsertDraftInRootMetaInfo(absDraftDir, parentRoot)
	}

	dispDraft := sb.DisplayPath(uid, absDraftDir)
	return &ExportReviewTimelineResult{
		OK:          true,
		Target:      "jianying_draft",
		SessionID:   sess.ID,
		DraftDir:    dispDraft,
		DraftName:   draftName,
		MarkerCount: markerCount,
		Message:     fmt.Sprintf("已将 %d 条审片批注写入剪映草稿「%s」标记与字幕提示轨", markerCount, draftName),
	}, nil
}

