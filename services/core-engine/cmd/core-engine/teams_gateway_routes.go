package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/yingce"
)

// isOfficialChannelAdmin strictly verifies that the caller holds a genuine signed RoleAdmin token
// (never granting channel mutation privileges to the unauthenticated local-admin fallback on client PCs!).
func isOfficialChannelAdmin(r *http.Request, mode string) bool {
	p := currentPrincipal(r)
	if p == nil || p.Role != auth.RoleAdmin {
		return false
	}
	if mode == "server" {
		return true
	}
	// In desktop local mode, require an explicit signed admin JWT (not the unauthenticated local-admin fallback)
	return auth.ExtractTokenFromRequest(r) != "" && p.ID != "local-admin"
}

func resolveRemoteOfficialServerURL(licEng *licensing.Engine) string {
	if envURL := strings.TrimRight(strings.TrimSpace(os.Getenv("HUAHUA_OFFICIAL_API_SERVER")), "/"); envURL != "" {
		return envURL
	}
	if licEng != nil && licEng.Remote() != nil {
		pub := licEng.Remote().PublicView()
		if pub.Mode != "" && pub.Mode != "local" && strings.TrimSpace(pub.ServerURL) != "" {
			return strings.TrimRight(strings.TrimSpace(pub.ServerURL), "/")
		}
	}
	return ""
}

func registerTeamAndOfficialGatewayRoutes(
	mux *http.ServeMux,
	mode string,
	authSvc *auth.Service,
	memberEngine *membership.Engine,
	licEng *licensing.Engine,
	yingceReg *yingce.Registry,
	yingceChannels *yingce.ChannelStore,
	yingceTasks *yingce.TaskManager,
	httpClient *http.Client,
) {
	officialGw := yingce.NewOfficialGateway(yingceReg, yingceChannels, yingceTasks, memberEngine, httpClient)
	proxyClient := httpClient
	if proxyClient == nil {
		proxyClient = &http.Client{Timeout: 240 * time.Second}
	}

	writeTeamErr := func(w http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, membership.ErrTeamForbidden):
			writeErr(w, http.StatusForbidden, err.Error())
		case errors.Is(err, membership.ErrTeamNotFound), errors.Is(err, membership.ErrTeamMemberMissing):
			writeErr(w, http.StatusNotFound, err.Error())
		default:
			writeErr(w, http.StatusBadRequest, err.Error())
		}
	}

	resolveTargetAccount := func(rawUserID, rawUsername string) (string, string, string) {
		uid := strings.TrimSpace(rawUserID)
		uname := strings.TrimSpace(rawUsername)
		if uid != "" {
			if u, ok := authSvc.FindUser(uid); ok && u != nil {
				return u.ID, u.Username, u.DisplayName
			}
			return uid, uname, uid
		}
		if uname != "" {
			if u, ok := authSvc.FindUser(uname); ok && u != nil {
				return u.ID, u.Username, u.DisplayName
			}
		}
		return "", "", ""
	}

	// =========================================================================
	// Team / Group ("小组") + Unified Leader ("统一负责人") Self-Service & Member APIs
	// =========================================================================
	mux.HandleFunc("/api/v1/teams/my", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		userID := resolveUserID(r, r.URL.Query().Get("userId"), mode)
		st, _, _, _ := memberEngine.GetState(userID)
		teams, activeTeam, teamLedgers := memberEngine.ListUserTeams(userID)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"user":            st,
			"teams":           teams,
			"activeTeam":      activeTeam,
			"teamLedgers":     teamLedgers,
			"scale":           membership.MicrocreditScale,
			"officialApiOnly": true,
		})
	})

	mux.HandleFunc("/api/v1/teams/detail", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		teamID := strings.TrimSpace(r.URL.Query().Get("teamId"))
		summary, ledgers, err := memberEngine.GetTeamDetail(userID, isAdmin, teamID)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"team":    summary,
			"ledgers": ledgers,
			"scale":   membership.MicrocreditScale,
		})
	})

	mux.HandleFunc("/api/v1/teams/create", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin

		var req struct {
			Name                  string `json:"name"`
			Description           string `json:"description"`
			InitialTransferPoints int64  `json:"initialTransferPoints"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "创建小组请求格式无效")
			return
		}
		leaderName := ""
		if p != nil {
			leaderName = p.DisplayName
		}
		summary, err := memberEngine.CreateTeam(userID, isAdmin, membership.CreateTeamInput{
			Name:               req.Name,
			Description:        req.Description,
			LeaderUserID:       userID,
			LeaderName:         leaderName,
			InitialTransferPts: req.InitialTransferPoints,
		})
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		st, _, _, _ := memberEngine.GetState(userID)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"team": summary,
			"user": st,
		})
	})

	mux.HandleFunc("/api/v1/teams/join", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		var req struct {
			InviteCode string `json:"inviteCode"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "加入小组参数格式无效")
			return
		}
		uname, disp := "", ""
		if p != nil {
			uname = p.Username
			disp = p.DisplayName
		}
		summary, err := memberEngine.JoinTeamByInviteCode(userID, uname, disp, req.InviteCode)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		st, _, _, _ := memberEngine.GetState(userID)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"team": summary,
			"user": st,
		})
	})

	mux.HandleFunc("/api/v1/teams/billing-preference", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		userID := resolveUserID(r, "", mode)
		var req struct {
			ActiveTeamID      string `json:"activeTeamId"`
			BillingPreference string `json:"billingPreference"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "切换扣费模式参数无效")
			return
		}
		st, activeTeam, err := memberEngine.SetUserTeamBillingPreference(userID, req.ActiveTeamID, req.BillingPreference)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"user":       st,
			"activeTeam": activeTeam,
		})
	})

	mux.HandleFunc("/api/v1/teams/pool/fund", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		userID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		var req struct {
			TeamID string `json:"teamId"`
			Points int64  `json:"points"`
			Note   string `json:"note"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "划入小组资金池参数无效")
			return
		}
		summary, st, err := memberEngine.FundTeamFromPersonal(userID, isAdmin, req.TeamID, req.Points, req.Note)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"team": summary,
			"user": st,
		})
	})

	mux.HandleFunc("/api/v1/teams/members/add", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		actorID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		var req struct {
			TeamID             string `json:"teamId"`
			MemberUserID       string `json:"memberUserId"`
			MemberUsername     string `json:"memberUsername"`
			MemberDisplayName  string `json:"memberDisplayName"`
			DailyLimitPoints   int64  `json:"dailyLimitPoints"`
			MonthlyLimitPoints int64  `json:"monthlyLimitPoints"`
			TotalLimitPoints   int64  `json:"totalLimitPoints"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "添加组员请求格式无效")
			return
		}
		targetUID, targetUname, targetDisp := resolveTargetAccount(req.MemberUserID, req.MemberUsername)
		if targetUID == "" {
			writeErr(w, http.StatusBadRequest, "未找到对应的成员账号（请填写已注册的用户名或用户 ID）")
			return
		}
		if strings.TrimSpace(req.MemberDisplayName) != "" {
			targetDisp = strings.TrimSpace(req.MemberDisplayName)
		}
		summary, err := memberEngine.AddTeamMemberDirect(
			actorID, isAdmin, req.TeamID, targetUID, targetUname, targetDisp,
			req.DailyLimitPoints, req.MonthlyLimitPoints, req.TotalLimitPoints,
		)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	mux.HandleFunc("/api/v1/teams/members/quota", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		actorID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		var req membership.UpdateMemberQuotaInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "成员配额参数格式无效")
			return
		}
		summary, err := memberEngine.UpdateTeamMemberQuota(actorID, isAdmin, req)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	mux.HandleFunc("/api/v1/teams/members/remove", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		actorID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		var req struct {
			TeamID       string `json:"teamId"`
			MemberUserID string `json:"memberUserId"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "移除组员参数格式无效")
			return
		}
		targetUID := strings.TrimSpace(req.MemberUserID)
		if targetUID == "" {
			targetUID = actorID // Self-leave when omitted
		}
		summary, err := memberEngine.RemoveTeamMember(actorID, isAdmin, req.TeamID, targetUID)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	mux.HandleFunc("/api/v1/teams/leader/transfer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		actorID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		var req struct {
			TeamID            string `json:"teamId"`
			NewLeaderUserID   string `json:"newLeaderUserId"`
			NewLeaderUsername string `json:"newLeaderUsername"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "移交负责人参数格式无效")
			return
		}
		nextUID, _, nextDisp := resolveTargetAccount(req.NewLeaderUserID, req.NewLeaderUsername)
		if nextUID == "" {
			writeErr(w, http.StatusBadRequest, "未找到目标负责人账号")
			return
		}
		summary, err := memberEngine.TransferTeamLeader(actorID, isAdmin, req.TeamID, nextUID, nextDisp)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	mux.HandleFunc("/api/v1/teams/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		p := currentPrincipal(r)
		actorID := resolveUserID(r, "", mode)
		isAdmin := p != nil && p.Role == auth.RoleAdmin
		var req struct {
			TeamID          string `json:"teamId"`
			Name            string `json:"name"`
			Description     string `json:"description"`
			ResetInviteCode bool   `json:"resetInviteCode"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "小组设置参数格式无效")
			return
		}
		summary, err := memberEngine.UpdateTeamSettings(actorID, isAdmin, req.TeamID, req.Name, req.Description, "", req.ResetInviteCode, 0)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	// =========================================================================
	// Super-Admin Team Governance Routes (/api/v1/admin/teams*)
	// =========================================================================
	mux.HandleFunc("/api/v1/admin/teams", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"teams": memberEngine.ListAllTeamsAdmin(),
			"scale": membership.MicrocreditScale,
		})
	})

	mux.HandleFunc("/api/v1/admin/teams/create", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			Name               string `json:"name"`
			Description        string `json:"description"`
			LeaderUserID       string `json:"leaderUserId"`
			LeaderUsername     string `json:"leaderUsername"`
			LeaderName         string `json:"leaderName"`
			AdminGrantPoints   int64  `json:"adminGrantPoints"`
			AdminGrantBonusFen int64  `json:"adminGrantBonusFen"`
			DiscountBps        int64  `json:"discountBps"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "后台创建小组参数格式无效")
			return
		}
		leaderUID, _, leaderDisp := resolveTargetAccount(req.LeaderUserID, req.LeaderUsername)
		if leaderUID == "" {
			writeErr(w, http.StatusBadRequest, "请指定有效的小组统一负责人账号 (leaderUserId 或 leaderUsername)")
			return
		}
		if strings.TrimSpace(req.LeaderName) != "" {
			leaderDisp = strings.TrimSpace(req.LeaderName)
		}
		adminActor := "admin"
		if p := currentPrincipal(r); p != nil && p.Username != "" {
			adminActor = p.Username
		}
		summary, err := memberEngine.CreateTeam(leaderUID, true, membership.CreateTeamInput{
			Name:                req.Name,
			Description:         req.Description,
			LeaderUserID:        leaderUID,
			LeaderName:          leaderDisp,
			AdminGrantPoints:    req.AdminGrantPoints,
			AdminGrantBonusFen:  req.AdminGrantBonusFen,
			DiscountBps:         req.DiscountBps,
			CreatedByAdminActor: adminActor,
		})
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	mux.HandleFunc("/api/v1/admin/teams/grant", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			TeamID   string `json:"teamId"`
			Points   int64  `json:"points"`
			BonusFen int64  `json:"bonusFen"`
			Note     string `json:"note"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "发放小组资金参数无效")
			return
		}
		adminActor := "admin"
		if p := currentPrincipal(r); p != nil && p.Username != "" {
			adminActor = p.Username
		}
		summary, err := memberEngine.AdminGrantTeamCredits(req.TeamID, req.Points, req.BonusFen, req.Note, adminActor)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	mux.HandleFunc("/api/v1/admin/teams/status", func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			TeamID          string `json:"teamId"`
			Name            string `json:"name"`
			Description     string `json:"description"`
			Status          string `json:"status"`
			DiscountBps     int64  `json:"discountBps"`
			ResetInviteCode bool   `json:"resetInviteCode"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "更新小组状态参数无效")
			return
		}
		summary, err := memberEngine.UpdateTeamSettings("admin", true, req.TeamID, req.Name, req.Description, req.Status, req.ResetInviteCode, req.DiscountBps)
		if err != nil {
			writeTeamErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "team": summary})
	})

	// =========================================================================
	// Embedded Yingce Canvas v1.3.23 Live Bridge Context & Official Gateway Proxy
	// =========================================================================
	mux.HandleFunc("/api/v1/yingce/bridge/context", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, http.StatusMethodNotAllowed, "GET required")
			return
		}
		// In desktop local mode, if connected to a remote official cloud server and caller supplied a cloud Bearer token, forward to cloud!
		remoteURL := resolveRemoteOfficialServerURL(licEng)
		rawTok := auth.ExtractTokenFromRequest(r)
		if mode == "local" && remoteURL != "" && rawTok != "" {
			upReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, remoteURL+"/api/v1/yingce/bridge/context", nil)
			if err == nil {
				upReq.Header.Set("Authorization", "Bearer "+rawTok)
				if mID := r.Header.Get(licensing.HeaderMachineID); mID != "" {
					upReq.Header.Set(licensing.HeaderMachineID, mID)
				}
				if upResp, doErr := proxyClient.Do(upReq); doErr == nil {
					defer upResp.Body.Close()
					if upResp.StatusCode == http.StatusOK {
						w.Header().Set("Content-Type", "application/json; charset=utf-8")
						w.WriteHeader(http.StatusOK)
						_, _ = io.Copy(w, upResp.Body)
						return
					}
				}
			}
		}

		userID := resolveUserID(r, r.URL.Query().Get("userId"), mode)
		st, plan, _, _ := memberEngine.GetState(userID)
		teams, activeTeam, _ := memberEngine.ListUserTeams(userID)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"officialApiOnly": true,
			"yingceVersion":   "1.3.23",
			"scale":           membership.MicrocreditScale,
			"user":            st,
			"plan":            plan,
			"teams":           teams,
			"activeTeam":      activeTeam,
			"models":          yingceReg.RecommendedModels(),
		})
	})

	mux.HandleFunc("/api/v1/yingce/official-gateway/", func(w http.ResponseWriter, r *http.Request) {
		subpath := strings.TrimPrefix(r.URL.Path, "/api/v1/yingce/official-gateway")
		teamID := strings.TrimSpace(r.Header.Get("X-Huahua-Team-Id"))
		// HC-06：生成结果的签名下载地址（引擎取结果时不带登录态，只认签名）
		if officialGw.ServeSignedMedia(w, r, subpath) {
			return
		}

		// When running on client desktop (--mode local) connected to a remote Official Cloud Server,
		// forward transparently so official upstream API keys NEVER reside on the client machine!
		remoteURL := resolveRemoteOfficialServerURL(licEng)
		rawTok := auth.ExtractTokenFromRequest(r)

		// HC-21：画布引擎的请求（网关 Key 校验通过）必须写明真实操作者，缺了直接拒绝，不猜、不兜底。
		caller, internal := authenticateYingceInternalGateway(r)
		if internal {
			if status, msg := caller.reject(mode, r.Method, subpath); status != 0 {
				writeErr(w, status, msg)
				return
			}
		}
		if mode == "local" && internal {
			if caller.requireLogin {
				// An authenticated local-only project may load its own read-only
				// metadata. Never forward the local session or allow paid requests.
				if caller.offlineReads && r.Method == http.MethodGet && teamID == "" {
					switch strings.TrimRight(subpath, "/") {
					case "/v1/huahua/wallet", "/v1/huahua/price-state", "/v1/models", "/huahua/wallet", "/huahua/price-state", "/models":
						officialGw.ServeSubpath(w, r, subpath, caller.userID, caller.displayName, "")
						return
					}
				}
				writeErr(w, http.StatusUnauthorized, "请在花花工具箱重新登录官网账号后使用画布模型")
				return
			}
			if caller.cloudServer != "" {
				remoteURL = caller.cloudServer
			}
		}
		if mode == "local" && remoteURL != "" {
			if internal {
				// 本机网关 Key 云端不认，也不该发给云端；换成操作者自己的登录令牌，由云端按令牌扣本人的积分。
				if rawTok = caller.userToken; rawTok == "" {
					writeErr(w, http.StatusUnauthorized, "请先在花花工具箱登录，再重新打开花花画布")
					return
				}
			}
			bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
			target := remoteURL + "/api/v1/yingce/official-gateway" + subpath
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			upReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(bodyBytes))
			if err != nil {
				writeErr(w, http.StatusBadGateway, "构造云端官方算力网关请求失败")
				return
			}
			upReq.Header.Set("Content-Type", defaultStr(r.Header.Get("Content-Type"), "application/json"))
			if accept := r.Header.Get("Accept"); accept != "" {
				upReq.Header.Set("Accept", accept)
			}
			if rawTok != "" {
				upReq.Header.Set("Authorization", "Bearer "+rawTok)
			}
			if teamID != "" {
				upReq.Header.Set("X-Huahua-Team-Id", teamID)
			}
			for _, h := range []string{yingce.HeaderMaxCharge, yingce.HeaderPriceConfirm} { // HC-28：用户看到的价格
				if v := r.Header.Get(h); v != "" {
					upReq.Header.Set(h, v)
				}
			}
			if mID := r.Header.Get(licensing.HeaderMachineID); mID != "" {
				upReq.Header.Set(licensing.HeaderMachineID, mID)
			}
			gatewayClient := *proxyClient
			gatewayClient.CheckRedirect = rejectCanvasRedirect
			upResp, doErr := gatewayClient.Do(upReq)
			if doErr != nil {
				writeErr(w, http.StatusBadGateway, "连接花花官方云端算力网关失败，请检查网络连接")
				return
			}
			defer upResp.Body.Close()
			for k, vals := range upResp.Header {
				for _, v := range vals {
					w.Header().Add(k, v)
				}
			}
			w.WriteHeader(upResp.StatusCode)
			if fl, ok := w.(http.Flusher); ok && strings.Contains(upResp.Header.Get("Content-Type"), "text/event-stream") {
				buf := make([]byte, 8192)
				for {
					n, rErr := upResp.Body.Read(buf)
					if n > 0 {
						_, _ = w.Write(buf[:n])
						fl.Flush()
					}
					if rErr != nil {
						break
					}
				}
				return
			}
			_, _ = io.Copy(w, upResp.Body)
			return
		}

		if internal {
			officialGw.ServeSubpath(w, r, subpath, caller.userID, caller.displayName, teamID)
			return
		}

		p := currentPrincipal(r)
		if p == nil && authSvc != nil {
			if u, aErr := authSvc.AuthenticateRequest(r); aErr == nil && u != nil {
				p = u
			} else if mode == "server" || auth.ExtractTokenFromRequest(r) != "" {
				writeErr(w, http.StatusUnauthorized, aErr.Error())
				return
			}
		}
		if mode == "server" && p == nil {
			writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
			return
		}
		userID := ""
		if p != nil && p.ID != "" {
			userID = p.ID
		} else {
			userID = resolveUserID(r, "", mode)
		}
		actorName := "本机创作者"
		if p != nil && p.DisplayName != "" {
			actorName = p.DisplayName
		}
		officialGw.ServeSubpath(w, r, subpath, userID, actorName, teamID)
	})
}
