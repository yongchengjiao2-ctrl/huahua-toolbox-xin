package main

import (
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/pricing"
)

// Exercise the historical publication contract only in a locked fixture.
// Production BuildApp always mounts the MCP-only gateway.
func buildLegacyReleaseFixture(cfg AppConfig) (*AppComponents, error) {
	return buildAppWithGateway(cfg, func(mux *http.ServeMux, dir string, users *auth.Service, mem *membership.Engine) (*cutgw.Gateway, error) {
		store, err := cutgw.NewStore(dir, "")
		if err != nil {
			return nil, err
		}
		gw := cutgw.New(store, cutgw.RouteOptions{Locked: true, Billing: cutgw.MembershipBilling{E: mem}, ResolveUser: func(r *http.Request) (string, bool, bool) {
			_, u, e := users.AuthenticateToken(auth.ExtractTokenFromRequest(r))
			if e != nil || u == nil {
				return "", false, false
			}
			return u.ID, u.Role == auth.RoleAdmin || adminaccess.Granted(r, u.ID), true
		}})
		gw.RegisterRoutes(mux)
		return gw, nil
	})
}

func TestHH31Release(t *testing.T) {
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	web := resolveCanonicalWebDir()
	dir := t.TempDir()
	app, err := buildLegacyReleaseFixture(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, uid := bootstrapAdminHelper(t, app, srv.URL, "config_root", "Test#2026!")
	staff, id := seedSiteMember(t, app, "config_staff", "Staff#2026!", "Staff")
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("X-Admin-Reason", "publishing")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	const channel = `{"id":"demo","name":"测试","directory":"manual","baseUrl":"https://mock.invalid/v1","credential":"fixture-key","models":[{"source":"manual","id":"mock","kind":"text","protocol":"chat","capability":"title","basePrice":2,"multiplier":1,"parameters":{"max_tokens":150}},{"source":"manual","id":"next","kind":"text","protocol":"chat","capability":"title","basePrice":2,"multiplier":1,"parameters":{"max_tokens":150}}]}`
	call(root, "PUT", "/api/v1/cut/admin/channels", channel, 200)
	rt := cutgw.Route{ID: "test.title", ChannelID: "demo", UseChannelKey: true, Name: "标题", Price: 2, Capability: "title", Kind: cutgw.KindChat, BaseURL: "https://mock.invalid/v1", Model: "mock", Unit: cutgw.UnitCall, Enabled: true}
	if _, err := app.CutGateway.Store().Upsert(rt); err != nil {
		t.Fatal(err)
	}
	call(root, "PUT", "/api/v1/cut/admin/edit-skills?draft=1", `{"rev":0,"rules":[{"id":"title.subtitle","layer":"common","name":"标题规范","featureId":"cut.title","prompt":"字幕按时间去重","enabled":true}],"skills":[{"id":"title-clear","featureId":"cut.title","name":"title-clear","category":"自由","prompt":"撰写标题","refs":["title.subtitle"],"enabled":true},{"id":"title-tutorial","featureId":"cut.title","name":"title-tutorial","category":"自由","prompt":"撰写标题","refs":["title.subtitle"],"enabled":true}]}`, 200)
	const flow = `{"featureId":"cut.title","planId":"title-clear","minClientVersion":"6.9.25","steps":[{"id":"write","featureId":"cut.title","skillId":"title-clear","primary":{"routeId":"test.title","accountId":"channel:demo","model":"mock","supplierId":"https://mock.invalid/v1"},"parameters":{"temperature":0.5},"onFailure":"stop"}]}`
	call(root, "PUT", "/api/v1/cut/admin/workflows", flow, 200)
	const path = adminaccess.ConfigRelease
	call(staff, "GET", path, "", 403)
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"release","reason":"reassignment"}`, id), 200)
	read := func() configdraft.Center {
		t.Helper()
		raw := call(staff, "GET", path, "", 200)
		var c configdraft.Center
		if json.Unmarshal([]byte(raw), &c) != nil || strings.Contains(raw, "fixture-key") {
			t.Fatal(raw)
		}
		return c
	}
	plans := []configdraft.PlanKey{{FeatureID: "cut.title", PlanID: "title-clear"}}
	tester := uid
	act := func(action string, status int) {
		t.Helper()
		c := read()
		b, _ := json.Marshal(configdraft.ReleaseRequest{Action: action, Tester: tester, Plans: plans, Revision: c.Live.Revision, Seq: c.Seq})
		call(staff, "POST", path, string(b), status)
	}
	act("preview", 400)
	compatible := strings.Replace(flow, "6.9.25", "6.9.17", 1)
	put := func(body string, rev int) {
		t.Helper()
		call(root, "PUT", "/api/v1/cut/admin/workflows", fmt.Sprintf(`{"revision":%d,`, rev)+body[1:], 200)
	}
	put(compatible, 1)
	tester = id
	act("preview", 400)
	tester = uid
	act("preview", 200)
	act("full", 400)
	act("pilot", 200)
	act("full", 400)
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	check := func(user string, count int) string {
		t.Helper()
		_, list, err := reg.PublishedFor(user)
		if err != nil || len(list) != count {
			t.Fatal(user, list, err)
		}
		if count > 0 {
			return list[0]
		}
		return ""
	}
	old := check(uid, 1)
	check(id, 0)
	act("rollback", 200)
	if rev, _, _ := reg.PublishedFor(uid); rev != 0 {
		t.Fatal("legacy", rev)
	}
	act("preview", 200)
	act("pilot", 200)
	act("pass", 400)
	syncPilot := func() {
		call(root, "GET", "/api/v1/cut/client-config?appId=cut&schema=1&version=6.9.17&feature=cut.title", "", 200)
	}
	call(root, "GET", "/api/v1/cut/client-config?appId=cut&schema=1&version=6.9.16&feature=cut.title", "", 200)
	act("pass", 400)
	syncPilot()
	act("pass", 200)
	act("full", 200)
	if check(id, 1) != old {
		t.Fatal("full")
	}
	call(staff, "POST", path, `{"Action":"rollback"}`, 409)
	call(root, "PUT", adminaccess.Features, `{"appId":"cut","featureId":"cut.title","name":"新标题","sort":1,"hidden":false,"revision":0}`, 200)
	act("preview", 200)
	act("pilot", 200)
	syncPilot()
	act("pass", 200)
	rt.Model = "next"
	if _, err := app.CutGateway.Store().Upsert(rt); err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(compatible, "mock\"", "next\"", 1)
	put(changed, 2)
	act("full", 400)
	act("rollback", 200)
	put(strings.ReplaceAll(changed, "title-clear", "title-tutorial"), 0)
	plans = append(plans, configdraft.PlanKey{FeatureID: "cut.title", PlanID: "title-tutorial"})
	act("preview", 200)
	c := read()
	if len(c.Impact) != 2 || c.Impact[1].Status != "新增" || len(c.Preview.Plans) != 2 || c.Preview.Plans[0].Name != "新标题" {
		t.Fatal(c)
	}
	act("pilot", 200)
	check(uid, 2)
	if check(id, 1) != old {
		t.Fatal("pilot leaked")
	}
	syncPilot()
	act("pass", 200)
	act("full", 200)
	next := check(id, 2)
	act("preview", 200)
	act("pilot", 200)
	act("rollback", 200)
	if check(id, 2) != next || !read().Live.CanRestore {
		t.Fatal("lost previous stable release")
	}
	svc := configdraft.Service{Prices: pricing.Service{Registry: reg}}
	for hash, model := range map[string]string{old: "mock", next: "next"} {
		snap, err := svc.Load(hash)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := snap.Internal()
		if err != nil || doc.Workflow.Steps[0].Primary.Route.Model != model {
			t.Fatal(model, err)
		}
	}
	act("rollback", 200)
	if check(id, 1) != old || check(uid, 1) != old {
		t.Fatal("rollback")
	}
}
