package main

import (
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
