package assistant831

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// SetActorResolver allows cmd/core-engine to optionally bind a custom request->userID resolver.
func (s *Service) SetActorResolver(fn func(*http.Request) string) {
	s.mu.Lock()
	s.actorResolver = fn
	s.mu.Unlock()
}

func (s *Service) resolveActorUserID(r *http.Request) string {
	s.mu.RLock()
	fn := s.actorResolver
	mode := s.mode
	s.mu.RUnlock()
	if fn != nil {
		if uid := strings.TrimSpace(fn(r)); uid != "" {
			return uid
		}
	}
	// If authWrap already verified a Bearer JWT, extract userId claim for multi-tenant vault isolation.
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
		tok := strings.TrimSpace(authHdr[7:])
		if parts := strings.Split(tok, "."); len(parts) == 3 {
			if payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
				var claims struct {
					UserID string `json:"userId"`
					Sub    string `json:"sub"`
				}
				if json.Unmarshal(payloadBytes, &claims) == nil {
					if id := firstNonEmpty(claims.UserID, claims.Sub); id != "" {
						return id
					}
				}
			}
		}
	}
	if mode == "server" {
		return ""
	}
	return "local-admin"
}

func writeRemoteJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeRemoteErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	errCode := ""
	var net831Err *Network831Error
	switch {
	case errors.As(err, &net831Err):
		status = http.StatusBadGateway
		errCode = net831Err.Code
	case errors.Is(err, ErrSessionExpired):
		status = http.StatusUnauthorized
		errCode = ErrorCodeSessionExpired
	case errors.Is(err, ErrForbidden):
		status = http.StatusForbidden
		errCode = "FORBIDDEN"
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
		errCode = "NOT_FOUND"
	case errors.Is(err, ErrBatchRunning):
		status = http.StatusConflict
		errCode = "BATCH_RUNNING"
	case errors.Is(err, ErrTemplateUnsupported):
		status = http.StatusBadRequest
		errCode = "TEMPLATE_UNSUPPORTED"
	case errors.Is(err, ErrInvalidInput):
		status = http.StatusBadRequest
		errCode = "INVALID_INPUT"
	case errors.Is(err, ErrUpstreamError):
		status = http.StatusBadGateway
		errCode = ErrorCodeUpstreamError
	}
	writeRemoteJSON(w, status, map[string]any{
		"ok":        false,
		"error":     err.Error(),
		"errorCode": errCode,
	})
}

func setSafeAttachmentHeader(w http.ResponseWriter, fileName string) {
	safe := sanitizeFSName(fileName)
	encoded := url.PathEscape(safe)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, safe, encoded))
}

// RegisterRemote831Routes mounts all real w2.831xz.com session & 6-tool remote action routes onto mux.
// Designed for 1-line mounting in cmd/core-engine: a831Svc.RegisterRemote831Routes(mux, authWrap).
func (s *Service) RegisterRemote831Routes(mux *http.ServeMux, authWrap func(http.HandlerFunc) http.HandlerFunc) {
	if mux == nil {
		return
	}
	wrap := func(h http.HandlerFunc) http.HandlerFunc {
		if authWrap != nil {
			return authWrap(h)
		}
		return h
	}
	handle := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, wrap(h))
	}

	// ---- Session Vault ----
	handle("/api/v1/831/session/sync", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req SyncSessionRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 登录态同步 JSON 无效", ErrInvalidInput))
			return
		}
		uid := s.resolveActorUserID(r)
		prefOrigin := setPreferred831Origin(s, uid, req.BaseURL)
		info, err := s.SyncSession(r.Context(), uid, req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		if prefOrigin != "" && is831DomainOrigin(info.BaseURL) {
			info.BaseURL = prefOrigin
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "session": info})
	})

	handle("/api/v1/831/session/status", func(w http.ResponseWriter, r *http.Request) {
		verify := r.URL.Query().Get("verify") == "1" || strings.EqualFold(r.URL.Query().Get("verify"), "true")
		uid := s.resolveActorUserID(r)
		info := s.GetSessionStatus(r.Context(), uid, verify)
		if is831DomainOrigin(info.BaseURL) {
			if pref := getPreferred831Origin(s, uid); pref != "" {
				info.BaseURL = pref
			} else if !info.Connected {
				info.BaseURL = Primary831Origin
			}
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "session": info})
	})

	handle("/api/v1/831/session/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		uid := s.resolveActorUserID(r)
		clearPreferred831Origin(s, uid)
		s.ClearSession(uid)
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// ---- Remote Works / Chapters / Viewer ----
	handle("/api/v1/831/remote/works", func(w http.ResponseWriter, r *http.Request) {
		works, err := s.ListRemoteWorks(r.Context(), s.resolveActorUserID(r))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "works": works})
	})

	handle("/api/v1/831/remote/chapters", func(w http.ResponseWriter, r *http.Request) {
		cid := strings.TrimSpace(r.URL.Query().Get("creationId"))
		chapters, err := s.ListRemoteChapters(r.Context(), s.resolveActorUserID(r), cid)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "chapters": chapters})
	})

	handle("/api/v1/831/remote/chapter-detail", func(w http.ResponseWriter, r *http.Request) {
		chid := strings.TrimSpace(r.URL.Query().Get("chapterId"))
		view, err := s.GetRemoteChapterWithShots(r.Context(), s.resolveActorUserID(r), chid)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "view": view})
	})

	// ---- Real Episode Video Download ----
	handle("/api/v1/831/remote/episodes/chapters", func(w http.ResponseWriter, r *http.Request) {
		var req StartRemoteEpisodeDownloadReq
		if r.Method == http.MethodPost {
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				writeRemoteErr(w, fmt.Errorf("%w: 参数格式无效", ErrInvalidInput))
				return
			}
		} else if r.Method == http.MethodGet {
			req.CreationID = strings.TrimSpace(r.URL.Query().Get("creationId"))
		} else {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST or GET required"})
			return
		}
		items, _, summaries, err := s.ScanRemoteEpisodeVideosWithSummaries(
			r.Context(),
			s.resolveActorUserID(r),
			req.CreationID,
			req.StartChapter,
			req.EndChapter,
			req.ChapterIDs,
			req.SelectedChapters,
		)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		totalReady := 0
		totalShots := 0
		for _, ch := range summaries {
			totalReady += ch.ReadyCount
			totalShots += ch.TotalCount
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"chapters":        summaries,
			"videos":          items,
			"totalReadyCount": totalReady,
			"totalShotCount":  totalShots,
		})
	})

	handle("/api/v1/831/remote/episodes/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req StartRemoteEpisodeDownloadReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 参数格式无效", ErrInvalidInput))
			return
		}
		items, rawChapters, summaries, err := s.ScanRemoteEpisodeVideosWithSummaries(
			r.Context(),
			s.resolveActorUserID(r),
			req.CreationID,
			req.StartChapter,
			req.EndChapter,
			req.ChapterIDs,
			req.SelectedChapters,
		)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"videos":      items,
			"chapters":    summaries,
			"rawChapters": rawChapters,
		})
	})

	handle("/api/v1/831/remote/episodes/download", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req StartRemoteEpisodeDownloadReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 下载参数格式无效", ErrInvalidInput))
			return
		}
		job, err := s.StartRemoteEpisodeDownload(r.Context(), s.resolveActorUserID(r), req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/episodes/download/status", func(w http.ResponseWriter, r *http.Request) {
		uid := s.resolveActorUserID(r)
		if jid := strings.TrimSpace(r.URL.Query().Get("jobId")); jid != "" {
			job, err := s.GetRemoteEpisodeDownloadJob(uid, jid)
			if err != nil {
				writeRemoteErr(w, err)
				return
			}
			writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "jobs": s.ListRemoteEpisodeDownloadJobs(uid)})
	})

	handle("/api/v1/831/remote/episodes/download/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			JobID string `json:"jobId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 参数无效", ErrInvalidInput))
			return
		}
		job, err := s.CancelRemoteEpisodeDownloadJob(s.resolveActorUserID(r), req.JobID)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	// ---- Real Scheduled & Continuous Retry Video Generation ----
	handle("/api/v1/831/remote/generation/options", func(w http.ResponseWriter, r *http.Request) {
		cid := strings.TrimSpace(r.URL.Query().Get("creationId"))
		opts, err := s.FetchRemoteGenerationOptions(r.Context(), s.resolveActorUserID(r), cid)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "options": opts})
	})

	handle("/api/v1/831/remote/generation/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req StartRemoteGenerationReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 生视频参数无效", ErrInvalidInput))
			return
		}
		job, err := s.StartRemoteGenerationJob(r.Context(), s.resolveActorUserID(r), req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/generation/jobs", func(w http.ResponseWriter, r *http.Request) {
		uid := s.resolveActorUserID(r)
		if jid := strings.TrimSpace(r.URL.Query().Get("jobId")); jid != "" {
			job, err := s.GetRemoteGenerationJob(uid, jid)
			if err != nil {
				writeRemoteErr(w, err)
				return
			}
			writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "jobs": s.ListRemoteGenerationJobs(uid)})
	})

	handle("/api/v1/831/remote/generation/control", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			JobID  string `json:"jobId"`
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 控制参数无效", ErrInvalidInput))
			return
		}
		job, err := s.ControlRemoteGenerationJob(r.Context(), s.resolveActorUserID(r), req.JobID, req.Action)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/generation/report.html", func(w http.ResponseWriter, r *http.Request) {
		raw, fileName, err := s.ExportRemoteGenerationHTMLReport(s.resolveActorUserID(r), r.URL.Query().Get("jobId"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		setSafeAttachmentHeader(w, fileName)
		_, _ = w.Write(raw)
	})

	// ---- Real 3-in-1 Batch Analysis ----
	handle("/api/v1/831/remote/analysis/duration", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req RemoteDurationAnalysisReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 时长统计参数无效", ErrInvalidInput))
			return
		}
		sum, err := s.RunRemoteDurationAnalysis(r.Context(), s.resolveActorUserID(r), req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": sum})
	})

	handle("/api/v1/831/remote/analysis/segment/options", func(w http.ResponseWriter, r *http.Request) {
		opts, err := s.ScanRemoteSegmentOptions(r.Context(), s.resolveActorUserID(r), r.URL.Query().Get("creationId"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "options": opts})
	})

	handle("/api/v1/831/remote/analysis/segment/prompt-fields", func(w http.ResponseWriter, r *http.Request) {
		fields, err := s.FetchRemotePromptFields(r.Context(), s.resolveActorUserID(r), r.URL.Query().Get("promptId"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "fields": fields})
	})

	handle("/api/v1/831/remote/analysis/segment/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req StartRemoteSegmentJobReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 分镜分析参数无效", ErrInvalidInput))
			return
		}
		job, err := s.StartRemoteSegmentJob(r.Context(), s.resolveActorUserID(r), req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/analysis/segment/status", func(w http.ResponseWriter, r *http.Request) {
		job, err := s.GetRemoteSegmentJob(s.resolveActorUserID(r), r.URL.Query().Get("jobId"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/analysis/segment/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct{ JobID string `json:"jobId"` }
		_ = json.NewDecoder(r.Body).Decode(&req)
		job, err := s.StopRemoteSegmentJob(s.resolveActorUserID(r), req.JobID)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/analysis/material/options", func(w http.ResponseWriter, r *http.Request) {
		opts, err := s.ScanRemoteMaterialOptions(r.Context(), s.resolveActorUserID(r), r.URL.Query().Get("creationId"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "options": opts})
	})

	handle("/api/v1/831/remote/analysis/material/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req StartRemoteMaterialJobReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 提取人设参数无效", ErrInvalidInput))
			return
		}
		job, err := s.StartRemoteMaterialJob(r.Context(), s.resolveActorUserID(r), req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/analysis/material/status", func(w http.ResponseWriter, r *http.Request) {
		job, err := s.GetRemoteMaterialJob(s.resolveActorUserID(r), r.URL.Query().Get("jobId"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	handle("/api/v1/831/remote/analysis/material/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct{ JobID string `json:"jobId"` }
		_ = json.NewDecoder(r.Body).Decode(&req)
		job, err := s.StopRemoteMaterialJob(s.resolveActorUserID(r), req.JobID)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	// ---- Real Script Parse / Upload / Download Word .docx ----
	handle("/api/v1/831/remote/scripts/parse", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req ParseRemoteScriptReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 解析参数无效", ErrInvalidInput))
			return
		}
		parsed, decodedText, err := s.ParseRemoteScript(req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "parsed": parsed, "decodedText": decodedText})
	})

	handle("/api/v1/831/remote/scripts/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req UploadRemoteScriptReq
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 上传剧本参数无效", ErrInvalidInput))
			return
		}
		result, err := s.UploadScriptToRemote831(r.Context(), s.resolveActorUserID(r), req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "result": result})
	})

	handle("/api/v1/831/remote/scripts/scan", func(w http.ResponseWriter, r *http.Request) {
		chapters, err := s.ListRemoteChapters(r.Context(), s.resolveActorUserID(r), r.URL.Query().Get("creationId"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "chapters": NaturalSortChapters(chapters)})
	})

	handle("/api/v1/831/remote/scripts/export", func(w http.ResponseWriter, r *http.Request) {
		var req RemoteScriptExportReq
		if r.Method == http.MethodPost {
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				writeRemoteErr(w, fmt.Errorf("%w: 导出参数无效", ErrInvalidInput))
				return
			}
		} else {
			q := r.URL.Query()
			req = RemoteScriptExportReq{
				CreationID:   q.Get("creationId"),
				WorkTitle:    q.Get("workTitle"),
				StartChapter: q.Get("startChapter"),
				EndChapter:   q.Get("endChapter"),
				Format:       q.Get("format"),
			}
		}
		raw, fileName, cType, err := s.ExportRemoteScript(r.Context(), s.resolveActorUserID(r), req)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		w.Header().Set("Content-Type", cType)
		setSafeAttachmentHeader(w, fileName)
		_, _ = w.Write(raw)
	})

	// ---- Real Remote Assets Scan / Match / Append-Safe Upload / Process Summary ----
	handle("/api/v1/831/remote/assets", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cards, err := s.ScanRemoteAssets(r.Context(), s.resolveActorUserID(r), q.Get("creationId"), q.Get("category"))
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "cards": cards})
	})

	handle("/api/v1/831/remote/assets/match", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			CreationID string           `json:"creationId"`
			Category   string           `json:"category"`
			Files      []AssetFileInput `json:"files"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 资产匹配参数无效", ErrInvalidInput))
			return
		}
		plan, cards, err := s.MatchRemoteAssets(r.Context(), s.resolveActorUserID(r), req.CreationID, req.Category, req.Files)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "plan": plan, "cards": cards})
	})

	handle("/api/v1/831/remote/assets/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			CreationID string                       `json:"creationId"`
			Category   string                       `json:"category"`
			Queue      []RemoteAssetUploadQueueItem `json:"queue"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 资产上传参数无效", ErrInvalidInput))
			return
		}
		results, err := s.UploadRemoteAssets(r.Context(), s.resolveActorUserID(r), req.CreationID, req.Category, req.Queue)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
	})

	handle("/api/v1/831/remote/assets/process-summary", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeRemoteJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
			return
		}
		var req struct {
			CreationID string `json:"creationId"`
			Style      string `json:"style"`
			ScriptRef  string `json:"scriptRef"`
			WithPrompt bool   `json:"withPrompt"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeRemoteErr(w, fmt.Errorf("%w: 资产清单参数无效", ErrInvalidInput))
			return
		}
		summary, err := s.GetRemoteAssetProcessSummary(r.Context(), s.resolveActorUserID(r), req.CreationID, req.Style, req.ScriptRef, req.WithPrompt)
		if err != nil {
			writeRemoteErr(w, err)
			return
		}
		writeRemoteJSON(w, http.StatusOK, map[string]any{"ok": true, "summary": summary})
	})
}
