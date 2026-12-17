package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerModeRejectsDirectRegister(t *testing.T) {
	serverDirectRegisterForTests = false
	defer func() { serverDirectRegisterForTests = true }()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), PublicURL: "https://studio.test"})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	res, err := http.Post(srv.URL+"/api/v1/auth/register", "application/json",
		strings.NewReader(`{"username":"gate_user","password":"GatePass#2026"}`))
	if err != nil {
		t.Fatalf("POST register: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusGone {
		t.Fatalf("server-mode direct register must be 410, got %d", res.StatusCode)
	}
}

// 桌面端 Google 登录时客户端还没有令牌：轮询登录结果的接口必须能在服务器模式下匿名访问。
func TestServerModeDesktopGooglePollIsPublic(t *testing.T) {
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), PublicURL: "https://studio.test"})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/v1/portal/auth/oauth/poll?key=" + strings.Repeat("ab", 24))
	if err != nil {
		t.Fatalf("GET poll: %v", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"pending"`) {
		t.Fatalf("desktop Google poll must be public: %d %s", res.StatusCode, string(body))
	}
}
