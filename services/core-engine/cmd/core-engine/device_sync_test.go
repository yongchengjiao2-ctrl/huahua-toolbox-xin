package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cut"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestR17DevicePresence(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	web := resolveCanonicalWebDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "sync_root", "Test#2026!")
	user, id := seedSiteMember(t, app, "sync_user", "Test#2026!", "隔离账号")
	call := func(token, method, path, body string, status int) *httptest.ResponseRecorder {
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
			t.Fatalf("%s expected %d got %d", path, status, w.Code)
		}
		return w
	}
	const base = "/api/v1/cut/client-config"
	call("", "GET", base+"/watch?revision=1", "", 401)
	call(user, "GET", base+"/watch?revision=9", "", 200)
	call(user, "GET", base+"/watch?revision=-1", "", 400)
	version, features := cut.ClientProfile()
	w := call(user, "GET", base+"?appId=cut&schema=1&version="+version+"&feature="+strings.Join(features, "&feature="), "", 200)
	var release catalog.ClientRelease
	if err := json.Unmarshal(w.Body.Bytes(), &release); err != nil || w.Header().Get("X-HH-Config-Sync") != "1" {
		t.Fatal("missing capabilities")
	}
	const path = adminaccess.SyncDevices
	call(user, "GET", path, "", 403)
	d := deviceReceipt{Device: strings.Repeat("1", 32), Version: release.Version, Revision: release.Revision, Client: version}
	send := func(status int) { b, _ := json.Marshal(d); call(user, "POST", base+"/receipt", string(b), status) }
	d.Revision++
	send(409)
	d.Revision--
	send(204)
	d.Failure = "raw text not allowed"
	send(400)
	d.Failure = "invalid"
	send(204)
	read := func(token string) deviceStatus {
		raw := call(token, "GET", path, "", 200).Body.Bytes()
		var result struct{ Items []deviceStatus }
		if json.Unmarshal(raw, &result) != nil || len(result.Items) != 1 || strings.Contains(string(raw), id) || strings.Contains(string(raw), user) {
			t.Fatal("invalid or sensitive device data")
		}
		return result.Items[0]
	}
	row := read(root)
	if !row.Online || row.Version != release.Version || row.Failure != "invalid" {
		t.Fatal("ack status")
	}
	d.Failure = ""
	send(204)
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"ai","reason":"reassignment"}`, id), 200)
	row = read(user)
	if row.Failure != "" || row.LastFailure != "invalid" {
		t.Fatal("lost history")
	}
	call(user, "POST", path, "{}", 403)
	// Connect the desktop's real event handler and cloud client. Publishing an
	// authoritative empty release is enough to exercise the withdrawal path.
	e, err := openCutEngine(t.TempDir(), version, true)
	if err != nil {
		t.Fatal(err)
	}
	e.AI.CloudURL, e.AI.CloudTok = srv.URL, root
	desktop := httptest.NewServer(cut.NewServer(e, "local-test", "").Handler())
	defer desktop.Close()
	request, _ := http.NewRequest("GET", desktop.URL+"/api/cut/events", nil)
	request.Header.Set("Authorization", "Bearer local-test")
	response, err := (&http.Client{Timeout: 8 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	waitFor := func(revision int64) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			raw := call(root, "GET", path, "", 200).Body.Bytes()
			var result struct{ Items []deviceStatus }
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			for _, item := range result.Items {
				if item.Device != d.Device && item.Version != "" && item.Revision == revision && item.Target == revision && item.Failure == "" && item.Online {
					return
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no desktop receipt for revision %d", revision)
	}
	waitFor(0)
	start := time.Now()
	if err := app.applications.SwapRelease("cut", 0, []string{}); err != nil {
		t.Fatal(err)
	}
	waitFor(1)
	t.Log("release to desktop receipt", time.Since(start))
	if cat := e.AI.Catalog(false); cat.Release == nil || cat.Release.Revision != 1 || !cat.BillingLocked || len(cat.Release.Plans) != 0 {
		t.Fatal("withdrawal not applied")
	}
	response.Body.Close()
	var p = syncPresence{devices: map[string]deviceStatus{}}
	p.record("a", d, time.Now().Add(-time.Minute))
	p.record("b", d, time.Now().Add(-48*time.Hour))
	if got := p.list(time.Now()); len(got) != 1 || got[0].Online {
		t.Fatal("stale presence")
	}
}

func TestR17AppIdentity(t *testing.T) {
	dir := t.TempDir()
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	apps, err := reg.List("cut", false)
	if err != nil || len(apps) != 1 {
		t.Fatal("missing cut app")
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "applications.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO applications(id,name,entry,frontend,versions,owner,status,revision) VALUES(?,?,?,?,?,?,?,?)", "fixture-software", apps[0].Name, "fixture-entry", "fixture", "1", "fixture", "development", 1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"cut", "fixture-software"} {
		items, err := reg.List(id, false)
		if err != nil || len(items) != 1 || items[0].ID != id || items[0].Name != apps[0].Name {
			t.Fatal("application id collision")
		}
		features := catalog.Features(catalog.FeatureQuery{AppID: id, FeatureID: "cut.agent"}, false)
		if (len(features) == 1) != (id == "cut") {
			t.Fatal("feature id collision")
		}
	}
}
