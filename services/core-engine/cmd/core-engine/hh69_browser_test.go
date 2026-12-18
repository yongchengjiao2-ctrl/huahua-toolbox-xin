package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestHH69Browser(t *testing.T) {
	mode := os.Getenv("HH69_BROWSER")
	if mode != "prepare" && mode != "final" {
		t.Skip("use testdata/hh69/run.ps1")
	}
	for _, k := range []string{"HUAHUA_CUT_BILLING", "HUAHUA_LAN_DISCOVERY_PORT"} {
		t.Setenv(k, "0")
	}
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	dir := t.TempDir()
	hh62History(t, dir)
	web := resolveCanonicalWebDir()
	cfg := AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "http://127.0.0.1:1"}
	out := os.Getenv("HH69_OUTPUT")
	if out == "" {
		out = t.TempDir()
	}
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
				hh62Seed(t, app, srv.URL)
			}
			cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh69/acceptance.py", srv.URL, phase, mode, out)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err = cmd.Run(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
