package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/yingce"
)

func registerHuahuaCanvasRoutes(
	mux *http.ServeMux,
	mode string,
	authSvc *auth.Service,
	memberEngine *membership.Engine,
	yingceReg *yingce.Registry,
	yingceChannels *yingce.ChannelStore,
	yingceTasks *yingce.TaskManager,
	yingcePricing *yingce.PricingStore,
	webDir string,
) {
	resolveOptionalPrincipal := func(r *http.Request) (*auth.UserAccount, string, bool) {
		if p := currentPrincipal(r); p != nil {
			isAdmin := p.Role == auth.RoleAdmin && (mode == "server" || (auth.ExtractTokenFromRequest(r) != "" && p.ID != "local-admin"))
			return p, p.ID, isAdmin
		}
		if authSvc != nil {
			if u, err := authSvc.AuthenticateRequest(r); err == nil && u != nil {
				isAdmin := u.Role == auth.RoleAdmin && (mode == "server" || (auth.ExtractTokenFromRequest(r) != "" && u.ID != "local-admin"))
				return u, u.ID, isAdmin
			}
		}
		if mode != "server" {
			return nil, "local-admin", false
		}
		return nil, "", false
	}

	buildWalletSummary := func(userID string) map[string]any {
		if memberEngine == nil || userID == "" {
			return map[string]any{
				"authenticated": false,
				"scale":         membership.MicrocreditScale,
			}
		}
		st, plan, _, _ := memberEngine.GetState(userID)
		teams, activeTeam, _ := memberEngine.ListUserTeams(userID)
		discBps := int64(10000)
		if plan.DiscountBps > 0 {
			discBps = int64(plan.DiscountBps)
		}
		if activeTeam != nil && activeTeam.DiscountBps > 0 {
			discBps = int64(activeTeam.DiscountBps)
		}
		return map[string]any{
			"authenticated": true,
			"userId":        userID,
			"user":          st,
			"plan":          plan,
			"teams":         teams,
			"activeTeam":    activeTeam,
			"discountBps":   discBps,
			"scale":         membership.MicrocreditScale,
		}
	}

	// 1. GET /api/v1/yingce/canvas-bootstrap — Single-roundtrip hydration for standalone Huahua Canvas
	mux.HandleFunc("/api/v1/yingce/canvas-bootstrap", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		u, userID, isAdmin := resolveOptionalPrincipal(r)
		matrix := yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg)
		cfg := yingcePricing.GetConfig()
		var accountInfo any
		if u != nil {
			accountInfo = map[string]any{
				"id":          u.ID,
				"username":    u.Username,
				"displayName": u.DisplayName,
				"role":        u.Role,
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"mode":            mode,
			"isAdmin":         isAdmin,
			"account":         accountInfo,
			"pricing":         cfg,
			"matrix":          matrix,
			"channels":        yingceChannels.ListVisibleChannels(userID, isAdmin),
			"plugins":         yingceReg.ListPlugins(""),
			"providers":       yingceReg.ListProviders(""),
			"stats":           yingceReg.Stats(),
			"wallet":          buildWalletSummary(userID),
			"officialApiOnly": true,
		})
	})

	// 2. GET / PUT / POST /api/v1/yingce/pricing (and /api/v1/portal/admin/yingce/pricing for Webmaster Admin /admin/)
	handlePricing := func(requirePortalAdmin bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			u, _, isAdmin := resolveOptionalPrincipal(r)
			if requirePortalAdmin && !isAdmin {
				if u == nil {
					writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
				} else {
					writeErr(w, http.StatusForbidden, auth.ErrForbidden.Error())
				}
				return
			}

			switch r.Method {
			case http.MethodGet:
				cfg := yingcePricing.GetConfig()
				matrix := yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg)
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":      true,
					"isAdmin": isAdmin,
					"pricing": cfg,
					"matrix":  matrix,
				})
				return

			case http.MethodPut, http.MethodPost:
				if !isAdmin {
					writeErr(w, http.StatusForbidden, "仅平台站长管理员可修改画布计费模式与积分计费规则")
					return
				}
				var req yingce.UpdatePricingInput
				if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
					writeErr(w, http.StatusBadRequest, "计费规则配置 JSON 格式无效")
					return
				}
				actor := "admin"
				if u != nil && u.Username != "" {
					actor = u.Username
				}
				updated, err := yingcePricing.UpdateConfig(req, actor)
				if err != nil {
					writeErr(w, http.StatusBadRequest, err.Error())
					return
				}
				autoSyncCanvas(r)
				matrix := yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg)
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":      true,
					"pricing": updated,
					"matrix":  matrix,
				})
				return

			default:
				writeErr(w, http.StatusMethodNotAllowed, "GET, PUT or POST required")
			}
		}
	}
	mux.HandleFunc("/api/v1/yingce/pricing", handlePricing(false))
	mux.HandleFunc("/api/v1/portal/admin/yingce/pricing", handlePricing(true))

	// 3. Admin channel management proxy under /api/v1/portal/admin/yingce/channels* for Webmaster Admin (/admin/)
	mux.HandleFunc("/api/v1/portal/admin/yingce/channels", func(w http.ResponseWriter, r *http.Request) {
		u, userID, isAdmin := resolveOptionalPrincipal(r)
		if !isAdmin {
			if u == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			} else {
				writeErr(w, http.StatusForbidden, auth.ErrForbidden.Error())
			}
			return
		}
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"channels":  yingceChannels.ListVisibleChannels(userID, true),
				"canBindA6": mode == "server",
				"providers": yingceReg.ListProviders(""),
				"matrix":    yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg),
			})
			return
		}
		if r.Method == http.MethodPost {
			var req yingce.SaveChannelInput
			if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
				writeErr(w, http.StatusBadRequest, "渠道配置 JSON 格式无效")
				return
			}
			view, err := yingceChannels.SaveChannel(userID, true, req)
			if err != nil {
				writeYingceErr(w, err, nil)
				return
			}
			autoSyncCanvas(r)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"channel": view,
				"matrix":  yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg),
			})
			return
		}
		writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
	})

	// Dedicated webmaster-only entry point. The shared API key never travels
	// through the desktop app, model catalog or sidecar configuration.
	handleBinding := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST required")
			return
		}
		u, uid, admin := resolveOptionalPrincipal(r)
		if u == nil {
			writeErr(w, 401, auth.ErrUnauthorized.Error())
			return
		}
		if mode != "server" || !admin || uid == "" || uid == "local-admin" {
			writeErr(w, 403, "请使用云端站长账号管理共享渠道")
			return
		}
		if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
			writeErr(w, 415, "需要 JSON 请求")
			return
		}
		var shared yingce.SharedChannelRequest
		var target any = &shared.CanvasA6Request
		isShared := r.URL.Path == "/api/v1/portal/admin/yingce/channels/shared"
		if isShared {
			target = &shared
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(target) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			writeErr(w, 400, "渠道配置格式无效")
			return
		}
		var result yingce.CanvasA6Result
		var err error
		if isShared {
			result, err = yingceChannels.ConfigureSharedChannel(r.Context(), uid, true, shared)
		} else {
			result, err = yingceChannels.ConfigureCanvasA6(r.Context(), uid, true, shared.CanvasA6Request)
		}
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if result.Bound {
			autoSyncCanvas(r)
		}
		writeJSON(w, 200, result)
	}
	mux.HandleFunc("/api/v1/portal/admin/yingce/channels/a6", handleBinding)
	mux.HandleFunc("/api/v1/portal/admin/yingce/channels/shared", handleBinding)

	// Deliberately return only fields the canvas engine can display. Channel
	// records, credential metadata and upstream URLs stay on this server.
	mux.HandleFunc("/api/v1/yingce/canvas-catalog", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, 405, "GET required")
			return
		}
		u, _, _ := resolveOptionalPrincipal(r)
		if u == nil || u.ID == "local-admin" {
			writeErr(w, 401, auth.ErrUnauthorized.Error())
			return
		}
		catalog := yingce.BuildCanvasModelCatalog(yingcePricing, yingceChannels, yingceReg)
		w.Header().Set("Cache-Control", "private, no-store")
		writeJSON(w, 200, map[string]any{"models": yingce.CanvasSyncedModels(catalog), "defaultModels": yingce.CanvasDefaultModelMap(catalog)})
	})

	handleToggleChannel := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, userID, isAdmin := resolveOptionalPrincipal(r)
		if !isAdmin {
			if u == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			} else {
				writeErr(w, http.StatusForbidden, "仅平台站长管理员可启停官方 API 节点渠道")
			}
			return
		}
		var req struct {
			ChannelID string `json:"channelId"`
			Enabled   bool   `json:"enabled"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求 JSON 无效")
			return
		}
		view, err := yingceChannels.SetChannelEnabled(userID, true, req.ChannelID, req.Enabled)
		if err != nil {
			writeYingceErr(w, err, nil)
			return
		}
		autoSyncCanvas(r)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"channel": view,
			"matrix":  yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg),
		})
	}
	mux.HandleFunc("/api/v1/yingce/channels/toggle", handleToggleChannel)
	mux.HandleFunc("/api/v1/portal/admin/yingce/channels/toggle", handleToggleChannel)

	mux.HandleFunc("/api/v1/portal/admin/yingce/channels/probe", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, userID, isAdmin := resolveOptionalPrincipal(r)
		if !isAdmin {
			if u == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			} else {
				writeErr(w, http.StatusForbidden, auth.ErrForbidden.Error())
			}
			return
		}
		var req yingce.ProbeChannelRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "探测请求 JSON 格式无效")
			return
		}
		res := yingceChannels.ProbeChannel(r.Context(), userID, true, req)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     res.Connected,
			"result": res,
			"matrix": yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg),
		})
	})

	mux.HandleFunc("/api/v1/portal/admin/yingce/channels/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		u, userID, isAdmin := resolveOptionalPrincipal(r)
		if !isAdmin {
			if u == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			} else {
				writeErr(w, http.StatusForbidden, auth.ErrForbidden.Error())
			}
			return
		}
		var req struct {
			ChannelID string `json:"channelId"`
			Version   int64  `json:"version"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req)
		if err := yingceChannels.DeleteChannelVersion(userID, true, req.ChannelID, req.Version); err != nil {
			writeYingceErr(w, err, nil)
			return
		}
		autoSyncCanvas(r)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"matrix": yingcePricing.ComputeCanvasNodesMatrix(yingceChannels, yingceReg),
		})
	})

	// HC-07 · 站长后台「花花画布」页：模型上下架、默认模型、积分单价、立即同步与同步状态
	registerCanvasAdminRoutes(mux, resolveOptionalPrincipal, yingceReg, yingceChannels, yingcePricing)

	// 4. POST /api/v1/yingce/pricing/estimate — Real-time multi-dimensional credit cost quote
	mux.HandleFunc("/api/v1/yingce/pricing/estimate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		_, userID, _ := resolveOptionalPrincipal(r)
		var req struct {
			yingce.QuoteInput
			ChannelID string `json:"channelId,omitempty"`
			TeamID    string `json:"teamId,omitempty"`
			Prompt    string `json:"prompt,omitempty"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "估算请求参数格式无效")
			return
		}
		if req.PromptChars <= 0 && req.Prompt != "" {
			req.PromptChars = len([]rune(req.Prompt))
		}

		// HC-06：报价与扣费同源。有任务管理器时走 TaskManager.QuoteForTask（Submit 冻结积分用的同一函数），
		// 渠道、倍率、会员/小组折扣、首月免扣都由服务端决定，客户端传来的 discountBps / executionMode 不再生效。
		if yingceTasks != nil && userID != "" {
			nodeKind := strings.TrimSpace(req.NodeKind)
			plan, err := yingceTasks.QuoteForTask(yingce.SubmitTaskInput{
				UserID: userID, TeamID: req.TeamID, NodeKind: nodeKind, GenMode: req.GenMode,
				SelectedModel: req.SelectedModel, ChannelID: req.ChannelID,
				Resolution: req.Resolution, Quality: req.Quality, AspectRatio: req.AspectRatio,
				ImageCount: req.ImageCount, Duration: req.DurationSec, GenerateAudio: req.GenerateAudio,
				Prompt: quotePromptPlaceholder(req.Prompt, req.PromptChars),
				Images: make([]yingce.MediaInput, req.RefImageCount),
			})
			if err == yingce.ErrCanvasDuration {
				writeErr(w, 400, err.Error())
				return
			}
			if err == nil && plan.Quote != nil {
				payload := map[string]any{"ok": true, "quote": plan.Quote}
				if memberEngine != nil {
					wallet := yingce.HuahuaWalletFor(memberEngine, userID, 1, "")
					available := yingce.QuoteAvailableMicros(memberEngine, userID, req.TeamID, wallet.AvailableMicros)
					payload["availableMicros"] = available
					payload["sufficient"] = available >= plan.Quote.PayableMicros
				}
				writeJSON(w, http.StatusOK, payload)
				return
			}
		}

		// Resolve effective channel execution mode & rate multiplier
		execMode := "local_synth"
		rateMult := 1.0
		if yingceChannels != nil {
			prov := ""
			if yingceReg != nil && req.SelectedModel != "" {
				for _, m := range yingceReg.RecommendedModels() {
					if strings.EqualFold(m.ModelID, req.SelectedModel) {
						prov = m.ProviderID
						break
					}
				}
			}
			if chRec, _, err := yingceChannels.ResolveForTaskWithModel(userID, req.ChannelID, prov, req.SelectedModel); err == nil && chRec != nil {
				execMode = chRec.ExecutionMode
				if chRec.RateMultiplier > 0 {
					rateMult = chRec.RateMultiplier
				}
			}
		}
		if req.ExecutionMode == "" {
			req.ExecutionMode = execMode
		}
		if req.ChannelRateMultiplier <= 0 {
			req.ChannelRateMultiplier = rateMult
		}

		// Resolve user's membership / team discount
		if req.DiscountBps <= 0 && memberEngine != nil && userID != "" {
			disc := int64(10000)
			scope := "personal"
			if _, plan, _, _ := memberEngine.GetState(userID); plan.DiscountBps > 0 {
				disc = int64(plan.DiscountBps)
			}
			if _, activeTeam, _ := memberEngine.ListUserTeams(userID); activeTeam != nil {
				scope = "team"
				if activeTeam.DiscountBps > 0 {
					disc = int64(activeTeam.DiscountBps)
				}
			}
			req.DiscountBps = disc
			if req.AccountScope == "" {
				req.AccountScope = scope
			}
		}

		quote := yingcePricing.EstimateQuote(req.QuoteInput)
		if quote.NeedsDuration {
			writeErr(w, 400, yingce.ErrCanvasDuration.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"quote": quote,
		})
	})

	// 5. POST /api/v1/yingce/script/breakdown — Smart Script-to-Storyboard Node Graph Breakdown
	mux.HandleFunc("/api/v1/yingce/script/breakdown", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Title       string `json:"title"`
			Script      string `json:"script"`
			AspectRatio string `json:"aspectRatio"`
			MaxShots    int    `json:"maxShots"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "剧本拆场参数无效")
			return
		}
		scriptText := strings.TrimSpace(req.Script)
		if scriptText == "" {
			writeErr(w, http.StatusBadRequest, "请先在剧本节点中输入剧情或场次正文")
			return
		}
		ratio := strings.TrimSpace(req.AspectRatio)
		if ratio == "" {
			ratio = "9:16"
		}
		maxShots := req.MaxShots
		if maxShots <= 0 || maxShots > 12 {
			maxShots = 6
		}

		breakdown := deterministicScriptToCanvasBreakdown(req.Title, scriptText, ratio, maxShots)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"breakdown": breakdown,
		})
	})

	// 6. Standalone Huahua Canvas App Entry (/canvas and /canvas/)
	serveStandaloneCanvasEntry := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET or HEAD required")
			return
		}
		if strings.TrimSpace(webDir) == "" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("Huahua Canvas Standalone Engine Ready (" + mode + ")"))
			return
		}
		indexFile := filepath.Join(webDir, "index.html")
		if info, err := os.Stat(indexFile); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexFile)
	}
	mux.HandleFunc("/canvas", func(w http.ResponseWriter, r *http.Request) {
		target := "/canvas/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
	})
	mux.HandleFunc("/canvas/", serveStandaloneCanvasEntry)
}

type BreakdownNodeItem struct {
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Prompt       string `json:"prompt"`
	GenMode      string `json:"genMode,omitempty"`
	AspectRatio  string `json:"aspectRatio,omitempty"`
	DurationSec  int    `json:"durationSec,omitempty"`
	ShotSize     string `json:"shotSize,omitempty"`
	CameraMotion string `json:"cameraMotion,omitempty"`
	LinkRole     string `json:"linkRole,omitempty"` // "character" | "scene" | "shot" | "audio"
}

var speakerPrefixRe = regexp.MustCompile(`^([\p{Han}A-Za-z0-9]{1,8})[：:]\s*(.+)$`)

func deterministicScriptToCanvasBreakdown(title, scriptText, ratio string, maxShots int) []BreakdownNodeItem {
	rawLines := strings.FieldsFunc(scriptText, func(r rune) bool {
		return r == '\n' || r == '\r'
	})

	var cleanLines []string
	var speakers []string
	seenSpeaker := make(map[string]bool)
	sceneHint := ""

	for _, line := range rawLines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		cleanLines = append(cleanLines, t)
		if sceneHint == "" && (strings.Contains(t, "景") || strings.HasPrefix(t, "【") || strings.Contains(t, "场")) {
			sceneHint = t
		}
		if m := speakerPrefixRe.FindStringSubmatch(t); len(m) == 3 {
			sp := strings.TrimSpace(m[1])
			if sp != "旁白" && sp != "场次" && sp != "场景" && sp != "镜头" && !seenSpeaker[sp] {
				seenSpeaker[sp] = true
				speakers = append(speakers, sp)
			}
		}
	}

	if len(speakers) == 0 {
		speakers = []string{"核心主角"}
	}
	if len(speakers) > 2 {
		speakers = speakers[:2]
	}
	if sceneHint == "" {
		sceneHint = defaultStr(strings.TrimSpace(title), "核心戏剧冲突主场景")
	}

	var out []BreakdownNodeItem
	for _, sp := range speakers {
		out = append(out, BreakdownNodeItem{
			Kind:        "character",
			Title:       "角色设定 · " + sp,
			Prompt:      sp + " 角色三视图设定卡（正视/侧视/全身），服装纹理与面部特征高辨识度，纯色干净参考背景，电影级轮廓光。",
			GenMode:     "character_sheet",
			AspectRatio: "1:1",
			LinkRole:    "character",
		})
	}

	out = append(out, BreakdownNodeItem{
		Kind:        "scene",
		Title:       "主场景 · " + truncateScriptRune(sceneHint, 14),
		Prompt:      "影视级场景空镜概念设定图：" + truncateScriptRune(sceneHint, 72) + "，空间层次纵深感强，戏剧化冷暖光影氛围。",
		GenMode:     "txt2img",
		AspectRatio: ratio,
		LinkRole:    "scene",
	})

	// Segment lines into storyboard shots
	var shotSegments []string
	for _, l := range cleanLines {
		for _, seg := range strings.FieldsFunc(l, func(r rune) bool {
			return r == '。' || r == '！' || r == '？' || r == '；'
		}) {
			s := strings.TrimSpace(seg)
			if len([]rune(s)) >= 4 {
				shotSegments = append(shotSegments, s)
			}
		}
	}
	if len(shotSegments) == 0 {
		shotSegments = []string{truncateScriptRune(scriptText, 80)}
	}
	if len(shotSegments) > maxShots {
		shotSegments = shotSegments[:maxShots]
	}

	motions := []string{"推镜头", "跟拍", "环绕", "固定", "摇镜", "拉镜头"}
	sizes := []string{"全景", "中景", "近景", "特写", "中景", "远景"}

	for idx, seg := range shotSegments {
		motion := motions[idx%len(motions)]
		shotSize := sizes[idx%len(sizes)]
		out = append(out, BreakdownNodeItem{
			Kind:         "storyboard",
			Title:        "分镜 #" + string(rune('1'+idx)),
			Prompt:       "【" + shotSize + "·" + motion + "】" + seg + "，人物神态与服装保持上游角色参考一致，电影级光影。",
			GenMode:      "multi_ref",
			AspectRatio:  ratio,
			DurationSec:  5,
			ShotSize:     shotSize,
			CameraMotion: motion,
			LinkRole:     "shot",
		})
	}

	// Add a dialogue/narration TTS node if dialogue exists
	for _, l := range cleanLines {
		if m := speakerPrefixRe.FindStringSubmatch(l); len(m) == 3 {
			out = append(out, BreakdownNodeItem{
				Kind:     "audio",
				Title:    "台词配音 · " + m[1],
				Prompt:   strings.TrimSpace(m[2]),
				GenMode:  "emotion_pro",
				LinkRole: "audio",
			})
			break
		}
	}

	return out
}

func truncateScriptRune(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

// ---------------------------------------------------------------------------
// HC-07 · 站长后台「花花画布」页
// ---------------------------------------------------------------------------

// autoSyncCanvas 在站长改了模型、售价或渠道之后调用：引擎在运行就异步下发一次 huahua-sync；
// 没在运行只记录「引擎未启动」，下次引擎启动时 ensureRunning 会自动同步。
func autoSyncCanvas(r *http.Request) {
	mgr := currentYingceSidecar()
	if mgr == nil {
		return
	}
	origin := resolveCoreLoopbackOrigin(r)
	if mgr.runningTarget() == "" {
		_ = mgr.TriggerSync(origin, "auto")
		return
	}
	go func() { _ = mgr.TriggerSync(origin, "auto") }()
}

func canvasSyncStatusPayload() map[string]any {
	mgr := currentYingceSidecar()
	if mgr == nil {
		return map[string]any{"engineRunning": false, "lastResult": "", "lastModelCount": 0}
	}
	st, running := mgr.SyncStatus()
	out := map[string]any{
		"engineRunning":  running,
		"lastResult":     st.LastResult,
		"lastError":      st.LastError,
		"lastTrigger":    st.LastTrigger,
		"lastModelCount": st.LastModelCount,
		"lastDefaults":   st.LastDefaults,
		// HC-17：没同步成功的模型数量和原因
		"lastFailedCount": st.LastFailedCount,
		"lastFailures":    st.LastFailures,
	}
	if !st.LastAttemptAt.IsZero() {
		out["lastAttemptAt"] = st.LastAttemptAt
	}
	if !st.LastSuccessAt.IsZero() {
		out["lastSuccessAt"] = st.LastSuccessAt
	}
	return out
}

func registerCanvasAdminRoutes(
	mux *http.ServeMux,
	resolve func(r *http.Request) (*auth.UserAccount, string, bool),
	yingceReg *yingce.Registry,
	yingceChannels *yingce.ChannelStore,
	yingcePricing *yingce.PricingStore,
) {
	// 只有站长（平台管理员）可用：与 /api/v1/portal/admin/yingce/pricing 相同的判定
	requireCanvasAdmin := func(w http.ResponseWriter, r *http.Request) (string, bool) {
		u, _, isAdmin := resolve(r)
		if !isAdmin {
			if u == nil {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			} else {
				writeErr(w, http.StatusForbidden, "仅站长可管理花花画布的模型与同步")
			}
			return "", false
		}
		actor := "admin"
		if u != nil && u.Username != "" {
			actor = u.Username
		}
		return actor, true
	}
	catalogPayload := func() map[string]any {
		catalog := yingce.BuildCanvasModelCatalog(yingcePricing, yingceChannels, yingceReg)
		listed := 0
		for _, m := range catalog {
			if m.Listed {
				listed++
			}
		}
		cfg := yingcePricing.GetConfig()
		return map[string]any{
			"ok":               true,
			"capabilities":     yingce.CanvasCapabilities,
			"models":           catalog,
			"listedCount":      listed,
			"defaultModels":    yingce.CanvasDefaultModelMap(catalog),
			"currencyUnitName": cfg.CurrencyUnitName,
			"sync":             canvasSyncStatusPayload(),
		}
	}
	writeCatalogErr := func(w http.ResponseWriter, err error) {
		if errors.Is(err, yingce.ErrCanvasModelNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
	}

	// GET 模型目录（含已下架的），每项带 listed / isDefault / defaultPinned / 积分单价
	mux.HandleFunc("/api/v1/portal/admin/yingce/canvas-models", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		if _, ok := requireCanvasAdmin(w, r); !ok {
			return
		}
		writeJSON(w, http.StatusOK, catalogPayload())
	})

	// POST {modelKey, listed}：上架 / 下架
	mux.HandleFunc("/api/v1/portal/admin/yingce/canvas-models/listing", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor, ok := requireCanvasAdmin(w, r)
		if !ok {
			return
		}
		var req struct {
			ModelKey string `json:"modelKey"`
			Listed   *bool  `json:"listed"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil || strings.TrimSpace(req.ModelKey) == "" || req.Listed == nil {
			writeErr(w, http.StatusBadRequest, "需要 modelKey 和 listed")
			return
		}
		catalog := yingce.BuildCanvasModelCatalog(yingcePricing, yingceChannels, yingceReg)
		if err := yingcePricing.SetCanvasModelListed(catalog, req.ModelKey, *req.Listed, actor); err != nil {
			writeCatalogErr(w, err)
			return
		}
		autoSyncCanvas(r)
		writeJSON(w, http.StatusOK, catalogPayload())
	})

	// POST {modelKey, supported}：文本模型是否支持图片输入；supported 为 null 恢复自动识别（HC-13）
	mux.HandleFunc("/api/v1/portal/admin/yingce/canvas-models/image-input", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor, ok := requireCanvasAdmin(w, r)
		if !ok {
			return
		}
		var req struct {
			ModelKey  string `json:"modelKey"`
			Supported *bool  `json:"supported"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil || strings.TrimSpace(req.ModelKey) == "" {
			writeErr(w, http.StatusBadRequest, "需要 modelKey")
			return
		}
		catalog := yingce.BuildCanvasModelCatalog(yingcePricing, yingceChannels, yingceReg)
		if err := yingcePricing.SetCanvasImageInput(catalog, req.ModelKey, req.Supported, actor); err != nil {
			writeCatalogErr(w, err)
			return
		}
		autoSyncCanvas(r)
		writeJSON(w, http.StatusOK, catalogPayload())
	})

	// POST {capability, modelKey}：指定默认模型；modelKey 为空恢复自动
	mux.HandleFunc("/api/v1/portal/admin/yingce/canvas-models/default", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor, ok := requireCanvasAdmin(w, r)
		if !ok {
			return
		}
		var req struct {
			Capability string `json:"capability"`
			ModelKey   string `json:"modelKey"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求 JSON 无效")
			return
		}
		catalog := yingce.BuildCanvasModelCatalog(yingcePricing, yingceChannels, yingceReg)
		if err := yingcePricing.SetCanvasDefaultModel(catalog, req.Capability, req.ModelKey, actor); err != nil {
			writeCatalogErr(w, err)
			return
		}
		autoSyncCanvas(r)
		writeJSON(w, http.StatusOK, catalogPayload())
	})

	// POST {modelKey, basePoints}：改积分单价（写入价格规则）
	mux.HandleFunc("/api/v1/portal/admin/yingce/canvas-models/price", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		actor, ok := requireCanvasAdmin(w, r)
		if !ok {
			return
		}
		var req struct {
			ModelKey   string  `json:"modelKey"`
			BasePoints float64 `json:"basePoints"`
			PriceUnit  string  `json:"priceUnit"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil || strings.TrimSpace(req.ModelKey) == "" {
			writeErr(w, http.StatusBadRequest, "需要 modelKey 和 basePoints")
			return
		}
		catalog := yingce.BuildCanvasModelCatalog(yingcePricing, yingceChannels, yingceReg)
		if err := yingcePricing.SetCanvasModelRate(catalog, req.ModelKey, req.BasePoints, req.PriceUnit, actor); err != nil {
			writeCatalogErr(w, err)
			return
		}
		autoSyncCanvas(r)
		writeJSON(w, http.StatusOK, catalogPayload())
	})

	// POST：立即同步。引擎未运行时 200 + synced:false + message「引擎未启动，下次启动时自动同步」
	mux.HandleFunc("/api/v1/portal/admin/yingce/canvas-sync", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		if _, ok := requireCanvasAdmin(w, r); !ok {
			return
		}
		mgr := currentYingceSidecar()
		if mgr == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "synced": false, "message": errCanvasEngineNotRunning.Error(), "status": canvasSyncStatusPayload()})
			return
		}
		err := mgr.TriggerSync(resolveCoreLoopbackOrigin(r), "manual")
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "synced": true, "message": canvasSyncDoneMessage(), "status": canvasSyncStatusPayload()})
		case errors.Is(err, errCanvasEngineNotRunning):
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "synced": false, "message": err.Error(), "status": canvasSyncStatusPayload()})
		default:
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "synced": false, "error": "同步失败：" + err.Error(), "status": canvasSyncStatusPayload()})
		}
	})

	// GET：上次同步的时间与结果
	mux.HandleFunc("/api/v1/portal/admin/yingce/canvas-sync/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		if _, ok := requireCanvasAdmin(w, r); !ok {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": canvasSyncStatusPayload()})
	})
}

// quotePromptPlaceholder 报价只需要字数：没有原文时用等长占位串。
func quotePromptPlaceholder(prompt string, chars int) string {
	if prompt != "" || chars <= 0 {
		return prompt
	}
	if chars > 200000 {
		chars = 200000
	}
	return strings.Repeat("字", chars)
}
