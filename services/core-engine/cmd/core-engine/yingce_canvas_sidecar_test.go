package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedYingceCanvasSPAAndSidecarSSO(t *testing.T) {
	webDir := filepath.Clean("../../../../apps/workspace-web")
	if _, err := os.Stat(filepath.Join(webDir, "yingce-canvas", "index.html")); err != nil {
		t.Fatalf("missing built yingce-canvas bundle at %s: %v", webDir, err)
	}

	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
		WebDir:  webDir,
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	defer func() {
		globalYingceSidecarMu.RLock()
		mgr := globalYingceSidecar
		globalYingceSidecarMu.RUnlock()
		if mgr != nil {
			mgr.mu.Lock()
			if mgr.cmd != nil && mgr.cmd.Process != nil {
				_ = mgr.cmd.Process.Kill()
				_, _ = mgr.cmd.Process.Wait()
			}
			mgr.mu.Unlock()
		}
	}()

	// 1. Direct SPA entry /yingce-canvas/canvas must serve 花花画布 HTML without intermediate redirect
	resHTML, err := http.Get(srv.URL + "/yingce-canvas/canvas?embedded=1")
	if err != nil {
		t.Fatalf("GET /yingce-canvas/canvas failed: %v", err)
	}
	htmlBytes, _ := io.ReadAll(resHTML.Body)
	_ = resHTML.Body.Close()
	if resHTML.StatusCode != http.StatusOK || !strings.Contains(string(htmlBytes), "<title>花花画布</title>") {
		t.Fatalf("unexpected /yingce-canvas/canvas response: status=%d len=%d", resHTML.StatusCode, len(htmlBytes))
	}

	// 2. Non-admin user channel mutation must be blocked with 403
	reqBlock, _ := http.NewRequest(http.MethodPost, srv.URL+"/yingce-canvas/api/channels", strings.NewReader(`{"name":"hack"}`))
	reqBlock.Header.Set("Content-Type", "application/json")
	resBlock, err := http.DefaultClient.Do(reqBlock)
	if err != nil {
		t.Fatalf("POST /yingce-canvas/api/channels failed: %v", err)
	}
	_ = resBlock.Body.Close()
	if resBlock.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for user channel mutation, got %d", resBlock.StatusCode)
	}

	// 3. SSO session & admin-synced official model catalog (runs against real sidecar when binary is present, or fallback)
	resSess, err := http.Get(srv.URL + "/yingce-canvas/api/auth/session")
	if err != nil {
		t.Fatalf("GET /yingce-canvas/api/auth/session failed: %v", err)
	}
	sessBody, _ := io.ReadAll(resSess.Body)
	_ = resSess.Body.Close()
	if resSess.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /yingce-canvas/api/auth/session, got %d: %s", resSess.StatusCode, string(sessBody))
	}
	var sessPayload struct {
		Data struct {
			User     map[string]any `json:"user"`
			Features struct {
				WelcomeEnabled        bool `json:"welcomeEnabled"`
				CustomChannelsEnabled bool `json:"customChannelsEnabled"`
			} `json:"features"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sessBody, &sessPayload); err != nil {
		t.Fatalf("unmarshal session response: %v (%s)", err, string(sessBody))
	}
	if sessPayload.Data.User == nil || sessPayload.Data.User["id"] == nil {
		t.Fatalf("expected auto-authenticated SSO user, got: %s", string(sessBody))
	}
	if sessPayload.Data.Features.WelcomeEnabled || sessPayload.Data.Features.CustomChannelsEnabled {
		t.Fatalf("expected welcomeEnabled=false and customChannelsEnabled=false, got: %s", string(sessBody))
	}

	if resolveYingceEngineBinary() != "" {
		resCat, err := http.Get(srv.URL + "/yingce-canvas/api/model-catalog")
		if err != nil {
			t.Fatalf("GET /yingce-canvas/api/model-catalog failed: %v", err)
		}
		catBody, _ := io.ReadAll(resCat.Body)
		_ = resCat.Body.Close()
		if resCat.StatusCode != http.StatusOK ||
			!strings.Contains(string(catBody), "CHANNEL_HUAHUA_OFFICIAL") ||
			!strings.Contains(string(catBody), "gpt-4.1") {
			t.Fatalf("expected synced CHANNEL_HUAHUA_OFFICIAL & gpt-4.1 in /model-catalog, got %d: %s", resCat.StatusCode, string(catBody))
		}
	}
}
