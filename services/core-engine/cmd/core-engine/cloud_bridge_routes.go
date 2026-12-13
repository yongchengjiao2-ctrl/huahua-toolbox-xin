package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
)

// 桌面端默认的官网地址；HUAHUA_OFFICIAL_CLOUD_URL 可追加（逗号分隔），只接受这些地址签发的登录。
const defaultOfficialCloudURL = "https://huahua-toolbox.duckdns.org"

func officialCloudOrigins() map[string]bool {
	out := map[string]bool{defaultOfficialCloudURL: true}
	for _, raw := range strings.Split(os.Getenv("HUAHUA_OFFICIAL_CLOUD_URL"), ",") {
		raw = strings.TrimRight(strings.TrimSpace(raw), "/")
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
			out[u.Scheme+"://"+u.Host] = true
		}
	}
	return out
}

// registerCloudBridgeRoutes：官网免密登录（Google 等）后，本机按官网账号同名登录。
// 本机会先拿令牌去官网核实身份，只认官网地址。
func registerCloudBridgeRoutes(mux *http.ServeMux, mode string, authSvc *auth.Service, onLogin func(u *auth.UserAccount)) {
	if mode != "local" {
		return
	}
	client := &http.Client{Timeout: 15 * time.Second}
	mux.HandleFunc("/api/v1/auth/cloud-bridge", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "POST required")
			return
		}
		var req struct {
			CloudBase  string `json:"cloudBase"`
			CloudToken string `json:"cloudToken"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式无效")
			return
		}
		u, err := url.Parse(strings.TrimRight(strings.TrimSpace(req.CloudBase), "/"))
		if err != nil || u.Host == "" || !officialCloudOrigins()[u.Scheme+"://"+u.Host] {
			writeErr(w, http.StatusForbidden, "只接受官网的登录")
			return
		}
		if strings.TrimSpace(req.CloudToken) == "" {
			writeErr(w, http.StatusBadRequest, "缺少官网登录凭证")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		meReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.Scheme+"://"+u.Host+"/api/v1/auth/me", nil)
		meReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(req.CloudToken))
		resp, err := client.Do(meReq)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "连接官网失败，请检查网络")
			return
		}
		defer resp.Body.Close()
		var me struct {
			User *struct {
				ID          string `json:"id"`
				Username    string `json:"username"`
				DisplayName string `json:"displayName"`
			} `json:"user"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&me)
		if resp.StatusCode != http.StatusOK || me.User == nil || strings.TrimSpace(me.User.Username) == "" {
			writeErr(w, http.StatusUnauthorized, "官网登录已失效，请重新登录")
			return
		}
		user, token, err := authSvc.SyncExternalUserAndIssueToken("", me.User.Username, me.User.DisplayName, auth.RoleMember)
		if err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		if onLogin != nil {
			onLogin(user)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": user, "token": token, "accessToken": token, "mode": mode})
	})
}
