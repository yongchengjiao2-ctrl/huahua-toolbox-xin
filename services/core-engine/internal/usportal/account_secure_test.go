package usportal

import (
	"net/http"
	"testing"
)

func TestSecureAccountBindsPhoneAndSetsPassword(t *testing.T) {
	h := newTestHarness(t, nil)
	rec, out := h.doJSON(http.MethodPost, "/api/v1/portal/auth/quick-register", map[string]any{
		"username": "gg_user01", "password": "Random#991", "displayName": "谷歌用户",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("quick-register: %d %s", rec.Code, rec.Body.String())
	}
	tok, _ := out["accessToken"].(string)
	if tok == "" {
		tok, _ = out["token"].(string)
	}
	if tok == "" {
		t.Fatalf("no token: %v", out)
	}

	// 缺验证码：拒绝
	rec, _ = h.doJSON(http.MethodPost, "/api/v1/portal/account/secure", map[string]any{
		"phone": "13900001234", "password": "MyPass123",
	}, tok)
	if rec.Code == http.StatusOK {
		t.Fatalf("expected failure without sms code")
	}
	// 未登录：拒绝
	rec, _ = h.doJSON(http.MethodPost, "/api/v1/portal/account/secure", map[string]any{"password": "MyPass123"}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	code := h.sendSMS("13900001234", "phone_bind")
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/account/secure", map[string]any{
		"phone": "13900001234", "smsCode": code, "password": "MyPass123",
	}, tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("secure: %d %s", rec.Code, rec.Body.String())
	}
	if nt, _ := out["token"].(string); nt == "" {
		t.Fatalf("expected fresh token: %v", out)
	}

	for _, acct := range []string{"13900001234", "gg_user01"} {
		rec, _ = h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]any{
			"account": acct, "password": "MyPass123",
		}, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("login with %s + new password: %d %s", acct, rec.Code, rec.Body.String())
		}
	}
	rec, _ = h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]any{
		"account": "gg_user01", "password": "Random#991",
	}, "")
	if rec.Code == http.StatusOK {
		t.Fatalf("old password should no longer work")
	}
}
