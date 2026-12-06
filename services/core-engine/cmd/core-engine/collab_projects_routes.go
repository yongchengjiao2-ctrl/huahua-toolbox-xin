package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/collab"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/yingce"
)

func writeProjectErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, collab.ErrProjectNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, collab.ErrProjectForbidden), errors.Is(err, collab.ErrPermissionDenied):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, collab.ErrProjectBadInput):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeCollabErr(w, err)
	}
}

func resolveActorMember(r *http.Request, mode string, authSvc *auth.Service) (collab.ProjectMember, bool) {
	p := currentPrincipal(r)
	userID := resolveUserID(r, "", mode)
	isAdmin := mode != "server" || (p != nil && p.Role == auth.RoleAdmin)
	uname := userID
	disp := "创作者"
	if p != nil {
		if strings.TrimSpace(p.Username) != "" {
			uname = p.Username
		}
		if strings.TrimSpace(p.DisplayName) != "" {
			disp = p.DisplayName
		} else {
			disp = uname
		}
		isAdmin = p.Role == auth.RoleAdmin
	} else if authSvc != nil {
		if u, ok := authSvc.FindUser(userID); ok && u != nil {
			uname = u.Username
			disp = defaultStr(u.DisplayName, u.Username)
			if u.Role == auth.RoleAdmin {
				isAdmin = true
			}
		}
	}
	return collab.ProjectMember{
		UserID:      userID,
		Username:    uname,
		DisplayName: disp,
		Role:        collab.RoleOwner,
	}, isAdmin
}

func registerCollabProjectRoutes(
	mux *http.ServeMux,
	mode string,
	authSvc *auth.Service,
	projectStore *collab.ProjectStore,
	collabHub *collab.Hub,
	yingceChannels *yingce.ChannelStore,
	yingceTasks *yingce.TaskManager,
	licEng *licensing.Engine,
	memberEngine *membership.Engine,
) {
	if mux == nil || projectStore == nil || collabHub == nil {
		return
	}

	mux.HandleFunc("/api/v1/collab/projects", func(w http.ResponseWriter, r *http.Request) {
		actor, isAdmin := resolveActorMember(r, mode, authSvc)

		switch r.Method {
		case http.MethodGet:
			list := projectStore.ListForUser(actor.UserID, isAdmin)
			writeJSON(w, http.StatusOK, map[string]any{
				"projects": list,
			})
		case http.MethodPost:
			var req struct {
				Title           string   `json:"title"`
				TotalEpisodes   int      `json:"totalEpisodes"`
				AspectRatio     string   `json:"aspectRatio"`
				MemberUsernames []string `json:"memberUsernames"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "新建项目参数格式无效")
				return
			}
			var extras []collab.ProjectMember
			for _, rawName := range req.MemberUsernames {
				clean := strings.TrimSpace(rawName)
				if clean == "" || authSvc == nil {
					continue
				}
				if u, ok := authSvc.FindUser(clean); ok && u != nil && u.Status == auth.StatusActive {
					extras = append(extras, collab.ProjectMember{
						UserID:      u.ID,
						Username:    u.Username,
						DisplayName: defaultStr(u.DisplayName, u.Username),
						Role:        collab.RoleEditor,
					})
				}
			}
			proj, err := projectStore.CreateProject(req.Title, req.TotalEpisodes, req.AspectRatio, actor, extras)
			if err != nil {
				writeProjectErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"project": proj})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		}
	})

	mux.HandleFunc("/api/v1/collab/projects/members", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor, isAdmin := resolveActorMember(r, mode, authSvc)
		var req struct {
			ProjectID      string `json:"projectId"`
			TargetUserID   string `json:"targetUserId"`
			TargetUsername string `json:"targetUsername"`
			Username       string `json:"username"`
			Role           string `json:"role"`
			Remove         bool   `json:"remove"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "成员参数格式无效")
			return
		}
		lookup := defaultStr(strings.TrimSpace(req.TargetUserID), defaultStr(strings.TrimSpace(req.TargetUsername), strings.TrimSpace(req.Username)))
		if lookup == "" {
			writeErr(w, http.StatusBadRequest, "请输入需要添加或修改的成员账号")
			return
		}

		targetMember := collab.ProjectMember{
			UserID:   lookup,
			Username: lookup,
			Role:     collab.RoomRole(defaultStr(strings.TrimSpace(req.Role), "editor")),
		}
		if authSvc != nil {
			u, ok := authSvc.FindUser(lookup)
			if !ok || u == nil {
				if !req.Remove {
					writeErr(w, http.StatusNotFound, fmt.Sprintf("未找到账号 %q，请确认对方已注册", lookup))
					return
				}
			} else {
				targetMember.UserID = u.ID
				targetMember.Username = u.Username
				targetMember.DisplayName = defaultStr(u.DisplayName, u.Username)
			}
		}

		proj, err := projectStore.UpsertMember(req.ProjectID, actor.UserID, isAdmin, targetMember, req.Remove, collabHub)
		if err != nil {
			writeProjectErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj})
	})

	mux.HandleFunc("/api/v1/collab/projects/episodes/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor, isAdmin := resolveActorMember(r, mode, authSvc)
		var req struct {
			ProjectID string `json:"projectId"`
			EpisodeNo int    `json:"episodeNo"`
			Title     string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "打开分集请求参数无效")
			return
		}
		if req.EpisodeNo <= 0 {
			req.EpisodeNo = 1
		}
		proj, ep, roomSnap, role, err := projectStore.OpenEpisode(req.ProjectID, req.EpisodeNo, req.Title, actor, isAdmin, collabHub)
		if err != nil {
			writeProjectErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"project": proj,
			"episode": ep,
			"roomId":  ep.RoomID,
			"role":    role,
			"room":    roomSnap,
		})
	})

	mux.HandleFunc("/api/v1/collab/projects/episodes/script", func(w http.ResponseWriter, r *http.Request) {
		actor, isAdmin := resolveActorMember(r, mode, authSvc)

		if r.Method == http.MethodGet {
			projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
			epNo, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("episodeNo")))
			if epNo <= 0 {
				epNo = 1
			}
			proj, ep, role, err := projectStore.GetEpisode(projectID, epNo, actor.UserID, isAdmin)
			if err != nil {
				writeProjectErr(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"project": proj,
				"episode": ep,
				"role":    role,
			})
			return
		}

		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
			return
		}

		var req struct {
			ProjectID     string `json:"projectId"`
			EpisodeNo     int    `json:"episodeNo"`
			Mode          string `json:"mode"` // save | adapt_original | adapt_script | push_canvas
			NovelText     string `json:"novelText"`
			OriginalText  string `json:"originalText"`
			ScriptText    string `json:"scriptText"`
			Status        string `json:"status"`
			ChannelID     string `json:"channelId"`
			SelectedModel string `json:"selectedModel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "分集剧本参数格式无效")
			return
		}
		if req.EpisodeNo <= 0 {
			req.EpisodeNo = 1
		}
		proj, curEp, _, err := projectStore.GetEpisode(req.ProjectID, req.EpisodeNo, actor.UserID, isAdmin)
		if err != nil {
			writeProjectErr(w, err)
			return
		}

		switch strings.TrimSpace(req.Mode) {
		case "adapt_original", "adapt_script":
			sourceText := strings.TrimSpace(req.NovelText)
			if req.Mode == "adapt_script" && strings.TrimSpace(req.OriginalText) != "" {
				sourceText = strings.TrimSpace(req.OriginalText)
			}
			if sourceText == "" {
				sourceText = defaultStr(strings.TrimSpace(curEp.NovelText), strings.TrimSpace(curEp.OriginalText))
			}

			generated := ""
			usedModel := "offline-studio-adapt"
			usedRealChannel := false

			if yingceChannels != nil && yingceTasks != nil && strings.TrimSpace(sourceText) != "" {
				if chRec, creds, chErr := yingceChannels.ResolveForTask(actor.UserID, req.ChannelID, defaultStr(req.SelectedModel, "deepseek-chat")); chErr == nil && chRec != nil && chRec.ID != "sys-yingce-studio" && len(creds) > 0 {
					instruction := "你是资深漫剧编剧，请将提供的小说片段改写为强节奏、高画面感的漫剧原创文本，避免照抄原句。"
					if req.Mode == "adapt_script" {
						instruction = "你是资深漫剧分镜编剧，请将小说正文拆解为标准漫剧分集剧本，包含：第XX集、场次：X-1、人物：列表、画面：[景别] 描述、角色名：台词。"
					}
					licReceipt, okGate := enforceFeatureAccessGate(w, r, licEng, actor.UserID, "canvas.ai_generate")
					if !okGate {
						return
					}
					task, tErr := yingceTasks.Submit(r.Context(), yingce.SubmitTaskInput{
						UserID:        actor.UserID,
						ActorName:     actor.DisplayName,
						NodeKind:      "script",
						Title:         fmt.Sprintf("%s 第%02d集改编", proj.Title, req.EpisodeNo),
						Instructions:  instruction,
						Prompt:        sourceText,
						SelectedModel: req.SelectedModel,
						ChannelID:     req.ChannelID,
					})
					finishFeatureAccessGate(licEng, licReceipt, tErr)
					if tErr == nil && task != nil && strings.TrimSpace(task.TextContent) != "" {
						generated = strings.TrimSpace(task.TextContent)
						usedModel = defaultStr(task.SelectedModel, "llm-gateway")
						usedRealChannel = true
					}
				}
			}

			if generated == "" {
				generated = collab.BuildOfflineAdaptation(req.Mode, proj.Title, req.EpisodeNo, sourceText)
			}

			nextOrig := req.OriginalText
			nextScript := req.ScriptText
			if req.Mode == "adapt_original" {
				nextOrig = generated
			} else {
				nextScript = generated
			}
			savedEp, sErr := projectStore.UpdateEpisodeScript(req.ProjectID, req.EpisodeNo, req.NovelText, nextOrig, nextScript, req.Status, actor, isAdmin)
			if sErr != nil {
				writeProjectErr(w, sErr)
				return
			}
			var userWallet any
			if memberEngine != nil {
				if st, _, _, mErr := memberEngine.GetState(actor.UserID); mErr == nil {
					userWallet = st
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"episode":         savedEp,
				"generatedText":   generated,
				"usedModel":       usedModel,
				"usedRealChannel": usedRealChannel,
				"user":            userWallet,
			})

		case "push_canvas":
			proj, ep, _, _, openErr := projectStore.OpenEpisode(req.ProjectID, req.EpisodeNo, "", actor, isAdmin, collabHub)
			if openErr != nil {
				writeProjectErr(w, openErr)
				return
			}
			scriptBody := defaultStr(strings.TrimSpace(req.ScriptText), defaultStr(strings.TrimSpace(ep.ScriptText), defaultStr(strings.TrimSpace(req.OriginalText), strings.TrimSpace(ep.OriginalText))))
			if req.ScriptText != "" || req.NovelText != "" || req.OriginalText != "" {
				if saved, sErr := projectStore.UpdateEpisodeScript(req.ProjectID, req.EpisodeNo, req.NovelText, req.OriginalText, req.ScriptText, "working", actor, isAdmin); sErr == nil {
					ep = saved
				}
			}
			nodes, edges := collab.ParseScriptToCanvasNodes(proj.Title, req.EpisodeNo, scriptBody, proj.AspectRatio)
			res, impErr := collabHub.ImportNodesAndEdgesForUser(ep.RoomID, actor.UserID, actor.DisplayName, isAdmin, nodes, edges)
			if impErr != nil {
				writeProjectErr(w, impErr)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":       true,
				"episode":  ep,
				"roomId":   ep.RoomID,
				"imported": res,
			})

		default: // "save"
			savedEp, sErr := projectStore.UpdateEpisodeScript(req.ProjectID, req.EpisodeNo, req.NovelText, req.OriginalText, req.ScriptText, req.Status, actor, isAdmin)
			if sErr != nil {
				writeProjectErr(w, sErr)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"episode": savedEp,
			})
		}
	})

	mux.HandleFunc("/api/v1/collab/projects/episodes/template", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor, isAdmin := resolveActorMember(r, mode, authSvc)
		var req struct {
			ProjectID  string `json:"projectId"`
			EpisodeNo  int    `json:"episodeNo"`
			TemplateID string `json:"templateId"` // novel_to_original | novel_to_script | episode_full_pipeline
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "模板参数格式无效")
			return
		}
		if req.EpisodeNo <= 0 {
			req.EpisodeNo = 1
		}
		proj, ep, _, _, err := projectStore.OpenEpisode(req.ProjectID, req.EpisodeNo, "", actor, isAdmin, collabHub)
		if err != nil {
			writeProjectErr(w, err)
			return
		}
		nodes, edges := collab.BuildTemplateNodes(req.TemplateID, proj.Title, req.EpisodeNo, proj.AspectRatio)
		res, err := collabHub.ImportNodesAndEdgesForUser(ep.RoomID, actor.UserID, actor.DisplayName, isAdmin, nodes, edges)
		if err != nil {
			writeProjectErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"roomId":   ep.RoomID,
			"imported": res,
		})
	})
}
