package main

import (
	"fmt"
	"huahua-toolbox/core-engine/internal/licensing"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExpiredAccountToolHTTP(t *testing.T) {
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), PublicURL: "https://test.invalid", FirstMonthFreeNoPoints: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	admin := httptest.NewServer(app.Handler)
	defer admin.Close()
	bootstrapAdminHelper(t, app, admin.URL, "access_root", "Root#2026!")
	token, id := seedSiteMember(t, app, "expire_case", "Test#2026!", "test")
	check := func(fid string) int {
		r := httptest.NewRequest("POST", "/api/v1/entitlement/check", strings.NewReader(fmt.Sprintf(`{"featureId":%q,"enforce":true}`, fid)))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(licensing.HeaderMachineID, "HHM-HTTP-MACA-0001-AAAA")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		return w.Code
	}
	if got := check("huahua-edit"); got != 200 {
		t.Fatalf("trial: %d", got)
	}
	app.Membership.EndTrialNow(id)
	counts := map[string]int{}
	for _, rule := range app.Entitlement.ListFeatureRules() {
		status := check(rule.FeatureID)
		counts[fmt.Sprintf("%s/%d", rule.UnlockTier, status)]++
		if status != http.StatusOK && status != http.StatusPaymentRequired {
			t.Fatalf("unexpected %s: %d", rule.FeatureID, status)
		}
		if rule.UnlockTier == "paid_only" && status != 402 || rule.UnlockTier == "free_forever" && status != 200 {
			t.Errorf("wrong access %s %d", rule.FeatureID, status)
		}
	}
	t.Log(counts)
	if _, err = app.Membership.AdminGrantUserCredits(id, 200, 0, "test", "admin"); err != nil {
		t.Fatal(err)
	}
	if got := check("huahua-edit"); got != 402 {
		t.Fatalf("points counted as membership %d", got)
	}
}
