package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHH39Browser(t *testing.T) {
	// The shared HH35 browser suite clears task-specific variables before setting its original toggles.
	runSuite := os.Getenv("HH35_RUN") == "1" && os.Getenv("HH34_BROWSER") == "1"
	if os.Getenv("HH39_BROWSER") != "1" && !runSuite {
		t.Skip("use testdata/hh39/run.ps1 for isolated Chromium integration")
	}
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	web := resolveCanonicalWebDir()
	cfg := AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}
	out := t.TempDir()
	if os.Getenv("HH39_EVIDENCE") == "1" {
		out = filepath.Join("..", "..", "..", "..", "docs", "webmaster-admin", "evidence", "HH-39")
		if err := os.MkdirAll(out, 0755); err != nil {
			t.Fatal(err)
		}
	}
	// Reopen the same stores with new listeners and fresh browser contexts. Never reseed on readback.
	for _, phase := range []string{"write", "restart"} {
		t.Run(phase, func(t *testing.T) {
			app, err := BuildApp(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer app.Shutdown()
			srv := httptest.NewServer(app.Handler)
			defer srv.Close()
			if phase == "write" {
				bootstrapAdminHelper(t, app, srv.URL, "hh39_root", "Test#2026!")
				token, _ := seedSiteMember(t, app, "hh39_member", "Test#2026!", "验收普通用户")
				log, err := os.Create(filepath.Join(out, "permissions.txt"))
				if err != nil {
					t.Fatal(err)
				}
				defer log.Close()
				for _, path := range []string{"/api/v1/webmaster/features", "/api/v1/cut/admin/edit-skills", "/api/v1/cut/admin/channels"} {
					for _, method := range []string{"GET", "PUT"} {
						req, err := http.NewRequest(method, srv.URL+path, strings.NewReader("{}"))
						if err != nil {
							t.Fatal(err)
						}
						req.Header.Set("Authorization", "Bearer "+token)
						req.Header.Set("X-Admin-Reason", "configuration")
						req.Header.Set("Content-Type", "application/json")
						res, err := srv.Client().Do(req)
						if err != nil {
							t.Fatal(err)
						}
						res.Body.Close()
						fmt.Fprintln(log, method, path, res.StatusCode)
						if res.StatusCode != 403 {
							t.Errorf("member %s %s got %d, want 403", method, path, res.StatusCode)
						}
					}
				}
			}
			cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh39/acceptance.py", srv.URL, phase, out)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				t.Error(err)
			}
		})
	}
}
