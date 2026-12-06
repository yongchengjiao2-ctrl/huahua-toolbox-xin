package studio

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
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
	"time"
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

	rawFlag := r.URL.Query().Get("raw") == "1"
	wantTranscode := !rawFlag && (transcodeMode == "1" || transcodeMode == "force" || (transcodeMode == "auto" && !isBrowserNativeVideoExt(ext)))

	if wantTranscode && r.Method == http.MethodGet {
		ffmpegExe := findFFmpegBinary("ffmpeg")
		if ffmpegExe != "" {
			if streamErr := streamFFmpegCompatibleMP4(r.Context(), w, ffmpegExe, absPath); streamErr == nil {
				return nil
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
