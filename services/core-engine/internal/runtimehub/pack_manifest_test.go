package runtimehub

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestRoughcutPackFromSplitManifest(t *testing.T) {
	root := t.TempDir()
	zipBytes, zipSHA := buildTestZip(t, map[string][]byte{
		"drama-roughcut/roughcut.py":           []byte("print('ok')"),
		"drama-roughcut/runtime/python.exe":    []byte("PY"),
		"drama-roughcut/models/paraformer.bin": []byte("MODEL-WEIGHTS-0123456789"),
	})
	cut := len(zipBytes) / 3
	p1, p2, p3 := zipBytes[:cut], zipBytes[cut:2*cut], zipBytes[2*cut:]
	parts := []map[string]any{
		{"name": "drama-roughcut.zip.001", "size": len(p1), "sha256": sha(p1)},
		{"name": "drama-roughcut.zip.002", "size": len(p2), "sha256": sha(p2)},
		{"name": "drama-roughcut.zip.003", "size": len(p3), "sha256": sha(p3)},
	}
	good, _ := json.Marshal(map[string]any{"name": "drama-roughcut.zip", "size": len(zipBytes), "sha256": zipSHA, "parts": parts})
	parts[1]["sha256"] = sha([]byte("tampered"))
	bad, _ := json.Marshal(map[string]any{"parts": parts})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rel/drama-roughcut.json":
			_, _ = w.Write(good)
		case "/rel/bad.json":
			_, _ = w.Write(bad)
		case "/rel/drama-roughcut.zip.001":
			_, _ = w.Write(p1)
		case "/rel/drama-roughcut.zip.002":
			_, _ = w.Write(p2)
		case "/rel/drama-roughcut.zip.003":
			_, _ = w.Write(p3)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr, err := NewManager(ManagerOptions{
		RuntimeRoot: root, StateDir: t.TempDir(),
		DisableSystemPathLookup: true, DisableCommonDirs: true, DisableLocalPortProbe: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := mgr.mirrorFor(ComponentRoughcut); got != DefaultRoughcutMirrorURL && os.Getenv("HUAHUA_ROUGHCUT_PACK_URL") == "" {
		t.Fatalf("default roughcut mirror = %q", got)
	}

	// A tampered part is rejected and nothing is installed.
	task, err := mgr.StartDownloadAndInstall(ComponentRoughcut, srv.URL+"/rel/bad.json")
	if err != nil {
		t.Fatal(err)
	}
	if fin := waitForTaskTerminal(t, mgr, task.TaskID, 10*time.Second); fin.Stage != StageFailed {
		t.Fatalf("tampered part: stage=%s err=%s", fin.Stage, fin.ErrorMessage)
	}

	// A missing manifest gives a clear error.
	task, _ = mgr.StartDownloadAndInstall(ComponentRoughcut, srv.URL+"/rel/missing.json")
	if fin := waitForTaskTerminal(t, mgr, task.TaskID, 10*time.Second); fin.Stage != StageFailed {
		t.Fatalf("missing manifest: stage=%s", fin.Stage)
	}

	task, _ = mgr.StartDownloadAndInstall(ComponentRoughcut, srv.URL+"/rel/drama-roughcut.json")
	fin := waitForTaskTerminal(t, mgr, task.TaskID, 10*time.Second)
	if fin.Stage != StageReady || !equalFoldHex(fin.ActualSHA256, zipSHA) || fin.DownloadedBytes != int64(len(zipBytes)) {
		t.Fatalf("split download: stage=%s err=%s sha=%s bytes=%d", fin.Stage, fin.ErrorMessage, fin.ActualSHA256, fin.DownloadedBytes)
	}
	if _, err := os.Stat(filepath.Join(fin.TargetDir, "roughcut.py")); err != nil {
		t.Fatalf("roughcut.py not installed: %v", err)
	}
	if st := mgr.GetStatus().Components[ComponentRoughcut]; st == nil || st.Status == StatusMissingNeedDownload {
		t.Fatalf("roughcut status after install: %+v", st)
	}
}

func equalFoldHex(a, b string) bool { return strings.EqualFold(a, b) }
