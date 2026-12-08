package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/assistant831"
	"huahua-toolbox/core-engine/internal/chat"
	"huahua-toolbox/core-engine/internal/ecosystem"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/studio"
)

func writeM8StudioErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, studio.ErrNASTraversal):
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":     err.Error(),
			"errorCode": "NAS_PATH_TRAVERSAL",
		})
	case errors.Is(err, studio.ErrStudioForbidden),
		errors.Is(err, assistant831.ErrForbidden),
		errors.Is(err, ecosystem.ErrEcoForbidden):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, studio.ErrStudioNotFound),
		errors.Is(err, assistant831.ErrNotFound),
		errors.Is(err, ecosystem.ErrEcoNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, studio.ErrMediaTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func registerM8Routes(
	mux *http.ServeMux,
	mode string,
	chatSvc *chat.Service,
	studioSvc *studio.Service,
	a831Svc *assistant831.Service,
	ecoSvc *ecosystem.Service,
	licEng *licensing.Engine,
) {
	// =========================================================================
	// 1. Chat Sticker Picker 1:1 APIs (Paginated 30/page + <=20MB Magic Check + WeChat Import)
	// =========================================================================
	mux.HandleFunc("/api/v1/chat/stickers", func(w http.ResponseWriter, r *http.Request) {
		actor := chatActor(r, mode, "", "", "")
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		page := chatSvc.ListStickers(actor, offset, limit)
		writeJSON(w, http.StatusOK, page)
	})

	mux.HandleFunc("/api/v1/chat/stickers/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, chat.MaxStickerUploadBytes+(1<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
				writeErr(w, http.StatusRequestEntityTooLarge, chat.ErrStickerTooLarge.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, "表情上传表单格式无效: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少表情图片文件字段 file")
			return
		}
		defer file.Close()

		actor := chatActor(r, mode, "", "", "")
		item, existed, err := chatSvc.UploadSticker(actor, hdr.Filename, file)
		if err != nil {
			switch {
			case errors.Is(err, chat.ErrStickerTooLarge):
				writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
			case errors.Is(err, chat.ErrChannelForbidden):
				writeErr(w, http.StatusForbidden, err.Error())
			default:
				writeErr(w, http.StatusBadRequest, err.Error())
			}
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"sticker": item,
			"existed": existed,
		})
	})

	mux.HandleFunc("/api/v1/chat/stickers/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			StickerID string `json:"stickerId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := chatActor(r, mode, "", "", "")
		if err := chatSvc.DeleteSticker(actor, req.StickerID); err != nil {
			if errors.Is(err, chat.ErrStickerNotFound) {
				writeErr(w, http.StatusNotFound, err.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/v1/chat/stickers/import-wechat", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			SourceDir string `json:"sourceDir"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := chatActor(r, mode, "", "", "")
		res, err := chatSvc.ImportWechatStickers(actor, req.SourceDir)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/chat/stickers/file/", func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/chat/stickers/file/")
		if err := chatSvc.ServeStickerFile(w, r, rawID); err != nil {
			if errors.Is(err, chat.ErrStickerNotFound) {
				writeErr(w, http.StatusNotFound, err.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
		}
	})

	// =========================================================================
	// 2. Five Per-Account Themes & User Preferences
	// =========================================================================
	mux.HandleFunc("/api/v1/studio/user-preferences", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req studio.UpdateUserPreferencesInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "用户偏好请求 JSON 无效")
				return
			}
			pref, err := studioSvc.UpdateUserPreferences(actor, req)
			if err != nil {
				writeM8StudioErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"preferences": pref,
				"themes":      studio.SupportedThemes,
			})
			return
		}
		pref, err := studioSvc.GetUserPreferences(actor, r.URL.Query().Get("userId"))
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"preferences": pref,
			"themes":      studio.SupportedThemes,
		})
	})

	// =========================================================================
	// 3. System Announcements & Topbar Marquee
	// =========================================================================
	mux.HandleFunc("/api/v1/studio/announcements", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			if mode == "server" && !requireAdmin(w, r) {
				return
			}
			var req studio.UpdateAnnouncementInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "系统公告 JSON 格式无效")
				return
			}
			ann, err := studioSvc.UpdateAnnouncement(actor, req)
			if err != nil {
				writeM8StudioErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"announcement": ann})
			return
		}
		ann, unread := studioSvc.GetAnnouncement(actor)
		writeJSON(w, http.StatusOK, map[string]any{
			"announcement": ann,
			"unreadPopup":  unread,
			"unread":       unread,
		})
	})

	mux.HandleFunc("/api/v1/studio/announcements/ack", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Version int `json:"version"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := studioSvc.AckAnnouncement(studioActor(r, mode), req.Version); err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// =========================================================================
	// 4. Episode Cost Ledger & Daily Cost Report (cost-ledger)
	// =========================================================================
	mux.HandleFunc("/api/v1/studio/cost-ledger", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req studio.CostLedgerEntry
			if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "费用台账请求格式无效")
				return
			}
			entry, err := studioSvc.UpsertCostEntry(actor, req)
			if err != nil {
				writeM8StudioErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
			return
		}
		q := r.URL.Query()
		entries, groups, scan := studioSvc.ListUserCostLedger(q.Get("group"), q.Get("date"), q.Get("status"))
		writeJSON(w, http.StatusOK, map[string]any{
			"entries":       entries,
			"groups":        groups,
			"scan":          scan,
			"videoUnitRate": studio.DefaultVideoUnitRate,
		})
	})

	mux.HandleFunc("/api/v1/studio/cost-ledger/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Group        string `json:"group"`
			RetryResolve bool   `json:"retryResolve"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		actor := studioActor(r, mode)

		// Pull latest 831 video generation shots to sync into cost ledger automatically
		var extItems []studio.External831CostItem
		for _, b := range a831Svc.ListGenerationBatches(actor.UserID) {
			day := b.UpdatedAt.Format("2006-01-02")
			for idx, sh := range b.Items {
				if sh == nil {
					continue
				}
				if sh.Status == "success" || sh.Status == "skipped_success" {
					sec := float64(sh.RoundedSec)
					if sec <= 0 && sh.Seconds != nil {
						sec = *sh.Seconds
					}
					extItems = append(extItems, studio.External831CostItem{
						ProjectID:   b.ProjectID,
						ProjectName: b.ProjectTitle,
						Chapter:     sh.ChapterCode,
						SceneOrder:  fmt.Sprintf("%02d", idx+1),
						VideoID:     b.ID + "_" + sh.ShotID,
						Description: sh.ShotTitle,
						DurationSec: sec,
						Date:        day,
					})
				} else if sh.Status == "failed" {
					extItems = append(extItems, studio.External831CostItem{
						ProjectID:   b.ProjectID,
						ProjectName: b.ProjectTitle,
						Chapter:     sh.ChapterCode,
						SceneOrder:  fmt.Sprintf("%02d", idx+1),
						VideoID:     b.ID + "_" + sh.ShotID,
						Description: sh.ShotTitle,
						DurationSec: 0,
						Date:        day,
						Failed:      true,
						FailReason:  sh.Reason,
					})
				}
			}
		}

		summary, err := studioSvc.RunCostScan(actor, req.Group, req.RetryResolve, extItems)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		entries, groups, _ := studioSvc.ListCostLedger(req.Group, "", "")
		writeJSON(w, http.StatusOK, map[string]any{
			"scan":    summary,
			"entries": entries,
			"groups":  groups,
		})
	})

	mux.HandleFunc("/api/v1/studio/cost-ledger/export", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		safeDate := sanitizeRouteDateParam(q.Get("date"))
		raw, fileName, cType, err := studioSvc.ExportCostReport(q.Get("format"), safeDate, q.Get("group"))
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		safeFileName := strings.NewReplacer(`"`, "", "\r", "", "\n", "", `\`, "_", "/", "_").Replace(fileName)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", cType)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeFileName))
		_, _ = w.Write(raw)
	})

	// =========================================================================
	// 5. Bug Feedback Submission, Screenshots & Admin Reply Receipt
	// =========================================================================
	mux.HandleFunc("/api/v1/studio/bug-reports", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req studio.SubmitBugReportInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "Bug反馈提交格式无效")
				return
			}
			rep, err := studioSvc.SubmitBugReport(actor, req)
			if err != nil {
				writeM8StudioErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"report": rep})
			return
		}
		reports, unreadReplies, err := studioSvc.ListBugReports(actor)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"reports":       reports,
			"unreadReplies": unreadReplies,
		})
	})

	mux.HandleFunc("/api/v1/studio/bug-reports/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, studio.MaxBugScreenshotBytes+(1<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "问题截图表单无效: "+err.Error())
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少截图字段 file")
			return
		}
		defer file.Close()
		shot, err := studioSvc.UploadBugScreenshot(studioActor(r, mode), hdr.Filename, file)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"screenshot": shot})
	})

	mux.HandleFunc("/api/v1/studio/bug-reports/reply", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if mode == "server" && !requireAdmin(w, r) {
			return
		}
		var req studio.ReplyBugReportInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "回执参数格式无效")
			return
		}
		rep, err := studioSvc.ReplyBugReport(studioActor(r, mode), req)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"report": rep})
	})

	mux.HandleFunc("/api/v1/studio/bug-reports/ack", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			ReportID string `json:"reportId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := studioSvc.AckBugReply(studioActor(r, mode), req.ReportID); err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/v1/studio/bug-reports/media/", func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/studio/bug-reports/media/")
		if err := studioSvc.ServeBugMedia(w, r, studioActor(r, mode), rawID); err != nil {
			writeM8StudioErr(w, err)
		}
	})

	// =========================================================================
	// 6. NAS Remote & Team Shared File Center (nas-files · Strict Sandbox)
	// =========================================================================
	mux.HandleFunc("/api/v1/studio/nas/list", func(w http.ResponseWriter, r *http.Request) {
		items, curDir, cfg, err := studioSvc.ListNASFiles(r.URL.Query().Get("dir"))
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"currentDir": curDir,
			"items":      items,
			"config":     cfg,
		})
	})

	mux.HandleFunc("/api/v1/studio/nas/mkdir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Dir string `json:"dir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "新建目录参数无效")
			return
		}
		created, err := studioSvc.MakeNASDir(studioActor(r, mode), req.Dir)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"dir": created})
	})

	mux.HandleFunc("/api/v1/studio/nas/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, studio.MaxNASUploadBytes+(2<<20))
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "共享文件上传表单无效: "+err.Error())
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少上传文件字段 file")
			return
		}
		defer file.Close()
		dir := defaultStr(r.FormValue("dir"), r.URL.Query().Get("dir"))
		if dir == "." {
			dir = ""
		}
		item, err := studioSvc.UploadNASFile(studioActor(r, mode), dir, hdr.Filename, file)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"item": item})
	})

	mux.HandleFunc("/api/v1/studio/nas/download", func(w http.ResponseWriter, r *http.Request) {
		if err := studioSvc.ServeNASDownload(w, r, studioActor(r, mode), r.URL.Query().Get("path")); err != nil {
			writeM8StudioErr(w, err)
		}
	})

	mux.HandleFunc("/api/v1/studio/nas/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req studio.NASRemoteConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "NAS配置格式无效")
			return
		}
		cfg, err := studioSvc.UpdateNASConfig(studioActor(r, mode), req)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"config": cfg})
	})

	// =========================================================================
	// 7. 831 Assistant Asset Batch Match & Upload (831-asset-upload)
	// =========================================================================
	mux.HandleFunc("/api/v1/831/assets", func(w http.ResponseWriter, r *http.Request) {
		actor := studioActor(r, mode)
		if r.Method == http.MethodPost {
			var req struct {
				ProjectID string `json:"projectId"`
				Category  string `json:"category"`
				Name      string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "新建资产卡格式无效")
				return
			}
			card, err := a831Svc.UpsertAssetCard(actor.UserID, req.ProjectID, req.Category, req.Name)
			if err != nil {
				writeM8StudioErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"card": card})
			return
		}
		q := r.URL.Query()
		pid := q.Get("projectId")
		if pid == "" {
			projs := a831Svc.ListProjects(actor.UserID)
			if len(projs) > 0 {
				pid = projs[0].ID
			}
		}
		cards, err := a831Svc.ListProjectAssets(actor.UserID, pid, q.Get("category"))
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"projectId": pid,
			"cards":     cards,
		})
	})

	mux.HandleFunc("/api/v1/831/assets/match", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			ProjectID string                        `json:"projectId"`
			Category  string                        `json:"category"`
			Files     []assistant831.AssetFileInput `json:"files"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "资产匹配请求无效")
			return
		}
		plan, err := a831Svc.PreviewAssetMatch(studioActor(r, mode).UserID, req.ProjectID, req.Category, req.Files)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
	})

	mux.HandleFunc("/api/v1/831/assets/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			ProjectID string                              `json:"projectId"`
			Queue     []assistant831.AssetUploadQueueItem `json:"queue"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "资产批量上传请求格式无效")
			return
		}
		uid := studioActor(r, mode).UserID
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "831.asset_upload")
		if !okGate {
			return
		}
		results, cards, err := a831Svc.ExecuteAssetBatchUpload(uid, req.ProjectID, req.Queue)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"results": results,
			"cards":   cards,
		})
	})

	mux.HandleFunc("/api/v1/831/assets/media/", func(w http.ResponseWriter, r *http.Request) {
		rawID := strings.TrimPrefix(r.URL.Path, "/api/v1/831/assets/media/")
		if err := a831Svc.ServeAssetMedia(w, r, rawID); err != nil {
			writeM8StudioErr(w, err)
		}
	})

	// =========================================================================
	// 8. Ecosystem Doudizhu & Monopoly Board Game APIs
	// =========================================================================
	mux.HandleFunc("/api/v1/ecosystem/doudizhu/rooms", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"rooms": ecoSvc.ListDdzRooms(ecoActor(r, mode)),
		})
	})

	mux.HandleFunc("/api/v1/ecosystem/doudizhu/create", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Title    string `json:"title"`
			WithBots bool   `json:"withBots"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		rm, err := ecoSvc.CreateDdzRoom(ecoActor(r, mode), req.Title, req.WithBots)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	mux.HandleFunc("/api/v1/ecosystem/doudizhu/join", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RoomID string `json:"roomId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		rm, err := ecoSvc.JoinDdzRoom(ecoActor(r, mode), req.RoomID)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	mux.HandleFunc("/api/v1/ecosystem/doudizhu/act", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req ecosystem.DdzActRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "斗地主操作参数无效")
			return
		}
		rm, err := ecoSvc.ActDdzRoom(ecoActor(r, mode), req)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	mux.HandleFunc("/api/v1/ecosystem/doudizhu/hint", func(w http.ResponseWriter, r *http.Request) {
		cards, err := ecoSvc.HintDdzForActor(ecoActor(r, mode), r.URL.Query().Get("roomId"))
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"cards": cards})
	})

	mux.HandleFunc("/api/v1/ecosystem/monopoly/rooms", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"rooms": ecoSvc.ListMonopolyRooms(),
		})
	})

	mux.HandleFunc("/api/v1/ecosystem/monopoly/create", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Title     string `json:"title"`
			GroupName string `json:"groupName"`
			WithBots  bool   `json:"withBots"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		rm, err := ecoSvc.CreateMonopolyRoom(ecoActor(r, mode), req.Title, req.GroupName, req.WithBots)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	mux.HandleFunc("/api/v1/ecosystem/monopoly/join", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RoomID string `json:"roomId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		rm, err := ecoSvc.JoinMonopolyRoom(ecoActor(r, mode), req.RoomID)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})

	mux.HandleFunc("/api/v1/ecosystem/monopoly/act", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RoomID string `json:"roomId"`
			Action string `json:"action"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		rm, err := ecoSvc.ActMonopolyRoom(ecoActor(r, mode), req.RoomID, req.Action)
		if err != nil {
			writeM8StudioErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"room": rm})
	})
}

func sanitizeRouteDateParam(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
