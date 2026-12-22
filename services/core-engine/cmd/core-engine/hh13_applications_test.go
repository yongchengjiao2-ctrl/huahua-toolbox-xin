package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

func TestHH13Applications(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "registry_root", "Root#2026!")
	staff, id := seedSiteMember(t, app, "registry_staff", "Staff#2026!", "Staff")
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Admin-Reason", "publishing")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s want %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const path = adminaccess.Applications
	public := call("", "GET", publicApplications, "", 200)
	for _, s := range []string{`"appId":"canvas"`, `"entry":"canvas"`, "owner", "frontend", "\"usage\":", "apps/"} {
		if strings.Contains(public, s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"toolbox", "cut", "yingce-collab-canvas", "tts-studio", "tiktok-drama-downloader", "jianying-version-tool"} {
		if !strings.Contains(public, `"appId":"`+s+`"`) {
			t.Fatal(s)
		}
	}
	call("", "GET", publicApplications+"?appId=canvas", "", 404)
	call("", "PUT", publicApplications, "{}", 405)
	call(staff, "GET", path, "", 403)
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"release","reason":"reassignment"}`, id), 200)
	all, err := app.applications.List("", false)
	if err != nil || len(all) != 46 {
		t.Fatalf("expected 45 workspace entries plus admin-only canvas: got %d, err %v", len(all), err)
	}
	for _, a := range all {
		if a.Entry == "" || a.Frontend == "" || a.Owner == "" || a.Versions == "" || a.Status == "" {
			t.Fatalf("incomplete registration: %+v", a)
		}
	}
	if !strings.Contains(call(staff, "GET", path+"?appId=canvas", "", 200), "development") {
		t.Fatal("missing draft")
	}
	const legacy = "yingce-collab-canvas"
	legacyPublic := call("", "GET", publicApplications+"?appId="+legacy, "", 200)
	if !strings.Contains(legacyPublic, `"entry":"yingce-collab-canvas"`) {
		t.Fatal(legacyPublic)
	}
	for _, url := range []string{"/api/v1/catalog", "/api/v1/catalog/tools"} {
		tools := call(staff, "GET", url, "", 200)
		if !strings.Contains(tools, `"id":"yingce-collab-canvas"`) || strings.Contains(tools, `"id":"canvas"`) {
			t.Fatal("legacy tool and AI app must stay separate in " + url)
		}
	}
	body := `{"appId":"cut","revision":1,"owner":"test","versions":"0.2.0","status":"inactive"}`
	call(staff, "PUT", path, strings.NewReplacer("cut", "canvas", "inactive", "published", "0.2.0", "暂无").Replace(body), 400)
	call(staff, "PUT", path, `{"appId":"canvas","revision":1,"owner":"AI","versions":"暂无","status":"development"}`, 200)
	if call("", "GET", publicApplications+"?appId="+legacy, "", 200) != legacyPublic {
		t.Fatal("AI edits changed legacy tool")
	}
	call("", "GET", publicApplications+"?appId=canvas", "", 404)
	call(staff, "PUT", path, body, 200)
	call(staff, "PUT", path, body, 409)
	call("", "GET", publicApplications+"?appId=cut", "", 404)
	reopened, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rows, err := reopened.List("cut", false)
	if err != nil || len(rows) != 1 || rows[0].Owner != "test" || rows[0].Revision != 2 {
		t.Fatal(rows, err)
	}
	call(staff, "PUT", path, strings.NewReplacer("inactive", "published", "revision\":1", "revision\":2").Replace(body), 200)
	if !strings.Contains(call("", "GET", publicApplications+"?appId=cut", "", 200), "0.2.0") {
		t.Fatal("stale version")
	}

	for _, url := range []string{"/api/v1/entitlement/matrix", "/api/v1/entitlement/public-matrix"} {
		matrix := call(staff, "GET", url, "", 200)
		if !strings.Contains(matrix, `"featureId":"yingce-collab-canvas"`) || strings.Contains(matrix, `"featureId":"canvas"`) {
			t.Fatal("legacy permissions changed or AI app exposed in " + url)
		}
	}
	m := app.Membership
	const unit = membership.MicrocreditScale
	before, err := m.AdminGrantUserCredits(id, 10, 0, "fixture", "test")
	if err != nil {
		t.Fatal(err)
	}
	balance := before.TotalAvailableMicros()
	b := cutgw.MembershipBilling{E: m}
	key, _, err := b.ReserveOnce(id, "", "tts_synth", "cut-test", 3*unit)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Settle(key, 2*unit); err != nil {
		t.Fatal(err)
	}
	if _, err = m.ReserveCredits(id, "tts_synth", "cut-test", unit); err == nil {
		t.Fatal("cross-app replay")
	}
	r, err := m.ReserveCredits(id, "tts_synth", "tool-test", unit)
	if err != nil {
		t.Fatal(err)
	}
	_, after, err := m.SettleReservation(r.ID, unit)
	if err != nil || balance-after.TotalAvailableMicros() != 3*unit {
		t.Fatal("shared balance", err)
	}
	reloaded, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	usage := reloaded.ApplicationUsage(id)
	if usage["cut"].Settlements != 1 || usage["cut"].Micros != 2*unit || usage["toolbox"].Micros != unit || len(usage) != 2 {
		t.Fatal(usage)
	}
	if !strings.Contains(call(staff, "GET", path+"?appId=cut", "", 200), `"micros":2000000`) {
		t.Fatal("stats")
	}
}
