package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/collab"
	"huahua-toolbox/core-engine/internal/skillhub"
	"huahua-toolbox/core-engine/internal/yingce"
)

type collabStudioBridge struct {
	hub *collab.Hub
}

func (b *collabStudioBridge) ListCanvasRooms(userID string, isAdmin bool) []yingce.StudioCanvasSummary {
	if b.hub == nil {
		return nil
	}
	snaps := b.hub.ListRoomsForUser(userID, isAdmin)
	out := make([]yingce.StudioCanvasSummary, 0, len(snaps))
	for _, s := range snaps {
		maxX, maxY := 0.0, 0.0
		for _, n := range s.Nodes {
			if n != nil {
				if n.X > maxX {
					maxX = n.X
				}
				if n.Y > maxY {
					maxY = n.Y
				}
			}
		}
		out = append(out, yingce.StudioCanvasSummary{
			ID:        s.ID,
			Name:      s.Name,
			OwnerID:   s.OwnerID,
			NodeCount: len(s.Nodes),
			EdgeCount: len(s.Edges),
			MaxX:      maxX,
			MaxY:      maxY,
			UpdatedAt: s.UpdatedAt,
		})
	}
	return out
}

func (b *collabStudioBridge) CreateCanvasRoom(name, userID, displayName string) (yingce.StudioCanvasSummary, error) {
	if b.hub == nil {
		return yingce.StudioCanvasSummary{}, errors.New("collab hub unavailable")
	}
	snap := b.hub.CreateRoomForUser(name, userID, displayName)
	return yingce.StudioCanvasSummary{
		ID:        snap.ID,
		Name:      snap.Name,
		OwnerID:   snap.OwnerID,
		NodeCount: len(snap.Nodes),
		EdgeCount: len(snap.Edges),
		UpdatedAt: snap.UpdatedAt,
	}, nil
}

func (b *collabStudioBridge) RenameCanvasRoom(roomID, newName, userID string, isAdmin bool) error {
	if b.hub == nil {
		return errors.New("collab hub unavailable")
	}
	_, err := b.hub.RenameRoomForUser(roomID, newName, userID, isAdmin)
	return err
}

func (b *collabStudioBridge) DeleteCanvasRoom(roomID, userID string, isAdmin bool) (string, error) {
	if b.hub == nil {
		return "", errors.New("collab hub unavailable")
	}
	return b.hub.DeleteRoomForUser(roomID, userID, isAdmin)
}

func (b *collabStudioBridge) ExportCanvasBundle(roomID, userID string, isAdmin bool) ([]byte, error) {
	if b.hub == nil {
		return nil, errors.New("collab hub unavailable")
	}
	bundle, err := b.hub.ExportProject(roomID, userID, isAdmin)
	if err != nil {
		return nil, err
	}
	return json.Marshal(bundle)
}

func (b *collabStudioBridge) ImportCanvasBundle(roomID, userID, actor string, isAdmin bool, rawJSON []byte) error {
	if b.hub == nil {
		return errors.New("collab hub unavailable")
	}
	var bundle collab.CanvasProjectBundle
	if err := json.Unmarshal(rawJSON, &bundle); err != nil {
		return err
	}
	_, err := b.hub.ImportProject(roomID, userID, actor, isAdmin, bundle)
	return err
}

func (b *collabStudioBridge) ImportNodesToCanvas(
	roomID, userID, actor string,
	isAdmin bool,
	nodes []yingce.StudioCanvasNodeSpec,
	edges []yingce.StudioCanvasEdgeSpec,
) ([]string, error) {
	if b.hub == nil {
		return nil, errors.New("collab hub unavailable")
	}
	cNodes := make([]*collab.CanvasNode, 0, len(nodes))
	for _, n := range nodes {
		cn := &collab.CanvasNode{
			ID:            n.ID,
			Kind:          n.Kind,
			Title:         n.Title,
			Prompt:        n.Prompt,
			SelectedModel: n.SelectedModel,
			ProducedModel: n.ProducedModel,
			GenMode:       n.GenMode,
			AspectRatio:   n.AspectRatio,
			DurationSec:   n.DurationSec,
			MediaURL:      n.MediaURL,
			TextContent:   n.TextContent,
			Status:        n.Status,
			X:             n.X,
			Y:             n.Y,
		}
		if n.ShotSize != "" || n.CameraMotion != "" || n.DurationSec > 0 {
			cn.Storyboard = &collab.StoryboardSpec{
				ShotSize:     n.ShotSize,
				CameraMotion: n.CameraMotion,
				DurationSec:  n.DurationSec,
				AspectRatio:  n.AspectRatio,
			}
		}
		cNodes = append(cNodes, cn)
	}
	cEdges := make([]*collab.CanvasEdge, 0, len(edges))
	for _, e := range edges {
		cEdges = append(cEdges, &collab.CanvasEdge{
			FromID: e.FromID,
			ToID:   e.ToID,
			Label:  e.Label,
		})
	}
	res, err := b.hub.ImportNodesAndEdgesForUser(roomID, userID, actor, isAdmin, cNodes, cEdges)
	if err != nil {
		return nil, err
	}
	return res.ImportedNodeIDs, nil
}

func registerYingceDramaStudioRoutes(
	mux *http.ServeMux,
	mode string,
	dataDir string,
	authSvc *auth.Service,
	collabHub *collab.Hub,
	skillSvc *skillhub.Service,
	yingceTasks *yingce.TaskManager,
) (*yingce.DramaStudioStore, error) {
	bridge := &collabStudioBridge{hub: collabHub}
	skillBridge := func(skillIDs []string) []yingce.StudioSkillSummary {
		if skillSvc == nil {
			return nil
		}
		actor := skillhub.Actor{UserID: "local-admin", Username: "studio", Role: "admin", LoggedIn: true}
		var out []yingce.StudioSkillSummary
		for _, id := range skillIDs {
			if item, err := skillSvc.GetSkill(actor, id); err == nil && item != nil {
				out = append(out, yingce.StudioSkillSummary{
					ID:             item.ID,
					Name:           item.Name,
					Category:       item.Category,
					Purpose:        item.Purpose,
					PromptTemplate: item.PromptTemplate,
					UsageGuide:     item.UsageGuide,
				})
			}
		}
		return out
	}

	store, err := yingce.NewDramaStudioStore(dataDir, yingceTasks, bridge, skillBridge)
	if err != nil {
		return nil, err
	}

	resolveCaller := func(r *http.Request) (userID, displayName string, isAdmin bool, ok bool) {
		if p := currentPrincipal(r); p != nil {
			adm := p.Role == auth.RoleAdmin && (mode == "server" || p.ID != "")
			return p.ID, defaultStr(p.DisplayName, p.Username), adm, true
		}
		if authSvc != nil {
			if u, aErr := authSvc.AuthenticateRequest(r); aErr == nil && u != nil {
				adm := u.Role == auth.RoleAdmin
				return u.ID, defaultStr(u.DisplayName, u.Username), adm, true
			}
		}
		if mode != "server" {
			return "local-admin", "本机创作者", true, true
		}
		return "", "", false, false
	}

	writeStudioErr := func(w http.ResponseWriter, err error, task *yingce.GenerationTask) {
		if errors.Is(err, yingce.ErrStudioNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, yingce.ErrStudioForbidden) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeYingceErr(w, err, task)
	}

	// 1. Built-in Yingce Templates, Style Presets, Workshop Modes & 10-Column Shot Table Spec
	mux.HandleFunc("/api/v1/yingce/studio/templates", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                  true,
			"stylePresets":        yingce.BuiltinDramaStylePresets(),
			"extractionTemplates": yingce.BuiltinExtractionTemplates(),
			"storyboardTemplate":  yingce.BuiltinContinuousCinemaTemplate(),
			"workshop":            yingce.BuiltinWorkshopMetadata(),
			"materialTypes":       yingce.ConfirmedMaterialTypeLabels,
			"shotTableFields":     yingce.ShotTableFields,
			"shotTableWidths":     yingce.DefaultShotTableWidths,
		})
	})

	// 2. Projects List & Creation
	mux.HandleFunc("/api/v1/yingce/studio/projects", func(w http.ResponseWriter, r *http.Request) {
		userID, displayName, isAdmin, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		switch r.Method {
		case http.MethodGet:
			list := store.ListProjects(userID, isAdmin, r.URL.Query().Get("status"), r.URL.Query().Get("q"))
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":       true,
				"projects": list,
			})
		case http.MethodPost:
			var req yingce.CreateProjectInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "创建短剧项目参数无效")
				return
			}
			view, err := store.CreateProject(userID, displayName, req)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"project": view,
			})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	// 3. Project ZIP Bundle Import
	mux.HandleFunc("/api/v1/yingce/studio/projects/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		userID, displayName, _, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		var rawZip []byte
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if strings.Contains(ct, "multipart/form-data") {
			if err := r.ParseMultipartForm(64 << 20); err != nil {
				writeErr(w, http.StatusBadRequest, "解析上传项目 ZIP 失败")
				return
			}
			file, _, err := r.FormFile("file")
			if err != nil {
				writeErr(w, http.StatusBadRequest, "未找到上传文件字段 file")
				return
			}
			defer file.Close()
			rawZip, _ = io.ReadAll(io.LimitReader(file, 64<<20))
		} else {
			rawZip, _ = io.ReadAll(io.LimitReader(r.Body, 64<<20))
		}
		view, err := store.ImportProjectZip(userID, displayName, rawZip)
		if err != nil {
			writeStudioErr(w, err, nil)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"project": view,
		})
	})

	// 4. Project-scoped Subroutes (/api/v1/yingce/studio/projects/{projectId}/...)
	mux.HandleFunc("/api/v1/yingce/studio/projects/", func(w http.ResponseWriter, r *http.Request) {
		userID, displayName, isAdmin, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/yingce/studio/projects/")
		rest = strings.Trim(rest, "/")
		if rest == "" {
			writeErr(w, http.StatusBadRequest, "missing projectId")
			return
		}
		parts := strings.SplitN(rest, "/", 2)
		projectID := parts[0]
		subPath := ""
		if len(parts) == 2 {
			subPath = parts[1]
		}

		switch subPath {
		case "":
			switch r.Method {
			case http.MethodGet:
				detail, err := store.GetProjectDetail(projectID, userID, isAdmin)
				if err != nil {
					writeStudioErr(w, err, nil)
					return
				}
				detail["ok"] = true
				writeJSON(w, http.StatusOK, detail)
			case http.MethodPut, http.MethodPost:
				var req yingce.UpdateProjectInput
				if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
					writeErr(w, http.StatusBadRequest, "项目设置 JSON 格式无效")
					return
				}
				view, err := store.UpdateProject(projectID, userID, isAdmin, req)
				if err != nil {
					writeStudioErr(w, err, nil)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "project": view})
			case http.MethodDelete:
				if err := store.DeleteProject(projectID, userID, isAdmin); err != nil {
					writeStudioErr(w, err, nil)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			default:
				writeErr(w, http.StatusMethodNotAllowed, "GET, PUT, POST or DELETE required")
			}

		case "export":
			rawZip, filename, err := store.ExportProjectZip(projectID, userID, isAdmin)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(rawZip)

		case "chapters":
			if r.Method != http.MethodPost && r.Method != http.MethodPut {
				writeErr(w, http.StatusMethodNotAllowed, "POST required")
				return
			}
			var req yingce.UpsertChapterInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "章节数据格式无效")
				return
			}
			ch, err := store.UpsertChapter(projectID, userID, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chapter": ch})

		case "chapters/delete":
			var req struct {
				ChapterID string `json:"chapterId"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			if err := store.DeleteChapter(projectID, req.ChapterID, userID, isAdmin); err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})

		case "chapters/restore":
			var req struct {
				ChapterID string `json:"chapterId"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			ch, err := store.RestoreChapterBackup(projectID, req.ChapterID, userID, isAdmin)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chapter": ch})

		case "chapters/screenplay":
			var req struct {
				ChapterID     string `json:"chapterId"`
				SelectedModel string `json:"selectedModel,omitempty"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "参数无效")
				return
			}
			ch, task, err := store.ConvertChapterToScreenplay(r.Context(), projectID, req.ChapterID, userID, displayName, req.SelectedModel, isAdmin)
			if err != nil {
				writeStudioErr(w, err, task)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chapter": ch, "task": task})

		case "chapters/workshop":
			var req yingce.DramaWorkshopRequest
			if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "剧作工坊参数格式无效")
				return
			}
			results, task, err := store.RunDramaWorkshop(r.Context(), projectID, userID, displayName, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, task)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results, "task": task})

		case "chapters/workshop-apply":
			var req yingce.ApplyWorkshopWritebackInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "写回参数格式无效")
				return
			}
			touched, err := store.ApplyWorkshopWriteback(projectID, userID, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chapters": touched})

		case "chapters/extract-assets":
			var req struct {
				ChapterID     string `json:"chapterId"`
				TemplateID    string `json:"templateId"` // original | four-panel | side-portrait
				SelectedModel string `json:"selectedModel,omitempty"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "提取资产请求参数无效")
				return
			}
			cands, task, err := store.ExtractChapterAssets(r.Context(), projectID, req.ChapterID, req.TemplateID, req.SelectedModel, userID, displayName, isAdmin)
			if err != nil {
				writeStudioErr(w, err, task)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "candidates": cands, "task": task})

		case "chapters/generate-storyboard":
			var req struct {
				ChapterID       string `json:"chapterId"`
				SelectedModel   string `json:"selectedModel,omitempty"`
				ReplaceExisting bool   `json:"replaceExisting"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "生成分镜请求参数无效")
				return
			}
			shots, task, err := store.GenerateChapterStoryboard(r.Context(), projectID, req.ChapterID, req.SelectedModel, userID, displayName, req.ReplaceExisting, isAdmin)
			if err != nil {
				writeStudioErr(w, err, task)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "shots": shots, "task": task})

		case "materials":
			var req yingce.SaveMaterialInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "资料格式无效")
				return
			}
			mat, err := store.SaveConfirmedMaterial(projectID, userID, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "material": mat})

		case "materials/delete":
			var req struct {
				MaterialID string `json:"materialId"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			if err := store.DeleteConfirmedMaterial(projectID, req.MaterialID, userID, isAdmin); err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})

		case "candidates/review":
			var req struct {
				CandidateID string `json:"candidateId"`
				yingce.ReviewCandidateInput
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "候选审核参数无效")
				return
			}
			asset, err := store.ReviewCandidate(projectID, req.CandidateID, userID, isAdmin, req.ReviewCandidateInput)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "asset": asset})

		case "assets":
			var req yingce.UpsertProjectAssetInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "项目资产参数格式无效")
				return
			}
			asset, err := store.UpsertProjectAsset(projectID, userID, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "asset": asset})

		case "assets/delete":
			var req struct {
				AssetID string `json:"assetId"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			if err := store.DeleteProjectAsset(projectID, req.AssetID, userID, isAdmin); err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})

		case "assets/generate-image":
			var req struct {
				AssetID       string `json:"assetId"`
				SelectedModel string `json:"selectedModel,omitempty"`
				AspectRatio   string `json:"aspectRatio,omitempty"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "参数无效")
				return
			}
			asset, task, err := store.GenerateAssetImage(r.Context(), projectID, req.AssetID, req.SelectedModel, req.AspectRatio, userID, displayName, isAdmin)
			if err != nil {
				writeStudioErr(w, err, task)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "asset": asset, "task": task})

		case "shots":
			var req yingce.UpsertShotInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "分镜参数格式无效")
				return
			}
			shot, err := store.UpsertShot(projectID, userID, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "shot": shot})

		case "shots/delete":
			var req struct {
				ShotID string `json:"shotId"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
			if err := store.DeleteShot(projectID, req.ShotID, userID, isAdmin); err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})

		case "shots/generate-stage":
			var req struct {
				ShotID string `json:"shotId"`
				yingce.GenerateShotStageInput
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "分镜生成参数无效")
				return
			}
			shot, art, task, err := store.GenerateShotStage(r.Context(), projectID, req.ShotID, userID, displayName, isAdmin, req.GenerateShotStageInput)
			if err != nil {
				writeStudioErr(w, err, task)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "shot": shot, "artifact": art, "task": task})

		case "shots/select-artifact":
			var req struct {
				ShotID     string `json:"shotId"`
				Stage      string `json:"stage"`
				ArtifactID string `json:"artifactId"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "参数无效")
				return
			}
			shot, err := store.SelectShotArtifact(projectID, req.ShotID, req.Stage, req.ArtifactID, userID, isAdmin)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "shot": shot})

		case "shots/send-to-canvas":
			var req struct {
				ShotID string `json:"shotId"`
				yingce.SendShotToCanvasInput
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "发送到关联画布参数无效")
				return
			}
			res, err := store.SendShotToCanvas(projectID, req.ShotID, userID, displayName, isAdmin, req.SendShotToCanvasInput)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})

		default:
			writeErr(w, http.StatusNotFound, "未知的短剧项目操作路径: "+subPath)
		}
	})

	// 5. Free Canvases & Project Linked Canvases + Recycle Bin + Linked Project Sidebar Context
	mux.HandleFunc("/api/v1/yingce/studio/canvases", func(w http.ResponseWriter, r *http.Request) {
		userID, displayName, isAdmin, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		switch r.Method {
		case http.MethodGet:
			scope := r.URL.Query().Get("scope") // free | project | all
			projectID := r.URL.Query().Get("projectId")
			trashed := r.URL.Query().Get("trashed") == "1" || r.URL.Query().Get("trashed") == "true"
			list := store.ListCanvases(userID, isAdmin, scope, projectID, trashed)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "canvases": list})

		case http.MethodPost:
			var req yingce.CreateStudioCanvasInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "新建画布参数无效")
				return
			}
			cv, err := store.CreateStudioCanvas(userID, displayName, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "canvas": cv})

		case http.MethodPut:
			var req struct {
				RoomID string `json:"roomId"`
				yingce.UpdateStudioCanvasInput
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "更新画布参数无效")
				return
			}
			if err := store.UpdateStudioCanvas(req.RoomID, userID, isAdmin, req.UpdateStudioCanvasInput); err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})

		case http.MethodDelete:
			roomID := strings.TrimSpace(r.URL.Query().Get("roomId"))
			if roomID == "" {
				var req struct {
					RoomID string `json:"roomId"`
				}
				_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
				roomID = strings.TrimSpace(req.RoomID)
			}
			if err := store.PermanentDeleteCanvas(roomID, userID, isAdmin); err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})

		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, POST, PUT or DELETE required")
		}
	})

	mux.HandleFunc("/api/v1/yingce/studio/canvases/context", func(w http.ResponseWriter, r *http.Request) {
		userID, _, isAdmin, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		roomID := strings.TrimSpace(r.URL.Query().Get("roomId"))
		payload := store.GetCanvasContext(roomID, userID, isAdmin)
		payload["ok"] = true
		writeJSON(w, http.StatusOK, payload)
	})

	// 6. Creation Conversations & Project Chapter Agent + Save-to-Chapters
	mux.HandleFunc("/api/v1/yingce/studio/conversations", func(w http.ResponseWriter, r *http.Request) {
		userID, displayName, isAdmin, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		switch r.Method {
		case http.MethodGet:
			list := store.ListConversations(userID, isAdmin, r.URL.Query().Get("projectId"))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "conversations": list})

		case http.MethodPost:
			var req yingce.SendConversationMessageInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "创作对话请求格式无效")
				return
			}
			conv, msg, task, err := store.SendConversationMessage(r.Context(), userID, displayName, isAdmin, req)
			if err != nil {
				writeStudioErr(w, err, task)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":           true,
				"conversation": conv,
				"message":      msg,
				"task":         task,
			})

		case http.MethodDelete:
			convID := strings.TrimSpace(r.URL.Query().Get("conversationId"))
			if err := store.DeleteConversation(convID, userID, isAdmin); err != nil {
				writeStudioErr(w, err, nil)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})

		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET, POST or DELETE required")
		}
	})

	mux.HandleFunc("/api/v1/yingce/studio/conversations/save-to-chapter", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		userID, _, isAdmin, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		var req yingce.SaveMessageToChapterInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "保存到章节参数无效")
			return
		}
		saved, err := store.SaveMessageToChapters(userID, isAdmin, req)
		if err != nil {
			writeStudioErr(w, err, nil)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chapters": saved})
	})

	// 7. Active Injected Skills & Unified 5-D Creation & Linked Canvas Asset History
	mux.HandleFunc("/api/v1/yingce/studio/active-skills", func(w http.ResponseWriter, r *http.Request) {
		userID, _, _, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skillIds": store.GetActiveSkills(userID)})
		case http.MethodPut, http.MethodPost:
			var req struct {
				SkillIDs []string `json:"skillIds"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "参数无效")
				return
			}
			updated, err := store.SetActiveSkills(userID, req.SkillIDs)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skillIds": updated})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or PUT required")
		}
	})

	mux.HandleFunc("/api/v1/yingce/studio/history", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		userID, _, isAdmin, ok := resolveCaller(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		q := r.URL.Query()
		items := store.ListUnifiedHistory(
			userID,
			isAdmin,
			q.Get("modality"),
			q.Get("sourceType"),
			q.Get("projectId"),
			q.Get("canvasId"),
			q.Get("q"),
		)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"items": items,
		})
	})

	return store, nil
}
