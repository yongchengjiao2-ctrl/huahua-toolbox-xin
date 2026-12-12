package main

import (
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
	"huahua-toolbox/core-engine/internal/runtimehub"
)

type tiktokDownloadItemResult struct {
	Index      int    `json:"index"`
	SourceURL  string `json:"sourceUrl"`
	Title      string `json:"title"`
	SavedPath  string `json:"savedPath,omitempty"`
	SizeBytes  int64  `json:"sizeBytes,omitempty"`
	Status     string `json:"status"` // "downloaded" | "resolved" | "error"
	DirectURL  string `json:"directUrl,omitempty"`
	CoverURL   string `json:"coverUrl,omitempty"`
	Error      string `json:"error,omitempty"`
}

func resolveTikTokDirectViaPublicAPI(ctx context.Context, rawVideoURL string) (directMP4, title, cover string, err error) {
	apiEndpoint := "https://www.tikwm.com/api/?hd=1&url=" + url.QueryEscape(strings.TrimSpace(rawVideoURL))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiEndpoint, nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126.0.0.0 Safari/537.36")
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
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

func downloadURLToFile(ctx context.Context, streamURL, dstPath string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126.0.0.0 Safari/537.36")
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("视频流下载返回 HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return 0, err
	}
	tmp := dstPath + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(resp.Body, 800<<20))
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
			URLs          []string `json:"urls"`
			DramaName     string   `json:"dramaName"`
			OutputDir     string   `json:"outputDir"`
			StartEpisode  int      `json:"startEpisode"`
			AutoNumbering bool     `json:"autoNumbering"`
			AudioOnly     bool     `json:"audioOnly"`
			Quality       string   `json:"quality"`
			ResolveOnly   bool     `json:"resolveOnly"`
			Titles        []string `json:"titles"`
			Directs       []bool   `json:"directs"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "下载参数格式无效")
			return
		}
		var cleanURLs []string
		for _, u := range req.URLs {
			u = strings.TrimSpace(u)
			if u != "" && (strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) {
				cleanURLs = append(cleanURLs, u)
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

			// 红果等平台扫描出的直链：直接保存，不经过下载组件
			if mode != "server" && idx < len(req.Directs) && req.Directs[idx] && !req.ResolveOnly {
				name := prefix + ".mp4"
				if idx < len(req.Titles) {
					if t := sanitizeTikTokFileToken(req.Titles[idx]); t != "" {
						name = prefix + "_" + t + ".mp4"
					}
				}
				dst := filepath.Join(outRoot, name)
				if sz, dErr := downloadURLToFile(r.Context(), videoURL, dst); dErr != nil {
					item.Status = "error"
					item.Error = "下载失败：" + dErr.Error()
				} else {
					item.Title, item.SavedPath, item.SizeBytes, item.Status = name, dst, sz, "downloaded"
					downloadedCount++
				}
				results = append(results, item)
				continue
			}

			// Strategy A: Use local or 全能短剧视频下载器 3.1.0 bundled yt-dlp (supports multi-platform short dramas & TikTok)
			if ytDlpExe != "" && !req.ResolveOnly {
				ext := ".mp4"
				if audioOnly {
					ext = ".mp3"
				}
				nameTail := fmt.Sprintf("%d", time.Now().Unix()%100000)
				if idx < len(req.Titles) {
					if t := sanitizeTikTokFileToken(req.Titles[idx]); t != "" {
						nameTail = t
					}
				}
				outPattern := filepath.Join(outRoot, prefix+"_"+nameTail+ext)
				args := []string{"--no-playlist"}
				cookieArgs, cleanupCookies := ytdlpCookieArgs(detectVideoPlatform(videoURL).Key)
				args = append(args, cookieArgs...)
				if ff, _, ok := runtimehub.ResolveFFmpegPath(); ok && ff != "" {
					args = append(args, "--ffmpeg-location", ff)
				}
				if audioOnly {
					args = append(args, "-x", "--audio-format", "mp3", "-o", outPattern, videoURL)
				} else {
					args = append(args, "--merge-output-format", "mp4", "-o", outPattern, videoURL)
				}
				cmdCtx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
				cmd := exec.CommandContext(cmdCtx, ytDlpExe, args...)
				_, yErr := cmd.CombinedOutput()
				cancel()
				cleanupCookies()
				if yErr == nil {
					if fi, stErr := os.Stat(outPattern); stErr == nil && fi.Size() > 0 {
						item.Title = filepath.Base(outPattern)
						item.SavedPath = outPattern
						item.SizeBytes = fi.Size()
						item.Status = "downloaded"
						downloadedCount++
						results = append(results, item)
						continue
					}
				}
			}

			// Strategy B: Built-in HD no-watermark stream resolver
			directMP4, title, cover, rErr := resolveTikTokDirectViaPublicAPI(r.Context(), videoURL)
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
			dstFile := filepath.Join(outRoot, fileName)
			sz, dErr := downloadURLToFile(r.Context(), directMP4, dstFile)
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
	registerVideoAccountRoutes(mux, mode)
	registerDramaProfileRoutes(mux)
}

func resolveDramaDownloaderYtDlp() string {
	if p := strings.TrimSpace(os.Getenv("HUAHUA_YTDLP")); p != "" {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("yt-dlp"); err == nil && p != "" {
		return p
	}
	if p, err := exec.LookPath("yt-dlp.exe"); err == nil && p != "" {
		return p
	}
	// 安装包自带：<安装目录>/tools/yt-dlp/yt-dlp.exe（与 core-engine.exe 同级的 tools 目录）
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, c := range []string{
			filepath.Join(dir, "tools", "yt-dlp", "yt-dlp.exe"),
			filepath.Join(dir, "..", "tools", "yt-dlp", "yt-dlp.exe"),
		} {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				return c
			}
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

