package main

import (
	"bytes"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMode18RouteAndRelease(t *testing.T) {
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	dir := t.TempDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir()}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	admin, uid := bootstrapAdminHelper(t, app, srv.URL, "mode04_admin", "Test#2026!")
	staff, staffID := seedSiteMember(t, app, "mode04_staff", "Test#2026!", "委派")
	member, _ := seedSiteMember(t, app, "mode04_other", "Test#2026!", "其他用户")
	type object = map[string]any
	const path = "/api/v1/webmaster/config-release"
	const feature = "cut.agent"
	const key = "mode18-demo"
	const remove = "/admin/legacy-routes/delete"
	call := func(who, method, p string, body object, want int) object {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&b).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		if !strings.HasPrefix(p, "/api/v1/") {
			p = "/api/v1/cut" + p
		}
		r := httptest.NewRequest(method, p, &b)
		r.Header.Set("X-Admin-Reason", "configuration")
		r.Header.Set("Authorization", "Bearer "+who)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d %.180s", method, p, w.Code, want, w.Body.String())
		}
		if want == 204 {
			return nil
		}
		var v object
		if json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(p, "invalid response")
		}
		return v
	}
	get := func(p string) object { t.Helper(); return call(admin, "GET", p, nil, 200) }
	put := func(p string, b object) object { t.Helper(); return call(admin, "PUT", p, b, 200) }
	state := func() object { t.Helper(); return get(path + "?featureId=" + feature) }
	old := object{"id": "mode18-legacy", "kind": "chat", "name": "old", "model": "old", "capability": "agent", "unit": "次", "baseUrl": "https://old.invalid/v1", "apiKey": "fixture-legacy", "price": 1}
	put("/admin/routes", old)
	del := object{"routeId": old["id"]}
	call(member, "POST", remove, del, 403)
	put(adminaccess.Roles, object{"userId": staffID, "role": "ai", "reason": "reassignment"})
	call(staff, "GET", "/admin/routes", nil, 200)
	call(staff, "POST", remove, del, 403)
	call(admin, "POST", remove, object{"routeId": old["id"], "channelId": "blocked"}, 400)
	if call(admin, "POST", remove, del, 200)["archived"] != true {
		t.Fatal("no archive")
	}
	call(admin, "POST", remove, del, 404)
	call(admin, "PUT", "/admin/routes", old, 400)
	st, err := cutgw.NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range st.Routes() {
		if r.ID == old["id"] {
			t.Fatal("restored on restart")
		}
	}
	if _, err := st.Upsert(cutgw.Route{ID: "mode18-legacy", Kind: cutgw.KindChat, Capability: "agent", BaseURL: "https://old.invalid/v1", Model: "old", Price: 1, Unit: cutgw.UnitCall}); err == nil || !strings.Contains(err.Error(), "归档") {
		t.Fatal(err)
	}
	put("/admin/channels", object{"id": "mode18", "name": "fixture", "directory": "manual", "baseUrl": "https://mock.invalid/v1", "credential": "fixture-secret", "models": []object{{"id": "mock", "kind": "text", "protocol": "chat", "capability": "title", "basePrice": 1, "multiplier": 1}}})
	spec := object{"featureId": feature, "channelId": "mode18", "modelId": "mock"}
	first := put("/admin/model-binding", spec)["target"].(object)
	call(admin, "POST", remove, object{"routeId": first["routeId"]}, 200)
	target := put("/admin/model-binding", spec)["target"].(object)
	if target["routeId"] == first["routeId"] || target["accountId"] != "channel:mode18" {
		t.Fatal("identifier reused or lost channel")
	}
	del = object{"routeId": target["routeId"]}
	skill := object{"featureId": feature, "id": key, "name": "对话", "prompt": "test", "enabled": true, "selected": true, "pricing": object{"unit": "call", "points": 7, "basis": "input", "rounding": "ceil"}}
	save := func() {
		t.Helper()
		put("/admin/edit-skills?draft=1", object{"rev": get("/admin/edit-skills")["rev"], "skill": skill})
	}
	save()
	flow := put("/admin/workflows", object{"featureId": feature, "planId": key, "steps": []object{{"id": "reply", "featureId": feature, "primary": target, "onFailure": "stop"}}})
	call(admin, "POST", remove, del, 409)
	plans := []object{{"FeatureID": feature, "PlanID": key}}
	act := func(action, who string, want int) {
		t.Helper()
		v := state()
		body := object{"Action": action, "FeatureID": feature, "Tester": who, "Revision": v["Live"].(object)["Revision"], "Seq": v["Seq"]}
		if action == "preview" {
			body["Plans"] = plans
			body["RequireReceipt"] = true
		}
		call(admin, "POST", path, body, want)
	}
	if state()["DraftChanged"] != true {
		t.Fatal("draft diff")
	}
	act("preview", uid, 200)
	if state()["PreviewStale"] != false {
		t.Fatal("stale too early")
	}
	skill["pricing"].(object)["points"] = 8
	save()
	if state()["PreviewStale"] != true {
		t.Fatal("stale pricing")
	}
	act("pilot", uid, 400)
	act("preview", uid, 200)
	act("pilot", "wrong-account", 409)
	act("pilot", uid, 200)
	version, features := cut.ClientProfile()
	query := "/client-config?appId=cut&schema=1&version=" + version + "&feature=" + strings.Join(features, "&feature=")
	const receipt = "/client-config/receipt"
	send := func(who string, config object, failure string, want int) {
		t.Helper()
		call(who, "POST", receipt, object{"device": strings.Repeat("a", 32), "client": version, "version": config["version"], "revision": config["revision"], "failure": failure}, want)
	}
	accept := func() {
		t.Helper()
		cfg := get(query)
		send(admin, cfg, "", 204)
		if state()["PilotReceipt"] != true {
			t.Fatal("missing exact receipt")
		}
		act("pass", uid, 200)
		act("full", uid, 200)
	}
	cfg := get(query)
	if state()["PilotChecked"] != true || state()["PilotReceipt"] != false {
		t.Fatal("GET is not application")
	}
	send(member, call(member, "GET", query, nil, 200), "", 204)
	if len(state()["PilotDevices"].([]any)) != 0 {
		t.Fatal("wrong tester")
	}
	send(admin, object{"revision": 0, "version": cfg["version"]}, "", 409)
	send(admin, cfg, "cache", 204)
	if state()["PilotReceipt"] != false {
		t.Fatal("failed device counted")
	}
	act("pass", uid, 400)
	accept()
	if state()["DraftChanged"] != false {
		t.Fatal("published diff")
	}
	act("preview", uid, 200)
	if state()["NoChanges"] != true {
		t.Fatal("unchanged")
	}
	act("pilot", uid, 400)
	put("/admin/workflows", object{"featureId": feature, "planId": key, "revision": flow["revision"], "unbind": true, "steps": []object{}})
	call(admin, "POST", remove, del, 409)
	plans = []object{}
	act("preview", uid, 200)
	act("pilot", uid, 200)
	accept()
	call(admin, "POST", remove, del, 409)
	act("rollback", uid, 200)
	if len(get(query)["plans"].([]any)) != 1 {
		t.Fatal("rollback lost")
	}
}
