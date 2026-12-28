package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
)

func TestHH15FeatureEditor(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	web := resolveCanonicalWebDir()
	dir := t.TempDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: legacyAdminDir(t, web), PublicURL: "https://test.invalid"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "feature_root", "Test#2026!")
	staff, id := seedSiteMember(t, app, "draft_staff", "Staff#2026!", "Staff")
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
	const path = adminaccess.Features
	const pub = publicFeatures + "?appId=cut"
	original := call("", "GET", pub, "", 200)
	body := `{"appId":"cut","featureId":"cut.export","name":"新导出","sort":1,"hidden":true,"revision":0}`
	call(staff, "PUT", path, body, 403)
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"ai","reason":"reassignment"}`, id), 200)
	for _, invalid := range []string{strings.Replace(body, "新导出", " ", 1), strings.Replace(body, "cut.export", "bad", 1), strings.Replace(body, "true", "null", 1), strings.Replace(body, "1,", "-1,", 1), strings.Replace(body, "}", `,"published":true}`, 1), body + body} {
		call(staff, "PUT", path, invalid, 400)
	}
	call(staff, "PUT", path, body, 200)
	call(staff, "PUT", path, body, 409)
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	list, err := reg.Drafts(catalog.FeatureQuery{AppID: "cut"})
	if err != nil || len(list) == 0 || list[0].Name != "新导出" || !list[0].Hidden || list[0].Revision != 1 {
		t.Fatal("draft not persisted", err)
	}
	if _, err = app.CutGateway.Store().Upsert(cutgw.Route{ID: "fixture.tts", Name: "测试配音", Model: "fixture", Kind: cutgw.KindSpeech, Capability: "tts", BaseURL: "https://test.invalid", Price: 3, Unit: cutgw.UnitKChars}); err != nil {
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
	const workflows = "/api/v1/cut/admin/workflows"
	const steps = `{"featureId":"cut.tts","planId":"fixture.voice","steps":[{"id":"voice","featureId":"cut.tts","skillId":"fixture.voice","primary":{"routeId":"fixture.tts","accountId":"route:fixture.tts","model":"fixture","supplierId":"https://test.invalid"},"onFailure":"stop"}]}`
	call(staff, "PUT", workflows, steps, 200)
	if reply := call(staff, "GET", workflows+"?featureId=cut.tts", "", 200); !strings.Contains(reply, `"planId":"fixture.voice"`) || !strings.Contains(reply, `"locked":true`) {
		t.Fatal(reply)
	}
	if _, _, err := app.CutGateway.ResolveWorkflowStep("cut.tts", "fixture.voice", "voice", ""); err == nil {
		t.Fatal("locked execution allowed")
	}
	const health = "/api/v1/cut/admin/route-health"
	if reply := call(staff, "GET", health, "", 200); !strings.Contains(reply, `"directory":"仅本地校验，未开放在线探测"`) || !strings.Contains(reply, `"supported":false`) || !strings.Contains(reply, `"trial":"未试运行"`) {
		t.Fatal(reply)
	}
	call(staff, "POST", health, `{"routeId":"fixture.tts"}`, 400)
	if os.Getenv("HH15_BROWSER") == "1" {
		// The check now also reports a missing key, so the browser needs a complete route to see it pass.
		if _, err := app.CutGateway.Store().Upsert(cutgw.Route{ID: "fixture.tts", Name: "测试配音", Model: "fixture", Kind: cutgw.KindSpeech, Capability: "tts", BaseURL: "https://test.invalid", Price: 3, Unit: cutgw.UnitKChars, APIKey: "fixture-only", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh15_editor.py", srv.URL)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	if call("", "GET", pub, "", 200) != original {
		t.Fatal("draft leaked into public catalog")
	}
}
