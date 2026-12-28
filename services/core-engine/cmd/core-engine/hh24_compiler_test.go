package main

import (
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/entitlement"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
)

func TestHH24Compiler(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	web := resolveCanonicalWebDir()
	dir := t.TempDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "config_root", "Test#2026!")
	staff, id := seedSiteMember(t, app, "config_staff", "Staff#2026!", "Staff")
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

	const compile = adminaccess.DraftCompile
	const references = adminaccess.DraftReferences
	const q = `{"appId":"cut","featureId":"cut.title","planId":"title-clear","client":{"schema":1,"version":"1.2.0","features":["cut.title"]}}`
	call(staff, "POST", compile, q, 403)
	call(staff, "GET", references+"?kind=model&id=mock", "", 403)
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"ai","reason":"reassignment"}`, id), 200)
	call(staff, "POST", compile, q, 400)
	const channel = `{"id":"demo","name":"测试","directory":"manual","baseUrl":"https://mock.invalid/v1","credential":"fixture-key","models":[{"source":"manual","id":"mock","kind":"text","protocol":"chat","capability":"title","basePrice":2,"multiplier":1,"parameters":{"max_tokens":150}}]}`
	call(staff, "PUT", "/api/v1/cut/admin/channels", channel, 200)
	rt := cutgw.Route{ID: "test.title", ChannelID: "demo", UseChannelKey: true, Name: "标题", Capability: "title", Kind: cutgw.KindChat, BaseURL: "https://mock.invalid/v1", Model: "mock", Unit: cutgw.UnitCall, Enabled: true}
	if _, err := app.CutGateway.Store().Upsert(rt); err != nil {
		t.Fatal(err)
	}
	call(root, "PUT", "/api/v1/cut/admin/edit-skills?draft=1", `{"rev":0,"rules":[{"id":"title.subtitle","layer":"common","name":"标题规范","featureId":"cut.title","prompt":"字幕按时间去重","enabled":true}],"skills":[{"id":"title-clear","featureId":"cut.title","name":"title-clear","category":"自由","prompt":"撰写标题","refs":["title.subtitle"],"enabled":true},{"id":"title-tutorial","featureId":"cut.title","name":"title-tutorial","category":"自由","prompt":"撰写标题","refs":["title.subtitle"],"enabled":true}]}`, 200)
	const flow = `{"featureId":"cut.title","planId":"title-clear","minClientVersion":"1.1.0","steps":[{"id":"write","featureId":"cut.title","skillId":"title-clear","primary":{"routeId":"test.title","accountId":"channel:demo","model":"mock","supplierId":"https://mock.invalid/v1"},"parameters":{"temperature":0.5},"onFailure":"stop"}]}`
	call(staff, "PUT", "/api/v1/cut/admin/workflows", flow, 200)
	call(staff, "POST", compile, q, 400)
	rt.Price = 2
	if _, err := app.CutGateway.Store().Upsert(rt); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(q, "1.2.0", "1.0.9", 1), strings.Replace(q, `"schema":1`, `"schema":0`, 1), strings.Replace(q, `["cut.title"]`, "[]", 1), strings.Replace(q, `"cut"`, `"canvas"`, 1)} {
		call(staff, "POST", compile, bad, 400)
	}
	const price = `{"appId":"cut","featureId":"cut.title","unit":"次","baseMicros":3000000,"schemeMicros":{"title-clear":1500000},"revision":0}`
	call(staff, "PUT", adminaccess.PriceRules, price, 200)
	preview := func() configdraft.Preview {
		t.Helper()
		raw := call(staff, "POST", compile, q, 200)
		var result configdraft.Preview
		if json.Unmarshal([]byte(raw), &result) != nil || len(result.Public.Hash) != 64 || strings.Contains(raw, "fixture-key") || strings.Contains(raw, "enc:") || strings.Contains(raw, "字幕按时间") {
			t.Fatal(raw)
		}
		public, _ := json.Marshal(result.Public)
		for _, secret := range []string{"rule.cut", "test.title", "channel:demo", "mock", "prompt", "supplier", "apiKey", "serviceMicros", "temperature", "source"} {
			if strings.Contains(string(public), secret) {
				t.Fatal(string(public))
			}
		}
		return result
	}
	first := preview()
	if len(first.Public.Rates) != 1 || first.Public.Rates[0].Micros != 1500000 || len(first.Changes) == 0 {
		t.Fatal(first)
	}
	again := preview()
	if again.Public.Hash != first.Public.Hash || len(again.Changes) != 0 {
		t.Fatal("unstable compilation")
	}
	for _, key := range []string{"channel&id=demo", "model&id=mock", "skill&id=title.subtitle", "skill&id=title-clear"} {
		raw := call(staff, "GET", references+"?kind="+key, "", 200)
		if !strings.Contains(raw, `"featureId":"cut.title"`) || !strings.Contains(raw, `"appId":"cut"`) {
			t.Fatal(raw)
		}
	}
	call(staff, "PUT", adminaccess.Features, `{"appId":"cut","featureId":"cut.title","name":"新标题","sort":1,"hidden":false,"revision":0}`, 200)
	call(staff, "PUT", adminaccess.PriceRules, strings.Replace(strings.Replace(price, "1500000", "1200000", 1), `"revision":0`, `"revision":1`, 1), 200)
	second := preview()
	if second.Base != first.Public.Hash || second.Public.Hash == first.Public.Hash || second.Public.Name != "新标题" || second.Public.Rates[0].Micros != 1200000 || len(second.Changes) < 2 {
		t.Fatal(second)
	}
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	svc := configdraft.Service{Prices: pricing.Service{Registry: reg}}
	snapshot, err := svc.Load(first.Public.Hash)
	if err != nil {
		t.Fatal(err)
	}
	old, err := snapshot.Internal()
	if err != nil || old.Feature.Name == "新标题" || old.Prices[rt.ID].Rate != 1500000 || old.Workflow.Steps[0].Primary.Parameters["max_tokens"] != 150 || old.Workflow.Steps[0].Primary.Parameters["temperature"] != 0.5 || !strings.Contains(old.Workflow.Steps[0].Prompt, "字幕按时间") {
		t.Fatal("snapshot mismatch", err)
	}
	frozen := old.Prices[rt.ID].Config
	quote, err := pricing.Calculate(frozen, pricing.Selection{AppID: "cut", FeatureID: "cut.title", ServiceID: rt.ID, SchemeID: "title-clear", Quantity: 1000000}, membership.PricingAccount{}, entitlement.AccessDecision{FeatureID: frozen.ToolID, Allowed: true}, id, time.Now())
	if err != nil || quote.Final != 1500000 {
		t.Fatal("old quote drift", quote, err)
	}
	old.Workflow.Steps[0].Primary.Parameters["max_tokens"] = 5
	old, _ = snapshot.Internal()
	if old.Workflow.Steps[0].Primary.Parameters["max_tokens"] != 150 {
		t.Fatal("mutable snapshot")
	}
	if _, err := snapshot.ClientView(configdraft.Client{Schema: 1, Version: "1.0.0", Features: []string{"cut.title"}}); err == nil {
		t.Fatal("old client accepted")
	}
	// Changing only the catalog label must preserve the title workflow.
	reused := strings.Replace(strings.Replace(channel, `"credential":"fixture-key"`, `"rev":1`, 1), `"capability":"title"`, `"capability":"translate"`, 1)
	call(staff, "PUT", "/api/v1/cut/admin/channels", reused, 200)
	compiled, err := svc.Load(preview().Public.Hash)
	if err != nil {
		t.Fatal(err)
	}
	current, err := compiled.Internal()
	if err != nil {
		t.Fatal(err)
	}
	target := current.Workflow.Steps[0].Primary
	if target.Protocol != "chat" || target.Route.Capability != "title" || target.Route.Model != rt.Model || target.Parameters["max_tokens"] != 150 {
		t.Fatal("chat reuse changed the title binding")
	}
	// Keep the same channel and model ID but switch to a valid speech entry.
	const conflict = `{"id":"demo","rev":2,"name":"测试","directory":"manual","baseUrl":"https://mock.invalid/v1","models":[{"source":"manual","id":"mock","kind":"audio","protocol":"speech","capability":"tts","basePrice":2,"multiplier":1}]}`
	call(staff, "PUT", "/api/v1/cut/admin/channels", conflict, 200)
	if raw := call(staff, "POST", compile, q, 400); !strings.Contains(raw, "协议") {
		t.Fatal("expected protocol rejection", raw)
	}
}
