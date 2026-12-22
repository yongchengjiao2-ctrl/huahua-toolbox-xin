package updater

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHH32ClientChecks(t *testing.T) {
	t.Setenv("HUAHUA_UPDATE_SERVER_URL", "")
	const body = "MZ-isolated-setup"
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	for _, fault := range []string{"version", "size", "link", "blocked"} {
		t.Run(fault, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/site/updates/check":
					if fault == "blocked" {
						w.WriteHeader(409)
						return
					}
					size := len(body)
					if fault == "size" {
						size++
					}
					linkVersion := "3.0.0"
					if fault == "link" {
						linkVersion = "4.0.0"
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"ok": true, "authoritative": true, "currentVersion": "2.0.0", "latestVersion": "3.0.0", "hasUpdate": true,
						"channel": "stable", "downloadMode": "local_file", "fileSizeBytes": size, "sha256": hash,
						"downloadUrl": "/setup?channel=stable&version=" + linkVersion + "&sha256=" + hash,
					})
				case "/setup":
					if fault == "version" {
						w.Header().Set("X-Huahua-Release-Version", "3.1.0")
					}
					_, _ = w.Write([]byte(body))
				default:
					t.Error("unexpected fallback", r.URL)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			t.Setenv("HUAHUA_GITHUB_RELEASE_API_URL", srv.URL+"/unexpected")
			mgr, err := NewManager(ManagerOptions{Mode: "local", DataDir: t.TempDir(), CurrentVersion: "2.0.0", EnableGitHubFallback: true, DefaultServerURL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			st, err := mgr.Check(context.Background(), CheckRequest{ServerURL: srv.URL})
			if fault == "blocked" || fault == "link" {
				if err == nil || st.HasUpdate || st.Release != nil {
					t.Fatal(st, err)
				}
				return
			}
			if err != nil || !st.HasUpdate {
				t.Fatal(st, err)
			}
			if _, err = mgr.StartDownload(context.Background(), DownloadRequest{}); err != nil {
				t.Fatal(err)
			}
			done := waitUntilTerminalState(t, mgr, 5*time.Second)
			if done.State != StateError || !strings.Contains(done.ErrorMessage, "不一致") {
				t.Fatal(done)
			}
		})
	}
}
