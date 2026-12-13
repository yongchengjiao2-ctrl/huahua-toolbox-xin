package usportal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestGoogleDesktopPollFlow(t *testing.T) {
	googleMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			if r.Form.Get("code") != "valid_google_code_2026" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "ya29.mock-access-token",
				"id_token":     "mock_id_token_ok",
			})
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer ya29.mock-access-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":            "google-sub-10001",
				"email":          "creator.huahua@gmail.com",
				"email_verified": true,
				"name":           "花花谷歌创作者",
				"picture":        "https://lh3.googleusercontent.com/a/mock",
			})
		case "/tokeninfo":
			tok := r.URL.Query().Get("id_token")
			switch tok {
			case "onetap_valid_jwt":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"aud":            "client-id-test.apps.googleusercontent.com",
					"iss":            "https://accounts.google.com",
					"sub":            "google-sub-10001",
					"email":          "creator.huahua@gmail.com",
					"email_verified": "true",
					"name":           "花花谷歌创作者",
					"picture":        "https://lh3.googleusercontent.com/a/mock",
				})
			case "onetap_wrong_aud":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"aud":            "evil-client.apps.googleusercontent.com",
					"iss":            "https://accounts.google.com",
					"sub":            "google-sub-99999",
					"email":          "attacker@gmail.com",
					"email_verified": "true",
				})
			case "onetap_unverified":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"aud":            "client-id-test.apps.googleusercontent.com",
					"iss":            "https://accounts.google.com",
					"sub":            "google-sub-88888",
					"email":          "unverified@gmail.com",
					"email_verified": "false",
				})
			default:
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error_description": "Invalid Value"})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer googleMock.Close()

	h := newTestHarness(t, func(c *Config) {
		c.GoogleClientID = "client-id-test.apps.googleusercontent.com"
		c.GoogleClientSecret = "client-secret-test"
		c.GoogleRedirectURI = "https://huahua-toolbox.duckdns.org/api/v1/portal/auth/google/callback"
		c.GoogleAuthURL = "https://accounts.google.com/o/oauth2/v2/auth"
		c.GoogleTokenURL = googleMock.URL + "/token"
		c.GoogleUserInfoURL = googleMock.URL + "/userinfo"
		c.GoogleTokenInfoURL = googleMock.URL + "/tokeninfo"
	})

	key := strings.Repeat("ab", 20)
	// 桌面端必须带合法 pollKey
	bad := httptest.NewRecorder()
	h.mux.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/portal/auth/google/start?mode=desktop&pollKey=zz", nil))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("bad pollKey should be rejected, got %d", bad.Code)
	}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/portal/auth/google/start?mode=desktop&pollKey="+key, nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	state := loc.Query().Get("state")

	// 授权前：pending
	_, p0 := h.doJSON(http.MethodGet, "/api/v1/portal/auth/oauth/poll?key="+key, nil, "")
	if p0["status"] != "pending" {
		t.Fatalf("expected pending, got %v", p0)
	}
	cb := httptest.NewRequest(http.MethodGet, "/api/v1/portal/auth/google/callback?code=valid_google_code_2026&state="+state, nil)
	cb.Header.Set("Accept", "text/html")
	cbRec := httptest.NewRecorder()
	h.mux.ServeHTTP(cbRec, cb)
	if cbRec.Code != http.StatusOK || strings.Contains(cbRec.Body.String(), "oauth_code=") {
		t.Fatalf("desktop callback must not leak the code into the page: %d", cbRec.Code)
	}
	if !strings.Contains(cbRec.Body.String(), "huahua-toolbox://login-complete") || !strings.Contains(cbRec.Body.String(), "打开花花工具箱") {
		t.Fatalf("desktop callback page must offer the open-app link")
	}
	if p := os.Getenv("HUAHUA_DUMP_DESKTOP_DONE_PAGE"); p != "" {
		_ = os.WriteFile(p, cbRec.Body.Bytes(), 0o644)
	}
	_, p1 := h.doJSON(http.MethodGet, "/api/v1/portal/auth/oauth/poll?key="+key, nil, "")
	code, _ := p1["code"].(string)
	if p1["status"] != "ok" || code == "" {
		t.Fatalf("expected ok+code, got %v", p1)
	}
	// 只能取一次
	_, p2 := h.doJSON(http.MethodGet, "/api/v1/portal/auth/oauth/poll?key="+key, nil, "")
	if p2["status"] != "pending" {
		t.Fatalf("code must be single-use, got %v", p2)
	}
	exRec, exOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/oauth/exchange", map[string]string{"code": code}, "")
	if exRec.Code != http.StatusOK || exOut["accessToken"] == "" {
		t.Fatalf("exchange: %d %v", exRec.Code, exOut)
	}
}
