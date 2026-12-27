package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHC18AuditActionHidesIdentifiers(t *testing.T) {
	for path, want := range map[string]string{
		"/admin/announcements":               "POST /yingce-canvas-admin/api/admin/announcements",
		"/admin/users/usr_8f3a21/status":     "POST /yingce-canvas-admin/api/admin/users/*/status",
		"/admin/skills/某个技能/files/secret.md": "POST /yingce-canvas-admin/api/admin/skills/*/files/*",
	} {
		if got := canvasOpsAuditAction("POST", path); got != want {
			t.Errorf("%s => %s，应为 %s", path, got, want)
		}
	}
}

// 站长后台里的画布运维：页面和接口都只认服务端校验过的站长令牌，本机模式、服务器模式一样。
func TestHC18CanvasOpsOnlyForVerifiedWebmaster(t *testing.T) {
	for _, mode := range []string{"local", "server"} {
		t.Run(mode, func(t *testing.T) { testHC18CanvasOps(t, mode) })
	}
}

func testHC18CanvasOps(t *testing.T, mode string) {
	web := filepath.Join(t.TempDir(), "web")
	if err := os.MkdirAll(filepath.Join(web, "yingce-canvas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "yingce-canvas", "index.html"), []byte("OPS-APP"), 0o644); err != nil {
		t.Fatal(err)
	}
	app, err := BuildApp(AppConfig{Mode: mode, DataDir: t.TempDir(), WebDir: web})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	post := func(path, body string) (string, string) {
		t.Helper()
		res, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct {
			Token string `json:"token"`
			User  struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		raw, _ := io.ReadAll(res.Body)
		_ = json.Unmarshal(raw, &out)
		if out.Token == "" {
			t.Fatalf("%s: no token (%d) %s", path, res.StatusCode, raw)
		}
		return out.Token, out.User.ID
	}
	admin, adminID := post("/api/v1/auth/admin-setup", `{"username":"hc18_boss","password":"Hc18-boss-2026","displayName":"站长"}`)
	member, _ := post("/api/v1/auth/register", `{"username":"hc18_member","password":"Hc18-pass-2026","displayName":"会员"}`)

	var reached atomic.Int32
	var last atomic.Pointer[http.Request]
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/internal/huahua-sync" && r.Header.Get("X-Huahua-User-ID") == "" {
			_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
			return
		}
		reached.Add(1)
		last.Store(r.Clone(r.Context()))
		_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
	}))
	defer fake.Close()
	sleeper := exec.Command("sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Skipf("cannot start placeholder process: %v", err)
	}
	defer func() { _ = sleeper.Process.Kill(); _, _ = sleeper.Process.Wait() }()
	mgr := currentYingceSidecar()
	target, _ := url.Parse(fake.URL)
	mgr.mu.Lock()
	mgr.cmd, mgr.targetURL, mgr.proxy = sleeper, target, httputil.NewSingleHostReverseProxy(target)
	mgr.mu.Unlock()
	defer func() {
		mgr.mu.Lock()
		mgr.cmd, mgr.targetURL, mgr.proxy = nil, nil, nil
		mgr.mu.Unlock()
	}()

	do := func(method, path string, cookies, headers map[string]string) (*http.Response, string) {
		t.Helper()
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader("{}"))
		for k, v := range cookies {
			r.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	// 换 Cookie：只有站长令牌可以；拿不到就不会有 Set-Cookie。
	for name, c := range map[string]struct {
		headers map[string]string
		want    int
	}{
		"游客":   {nil, http.StatusUnauthorized},
		"伪造令牌": {map[string]string{"Authorization": "Bearer forged.admin.token"}, http.StatusUnauthorized},
		"会员":   {map[string]string{"Authorization": "Bearer " + member, "X-Huahua-Role": "admin"}, http.StatusForbidden},
	} {
		res, body := do("POST", canvasOpsSessionPath+"?hh_role=admin&hh_uid="+adminID, nil, c.headers)
		if res.StatusCode != c.want || len(res.Cookies()) != 0 {
			t.Errorf("%s 换运维 Cookie = %d %v %s，应为 %d", name, res.StatusCode, res.Cookies(), body, c.want)
		}
	}
	res, body := do("POST", canvasOpsSessionPath, nil, map[string]string{"Authorization": "Bearer " + admin})
	if res.StatusCode != 200 || len(res.Cookies()) != 1 {
		t.Fatalf("站长换运维 Cookie：%d %s", res.StatusCode, body)
	}
	if c := res.Cookies()[0]; c.Name != canvasOpsCookie || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != canvasOpsPrefix {
		t.Fatalf("运维 Cookie 属性不对：%+v", c)
	}

	forged := map[string]string{"X-Huahua-Role": "admin", "X-Huahua-User-ID": adminID, "X-Huahua-SSO-Secret": "guess"}
	actors := []struct {
		name             string
		query            string
		cookies, headers map[string]string
	}{
		{"游客", "", nil, nil},
		{"会员令牌放进运维 Cookie", "", map[string]string{canvasOpsCookie: member}, nil},
		{"会员 + 伪造参数和头", "?hh_role=admin&hh_uid=" + adminID, map[string]string{canvasOpsCookie: member, "huahua_canvas_role": "admin", "huahua_canvas_uid": adminID}, forged},
		{"伪造令牌", "?hh_role=admin", map[string]string{canvasOpsCookie: "forged.admin.token"}, forged},
		{"只有画布 Cookie", "", map[string]string{"huahua_canvas_token": admin}, nil},
		{"令牌放在地址栏", "?token=" + admin + "&hh_token=" + admin, nil, nil},
		{"只有 local-admin 兜底", "?hh_uid=local-admin", map[string]string{canvasOpsCookie: "local-admin"}, nil},
	}
	for _, a := range actors {
		for _, req := range [][2]string{
			{"GET", "/api/admin/users"}, {"PATCH", "/api/admin/settings/features"}, {"GET", "/api/admin/huahua-sync"}, {"POST", "/api/admin/huahua-sync"},
			{"POST", "/api/admin/announcements"}, {"GET", "/api/auth/session"}, {"POST", "/api/internal/huahua-sync"},
			{"GET", "/admin"}, {"GET", "/admin/announcements"}, {"GET", "/"},
		} {
			res, body := do(req[0], canvasOpsPrefix+req[1]+a.query, a.cookies, a.headers)
			if (res.StatusCode != http.StatusUnauthorized && res.StatusCode != http.StatusForbidden) || strings.Contains(body, "OPS-APP") {
				t.Errorf("%s %s %s = %d %s，应被拒绝", a.name, req[0], req[1], res.StatusCode, body)
			}
		}
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("被拦的请求有 %d 个到达了引擎", n)
	}

	// 站长：页面能打开，接口带 admin 角色进引擎；运维令牌不泄给引擎。
	boss := map[string]string{canvasOpsCookie: admin, "huahua_canvas_uid": "someone_else"}
	if res, body := do("GET", canvasOpsPrefix+"/admin/announcements", boss, nil); res.StatusCode != 200 || body != "OPS-APP" || res.Header.Get("Content-Security-Policy") != "frame-ancestors 'self'" {
		t.Fatalf("站长打开运维页：%d %s", res.StatusCode, body)
	}
	if res, body := do("POST", canvasOpsPrefix+"/api/admin/announcements", boss, map[string]string{"X-Huahua-User-ID": "x", "Origin": srv.URL}); res.StatusCode != 200 {
		t.Fatalf("站长写接口：%d %s", res.StatusCode, body)
	}
	got := last.Load()
	if got == nil || got.URL.Path != "/api/admin/announcements" || got.Header.Get("X-Huahua-Role") != "admin" || got.Header.Get("X-Huahua-User-ID") != adminID ||
		got.Header.Get("X-Huahua-SSO-Secret") != mgr.ssoSecret || strings.Contains(got.Header.Get("Cookie"), canvasOpsCookie) {
		t.Fatalf("进引擎的请求不对：%+v", got)
	}
	before := reached.Load()
	if res, _ := do("POST", canvasOpsPrefix+"/api/admin/announcements", boss, map[string]string{"Origin": "http://127.0.0.1:1"}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("其他地址发起的写操作应 403：%d", res.StatusCode)
	}
	if res, _ := do("POST", canvasOpsPrefix+"/api/internal/huahua-sync", boss, nil); res.StatusCode != http.StatusForbidden {
		t.Fatalf("站长也不能经反代调内部接口：%d", res.StatusCode)
	}
	if reached.Load() != before {
		t.Fatal("被拦的写请求到达了引擎")
	}

	// 写操作进站长后台审计，只读和被拒的不记。
	_, body = do("GET", "/api/v1/webmaster/audit", nil, map[string]string{"Authorization": "Bearer " + admin})
	if n := strings.Count(body, "POST /yingce-canvas-admin/api/admin/announcements"); n != 1 {
		t.Fatalf("审计应恰好 1 条，得到 %d：%s", n, body)
	}

	// 退出登录：清 Cookie；令牌被吊销（重新登录）后旧 Cookie 立即失效。
	if res, _ := do("DELETE", canvasOpsSessionPath, nil, map[string]string{"Authorization": "Bearer " + admin}); len(res.Cookies()) != 1 || res.Cookies()[0].MaxAge >= 0 {
		t.Fatal("退出时没有清掉运维 Cookie")
	}
}
