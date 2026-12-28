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

	"huahua-toolbox/core-engine/internal/cutjob"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"

	"huahua-toolbox/core-engine/internal/cutgw"

	"huahua-toolbox/core-engine/internal/pricing"
)

func TestMode18Runtime(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", strings.Repeat("x", 32))
	t.Setenv("HUAHUA_CUT_RUNTIME_MANAGED", "1")
	t.Setenv("HUAHUA_CUT_BILLING", "1")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	base := httptest.NewServer(app.Handler)
	defer base.Close()
	root, uid := bootstrapAdminHelper(t, app, base.URL, "quote_root", "Test#2026!")
	other, otherID := seedSiteMember(t, app, "quote_other", "Staff#2026!", "Other")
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

	gateway := app.CutGateway
	svc := &configdraft.TaskQuotes{Service: configdraft.Service{Prices: pricing.Service{Users: app.Auth, Gateway: gateway, Members: wallet, Access: app.Entitlement, Registry: reg}}}
	const mode = "/admin/runtime-mode"
	call := func(token, method, path string, body any, status int) string {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/api/v1/cut"+path, bytes.NewReader(data))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("X-Admin-Reason", "maintenance")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s want %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	put := func(name, id string, rev int, confirm bool, code int) {
		t.Helper()
		call(root, "PUT", mode, map[string]any{"mode": name, "testerId": id, "rev": rev, "confirmLive": confirm}, code)
	}
	catalogCheck := func(token, name string, locked, test bool) {
		t.Helper()
		raw := call(token, "GET", "/ai/catalog", nil, 200)
		var v struct {
			RuntimeMode               string
			BillingLocked, TestAccess bool
		}
		if json.Unmarshal([]byte(raw), &v) != nil || v.RuntimeMode != name || v.BillingLocked != locked || v.TestAccess != test || strings.Contains(raw, "testerId") || strings.Contains(raw, uid) {
			t.Fatal(raw)
		}
	}
	catalogCheck(root, "off", true, false)
	call(other, "GET", mode, nil, 403)
	call(other, "GET", "/admin/runtime-users", nil, 403)
	for _, q := range []string{"quote_root", uid} {
		var rows struct{ Items []map[string]string }
		raw := call(root, "GET", "/admin/runtime-users?q="+q, nil, 200)
		if json.Unmarshal([]byte(raw), &rows) != nil || len(rows.Items) != 1 || len(rows.Items[0]) != 3 || rows.Items[0]["id"] != uid {
			t.Fatal(raw)
		}
	}
	put("live", "", 0, false, 400)
	put("test", "no_such_user", 0, false, 400)
	put("test", uid, 0, false, 200)
	put("off", "", 0, false, 409)
	catalogCheck(root, "test", false, true)
	catalogCheck(other, "test", true, false)
	call(root, "POST", "/v1/chat/completions", nil, 403)
	var rev int64
	prompt, routes := "fixture", map[string]cutgw.Route{}
	publish := func(audio bool) string {
		t.Helper()
		cap, kind, protocol, unit := "title", "chat", "chat", "次"
		var rate *catalog.PlanPricing
		if audio {
			cap, kind, protocol, unit = "tts", "speech", "speech", "千字"
			rate = &catalog.PlanPricing{Unit: "second", SecondMicros: 125000, Basis: "output", Rounding: "exact"}
		}
		id := "cut." + cap
		route := cutgw.Route{ID: cap + ".beta", BaseURL: "https://beta.invalid", Model: cap + "-old", Kind: kind, Unit: unit, Capability: cap, Price: 1, Enabled: true, APIKey: "synthetic-test-only"}
		if audio {
			route.Voice = "fixture"
		}
		// 只发布新版本不会重存线路和密钥
		r, saved := routes[route.ID]
		if !saved {
			var e error
			if r, e = gateway.Store().Upsert(route); e != nil {
				t.Fatal(e)
			}
			routes[route.ID] = r
		}
		plan := cutgw.SkillRef{ID: "talk-clear", Version: 7}
		st := cutgw.FrozenStep{ID: cap, FeatureID: id, Primary: cutgw.FrozenTarget{Route: r, Protocol: protocol}, Skills: []cutgw.SkillRef{plan}, Prompt: prompt, OnFailure: "stop"}
		price := int64(1000000)
		cfg := pricing.Config{ToolID: "huahua-edit", Rule: catalog.PriceRule{AppID: "cut", FeatureID: id, Unit: unit, Base: &price}, Models: []cutgw.PriceSource{{ID: r.ID, Unit: unit, Micros: price, Enabled: true}}, Schemes: []cutgw.PriceScheme{{ID: plan.ID, Enabled: true, ServiceIDs: []string{r.ID}}}}
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)[0]
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: f}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "0.1.0", Features: []string{id}}, Workflow: cutgw.FrozenWorkflow{Plan: plan, Pricing: rate, Steps: []cutgw.FrozenStep{st}}, Prices: map[string]configdraft.Price{r.ID: {Rate: price, Config: cfg}}}
		b, _ := json.Marshal(d)
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		if err := reg.StoreCompiled("cut", id, "talk-clear", hash, b); err != nil {
			t.Fatal(err)
		}
		if err := svc.Activate("cut", rev, []string{hash}); err != nil {
			t.Fatal(err)
		}
		rev++
		return hash
	}

	hash := publish(false)
	in := cutjob.Input{Project: "draft", Script: "hello"}
	input := configdraft.TaskInput{ProjectID: in.Project, ProjectRev: in.Rev, InputHash: cutjob.Hash(in), Hash: hash, Images: int64(len(in.Frames)), DurationUs: in.Duration(), Characters: int64(len([]rune(in.Script))), Client: configdraft.Client{Schema: 1, Version: "0.1.0", Features: []string{"cut.asr", "cut.vision", "cut.copywrite", "cut.agent", "cut.tts", "cut.sfx.text", "cut.title"}}}
	quote := func(test bool) configdraft.TaskQuote {
		t.Helper()
		q, e := svc.Quote(uid, input)
		if e != nil || q.TestAccess != test || q.RuntimeRev == 0 || test != (q.Final == 0) || test != (q.Lines[0].Final == 0) {
			t.Fatalf("quote %+v %v", q, e)
		}
		return q
	}
	confirm := func(q configdraft.TaskQuote) (string, error) {
		h, e := svc.Confirm(uid, configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "request_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final})
		return h.TaskID, e
	}
	if _, err := svc.Quote(otherID, input); err != configdraft.ErrBillingLocked {
		t.Fatal("wrong tester", err)
	}
	id, e := confirm(quote(true))
	if e != nil {
		t.Fatal(e)
	}
	stub := &hh27Transport{}
	old := http.DefaultTransport
	http.DefaultTransport = stub
	defer func() { http.DefaultTransport = old }()
	out, e := svc.Execute(context.Background(), uid, cutjob.Request{Task: id, Input: in})
	if e != nil || len(stub.calls) != 1 {
		t.Fatalf("execution %v calls %d", e, len(stub.calls))
	}
	if e = svc.Acknowledge(uid, cutjob.Ack{Task: id, Project: in.Project, Rev: 1, Digest: cutjob.Hash(out)}); e != nil {
		t.Fatal(e)
	}
	binding, _ := wallet.CutTask(uid, id)
	if binding.Final != 0 || binding.Settlement.Outcome != "applied" || binding.Settlement.Charged != 0 {
		t.Fatal("test charged")
	}
	rows, e := reportAttempts(svc.Prices)
	if e != nil || len(rows) != 1 || !bytes.Contains(rows[0], []byte(`"testAccess":true`)) {
		t.Fatal("missing test audit")
	}
	stale := quote(true)
	put("live", "", 1, true, 200)
	if _, e = confirm(stale); e == nil {
		t.Fatal("test quote replay")
	}
	paid := quote(false)
	id, e = confirm(paid)
	if e != nil {
		t.Fatal(e)
	}
	put("off", "", 2, false, 200)
	binding, _ = wallet.CutTask(uid, id)
	if binding.Settlement.Released != paid.Final || binding.Settlement.Outcome != "interrupted" {
		t.Fatalf("refund %+v", binding.Settlement)
	}
	put("live", "", 3, true, 200)
	if _, e = confirm(paid); e == nil {
		t.Fatal("cross-mode retry")
	}
	if _, e = svc.Execute(context.Background(), uid, cutjob.Request{Task: id, Input: in}); e == nil || len(stub.calls) != 1 {
		t.Fatal("cross-mode execution")
	}
	paid = quote(false)
	id, e = confirm(paid)
	if e != nil {
		t.Fatal(e)
	}
	out, e = svc.Execute(context.Background(), uid, cutjob.Request{Task: id, Input: in})
	if e != nil {
		t.Fatal(e)
	}
	ack := cutjob.Ack{Task: id, Project: in.Project, Rev: 1, Digest: cutjob.Hash(out)}
	for range 2 {
		if err := svc.Acknowledge(uid, ack); err != nil {
			t.Fatal(err)
		}
	}
	binding, _ = wallet.CutTask(uid, id)
	if binding.Settlement.Charged != paid.Final || paid.Final <= 0 {
		t.Fatal("live charge")
	}
	// 确认之后、调用途中、交付之前发布新版本，都按自己的快照做完，只扣一次旧报价
	for i, when := range []string{"确认后", "调用中", "交付前"} {
		held := quote(false)
		if id, e = confirm(held); e != nil {
			t.Fatal(when, e)
		}
		was := input.Hash
		release := func() { prompt = fmt.Sprint("新版本 ", i); input.Hash = publish(false) }
		if when == "确认后" {
			release()
			svc.RecoverCuts(time.Now(), false)
		} else if when == "调用中" {
			stub.replace = func() { stub.replace = nil; release() }
		}
		if out, e = svc.Execute(context.Background(), uid, cutjob.Request{Task: id, Input: in}); e != nil {
			t.Fatal(when, e)
		}
		if when == "交付前" {
			release()
		}
		for range 2 {
			if e = svc.Acknowledge(uid, cutjob.Ack{Task: id, Project: in.Project, Rev: 1, Digest: cutjob.Hash(out)}); e != nil {
				t.Fatal(when, e)
			}
		}
		binding, _ = wallet.CutTask(uid, id)
		if s := binding.Settlement; binding.ConfigHash != was || was == input.Hash || s.Outcome != "applied" || s.Charged != held.Final || s.Released != 0 {
			t.Fatalf("%s %+v", when, binding)
		}
		old := input
		old.Hash = was
		if _, e = svc.Quote(uid, old); e == nil {
			t.Fatal(when, "旧版本还能报价")
		}
	}
	id, e = confirm(quote(false))
	if e != nil {
		t.Fatal(e)
	}
	stub.replace = func() { put("off", "", 4, false, 200) }
	if _, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: id, Input: in}); err == nil {
		t.Fatal("inflight delivered")
	}
	binding, _ = wallet.CutTask(uid, id)
	if binding.Settlement.Released != paid.Final || binding.Settlement.Charged != 0 {
		t.Fatal("inflight hold")
	}
	if _, err := svc.Quote(uid, input); err != configdraft.ErrBillingLocked {
		t.Fatal("off quote")
	}
	put("test", uid, 5, false, 200)
	input.Hash = publish(true)
	before, _, _, _ := wallet.GetState(uid)
	id, e = confirm(quote(true))
	if e != nil {
		t.Fatal(e)
	}
	out, e = svc.Execute(context.Background(), uid, cutjob.Request{Task: id, Input: in})
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.Acknowledge(uid, cutjob.Ack{Task: id, Project: in.Project, Rev: 1, Digest: cutjob.Hash(out)}); e != nil {
		t.Fatal(e)
	}
	binding, _ = wallet.CutTask(uid, id)
	after, _, _, _ := wallet.GetState(uid)
	if binding.Settlement.AudioUs != 1000000 || binding.Settlement.Charged != 0 || before.TotalAvailableMicros() != after.TotalAvailableMicros() {
		t.Fatalf("test audio %+v", binding.Settlement)
	}

}
