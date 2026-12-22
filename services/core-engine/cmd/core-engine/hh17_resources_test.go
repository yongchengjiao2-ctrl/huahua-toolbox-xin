package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

func TestHH17Resources(t *testing.T) {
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
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "resource_root", "Test#2026!")
	staff, id := seedSiteMember(t, app, "resource_staff", "Staff#2026!", "Staff")
	call := func(token, method, path, body string, status int, ack ...string) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("X-Admin-Reason", "publishing")
		r.Header.Set("Content-Type", "application/json")
		if len(ack) > 0 {
			r.Header.Set("X-Media-Impact", ack[0])
		}
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const path = adminaccess.Resources
	const site = "/api/v1/portal/admin/site-config"
	const channels = "/api/v1/media/channels"
	call(staff, "GET", path, "", 403)
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"content","reason":"reassignment"}`, id), 200)
	var data struct {
		Items []resource `json:"items"`
	}
	read := func(q string) []resource {
		raw := call(staff, "GET", path+q, "", 200)
		if strings.Contains(raw, "://") || strings.Contains(raw, "do-not-log") {
			t.Fatal("raw source exposed")
		}
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			t.Fatal(err)
		}
		return data.Items
	}
	seen := map[string]bool{}
	for _, v := range read("") {
		if seen[v.ID] || len(v.Refs) == 0 || v.Impact == "" {
			t.Fatal(v.ID)
		}
		seen[v.ID] = true
		if (v.Mode == "local" || v.Mode == "lx") && (v.Billing != "free" || !strings.Contains(v.Impact, "不转云端")) {
			t.Fatal(v.ID)
		}
	}
	for _, key := range []string{"music.lx.flower", "music.lx.grass", "sfx.local", "music.local", "media.project", "media.drafts", "media.skills", "gateway.cut.sfx.video"} {
		if !seen[key] {
			t.Fatal(key)
		}
	}
	if len(read("?appId=cut&featureId=cut.copywrite")) != 6 || len(read("?featureId=cut.music.lx")) < 3 {
		t.Fatal("reverse lookup")
	}
	call(root, "GET", path+"?resourceId=unknown", "", 404)
	call(staff, "PUT", site, `{"musicSources":"flower"}`, 403)
	original := call("", "GET", channels, "", 200)
	if os.Getenv("HH17_BROWSER") == "1" {
		cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh17_resources.py", srv.URL)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	body := `{"musicSources":"lx,flower"}`
	var check struct {
		Impact         []resource
		ImpactRevision string
	}
	preview := call(root, "PUT", site, body, 409)
	if json.Unmarshal([]byte(preview), &check) != nil || len(check.Impact) != 1 || check.Impact[0].ID != "music.lx.grass" || check.ImpactRevision == "" {
		t.Fatal(preview)
	}
	call(root, "PUT", site, `{"musicSources":"flower"}`, 409, check.ImpactRevision)
	if call("", "GET", channels, "", 200) != original {
		t.Fatal("changed before confirmation")
	}
	call(root, "PUT", site, body, 200, check.ImpactRevision)
	if !strings.Contains(call("", "GET", channels, "", 200), "lx,flower") {
		t.Fatal("missing sources")
	}
	film, _ := json.Marshal(map[string]string{"filmSources": `[{"Name":"Test","Url":"https://example.invalid/vod?private=do-not-log","Kind":"cms"}]`})
	preview = call(root, "PUT", site, string(film), 409)
	if json.Unmarshal([]byte(preview), &check) != nil || len(check.Impact) == 0 || check.Impact[0].Refs[0].FeatureID != "entertainment-suite" {
		t.Fatal(preview)
	}
	call(root, "PUT", site, string(film), 200, check.ImpactRevision)
	films := read("?featureId=entertainment-suite")
	if len(films) != 1 {
		t.Fatal("film links")
	}
	ref := strings.TrimPrefix(films[0].ID, "film.")
	// Invalid action checks proxy lookup without making an upstream request.
	call("", "GET", "/api/v1/media/film?ref="+ref, "", 400)
	const legacy = "/api/v1/portal/admin/media"
	call(root, "PUT", legacy, `{"music":"/* @name lx do-not-log */","films":["https://legacy.invalid/vod"]}`, 200)
	if len(read("?resourceId=music.team")) != 1 || len(read("?featureId=entertainment-suite")) != 2 {
		t.Fatal("legacy references")
	}
	preview = call(root, "PUT", legacy, `{"music":"","films":[]}`, 409)
	if strings.Contains(preview, "do-not-log") || json.Unmarshal([]byte(preview), &check) != nil || len(check.Impact) != 2 {
		t.Fatal("legacy impact")
	}
	if !strings.Contains(call(staff, "GET", "/api/v1/media/music", "", 200), "@name lx") {
		t.Fatal("legacy music unavailable")
	}
	call(root, "PUT", legacy, `{"music":"","films":[]}`, 200, check.ImpactRevision)
	for _, endpoint := range []string{channels, "/api/v1/media/catalog"} {
		if !strings.Contains(call("", "GET", endpoint, "", 200), ref) {
			t.Fatal(endpoint)
		}
	}
}
