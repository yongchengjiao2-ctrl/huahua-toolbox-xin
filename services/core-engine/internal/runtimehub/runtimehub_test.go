package runtimehub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildTestZip(t *testing.T, files map[string][]byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func waitForTaskTerminal(t *testing.T, m *Manager, taskID string, timeout time.Duration) *DownloadTask {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		task, err := m.GetTask(taskID)
		if err != nil {
			t.Fatalf("GetTask(%s): %v", taskID, err)
		}
		switch task.Stage {
		case StageReady, StageFailed, StageCancelled:
			return task
		}
		time.Sleep(25 * time.Millisecond)
	}
	task, _ := m.GetTask(taskID)
	t.Fatalf("task %s timed out, last state: %+v", taskID, task)
	return nil
}

func TestRuntimeHubFullLifecycle_AutoDetectDownloadSecurityLinkUnlinkAndRootSwitch(t *testing.T) {
	baseTmp := t.TempDir()
	managedRoot := filepath.Join(baseTmp, "runtimes")
	stateDir := filepath.Join(baseTmp, "state")
	existingFFmpegDir := filepath.Join(baseTmp, "existing-ffmpeg", "bin")
	existingTTS1Dir := filepath.Join(baseTmp, "existing-tts1")
	existingTTS2Dir := filepath.Join(baseTmp, "existing-voxcpm")

	if err := os.MkdirAll(existingFFmpegDir, 0o755); err != nil {
		t.Fatalf("mkdir existing ffmpeg: %v", err)
	}
	if err := os.MkdirAll(existingTTS1Dir, 0o755); err != nil {
		t.Fatalf("mkdir existing tts1: %v", err)
	}
	if err := os.MkdirAll(existingTTS2Dir, 0o755); err != nil {
		t.Fatalf("mkdir existing tts2: %v", err)
	}

	ffFileName := "ffmpeg" + exeExt()
	fpFileName := "ffprobe" + exeExt()
	stubFFBytes := []byte("HUAHUA_VALID_FFMPEG_STUB_7_1")
	if err := os.WriteFile(filepath.Join(existingFFmpegDir, ffFileName), stubFFBytes, 0o755); err != nil {
		t.Fatalf("write stub ffmpeg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existingFFmpegDir, fpFileName), []byte("HUAHUA_VALID_FFPROBE"), 0o755); err != nil {
		t.Fatalf("write stub ffprobe: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existingTTS1Dir, "webui.py"), []byte("# IndexTTS2 entry"), 0o644); err != nil {
		t.Fatalf("write stub tts1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existingTTS2Dir, "voxcpm_server.py"), []byte("# VoxCPM entry"), 0o644); err != nil {
		t.Fatalf("write stub tts2: %v", err)
	}

	stubVerifyFFmpeg := func(p string) (string, error) {
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		if !bytes.Contains(raw, []byte("HUAHUA_VALID_FFMPEG")) {
			return "", os.ErrInvalid
		}
		return "ffmpeg version 7.1.0-huahua-verified", nil
	}

	// =========================================================================
	// 1. Auto-detect existing FFmpeg & TTS -> status == "linked_existing"
	// =========================================================================
	mgrAuto, err := NewManager(ManagerOptions{
		RuntimeRoot:             managedRoot,
		StateDir:                filepath.Join(baseTmp, "state_auto"),
		ExtraFFmpegDirs:         []string{existingFFmpegDir},
		ExtraTTSDirs:            []string{existingTTS1Dir, existingTTS2Dir},
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
		VerifyFFmpegFunc:        stubVerifyFFmpeg,
	})
	if err != nil {
		t.Fatalf("NewManager(auto): %v", err)
	}
	SetDefaultManager(mgrAuto)

	snapAuto := mgrAuto.GetStatus()
	if snapAuto.FFmpeg.Status != StatusLinkedExisting {
		t.Fatalf("expected ffmpeg linked_existing, got %+v", snapAuto.FFmpeg)
	}
	if !strings.Contains(snapAuto.FFmpeg.Message, "已自动链接，无需重复下载") {
		t.Fatalf("expected friendly Chinese auto-link message, got %q", snapAuto.FFmpeg.Message)
	}
	if len(snapAuto.FFmpeg.DetectedCandidates) != 1 {
		t.Fatalf("expected 1 ffmpeg candidate, got %+v", snapAuto.FFmpeg.DetectedCandidates)
	}
	ffPath, fpPath, ok := ResolveFFmpegPath()
	if !ok || !strings.HasSuffix(strings.ToLower(ffPath), ffFileName) || !strings.HasSuffix(strings.ToLower(fpPath), fpFileName) {
		t.Fatalf("ResolveFFmpegPath() = (%q, %q, %v)", ffPath, fpPath, ok)
	}
	ttsInfo := ResolveTTSRuntime()
	if !ttsInfo.Available || ttsInfo.TTS1Path == "" || ttsInfo.TTS2Path == "" {
		t.Fatalf("expected both tts1 and tts2 auto-detected, got %+v", ttsInfo)
	}

	// =========================================================================
	// 2. Clean missing state -> test HTTP API + Download + SHA256 + ZipSlip + Cancel + Ready
	// =========================================================================
	mgr, err := NewManager(ManagerOptions{
		RuntimeRoot:             managedRoot,
		StateDir:                stateDir,
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
		VerifyFFmpegFunc:        stubVerifyFFmpeg,
	})
	if err != nil {
		t.Fatalf("NewManager(clean): %v", err)
	}
	SetDefaultManager(mgr)

	if snap := mgr.GetStatus(); snap.FFmpeg.Status != StatusMissingNeedDownload || snap.Components[ComponentTTS2].Status != StatusMissingNeedDownload {
		t.Fatalf("expected missing_need_download in clean env, got ffmpeg=%s tts2=%s", snap.FFmpeg.Status, snap.Components[ComponentTTS2].Status)
	}
	if _, _, ok := ResolveFFmpegPath(); ok {
		t.Fatalf("expected ResolveFFmpegPath() == false when missing")
	}

	// Build synthetic packages hosted on a real local httptest.Server
	validFFZip, validFFSha := buildTestZip(t, map[string][]byte{
		"ffmpeg-7.1-essentials_build/bin/" + ffFileName: stubFFBytes,
		"ffmpeg-7.1-essentials_build/bin/" + fpFileName: []byte("HUAHUA_VALID_FFPROBE"),
	})
	validTTS2Zip, validTTS2Sha := buildTestZip(t, map[string][]byte{
		"voxcpm-bundle/voxcpm_server.py": []byte("# VoxCPM real bundle"),
		"voxcpm-bundle/models/vox.onnx":  []byte("ONNX_WEIGHT_HEADER"),
	})
	zipSlipUnixZip, zipSlipUnixSha := buildTestZip(t, map[string][]byte{
		"../evil.txt": []byte("pwned"),
	})
	zipSlipWinZip, zipSlipWinSha := buildTestZip(t, map[string][]byte{
		`..\evil_win.txt`: []byte("pwned-win"),
	})

	slowStarted := make(chan struct{}, 1)
	mirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ffmpeg-ok.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(validFFZip)
		case "/tts2-ok.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(validTTS2Zip)
		case "/zipslip-unix.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(zipSlipUnixZip)
		case "/zipslip-win.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(zipSlipWinZip)
		case "/slow-stream.zip":
			w.Header().Set("Content-Length", "10485760")
			w.WriteHeader(http.StatusOK)
			flusher, _ := w.(http.Flusher)
			select {
			case slowStarted <- struct{}{}:
			default:
			}
			chunk := bytes.Repeat([]byte("A"), 4096)
			for i := 0; i < 200; i++ {
				select {
				case <-r.Context().Done():
					return
				default:
					_, _ = w.Write(chunk)
					if flusher != nil {
						flusher.Flush()
					}
					time.Sleep(25 * time.Millisecond)
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirrorSrv.Close()

	// Mount HTTP routes and exercise full API surface via httptest.Server
	mux := http.NewServeMux()
	RegisterRoutes(mux, RouteOptions{Mode: "local"})
	apiSrv := httptest.NewServer(mux)
	defer apiSrv.Close()

	postJSON := func(path string, body any) (*http.Response, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		resp, err := http.Post(apiSrv.URL+path, "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return resp, out
	}

	// 2a. Reject unsafe download URL scheme (file://)
	if resp, _ := postJSON("/api/v1/runtimes/download", map[string]any{
		"component": "ffmpeg",
		"mirrorUrl": "file:///C:/Windows/win.ini",
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for file:// URL, got %d", resp.StatusCode)
	}

	// 2b. Reject non-loopback SSRF TTS endpoint in link
	if resp, _ := postJSON("/api/v1/runtimes/link", map[string]any{
		"component":   "tts2",
		"endpointUrl": "http://169.254.169.254/latest/meta-data",
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-loopback TTS endpoint, got %d", resp.StatusCode)
	}

	// 2c. SHA-256 tamper interception
	wrongSha := strings.Repeat("0", 64)
	resp, body := postJSON("/api/v1/runtimes/download", map[string]any{
		"component":      "ffmpeg",
		"mirrorUrl":      mirrorSrv.URL + "/ffmpeg-ok.zip",
		"expectedSha256": wrongSha,
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 for download start, got %d body=%v", resp.StatusCode, body)
	}
	tamperTaskID := body["task"].(map[string]any)["taskId"].(string)
	tamperFinal := waitForTaskTerminal(t, mgr, tamperTaskID, 5*time.Second)
	if tamperFinal.Stage != StageFailed || !strings.Contains(tamperFinal.ErrorMessage, "SHA-256") {
		t.Fatalf("expected SHA-256 failure, got %+v", tamperFinal)
	}
	if tamperFinal.ActualSHA256 != validFFSha {
		t.Fatalf("expected actualSha256=%s, got %s", validFFSha, tamperFinal.ActualSHA256)
	}

	// 2d. ZipSlip ../evil.txt interception (Unix & Windows separators)
	for _, tc := range []struct {
		name string
		path string
		sha  string
		evil string
	}{
		{"unix", "/zipslip-unix.zip", zipSlipUnixSha, "evil.txt"},
		{"win", "/zipslip-win.zip", zipSlipWinSha, "evil_win.txt"},
	} {
		resp, body := postJSON("/api/v1/runtimes/download", map[string]any{
			"component":      "ffmpeg",
			"mirrorUrl":      mirrorSrv.URL + tc.path,
			"expectedSha256": tc.sha,
		})
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("zipslip(%s) start failed: %d %v", tc.name, resp.StatusCode, body)
		}
		tid := body["task"].(map[string]any)["taskId"].(string)
		final := waitForTaskTerminal(t, mgr, tid, 5*time.Second)
		if final.Stage != StageFailed || !strings.Contains(final.ErrorMessage, "ZipSlip") {
			t.Fatalf("expected ZipSlip block for %s, got %+v", tc.name, final)
		}
		// Ensure evil file was NOT created anywhere in runtimeRoot or parent
		for _, checkDir := range []string{managedRoot, filepath.Join(managedRoot, ".staging"), baseTmp} {
			if _, statErr := os.Stat(filepath.Join(checkDir, tc.evil)); statErr == nil {
				t.Fatalf("SECURITY FAILURE: ZipSlip escaped file created at %s", filepath.Join(checkDir, tc.evil))
			}
		}
	}

	// 2e. Real streaming download + live progress query + cancel via HTTP
	resp, body = postJSON("/api/v1/runtimes/download", map[string]any{
		"component": "ffmpeg",
		"mirrorUrl": mirrorSrv.URL + "/slow-stream.zip",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("slow download start failed: %d", resp.StatusCode)
	}
	slowID := body["task"].(map[string]any)["taskId"].(string)
	select {
	case <-slowStarted:
	case <-time.After(3 * time.Second):
		t.Fatalf("slow download did not start")
	}
	// Poll task progress endpoint
	getTaskResp, err := http.Get(apiSrv.URL + "/api/v1/runtimes/tasks/" + slowID)
	if err != nil || getTaskResp.StatusCode != http.StatusOK {
		t.Fatalf("GET task progress failed: err=%v resp=%v", err, getTaskResp)
	}
	_ = getTaskResp.Body.Close()

	// Cancel via POST /api/v1/runtimes/tasks/{taskId}/cancel
	cancelResp, cancelBody := postJSON("/api/v1/runtimes/tasks/"+slowID+"/cancel", map[string]any{})
	if cancelResp.StatusCode != http.StatusOK {
		t.Fatalf("cancel failed: %d %v", cancelResp.StatusCode, cancelBody)
	}
	slowFinal := waitForTaskTerminal(t, mgr, slowID, 5*time.Second)
	if slowFinal.Stage != StageCancelled {
		t.Fatalf("expected cancelled stage, got %+v", slowFinal)
	}

	// 2f. Valid FFmpeg download -> SHA256 pass -> safe extract -> verify -> hot ready!
	resp, body = postJSON("/api/v1/runtimes/download", map[string]any{
		"component":      "ffmpeg",
		"mirrorUrl":      mirrorSrv.URL + "/ffmpeg-ok.zip",
		"expectedSha256": validFFSha,
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("valid ffmpeg download failed: %d %v", resp.StatusCode, body)
	}
	ffTaskID := body["task"].(map[string]any)["taskId"].(string)
	ffFinal := waitForTaskTerminal(t, mgr, ffTaskID, 5*time.Second)
	if ffFinal.Stage != StageReady || ffFinal.Percent != 100 {
		t.Fatalf("expected ffmpeg download ready (100%%), got %+v", ffFinal)
	}
	gotFF, gotFP, ok := ResolveFFmpegPath()
	if !ok || !isPathInsideDir(gotFF, filepath.Join(managedRoot, "ffmpeg")) || gotFP == "" {
		t.Fatalf("expected hot-updated managed FFmpeg path inside %s, got (%q, %q, %v)", managedRoot, gotFF, gotFP, ok)
	}

	// 2g. Valid TTS2 (VoxCPM) download -> unified <runtimeRoot>\tts\tts2 ready!
	resp, body = postJSON("/api/v1/runtimes/download", map[string]any{
		"component":      "tts2",
		"mirrorUrl":      mirrorSrv.URL + "/tts2-ok.zip",
		"expectedSha256": validTTS2Sha,
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("valid tts2 download failed: %d %v", resp.StatusCode, body)
	}
	ttsTaskID := body["task"].(map[string]any)["taskId"].(string)
	ttsFinal := waitForTaskTerminal(t, mgr, ttsTaskID, 5*time.Second)
	if ttsFinal.Stage != StageReady {
		t.Fatalf("expected tts2 ready, got %+v", ttsFinal)
	}
	ttsResolved := ResolveTTSRuntime()
	if !ttsResolved.Available || ttsResolved.PreferredEngine != ComponentTTS2 || !isPathInsideDir(ttsResolved.TTS2Path, filepath.Join(managedRoot, "tts")) {
		t.Fatalf("expected hot-updated unified TTS2 runtime, got %+v", ttsResolved)
	}

	// =========================================================================
	// 3. Manual link existing path -> unlink -> switch unified runtimeRoot + persistence
	// =========================================================================
	resp, body = postJSON("/api/v1/runtimes/link", map[string]any{
		"component": "ffmpeg",
		"path":      existingFFmpegDir,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manual link ffmpeg failed: %d %v", resp.StatusCode, body)
	}
	linkedFF, _, ok := ResolveFFmpegPath()
	if !ok || !isPathInsideDir(linkedFF, existingFFmpegDir) {
		t.Fatalf("expected linked ffmpeg from %s, got %q (ok=%v)", existingFFmpegDir, linkedFF, ok)
	}

	// Unlink -> falls back to managed root copy automatically!
	resp, body = postJSON("/api/v1/runtimes/unlink", map[string]any{
		"component": "ffmpeg",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unlink ffmpeg failed: %d %v", resp.StatusCode, body)
	}
	afterUnlinkFF, _, ok := ResolveFFmpegPath()
	if !ok || !isPathInsideDir(afterUnlinkFF, managedRoot) {
		t.Fatalf("expected fallback to managed root %s after unlink, got %q", managedRoot, afterUnlinkFF)
	}

	// Switch unified runtimeRoot to a brand new directory via POST /api/v1/runtimes/root
	newRoot := filepath.Join(baseTmp, "HuahuaRuntimesCustom")
	resp, body = postJSON("/api/v1/runtimes/root", map[string]any{
		"runtimeRoot": newRoot,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("switch root failed: %d %v", resp.StatusCode, body)
	}
	// Verify standard unified layout created under newRoot
	for _, sub := range []string{
		filepath.Join(newRoot, "ffmpeg", "bin"),
		filepath.Join(newRoot, "tts", "tts1"),
		filepath.Join(newRoot, "tts", "tts2"),
		filepath.Join(newRoot, "tts", "models"),
		filepath.Join(newRoot, "tts", "voices"),
	} {
		if !isDir(sub) {
			t.Fatalf("expected unified dir %s to be initialized", sub)
		}
	}
	// New empty root -> status flips cleanly to missing_need_download
	if snap := mgr.GetStatus(); snap.RuntimeRoot != newRoot || snap.FFmpeg.Status != StatusMissingNeedDownload {
		t.Fatalf("expected new root %s with missing ffmpeg, got root=%s status=%s", newRoot, snap.RuntimeRoot, snap.FFmpeg.Status)
	}

	// Reload Manager from same stateDir -> persisted newRoot is restored!
	mgrReloaded, err := NewManager(ManagerOptions{
		StateDir:                stateDir,
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
		VerifyFFmpegFunc:        stubVerifyFFmpeg,
	})
	if err != nil {
		t.Fatalf("reload NewManager: %v", err)
	}
	if mgrReloaded.GetStatus().RuntimeRoot != newRoot {
		t.Fatalf("expected persisted runtimeRoot=%s after reload, got %s", newRoot, mgrReloaded.GetStatus().RuntimeRoot)
	}
}

func TestRuntimeHubRealHostFFmpegDetectionAndServerRBAC(t *testing.T) {
	// 1. Verify real host auto-detection does not crash and correctly parses real ffmpeg -version if installed.
	mgr, err := NewManager(ManagerOptions{
		RuntimeRoot:           filepath.Join(t.TempDir(), "runtimes"),
		StateDir:              filepath.Join(t.TempDir(), "state"),
		DisableLocalPortProbe: true,
	})
	if err != nil {
		t.Fatalf("NewManager(real host): %v", err)
	}
	snap := mgr.GetStatus()
	t.Logf("Real host FFmpeg detection: status=%s active=%q version=%q candidates=%d",
		snap.FFmpeg.Status, snap.FFmpeg.ActivePath, snap.FFmpeg.Version, len(snap.FFmpeg.DetectedCandidates))
	if snap.FFmpeg.Status == StatusLinkedExisting && snap.FFmpeg.Version == "" {
		t.Fatalf("expected real version string parsed from ffmpeg -version, got empty")
	}

	// 2. Verify server mode RequireAdmin guard rejects non-admin mutation while allowing read.
	mux := http.NewServeMux()
	mgr.RegisterRoutes(mux, RouteOptions{
		Mode: "server",
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			return "u_member", "member", true
		},
		RequireAdmin: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			return "", "", false
		},
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/runtimes/status")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for authenticated status read, got err=%v resp=%v", err, resp)
	}
	_ = resp.Body.Close()

	mutResp, err := http.Post(srv.URL+"/api/v1/runtimes/root", "application/json", strings.NewReader(`{"runtimeRoot":"C:\\tmp"}`))
	if err != nil || mutResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin server mutation, got err=%v resp=%v", err, mutResp)
	}
	_ = mutResp.Body.Close()
}

func TestRuntimeHubRescanTaskListBodyCancelAndLoopbackTTSEndpointLink(t *testing.T) {
	// 1. Real local loopback TTS HTTP server (VoxCPM mock)
	ttsMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"engine":"voxcpm"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ttsMock.Close()

	// Slow mirror to test POST /api/v1/runtimes/tasks/cancel (body form)
	started := make(chan struct{}, 1)
	slowMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4194304")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		select {
		case started <- struct{}{}:
		default:
		}
		buf := bytes.Repeat([]byte("Z"), 4096)
		for i := 0; i < 100; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
				_, _ = w.Write(buf)
				if fl != nil {
					fl.Flush()
				}
				time.Sleep(25 * time.Millisecond)
			}
		}
	}))
	defer slowMirror.Close()

	mgr, err := NewManager(ManagerOptions{
		RuntimeRoot:             filepath.Join(t.TempDir(), "runtimes"),
		StateDir:                filepath.Join(t.TempDir(), "state"),
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	mux := http.NewServeMux()
	mgr.RegisterRoutes(mux, RouteOptions{Mode: "local"})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Link live loopback TTS2 endpoint via POST /api/v1/runtimes/link
	linkBody, _ := json.Marshal(map[string]any{
		"component":   "tts2",
		"endpointUrl": ttsMock.URL,
	})
	resp, err := http.Post(srv.URL+"/api/v1/runtimes/link", "application/json", bytes.NewReader(linkBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("link loopback TTS2 endpoint failed: err=%v resp=%v", err, resp)
	}
	_ = resp.Body.Close()

	ttsInfo := mgr.ResolveTTSRuntime()
	if !ttsInfo.Available || !ttsInfo.TTS2Alive || ttsInfo.PreferredEndpoint != ttsMock.URL {
		t.Fatalf("expected live loopback TTS2 endpoint linked & alive, got %+v", ttsInfo)
	}

	// POST /api/v1/runtimes/rescan
	rescanResp, err := http.Post(srv.URL+"/api/v1/runtimes/rescan", "application/json", nil)
	if err != nil || rescanResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /rescan failed: err=%v resp=%v", err, rescanResp)
	}
	_ = rescanResp.Body.Close()

	// Start download, list via GET /api/v1/runtimes/tasks, cancel via POST /api/v1/runtimes/tasks/cancel (JSON body)
	dlBody, _ := json.Marshal(map[string]any{
		"component": "ffmpeg",
		"mirrorUrl": slowMirror.URL + "/slow.zip",
	})
	dlResp, err := http.Post(srv.URL+"/api/v1/runtimes/download", "application/json", bytes.NewReader(dlBody))
	if err != nil || dlResp.StatusCode != http.StatusAccepted {
		t.Fatalf("download start failed: err=%v resp=%v", err, dlResp)
	}
	var dlOut struct {
		Task DownloadTask `json:"task"`
	}
	_ = json.NewDecoder(dlResp.Body).Decode(&dlOut)
	_ = dlResp.Body.Close()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatalf("slow download did not start")
	}

	listResp, err := http.Get(srv.URL + "/api/v1/runtimes/tasks")
	if err != nil || listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /tasks failed: err=%v resp=%v", err, listResp)
	}
	var listOut struct {
		Total int            `json:"total"`
		Tasks []DownloadTask `json:"tasks"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listOut)
	_ = listResp.Body.Close()
	if listOut.Total < 1 {
		t.Fatalf("expected >=1 task in GET /tasks, got %+v", listOut)
	}

	cancelPayload, _ := json.Marshal(map[string]any{"taskId": dlOut.Task.TaskID})
	cancelResp, err := http.Post(srv.URL+"/api/v1/runtimes/tasks/cancel", "application/json", bytes.NewReader(cancelPayload))
	if err != nil || cancelResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /tasks/cancel failed: err=%v resp=%v", err, cancelResp)
	}
	_ = cancelResp.Body.Close()

	final := waitForTaskTerminal(t, mgr, dlOut.Task.TaskID, 5*time.Second)
	if final.Stage != StageCancelled {
		t.Fatalf("expected StageCancelled, got %+v", final)
	}
}

func TestRuntimeHubExternalComponents_YingceLxMusicLibVLC_AutoDetectLinkDownloadAndSharedLinks(t *testing.T) {
	baseTmp := t.TempDir()
	managedRoot := filepath.Join(baseTmp, "runtimes")
	stateDir := filepath.Join(baseTmp, "state")
	sharedLinksFile := filepath.Join(baseTmp, "runtime-links.json")

	// Prepare synthetic existing installations for yingce, lx-music, libvlc
	existingYingce := filepath.Join(baseTmp, "existing-yingce")
	if err := os.MkdirAll(filepath.Join(existingYingce, "runtime", "node"), 0o755); err != nil {
		t.Fatalf("mkdir yingce node: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existingYingce, "runtime", "node", "node.exe"), []byte("NODE"), 0o755); err != nil {
		t.Fatalf("write node.exe: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existingYingce, "runtime", "canvas-backend.exe"), []byte("BACKEND"), 0o755); err != nil {
		t.Fatalf("write canvas-backend.exe: %v", err)
	}

	existingLxMusic := filepath.Join(baseTmp, "existing-lx-music")
	if err := os.MkdirAll(existingLxMusic, 0o755); err != nil {
		t.Fatalf("mkdir lx-music: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existingLxMusic, "lx-music-desktop.exe"), []byte("LXMUSIC"), 0o755); err != nil {
		t.Fatalf("write lx-music-desktop.exe: %v", err)
	}

	existingLibVLC := filepath.Join(baseTmp, "existing-vlc")
	if err := os.MkdirAll(filepath.Join(existingLibVLC, "win-x64"), 0o755); err != nil {
		t.Fatalf("mkdir libvlc: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existingLibVLC, "win-x64", "libvlc.dll"), []byte("LIBVLC"), 0o644); err != nil {
		t.Fatalf("write libvlc.dll: %v", err)
	}

	// 1. Auto-detect via Extra*Dirs
	mgrAuto, err := NewManager(ManagerOptions{
		RuntimeRoot:             managedRoot,
		StateDir:                filepath.Join(baseTmp, "state_auto"),
		RuntimeLinksFile:        filepath.Join(baseTmp, "auto-links.json"),
		ExtraYingceDirs:         []string{existingYingce},
		ExtraLxMusicDirs:        []string{existingLxMusic},
		ExtraLibVLCDirs:         []string{existingLibVLC},
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
	})
	if err != nil {
		t.Fatalf("NewManager(auto external): %v", err)
	}
	SetDefaultManager(mgrAuto)

	snapAuto := mgrAuto.GetStatus()
	if snapAuto.Yingce == nil || snapAuto.Yingce.Status != StatusLinkedExisting {
		t.Fatalf("expected yingce linked_existing, got %+v", snapAuto.Yingce)
	}
	if snapAuto.LxMusic == nil || snapAuto.LxMusic.Status != StatusLinkedExisting {
		t.Fatalf("expected lx-music linked_existing, got %+v", snapAuto.LxMusic)
	}
	if snapAuto.LibVLC == nil || snapAuto.LibVLC.Status != StatusLinkedExisting {
		t.Fatalf("expected libvlc linked_existing, got %+v", snapAuto.LibVLC)
	}
	if yDir, ok := ResolveYingceDir(); !ok || yDir != existingYingce {
		t.Fatalf("ResolveYingceDir() = (%q, %v), want %q", yDir, ok, existingYingce)
	}
	if lxExe, ok := ResolveLxMusicPath(); !ok || !strings.HasSuffix(strings.ToLower(lxExe), "lx-music-desktop.exe") {
		t.Fatalf("ResolveLxMusicPath() = (%q, %v)", lxExe, ok)
	}
	if vlcDir, ok := ResolveLibVLCDir(); !ok || vlcDir != filepath.Join(existingLibVLC, "win-x64") {
		t.Fatalf("ResolveLibVLCDir() = (%q, %v)", vlcDir, ok)
	}

	// 2. Clean manager: manual link + shared runtime-links.json bidirectional sync + invalid rejection
	mgr, err := NewManager(ManagerOptions{
		RuntimeRoot:             managedRoot,
		StateDir:                stateDir,
		RuntimeLinksFile:        sharedLinksFile,
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
	})
	if err != nil {
		t.Fatalf("NewManager(clean external): %v", err)
	}
	if snap := mgr.GetStatus(); snap.Yingce.Status != StatusMissingNeedDownload || snap.LxMusic.Status != StatusMissingNeedDownload || snap.LibVLC.Status != StatusMissingNeedDownload {
		t.Fatalf("expected all external components missing_need_download, got yingce=%s lx=%s vlc=%s",
			snap.Yingce.Status, snap.LxMusic.Status, snap.LibVLC.Status)
	}

	// Invalid dir rejected
	emptyDir := filepath.Join(baseTmp, "empty")
	_ = os.MkdirAll(emptyDir, 0o755)
	if _, err := mgr.LinkExistingRuntime(ComponentYingce, emptyDir); err == nil {
		t.Fatalf("expected error linking invalid yingce dir")
	}
	if _, err := mgr.LinkExistingRuntime(ComponentLxMusic, emptyDir); err == nil {
		t.Fatalf("expected error linking invalid lx-music dir")
	}
	if _, err := mgr.LinkExistingRuntime(ComponentLibVLC, emptyDir); err == nil {
		t.Fatalf("expected error linking invalid libvlc dir")
	}

	// Valid manual link writes shared runtime-links.json
	if _, err := mgr.LinkExistingRuntime(ComponentYingce, existingYingce); err != nil {
		t.Fatalf("link yingce: %v", err)
	}
	if _, err := mgr.LinkExistingRuntime(ComponentLibVLC, existingLibVLC); err != nil {
		t.Fatalf("link libvlc: %v", err)
	}
	rawLinks, err := os.ReadFile(sharedLinksFile)
	if err != nil {
		t.Fatalf("expected shared runtime-links.json written at %s: %v", sharedLinksFile, err)
	}
	var linksMap map[string]string
	if err := json.Unmarshal(rawLinks, &linksMap); err != nil {
		t.Fatalf("unmarshal runtime-links.json: %v", err)
	}
	if linksMap[ComponentYingce] != existingYingce || linksMap[ComponentLibVLC] != filepath.Join(existingLibVLC, "win-x64") {
		t.Fatalf("unexpected runtime-links.json content: %+v", linksMap)
	}

	// Simulate external write by desktop-shell adding lx-music to runtime-links.json
	linksMap[ComponentLxMusic] = existingLxMusic
	extRaw, _ := json.MarshalIndent(linksMap, "", "  ")
	time.Sleep(25 * time.Millisecond)
	if err := os.WriteFile(sharedLinksFile, extRaw, 0o600); err != nil {
		t.Fatalf("external write runtime-links.json: %v", err)
	}
	futureTime := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(sharedLinksFile, futureTime, futureTime)

	rescanSnap := mgr.ScanAndDetect()
	if rescanSnap.LxMusic.Status != StatusLinkedExisting {
		t.Fatalf("expected lx-music picked up from external runtime-links.json update, got %+v", rescanSnap.LxMusic)
	}

	// 3. On-demand download & install for yingce (web/dist variant), lx-music, and libvlc
	yingceZip, yingceSha := buildTestZip(t, map[string][]byte{
		"yingce-pkg/runtime/node/node.exe": []byte("NODE_DL"),
		"yingce-pkg/web/dist/index.html":   []byte("<html>yingce</html>"),
	})
	lxZip, lxSha := buildTestZip(t, map[string][]byte{
		"lx-music-pkg/lx-music-desktop.exe": []byte("LX_DL"),
	})
	vlcZip, vlcSha := buildTestZip(t, map[string][]byte{
		"libvlc-pkg/win-x64/libvlc.dll":        []byte("VLC_DL"),
		"libvlc-pkg/win-x64/libvlccore.dll":    []byte("VLCCORE_DL"),
		"libvlc-pkg/win-x64/plugins/codec.dll": []byte("PLUGIN"),
	})

	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/yingce.zip":
			_, _ = w.Write(yingceZip)
		case "/lx-music.zip":
			_, _ = w.Write(lxZip)
		case "/libvlc.zip":
			_, _ = w.Write(vlcZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirror.Close()

	for _, tc := range []struct {
		comp string
		path string
		sha  string
	}{
		{ComponentYingce, "/yingce.zip", yingceSha},
		{ComponentLxMusic, "/lx-music.zip", lxSha},
		{ComponentLibVLC, "/libvlc.zip", vlcSha},
	} {
		task, err := mgr.StartDownloadAndInstallWithOpts(DownloadRequest{
			Component:      tc.comp,
			MirrorURL:      mirror.URL + tc.path,
			ExpectedSHA256: tc.sha,
		})
		if err != nil {
			t.Fatalf("download %s start: %v", tc.comp, err)
		}
		final := waitForTaskTerminal(t, mgr, task.TaskID, 5*time.Second)
		if final.Stage != StageReady {
			t.Fatalf("download %s failed: %+v", tc.comp, final)
		}
	}

	finalSnap := mgr.GetStatus()
	if finalSnap.Yingce.Status != StatusReady || !isPathInsideDir(finalSnap.Yingce.ActivePath, managedRoot) {
		t.Fatalf("expected managed yingce ready, got %+v", finalSnap.Yingce)
	}
	if finalSnap.LxMusic.Status != StatusReady || !isPathInsideDir(finalSnap.LxMusic.ActivePath, managedRoot) {
		t.Fatalf("expected managed lx-music ready, got %+v", finalSnap.LxMusic)
	}
	if finalSnap.LibVLC.Status != StatusReady || !isPathInsideDir(finalSnap.LibVLC.ActivePath, managedRoot) {
		t.Fatalf("expected managed libvlc ready, got %+v", finalSnap.LibVLC)
	}

	// 4. Real host detection sanity check (never fails even if not installed on CI)
	hostMgr, err := NewManager(ManagerOptions{
		RuntimeRoot:           filepath.Join(t.TempDir(), "runtimes"),
		StateDir:              filepath.Join(t.TempDir(), "state_host"),
		DisableLocalPortProbe: true,
	})
	if err != nil {
		t.Fatalf("NewManager(host external): %v", err)
	}
	hostSnap := hostMgr.GetStatus()
	t.Logf("Real host external detection: yingce=%s(%q) lx-music=%s(%q) libvlc=%s(%q)",
		hostSnap.Yingce.Status, hostSnap.Yingce.ActivePath,
		hostSnap.LxMusic.Status, hostSnap.LxMusic.ActivePath,
		hostSnap.LibVLC.Status, hostSnap.LibVLC.ActivePath)
}

func TestTTSPreflightPortsNoPatchFalsePositiveAndRealHostDetection(t *testing.T) {
	baseTmp := t.TempDir()

	// 1. Verify tools\tts-patches is STRICTLY rejected and never reported as TTS1 runtime!
	patchDir := filepath.Join(baseTmp, "tools", "tts-patches")
	if err := os.MkdirAll(patchDir, 0o755); err != nil {
		t.Fatalf("mkdir patchDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(patchDir, "webui.py"), []byte("# 26KB patch"), 0o644); err != nil {
		t.Fatalf("write patch webui.py: %v", err)
	}
	if _, ok := inspectTTSDirectory(ComponentTTS1, patchDir); ok {
		t.Fatalf("SECURITY/REGRESSION: tools\\tts-patches must NEVER be treated as a TTS1 runtime")
	}

	// 2. Synthetic complete TTS1 cache_bundle & incomplete directory -> complete directory MUST win!
	incompleteTTS1 := filepath.Join(baseTmp, "incomplete-tts1")
	_ = os.MkdirAll(incompleteTTS1, 0o755)
	_ = os.WriteFile(filepath.Join(incompleteTTS1, "webui.py"), []byte("# stub"), 0o644)

	completeTTS1 := filepath.Join(baseTmp, "complete-tts1")
	mustWrite := func(rel string, data []byte) {
		p := filepath.Join(completeTTS1, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	mustWrite(filepath.Join("tts-runtime", "venv", "python.exe"), []byte("PY"))
	mustWrite(filepath.Join("tts-runtime", "webui.py"), []byte("# webui"))
	mustWrite(filepath.Join("tts-models", "gpt.pth"), []byte("GPT"))
	mustWrite(filepath.Join("tts-models", "s2mel.pth"), []byte("S2MEL"))
	mustWrite(filepath.Join("tts-models", "qwen0.6bemo4-merge", "model.safetensors"), []byte("QWEN"))
	mustWrite(filepath.Join("tts-models", "bpe.model"), []byte("BPE"))
	mustWrite(filepath.Join("tts-models", "config.yaml"), []byte("cfg: 1"))
	mustWrite(filepath.Join("tts-models", "wav2vec2bert_stats.pt"), []byte("STATS"))
	for _, repo := range tts1RequiredHFRepos {
		mustWrite(filepath.Join("tts-hf-cache", repo, "snapshots", "main", "config.json"), []byte("{}"))
	}
	mustWrite(filepath.Join("wetext-fsts", "zh", "norm.fst"), []byte("FST"))

	// 3. Synthetic TTS2 portable_bundle with corrupted distlib vs healthy directory -> per-directory isolation!
	badTTS2 := filepath.Join(baseTmp, "bad-tts2")
	mustWriteAt := func(root, rel string, data []byte) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	mustWriteAt(badTTS2, filepath.Join("python", "python.exe"), []byte("PY"))
	mustWriteAt(badTTS2, filepath.Join("packages", "vox.py"), []byte("PKG"))
	mustWriteAt(badTTS2, filepath.Join("VoxCPM", "app.py"), []byte("APP"))
	mustWriteAt(badTTS2, filepath.Join("models", "VoxCPM2", "model.safetensors"), []byte("M"))
	mustWriteAt(badTTS2, filepath.Join("models", "VoxCPM2", "audiovae.pth"), []byte("V"))
	mustWriteAt(badTTS2, filepath.Join("models", "VoxCPM2", "config.json"), []byte("{}"))
	mustWriteAt(badTTS2, filepath.Join("python", "Lib", "site-packages", "pip", "_vendor", "distlib", "__init__.py"), []byte("__version__ = '0.4.0'"))
	mustWriteAt(badTTS2, filepath.Join("python", "Lib", "site-packages", "pip", "_vendor", "distlib", "t32.exe"), []byte("TAMPERED"))

	badRep := InspectTTS2Preflight(badTTS2)
	if badRep.IntegrityVerified || badRep.Complete {
		t.Fatalf("expected tampered distlib directory to fail integrity check, got %+v", badRep)
	}

	goodTTS2 := filepath.Join(baseTmp, "good-tts2")
	mustWriteAt(goodTTS2, filepath.Join("python", "python.exe"), []byte("PY"))
	mustWriteAt(goodTTS2, filepath.Join("packages", "vox.py"), []byte("PKG"))
	mustWriteAt(goodTTS2, filepath.Join("VoxCPM", "app.py"), []byte("APP"))
	mustWriteAt(goodTTS2, filepath.Join("models", "VoxCPM2", "model.safetensors"), []byte("M"))
	mustWriteAt(goodTTS2, filepath.Join("models", "VoxCPM2", "audiovae.pth"), []byte("V"))
	mustWriteAt(goodTTS2, filepath.Join("models", "VoxCPM2", "config.json"), []byte("{}"))

	goodRep := InspectTTS2Preflight(goodTTS2)
	if !goodRep.IntegrityVerified || !goodRep.Complete {
		t.Fatalf("expected healthy inference-only TTS2 directory to pass preflight, got %+v", goodRep)
	}

	mgr, err := NewManager(ManagerOptions{
		RuntimeRoot:             filepath.Join(baseTmp, "runtimes"),
		StateDir:                filepath.Join(baseTmp, "state"),
		ExtraTTSDirs:            []string{patchDir, incompleteTTS1, completeTTS1, badTTS2, goodTTS2},
		DisableSystemPathLookup: true,
		DisableCommonDirs:       true,
		DisableLocalPortProbe:   true,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	snap := mgr.GetStatus()
	tts1 := snap.Components[ComponentTTS1]
	tts2 := snap.Components[ComponentTTS2]
	if tts1.ActivePath != completeTTS1 || tts1.Preflight == nil || !tts1.Preflight.Complete {
		t.Fatalf("expected complete TTS1 to win over patch/incomplete dirs, got %+v", tts1)
	}
	if tts1.EndpointURL != "http://127.0.0.1:7860" {
		t.Fatalf("expected TTS1 default port 7860, got %q", tts1.EndpointURL)
	}
	if tts2.ActivePath != goodTTS2 || tts2.Preflight == nil || !tts2.Preflight.Complete {
		t.Fatalf("expected healthy TTS2 to win over tampered dir, got %+v", tts2)
	}
	if tts2.EndpointURL != "http://127.0.0.1:8808" {
		t.Fatalf("expected TTS2 default port 8808 (not 7861/9880), got %q", tts2.EndpointURL)
	}
	if DefaultTTSMaxExtractBytes < 32<<30 {
		t.Fatalf("expected TTS extract cap >= 32 GiB, got %d", DefaultTTSMaxExtractBytes)
	}

	// 4. Real host detection check: verify local host auto-discovers real TTS1/TTS2 and never reports tts-patches!
	hostMgr, err := NewManager(ManagerOptions{
		RuntimeRoot: filepath.Join(baseTmp, "host_runtimes"),
		StateDir:    filepath.Join(baseTmp, "host_state"),
	})
	if err != nil {
		t.Fatalf("NewManager(real host): %v", err)
	}
	hostSnap := hostMgr.GetStatus()
	h1 := hostSnap.Components[ComponentTTS1]
	h2 := hostSnap.Components[ComponentTTS2]
	t.Logf("Real host TTS1: status=%s active=%q endpoint=%q alive=%v complete=%v size=%.2fGB missing=%v",
		h1.Status, h1.ActivePath, h1.EndpointURL, h1.EndpointAlive,
		h1.Preflight != nil && h1.Preflight.Complete, h1.TotalSizeGB,
		func() []string {
			if h1.Preflight != nil {
				return h1.Preflight.MissingItems
			}
			return nil
		}())
	t.Logf("Real host TTS2: status=%s active=%q endpoint=%q alive=%v complete=%v integrity=%v size=%.2fGB missing=%v",
		h2.Status, h2.ActivePath, h2.EndpointURL, h2.EndpointAlive,
		h2.Preflight != nil && h2.Preflight.Complete,
		h2.Preflight != nil && h2.Preflight.IntegrityVerified,
		h2.TotalSizeGB,
		func() []string {
			if h2.Preflight != nil {
				return h2.Preflight.MissingItems
			}
			return nil
		}())
	if strings.Contains(strings.ToLower(h1.ActivePath), "tts-patches") {
		t.Fatalf("REGRESSION: real host TTS1 falsely matched tts-patches: %s", h1.ActivePath)
	}
}
