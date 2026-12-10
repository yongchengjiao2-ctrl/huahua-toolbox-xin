package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/siteadmin"
)

func waitUntilTerminalState(t *testing.T, mgr *Manager, timeout time.Duration) UpdateStatus {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st := mgr.GetStatus()
		if st.State != StateDownloading && st.State != StateVerifying && st.State != StateChecking {
			return st
		}
		time.Sleep(25 * time.Millisecond)
	}
	st := mgr.GetStatus()
	t.Fatalf("timed out waiting for terminal state; last state=%+v", st)
	return st
}

func makeFakePE(tag string, repeat int) ([]byte, string) {
	body := append([]byte{'M', 'Z', 0x90, 0x00}, bytes.Repeat([]byte(tag), repeat)...)
	sum := sha256.Sum256(body)
	return body, hex.EncodeToString(sum[:])
}

// =============================================================================
// Test 1: Unconfigured Honesty & Persistent Config Reload
// =============================================================================

func TestUnconfiguredStateAndConfigPersistence(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	dir := t.TempDir()

	mgr, err := NewManager(ManagerOptions{
		DataDir:        dir,
		CurrentVersion: "6.0.0",
		Mode:           "local",
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Never lie and claim up_to_date when no update server is configured!
	st, err := mgr.Check(context.Background(), CheckRequest{})
	if err != nil {
		t.Fatalf("Check unconfigured returned unexpected error: %v", err)
	}
	if st.State != StateUnconfigured || st.HasUpdate {
		t.Fatalf("expected state=%q hasUpdate=false, got state=%q hasUpdate=%v", StateUnconfigured, st.State, st.HasUpdate)
	}
	if st.ErrorMessage == "" {
		t.Fatalf("expected clear Chinese guidance in errorMessage for unconfigured state")
	}

	// Save config and verify URL trailing-slash normalization + disk persistence across restart
	srvURL := "https://updates.huahua.example///"
	ch := ChannelBeta
	autoChk := false
	ignored := "6.0.1-beta.1"
	saved, err := mgr.UpdateConfig(ConfigUpdateRequest{
		ServerURL:          &srvURL,
		Channel:            &ch,
		AutoCheckOnStartup: &autoChk,
		IgnoredVersion:     &ignored,
	})
	if err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if saved.ServerURL != "https://updates.huahua.example" || saved.Channel != ChannelBeta || saved.AutoCheckOnStartup || saved.IgnoredVersion != ignored {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	mgr2, err := NewManager(ManagerOptions{
		DataDir:        dir,
		CurrentVersion: "6.0.0",
		Mode:           "local",
	})
	if err != nil {
		t.Fatalf("NewManager reload: %v", err)
	}
	reloaded := mgr2.GetConfig()
	if reloaded != saved {
		t.Fatalf("reloaded config mismatch: got %+v want %+v", reloaded, saved)
	}
}

// =============================================================================
// Test 2: Full End-to-End Integration with SiteAdmin Release Upload -> Check -> Download -> Verify
// =============================================================================

func TestEndToEndSiteAdminUploadCheckStreamingDownloadAndVerify(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	serverDir := t.TempDir()
	clientDir := t.TempDir()

	authSvc, err := auth.NewService(serverDir, "server")
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}
	if _, err := authSvc.EnsureBootstrapAdmin("root", "Admin#2026!"); err != nil {
		t.Fatalf("EnsureBootstrapAdmin: %v", err)
	}
	_, adminTok, err := authSvc.Login("root", "Admin#2026!")
	if err != nil {
		t.Fatalf("admin login: %v", err)
	}
	_, memberTok, err := authSvc.Register("creator01", "Creator#2026!", "Creator 01")
	if err != nil {
		t.Fatalf("member register: %v", err)
	}

	saSvc, err := siteadmin.NewService(siteadmin.Config{DataDir: serverDir})
	if err != nil {
		t.Fatalf("siteadmin.NewService: %v", err)
	}
	saMux := http.NewServeMux()
	saSvc.RegisterRoutes(saMux, siteadmin.RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			u, aErr := authSvc.AuthenticateRequest(r)
			if aErr != nil || u == nil {
				w.WriteHeader(http.StatusUnauthorized)
				return "", "", "", false
			}
			return u.ID, u.Username, string(u.Role), true
		},
		RequireAdmin: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			u, aErr := authSvc.AuthenticateRequest(r)
			if aErr != nil || u == nil || u.Role != auth.RoleAdmin {
				w.WriteHeader(http.StatusUnauthorized)
				return "", "", false
			}
			return u.ID, u.Username, true
		},
	})
	releaseServer := httptest.NewServer(saMux)
	defer releaseServer.Close()

	// Admin uploads real 6.2.0 PE installer with requireLoginToDownload=true
	installerBytes, installerSha := makeFakePE("HUAHUA-6.2.0-RELEASE-BLOCK-", 4096)
	var upBuf bytes.Buffer
	mw := multipart.NewWriter(&upBuf)
	fw, _ := mw.CreateFormFile("file", "HuahuaToolbox-Setup-6.2.0-x64.exe")
	_, _ = fw.Write(installerBytes)
	_ = mw.WriteField("version", "6.2.0")
	_ = mw.WriteField("channel", "stable")
	_ = mw.WriteField("releaseNotes", "新增一键无感自动更新")
	_ = mw.WriteField("requireLoginToDownload", "true")
	_ = mw.Close()

	upReq, _ := http.NewRequest(http.MethodPost, releaseServer.URL+"/api/v1/site-admin/releases/upload", &upBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("Authorization", "Bearer "+adminTok)
	upResp, err := http.DefaultClient.Do(upReq)
	if err != nil || upResp.StatusCode != http.StatusOK {
		t.Fatalf("admin upload failed: err=%v resp=%v", err, upResp)
	}
	_ = upResp.Body.Close()

	// Client updater on v6.0.0 checks releaseServer
	mgr, err := NewManager(ManagerOptions{
		DataDir:        clientDir,
		CurrentVersion: "6.0.0",
		Mode:           "local",
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	chkSt, err := mgr.Check(context.Background(), CheckRequest{ServerURL: releaseServer.URL})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if chkSt.State != StateAvailable || !chkSt.HasUpdate || chkSt.Release == nil || chkSt.Release.Version != "6.2.0" {
		t.Fatalf("expected available 6.2.0 release, got %+v", chkSt)
	}
	if chkSt.Release.SHA256 != installerSha || !chkSt.Release.RequireLoginToDownload {
		t.Fatalf("expected real sha256 & requireLoginToDownload=true, got %+v", chkSt.Release)
	}

	// Download WITHOUT auth token -> must fail with login-required error message
	if _, err := mgr.StartDownload(context.Background(), DownloadRequest{}); err != nil {
		t.Fatalf("StartDownload (no auth) returned immediate error: %v", err)
	}
	unauthSt := waitUntilTerminalState(t, mgr, 5*time.Second)
	if unauthSt.State != StateError || !strings.Contains(unauthSt.ErrorMessage, "登录") {
		t.Fatalf("expected login-required error without token, got %+v", unauthSt)
	}

	// Download WITH member Bearer token -> succeeds, verifies PE & SHA-256, reaches ready_to_install!
	if _, err := mgr.StartDownload(context.Background(), DownloadRequest{
		AuthHeader: "Bearer " + memberTok,
	}); err != nil {
		t.Fatalf("StartDownload (with auth) failed: %v", err)
	}
	readySt := waitUntilTerminalState(t, mgr, 5*time.Second)
	if readySt.State != StateReadyToInstall || readySt.VerifiedSHA256 != installerSha || readySt.Percent != 100 {
		t.Fatalf("expected ready_to_install with verified SHA-256, got %+v", readySt)
	}
	if readySt.LocalFilePath == "" {
		t.Fatalf("expected non-empty localFilePath")
	}
	diskBytes, err := os.ReadFile(readySt.LocalFilePath)
	if err != nil || !bytes.Equal(diskBytes, installerBytes) {
		t.Fatalf("downloaded file mismatch on disk: err=%v len=%d", err, len(diskBytes))
	}

	// MarkInstalling succeeds cleanly
	instSt, err := mgr.MarkInstalling()
	if err != nil || instSt.State != StateInstalling {
		t.Fatalf("MarkInstalling failed: err=%v st=%+v", err, instSt)
	}
}

// =============================================================================
// Test 3: Tampered SHA-256 Package MUST Be Rejected & .part File MUST Be Deleted!
// =============================================================================

func TestTamperedSHA256RejectedAndPartDeleted(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	dir := t.TempDir()

	tamperedBytes, _ := makeFakePE("TAMPERED-INSTALLER-DATA-", 512)
	_, expectedDifferentSha := makeFakePE("GENUINE-INSTALLER-DATA-", 512)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/site/updates/check":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":            true,
				"latestVersion": "6.3.0",
				"channel":       "stable",
				"fileName":      "HuahuaToolbox-Setup-x64.exe",
				"fileSizeBytes": len(tamperedBytes),
				"sha256":        expectedDifferentSha,
				"downloadMode":  "local_file",
				"downloadUrl":   "/download/setup.exe",
			})
		case "/download/setup.exe":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(tamperedBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr, err := NewManager(ManagerOptions{DataDir: dir, CurrentVersion: "6.0.0", Mode: "local"})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := mgr.Check(context.Background(), CheckRequest{ServerURL: srv.URL}); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if _, err := mgr.StartDownload(context.Background(), DownloadRequest{}); err != nil {
		t.Fatalf("StartDownload: %v", err)
	}

	endSt := waitUntilTerminalState(t, mgr, 5*time.Second)
	if endSt.State != StateError {
		t.Fatalf("SECURITY VIOLATION: tampered package expected state=error, got %+v", endSt)
	}
	if !strings.Contains(endSt.ErrorMessage, "SHA-256 校验失败") {
		t.Fatalf("expected SHA-256 failure message, got %q", endSt.ErrorMessage)
	}
	if endSt.LocalFilePath != "" || endSt.VerifiedSHA256 != "" {
		t.Fatalf("tampered download must clear localFilePath & verifiedSha256, got %+v", endSt)
	}

	// Ensure zero .part or .exe files remain in downloads directory!
	entries, err := os.ReadDir(filepath.Join(dir, "updater", "downloads"))
	if err != nil {
		t.Fatalf("ReadDir downloads: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("SECURITY VIOLATION: tampered .part/.exe file left behind on disk: %+v", entries)
	}
}

// =============================================================================
// Test 4: Streaming Progress Tracking & Cancellation + Non-PE Rejection + Legacy 404 Fallback
// =============================================================================

func TestDownloadProgressCancelNonPEAndLegacyFallback(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	dir := t.TempDir()

	// 1. Legacy server without /updates/check falls back to /api/v1/site/public-info
	nonPEPayload := []byte("<html>Not an executable</html>")
	var slowDownloadStarted atomic.Bool
	legacySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/site/updates/check":
			http.NotFound(w, r)
		case "/api/v1/site/public-info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"site": map[string]any{
					"latestRelease": map[string]any{
						"version":          "6.4.0",
						"channel":          "stable",
						"fileName":         "HuahuaToolbox-Setup-x64.exe",
						"downloadMode":     "local_file",
						"downloadEndpoint": "/dl/bad-html",
					},
				},
			})
		case "/dl/bad-html":
			_, _ = w.Write(nonPEPayload)
		case "/dl/slow.exe":
			slowDownloadStarted.Store(true)
			w.Header().Set("Content-Length", "1048576")
			fl, _ := w.(http.Flusher)
			_, _ = w.Write([]byte{'M', 'Z'})
			chunk := bytes.Repeat([]byte("A"), 32*1024)
			for i := 0; i < 30; i++ {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(40 * time.Millisecond):
					_, _ = w.Write(chunk)
					if fl != nil {
						fl.Flush()
					}
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer legacySrv.Close()

	mgr, err := NewManager(ManagerOptions{DataDir: dir, CurrentVersion: "6.0.0", Mode: "local"})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	st, err := mgr.Check(context.Background(), CheckRequest{ServerURL: legacySrv.URL})
	if err != nil || st.State != StateAvailable || st.Release == nil || st.Release.Version != "6.4.0" {
		t.Fatalf("legacy public-info fallback failed: err=%v st=%+v", err, st)
	}

	// Downloading HTML page masquerading as .exe MUST fail PE MZ check and delete .part
	if _, err := mgr.StartDownload(context.Background(), DownloadRequest{}); err != nil {
		t.Fatalf("StartDownload bad-html: %v", err)
	}
	nonPESt := waitUntilTerminalState(t, mgr, 5*time.Second)
	if nonPESt.State != StateError || !strings.Contains(nonPESt.ErrorMessage, "MZ") {
		t.Fatalf("expected MZ PE header error, got %+v", nonPESt)
	}

	// Start slow download, wait until progress updates, then cancel cleanly
	if _, err := mgr.StartDownload(context.Background(), DownloadRequest{
		DownloadURL: legacySrv.URL + "/dl/slow.exe",
		Version:     "6.4.0",
	}); err != nil {
		t.Fatalf("StartDownload slow: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var sawProgress bool
	for time.Now().Before(deadline) {
		cur := mgr.GetStatus()
		if slowDownloadStarted.Load() && cur.DownloadedBytes > 0 {
			sawProgress = true
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !sawProgress {
		t.Fatalf("expected live streaming progress updates during slow download")
	}
	canceledSt := mgr.CancelDownload()
	if canceledSt.State == StateDownloading {
		t.Fatalf("expected download state to leave downloading after cancel, got %+v", canceledSt)
	}
	time.Sleep(100 * time.Millisecond)
	entries, _ := os.ReadDir(filepath.Join(dir, "updater", "downloads"))
	if len(entries) != 0 {
		t.Fatalf("expected .part cleaned up after cancel, remaining: %+v", entries)
	}
}

// =============================================================================
// Test 5: Illegal URL Scheme Interception & Local Package PE Validation
// =============================================================================

func TestIllegalURLSchemesBlockedAndLocalPackageValidation(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	dir := t.TempDir()
	mgr, err := NewManager(ManagerOptions{
		DataDir:              dir,
		CurrentVersion:       "6.0.0",
		Mode:                 "local",
		MinLocalPackageBytes: 128,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	badURLs := []string{
		"file:///C:/Windows/System32/cmd.exe",
		"javascript:alert(1)",
		"ftp://example.com/setup.exe",
		"data:application/octet-stream;base64,TVo=",
	}
	for _, bad := range badURLs {
		if _, err := mgr.UpdateConfig(ConfigUpdateRequest{ServerURL: &bad}); err == nil {
			t.Fatalf("expected UpdateConfig to reject %q", bad)
		}
		if _, err := mgr.Check(context.Background(), CheckRequest{ServerURL: bad}); err == nil {
			t.Fatalf("expected Check to reject %q", bad)
		}
		if _, err := mgr.StartDownload(context.Background(), DownloadRequest{DownloadURL: bad}); err == nil {
			t.Fatalf("expected StartDownload to reject %q", bad)
		}
	}

	// Local package validation: reject non-.exe, reject tiny file, reject non-MZ, accept genuine PE .exe
	badExtPath := filepath.Join(dir, "setup.txt")
	_ = os.WriteFile(badExtPath, bytes.Repeat([]byte("MZ123456"), 40), 0o644)
	if _, err := mgr.SelectLocalPackage(badExtPath); err == nil {
		t.Fatalf("expected non-.exe local package to be rejected")
	}

	tinyPath := filepath.Join(dir, "tiny.exe")
	_ = os.WriteFile(tinyPath, []byte("MZtiny"), 0o644)
	if _, err := mgr.SelectLocalPackage(tinyPath); err == nil {
		t.Fatalf("expected undersized local package to be rejected")
	}

	nonMZPath := filepath.Join(dir, "fake.exe")
	_ = os.WriteFile(nonMZPath, bytes.Repeat([]byte("NOT_PE_HEADER_"), 30), 0o644)
	if _, err := mgr.SelectLocalPackage(nonMZPath); err == nil {
		t.Fatalf("expected non-MZ local package to be rejected")
	}

	validBytes, validSha := makeFakePE("LOCAL-OFFLINE-INSTALLER-", 64)
	validPath := filepath.Join(dir, "HuahuaToolbox-Setup-6.5.0-x64.exe")
	_ = os.WriteFile(validPath, validBytes, 0o644)

	selSt, err := mgr.SelectLocalPackage(validPath)
	if err != nil {
		t.Fatalf("expected valid local PE installer to pass: %v", err)
	}
	if selSt.State != StateReadyToInstall || selSt.VerifiedSHA256 != validSha || selSt.Release == nil || selSt.Release.Version != "6.5.0" {
		t.Fatalf("unexpected local package status: %+v", selSt)
	}
}

// =============================================================================
// Test 6: HTTP Route Handler Coverage
// =============================================================================

func TestUpdaterHTTPRoutes(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	dir := t.TempDir()
	mgr, err := NewManager(ManagerOptions{
		DataDir:              dir,
		CurrentVersion:       "6.0.0",
		Mode:                 "local",
		MinLocalPackageBytes: 64,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	mux := http.NewServeMux()
	mgr.RegisterRoutes(mux, nil)

	// GET /api/v1/updater/status
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/updater/status", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"currentVersion":"6.0.0"`) {
		t.Fatalf("GET status failed: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/v1/updater/select-local
	validBytes, validSha := makeFakePE("HTTP-LOCAL-PKG-", 32)
	localExe := filepath.Join(dir, "HuahuaToolbox-Setup-6.6.0-x64.exe")
	_ = os.WriteFile(localExe, validBytes, 0o644)
	body, _ := json.Marshal(map[string]string{"path": localExe})
	recSel := httptest.NewRecorder()
	mux.ServeHTTP(recSel, httptest.NewRequest(http.MethodPost, "/api/v1/updater/select-local", bytes.NewReader(body)))
	if recSel.Code != http.StatusOK || !strings.Contains(recSel.Body.String(), validSha) {
		t.Fatalf("POST select-local failed: %d %s", recSel.Code, recSel.Body.String())
	}

	// POST /api/v1/updater/mark-installing
	recMark := httptest.NewRecorder()
	mux.ServeHTTP(recMark, httptest.NewRequest(http.MethodPost, "/api/v1/updater/mark-installing", nil))
	if recMark.Code != http.StatusOK || !strings.Contains(recMark.Body.String(), `"state":"installing"`) {
		t.Fatalf("POST mark-installing failed: %d %s", recMark.Code, recMark.Body.String())
	}
}

// =============================================================================
// v6.9.5: 官方地址被显式传入时仍启用 GitHub Releases 兜底择新
// =============================================================================

func TestExplicitOfficialServerStillUsesGitHubFallback(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 官方服务器尚未同步新版：只报告旧版本
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "latestVersion": "6.9.0",
			"channel":     "stable",
			"downloadUrl": "/api/v1/site/download/latest",
		})
	}))
	defer official.Close()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v6.9.5","assets":[{"name":"HuahuaToolbox-Setup-x64.exe","size":123,"digest":"sha256:` +
			strings.Repeat("a", 64) + `","browser_download_url":"https://example.com/HuahuaToolbox-Setup-x64.exe"}]}`))
	}))
	defer gh.Close()
	t.Setenv("HUAHUA_GITHUB_RELEASE_API_URL", gh.URL)

	mgr, err := NewManager(ManagerOptions{
		DataDir:              t.TempDir(),
		CurrentVersion:       "6.9.4",
		Mode:                 "local",
		DefaultServerURL:     official.URL,
		EnableGitHubFallback: true,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	st, err := mgr.Check(context.Background(), CheckRequest{ServerURL: official.URL + "/"})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !st.HasUpdate || st.Release == nil || st.Release.Version != "6.9.5" {
		t.Fatalf("expected GitHub v6.9.5 to win over stale official server, got state=%q release=%+v", st.State, st.Release)
	}

	// 显式指定其它（内网）服务器时不应查询 GitHub
	intranet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "latestVersion": "6.9.4", "channel": "stable", "downloadUrl": "/x.exe"})
	}))
	defer intranet.Close()
	st, err = mgr.Check(context.Background(), CheckRequest{ServerURL: intranet.URL})
	if err != nil {
		t.Fatalf("Check intranet: %v", err)
	}
	if st.HasUpdate {
		t.Fatalf("expected intranet server to be authoritative (no update), got release=%+v", st.Release)
	}
}

// =============================================================================
// v6.9.5: 下载中途断开后自动断点续传
// =============================================================================

func TestDownloadResumesAfterMidStreamDisconnect(t *testing.T) {
	prevDelay := downloadRetryDelay
	downloadRetryDelay = func(int) time.Duration { return 0 }
	defer func() { downloadRetryDelay = prevDelay }()

	payload, sum := makeFakePE("HUAHUA-RESUME-", 40000)
	var hits int32
	var sawRange atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&hits, 1)
		if n == 1 {
			// 第一次：声明完整长度但只写一半后断开
			w.Header().Set("Content-Length", strings.TrimSpace(strconvItoa(len(payload))))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:len(payload)/2])
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, _ := hj.Hijack()
				_ = conn.Close()
			}
			return
		}
		rng := r.Header.Get("Range")
		sawRange.Store(rng)
		var start int
		if _, err := fmtSscanf(rng, "bytes=%d-", &start); err != nil || start <= 0 || start > len(payload) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
			return
		}
		w.Header().Set("Content-Range", "bytes "+strconvItoa(start)+"-"+strconvItoa(len(payload)-1)+"/"+strconvItoa(len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start:])
	}))
	defer srv.Close()

	mgr, err := NewManager(ManagerOptions{DataDir: t.TempDir(), CurrentVersion: "6.9.4", Mode: "local"})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := mgr.StartDownload(context.Background(), DownloadRequest{DownloadURL: srv.URL + "/HuahuaToolbox-Setup-x64.exe", ExpectedSHA256: sum}); err != nil {
		t.Fatalf("StartDownload: %v", err)
	}
	st := waitUntilTerminalState(t, mgr, 10*time.Second)
	if st.State != StateReadyToInstall {
		t.Fatalf("expected ready_to_install after resume, got %q (%s)", st.State, st.ErrorMessage)
	}
	if !strings.EqualFold(st.VerifiedSHA256, sum) {
		t.Fatalf("sha mismatch after resume: %s", st.VerifiedSHA256)
	}
	if v, _ := sawRange.Load().(string); !strings.HasPrefix(v, "bytes=") {
		t.Fatalf("expected a Range resume request, got %q", v)
	}
}

func strconvItoa(n int) string { return fmt.Sprintf("%d", n) }

func fmtSscanf(s, format string, a ...any) (int, error) { return fmt.Sscanf(s, format, a...) }
