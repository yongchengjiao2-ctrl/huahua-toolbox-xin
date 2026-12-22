package main

import (
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/pricing"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
)

func TestHH18Canvas(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	web := resolveCanonicalWebDir()
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "canvas_root", "Test#2026!")
	staff, id := seedSiteMember(t, app, "price_staff", "Staff#2026!", "Staff")
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("X-Admin-Reason", "configuration")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	const path = adminaccess.PriceRules
	const preview = adminaccess.PricePreview
	const route = path + "?appId=cut&featureId=cut.tts"
	_, uid := seedSiteMember(t, app, "price_member", "Member#2026!", "Member")
	app.Membership.EndTrialNow(uid)
	body := fmt.Sprintf(`{"userId":%q,"appId":"cut","featureId":"cut.tts","serviceId":"fixture.tts","quantityMicros":1000000}`, uid)
	call(staff, "POST", preview, body, 403)
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"ai","reason":"reassignment"}`, id), 200)
	if _, err := app.CutGateway.Store().Upsert(cutgw.Route{ID: "fixture.tts", Name: "测试配音", Model: "fixture", Kind: cutgw.KindSpeech, Capability: "tts", BaseURL: "https://test.invalid", Price: 3, Unit: cutgw.UnitKChars}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call(staff, "GET", "/api/v1/cut/admin/routes", "", 200), `"featureId":"cut.tts"`) {
		t.Fatal("route missing feature")
	}
	read := func(body string) pricing.Quote {
		t.Helper()
		var reply struct {
			Quote       pricing.Quote
			PreviewOnly bool
		}
		raw := call(staff, "POST", preview, body, 200)
		if json.Unmarshal([]byte(raw), &reply) != nil || !reply.PreviewOnly {
			t.Fatal(raw)
		}
		return reply.Quote
	}
	before, _, ledger, _ := app.Membership.ExistingState(uid)
	var plans struct {
		Items []struct {
			Status          string
			CanvasContracts []catalog.CanvasContract
		}
	}
	raw := call(root, "GET", adminaccess.Applications+"?appId=canvas", "", 200)
	if json.Unmarshal([]byte(raw), &plans) != nil || len(plans.Items) != 1 || plans.Items[0].Status != "development" || len(plans.Items[0].CanvasContracts) != 6 {
		t.Fatal(raw)
	}
	ids := map[string]bool{}
	for _, c := range plans.Items[0].CanvasContracts {
		if ids[c.ID] || len(c.Inputs) == 0 || len(c.Outputs) == 0 || len(c.RequiredClientFlags) == 0 {
			t.Fatal(c)
		}
		ids[c.ID] = true
	}
	for _, id := range []string{"text", "image", "video", "audio", "multimodal", "graph"} {
		if !ids["canvas."+id] {
			t.Fatal(id)
		}
	}
	call("", "GET", publicApplications+"?appId=canvas", "", 404)
	call("", "GET", publicFeatures+"?appId=canvas", "", 404)
	call("", "GET", publicApplications+"?appId=yingce-collab-canvas", "", 200)
	for _, url := range []string{publicApplications, publicFeatures + "?appId=cut"} {
		raw := call("", "GET", url, "", 200)
		if strings.Contains(raw, "canvas.") || strings.Contains(raw, "canvasContracts") {
			t.Fatal("public canvas metadata")
		}
	}
	canvasPath := path + "?appId=canvas&featureId=canvas.audio"
	member, _ := seedSiteMember(t, app, "canvas_user", "Member#2026!", "User")
	call(member, "GET", canvasPath, "", 403)
	canvasBody := strings.NewReplacer(`"cut"`, `"canvas"`, "cut.tts", "canvas.audio").Replace(body)
	call(member, "POST", preview, canvasBody, 403)
	for _, url := range []string{route, canvasPath} {
		raw := call(staff, "GET", url, "", 200)
		if !strings.Contains(raw, "fixture.tts") || strings.Contains(raw, "test.invalid") {
			t.Fatal(raw)
		}
	}
	cutRule := `{"appId":"cut","featureId":"cut.tts","revision":0,"unit":"千字","serviceMicros":{"fixture.tts":6000000}}`
	canvasRule := strings.NewReplacer(`"cut"`, `"canvas"`, "cut.tts", "canvas.audio", "6000000", "2000000").Replace(cutRule)
	for _, bad := range []string{"cut.tts", "canvas.image", "canvas.text", "canvas.unknown"} {
		call(staff, "PUT", path, strings.Replace(canvasRule, "canvas.audio", bad, 1), 400)
	}
	call(staff, "PUT", path, cutRule, 200)
	call(staff, "PUT", path, canvasRule, 200)
	call(staff, "PUT", path, canvasRule, 409)
	q := read(canvasBody)
	if q.Final != 2000000 || q.Access.Allowed || q.Access.ReasonCode != "development" || q.AppID != "canvas" || q.ServiceID != "fixture.tts" {
		t.Fatal(q)
	}
	if q := read(body); q.Final != 6000000 || q.Revision != 1 {
		t.Fatal(q)
	}
	if os.Getenv("HH18_BROWSER") == "1" {
		cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh18_canvas.py", srv.URL, uid)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	after, _, afterLedger, _ := app.Membership.ExistingState(uid)
	if after.Version != before.Version || after.ReservedMicros != before.ReservedMicros || after.TotalAvailableMicros() != before.TotalAvailableMicros() || len(ledger) != len(afterLedger) {
		t.Fatal("preview changed wallet")
	}
	if app.CutGateway.Store().Routes()[0].Price != 3 {
		t.Fatal("live price modified")
	}
	// Simulate ledger origins only. The development-only canvas route stays closed.
	w := app.Membership
	if _, err := w.AdminGrantUserCredits(uid, 20, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	initial, _, _, _ := w.GetState(uid)
	start := initial.TotalAvailableMicros()
	now := time.Now()
	prices := map[string]int64{"cut": read(body).Final, "canvas": q.Final}
	for origin, amount := range prices {
		res, err := w.ReserveForApp(origin, uid, "", "tts_synth", "fixture-"+origin, amount, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = w.SettleReservation(res.ID, amount); err != nil {
			t.Fatal(err)
		}
	}
	entries := w.ReportEntries(uid)
	for origin, amount := range prices {
		report := businessReport(businessFilter{user: uid, app: origin, start: now.Add(-time.Minute), end: now.Add(time.Minute), page: 1}, entries, nil)
		if report.Charged != amount || report.WalletIncluded {
			t.Fatal(origin, report.Charged)
		}
	}
	state, _, _, _, audit := w.BillingState(uid)
	delta := start - state.TotalAvailableMicros() - prices["cut"] - prices["canvas"]
	if delta != 0 || state.ReservedMicros != 0 || len(audit.Issues) != 0 {
		t.Fatal(delta, state.ReservedMicros, audit.Issues)
	}
	t.Logf("cut=%d canvas=%d shared wallet delta=%d frozen=%d", prices["cut"], prices["canvas"], delta, state.ReservedMicros)
}
