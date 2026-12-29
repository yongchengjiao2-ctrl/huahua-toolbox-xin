package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
)

// A local project belongs to its original local user ID. The linked website
// account can have a different ID. Only the matching, verified cloud session
// may authorize gateway calls. Its token stays in process memory.
type canvasCloudSession struct {
	server, token, ownerHash string
	requireLogin             bool
}

const canvasSessionPath = "/yingce-canvas/session/start"

func (m *yingceSidecarManager) allowedCanvasServer(raw string) bool {
	if m.mode == "server" || raw == "" {
		return false
	}
	if configured := m.remoteServer(); configured != "" {
		return raw == configured
	}
	for _, server := range m.officialServers() {
		if raw == server {
			return true
		}
	}
	return false
}

func (m *yingceSidecarManager) storeCanvasSession(uid, localToken, server, cloudToken string) {
	if uid == "" || uid == "local-admin" || localToken == "" || m.mode == "server" {
		return
	}
	m.userTokenMu.Lock()
	defer m.userTokenMu.Unlock()
	if m.userTokens == nil {
		m.userTokens = make(map[string]canvasCloudSession)
	}
	m.userTokens[uid] = canvasCloudSession{server: server, token: cloudToken, ownerHash: tokenHash(localToken)}
	m.catalogUser = uid
}

func (m *yingceSidecarManager) cloudSession(uid string) canvasCloudSession {
	m.userTokenMu.Lock()
	defer m.userTokenMu.Unlock()
	if uid == "" {
		uid = m.catalogUser
	}
	session, exists := m.userTokens[uid]
	if !exists && m.catalogUser != "" {
		session.requireLogin = true
	}
	return session
}

func (m *yingceSidecarManager) serveCanvasSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeErr(w, 405, "POST required")
		return
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") ||
		!strings.HasPrefix(strings.ToLower(r.Header.Get("Authorization")), "bearer ") {
		writeErr(w, 401, "请先登录花花工具箱")
		return
	}
	var input struct {
		UID        string `json:"uid"`
		CloudBase  string `json:"cloudBase"`
		CloudToken string `json:"cloudToken"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil || input.UID == "" || input.UID == "local-admin" {
		writeErr(w, 400, "账号信息不完整，请重新登录")
		return
	}
	token := auth.ExtractTokenFromRequest(r)
	if token == "" || len(token) > 4096 || m.authSvc == nil {
		writeErr(w, 401, "登录已失效，请重新登录")
		return
	}
	server := strings.TrimRight(strings.TrimSpace(input.CloudBase), "/")
	cloudToken := strings.TrimSpace(input.CloudToken)
	username, display, role := "", "", "user"
	if _, u, err := m.authSvc.AuthenticateToken(token); err == nil && u != nil && u.ID == input.UID {
		username, display = u.Username, u.DisplayName
		if u.Role == auth.RoleAdmin {
			role = "admin"
		}
		if m.mode == "local" && cloudToken != "" {
			if !m.allowedCanvasServer(server) {
				writeErr(w, 403, "不支持此云端地址")
				return
			}
			remote, ok := m.verifyCloudToken(server, cloudToken)
			if !ok || remote.Username == "" || !strings.EqualFold(strings.TrimSpace(remote.Username), strings.TrimSpace(username)) {
				writeErr(w, 401, "云端账号不匹配或登录已过期，请在工具箱重新登录")
				return
			}
		} else {
			server, cloudToken = "", ""
		}
	} else if m.mode == "local" && cloudToken == "" && !m.isLocalAccount(input.UID) && m.allowedCanvasServer(server) {
		remote, ok := m.verifyCloudToken(server, token)
		if !ok || remote.UserID != input.UID {
			writeErr(w, 401, "云端登录已失效，请重新登录")
			return
		}
		username, display = remote.Username, remote.DisplayName
		cloudToken = token
	} else {
		writeErr(w, 401, "登录已失效，请在工具箱重新登录")
		return
	}
	if old, err := r.Cookie("huahua_canvas_token"); err == nil && old.Value != token {
		m.forgetUserToken(old.Value)
	}
	for name, value := range map[string]string{
		"huahua_canvas_token": token, "huahua_canvas_uid": url.QueryEscape(input.UID),
		"huahua_canvas_uname": url.QueryEscape(username), "huahua_canvas_disp": url.QueryEscape(display), "huahua_canvas_role": role,
	} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/yingce-canvas", HttpOnly: true, Secure: isHTTPSRequest(r), SameSite: http.SameSiteLaxMode})
	}
	if m.mode == "local" {
		m.storeCanvasSession(input.UID, token, server, cloudToken)
		// An already-running engine (including prewarm) should use the binding
		// from this login before the first model list is displayed.
		if server != "" && m.runningTarget() != "" {
			_ = m.TriggerSync(resolveCoreLoopbackOrigin(r), "session")
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "cloud": m.mode == "server" || server != ""})
}

// Decode only the public model fields. The engine always calls the local gateway,
// never a server-selected base URL, and only receives our per-process gateway key.
type publishedCanvasModel struct {
	Key         string `json:"modelKey"`
	Name        string `json:"displayName"`
	Capability  string `json:"capability"`
	BillingMode string `json:"billingMode"`
	Unit        int64  `json:"unitPriceMicrocredits"`
	Input       int64  `json:"inputTokenPriceMicrocredits"`
	Output      int64  `json:"outputTokenPriceMicrocredits"`
	Default     bool   `json:"isDefault"`
	ImageInput  bool   `json:"supportsImageInput"`
}

func (m *yingceSidecarManager) fetchCanvasCatalog(s canvasCloudSession) ([]map[string]any, map[string]string, error) {
	invalid := errors.New("无法获取官方画布模型目录")
	if s.token == "" || !m.allowedCanvasServer(s.server) {
		return nil, nil, invalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.server+"/api/v1/yingce/canvas-catalog", nil)
	if err != nil {
		return nil, nil, invalid
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	client := http.Client{CheckRedirect: rejectCanvasRedirect}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, invalid
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil, invalid
	}
	var data struct {
		Models []publishedCanvasModel `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&data) != nil || data.Models == nil || len(data.Models) > 4096 {
		return nil, nil, invalid
	}
	models := make([]map[string]any, 0, len(data.Models))
	defaults := map[string]string{}
	for _, model := range data.Models {
		if model.Key == "" || len(model.Key) > 512 {
			return nil, nil, invalid
		}
		switch model.Capability {
		case "text", "image", "audio", "video":
		default:
			return nil, nil, invalid
		}
		models = append(models, map[string]any{
			"modelKey": model.Key, "displayName": model.Name, "capability": model.Capability,
			"billingMode": model.BillingMode, "unitPriceMicrocredits": model.Unit, "inputTokenPriceMicrocredits": model.Input,
			"outputTokenPriceMicrocredits": model.Output, "isDefault": model.Default, "supportsImageInput": model.ImageInput,
		})
		if model.Default {
			defaults[model.Capability] = model.Key
		}
	}
	return models, defaults, nil
}

func rejectCanvasRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
