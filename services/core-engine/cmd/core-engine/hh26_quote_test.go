package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

func TestHH26Quotes(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	base := httptest.NewServer(app.Handler)
	defer base.Close()
	root, uid := bootstrapAdminHelper(t, app, base.URL, "quote_root", "Test#2026!")
	other, _ := seedSiteMember(t, app, "quote_other", "Staff#2026!", "Other")
	wallet := app.Membership
	wallet.SetFirstMonthFreeNoPoints(false)
	if _, err = wallet.AdminGrantUserCredits(uid, 10, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	gateway := cutgw.New(app.CutGateway.Store(), cutgw.RouteOptions{Billing: cutgw.MembershipBilling{E: wallet}})
	mux := http.NewServeMux()
	svc := registerTaskQuotes(mux, pricing.Service{Users: app.Auth, Gateway: gateway, Members: wallet, Access: app.Entitlement, Registry: reg})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, e := app.Auth.AuthenticateRequest(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalCtxKey, u)))
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	const path = "/api/v1/cut/task-quotes"
	const confirm = "/api/v1/cut/task-confirmations"
	call := func(h http.Handler, token, url string, value any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(value)
		r := httptest.NewRequest("POST", url, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	want := func(w *httptest.ResponseRecorder, status int) string {
		t.Helper()
		if w.Code != status || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatalf("expected %d got %d %s", status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	archive := func(price int64) string {
		const id = "cut.title"
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)[0]
		cfg := pricing.Config{ToolID: "huahua-edit", Rule: catalog.PriceRule{AppID: "cut", FeatureID: id, Unit: "次", Base: &price}, Models: []cutgw.PriceSource{{ID: "PRIVATE", Unit: "次", Micros: price, Enabled: true}}, Schemes: []cutgw.PriceScheme{{ID: "talk-clear", Enabled: true, ServiceIDs: []string{"PRIVATE"}}}}
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: f}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "0.1.0", Features: []string{id}}, Workflow: cutgw.FrozenWorkflow{Plan: cutgw.SkillRef{ID: "talk-clear", Name: "口播"}, Steps: []cutgw.FrozenStep{{FeatureID: id, Prompt: "PRIVATE", Primary: cutgw.FrozenTarget{Route: cutgw.Route{ID: "PRIVATE"}}}}}, Prices: map[string]configdraft.Price{"PRIVATE": {Rate: price, Config: cfg}}}
		b, _ := json.Marshal(d)
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		if err := reg.StoreCompiled("cut", id, "talk-clear", hash, b); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	first := archive(5000000)
	in := configdraft.TaskInput{Hash: first, ProjectID: "draft", InputHash: strings.Repeat("a", 64), Client: configdraft.Client{Schema: 1, Version: "0.1.0", Features: []string{"cut.title"}}}
	want(call(app.Handler, root, path, in), 423)
	want(call(app.Handler, root, confirm, map[string]any{}), 423)
	want(call(handler, root, path, in), 409)
	want(call(handler, root, path, map[string]any{"finalMicros": 1}), 400)
	if err := svc.Activate("cut", 0, []string{first}); err != nil {
		t.Fatal(err)
	}
	issue := func() configdraft.TaskConfirmation {
		t.Helper()
		var q configdraft.TaskQuote
		raw := want(call(handler, root, path, in), 200)
		if json.Unmarshal([]byte(raw), &q) != nil || q.Final <= 0 {
			t.Fatal(raw)
		}
		return configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "confirm_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final}
	}
	legacy := in
	legacy.Client.Version = "0.0.9"
	want(call(handler, root, path, legacy), 409)
	svc.MaxAge = time.Millisecond
	expired := issue()
	time.Sleep(35 * time.Millisecond) // Windows clock resolution may exceed the test TTL.
	svc.MaxAge = 0
	want(call(handler, root, confirm, expired), 409)
	c := issue()
	want(call(handler, other, confirm, c), 409)
	bad := c
	wrong := int64(1)
	bad.Accepted = &wrong
	want(call(handler, root, confirm, bad), 409)
	bad.Accepted = nil
	want(call(handler, root, confirm, bad), 400)
	wallet.SetFirstMonthFreeNoPoints(true)
	want(call(handler, root, confirm, c), 409)
	wallet.SetFirstMonthFreeNoPoints(false)
	in.Hash = archive(60000000)
	if err := svc.Activate("cut", 1, []string{in.Hash}); err != nil {
		t.Fatal(err)
	}
	want(call(handler, root, confirm, c), 409)
	engine, err := openCutEngine(t.TempDir(), "test", true)
	if err != nil {
		t.Fatal(err)
	}
	engine.AI.CloudURL, engine.AI.CloudTok = srv.URL, root
	project, err := engine.CreateProject("fixture", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	local := cut.NewServer(engine, "desktop", "").Handler()
	raw := want(call(local, "desktop", "/api/cut/task-quotes", map[string]string{"projectId": project.ID, "hash": in.Hash}), 200)
	var q configdraft.TaskQuote
	if json.Unmarshal([]byte(raw), &q) != nil || q.Final != 60000000 {
		t.Fatal(raw)
	}
	a := configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "desktop_request", RequestDigest: q.RequestDigest, Accepted: &q.Final}
	b := issue()
	if u, _, _, _ := wallet.GetState(uid); u.ReservedMicros != 0 || u.TotalAvailableMicros() != 110000000 {
		t.Fatal("quote balance", u.TotalAvailableMicros())
	}
	const n = 16
	replies := make(chan *httptest.ResponseRecorder, n)
	for i := 0; i < n; i++ {
		req := a
		if i%2 == 1 {
			req = b
		}
		go func() { replies <- call(handler, root, confirm, req) }()
	}
	var receipt string
	count := 0
	for i := 0; i < n; i++ {
		w := <-replies
		if w.Code == 402 {
			continue
		}
		text := want(w, 200)
		if receipt != "" && receipt != text {
			t.Fatal("two holds", receipt, text)
		}
		receipt = text
		count++
	}
	if count != n/2 {
		t.Fatal(count)
	}
	var result struct {
		TaskID string `json:"taskId"`
	}
	if err = json.Unmarshal([]byte(receipt), &result); err != nil {
		t.Fatal(err)
	}
	task, ok := wallet.CutTask(uid, result.TaskID)
	if !ok || task.ConfigHash != in.Hash || task.Final != 60000000 || task.PlanID != "talk-clear" || !strings.Contains(task.PriceJSON, "PRIVATE") {
		t.Fatal("missing binding")
	}
	win := a
	if task.RequestID == b.RequestID {
		win = b
	}
	if got := want(call(local, "desktop", "/api/cut/task-confirmations", win), 200); strings.TrimSpace(got) != strings.TrimSpace(receipt) {
		t.Fatal(got, receipt)
	}
	bad = win
	bad.RequestDigest = strings.Repeat("f", 64)
	want(call(handler, root, confirm, bad), 409)
	bad = win
	bad.RequestID = "second_request"
	want(call(handler, root, confirm, bad), 409)
	bad = issue()
	bad.RequestID = win.RequestID
	want(call(handler, root, confirm, bad), 409)
	u, _, rows, _, report := wallet.BillingState(uid)
	freezes := 0
	for _, row := range rows {
		if row.Type == "reserve" {
			freezes++
		}
	}
	if freezes != 1 || u.ReservedMicros != 60000000 || u.TotalAvailableMicros() != 50000000 || len(report.Issues) != 0 {
		t.Fatal(freezes, u.ReservedMicros, u.TotalAvailableMicros(), report.Issues)
	}
	reloaded, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc.Prices.Members = reloaded
	if got := want(call(handler, root, confirm, win), 200); got != receipt {
		t.Fatal("retry after restart")
	}
}
