package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/timeline"
)

func registerEditingRoutes(mux *http.ServeMux, editSvc *editing.Service, licEng *licensing.Engine, mode string) {
	mux.HandleFunc("/api/v1/editing/runtime", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		info, err := editSvc.RuntimeInfo(uid)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, info)
	})

	mux.HandleFunc("/api/v1/editing/sandbox/seed", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		res, err := editSvc.SeedDemoWorkspace(r.Context(), uid)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/editing/sandbox/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 260*1024*1024)
		if err := r.ParseMultipartForm(32 * 1024 * 1024); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传表单失败: "+err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "缺少上传文件字段 file")
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(file)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取上传文件失败")
			return
		}
		subdir := r.FormValue("subdir")
		probed, dispPath, err := editSvc.UploadSandboxFile(r.Context(), uid, subdir, hdr.Filename, raw)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"displayPath": dispPath,
			"media":       probed,
		})
	})

	// 1.的花花剪辑 (huahua-edit)
	mux.HandleFunc("/api/v1/editing/projects", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		switch r.Method {
		case http.MethodGet:
			list, activeID, err := editSvc.ListProjects(uid)
			if err != nil {
				writeEditingErr(w, err)
				return
			}
			var activeProj *editing.EditProject
			for _, p := range list {
				if p.ID == activeID {
					activeProj = p
					break
				}
			}
			if activeProj == nil && len(list) > 0 {
				activeProj = list[0]
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"projects":        list,
				"activeProjectId": activeID,
				"activeProject":   activeProj,
			})
		case http.MethodPost:
			var req editing.CreateProjectRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "请求参数格式无效")
				return
			}
			proj, err := editSvc.CreateProject(uid, req)
			if err != nil {
				writeEditingErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"project": proj})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	mux.HandleFunc("/api/v1/editing/projects/detail", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		pid := r.URL.Query().Get("projectId")
		switch r.Method {
		case http.MethodGet:
			proj, err := editSvc.GetProject(uid, pid)
			if err != nil {
				writeEditingErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"project": proj})
		case http.MethodDelete:
			if err := editSvc.DeleteProject(uid, pid); err != nil {
				writeEditingErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or DELETE required")
		}
	})

	mux.HandleFunc("/api/v1/editing/projects/import-media", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			UserID           string   `json:"userId,omitempty"`
			ProjectID        string   `json:"projectId"`
			Paths            []string `json:"paths"`
			AppendToTimeline bool     `json:"appendToTimeline"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, req.UserID)
		if !ok {
			return
		}
		proj, media, err := editSvc.ImportProjectMedia(r.Context(), uid, req.ProjectID, req.Paths, req.AppendToTimeline)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj, "imported": media})
	})

	mux.HandleFunc("/api/v1/editing/projects/op", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.TimelineOpRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		proj, err := editSvc.ApplyProjectOperation(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj})
	})

	mux.HandleFunc("/api/v1/editing/projects/export-jianying", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.ExportDraftRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.export_jianying")
		if !okGate {
			return
		}
		res, err := editSvc.ExportProjectJianyingDraft(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"export": res})
	})

	// 2. Codex 实时剪辑工作台 (codex-edit)
	mux.HandleFunc("/api/v1/editing/codex/execute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.CodexExecuteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		if err := editSvc.CheckCodexRequest(&req); err != nil {
			writeEditingErr(w, err)
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.codex_execute")
		if !okGate {
			return
		}
		proj, rec, err := editSvc.ExecuteCodexInstruction(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			if rec != nil {
				writeJSON(w, editingErrCode(err), map[string]any{"error": err.Error(), "record": rec})
				return
			}
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj, "record": rec})
	})

	mux.HandleFunc("/api/v1/editing/codex/resolve-duplicate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.ResolveDuplicateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		proj, rec, err := editSvc.CodexResolveDuplicate(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj, "decision": rec})
	})

	mux.HandleFunc("/api/v1/editing/codex/shot-review", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.ShotReviewActionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		proj, err := editSvc.CodexManageShotReview(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj})
	})

	// 3. 剧集粗剪 · 含海外漫剧双模 (drama-roughcut)
	mux.HandleFunc("/api/v1/editing/roughcut/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.RoughCutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		editSvc.CheckRoughCutRequest(&req)
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.roughcut_run")
		if !okGate {
			return
		}
		res, err := editSvc.RunDramaRoughCut(r.Context(), uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// Same as /roughcut/run (same access gate and billing), but runs in the background and
	// reports progress through /api/v1/editing/jobs/detail so the UI can show a real progress bar.
	mux.HandleFunc("/api/v1/editing/roughcut/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.RoughCutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		editSvc.CheckRoughCutRequest(&req)
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.roughcut_run")
		if !okGate {
			return
		}
		job, err := editSvc.StartAsyncJob(uid, "roughcut", "正在准备粗剪…", func(ctx context.Context, update func(int, string, string, int, int, string)) (any, error) {
			res, runErr := editSvc.RunDramaRoughCutWithProgress(ctx, uid, req, func(pct int, stage, logLine string) {
				update(pct, stage, "", -1, 0, logLine)
			})
			finishFeatureAccessGate(licEng, licReceipt, runErr)
			return res, runErr
		})
		if err != nil {
			finishFeatureAccessGate(licEng, licReceipt, err)
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
	})

	mux.HandleFunc("/api/v1/editing/roughcut/review-fix", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.ResolveRoughCutReviewRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		sess, err := editSvc.ResolveRoughCutReviewItem(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"session": sess})
	})

	mux.HandleFunc("/api/v1/editing/roughcut/transfer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			SessionID      string `json:"sessionId"`
			ExportDraftDir string `json:"exportDraftDir"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		proj, draft, err := editSvc.TransferRoughCutSession(uid, req.SessionID, req.ExportDraftDir)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj, "draftExport": draft})
	})

	// 4. 剧集制作工作流 (production-workflow)
	mux.HandleFunc("/api/v1/editing/workflow/checkpoint", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		cp, err := editSvc.InspectWorkflowCheckpoint(uid, r.URL.Query().Get("outputDir"))
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"checkpoint": cp})
	})

	mux.HandleFunc("/api/v1/editing/workflow/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.ProductionWorkflowRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.workflow_run")
		if !okGate {
			return
		}
		cp, err := editSvc.RunProductionWorkflow(r.Context(), uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"checkpoint": cp})
	})

	// 5. 智能混剪 (smart-mix)
	mux.HandleFunc("/api/v1/editing/smart-mix/plan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.SmartMixRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.smart_mix")
		if !okGate {
			return
		}
		res, err := editSvc.PlanSmartMix(r.Context(), uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 6. 剪映一键处理 (jianying-batch)
	mux.HandleFunc("/api/v1/editing/jianying-batch/scan", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		items, err := editSvc.ScanJianyingDrafts(uid, r.URL.Query().Get("draftsRoot"))
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"drafts": items})
	})

	mux.HandleFunc("/api/v1/editing/jianying-batch/apply", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.JianyingBatchApplyRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.jianying_batch")
		if !okGate {
			return
		}
		res, err := editSvc.ApplyJianyingBatch(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": res})
	})

	// 7. 剪映草稿分集 (jianying-draft-split)
	mux.HandleFunc("/api/v1/editing/draft-split/inspect", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.DraftSplitInspectRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		res, err := editSvc.InspectDraftSplit(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/v1/editing/draft-split/execute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.DraftSplitExecuteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.draft_split")
		if !okGate {
			return
		}
		res, err := editSvc.ExecuteDraftSplit(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": res})
	})

	// 8. 剪映草稿共享库 (jianying-draft-library)
	mux.HandleFunc("/api/v1/editing/draft-library/overview", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		ov, err := editSvc.ScanDraftLibraryOverview(uid, r.URL.Query().Get("draftsRoot"))
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, ov)
	})

	mux.HandleFunc("/api/v1/editing/draft-library/archive", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.ArchiveDraftRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		entry, err := editSvc.ArchiveDraftToLibrary(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
	})

	mux.HandleFunc("/api/v1/editing/draft-library/restore", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			ArchiveID        string `json:"archiveId"`
			TargetDraftsRoot string `json:"targetDraftsRoot"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		path, err := editSvc.RestoreDraftFromLibrary(uid, req.ArchiveID, req.TargetDraftsRoot)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"restoredPath": path})
	})

	mux.HandleFunc("/api/v1/editing/draft-library/recycle", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			DraftDir string `json:"draftDir"`
			Reason   string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		rec, err := editSvc.RecycleDraftSafely(uid, req.DraftDir, req.Reason)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"recycled": rec})
	})

	mux.HandleFunc("/api/v1/editing/draft-library/recover", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			RecycleID string `json:"recycleId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		rec, err := editSvc.RecoverRecycledDraft(uid, req.RecycleID)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"recovered": rec})
	})

	mux.HandleFunc("/api/v1/editing/draft-library/batch-migrate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.BatchMigrateDraftsRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "批量迁移请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		res, err := editSvc.BatchMigrateDrafts(uid, req)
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

	mux.HandleFunc("/api/v1/editing/draft-library/batch-delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.BatchDeleteDraftsRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "批量删除请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		res, err := editSvc.BatchDeleteDrafts(uid, req)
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

	mux.HandleFunc("/api/v1/editing/draft-library/open-in-jianying", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.OpenDraftInJianyingRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "剪映打开草稿请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		res, err := editSvc.OpenDraftInJianying(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 9. 首帧封面替换 (first-frame)
	mux.HandleFunc("/api/v1/editing/first-frame/preview", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		pairs, err := editSvc.PreviewFirstFramePairs(uid, r.URL.Query().Get("videoDir"), r.URL.Query().Get("coverDir"))
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pairs": pairs})
	})

	mux.HandleFunc("/api/v1/editing/first-frame/execute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.FirstFrameExecuteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.first_frame")
		if !okGate {
			return
		}
		res, err := editSvc.ExecuteFirstFrameBatch(r.Context(), uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": res})
	})

	// 10. 视频黑边检测器 (video-border-detector)
	mux.HandleFunc("/api/v1/editing/border-detector/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.VideoBorderScanRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.border_detector")
		if !okGate {
			return
		}
		results, err := editSvc.ScanVideoBorders(r.Context(), uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": results})
	})

	// 11. 视频顺序重命名 (video-sequence-rename)
	mux.HandleFunc("/api/v1/editing/sequence-rename/preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.SequenceRenameRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		plan, err := editSvc.PreviewSequenceRename(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
	})

	mux.HandleFunc("/api/v1/editing/sequence-rename/execute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.SequenceRenameRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.sequence_rename")
		if !okGate {
			return
		}
		tx, plan, err := editSvc.ExecuteSequenceRename(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"transaction": tx, "plan": plan})
	})

	mux.HandleFunc("/api/v1/editing/sequence-rename/transactions", func(w http.ResponseWriter, r *http.Request) {
		uid, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId"))
		if !ok {
			return
		}
		list, err := editSvc.ListRenameTransactions(uid)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"transactions": list})
	})

	mux.HandleFunc("/api/v1/editing/sequence-rename/rollback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			TransactionID string `json:"transactionId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		tx, err := editSvc.RollbackSequenceRename(uid, req.TransactionID)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"transaction": tx})
	})

	// 12. M16: 双语字幕精准对齐 (POST /api/v1/editing/subtitles/align)
	mux.HandleFunc("/api/v1/editing/subtitles/align", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.BilingualAlignRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "双语字幕对齐参数格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		res, err := editSvc.AlignBilingualSubtitles(uid, req)
		if err != nil {
			if res != nil {
				writeJSON(w, editingErrCode(err), res)
				return
			}
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 13. M16: Codex 跨电脑三模秒连状态探测与交互式会话
	mux.HandleFunc("/api/v1/editing/codex/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
			return
		}
		if _, ok := requireEditingActor(w, r, mode, r.URL.Query().Get("userId")); !ok {
			return
		}
		var cfg editing.CodexBridgeConfig
		if r.Method == http.MethodPost && r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
			if err != nil {
				writeErr(w, http.StatusBadRequest, "读取 Codex 状态探测参数失败")
				return
			}
			if len(strings.TrimSpace(string(raw))) > 0 {
				if err := json.Unmarshal(raw, &cfg); err != nil {
					writeErr(w, http.StatusBadRequest, "Codex 配置 JSON 格式无效")
					return
				}
			}
		} else {
			q := r.URL.Query()
			cfg.DriverMode = q.Get("driverMode")
			cfg.CLIPath = q.Get("cliPath")
			cfg.BaseURL = q.Get("baseUrl")
			cfg.Model = q.Get("model")
			cfg.Provider = q.Get("provider")
			cfg.ProbeAPI = strings.EqualFold(q.Get("probeApi"), "true") || q.Get("probeApi") == "1"
		}
		status := editSvc.CheckCodexConnection(r.Context(), cfg)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": status,
		})
	})

	mux.HandleFunc("/api/v1/editing/codex/session", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.CodexSessionRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "Codex 会话请求 JSON 格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		res, err := editSvc.RunCodexSession(r.Context(), uid, req)
		if err != nil {
			if res != nil {
				writeJSON(w, editingErrCode(err), map[string]any{"ok": false, "error": err.Error(), "session": res})
				return
			}
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      res.OK,
			"session": res,
		})
	})

	// 14. M16: 自由分集引擎 (5-Mode Flexible Split Plan & Execute)
	mux.HandleFunc("/api/v1/editing/flexible-split/plan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.FlexibleSplitRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "自由分集预览参数 JSON 格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		plan, err := editSvc.PlanFlexibleEpisodeSplit(uid, req)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"plan": plan,
		})
	})

	mux.HandleFunc("/api/v1/editing/flexible-split/execute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req editing.FlexibleSplitExecuteRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "自由分集执行参数 JSON 格式无效")
			return
		}
		uid, ok := requireEditingActor(w, r, mode, "")
		if !ok {
			return
		}
		licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, uid, "editing.draft_split")
		if !okGate {
			return
		}
		res, err := editSvc.ExecuteFlexibleEpisodeSplit(uid, req)
		finishFeatureAccessGate(licEng, licReceipt, err)
		if err != nil {
			writeEditingErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	})
}

func requireEditingActor(w http.ResponseWriter, r *http.Request, mode, requestedUserID string) (string, bool) {
	p := currentPrincipal(r)
	if mode == "server" {
		if p == nil {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return "", false
		}
		reqUID := strings.TrimSpace(requestedUserID)
		if reqUID != "" && reqUID != p.ID {
			writeErr(w, http.StatusForbidden, editing.ErrProjectForbidden.Error())
			return "", false
		}
		return p.ID, true
	}
	if p != nil && strings.TrimSpace(requestedUserID) == "" {
		return p.ID, true
	}
	return defaultStr(requestedUserID, "local-admin"), true
}

func editingErrCode(err error) int {
	switch {
	case errors.Is(err, editing.ErrSandboxForbidden), errors.Is(err, editing.ErrProjectForbidden):
		return http.StatusForbidden
	case errors.Is(err, editing.ErrSandboxBadPath):
		return http.StatusBadRequest
	case errors.Is(err, editing.ErrProjectNotFound):
		return http.StatusNotFound
	case errors.Is(err, timeline.ErrDraftLocked), errors.Is(err, timeline.ErrJianyingProcessBusy), errors.Is(err, timeline.ErrDialogueProtected), errors.Is(err, editing.ErrDuplicateRequest):
		return http.StatusConflict
	case strings.Contains(err.Error(), "积分余额不足"):
		return http.StatusPaymentRequired
	default:
		return http.StatusBadRequest
	}
}

func writeEditingErr(w http.ResponseWriter, err error) {
	code := editingErrCode(err)
	errType := ""
	switch {
	case errors.Is(err, timeline.ErrDialogueProtected):
		errType = "dialogue_protected"
	case errors.Is(err, timeline.ErrDraftLocked):
		errType = "draft_locked"
	case errors.Is(err, timeline.ErrJianyingProcessBusy):
		errType = "jianying_running"
	case errors.Is(err, editing.ErrSandboxForbidden), errors.Is(err, editing.ErrProjectForbidden):
		errType = "forbidden"
	}
	if errType != "" {
		writeJSON(w, code, map[string]any{"error": err.Error(), "errorCode": errType})
		return
	}
	writeErr(w, code, err.Error())
}
