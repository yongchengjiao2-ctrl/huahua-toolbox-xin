package main

import (
	"database/sql"
	"huahua-toolbox/core-engine/internal/membership"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClaude6922Lock(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", strings.Repeat("x", 32))
	t.Setenv("HUAHUA_CUT_RUNTIME_MANAGED", "1")
	t.Setenv("HUAHUA_CUT_BILLING", "1")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	cfg := AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}
	app, err := BuildApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app.Handler)
	root, uid := bootstrapAdminHelper(t, app, srv.URL, "root6922", "Test#2026!")
	srv.Close()
	wallet := app.Membership
	wallet.SetFirstMonthFreeNoPoints(false)
	if _, err = wallet.AdminGrantUserCredits(uid, 20, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	old, err := wallet.ConfirmCut(uid, "req", "quote", "digest", 1000000, func(membership.PricingAccount, time.Time) (membership.CutTaskBinding, error) {
		return membership.CutTaskBinding{FeatureID: "cut.agent", ConfigHash: "hash", RequestDigest: "digest", PriceJSON: "{}", Final: 1000000}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = wallet.FinalizeCut(uid, old.TaskID, "failed"); err != nil {
		t.Fatal(err)
	}
	before := wallet.EnsureUserAccount(uid, "").TotalAvailableMicros()
	app.Shutdown()
	for _, mode := range []string{"test", "live"} {
		t.Run(mode, func(t *testing.T) {
			db, err := sql.Open("sqlite", filepath.Join(dir, "cut-runtime.db"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("CREATE TABLE IF NOT EXISTS runtime_audit (rev INTEGER PRIMARY KEY,mode TEXT NOT NULL,tester TEXT NOT NULL,actor TEXT NOT NULL,at_ms INTEGER NOT NULL)"); err != nil {
				t.Fatal(err)
			}
			tester := ""
			if mode == "test" {
				tester = uid
			}
			if _, err = db.Exec("INSERT INTO runtime_audit(mode,tester,actor,at_ms) VALUES(?,?, 'fixture',1)", mode, tester); err != nil {
				t.Fatal(err)
			}
			db.Close()
			a, err := BuildApp(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Shutdown()
			if stamp, ok := a.CutGateway.RuntimeFor(uid); ok || stamp.Mode != "off" || a.CutGateway.TaskBillingEnabled() {
				t.Fatal("runtime unlocked")
			}
			check := func(method, path string, status int, want ...string) {
				t.Helper()
				r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(`{"mode":"live","rev":2}`))
				r.Header.Set("Authorization", "Bearer "+root)
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-Admin-Reason", "maintenance")
				w := httptest.NewRecorder()
				a.Handler.ServeHTTP(w, r)
				if w.Code != status {
					t.Errorf("%s: got %d want %d", path, w.Code, status)
					return
				}
				for _, s := range want {
					if !strings.Contains(w.Body.String(), s) {
						t.Errorf("%s missing %q", path, s)
					}
				}
			}
			check("GET", "cut/ai/catalog", 200, `"billingLocked":true`, `"testAccess":false`, `"runtimeMode":"off"`)
			check("GET", "cut/admin/runtime-mode", 200, `"hardLocked":true`, `"mode":"off"`)
			check("GET", "cut/client-config?appId=cut&schema=1", 200, `"plans":[]`, `"restricted":true`)
			check("PUT", "cut/admin/runtime-mode", 403)
			for _, path := range []string{"task-quotes", "task-confirmations", "task-execute", "agent-turn", "agent-speech", "agent-sound", "admin/channels/test", "v1/chat/completions", "v1/audio/speech", "v1/audio/transcriptions", "v1/images/generations", "v1/sfx/jobs"} {
				check("POST", "cut/"+path, 403)
			}
			check("POST", "webmaster/cut-billing", 403)
			check("GET", "webmaster/cut-billing", 200, old.TaskID)
			check("GET", "cut/v1/balance", 200, uid)
			check("GET", "cut/v1/receipts", 200)
			if a.Membership.EnsureUserAccount(uid, "").TotalAvailableMicros() != before || len(a.Membership.CutBindings()) != 1 {
				t.Fatal("wallet or history changed")
			}
		})
	}
}
