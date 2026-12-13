package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/assistant831"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/collab"
	"huahua-toolbox/core-engine/internal/creation"
	"huahua-toolbox/core-engine/internal/ecosystem"
	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/studio"
	"huahua-toolbox/core-engine/internal/ws"
)

func studioActor(r *http.Request, mode string) studio.Actor {
	p := currentPrincipal(r)
	if mode == "server" {
		if p == nil {
			return studio.Actor{}
		}
		return studio.Actor{
			UserID:      p.ID,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			IsAdmin:     p.Role == auth.RoleAdmin,
		}
	}
	if p != nil {
		return studio.Actor{
			UserID:      p.ID,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			IsAdmin:     p.Role == auth.RoleAdmin,
		}
	}
	return studio.Actor{
		UserID:      "local-admin",
		Username:    "local-admin",
		DisplayName: "本机创作者",
		IsAdmin:     true,
	}
}

func ecoActor(r *http.Request, mode string) ecosystem.Actor {
	a := studioActor(r, mode)
	return ecosystem.Actor{
		UserID:      a.UserID,
		Username:    a.Username,
		DisplayName: a.DisplayName,
		IsAdmin:     a.IsAdmin,
	}
}

func writeM5Err(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, studio.ErrStudioForbidden),
		errors.Is(err, assistant831.ErrForbidden),
		errors.Is(err, creation.ErrCreationForbidden),
		errors.Is(err, ecosystem.ErrEcoForbidden),
		errors.Is(err, editing.ErrSandboxForbidden),
		errors.Is(err, editing.ErrProjectForbidden):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, studio.ErrStudioNotFound),
		errors.Is(err, assistant831.ErrNotFound),
		errors.Is(err, creation.ErrCreationNotFound),
		errors.Is(err, ecosystem.ErrEcoNotFound),
		errors.Is(err, editing.ErrProjectNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, assistant831.ErrBatchRunning):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, studio.ErrMediaTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	case strings.Contains(err.Error(), "积分余额不足"):
		writeErr(w, http.StatusPaymentRequired, err.Error())
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func registerM5Routes(
	mux *http.ServeMux,
	mode string,
	editSvc *editing.Service,
	studioSvc *studio.Service,
	a831Svc *assistant831.Service,
	createSvc *creation.Service,
	ecoSvc *ecosystem.Service,
	collabHub *collab.Hub,
	licEng *licensing.Engine,
) {
	sb := editSvc.Sandbox()

	// =========================================================================
	// 0. Sandbox Safe Media Listing & Streaming (for Review / Subtitle / Film)
	// =========================================================================
	mux.HandleFunc("/api/v1/sandbox/files", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if mode == "server" && actor.UserID == "" {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		userRoot, err := sb.UserRoot(actor.UserID)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		type fileEntry struct {
			Name        string `json:"name"`
			DisplayPath string `json:"displayPath"`
			Kind        string `json:"kind"`
			SizeBytes   int64  `json:"sizeBytes"`
			StreamURL   string `json:"streamUrl"`
		}
		var files []fileEntry
		_ = filepath.WalkDir(userRoot, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				if d != nil && d.IsDir() && strings.HasPrefix(d.Name(), ".huahua-") {
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			kind := ""
			switch ext {
			case ".mp4", ".mov", ".m4v", ".webm", ".mkv":
				kind = "video"
			case ".wav", ".mp3", ".m4a", ".ogg", ".aac":
				kind = "audio"
			case ".png", ".jpg", ".jpeg", ".webp", ".bmp":
				kind = "image"
			default:
				return nil
			}
			info, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			disp := sb.DisplayPath(actor.UserID, p)
			files = append(files, fileEntry{
				Name:        d.Name(),
				DisplayPath: disp,
				Kind:        kind,
				SizeBytes:   info.Size(),
				StreamURL:   "/api/v1/sandbox/media?path=" + disp,
			})
			return nil
		})
		sort.Slice(files, func(i, j int) bool { return files[i].DisplayPath < files[j].DisplayPath })
		writeJSON(w, http.StatusOK, map[string]any{"files": files})
	})

	mux.HandleFunc("/api/v1/sandbox/media", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if mode == "server" && actor.UserID == "" {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		rawPath := r.URL.Query().Get("path")
		if strings.TrimSpace(rawPath) == "" {
			writeErr(w, http.StatusBadRequest, "缺少沙箱媒体路径 path")
			return
		}
		absPath, err := sb.ResolveStrictChildPath(actor.UserID, rawPath, "")
		if err != nil {
			writeM5Err(w, err)
			return
		}
		info, err := os.Stat(absPath)
		if err != nil || info.IsDir() {
			writeErr(w, http.StatusNotFound, "指定的沙箱媒体文件不存在")
			return
		}
		ext := strings.ToLower(filepath.Ext(absPath))
		contentType := "application/octet-stream"
		switch ext {
		case ".mp4", ".m4v":
			contentType = "video/mp4"
		case ".webm":
			contentType = "video/webm"
		case ".mov":
			contentType = "video/quicktime"
		case ".wav":
			contentType = "audio/wav"
		case ".mp3":
			contentType = "audio/mpeg"
		case ".png":
			contentType = "image/png"
		case ".jpg", ".jpeg":
			contentType = "image/jpeg"
		case ".webp":
			contentType = "image/webp"
		default:
			writeErr(w, http.StatusBadRequest, "不支持直接预览的文件格式")
			return
		}
		f, err := os.Open(absPath)
		if err != nil {
			writeErr(w, http.StatusNotFound, "读取媒体文件失败")
			return
		}
		defer f.Close()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; img-src 'self'")
		w.Header().Set("Content-Type", contentType)
		http.ServeContent(w, r, filepath.Base(absPath), info.ModTime(), f)
	})

	// =========================================================================
	// Group A: Studio (Home SalaryTimer & Favorites / Memo / Metrics / Daily / Registry / Review)
	// =========================================================================
	mux.HandleFunc("/api/v1/studio/home", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		salary, favs, err := studioSvc.GetHomeState(actor, r.URL.Query().Get("userId"))
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"salary":    salary,
			"favorites": favs,
		})
	})

	mux.HandleFunc("/api/v1/studio/salary", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req studio.UpdateSalaryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		view, err := studioSvc.UpdateSalaryConfig(studioActor(r, mode), req)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"salary": view})
	})

	mux.HandleFunc("/api/v1/studio/salary/pause", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			UserID string `json:"userId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		view, err := studioSvc.ToggleSalaryPause(studioActor(r, mode), req.UserID)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"salary": view})
	})

	mux.HandleFunc("/api/v1/studio/favorites", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			UserID string `json:"userId"`
			ToolID string `json:"toolId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		favs, err := studioSvc.ToggleFavoriteTool(studioActor(r, mode), req.UserID, req.ToolID)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"favorites": favs})
	})

	mux.HandleFunc("/api/v1/studio/memos", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req studio.SaveMemoRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "备忘录请求格式无效")
				return
			}
			m, err := studioSvc.SaveMemo(actor, req)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"memo": m})
			return
		}
		q := r.URL.Query()
		if id := strings.TrimSpace(q.Get("id")); id != "" {
			m, err := studioSvc.GetMemo(actor, id)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"memo": m})
			return
		}
		list := studioSvc.ListMemos(actor, q.Get("scope"), q.Get("tag"), q.Get("q"))
		writeJSON(w, http.StatusOK, map[string]any{"memos": list})
	})

	mux.HandleFunc("/api/v1/studio/memos/share", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			MemoID    string `json:"memoId"`
			Shared    bool   `json:"shared"`
			ShareNote string `json:"shareNote"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		m, err := studioSvc.SetMemoShared(studioActor(r, mode), req.MemoID, req.Shared, req.ShareNote)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"memo": m})
	})

	mux.HandleFunc("/api/v1/studio/memos/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			MemoID string `json:"memoId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		if err := studioSvc.DeleteMemo(studioActor(r, mode), req.MemoID); err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/v1/studio/memos/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, studio.MaxMemoAttachmentBytes+(1<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "附件上传表单无效: "+err.Error())
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少附件字段 file")
			return
		}
		defer file.Close()
		memoID := defaultStr(r.FormValue("memoId"), r.URL.Query().Get("memoId"))
		att, memo, err := studioSvc.UploadMemoAttachment(studioActor(r, mode), memoID, hdr.Filename, file)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"attachment": att, "memo": memo})
	})

	mux.HandleFunc("/api/v1/studio/memos/media/", func(w http.ResponseWriter, r *http.Request) {
		rawFileID := strings.TrimPrefix(r.URL.Path, "/api/v1/studio/memos/media/")
		if err := studioSvc.ServeMemoAttachment(w, r, studioActor(r, mode), rawFileID); err != nil {
			writeM5Err(w, err)
		}
	})

	// Drama Metrics Daily Report
	mux.HandleFunc("/api/v1/studio/drama-metrics", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			q := r.URL.Query()
			id := firstNonEmpty(q.Get("id"), q.Get("dramaId"), q.Get("registryId"))
			title := q.Get("title")
			season, _ := strconv.Atoi(q.Get("season"))
			if r.Body != nil {
				var body struct {
					ID         string `json:"id"`
					DramaID    string `json:"dramaId"`
					RegistryID string `json:"registryId"`
					Title      string `json:"title"`
					Season     int    `json:"season"`
				}
				if json.NewDecoder(r.Body).Decode(&body) == nil {
					if id == "" {
						id = firstNonEmpty(body.ID, body.DramaID, body.RegistryID)
					}
					if title == "" {
						title = body.Title
					}
					if season <= 0 {
						season = body.Season
					}
				}
			}
			deleted, err := studioSvc.Reports(studioActor(r, mode).UserID).DeleteDramaMetrics(id, title, season)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted})
			return
		}
		if r.Method == http.MethodPost {
			var req studio.RecordDramaSnapshotInput
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "日报参数格式无效")
				return
			}
			entry, createdNew, err := studioSvc.Reports(studioActor(r, mode).UserID).RecordDramaSnapshot(req)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"drama": entry, "createdNew": createdNew})
			return
		}
		q := r.URL.Query()
		var list []*studio.DramaEntry
		if q.Get("includeDemo") == "1" || q.Get("includeDemo") == "true" {
			list = studioSvc.Reports(studioActor(r, mode).UserID).ListDramaMetrics(q.Get("group"), false)
		} else {
			list = studioSvc.Reports(studioActor(r, mode).UserID).ListDramaMetricsExcludingDemo(q.Get("group"), false)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"dramas":            list,
			"playCountHiddenV4": true,
		})
	})

	mux.HandleFunc("/api/v1/studio/drama-metrics/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RawText                string `json:"rawText"`
			DefaultDate            string `json:"defaultDate"`
			DefaultGroup           string `json:"defaultGroup"`
			MissingReservationZero bool   `json:"missingReservationZero"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "批量导入参数无效")
			return
		}
		res, err := studioSvc.Reports(studioActor(r, mode).UserID).ImportDramaMetricsBatch(req.RawText, req.DefaultDate, req.DefaultGroup, req.MissingReservationZero)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/studio/drama-metrics/export.csv", func(w http.ResponseWriter, r *http.Request) {
		raw, err := studioSvc.Reports(studioActor(r, mode).UserID).ExportDramaMetricsCSV()
		if err != nil {
			writeM5Err(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="huahua_drama_metrics_v6.csv"`)
		_, _ = w.Write(raw)
	})

	// Daily Work Tasks (5.5.83)
	mux.HandleFunc("/api/v1/studio/daily-work", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req studio.UpsertDailyTaskRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "任务参数格式无效")
				return
			}
			task, err := studioSvc.UpsertDailyTask(actor, req)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"task": task})
			return
		}
		q := r.URL.Query()
		list, err := studioSvc.ListDailyWork(actor, q.Get("date"), q.Get("assignee"))
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"tasks": list})
	})

	mux.HandleFunc("/api/v1/studio/daily-work/stage", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			TaskID string `json:"taskId"`
			Stage  string `json:"stage"`
			Note   string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "阶段请求格式无效")
			return
		}
		task, err := studioSvc.RecordDailyStage(studioActor(r, mode), req.TaskID, req.Stage, req.Note)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"task": task})
	})

	// Drama Registry
	mux.HandleFunc("/api/v1/studio/drama-registry", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodDelete {
			q := r.URL.Query()
			id := q.Get("id")
			title := q.Get("title")
			season, _ := strconv.Atoi(q.Get("season"))
			deleteMetrics := q.Get("deleteMetrics") == "true" || q.Get("deleteMetrics") == "1"
			if r.Body != nil {
				var body struct {
					ID            string `json:"id"`
					Title         string `json:"title"`
					Season        int    `json:"season"`
					DeleteMetrics *bool  `json:"deleteMetrics"`
				}
				if json.NewDecoder(r.Body).Decode(&body) == nil {
					if id == "" {
						id = body.ID
					}
					if title == "" {
						title = body.Title
					}
					if season <= 0 {
						season = body.Season
					}
					if body.DeleteMetrics != nil {
						deleteMetrics = *body.DeleteMetrics
					}
				}
			}
			delReg, delMet, err := studioSvc.Reports(studioActor(r, mode).UserID).DeleteDramaRegistry(id, title, season, deleteMetrics)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deletedRegistry": delReg, "deletedMetrics": delMet})
			return
		}
		if r.Method == http.MethodPost {
			var req studio.DramaRegistryItem
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "台账参数格式无效")
				return
			}
			item, err := studioSvc.UpsertDramaRegistry(actor, req)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"item": item})
			return
		}
		q := r.URL.Query()
		overdueOnly := q.Get("overdue") == "true" || q.Get("overdue") == "1"
		items := studioSvc.Reports(studioActor(r, mode).UserID).ListDramaRegistry(q.Get("stage"), overdueOnly)
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	// Review Workspace
	mux.HandleFunc("/api/v1/studio/reviews", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req struct {
				DramaTitle   string `json:"dramaTitle"`
				EpisodeLabel string `json:"episodeLabel"`
				VideoPath    string `json:"videoPath"`
				FPS          int    `json:"fps"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "审片会话格式无效")
				return
			}
			sess, err := studioSvc.CreateReviewSession(actor, req.DramaTitle, req.EpisodeLabel, req.VideoPath, req.FPS)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"session": sess})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"sessions": studioSvc.ListReviewSessions(actor)})
	})

	handleDeleteReviewAnnotation := func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SessionID    string `json:"sessionId"`
			AnnotationID string `json:"annotationId"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		}
		if strings.TrimSpace(req.SessionID) == "" {
			req.SessionID = r.URL.Query().Get("sessionId")
		}
		if strings.TrimSpace(req.AnnotationID) == "" {
			req.AnnotationID = r.URL.Query().Get("annotationId")
		}
		sess, err := studioSvc.DeleteReviewAnnotation(studioActor(r, mode), req.SessionID, req.AnnotationID)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": sess})
	}

	mux.HandleFunc("/api/v1/studio/reviews/annotate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			handleDeleteReviewAnnotation(w, r)
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST or DELETE required")
			return
		}
		var req struct {
			SessionID   string   `json:"sessionId"`
			TimestampMs int64    `json:"timestampMs"`
			Category    string   `json:"category"`
			Content     string   `json:"content"`
			Comment     string   `json:"comment"`
			PinX        *float64 `json:"pinX,omitempty"`
			PinY        *float64 `json:"pinY,omitempty"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "批注参数无效")
			return
		}
		text := strings.TrimSpace(req.Content)
		if text == "" {
			text = strings.TrimSpace(req.Comment)
		}
		sess, ann, err := studioSvc.AddReviewAnnotationWithPin(studioActor(r, mode), req.SessionID, req.TimestampMs, req.Category, text, req.PinX, req.PinY)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": sess, "annotation": ann})
	})

	mux.HandleFunc("/api/v1/studio/reviews/annotate/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodDelete {
			writeErr(w, http.StatusMethodNotAllowed, "POST or DELETE required")
			return
		}
		handleDeleteReviewAnnotation(w, r)
	})

	mux.HandleFunc("/api/v1/studio/reviews/doc", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodPut {
			writeErr(w, http.StatusMethodNotAllowed, "POST or PUT required")
			return
		}
		var req struct {
			SessionID     string  `json:"sessionId"`
			ScriptText    *string `json:"scriptText"`
			ReviewDocText *string `json:"reviewDocText"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "剧本与修改文档参数格式无效")
			return
		}
		sess, err := studioSvc.UpdateReviewSessionDoc(studioActor(r, mode), req.SessionID, req.ScriptText, req.ReviewDocText)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": sess})
	})

	mux.HandleFunc("/api/v1/studio/reviews/export-timeline", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req studio.ExportReviewTimelineRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "导出时间轴请求格式无效")
			return
		}
		res, err := studioSvc.ExportReviewToTimeline(r.Context(), studioActor(r, mode), editSvc, req)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/studio/reviews/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			SessionID    string `json:"sessionId"`
			AnnotationID string `json:"annotationId"`
			Status       string `json:"status"`
			RevisionNote string `json:"revisionNote"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "状态变更参数无效")
			return
		}
		sess, err := studioSvc.UpdateReviewAnnotationStatus(studioActor(r, mode), req.SessionID, req.AnnotationID, req.Status, req.RevisionNote)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"session": sess})
	})

	// P1-19: Cloud Review Workspace cross-member video playback endpoint
	mux.HandleFunc("/api/v1/studio/reviews/media/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		sessionID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/studio/reviews/media/"), "/")
		if sessionID == "" {
			writeErr(w, http.StatusBadRequest, "缺少审片会话 ID")
			return
		}
		if err := studioSvc.ServeReviewMedia(w, r, studioActor(r, mode), sessionID); err != nil {
			writeM5Err(w, err)
		}
	})

	// =========================================================================
	// Group B: Assistant 831 & Script Center
	// =========================================================================
	mux.HandleFunc("/api/v1/831/probe", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor := studioActor(r, mode)
		if mode == "server" && actor.UserID == "" {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		var req struct {
			BaseURL       string `json:"baseUrl"`
			GatewayURL    string `json:"gatewayUrl"`
			SessionCookie string `json:"sessionCookie"`
			Cookie        string `json:"cookie"`
		}
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
			if err != nil {
				writeErr(w, http.StatusBadRequest, "读取 831 连通性探测参数失败")
				return
			}
			if len(strings.TrimSpace(string(raw))) > 0 {
				if err := json.Unmarshal(raw, &req); err != nil {
					writeErr(w, http.StatusBadRequest, "831 探测请求 JSON 格式无效")
					return
				}
			}
		}
		targetURL := defaultStr(req.BaseURL, req.GatewayURL)
		cookie := defaultStr(req.SessionCookie, req.Cookie)
		if mode == "server" && !actor.IsAdmin && strings.TrimSpace(targetURL) != "" {
			norm := assistant831.NormalizeGatewayOrigin(targetURL)
			u, uErr := url.Parse(norm)
			host := ""
			if uErr == nil && u != nil {
				host = strings.ToLower(u.Hostname())
			}
			if host != "w2.831xz.com" && !strings.HasSuffix(host, ".831xz.com") {
				writeErr(w, http.StatusForbidden, "云端多租户模式仅允许探测官方 831xz.com 站点地址")
				return
			}
		}
		report := a831Svc.Probe831Connectivity(r.Context(), targetURL, cookie)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"report": report,
		})
	})
	mux.HandleFunc("/api/v1/831/meta", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		rawGw := r.URL.Query().Get("gatewayUrl")
		writeJSON(w, http.StatusOK, map[string]any{
			"defaultGateway":    assistant831.DefaultGatewayOrigin,
			"normalizedGateway": assistant831.NormalizeGatewayURL(rawGw),
			"templates":         assistant831.AllTemplates(),
			"supportedId":       assistant831.SupportedTemplateID,
			"projects":          a831Svc.ListProjects(actor.UserID),
		})
	})

	mux.HandleFunc("/api/v1/831/projects", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
			proj, err := a831Svc.GetProject(actor.UserID, id)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"project": proj})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"projects": a831Svc.ListProjects(actor.UserID)})
	})

	mux.HandleFunc("/api/v1/831/scripts/add", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req assistant831.AddScriptRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "剧本上传参数无效")
			return
		}
		proj, err := a831Svc.SaveManuscriptProject(studioActor(r, mode).UserID, req)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj})
	})

	mux.HandleFunc("/api/v1/831/scripts/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		hits, err := a831Svc.SearchScript(studioActor(r, mode).UserID, q.Get("projectId"), q.Get("q"))
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
	})

	mux.HandleFunc("/api/v1/831/scripts/export", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		raw, fileName, cType, err := a831Svc.ExportScriptArchive(
			studioActor(r, mode).UserID,
			q.Get("projectId"),
			q.Get("startChapter"),
			q.Get("endChapter"),
			q.Get("format"),
		)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		w.Header().Set("Content-Type", cType)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("/api/v1/831/analysis/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req assistant831.RunAnalysisRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "时长统计参数无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "831.batch_analysis")
		if !okGate {
			return
		}
		summary, err := a831Svc.RunBatchAnalysis(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"summary": summary})
	})

	mux.HandleFunc("/api/v1/831/batches", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req assistant831.CreateGenerationBatchRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "生视频批次参数无效")
				return
			}
			licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, actor.UserID, "831.video_batch")
			if !okGate {
				return
			}
			batch, err := a831Svc.CreateGenerationBatch(actor.UserID, req)
			finishFeatureAccessGate(licEng, licReceipt, err)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"batch": batch})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"batches":        a831Svc.ListGenerationBatches(actor.UserID),
			"defaultGateway": assistant831.DefaultGatewayOrigin,
		})
	})

	mux.HandleFunc("/api/v1/831/batches/control", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			BatchID string `json:"batchId"`
			Action  string `json:"action"` // continue | enable_continuous | stop
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "批次控制参数无效")
			return
		}
		batch, err := a831Svc.ControlBatch(studioActor(r, mode).UserID, req.BatchID, req.Action)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"batch": batch})
	})

	mux.HandleFunc("/api/v1/831/batches/report.html", func(w http.ResponseWriter, r *http.Request) {
		raw, fileName, err := a831Svc.ExportBatchHTMLReport(studioActor(r, mode).UserID, r.URL.Query().Get("batchId"))
		if err != nil {
			writeM5Err(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		_, _ = w.Write(raw)
	})

	// =========================================================================
	// Group C: AI Creation, TTS Voice & Audio Tools
	// =========================================================================
	mux.HandleFunc("/api/v1/creation/combat-prompt", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req creation.CombatPromptRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "打戏提示词请求格式无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.combat_prompt")
		if !okGate {
			return
		}
		res, err := createSvc.GenerateCombatPrompts(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/creation/combat-prompt/push-canvas", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RoomID   string                   `json:"roomId"`
			Segments []creation.CombatSegment `json:"segments"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Segments) == 0 {
			writeErr(w, http.StatusBadRequest, "推送分镜列表不能为空")
			return
		}
		actor := studioActor(r, mode)
		roomID := defaultStr(req.RoomID, "room-main-studio")
		bundle, err := collabHub.ExportProject(roomID, actor.UserID, actor.IsAdmin)
		if err != nil {
			writeCollabErr(w, err)
			return
		}
		if bundle.Nodes == nil {
			bundle.Nodes = make(map[string]*collab.CanvasNode)
		}
		if bundle.Edges == nil {
			bundle.Edges = make(map[string]*collab.CanvasEdge)
		}
		baseY := 420.0
		var prevNodeID string
		var addedIDs []string
		for i, seg := range req.Segments {
			nid := fmt.Sprintf("node_combat_%d_%d", i+1, len(bundle.Nodes)+1)
			bundle.Nodes[nid] = &collab.CanvasNode{
				ID:            nid,
				Kind:          "storyboard",
				Title:         fmt.Sprintf("%s (%ds)", seg.Title, seg.DurationSec),
				Prompt:        seg.FullPrompt,
				SelectedModel: "seedance-2.0",
				Storyboard: &collab.StoryboardSpec{
					CameraMotion: "跟拍",
					ShotSize:     "中景",
					DurationSec:  seg.DurationSec,
					AspectRatio:  "9:16",
				},
				X:         120.0 + float64(i)*310.0,
				Y:         baseY,
				Status:    "idle",
				UpdatedBy: actor.DisplayName,
			}
			if prevNodeID != "" {
				eid := fmt.Sprintf("edge_%s_%s", prevNodeID, nid)
				bundle.Edges[eid] = &collab.CanvasEdge{
					ID:     eid,
					FromID: prevNodeID,
					ToID:   nid,
					Label:  "动作连续承接",
				}
			}
			prevNodeID = nid
			addedIDs = append(addedIDs, nid)
		}
		snap, err := collabHub.ImportProject(roomID, actor.UserID, actor.DisplayName, actor.IsAdmin, *bundle)
		if err != nil {
			writeCollabErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"roomId":       roomID,
			"addedNodeIds": addedIDs,
			"room":         snap,
		})
	})

	mux.HandleFunc("/api/v1/creation/bgm-recommend", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req creation.BGMRecommendRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "BGM推荐参数格式无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.bgm_recommend")
		if !okGate {
			return
		}
		res, err := createSvc.RecommendBGM(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/creation/manga/characters", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req creation.MangaCharacterCard
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "角色锚点卡格式无效")
				return
			}
			card, err := createSvc.UpsertMangaCharacter(actor.UserID, req)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"character": card})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"characters": createSvc.ListMangaCharacters(actor.UserID)})
	})

	mux.HandleFunc("/api/v1/creation/manga/generate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req creation.MangaGenerateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "漫剧一致性生成参数无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.manga_generate")
		if !okGate {
			return
		}
		res, err := createSvc.GenerateConsistentMangaPrompts(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/creation/covers/generate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req creation.CoverGenerateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "封面生成参数格式无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.cover_generate")
		if !okGate {
			return
		}
		res, err := createSvc.GenerateCovers(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/creation/tts/voices", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		writeJSON(w, http.StatusOK, map[string]any{
			"voices":  createSvc.ListVoices(actor.UserID),
			"history": createSvc.ListRecentSyntheses(actor.UserID),
		})
	})

	mux.HandleFunc("/api/v1/creation/tts/clone", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 26*1024*1024)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析参考音频上传表单失败: "+err.Error())
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少参考音频字段 file")
			return
		}
		defer file.Close()
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.tts_clone")
		if !okGate {
			return
		}
		voice, err := createSvc.CloneVoiceFromUpload(
			uid,
			r.FormValue("name"),
			r.FormValue("styleTag"),
			hdr.Filename,
			file,
		)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"voice": voice})
	})

	mux.HandleFunc("/api/v1/creation/tts/synthesize", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req creation.TTSSynthesizeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "TTS 合成参数格式无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.tts_synthesize")
		if !okGate {
			return
		}
		res, err := createSvc.SynthesizeTTSBatch(r.Context(), uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/creation/tts/audio/", func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/creation/tts/audio/")
		if err := createSvc.ServeTTSAudio(w, r, studioActor(r, mode).UserID, rawID); err != nil {
			writeM5Err(w, err)
		}
	})

	mux.HandleFunc("/api/v1/creation/copywriting/process", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req creation.CopywritingProcessRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "文案参数格式无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.copywriting")
		if !okGate {
			return
		}
		res, err := creation.ProcessCopywriting(req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/creation/copywriting/export.docx", func(w http.ResponseWriter, r *http.Request) {
		var title, subtitle string
		var lines []string

		if r.Method == http.MethodPost {
			var req struct {
				Title    string   `json:"title"`
				Subtitle string   `json:"subtitle"`
				Lines    []string `json:"lines"`
				Text     string   `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "导出 Word 请求格式无效")
				return
			}
			title = req.Title
			subtitle = req.Subtitle
			lines = req.Lines
			if len(lines) == 0 && strings.TrimSpace(req.Text) != "" {
				lines = strings.Split(strings.ReplaceAll(req.Text, "\r\n", "\n"), "\n")
			}
		} else {
			q := r.URL.Query()
			title = q.Get("title")
			subtitle = q.Get("subtitle")
			if t := q.Get("text"); t != "" {
				lines = strings.Split(t, "\n")
			}
		}

		raw, err := creation.BuildDocxBytes(title, subtitle, lines)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		w.Header().Set("Content-Disposition", `attachment; filename="huahua_copywriting_v6.docx"`)
		_, _ = w.Write(raw)
	})

	mux.HandleFunc("/api/v1/creation/subtitle-removal", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req creation.SubtitleRemovalRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "去字幕参数格式无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "creation.subtitle_removal")
		if !okGate {
			return
		}
		res, err := createSvc.ExecuteSubtitleRemoval(r.Context(), uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/creation/audio-library", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		items := createSvc.QueryAudioLibrary(q.Get("category"), q.Get("q"), limit)
		writeJSON(w, http.StatusOK, map[string]any{
			"meta":  createSvc.AudioLibraryMeta(),
			"items": items,
		})
	})

	mux.HandleFunc("/api/v1/creation/audio-library/stream/", func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/creation/audio-library/stream/")
		if err := createSvc.ServeLibraryAudioStream(w, r, rawID); err != nil {
			writeM5Err(w, err)
		}
	})

	mux.HandleFunc("/api/v1/creation/audio-library/launch-lxmusic", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if mode == "server" {
			writeErr(w, http.StatusForbidden, "云端多租户模式不支持唤起宿主机桌面洛雪音乐进程")
			return
		}
		st, spec, err := ecoSvc.LaunchLxMusic()
		if err != nil {
			if errors.Is(err, ecosystem.ErrEcoNotFound) {
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":       true,
					"launched": false,
					"mode":     "portal_hint",
					"message":  "当前电脑未安装独立 lx-music-desktop.exe，可直接使用本页内置音效曲库试听或导入参考音频",
				})
				return
			}
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"launched": true,
			"mode":     "native_exe",
			"message":  "已唤起本机洛雪音乐客户端（已注入 HUAHUA_MUSIC_DATA）",
			"status":   st,
			"spec":     spec,
		})
	})

	// =========================================================================
	// Group D: Ecosystem (Desktop Pet & Whale Musume + MiniGames / Film / Piik)
	// =========================================================================
	mux.HandleFunc("/api/v1/ecosystem/pets", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		items, total := ecoSvc.SearchPets(q.Get("q"), limit)
		state, err := ecoSvc.GetPetState(ecoActor(r, mode), q.Get("userId"))
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"characters": items,
			"totalCount": total,
			"state":      state,
		})
	})

	mux.HandleFunc("/api/v1/ecosystem/pets/state", func(w http.ResponseWriter, r *http.Request) {
		actor := ecoActor(r, mode)
		if r.Method == http.MethodPost {
			var req ecosystem.UpdatePetRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "桌宠参数格式无效")
				return
			}
			st, err := ecoSvc.UpdatePetState(actor, req)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"state": st})
			return
		}
		st, err := ecoSvc.GetPetState(actor, r.URL.Query().Get("userId"))
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": st})
	})

	mux.HandleFunc("/api/v1/ecosystem/games/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"leaderboards": ecoSvc.GetLeaderboards(),
		})
	})

	mux.HandleFunc("/api/v1/ecosystem/games/score", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			GameID      string `json:"gameId"`
			Game        string `json:"game"`
			PlayerName  string `json:"playerName"`
			DisplayName string `json:"displayName"`
			Score       int    `json:"score"`
			MaxTileOrLv int    `json:"maxTileOrLv"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "游戏分数格式无效")
			return
		}
		gameID := strings.TrimSpace(req.GameID)
		if gameID == "" {
			gameID = strings.TrimSpace(req.Game)
		}
		actor := ecoActor(r, mode)
		if customName := strings.TrimSpace(defaultStr(req.DisplayName, req.PlayerName)); customName != "" && (actor.DisplayName == "" || actor.DisplayName == actor.UserID) {
			actor.DisplayName = customName
		}
		entry, boards, err := ecoSvc.SubmitGameScore(actor, gameID, req.Score, req.MaxTileOrLv)
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"entry":        entry,
			"leaderboards": boards,
		})
	})

	mux.HandleFunc("/api/v1/ecosystem/film/progress", func(w http.ResponseWriter, r *http.Request) {
		actor := ecoActor(r, mode)
		if r.Method == http.MethodPost {
			var req struct {
				UserID string `json:"userId"`
				ecosystem.FilmWatchProgress
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "播放进度格式无效")
				return
			}
			rec, err := ecoSvc.SaveFilmProgress(actor, req.UserID, req.FilmWatchProgress)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"progress": rec})
			return
		}
		list, err := ecoSvc.ListFilmProgress(actor, r.URL.Query().Get("userId"))
		if err != nil {
			writeM5Err(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"history": list})
	})

	mux.HandleFunc("/api/v1/ecosystem/piik/rooms", func(w http.ResponseWriter, r *http.Request) {
		actor := ecoActor(r, mode)
		if r.Method == http.MethodPost {
			var req struct {
				Title string `json:"title"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "房间参数无效")
				return
			}
			rm, err := ecoSvc.CreatePiikRoom(actor, req.Title)
			if err != nil {
				writeM5Err(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"room": rm, "rooms": ecoSvc.ListPiikRooms()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rooms": ecoSvc.ListPiikRooms()})
	})

	mux.HandleFunc("/ws/piik", func(w http.ResponseWriter, r *http.Request) {
		actor := ecoActor(r, mode)
		if mode == "server" && actor.UserID == "" {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		conn, err := ws.Upgrade(w, r)
		if err != nil {
			if errors.Is(err, ws.ErrForbiddenOrigin) {
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ecoSvc.ServePiikWS(conn, actor, r.URL.Query().Get("roomId"))
	})
}
