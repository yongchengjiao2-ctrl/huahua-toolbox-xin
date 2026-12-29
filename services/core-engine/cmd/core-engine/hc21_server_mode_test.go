package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"strings"
	"testing"
)

func TestHC21DatabaseEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	vars, driver, err := yingceDatabaseEnv(env(nil))
	if err != nil || driver != "sqlite" || !strings.Contains(strings.Join(vars, " "), "CANVAS_DATABASE_DRIVER=sqlite") {
		t.Fatalf("默认应为 sqlite: %v %s %v", vars, driver, err)
	}
	vars, driver, err = yingceDatabaseEnv(env(map[string]string{envCanvasDatabaseURL: "postgres://u:p@db/c", envCanvasRedisURL: "redis://r"}))
	if err != nil || driver != "postgres" || strings.Join(vars, " ") != "CANVAS_DATABASE_DRIVER=postgres DATABASE_URL=postgres://u:p@db/c REDIS_URL=redis://r" {
		t.Fatalf("postgres: %v %s %v", vars, driver, err)
	}
	// 配置不完整要报错，不能悄悄退回 SQLite。
	if _, _, err := yingceDatabaseEnv(env(map[string]string{envCanvasDatabaseURL: "postgres://u:p@db/c"})); err == nil {
		t.Fatal("缺 Redis 应当报错")
	}
	if _, _, err := yingceDatabaseEnv(env(map[string]string{envCanvasDatabaseURL: "mysql://x"})); err == nil {
		t.Fatal("非 postgres 地址应当报错")
	}
}

func TestHC21EngineEnvDropsCoreSecrets(t *testing.T) {
	in := []string{"PATH=/bin", "HUAHUA_MASTER_KEY=a", "HUAHUA_JWT_SECRET=b", "HUAHUA_ADMIN_PASSWORD=c", "HUAHUA_LEASE_PRIVATE_KEY=d",
		"HUAHUA_GOOGLE_CLIENT_SECRET=e", "HUAHUA_CANVAS_DATABASE_URL=f", "HUAHUA_YINGCE_SSO_SECRET=g", "HUAHUA_PUBLIC_URL=h", "HTTPS_PROXY=i"}
	want := "PATH=/bin HUAHUA_YINGCE_SSO_SECRET=g HUAHUA_PUBLIC_URL=h HTTPS_PROXY=i"
	if got := strings.Join(yingceEngineBaseEnv(in), " "); got != want {
		t.Fatalf("got %s", got)
	}
}

// 云端：没登录 401；公开只读接口放行；登录后带上原访问域名（引擎据此判断跨域），浏览器伪造的内部头被替换。
func TestHC21ServerCanvasRequiresLogin(t *testing.T) {
	e := newHC21Env(t, "server")
	var got http.Header
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 后台的模型同步也会打到这里，和被测请求无关；不忽略的话偶发把 got 冲掉（HC-17b）
		if strings.HasPrefix(r.URL.Path, "/api/internal/") {
			return
		}
		got = r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer engine.Close()
	target, _ := url.Parse(engine.URL)
	e.mgr.mu.Lock()
	e.mgr.targetURL, e.mgr.proxy, e.mgr.cmd = target, httputil.NewSingleHostReverseProxy(target), &exec.Cmd{}
	e.mgr.mu.Unlock()

	uid, tok := e.account("hc21_login")
	do := func(method, path, token string) int {
		req, _ := http.NewRequest(method, e.srv.URL+"/yingce-canvas/api"+path, nil)
		req.Host = "studio.example.com:8443"
		req.Header.Set("X-Forwarded-Host", "evil.example.com")
		req.Header.Set(headerActingUser, "someone")
		req.Header.Set(headerActingTeam, "team_x")
		req.Header.Set("X-Huahua-User-ID", "someone")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: token})
		}
		got = nil
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for _, c := range [][2]string{{"GET", "/wallet"}, {"GET", "/canvas-projects"}, {"POST", "/tasks"}, {"POST", "/public/x"}, {"GET", "/publicity"}} {
		for _, token := range []string{"", "bad-token"} {
			if code := do(c[0], c[1], token); code != http.StatusUnauthorized || got != nil {
				t.Errorf("%s %s 令牌 %q 应当 401 且不到引擎: %d", c[0], c[1], token, code)
			}
		}
	}
	for _, p := range []string{"/features", "/public/canvas-shares/abc"} {
		if code := do("GET", p, ""); code != http.StatusNoContent {
			t.Errorf("%s 应当放行: %d", p, code)
		}
	}
	if code := do("POST", "/tasks", tok); code != http.StatusNoContent {
		t.Fatalf("登录后: %d", code)
	}
	if got.Get("X-Forwarded-Host") != "studio.example.com:8443" || got.Get("X-Huahua-User-ID") != uid || got.Get(headerActingUser) != "" || got.Get(headerActingTeam) != "" {
		t.Fatalf("反代请求头不对: %v", got)
	}
}

func TestHC21CanvasHealthEndpoint(t *testing.T) {
	t.Setenv(envCanvasDatabaseURL, "postgres://u:secretpass@db/c")
	e := newHC21Env(t, "server")
	res, err := http.Get(e.srv.URL + canvasHealthPath) // 不带登录
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var h canvasHealth
	if err := json.NewDecoder(res.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusServiceUnavailable || h.OK || h.Message == "" || strings.Contains(h.Message, "secretpass") {
		t.Fatalf("引擎没起来时应当 503 并说明原因: %d %+v", res.StatusCode, h)
	}
}
