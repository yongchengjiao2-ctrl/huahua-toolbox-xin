package main

import (
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestR17Browser07(t *testing.T) { runR17Browser07(t, "copywrite") }
func TestR1707Title(t *testing.T)   { runR17Browser07(t, "title") }
func runR17Browser07(t *testing.T, capability string) {
	out := os.Getenv("R17_07_OUT")
	if out == "" {
		t.Skip("set R17_07_OUT to an empty evidence directory")
	}
	if capability == "title" {
		out += "-title"
	}
	web := resolveCanonicalWebDir()
	root := filepath.Clean(filepath.Join(web, "..", ".."))
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(root, "apps", "webmaster-admin"), PublicURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	token, uid := bootstrapAdminHelper(t, app, srv.URL, "r17_root", "Local#1707!")
	member, _ := registerHelper(t, srv.URL, "r17_guest", "Local#1708!", "Guest")
	// Seed the same pre-existing route as TestHH31Release; public route enabling stays locked.
	const channel = `{"id":"demo","name":"R17","directory":"manual","baseUrl":"https://mock.invalid/v1","credential":"fixture-key","models":[{"source":"manual","id":"mock","kind":"text","protocol":"chat","capability":"copywrite","basePrice":2,"multiplier":1,"parameters":{"max_tokens":150}},{"source":"manual","id":"next","kind":"text","protocol":"chat","capability":"copywrite","basePrice":2,"multiplier":1,"parameters":{"max_tokens":150}}]}`
	req := httptest.NewRequest("PUT", "/api/v1/cut/admin/channels", strings.NewReader(strings.ReplaceAll(channel, "copywrite", capability)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Admin-Reason", "publishing")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.Handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	rt := cutgw.Route{ID: "test.title", ChannelID: "demo", UseChannelKey: true, Name: "R17", Price: 2, Capability: capability, Kind: cutgw.KindChat, BaseURL: "https://mock.invalid/v1", Model: "mock", Unit: cutgw.UnitCall, Enabled: true}
	if _, err = app.CutGateway.Store().Upsert(rt); err != nil {
		t.Fatal(err)
	}
	// Offline simulation only disconnects the desktop from this test server.
	var offline atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		app.Handler.ServeHTTP(w, r)
	}))
	defer proxy.Close()
	t.Setenv("HUAHUA_CUT_CLOUD_URL", proxy.URL)
	t.Setenv("HUAHUA_CUT_CLOUD_TOKEN", "")
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", t.TempDir())
	e, err := cut.NewEngine(t.TempDir(), "6.9.17")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.AI.CloudUseToken(t.Context(), proxy.URL, token); err != nil {
		t.Fatal(err)
	}
	p, err := e.CreateProject("R17", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetActive(p.ID); err != nil {
		t.Fatal(err)
	}
	handler := cut.NewServer(e, "fixture07", os.Getenv("HH49_UI")).Handler()
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fixture07" && r.Method == "POST" && r.Header.Get("X-Cut-Token") == "fixture07" {
			offline.Store(r.URL.Query().Get("offline") == "1")
			e.AI.Catalog(true)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer desktop.Close()
	cmd := exec.Command("python", filepath.Join(root, "scripts", "r17_07.py"), srv.URL, uid, out, desktop.URL, capability)
	cmd.Env = append(os.Environ(), "R17_MEMBER="+member, "PYTHONUTF8=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
