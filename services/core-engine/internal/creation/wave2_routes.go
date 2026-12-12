package creation

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RegisterWave2CreationRoutes wires all R6 Wave 2 real-kernel creation endpoints onto mux.
// Intended for single-line hookup in cmd/core-engine by R-INT2:
//
//	createSvc.RegisterWave2CreationRoutes(mux, authWrap)
//
// Routes registered:
//  1. VSR Subtitle Removal:
//     - GET  /api/v1/creation/vsr/probe
//     - POST /api/v1/creation/vsr/link
//     - POST /api/v1/creation/vsr/launch
//  2. Real 26,942+ Audio/SFX Library + Cloud Shared Library + Jianying Direct Connect + HTTP 206 Range Stream:
//     - GET  /api/v1/creation/audio-library/v2
//     - GET  /api/v1/creation/audio-library/stream-v2/{id}
//     - POST /api/v1/creation/audio-library/scan-folder
//     - POST /api/v1/creation/audio-library/reload
//     - GET/POST /api/v1/creation/audio-library/cues
//     - POST /api/v1/creation/audio-library/copy-to-dir
//     - GET  /api/v1/creation/audio-library/cloud
//     - POST /api/v1/creation/audio-library/cloud/upload
//     - POST /api/v1/creation/audio-library/cloud/push-local
//     - GET  /api/v1/creation/audio-library/cloud/stream/{id}
//     - GET  /api/v1/creation/audio-library/cloud/download/{id}
//     - DELETE /api/v1/creation/audio-library/cloud/{id}
//     - POST /api/v1/creation/audio-library/match-trending
//     - GET  /api/v1/creation/audio-library/jianying/drafts
//     - POST /api/v1/creation/audio-library/jianying/insert
//     - POST /api/v1/creation/audio-library/jianying/launch
//  3. Real 27-file Combat Prompt & 38-file BGM Recommender + Skill ZIP Export & Local Install:
//     - GET  /api/v1/creation/skills/combat/library
//     - POST /api/v1/creation/skills/combat/invoke
//     - GET  /api/v1/creation/skills/bgm/library
//     - POST /api/v1/creation/skills/bgm/invoke
//     - GET/POST /api/v1/creation/skills/export-zip
//     - POST /api/v1/creation/skills/install
//  4. AI Manga Assistant 23-file Chrome MV3 Extension Status:
//     - GET  /api/v1/creation/manga/extension-status
//  5. Real Adobe Photoshop Detection + Silent ExtendScript .jsx Batch Cover Engine:
//     - GET  /api/v1/creation/covers/photoshop/probe
//     - POST /api/v1/creation/covers/photoshop/batch
//     - GET  /api/v1/creation/covers/photoshop/job
//     - POST /api/v1/creation/covers/photoshop/save-jsx
//  6. Original 55KB Copywriting Extractor State Machine + Multi-Format Export (.docx/.txt/.srt):
//     - POST /api/v1/creation/copywriting/read-file
//     - POST /api/v1/creation/copywriting/extract
//     - POST /api/v1/creation/copywriting/export
func (s *Service) RegisterWave2CreationRoutes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		if authWrap == nil {
			return h
		}
		return authWrap(h)
	}

	writeJSONResp := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}

	writeCreationErr := func(w http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, ErrCreationForbidden):
			writeJSONResp(w, http.StatusForbidden, map[string]any{"error": err.Error()})
		case errors.Is(err, ErrCreationNotFound):
			writeJSONResp(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		default:
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		}
	}

	// =========================================================================
	// 1. VSR AI Subtitle Removal Probe / Link / Standalone Launch
	// =========================================================================
	mux.HandleFunc("/api/v1/creation/vsr/probe", wrap(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, s.ProbeVSRRuntime())
	}))

	mux.HandleFunc("/api/v1/creation/vsr/link", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "VSR 挂载请求格式无效"})
			return
		}
		probe, err := s.LinkVSRPath(req.Path)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, probe)
	}))

	mux.HandleFunc("/api/v1/creation/vsr/launch", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		res, err := s.LaunchVSRStandalone()
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/creation/vsr/install", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			Variant   string `json:"variant"`
			TargetDir string `json:"targetDir"`
			Cancel    bool   `json:"cancel"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
		if req.Cancel {
			writeJSONResp(w, http.StatusOK, s.CancelVSRInstall())
			return
		}
		st, err := s.StartVSRInstall(req.Variant, req.TargetDir)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/v1/creation/vsr/install/status", wrap(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, s.VSRInstallState())
	}))

	mux.HandleFunc("/api/v1/creation/vsr/run", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req VSRRunRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "请求格式无效"})
			return
		}
		job, err := s.StartVSRJob(req)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"job": job})
	}))

	mux.HandleFunc("/api/v1/creation/vsr/job", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete || (r.Method == http.MethodPost && r.URL.Query().Get("cancel") == "1") {
			writeJSONResp(w, http.StatusOK, map[string]any{"job": s.CancelVSRJob()})
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"job": s.VSRJobState()})
	}))

	mux.HandleFunc("/api/v1/creation/vsr/presets", wrap(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, map[string]any{"presets": VSRPresets, "current": s.CurrentVSRPreset()})
	}))

	mux.HandleFunc("/api/v1/creation/vsr/preset", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			PresetID string `json:"presetId"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "请求格式无效"})
			return
		}
		res, err := s.ApplyVSRPreset(req.PresetID)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	// =========================================================================
	// 2. Real 26,942+ Audio Library, HTTP 206 Range Stream, Scan & Cues
	// =========================================================================
	mux.HandleFunc("/api/v1/creation/audio-library/v2", wrap(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		pageSize, _ := strconv.Atoi(q.Get("pageSize"))
		minDur, _ := strconv.ParseFloat(q.Get("minDuration"), 64)
		maxDur, _ := strconv.ParseFloat(q.Get("maxDuration"), 64)
		minBPM, _ := strconv.Atoi(q.Get("minBpm"))
		maxBPM, _ := strconv.Atoi(q.Get("maxBpm"))
		res := s.QueryAudioLibraryPaged(AudioQueryOptions{
			Query:       q.Get("q"),
			Kind:        q.Get("kind"),
			Category:    q.Get("category"),
			Extension:   q.Get("ext"),
			MinDuration: minDur,
			MaxDuration: maxDur,
			MinBPM:      minBPM,
			MaxBPM:      maxBPM,
			Page:        page,
			PageSize:    pageSize,
		})
		writeJSONResp(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/stream-v2/", wrap(func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/creation/audio-library/stream-v2/")
		if err := s.ServeLibraryAudioStream(w, r, rawID); err != nil {
			writeCreationErr(w, err)
		}
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/scan-folder", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			FolderPath string `json:"folderPath"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "音效文件夹参数无效"})
			return
		}
		res, err := s.ScanLocalAudioFolder(req.FolderPath)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/reload", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "meta": s.ReloadAudioLibrary()})
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/mirror-config", wrap(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSONResp(w, http.StatusOK, map[string]any{
				"ok":     true,
				"config": s.GetAudioMirrorConfig(),
			})
		case http.MethodPost, http.MethodPut:
			var in AudioMirrorConfig
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "曲库镜像配置格式无效"})
				return
			}
			saved, err := s.SaveAudioMirrorConfig(in)
			if err != nil {
				writeCreationErr(w, err)
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "config": saved})
		default:
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET, POST or PUT required"})
		}
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/export-index", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		raw, _, err := s.ExportAudioIndexBytes()
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=120")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("/api/v1/creation/audio-library/sync-from-cloud", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			ServerURL string `json:"serverUrl"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
		res, err := s.SyncAudioIndexFromCloud(r.Context(), req.ServerURL)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/cues", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req struct {
				TrackID string    `json:"trackId"`
				Points  []float64 `json:"points"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "Cue 点参数无效"})
				return
			}
			pts, err := s.SaveAudioCues(req.TrackID, req.Points)
			if err != nil {
				writeCreationErr(w, err)
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{"trackId": req.TrackID, "points": pts})
			return
		}
		trackID := r.URL.Query().Get("trackId")
		writeJSONResp(w, http.StatusOK, map[string]any{
			"trackId": trackID,
			"points":  s.GetAudioCues(trackID),
		})
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/copy-to-dir", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			TrackID   string `json:"trackId"`
			TargetDir string `json:"targetDir"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "复制音频参数无效"})
			return
		}
		res, err := s.CopyAudioToDir(req.TrackID, req.TargetDir)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	// 2b. Cloud Shared Audio Library (upload / push-local / stream / download / delete / trending matcher)
	actorFromReq := func(r *http.Request) (uid, uname, role string) {
		uid = strings.TrimSpace(r.Header.Get("X-Huahua-User-Id"))
		uname = strings.TrimSpace(r.Header.Get("X-Huahua-Username"))
		role = strings.TrimSpace(r.Header.Get("X-Huahua-User-Role"))
		if uid == "" && s.mode == "local" {
			uid = "local-admin"
		}
		if uname == "" {
			uname = uid
		}
		if role == "" && s.mode == "local" && uid == "local-admin" {
			role = "admin"
		}
		return uid, uname, role
	}

	handleCloudQuery := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		pageSize, _ := strconv.Atoi(q.Get("pageSize"))
		uid, _, role := actorFromReq(r)
		if s.mode == "local" && (uid == "" || uid == "local-admin") {
			if qUID := strings.TrimSpace(q.Get("userId")); qUID != "" {
				uid = qUID
			}
		}
		isAdmin := strings.EqualFold(role, "admin") && !(s.mode == "local" && uid != "local-admin" && strings.TrimSpace(r.Header.Get("X-Huahua-User-Role")) == "")
		res := s.QueryCloudAudio(CloudAudioQueryOptions{
			Query:        q.Get("q"),
			Kind:         q.Get("kind"),
			Category:     q.Get("category"),
			Market:       q.Get("market"),
			Sort:         q.Get("sort"),
			Page:         page,
			PageSize:     pageSize,
			CallerUserID: uid,
			IsAdmin:      isAdmin,
		})
		writeJSONResp(w, http.StatusOK, res)
	}

	mux.HandleFunc("/api/v1/creation/audio-library/cloud", wrap(handleCloudQuery))

	mux.HandleFunc("/api/v1/creation/audio-library/cloud/upload", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxCloudAudioUploadBytes+(2<<20))
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "解析上传音频表单失败（单文件上限 50MB）：" + err.Error()})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "缺少音频文件字段 file"})
			return
		}
		defer f.Close()

		uid, uname, _ := actorFromReq(r)
		if formUID := strings.TrimSpace(r.FormValue("userId")); formUID != "" && (uid == "" || (s.mode == "local" && uid == "local-admin")) {
			uid = formUID
			if uname == "" || uname == "local-admin" {
				uname = formUID
			}
		}
		if formName := strings.TrimSpace(r.FormValue("uploadedByName")); formName != "" && (uname == "" || uname == "local-admin") {
			uname = formName
		}
		bpm, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("bpm")))
		var tags []string
		rawTags := strings.TrimSpace(r.FormValue("tags"))
		if strings.HasPrefix(rawTags, "[") {
			_ = json.Unmarshal([]byte(rawTags), &tags)
		} else if rawTags != "" {
			tags = []string{rawTags}
		}
		vis := strings.TrimSpace(r.FormValue("visibility"))
		if vis == "" {
			vis = strings.TrimSpace(r.URL.Query().Get("visibility"))
		}

		track, dedup, err := s.UploadCloudAudioFromReader(r.Context(), uid, uname, hdr.Filename, f, CloudAudioUploadMeta{
			Title:      r.FormValue("title"),
			Artist:     r.FormValue("artist"),
			Kind:       r.FormValue("kind"),
			Category:   r.FormValue("category"),
			Market:     r.FormValue("market"),
			DramaRef:   r.FormValue("dramaRef"),
			BPM:        bpm,
			Tags:       tags,
			Visibility: vis,
		})
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		msg := "已上传并共享至云端音乐音效库"
		if track != nil && track.Visibility == "local" {
			msg = "已上传并保存至个人私存云端曲库"
		}
		if dedup {
			msg = "云端曲库已存在相同音频（SHA-256 秒传去重）"
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":           true,
			"deduplicated": dedup,
			"message":      msg,
			"track":        track,
		})
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/cloud/push-local", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req CloudPushLocalRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "推送本地音轨参数无效"})
			return
		}
		if strings.TrimSpace(req.Visibility) == "" {
			req.Visibility = strings.TrimSpace(r.URL.Query().Get("visibility"))
		}
		uid, uname, _ := actorFromReq(r)
		track, dedup, err := s.PushLocalAudioToCloud(r.Context(), uid, uname, req)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		msg := "已将本地音轨上传共享到云端曲库"
		if track != nil && track.Visibility == "local" {
			msg = "已将本地音轨上传至个人私存云端曲库"
		}
		if dedup {
			msg = "云端曲库已存在完全相同的音轨（SHA-256 去重命中）"
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":           true,
			"deduplicated": dedup,
			"message":      msg,
			"track":        track,
		})
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/cloud/sync-daily", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			MaxTracks int      `json:"maxTracks"`
			Terms     []string `json:"terms"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
		uid, uname, _ := actorFromReq(r)
		res, err := s.SyncDailyCuratedToCloud(r.Context(), uid, uname, req.MaxTracks, req.Terms)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/cloud/stream/", wrap(func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/creation/audio-library/cloud/stream/")
		if err := s.ServeCloudAudioStream(w, r, rawID); err != nil {
			writeCreationErr(w, err)
		}
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/cloud/download/", wrap(func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/creation/audio-library/cloud/download/")
		if err := s.ServeCloudAudioDownload(w, r, rawID); err != nil {
			writeCreationErr(w, err)
		}
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/cloud/", wrap(func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/creation/audio-library/cloud/")
		if rawID == "" && r.Method == http.MethodGet {
			handleCloudQuery(w, r)
			return
		}
		if r.Method != http.MethodDelete {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "DELETE required"})
			return
		}
		uid, _, role := actorFromReq(r)
		if err := s.DeleteCloudAudio(uid, role, rawID); err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "deletedId": rawID})
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/match-trending", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			Items []TrendingMatchInput `json:"items"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "热门音乐匹配参数无效"})
			return
		}
		uid, _, role := actorFromReq(r)
		isAdmin := strings.EqualFold(role, "admin")
		writeJSONResp(w, http.StatusOK, map[string]any{
			"ok":      true,
			"matches": s.MatchTrendingTracksForActor(req.Items, uid, isAdmin),
		})
	}))

	// 2c. True Deep Integration with Jianying Pro Drafts (Lossless Raw JSON!)
	mux.HandleFunc("/api/v1/creation/audio-library/jianying/drafts", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "GET required"})
			return
		}
		customRoot := r.URL.Query().Get("draftsRoot")
		writeJSONResp(w, http.StatusOK, s.DiscoverJianyingDrafts(customRoot))
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/jianying/insert", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req JianyingInsertAudioRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "写入剪映草稿参数无效"})
			return
		}
		res, err := s.InsertAudioIntoJianyingDraft(r.Context(), req)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/creation/audio-library/jianying/launch", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		res, err := s.LaunchJianyingForAudio()
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	// =========================================================================
	// 3. Real 27-file Combat Prompt, 38-file BGM Skill, ZIP Export & Install
	// =========================================================================
	mux.HandleFunc("/api/v1/creation/skills/combat/library", wrap(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, s.GetCombatLibrary())
	}))

	mux.HandleFunc("/api/v1/creation/skills/combat/invoke", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req CombatPromptRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "打戏 Skill 调用参数无效"})
			return
		}
		inv, techName, techRel, err := s.BuildCombatSkillInvocation(req)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"invocation":           inv,
			"matchedTechnique":     techName,
			"matchedTechniqueFile": techRel,
		})
	}))

	mux.HandleFunc("/api/v1/creation/skills/bgm/library", wrap(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, s.GetBgmLibrary())
	}))

	mux.HandleFunc("/api/v1/creation/skills/bgm/invoke", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req BGMRecommendRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "BGM Skill 调用参数无效"})
			return
		}
		inv, err := s.BuildBgmSkillInvocation(req)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"invocation": inv})
	}))

	mux.HandleFunc("/api/v1/creation/skills/export-zip", wrap(func(w http.ResponseWriter, r *http.Request) {
		skillID := r.URL.Query().Get("skill")
		savePath := ""
		if r.Method == http.MethodPost {
			var req struct {
				Skill    string `json:"skill"`
				SavePath string `json:"savePath"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			if req.Skill != "" {
				skillID = req.Skill
			}
			savePath = req.SavePath
		}
		data, fileName, count, savedTo, err := s.ExportSkillZip(skillID, savePath)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		if savedTo != "" {
			writeJSONResp(w, http.StatusOK, map[string]any{
				"ok":        true,
				"savedPath": savedTo,
				"fileName":  fileName,
				"fileCount": count,
				"sizeBytes": len(data),
			})
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		_, _ = w.Write(data)
	}))

	mux.HandleFunc("/api/v1/creation/skills/install", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			Skill           string   `json:"skill"`
			Platforms       []string `json:"platforms"`
			CustomTargetDir string   `json:"customTargetDir"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "Skill 安装参数无效"})
			return
		}
		res, err := s.InstallSkillToPlatforms(req.Skill, req.Platforms, req.CustomTargetDir)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, res)
	}))

	// =========================================================================
	// 4. AI Manga Assistant 23-file Chrome MV3 Extension Status
	// =========================================================================
	mux.HandleFunc("/api/v1/creation/manga/extension-status", wrap(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, s.GetMangaExtensionStatus())
	}))

	// =========================================================================
	// 5. Adobe Photoshop Probe + Silent ExtendScript .jsx Batch Cover Engine
	// =========================================================================
	mux.HandleFunc("/api/v1/creation/covers/photoshop/probe", wrap(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusOK, s.DetectPhotoshop(r.URL.Query().Get("path")))
	}))

	mux.HandleFunc("/api/v1/creation/covers/photoshop/batch", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req PhotoshopBatchRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "Photoshop 批量封面参数无效"})
			return
		}
		job, err := s.StartPhotoshopCoverBatch(req)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"job": job})
	}))

	mux.HandleFunc("/api/v1/creation/covers/photoshop/job", wrap(func(w http.ResponseWriter, r *http.Request) {
		job, err := s.GetCoverBatchJob(r.URL.Query().Get("jobId"))
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"job": job})
	}))

	mux.HandleFunc("/api/v1/creation/covers/photoshop/save-jsx", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		if s.mode == "server" {
			writeCreationErr(w, fmt.Errorf("%w: 云端模式不支持写入宿主机文件", ErrCreationForbidden))
			return
		}
		var req struct {
			SavePath string                `json:"savePath"`
			Batch    PhotoshopBatchRequest `json:"batch"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "保存 JSX 参数无效"})
			return
		}
		savePath := strings.TrimSpace(strings.Trim(req.SavePath, `"`))
		if savePath == "" {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "请指定 .jsx 保存路径"})
			return
		}
		if !strings.HasSuffix(strings.ToLower(savePath), ".jsx") {
			savePath += ".jsx"
		}
		jsx := BuildSilentPhotoshopBatchJSX(req.Batch)
		if err := os.MkdirAll(filepath.Dir(savePath), 0o755); err != nil {
			writeCreationErr(w, err)
			return
		}
		bomData := append([]byte{0xEF, 0xBB, 0xBF}, []byte(jsx)...)
		if err := os.WriteFile(savePath, bomData, 0o644); err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{"ok": true, "savedPath": savePath, "jsxScript": jsx})
	}))

	// =========================================================================
	// 6. Original 55KB Copywriting Extractor + Multi-Format Export
	// =========================================================================
	mux.HandleFunc("/api/v1/creation/copywriting/read-file", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if strings.Contains(ct, "multipart/form-data") {
			r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "读取上传剧本失败: " + err.Error()})
				return
			}
			f, hdr, err := r.FormFile("file")
			if err != nil {
				writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "缺少上传文件字段 file"})
				return
			}
			defer f.Close()
			raw, err := io.ReadAll(io.LimitReader(f, 30<<20))
			if err != nil {
				writeCreationErr(w, err)
				return
			}
			text, enc, err := DecodeScriptBytes(hdr.Filename, raw)
			if err != nil {
				writeCreationErr(w, err)
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{
				"title":    strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename)),
				"text":     text,
				"encoding": enc,
			})
			return
		}

		if s.mode == "server" {
			writeCreationErr(w, fmt.Errorf("%w: 云端多租户模式请使用文件上传，不允许读取宿主机绝对路径", ErrCreationForbidden))
			return
		}
		var req struct {
			FilePath string `json:"filePath"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "读取文件路径参数无效"})
			return
		}
		title, text, enc, err := ReadScriptFileFromDisk(req.FilePath)
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		writeJSONResp(w, http.StatusOK, map[string]any{
			"title":    title,
			"text":     text,
			"encoding": enc,
			"filePath": filepath.Clean(strings.Trim(req.FilePath, `"`)),
		})
	}))

	mux.HandleFunc("/api/v1/creation/copywriting/extract", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			Title     string `json:"title"`
			InputText string `json:"inputText"`
			FilePath  string `json:"filePath,omitempty"`
			Lang      string `json:"lang,omitempty"`
			MaxLen    int    `json:"maxLen,omitempty"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "剧本提取请求格式无效"})
			return
		}
		text := req.InputText
		title := req.Title
		enc := ""
		if strings.TrimSpace(text) == "" && strings.TrimSpace(req.FilePath) != "" {
			if s.mode == "server" {
				writeCreationErr(w, fmt.Errorf("%w: 云端模式不允许直接读取宿主机路径", ErrCreationForbidden))
				return
			}
			ft, ftText, ftEnc, err := ReadScriptFileFromDisk(req.FilePath)
			if err != nil {
				writeCreationErr(w, err)
				return
			}
			text = ftText
			enc = ftEnc
			if strings.TrimSpace(title) == "" {
				title = ft
			}
		}
		res, err := ExtractCopywritingWithOptions(title, text, CopywritingOptions{Lang: req.Lang, MaxLen: req.MaxLen})
		if err != nil {
			writeCreationErr(w, err)
			return
		}
		res.DetectedEncoding = enc
		writeJSONResp(w, http.StatusOK, res)
	}))

	mux.HandleFunc("/api/v1/creation/copywriting/export", wrap(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			Format   string                   `json:"format"` // docx | txt | srt
			Title    string                   `json:"title"`
			Lines    []string                 `json:"lines"`
			Text     string                   `json:"text"`
			Items    []CopywritingExtractItem `json:"items"`
			SavePath string                   `json:"savePath,omitempty"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "文案导出参数无效"})
			return
		}
		format := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(req.Format), "."))
		if format == "" {
			format = "docx"
		}
		lines := req.Lines
		if len(lines) == 0 && strings.TrimSpace(req.Text) != "" {
			lines = strings.Split(normalizeNewlines(req.Text), "\n")
		}

		var raw []byte
		var contentType string
		var ext string
		var err error

		switch format {
		case "docx":
			if len(req.Items) > 0 {
				raw, err = BuildStructuredDialogueDocx(req.Title, req.Items)
			} else {
				raw, err = BuildDocxBytes(req.Title, "花花工具箱 6.0 · 55KB 文案精准提取导出稿", lines)
			}
			contentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
			ext = ".docx"
		case "srt":
			raw = []byte("\uFEFF" + BuildCopywritingSRT(lines))
			contentType = "application/x-subrip; charset=utf-8"
			ext = ".srt"
		case "txt":
			txt := req.Text
			if strings.TrimSpace(txt) == "" {
				txt = strings.Join(lines, "\n")
			}
			raw = []byte("\uFEFF" + txt)
			contentType = "text/plain; charset=utf-8"
			ext = ".txt"
		default:
			writeJSONResp(w, http.StatusBadRequest, map[string]any{"error": "不支持的导出格式（支持 docx / txt / srt）"})
			return
		}
		if err != nil {
			writeCreationErr(w, err)
			return
		}

		if savePath := strings.TrimSpace(strings.Trim(req.SavePath, `"`)); savePath != "" {
			if s.mode == "server" {
				writeCreationErr(w, fmt.Errorf("%w: 云端模式不允许直接写入宿主机路径", ErrCreationForbidden))
				return
			}
			if !strings.HasSuffix(strings.ToLower(savePath), ext) {
				savePath += ext
			}
			if err := os.MkdirAll(filepath.Dir(savePath), 0o755); err != nil {
				writeCreationErr(w, err)
				return
			}
			if err := os.WriteFile(savePath, raw, 0o644); err != nil {
				writeCreationErr(w, err)
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{
				"ok":        true,
				"savedPath": savePath,
				"format":    format,
				"sizeBytes": len(raw),
			})
			return
		}

		safeFile := sanitizeJSXFilePrefix(defaultStrC(req.Title, "huahua_copywriting")) + ext
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeFile))
		_, _ = w.Write(raw)
	}))
}
