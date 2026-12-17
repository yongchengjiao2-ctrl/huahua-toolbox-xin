package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
)

func TestHH14FeatureRoutes(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "features_root", "Root#2026!")
	member, id := seedSiteMember(t, app, "features_staff", "Staff#2026!", "Staff")
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("X-Admin-Reason", "configuration")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const pub = publicFeatures + "?appId=cut"
	const admin = adminaccess.Features + "?appId=cut"
	call("", "GET", publicFeatures, "", 400)
	call("", "GET", publicFeatures+"?appId=canvas", "", 404)
	call("", "GET", pub+"&entryId=unknown", "", 404)
	call("", "PUT", pub, "{}", 405)
	call(member, "GET", admin, "", 403)
	for _, role := range []string{"ai", "release"} {
		call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"reassignment"}`, id, role), 200)
		raw := call(member, "GET", admin+"&entryId=right.tts", "", 200)
		if !strings.Contains(raw, "Inspector.tsx") || !strings.Contains(raw, "cut.tts") {
			t.Fatal(raw)
		}
	}
	raw := call("", "GET", pub, "", 200)
	if strings.Contains(raw, `"source":`) || strings.Contains(raw, "apps/") {
		t.Fatal("source exposed")
	}
	for entry, feature := range map[string]string{
		"right.rough": "cut.copywrite", "right.chat": "cut.agent", "left.ai.vision": "cut.vision", "left.text.asr": "cut.asr", "left.ai.translate": "cut.translate", "right.tts": "cut.tts", "left.ai.tts": "cut.tts", "left.music.local": "cut.music.local", "left.music.lx": "cut.music.lx", "left.sfx.text": "cut.sfx.text", "timeline.scenes": "cut.scenes", "top.export": "cut.export", "top.account": "cut.account"} {
		var got struct {
			Items []catalog.Feature `json:"items"`
		}
		raw = call("", "GET", pub+"&entryId="+entry+"&featureId="+feature, "", 200)
		if json.Unmarshal([]byte(raw), &got) != nil || len(got.Items) != 1 || got.Items[0].ID != feature || len(got.Items[0].Entries) != 1 || got.Items[0].Entries[0].ID != entry {
			t.Fatal(raw)
		}
	}
	call("", "GET", pub+"&area=right&featureId=cut.export", "", 404)
	raw = call("", "GET", pub+"&capability=sfx&mode=video", "", 200)
	if !strings.Contains(raw, "cut.sfx.video") || strings.Contains(raw, "cut.sfx.text") {
		t.Fatal(raw)
	}
	call(member, "PUT", adminaccess.Applications, `{"appId":"cut","revision":1,"owner":"fixture","versions":"0.1.0","status":"inactive"}`, 200)
	call("", "GET", pub, "", 404)
	call(member, "GET", admin, "", 200)
}
