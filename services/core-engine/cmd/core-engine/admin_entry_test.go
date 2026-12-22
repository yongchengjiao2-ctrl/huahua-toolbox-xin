package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UI-06：/admin/ 默认打开新版（/admin/next/），?legacy=1 与旧版文件照旧可用，未构建新版时不跳转
func TestUI06AdminEntrySwitch(t *testing.T) {
	admin := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(admin, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", "<title>legacy</title>")
	write("app.js", "/* legacy */")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir(), AdminDir: admin, PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string) (int, string, string) {
		t.Helper()
		res, err := client.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Location"), string(b)
	}

	// 新版还没构建：/admin/ 仍是旧版，不跳转
	if code, loc, body := get("/admin/"); code != 200 || loc != "" || !strings.Contains(body, "legacy") {
		t.Fatalf("without next build: %d %q %q", code, loc, body)
	}

	write("next/index.html", "<title>next</title>")
	cases := []struct{ path, loc, body string }{
		{"/admin/", "/admin/next/", ""},
		// 桌面端 AdminConsole 与剪辑接口管理页带的参数原样保留
		{"/admin/?token=abc&apiBase=https%3A%2F%2Fx.test", "/admin/next/?token=abc&apiBase=https%3A%2F%2Fx.test", ""},
		{"/admin/?tab=features&featureId=cut.title", "/admin/next/?tab=features&featureId=cut.title", ""},
		{"/admin/?legacy=1", "", "legacy"},
		{"/admin/?legacy=1&token=abc", "", "legacy"},
		{"/admin/app.js", "", "legacy"},
		{"/admin/next/", "", "next"},
	}
	for _, c := range cases {
		code, loc, body := get(c.path)
		if c.loc != "" {
			if code != http.StatusFound || loc != c.loc {
				t.Fatalf("%s: want 302 → %s, got %d %q", c.path, c.loc, code, loc)
			}
			continue
		}
		if code != 200 || loc != "" || !strings.Contains(body, c.body) {
			t.Fatalf("%s: want 200 %s, got %d %q %q", c.path, c.body, code, loc, body)
		}
	}
	// /admin/index.html 由 http.ServeFile 统一 301 到 ./（原有行为，未改），随后进入新版；要用旧版请带 ?legacy=1
	if code, loc, _ := get("/admin/index.html"); code != http.StatusMovedPermanently || loc != "./" {
		t.Fatalf("/admin/index.html: %d %q", code, loc)
	}
	// /admin（无斜杠）仍先 302 到 /admin/，再进入新版
	if code, loc, _ := get("/admin?token=abc"); code != http.StatusFound || loc != "/admin/?token=abc" {
		t.Fatalf("/admin: %d %q", code, loc)
	}
}
