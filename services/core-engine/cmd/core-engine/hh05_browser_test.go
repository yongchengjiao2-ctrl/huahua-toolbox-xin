package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHH05Browser(t *testing.T) {
	if os.Getenv("HH05_BROWSER") != "1" {
		t.Skip("set HH05_BROWSER=1 with Python Playwright and Chromium installed")
	}
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	web := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	token, _ := bootstrapAdminHelper(t, app, srv.URL, "nav_root", "Test#2026!")
	for _, role := range []string{"support", "finance", "content", "ai", "release"} {
		_, id := seedSiteMember(t, app, "nav_"+role, "Test#2026!", role)
		req := httptest.NewRequest("PUT", "/api/v1/webmaster/roles", strings.NewReader(fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"onboarding"}`, id, role)))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	for n := 1; n <= 23; n++ {
		seedSiteMember(t, app, fmt.Sprintf("sample_%02d", n), "Test#2026!", fmt.Sprintf("测试用户 %02d", n))
	}
	out := os.Getenv("HH05_SCREENSHOTS")
	if out == "" {
		out = t.TempDir()
	}
	cmd := exec.Command("python", "testdata/hh05/navigation.py", srv.URL, out)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
