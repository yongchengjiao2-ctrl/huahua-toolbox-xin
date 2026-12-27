package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"huahua-toolbox/core-engine/internal/auth"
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
	t.Cleanup(app.Shutdown)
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
	member, memberToken, err := app.Auth.SyncExternalUserAndIssueToken("", "huahua_pro", "花花会员", auth.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	resHTML, err := http.Get(srv.URL + "/yingce-canvas/canvas?embedded=1&hh_token=" + memberToken + "&hh_uid=" + member.ID + "&hh_uname=huahua_pro&hh_disp=花花会员&hh_role=member")
	if err != nil {
		t.Fatalf("GET /yingce-canvas/canvas failed: %v", err)
	}
	htmlBytes, _ := io.ReadAll(resHTML.Body)
	cookies := resHTML.Cookies()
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

	// 3. Concurrent 12-goroutine burst against /yingce-canvas/api/auth/session must NEVER return user=null or SQLITE_BUSY
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodGet, srv.URL+"/yingce-canvas/api/auth/session", nil)
			for _, ck := range cookies {
				req.AddCookie(ck)
			}
			resp, reqErr := http.DefaultClient.Do(req)
			if reqErr != nil {
				errs <- fmt.Errorf("goroutine %d request error: %w", idx, reqErr)
				return
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("goroutine %d status=%d body=%s", idx, resp.StatusCode, string(body))
				return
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
			if uErr := json.Unmarshal(body, &sessPayload); uErr != nil {
				errs <- fmt.Errorf("goroutine %d unmarshal: %w (%s)", idx, uErr, string(body))
				return
			}
			if sessPayload.Data.User == nil || sessPayload.Data.User["id"] == nil {
				errs <- fmt.Errorf("goroutine %d returned null user (would pop login dialog!): %s", idx, string(body))
				return
			}
			if sessPayload.Data.Features.WelcomeEnabled || sessPayload.Data.Features.CustomChannelsEnabled {
				errs <- fmt.Errorf("goroutine %d unexpected features: %s", idx, string(body))
				return
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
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
