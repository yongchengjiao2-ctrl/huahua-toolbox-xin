package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
)

type tiktokDownloadItemResult struct {
	Index     int    `json:"index"`
	SourceURL string `json:"sourceUrl"`
	Title     string `json:"title"`
	SavedPath string `json:"savedPath,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	Status    string `json:"status"` // "downloaded" | "resolved" | "error"
	DirectURL string `json:"directUrl,omitempty"`
	CoverURL  string `json:"coverUrl,omitempty"`
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
}

func resolveTikTokDirectViaPublicAPI(ctx context.Context, rawVideoURL string) (directMP4, title, cover string, err error) {
	apiEndpoint := "https://www.tikwm.com/api/?hd=1&url=" + url.QueryEscape(strings.TrimSpace(rawVideoURL))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiEndpoint, nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126.0.0.0 Safari/537.36")
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := proxyClient(ctx, client).Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("解析接口返回 HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Title  string `json:"title"`
			HDPlay string `json:"hdplay"`
			Play   string `json:"play"`
			Cover  string `json:"cover"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&parsed); err != nil {
		return "", "", "", err
	}
	videoStream := strings.TrimSpace(parsed.Data.HDPlay)
	if videoStream == "" {
		videoStream = strings.TrimSpace(parsed.Data.Play)
	}
	if parsed.Code != 0 || videoStream == "" {
		return "", "", "", fmt.Errorf("未能提取无水印视频流 (%s)", firstNonEmpty(parsed.Msg, "请确认链接可公开访问或使用独立客户端下载"))
	}
	return videoStream, strings.TrimSpace(parsed.Data.Title), strings.TrimSpace(parsed.Data.Cover), nil
}

func downloadURLToFile(ctx context.Context, streamURL, dstPath string, drama bool) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126.0.0.0 Safari/537.36")
	client := &http.Client{Timeout: 120 * time.Second}
	if ref := domesticReferer(mediaPlatform(ctx, streamURL)); ref != "" {
		client.Transport = &http.Transport{DisableKeepAlives: true}
		req.Header.Set("Referer", ref)
		req.Header.Set("User-Agent", videoBrowserUA)
	}
	if drama {
		if !validDramaMedia(streamURL) {
			return 0, fmt.Errorf("无效的短剧媒体地址")
		}
		// Use a domain-scoped cookie jar, so TikTok session cookies never
		// follow a redirect to an unrelated CDN domain.
		client = videoHTTPClient("tiktok")
		client.Timeout = 120 * time.Second
		req.Header.Set("Referer", "https://www.tiktok.com/")
		req.Header.Set("User-Agent", videoBrowserUA)
		req.Header.Set("Range", "bytes=0-")
		client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !validDramaMedia(r.URL.String()) {
				return fmt.Errorf("短剧媒体跳转无效")
			}
			return nil
		}
	}
	resp, err := proxyClient(ctx, client).Do(req)
	if err != nil {
		if drama {
			return 0, fmt.Errorf("无法连接 TikTok 视频服务器，请检查代理后重试")
		}
		return 0, err
	}
	defer resp.Body.Close()
	if drama && (resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404 || resp.StatusCode == 410) {
		return 0, &videoFailure{code: failDramaMedia, platform: "tiktok", msg: fmt.Sprintf("TikTok 视频服务器返回 HTTP %d，请检查本机登录和代理后重试", resp.StatusCode)}
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("视频流下载返回 HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == 206 {
		var end, total int64
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes 0-%d/%d", &end, &total); err != nil || end+1 != total || resp.ContentLength != total {
			return 0, fmt.Errorf("视频流分段不完整")
		}
	}
	reader := bufio.NewReader(resp.Body)
	header, _ := reader.Peek(512)
	if len(header) < 12 || (string(header[4:8]) != "ftyp" && !strings.HasPrefix(http.DetectContentType(header), "video/")) {
		return 0, fmt.Errorf("返回内容不是有效视频，请检查链接和访问权限")
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return 0, err
	}
	out, err := os.CreateTemp(filepath.Dir(dstPath), ".video-*.part")
	if err != nil {
		return 0, err
	}
	tmp := out.Name()
	n, copyErr := io.Copy(out, io.LimitReader(reader, (800<<20)+1))
	if n > 800<<20 {
		copyErr = fmt.Errorf("视频超过 800 MB 限制")
	}
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n == 0 {
		_ = os.Remove(tmp)
		if copyErr != nil {
			return 0, copyErr
		}
		if closeErr != nil {
			return 0, closeErr
		}
		return 0, fmt.Errorf("下载内容为空")
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return 0, err
	}
	return n, nil
}

func sanitizeTikTokFileToken(s string) string {
	s = strings.TrimSpace(s)
	replacer := strings.NewReplacer(`<`, "_", `>`, "_", `:`, "_", `"`, "_", `/`, "_", `\`, "_", `|`, "_", `?`, "_", `*`, "_", "\r", "", "\n", " ")
	clean := strings.Trim(replacer.Replace(s), " .")
	runes := []rune(clean)
	if len(runes) > 36 {
		clean = string(runes[:36])
	}
	return clean
}

func registerV65Routes(mux *http.ServeMux, mode string, editSvc *editing.Service) {
	// 1. Item 1: Scan external backup drive for migrated Jianying drafts
	mux.HandleFunc("/api/v1/editing/draft-library/external-scan", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		externalRoot := r.URL.Query().Get("externalRoot")
		draftsRoot := firstNonEmpty(r.URL.Query().Get("jianyingRoot"), r.URL.Query().Get("draftsRoot"))
		if r.Method == http.MethodPost && r.Body != nil {
			var body struct {
				ExternalRoot string `json:"externalRoot"`
				DraftsRoot   string `json:"draftsRoot"`
				JianyingRoot string `json:"jianyingRoot"`
			}
			if json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body) == nil {
				if externalRoot == "" {
					externalRoot = body.ExternalRoot
				}
				if draftsRoot == "" {
					draftsRoot = firstNonEmpty(body.JianyingRoot, body.DraftsRoot)
				}
			}
		}
		items, jyRoot, err := editSvc.ScanExternalMigratedDrafts(uid, externalRoot, draftsRoot)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"externalRoot": externalRoot,
			"jianyingRoot": jyRoot,
			"items":        items,
		})
	})

	// 2. Item 1: Reconnect external drive drafts back into Jianying Pro (0-space NTFS junction or physical copy)
	mux.HandleFunc("/api/v1/editing/draft-library/reconnect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		var req editing.ReconnectExternalDraftsRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "回连请求格式无效")
			return
		}
		res, err := editSvc.ReconnectExternalDrafts(uid, req)
		if err != nil {
			if res != nil {
				writeJSON(w, editingErrCode(err), map[string]any{"ok": false, "error": err.Error(), "result": res})
				return
			}
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 3. Item 5: Inspect Jianying draft versions
	mux.HandleFunc("/api/v1/editing/jianying/version-inspect", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		draftsRoot := r.URL.Query().Get("draftsRoot")
		if r.Method == http.MethodPost && r.Body != nil {
			var body struct {
				DraftsRoot string `json:"draftsRoot"`
			}
			if json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body) == nil && draftsRoot == "" {
				draftsRoot = body.DraftsRoot
			}
		}
		items, resolvedRoot, err := editSvc.InspectJianyingDraftVersions(r.Context(), uid, draftsRoot)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"draftsRoot": resolvedRoot,
			"items":      items,
		})
	})

	// 4. Item 5: Batch modify / downgrade Jianying draft versions (5.9.0 / 6.0.1 / custom / restore)
	mux.HandleFunc("/api/v1/editing/jianying/version-modify", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		var req editing.ModifyDraftVersionRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "版本修改参数无效")
			return
		}
		res, err := editSvc.ModifyJianyingDraftVersions(r.Context(), uid, req)
		if err != nil {
			if res != nil {
				writeJSON(w, editingErrCode(err), map[string]any{"ok": false, "error": err.Error(), "result": res})
				return
			}
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 5. Item 5: Find studio LAN misplaced Jianying version modifier utility
	mux.HandleFunc("/api/v1/editing/jianying/find-lan-tool", func(w http.ResponseWriter, r *http.Request) {
		if mode == "server" {
			writeErr(w, http.StatusForbidden, "云端模式不支持扫描内网局域网共享盘")
			return
		}
		customDir := ""
		if r.Body != nil {
			var body struct {
				CustomDir string `json:"customDir"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)
			customDir = body.CustomDir
		}
		tools, scannedRoots := editing.FindLANJianyingVersionTools(customDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"tools":        tools,
			"scannedRoots": scannedRoots,
		})
	})

	// 6. Item 7: Zero-Leak Raw Script Subtitle / Dialogue Extraction Endpoint
	mux.HandleFunc("/api/v1/editing/roughcut/extract-dialogues", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RawScript string `json:"rawScript"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "剧本原文参数无效")
			return
		}
		lines, skipped := editing.ExtractZeroLeakScriptDialogues(req.RawScript)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"lines":        lines,
			"lineCount":    len(lines),
			"skippedCount": skipped,
		})
	})

	// 7. Item 4: Built-in Pre-Selection All-in-One Short-Drama & TikTok Batch Downloader (3.1.0 aligned)
	handleDramaBatchDownload := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if mode == "server" && currentPrincipal(r) == nil {
			writeErr(w, http.StatusUnauthorized, "请先登录账号")
			return
		}
		var req struct {
			URLs           []string `json:"urls"`
			DramaName      string   `json:"dramaName"`
			OutputDir      string   `json:"outputDir"`
			StartEpisode   int      `json:"startEpisode"`
			AutoNumbering  bool     `json:"autoNumbering"`
			AudioOnly      bool     `json:"audioOnly"`
			Quality        string   `json:"quality"`
			ResolveOnly    bool     `json:"resolveOnly"`
			Titles         []string `json:"titles"`
			MediaPlatforms []string `json:"mediaPlatforms"`
			PlayURLs       []string `json:"playUrls"`
			DramaPages     []string `json:"dramaPages"`
			Directs        []bool   `json:"directs"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "下载参数格式无效")
			return
		}
		var cleanURLs []string
		for _, u := range req.URLs {
			u = strings.TrimSpace(u)
			if isHTTPURL(u) {
				cleanURLs = append(cleanURLs, u)
			} else {
				writeErr(w, http.StatusBadRequest, "无效的视频链接")
				return
			}
		}
		if len(cleanURLs) == 0 {
			writeErr(w, http.StatusBadRequest, "请至少输入一条有效的短剧或视频链接 (http/https)")
			return
		}

		outRoot := strings.TrimSpace(req.OutputDir)
		if mode == "server" || outRoot == "" {
			home, _ := os.UserHomeDir()
			if home != "" && mode != "server" {
				outRoot = filepath.Join(home, "Downloads", "HuahuaShortDramas")
			} else {
				outRoot = filepath.Join(os.TempDir(), "huahua-drama-downloads")
			}
		}
		if sub := sanitizeTikTokFileToken(req.DramaName); sub != "" {
			outRoot = filepath.Join(outRoot, sub)
		}
		if !req.ResolveOnly {
			if err := os.MkdirAll(outRoot, 0o755); err != nil {
				writeErr(w, http.StatusBadRequest, "无法创建保存目录: "+err.Error())
				return
			}
		}

		startEp := req.StartEpisode
		if startEp <= 0 {
			startEp = 1
		}
		audioOnly := req.AudioOnly || strings.EqualFold(strings.TrimSpace(req.Quality), "audio_only")
		ytDlpExe := resolveDramaDownloaderYtDlp()

		results := make([]tiktokDownloadItemResult, 0, len(cleanURLs))
		downloadedCount := 0
		for idx, videoURL := range cleanURLs {
			epNum := startEp + idx
			item := tiktokDownloadItemResult{
				Index:     idx + 1,
				SourceURL: videoURL,
			}

			prefix := fmt.Sprintf("EP%02d", epNum)
			if !req.AutoNumbering && len(cleanURLs) == 1 {
				prefix = "Drama"
			}

			plat := detectVideoPlatform(videoURL).Key
			ctx, proxyErr := videoContext(r.Context(), mode, plat)
			if proxyErr != nil {
				item.Status, item.Error, item.ErrorCode = "error", proxyErr.Error(), videoFailCode(proxyErr)
				results = append(results, item)
				continue
			}
			base := filepath.Join(outRoot, prefix)
			if idx < len(req.Titles) {
				if title := sanitizeTikTokFileToken(req.Titles[idx]); title != "" {
					base += "_" + title
				}
			}
			if !req.ResolveOnly && mode != "server" && idx < len(req.PlayURLs) && strings.HasPrefix(req.PlayURLs[idx], workerEpisode) {
				dst, size, err := saveWorkerEpisode(ctx, videoURL, req.PlayURLs[idx], base, audioOnly)
				if err != nil {
					item.Status, item.Error, item.ErrorCode = "error", err.Error(), videoFailCode(err)
				} else {
					item.Title, item.SavedPath, item.SizeBytes, item.Status = filepath.Base(dst), dst, size, "downloaded"
					downloadedCount++
				}
				results = append(results, item)
				continue
			}
			if !req.ResolveOnly {
				var dst string
				var size int64
				var saveErr error
				direct := mode != "server" && idx < len(req.Directs) && req.Directs[idx] && !audioOnly
				drama := mode != "server" && plat == "tiktok" && idx < len(req.PlayURLs) && validDramaMedia(req.PlayURLs[idx]) && !audioOnly
				media := videoURL
				if mode != "server" && idx < len(req.MediaPlatforms) && idx < len(req.Directs) && req.Directs[idx] && domesticReferer(req.MediaPlatforms[idx]) != "" {
					plat = req.MediaPlatforms[idx]
				}
				source := mode != "server" && idx < len(req.PlayURLs) && domesticReferer(plat) != "" && isHTTPURL(req.PlayURLs[idx])
				if source || drama {
					media = req.PlayURLs[idx]
				}
				if domesticReferer(plat) != "" {
					ctx = context.WithValue(ctx, mediaPlatformKey{}, plat)
				}
				shortDrama := mode != "server" && plat == "tiktok" && !audioOnly && idx < len(req.DramaPages) && req.DramaPages[idx] != ""
				if shortDrama {
					dst = availableMediaPath(base + ".mp4")
					play := ""
					if drama {
						play = media
					}
					size, saveErr = saveDramaEpisode(ctx, req.DramaPages[idx], videoURL, play, dst)
				} else if (direct || drama || source) && !audioOnly && !strings.Contains(strings.ToLower(media), ".m3u8") {
					dst = availableMediaPath(base + ".mp4")
					size, saveErr = downloadURLToFile(ctx, media, dst, drama)
				}
				if !shortDrama && (size == 0 || saveErr != nil) {
					target := videoURL
					if source && (audioOnly || strings.Contains(strings.ToLower(media), ".m3u8")) {
						target = media
					}
					dst, size, saveErr = saveWithYtDlp(ctx, ytDlpExe, target, base, audioOnly)
					if saveErr != nil && plat == "bilibili" && !audioOnly && !direct {
						if mp4, err := biliProgressive(ctx, videoURL); err == nil {
							dst = availableMediaPath(base + ".mp4")
							size, saveErr = downloadURLToFile(ctx, mp4, dst, false)
						}
					}
				}
				if saveErr == nil {
					item.Title, item.SavedPath, item.SizeBytes, item.Status = filepath.Base(dst), dst, size, "downloaded"
					downloadedCount++
					results = append(results, item)
					continue
				}
				if plat != "tiktok" || audioOnly || direct || shortDrama {
					item.Status, item.Error, item.ErrorCode = "error", saveErr.Error(), videoFailCode(saveErr)
					results = append(results, item)
					continue
				}
			} else if plat != "tiktok" {
				item.Status, item.Error = "error", "仅 TikTok 支持单独解析直链"
				results = append(results, item)
				continue
			}

			// Strategy B: Built-in HD no-watermark stream resolver
			directMP4, title, cover, rErr := resolveTikTokDirectViaPublicAPI(ctx, videoURL)
			if rErr != nil {
				item.Status = "error"
				item.Error = rErr.Error()
				results = append(results, item)
				continue
			}
			item.Title = firstNonEmpty(title, fmt.Sprintf("第%02d集", epNum))
			item.DirectURL = directMP4
			item.CoverURL = cover

			if req.ResolveOnly {
				item.Status = "resolved"
				results = append(results, item)
				continue
			}

			safeTitle := sanitizeTikTokFileToken(item.Title)
			fileName := prefix + ".mp4"
			if safeTitle != "" {
				fileName = fmt.Sprintf("%s_%s.mp4", prefix, safeTitle)
			}
			dstFile := availableMediaPath(filepath.Join(outRoot, fileName))
			sz, dErr := downloadURLToFile(ctx, directMP4, dstFile, false)
			if dErr != nil {
				item.Status = "error"
				item.Error = dErr.Error()
			} else {
				item.Status = "downloaded"
				item.SavedPath = dstFile
				item.SizeBytes = sz
				downloadedCount++
			}
			results = append(results, item)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"outputDir":       outRoot,
			"total":           len(cleanURLs),
			"downloadedCount": downloadedCount,
			"items":           results,
		})
	}
	mux.HandleFunc("/api/v1/creation/tiktok/download", handleDramaBatchDownload)
	mux.HandleFunc("/api/v1/creation/drama-downloader/download", handleDramaBatchDownload)
	mux.HandleFunc("/api/v1/creation/video/download", handleDramaBatchDownload)
	registerVideoScanRoutes(mux, mode)
	registerVideoProxy(mux, mode)
	registerVideoAccountRoutes(mux, mode)
	registerDramaProfileRoutes(mux)
}

func resolveDramaDownloaderYtDlp() string {
	if p := strings.TrimSpace(os.Getenv("HUAHUA_YTDLP")); p != "" {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	// 安装包自带：<安装目录>/tools/yt-dlp/yt-dlp.exe（与 core-engine.exe 同级的 tools 目录）
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, c := range []string{
			filepath.Join(dir, "tools", "tiktok-drama-downloader", "runtime", "yt-dlp", "yt-dlp.exe"),
			filepath.Join(dir, "tools", "yt-dlp", "yt-dlp.exe"),
			filepath.Join(dir, "..", "tools", "yt-dlp", "yt-dlp.exe"),
		} {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				return c
			}
		}
	}
	for _, exe := range []string{"yt-dlp", "yt-dlp.exe"} {
		if p, err := exec.LookPath(exe); err == nil {
			return p
		}
	}
	localApp := os.Getenv("LOCALAPPDATA")
	if localApp == "" {
		return ""
	}
	var candidates []string
	// Check saved 全能短剧视频下载器 3.1.0 / TikTokDramaDownloader path if present
	cfgPath := filepath.Join(localApp, "HuahuaToolboxV6", "config", "tiktok-downloader-path.txt")
	if raw, err := os.ReadFile(cfgPath); err == nil {
		exeOrDir := strings.Trim(strings.TrimSpace(string(raw)), `"`)
		if exeOrDir != "" {
			dir := exeOrDir
			if fi, stErr := os.Stat(exeOrDir); stErr == nil && !fi.IsDir() {
				dir = filepath.Dir(exeOrDir)
			}
			candidates = append(candidates,
				filepath.Join(dir, "resources", "bin", "yt-dlp.exe"),
				filepath.Join(dir, "resources", "yt-dlp.exe"),
				filepath.Join(dir, "bin", "yt-dlp.exe"),
				filepath.Join(dir, "yt-dlp.exe"),
			)
		}
	}
	for _, appFolder := range []string{"全能短剧视频下载器", "tiktok-drama-downloader", "TikTokDramaDownloader", "TikTok短剧下载器"} {
		appDir := filepath.Join(localApp, "Programs", appFolder)
		candidates = append(candidates,
			filepath.Join(appDir, "resources", "bin", "yt-dlp.exe"),
			filepath.Join(appDir, "resources", "yt-dlp.exe"),
			filepath.Join(appDir, "bin", "yt-dlp.exe"),
		)
	}
	candidates = append(candidates,
		filepath.Join(localApp, "HuahuaToolboxV6", "runtime", "yt-dlp", "yt-dlp.exe"),
		filepath.Join(localApp, "HuahuaToolboxV6", "runtime", "ffmpeg", "yt-dlp.exe"),
	)
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}
