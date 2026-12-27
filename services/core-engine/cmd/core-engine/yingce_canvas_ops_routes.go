package main

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"huahua-toolbox/core-engine/internal/auth"
)

// HC-18：画布运维迁入花花站长后台。
//
// 新后台（/admin/next/）「花花画布」分组的页面内嵌 /yingce-canvas-admin/admin/…（画布前端同一份产物，只跑运维页），
// 接口走 /yingce-canvas-admin/api/*，反代到引擎 /api/* 并带站长 SSO 头。它和用户侧的 /yingce-canvas 完全分开：
//   - 只认站长后台签发的 HttpOnly Cookie（Path=/yingce-canvas-admin、SameSite=Strict），每次请求都用 auth 服务重新校验令牌和角色；
//   - 不看 hh_uid / hh_role、X-Huahua-*、地址栏 token，也不看画布自己的 Cookie，伪造这些值没有任何作用；
//   - 页面本身也要先过校验，普通用户打不开。

const (
	canvasOpsPrefix      = "/yingce-canvas-admin"
	canvasOpsCookie      = "huahua_canvas_ops"
	canvasOpsSessionPath = "/api/v1/portal/admin/yingce/canvas-ops/session"
	canvasOpsAdminOnly   = "画布运维只对花花站长开放"
)

// canvasOpsActor 校验运维 Cookie 里的令牌；status 为 0 表示是站长。
func canvasOpsActor(authSvc *auth.Service, r *http.Request) (user *auth.UserAccount, token string, status int) {
	c, err := r.Cookie(canvasOpsCookie)
	if err != nil || strings.TrimSpace(c.Value) == "" || authSvc == nil {
		return nil, "", http.StatusUnauthorized
	}
	token = strings.TrimSpace(c.Value)
	// 直接验令牌：AuthenticateRequest 在本机模式下验不过会回落到 local-admin，这里不能要那个兜底。
	_, u, err := authSvc.AuthenticateToken(token)
	if err != nil || u == nil || u.ID == "" || u.ID == "local-admin" {
		return nil, "", http.StatusUnauthorized
	}
	if u.Role != auth.RoleAdmin {
		return nil, "", http.StatusForbidden
	}
	return u, token, 0
}

// canvasOpsSameOrigin：写操作和 WebSocket 必须来自同一个地址（SameSite 不区分端口，这里补上）。
func canvasOpsSameOrigin(r *http.Request) bool {
	upgrade := r.Header.Get("Upgrade") != ""
	if !upgrade && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions) {
		return true
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true // 非浏览器客户端；浏览器的写请求一定带 Origin
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host) || strings.EqualFold(u.Host, strings.TrimSpace(r.Header.Get("X-Forwarded-Host")))
}

var canvasOpsPlainSegment = regexp.MustCompile(`^[a-z][a-z-]{0,39}$`)

// canvasOpsAuditAction 把接口地址写成审计动作；编号等动态部分一律写成 *，不进审计。
func canvasOpsAuditAction(method, apiSub string) string {
	parts := strings.Split(strings.Trim(apiSub, "/"), "/")
	for i, p := range parts {
		if !canvasOpsPlainSegment.MatchString(p) {
			parts[i] = "*"
		}
	}
	return method + " " + canvasOpsPrefix + "/api/" + strings.Join(parts, "/")
}

type canvasOpsStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *canvasOpsStatusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *canvasOpsStatusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func registerCanvasOpsRoutes(mux *http.ServeMux, webDir string, authSvc *auth.Service, audit func(actor, action string, status int)) {
	envelope := func(w http.ResponseWriter, code int, msg string) {
		writeJSON(w, code, map[string]any{"code": code, "data": nil, "msg": msg})
	}
	setCookie := func(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
		http.SetCookie(w, &http.Cookie{
			Name: canvasOpsCookie, Value: value, Path: canvasOpsPrefix, MaxAge: maxAge, HttpOnly: true, SameSite: http.SameSiteStrictMode,
			Secure: isHTTPSRequest(r),
		})
	}

	// 站长后台用自己的登录令牌换运维 Cookie（POST）；退出登录时清掉（DELETE）。
	// iframe 导航带不了 Authorization 头，又不能把令牌放进地址栏，所以用 Cookie。
	mux.HandleFunc(canvasOpsSessionPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.Method {
		case http.MethodDelete:
			if mgr := currentYingceSidecar(); mgr != nil {
				mgr.forgetUserToken(auth.ExtractTokenFromRequest(r))
			}
			setCookie(w, r, "", -1)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		case http.MethodPost:
			p := currentPrincipal(r)
			token := auth.ExtractTokenFromRequest(r)
			if p == nil || token == "" || p.ID == "local-admin" {
				writeErr(w, http.StatusUnauthorized, auth.ErrUnauthorized.Error())
				return
			}
			if p.Role != auth.RoleAdmin {
				writeErr(w, http.StatusForbidden, canvasOpsAdminOnly)
				return
			}
			setCookie(w, r, token, 0)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": canvasOpsPrefix + "/admin"})
		default:
			writeErr(w, http.StatusMethodNotAllowed, "POST or DELETE required")
		}
	})

	mux.HandleFunc(canvasOpsPrefix+"/api/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		user, token, status := canvasOpsActor(authSvc, r)
		switch {
		case status == http.StatusUnauthorized:
			envelope(w, status, "登录已失效，请重新登录花花站长后台")
			return
		case status != 0:
			envelope(w, status, canvasOpsAdminOnly)
			return
		case !canvasOpsSameOrigin(r):
			envelope(w, http.StatusForbidden, "请在花花站长后台里操作")
			return
		}
		apiSub := strings.TrimPrefix(r.URL.Path, canvasOpsPrefix+"/api")
		if apiSub == "/internal" || strings.HasPrefix(apiSub, "/internal/") {
			envelope(w, http.StatusForbidden, "这是花花工具箱的内部接口，不对外开放")
			return
		}
		if audit != nil && strings.HasPrefix(apiSub, "/admin/") && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			sw := &canvasOpsStatusWriter{ResponseWriter: w}
			w = sw
			defer func() {
				if sw.status == 0 {
					sw.status = http.StatusOK
				}
				audit(user.ID, canvasOpsAuditAction(r.Method, apiSub), sw.status)
			}()
		}
		mgr := currentYingceSidecar()
		if mgr == nil {
			envelope(w, http.StatusServiceUnavailable, "画布引擎没有启动，请稍后重试")
			return
		}
		if mgr.serveCanvasOpsSync(w, r, apiSub) {
			return
		}
		mgr.rememberUserToken(user.ID, token)
		if mgr.serveHuahuaTeamAPI(w, r, apiSub, user.ID) {
			return
		}
		proxy, err := mgr.ensureRunning(r)
		if err != nil || proxy == nil {
			envelope(w, http.StatusServiceUnavailable, "画布引擎没有启动，请稍后重试")
			return
		}
		out := r.Clone(r.Context())
		out.URL.Path = "/api" + apiSub
		out.URL.RawPath = ""
		out.RequestURI = ""
		out.Header.Del("Authorization")
		out.Header.Del(headerActingUser)
		out.Header.Del(headerActingTeam)
		out.Header.Del("Cookie")
		for _, c := range r.Cookies() {
			if c.Name != canvasOpsCookie {
				out.AddCookie(c)
			}
		}
		out.Header.Set("X-Forwarded-Host", r.Host) // HC-21：引擎按 Origin 是否等于访问域名判断跨域
		out.Header.Set("X-Huahua-SSO-Secret", mgr.ssoSecret)
		out.Header.Set("X-Huahua-User-ID", user.ID)
		out.Header.Set("X-Huahua-Username", url.QueryEscape(user.Username))
		out.Header.Set("X-Huahua-Display-Name", url.QueryEscape(user.DisplayName))
		out.Header.Set("X-Huahua-Role", "admin")
		out.Header.Set(huahuaTeamsHeader, mgr.huahuaTeamsHeaderValue(user.ID))
		if out.Header.Get("X-Canvas-Expected-User") != user.ID {
			out.Header.Del("X-Canvas-Expected-User")
		}
		proxy.ServeHTTP(w, out)
	})

	mux.HandleFunc(canvasOpsPrefix+"/", func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "frame-ancestors 'self'")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "GET or HEAD required")
			return
		}
		if _, _, status := canvasOpsActor(authSvc, r); status != 0 {
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>无权限</title><body style="font:15px/1.7 sans-serif;padding:48px;text-align:center"><h1 style="font-size:20px">无权限</h1><p>` + canvasOpsAdminOnly + `，请从花花站长后台「花花画布」分组进入。</p></body></html>`))
			return
		}
		index := filepath.Join(webDir, "yingce-canvas", "index.html")
		if info, err := os.Stat(index); strings.TrimSpace(webDir) == "" || err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, index)
	})
}
