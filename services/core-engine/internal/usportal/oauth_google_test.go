package usportal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdminOAuthConfigEncryptionRBACAndDynamicWeChat(t *testing.T) {
	h := newTestHarness(t, func(c *Config) {
		c.WeChatDevMock = false
	})

	// Login bootstrap admin
	_, admLogin := h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]string{
		"account":  "rootadmin",
		"password": "AdminPass#2026",
	}, "")
	adminTok := admLogin["accessToken"].(string)

	// Register regular member
	code := h.sendSMS("13800138991", "register")
	_, memReg := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "normal_oauth_mem",
		"password": "MemberPass#1",
		"phone":    "13800138991",
		"smsCode":  code,
	}, "")
	memberTok := memReg["accessToken"].(string)

	// 1. Strict RBAC: unauth -> 401, non-admin -> 403
	rec, _ := h.doJSON(http.MethodGet, "/api/v1/portal/admin/oauth-config", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth oauth-config, got %d", rec.Code)
	}
	rec, _ = h.doJSON(http.MethodGet, "/api/v1/portal/admin/oauth-config", nil, memberTok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 non-admin oauth-config, got %d", rec.Code)
	}

	// 2. Admin saves WeChat + Google OAuth credentials
	wxSecret := "wx_super_secret_value_2026"
	ggSecret := "GOCSPX-google-super-secret-2026"
	rec, saved := h.doJSON(http.MethodPut, "/api/v1/portal/admin/oauth-config", map[string]any{
		"wechat": map[string]any{
			"enabled":     true,
			"appId":       "wx9988776655443322",
			"appSecret":   wxSecret,
			"redirectUri": "https://huahua-toolbox.duckdns.org/api/v1/portal/auth/wechat/callback",
			"devMock":     false,
		},
		"google": map[string]any{
			"enabled":      true,
			"clientId":     "1234567890-abc.apps.googleusercontent.com",
			"clientSecret": ggSecret,
			"redirectUri":  "https://huahua-toolbox.duckdns.org/api/v1/portal/auth/google/callback",
		},
	}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin save oauth-config failed: %d %s", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	if strings.Contains(bodyStr, wxSecret) || strings.Contains(bodyStr, ggSecret) {
		t.Fatalf("admin oauth-config response MUST NEVER echo plaintext secrets!")
	}
	wxObj := saved["wechat"].(map[string]any)
	ggObj := saved["google"].(map[string]any)
	if wxObj["officialReady"] != true || wxObj["hasSecret"] != true {
		t.Fatalf("expected wechat officialReady & hasSecret, got %v", wxObj)
	}
	if ggObj["ready"] != true || ggObj["hasSecret"] != true {
		t.Fatalf("expected google ready & hasSecret, got %v", ggObj)
	}

	// 3. Verify secrets are encrypted at rest on disk (AES-256-GCM), never plaintext!
	rawDisk, err := os.ReadFile(filepath.Join(h.dir, "usportal_oauth_v6.json"))
	if err != nil {
		t.Fatalf("expected encrypted oauth file on disk: %v", err)
	}
	if strings.Contains(string(rawDisk), wxSecret) || strings.Contains(string(rawDisk), ggSecret) {
		t.Fatalf("plaintext secret leaked to usportal_oauth_v6.json!")
	}

	// 4. Updating non-secret field with empty secret preserves previously stored secrets
	rec, kept := h.doJSON(http.MethodPut, "/api/v1/portal/admin/oauth-config", map[string]any{
		"google": map[string]any{
			"enabled":      true,
			"clientId":     "1234567890-abc.apps.googleusercontent.com",
			"clientSecret": "",
		},
	}, adminTok)
	if rec.Code != http.StatusOK || kept["google"].(map[string]any)["hasSecret"] != true {
		t.Fatalf("expected empty secret update to preserve existing secret, got %d %v", rec.Code, kept)
	}

	// 5. Public site-info exposes enabled status + public Google clientId, ZERO secrets
	rec, siteInfo := h.doJSON(http.MethodGet, "/api/v1/portal/site-info", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("site-info failed: %d", rec.Code)
	}
	if siteInfo["googleEnabled"] != true || siteInfo["googleClientId"] != "1234567890-abc.apps.googleusercontent.com" {
		t.Fatalf("unexpected public site-info google fields: %v", siteInfo)
	}
	if siteInfo["wechatEnabled"] != true || siteInfo["wechatOfficialMode"] != true {
		t.Fatalf("unexpected public site-info wechat fields: %v", siteInfo)
	}
	if strings.Contains(rec.Body.String(), wxSecret) || strings.Contains(rec.Body.String(), ggSecret) {
		t.Fatalf("public site-info leaked OAuth secrets!")
	}

	// 6. Dynamic WeChat QR immediately switches to official mode & preserves sanitized returnTo=/website/
	rec, qrOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", map[string]string{
		"clientChannel": "web",
		"returnTo":      "/website/",
	}, "")
	if rec.Code != http.StatusOK || qrOut["mode"] != "official" {
		t.Fatalf("expected official mode after dynamic admin config, got %d %v", rec.Code, qrOut)
	}
	authURL := qrOut["authorizeUrl"].(string)
	if !strings.Contains(authURL, "appid=wx9988776655443322") || !strings.Contains(authURL, "huahua-toolbox.duckdns.org") {
		t.Fatalf("unexpected dynamic WeChat authorizeUrl: %s", authURL)
	}

	// 7. Reject open-redirect returnTo in WeChat QR
	rec, qrBad := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", map[string]string{
		"returnTo": "//evil.example.com/phish",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("qr create failed: %d", rec.Code)
	}
	sess, ok, _ := h.portalSvc.Store().GetWeChatSession(t.Context(), qrBad["state"].(string))
	if !ok || sess.ReturnTo != "/portal" {
		t.Fatalf("expected open-redirect returnTo to fall back to /portal, got %q", sess.ReturnTo)
	}
}

func TestGoogleOAuthCodeFlowAndOneTapLogin(t *testing.T) {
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

	// 1. Start Google OAuth flow (redirect to accounts.google.com with CSRF state)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/portal/auth/google/start?returnTo=/website/&mode=popup", nil)
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect on google/start, got %d %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	parsedLoc, err := url.Parse(loc)
	if err != nil || parsedLoc.Host != "accounts.google.com" {
		t.Fatalf("unexpected google authorize location: %s", loc)
	}
	state := parsedLoc.Query().Get("state")
	if len(state) != 64 {
		t.Fatalf("expected 64-char hex CSRF state, got %q", state)
	}

	// 2. Callback with invalid state -> rejected 400
	badRec, badOut := h.doJSON(http.MethodGet, "/api/v1/portal/auth/google/callback?code=valid_google_code_2026&state=forged_state&format=json", nil, "")
	if badRec.Code != http.StatusBadRequest || badOut["code"] != ErrCodeGoogleStateInvalid {
		t.Fatalf("expected 400 GOOGLE_STATE_INVALID, got %d %v", badRec.Code, badOut)
	}

	// 3. Valid browser callback -> HTML bridge containing single-use oauth_code (NO JWT in URL!)
	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/portal/auth/google/callback?code=valid_google_code_2026&state="+state, nil)
	cbReq.Header.Set("Accept", "text/html")
	cbRec := httptest.NewRecorder()
	h.mux.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusOK {
		t.Fatalf("expected 200 HTML bridge, got %d %s", cbRec.Code, cbRec.Body.String())
	}
	bridgeHTML := cbRec.Body.String()
	if !strings.Contains(bridgeHTML, "huahua:oauth:code") || !strings.Contains(bridgeHTML, "oauth_") {
		t.Fatalf("HTML bridge missing oauth_code handoff: %s", bridgeHTML)
	}
	// Extract oauth_code from ?oauth_code=...
	idx := strings.Index(bridgeHTML, "oauth_code=")
	if idx < 0 {
		t.Fatalf("missing oauth_code in bridge HTML")
	}
	rest := bridgeHTML[idx+len("oauth_code="):]
	endIdx := strings.IndexAny(rest, `&"'`)
	exchangeCode := rest[:endIdx]

	// 4. Exchange single-use oauth_code -> returns valid JWT + unified user + 100 welcome credits
	exRec, exOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/oauth/exchange", map[string]string{
		"code": exchangeCode,
	}, "")
	if exRec.Code != http.StatusOK {
		t.Fatalf("oauth/exchange failed: %d %s", exRec.Code, exRec.Body.String())
	}
	jwtTok, _ := exOut["accessToken"].(string)
	if jwtTok == "" {
		t.Fatalf("expected accessToken from oauth/exchange")
	}
	if _, authU, err := h.authSvc.AuthenticateToken(jwtTok); err != nil || authU == nil {
		t.Fatalf("Google-issued JWT failed core authSvc verification: %v", err)
	}
	userObj := exOut["user"].(map[string]any)
	firstUserID := userObj["id"].(string)
	if userObj["email"] != "creator.huahua@gmail.com" || userObj["googleBound"] != true {
		t.Fatalf("unexpected Google user view: %v", userObj)
	}

	// 5. Replaying same oauth_code MUST fail
	replayRec, replayOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/oauth/exchange", map[string]string{
		"code": exchangeCode,
	}, "")
	if replayRec.Code != http.StatusBadRequest || replayOut["code"] != ErrCodeOAuthCodeInvalid {
		t.Fatalf("expected replay oauth_code rejected, got %d %v", replayRec.Code, replayOut)
	}

	// 6. Google One-Tap security checks: wrong aud & unverified email rejected
	audRec, _ := h.doJSON(http.MethodPost, "/api/v1/portal/auth/google/onetap", map[string]string{
		"credential": "onetap_wrong_aud",
	}, "")
	if audRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong aud, got %d", audRec.Code)
	}
	unvRec, _ := h.doJSON(http.MethodPost, "/api/v1/portal/auth/google/onetap", map[string]string{
		"credential": "onetap_unverified",
	}, "")
	if unvRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on unverified email, got %d", unvRec.Code)
	}

	// 7. Valid One-Tap for same Google sub -> logs into SAME userId without duplicate account!
	otRec, otOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/google/onetap", map[string]string{
		"credential": "onetap_valid_jwt",
	}, "")
	if otRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid One-Tap, got %d %s", otRec.Code, otRec.Body.String())
	}
	if otOut["user"].(map[string]any)["id"].(string) != firstUserID {
		t.Fatalf("One-Tap created duplicate user instead of reusing %s: %v", firstUserID, otOut["user"])
	}
}
