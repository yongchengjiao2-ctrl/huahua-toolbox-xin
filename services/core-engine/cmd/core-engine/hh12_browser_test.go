package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestHH12Browser(t *testing.T) {
	if os.Getenv("HH12_BROWSER") != "1" {
		t.Skip("set HH12_BROWSER=1 with Python Playwright and Chromium installed")
	}
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	web := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, WebsiteDir: filepath.Join(web, "..", "website"), AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	token, _ := bootstrapAdminHelper(t, app, srv.URL, "nav_root", "Test#2026!")
	{
		const role = "finance"
		_, id := seedSiteMember(t, app, "nav_"+role, "Test#2026!", role)
		req := httptest.NewRequest("PUT", "/api/v1/webmaster/roles", strings.NewReader(fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"onboarding"}`, id, role)))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	enabled, contact, pts := true, "Test Admin", int64(100)
	if _, err := app.Membership.UpdateCatalogConfig(membership.CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact, WelcomePoints: &pts}, "fixture"); err != nil {
		t.Fatal(err)
	}
	userToken, uid := seedSiteMember(t, app, "wallet_a", "Test#2026!", "Alice")
	_, other := seedSiteMember(t, app, "wallet_b", "Test#2026!", "Bob")
	cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh12/wallet.py", srv.URL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	for path, code := range map[string]int{"/api/v1/webmaster/recharge/finance": 403, "/api/v1/membership/state?history=1": 200} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+userToken)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("unexpected wallet response %s %d", path, w.Code)
		}
		if code == 200 {
			var state struct {
				User           membership.UserMembershipState
				Reconciliation membership.LedgerReport
			}
			if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || state.User.UserID != uid || state.User.TotalAvailableMicros() != 432125000 || state.Reconciliation.NetReceivedFen != 3000 {
				t.Fatalf("desktop wallet mismatch: %v", err)
			}
		}
	}
	_, _, _, orders, r := app.Membership.BillingState(uid)
	_, _, _, others, b := app.Membership.BillingState(other)
	if len(orders) != 1 || len(others) != 0 || r.ReceivedFen != 3000 || b.ReceivedFen != 0 || len(r.Issues) != 0 {
		t.Fatalf("wallets %+v %+v", r, b)
	}
}
