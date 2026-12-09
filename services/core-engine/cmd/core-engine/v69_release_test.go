package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/updater"
)

func TestV69_FirstMonthFreeNoPoints_EnsureRelease_AndUpdaterGitHubFallback(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")

	dataDir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:                   "local",
		DataDir:                dataDir,
		WebDir:                 resolveCanonicalWebDir(),
		FirstMonthFreeNoPoints: true,
	})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	defer app.Shutdown()

	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// 1. Public entitlement matrix should report all features as free_forever during first-month free launch.
	pubResp, err := http.Get(srv.URL + "/api/v1/entitlement/public-matrix")
	if err != nil {
		t.Fatalf("GET public-matrix: %v", err)
	}
	defer pubResp.Body.Close()
	if pubResp.StatusCode != http.StatusOK {
		t.Fatalf("public-matrix status=%d", pubResp.StatusCode)
	}
	var pubBody struct {
		Summary struct {
			TotalFeatures int `json:"totalFeatures"`
			FreeCount     int `json:"freeCount"`
			PaidCount     int `json:"paidCount"`
			TrialCount    int `json:"trialCount"`
		} `json:"summary"`
	}
	if err := json.NewDecoder(pubResp.Body).Decode(&pubBody); err != nil {
		t.Fatalf("decode public-matrix: %v", err)
	}
	if pubBody.Summary.TotalFeatures == 0 || pubBody.Summary.FreeCount != pubBody.Summary.TotalFeatures || pubBody.Summary.PaidCount != 0 || pubBody.Summary.TrialCount != 0 {
		t.Fatalf("expected 100%% free features in FirstMonthFreeNoPoints mode, got %+v", pubBody.Summary)
	}

	// 2. License status should report first_month_free activated=true without consuming trial uses.
	licResp, err := http.Get(srv.URL + "/api/v1/license/status")
	if err != nil {
		t.Fatalf("GET license/status: %v", err)
	}
	defer licResp.Body.Close()
	var licBody map[string]any
	if err := json.NewDecoder(licResp.Body).Decode(&licBody); err != nil {
		t.Fatalf("decode license/status: %v", err)
	}
	if licBody["activated"] != true || licBody["accessLabel"] != "首月全功能免费畅享中" {
		t.Fatalf("expected activated first-month-free license status, got %+v", licBody)
	}

	// 3. siteadmin.EnsureMinimumRelease should auto-advance stale 6.0.0 release to buildVersion (6.9.0) and auto-hash managed local installer.
	saDir := t.TempDir()
	saSvc, err := siteadmin.NewService(siteadmin.Config{DataDir: saDir})
	if err != nil {
		t.Fatalf("siteadmin.NewService: %v", err)
	}
	managedExe := filepath.Join(saSvc.ManagedReleasesDir(), buildVersion+"-HuahuaToolbox-Setup-x64.exe")
	if err := os.MkdirAll(filepath.Dir(managedExe), 0o755); err != nil {
		t.Fatalf("MkdirAll managed releases: %v", err)
	}
	if err := os.WriteFile(managedExe, []byte("MZ-mock-huahua-v690-installer"), 0o644); err != nil {
		t.Fatalf("WriteFile managedExe: %v", err)
	}
	saSvc.EnsureMinimumRelease(buildVersion, "", "https://example.invalid/HuahuaToolbox-Setup-x64.exe", "", 0, "")
	pubInfo := saSvc.GetPublicSiteInfo("stable")
	if pubInfo.LatestRelease == nil || pubInfo.LatestRelease.Version != buildVersion || pubInfo.LatestRelease.SHA256 == "" || pubInfo.LatestRelease.SizeBytes <= 0 {
		t.Fatalf("expected site latestRelease.version=%s with auto-computed SHA256 & SizeBytes, got %+v", buildVersion, pubInfo.LatestRelease)
	}

	// 4. Updater dual-source check: when official server returns stale 6.2.0, GitHub Release fallback supplies 6.9.0.
	staleOfficial := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"hasUpdate":false,"latestVersion":"6.2.0","channel":"stable"}`))
	}))
	defer staleOfficial.Close()

	mockGitHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name": "v6.9.0",
			"name": "花花工具箱 v6.9.0",
			"body": "首月全功能免费开放 · SHA256: 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"published_at": "2026-12-09T12:00:00Z",
			"assets": [{
				"name": "HuahuaToolbox-Setup-x64.exe",
				"size": 17200000,
				"browser_download_url": "https://example.invalid/HuahuaToolbox-Setup-x64.exe"
			}]
		}`))
	}))
	defer mockGitHub.Close()
	t.Setenv("HUAHUA_GITHUB_RELEASE_API_URL", mockGitHub.URL)

	mgr, err := updater.NewManager(updater.ManagerOptions{
		DataDir:              t.TempDir(),
		CurrentVersion:       "6.8.0",
		DefaultServerURL:     staleOfficial.URL,
		EnableGitHubFallback: true,
	})
	if err != nil {
		t.Fatalf("updater.NewManager: %v", err)
	}
	res, err := mgr.Check(context.Background(), updater.CheckRequest{Channel: "stable"})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !res.HasUpdate || res.Release == nil || res.Release.Version != "6.9.0" || res.Release.SHA256 == "" {
		b, _ := json.Marshal(res)
		t.Fatalf("expected GitHub fallback to resolve 6.9.0 update, got %s", bytes.TrimSpace(b))
	}
}
