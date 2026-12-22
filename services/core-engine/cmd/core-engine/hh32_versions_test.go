package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/updater"
)

func TestHH32Versions(t *testing.T) {
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_INSTALLER_PATH", filepath.Join(dir, "missing.exe"))
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "versions_root", "Test#2026!")
	member, _ := seedSiteMember(t, app, "versions_staff", "Staff#2026!", "Member")
	get := func(path, token string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	report := func() versionReport {
		var v versionReport
		if err := json.Unmarshal(get(adminaccess.VersionStatus, root, 200), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	get(adminaccess.VersionStatus, member, 403)
	body := []byte("MZ-isolated-HH32-fixture")
	hash := fmt.Sprintf("%x", sha256.Sum256(body))
	const version = "7.2.3"
	input := siteadmin.UploadReleaseInput{Version: version, OriginalFileName: "setup-7.2.2-x64.exe", ReleaseNotes: "隔离版变更"}
	if _, err = app.SiteAdmin.SaveUploadedRelease(input, bytes.NewReader(body)); err == nil {
		t.Fatal("wrong version accepted")
	}
	input.OriginalFileName = "setup-7.2.3-x64.exe"
	pkg, err := app.SiteAdmin.SaveUploadedRelease(input, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = app.SiteAdmin.SaveUploadedRelease(input, strings.NewReader("MZ-different")); err == nil {
		t.Fatal("replaced same-version installer")
	}
	v := report()
	if len(v.Issues) != 0 || v.Server != buildVersion || v.Client != version || v.Website != version || v.Update != version || v.Config != 0 || v.Bytes != int64(len(body)) || v.SHA256 != hash || v.Notes != input.ReleaseNotes {
		t.Fatal(v)
	}
	const public = "/api/v1/site/public-info"
	var info struct{ Site siteadmin.PublicSiteInfo }
	if json.Unmarshal(get(public, "", 200), &info) != nil || info.Site.LatestRelease == nil {
		t.Fatal("website")
	}
	rel := info.Site.LatestRelease
	if rel.ReleaseNotes != input.ReleaseNotes || rel.SHA256 != hash || rel.SizeBytes != v.Bytes || !bytes.Equal(get(rel.DownloadEndpoint, member, 200), body) {
		t.Fatal(rel)
	}
	get(strings.Replace(rel.DownloadEndpoint, version, "7.2.2", 1), member, 409)
	get(strings.Replace(rel.DownloadEndpoint, hash, strings.Repeat("0", 64), 1), member, 409)
	for _, current := range []string{"7.2.2", version, "7.2.4"} {
		mgr, err := updater.NewManager(updater.ManagerOptions{DataDir: t.TempDir(), CurrentVersion: current, Mode: "local"})
		if err != nil {
			t.Fatal(err)
		}
		status, err := mgr.Check(context.Background(), updater.CheckRequest{ServerURL: srv.URL})
		if err != nil || status.HasUpdate != (current == "7.2.2") || status.Release == nil || status.Release.SHA256 != hash || status.Release.FileSizeBytes != v.Bytes || !status.Release.Authoritative {
			t.Fatal(current, status, err)
		}
		if _, err = mgr.StartDownload(context.Background(), updater.DownloadRequest{Version: "7.2.1"}); err == nil {
			t.Fatal("unbound version")
		}
	}
	path := filepath.Join(app.SiteAdmin.ManagedReleasesDir(), pkg.ManagedFileName)
	for _, bad := range [][]byte{append([]byte("NZ"), body[2:]...), body[:6]} {
		if err = os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		got := report()
		if len(got.Issues) == 0 {
			t.Fatal("corrupt file not diagnosed")
		}
		get("/api/v1/site/updates/check?currentVersion=7.2.2", "", 409)
		get(rel.DownloadEndpoint, member, 409)
		if bytes.Contains(get(public, "", 200), []byte(version)) {
			t.Fatal("corrupt release advertised")
		}
	}
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if err = app.applications.SwapRelease("cut", 0, []string{"missing-snapshot"}); err != nil {
		t.Fatal(err)
	}
	if r := report(); r.Config != 1 || r.Client != version || !strings.Contains(strings.Join(r.Issues, " "), "配置快照") {
		t.Fatal(r)
	}
}
