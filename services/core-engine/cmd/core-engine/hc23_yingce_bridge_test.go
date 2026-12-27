package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

func TestYingceBridgeRoutes(t *testing.T) {
	var seen *http.Request
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Clone(r.Context())
		_, _ = io.WriteString(w, "ok")
	}))
	defer engine.Close()
	target, _ := url.Parse(engine.URL)
	mux := http.NewServeMux()
	registerYingceBridgeRoutes(mux, func(*http.Request) (*httputil.ReverseProxy, error) {
		return httputil.NewSingleHostReverseProxy(target), nil
	}, "real-secret")
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	do := func(method, path string) *http.Response {
		t.Helper()
		seen = nil
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		req.Header.Set("Cookie", "huahua_canvas_token=secret")
		req.Header.Set("Authorization", "Bearer device-token")
		req.Header.Set("X-Huahua-SSO-Secret", "forged")
		req.Header.Set("X-Huahua-User-ID", "forged")
		req.Header.Set("X-Huahua-Role", "admin")
		req.Header.Set("X-Forwarded-Host", "evil.example")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}

	for _, item := range [][2]string{{"POST", "/api/bridge/device-authorizations"}, {"POST", "/api/bridge/device-authorizations/token"}, {"POST", "/api/bridge/device-tokens/refresh"}, {"GET", "/api/bridge/v1/connect"}, {"GET", "/api/bridge/download/skill.md"}, {"GET", "/api/ark-portraits/callback/state1"}} {
		if res := do(item[0], item[1]); res.StatusCode != http.StatusOK || seen == nil || seen.URL.Path != item[1] {
			t.Fatalf("%v 应转给引擎：status=%d", item, res.StatusCode)
		}
		h := seen.Header
		if h.Get("Cookie") != "" || h.Get("X-Huahua-User-ID") != "" || h.Get("X-Huahua-Role") != "" || h.Get("X-Huahua-SSO-Secret") != "real-secret" {
			t.Fatalf("%v 不应带身份：%v", item, h)
		}
		if h.Get("Authorization") != "Bearer device-token" || h.Get("X-Forwarded-Host") != strings.TrimPrefix(srv.URL, "http://") {
			t.Fatalf("%v 设备令牌或访问域名不对：%v", item, h)
		}
	}
	// 网页侧接口和写错方法的一律不转发
	for _, item := range [][2]string{{"GET", "/api/bridge/devices"}, {"POST", "/api/bridge/jobs"}, {"POST", "/api/bridge/device-authorizations/approve"}, {"GET", "/api/bridge/device-authorizations"}, {"GET", "/api/bridge/session-grants"}, {"POST", "/api/ark-portraits/callback/state1"}} {
		if res := do(item[0], item[1]); res.StatusCode != http.StatusNotFound || seen != nil {
			t.Fatalf("%v 不应转发：status=%d", item, res.StatusCode)
		}
	}
	if res := do("GET", "/bridge/pair?code=AB-12"); res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/yingce-canvas/bridge/pair?code=AB-12" {
		t.Fatalf("配对页跳转不对：%d %s", res.StatusCode, res.Header.Get("Location"))
	}
}
