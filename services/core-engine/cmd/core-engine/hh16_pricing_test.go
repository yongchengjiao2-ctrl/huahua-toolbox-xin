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

func TestHH16Pricing(t *testing.T) {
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
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "price_root", "Test#2026!")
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
	const skillPath = "/api/v1/cut/admin/edit-skills"
	var set struct {
		Rev int64 `json:"rev"`
	}
	if err := json.Unmarshal([]byte(call(staff, "GET", skillPath, "", 200)), &set); err != nil {
		t.Fatal(err)
	}
	call(staff, "PUT", skillPath, fmt.Sprintf(`{"rev":%d,"skills":[{"id":"fixture.voice","featureId":"cut.tts","name":"测试声音方案","category":"自由","prompt":"test","enabled":false,"serviceIds":["fixture.tts"]}]}`, set.Rev), 200)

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
	if q := read(body); q.Final != 3000000 || q.Access.Allowed {
		t.Fatal(q)
	}
	if _, err := app.Membership.AdminGiftMonth(uid, "fixture", "fixture", time.Now().AddDate(-1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	before, _, ledger, _ := app.Membership.ExistingState(uid)
	if q := read(body); q.Final != 2700000 || !q.Access.Allowed {
		t.Fatal(q)
	}
	if raw := call(staff, "GET", route, "", 200); strings.Contains(raw, "test.invalid") || !strings.Contains(raw, "fixture.voice") {
		t.Fatal(raw)
	}
	rule := `{"appId":"cut","featureId":"cut.tts","revision":0,"unit":"千字","baseMicros":7000000,"serviceMicros":{"fixture.tts":6000000},"schemeMicros":{"fixture.voice":5000000}}`
	for _, invalid := range []string{strings.Replace(rule, "fixture.tts", "unknown", 1), strings.Replace(rule, "千字", "分钟", 1), strings.Replace(rule, "7000000", "-1", 1), strings.Replace(rule, "cut.tts", "cut.music.lx", 1)} {
		call(staff, "PUT", path, invalid, 400)
	}
	call(staff, "PUT", path, rule, 200)
	call(staff, "PUT", path, rule, 409)
	if q := read(body); q.Final != 5400000 {
		t.Fatal(q)
	}
	scheme := strings.Replace(body, "}", `,"schemeId":"fixture.voice"}`, 1)
	if q := read(scheme); q.Final != 4500000 {
		t.Fatal(q)
	}
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	current, err := reg.PriceDraft("cut", "cut.tts")
	if err != nil || current.Revision != 1 || current.Schemes["fixture.voice"] != 5000000 {
		t.Fatal(current, err)
	}
	for _, extra := range []string{"price", "finalMicros", "baseMicros", "discountBps", "planId", "actualMicros"} {
		call(staff, "POST", preview, strings.Replace(body, "}", `,"`+extra+`":0}`, 1), 400)
	}
	call(staff, "POST", preview, strings.Replace(body, "fixture.tts", "not-tts", 1), 400)
	call(staff, "POST", preview, strings.Replace(body, uid, "unknown", 1), 404)
	for _, fid := range []string{"cut.music.local", "cut.music.lx", "cut.export"} {
		if q := read(fmt.Sprintf(`{"userId":%q,"appId":"cut","featureId":%q,"quantityMicros":1000000}`, uid, fid)); q.Final != 0 {
			t.Fatal(q)
		}
	}
	if os.Getenv("HH16_BROWSER") == "1" {
		cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh16_pricing.py", srv.URL, uid)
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
}
