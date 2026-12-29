package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"strings"
	"testing"
)

// HC-23：云端模式下，画布和它的客户端直接访问的根路径接口。走完整的 BuildApp 处理链（含登录网关）。

// hc23Raw 发送不经客户端整理的原始路径，不带登录。
func hc23Raw(t *testing.T, base, method, target string, headers map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, base, nil)
	req.URL.Opaque = strings.Replace(base, "http:", "", 1) + target
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func TestHC23ServerGuardOpensOnlySelfAuthRoutes(t *testing.T) {
	e := newHC21Env(t, "server")
	var got *http.Request
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/internal/") {
			return
		}
		got = r.Clone(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))
	defer engine.Close()
	target, _ := url.Parse(engine.URL)
	e.mgr.mu.Lock()
	e.mgr.targetURL, e.mgr.proxy, e.mgr.cmd = target, httputil.NewSingleHostReverseProxy(target), &exec.Cmd{}
	e.mgr.mu.Unlock()
	forged := map[string]string{"Authorization": "Bearer device-token", "X-Huahua-User-ID": "someone", "X-Huahua-Role": "admin"}

	for _, c := range [][2]string{
		{"POST", "/api/bridge/device-authorizations"}, {"POST", "/api/bridge/device-authorizations/token"}, {"POST", "/api/bridge/device-tokens/refresh"},
		{"GET", "/api/bridge/v1/connect"}, {"GET", "/api/bridge/v1/whoami"}, {"POST", "/api/bridge/v1/unpair"}, {"GET", "/api/bridge/download/skill.md"},
		{"GET", "/api/bridge/v1/mcp/canvases"}, {"GET", "/api/bridge/v1/mcp/canvases/c1"}, {"POST", "/api/bridge/v1/mcp/canvases/c1/ops"}, {"GET", "/api/bridge/v1/mcp/assets"}, {"GET", "/api/bridge/v1/mcp/tasks/t1"},
		{"PUT", "/api/bridge/v1/artifacts/a1/upload"}, {"GET", "/api/bridge/v1/artifacts/a1/download"},
		{"GET", "/api/ark-portraits/callback/s1?resultCode=10000"},
		{"GET", "/api/public/resources/r1/file?expires=1&signature=x"}, {"HEAD", "/api/public/resources/r1/file?expires=1&signature=x"}, {"GET", "/api/public/resources/r1/file/a.mp4?expires=1&signature=x"},
	} {
		got = nil
		if code, body := hc23Raw(t, e.srv.URL, c[0], c[1], forged); code != http.StatusNoContent || got == nil {
			t.Errorf("%v 应当到引擎：%d %s", c, code, body)
			continue
		}
		if got.URL.RequestURI() != c[1] || got.Header.Get("X-Huahua-User-ID") != "" || got.Header.Get("X-Huahua-Role") != "" {
			t.Errorf("%v 转给引擎的请求不对：%s %v", c, got.URL, got.Header)
		}
	}

	// 网页侧接口、写错的方法、多余的路径、编码和 .. 绕过：一律不能到引擎
	for _, c := range [][2]string{
		{"GET", "/api/bridge/devices"}, {"GET", "/api/bridge/devices/d1"}, {"POST", "/api/bridge/jobs"}, {"GET", "/api/bridge/jobs/j1"}, {"POST", "/api/bridge/session-grants"}, {"GET", "/api/bridge/artifacts"}, {"GET", "/api/bridge/releases/latest"},
		{"GET", "/api/bridge/device-authorizations/preview?code=x"}, {"POST", "/api/bridge/device-authorizations/approve"}, {"GET", "/api/bridge/device-authorizations"},
		{"POST", "/api/bridge/v1/connect"}, {"GET", "/api/bridge/v1/"}, {"GET", "/api/bridge/v1/other"}, {"GET", "/api/bridge/v1/whoami/x"},
		{"POST", "/api/ark-portraits/callback/s1"}, {"POST", "/api/ark-portraits/sessions"}, {"GET", "/api/ark-portraits/groups"},
		{"POST", "/api/public/resources/r1/file"}, {"DELETE", "/api/public/resources/r1/file"}, {"GET", "/api/public/resources/r1"}, {"GET", "/api/public/resources/"}, {"GET", "/api/public/appearance"},
		{"GET", "/api/bridge/v1/../devices"}, {"GET", "/api/bridge/v1/%2e%2e/devices"}, {"GET", "/api/bridge/v1/%2E%2E/devices"}, {"GET", "/api/bridge/v1/mcp/canvases/..%2f..%2f..%2fdevices"}, {"GET", "/api/bridge/v1/mcp/canvases/%2e%2e"},
		{"GET", "/api/bridge/v1/mcp/canvases/c1%2fops"}, {"GET", "/api/bridge/v1/mcp/canvases/..%5c..%5cdevices"}, {"GET", "/api/bridge/v1//connect"}, {"GET", "//api/bridge/v1/connect"},
		{"GET", "/api/ark-portraits/callback/../sessions"}, {"GET", "/api/ark-portraits/callback/%2e%2e%2fsessions"},
		{"GET", "/api/public/resources/../../admin/users"}, {"GET", "/api/public/resources/r1/file/%2e%2e%2f%2e%2e%2fadmin"}, {"GET", "/api/public/resources/r1%2ffile%2fx%2fy"},
	} {
		got = nil
		if code, _ := hc23Raw(t, e.srv.URL, c[0], c[1], forged); got != nil || code == http.StatusOK || code == http.StatusNoContent {
			t.Errorf("%v 不应到引擎：%d %v", c, code, got)
		}
	}

	// 配对页、真人认证结果页跳到画布下
	for _, page := range []string{"/bridge/pair?code=A-1", "/ark-portrait/result?status=ok"} {
		if code, _ := hc23Raw(t, e.srv.URL, "GET", page, nil); code != http.StatusFound {
			t.Errorf("%s 应当跳转：%d", page, code)
		}
	}
}

// 放行以后凭证由真实引擎把关：没有、伪造、过期的签名和令牌都要被拒绝。
func TestHC23ServerEngineRejectsBadCredentials(t *testing.T) {
	if resolveYingceEngineBinary() == "" {
		t.Skip("没有画布引擎程序（HUAHUA_YINGCE_ENGINE_BIN）")
	}
	e := newHC21Env(t, "server")
	for _, c := range [][2]string{
		{"GET", "/api/public/resources/r1/file"}, {"GET", "/api/public/resources/r1/file?expires=1&signature=x"}, {"GET", "/api/public/resources/r1/file?expires=99999999999&signature=" + strings.Repeat("A", 43)},
		{"GET", "/api/bridge/v1/connect"}, {"GET", "/api/bridge/v1/whoami"}, {"POST", "/api/bridge/v1/unpair"}, {"GET", "/api/bridge/v1/mcp/canvases"}, {"GET", "/api/bridge/v1/mcp/assets"}, {"GET", "/api/bridge/v1/artifacts/a1/download"}, {"PUT", "/api/bridge/v1/artifacts/a1/upload"},
	} {
		code, body := hc23Raw(t, e.srv.URL, c[0], c[1], map[string]string{"Authorization": "Bearer guess"})
		if code < 400 || code >= 500 || strings.Contains(body, "访问令牌无效") {
			t.Errorf("%v 应由引擎拒绝：%d %s", c, code, body)
		}
	}
}
