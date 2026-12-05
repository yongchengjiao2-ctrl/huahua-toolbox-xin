package usportal

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSMSPurposeAliasesAndLocalDevModeEcho(t *testing.T) {
	// 1. Local desktop mode without external SMS provider -> automatically returns devMode=true & devCode
	localH := newTestHarness(t, func(c *Config) {
		c.Mode = "local"
		c.SMSProvider = "local"
		c.SMSDevEcho = false
		c.SMSDisableDevEcho = false
	})

	purposes := []struct {
		purpose   string
		wantScene string
		phone     string
	}{
		{"login", SMSSceneLogin, "13911110001"},
		{"register", SMSSceneRegister, "13911110002"},
		{"wechat_bind", SMSSceneBindPhone, "13911110003"},
		{"phone_bind", SMSSceneBindPhone, "13911110004"},
	}
	for _, tc := range purposes {
		rec, out := localH.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
			"phone":   tc.phone,
			"purpose": tc.purpose,
		}, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("purpose=%s failed: HTTP %d %s", tc.purpose, rec.Code, rec.Body.String())
		}
		if out["scene"] != tc.wantScene || out["purpose"] != tc.purpose {
			t.Fatalf("purpose=%s unexpected scene/purpose: %v", tc.purpose, out)
		}
		if devMode, _ := out["devMode"].(bool); !devMode {
			t.Fatalf("local unconfigured mode expected devMode=true, got %v", out)
		}
		if code, _ := out["devCode"].(string); len(code) != 6 {
			t.Fatalf("local unconfigured mode expected 6-digit devCode, got %v", out)
		}
	}

	// 2. Explicit SMSDisableDevEcho=true suppresses devCode even in local mode
	lockedH := newTestHarness(t, func(c *Config) {
		c.Mode = "local"
		c.SMSProvider = "local"
		c.SMSDevEcho = true
		c.SMSDisableDevEcho = true
	})
	rec, out := lockedH.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone":   "13911110009",
		"purpose": "login",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("locked local SMS send failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, hasCode := out["devCode"]; hasCode {
		t.Fatalf("SMSDisableDevEcho=true MUST NOT echo devCode: %v", out)
	}
}

func TestSMSDirectLoginAutoRegisterAndCoreSessionBridge(t *testing.T) {
	h := newTestHarness(t, nil)

	var bridgeMu sync.Mutex
	var bridgeCalls []string
	h.portalSvc.SetCoreSessionBridge(func(phone, username, displayName string) (string, string, string, error) {
		bridgeMu.Lock()
		bridgeCalls = append(bridgeCalls, phone+"|"+username)
		bridgeMu.Unlock()
		if phone != "" {
			u, tok, err := h.authSvc.EnsurePersonalUserByPhone(phone, displayName, username)
			if err != nil {
				return "", "", "", err
			}
			return tok, u.ID, u.FriendCode, nil
		}
		if u, ok := h.authSvc.FindUser(username); ok {
			return "bridge_tok_" + u.ID, u.ID, u.FriendCode, nil
		}
		return "bridge_tok_fallback", "usr_bridge", "HH-BRIDGE", nil
	})

	// 1. Brand-new phone uses POST /api/v1/portal/auth/sms-login -> auto-creates personal account + returns coreToken/coreUserId/friendCode!
	rec, smsOut := h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone":   "13812345678",
		"purpose": "login",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("send login SMS failed: %d %s", rec.Code, rec.Body.String())
	}
	code1 := smsOut["devCode"].(string)

	rec, loginNew := h.doJSON(http.MethodPost, "/api/v1/portal/auth/sms-login", map[string]string{
		"phone":       "13812345678",
		"smsCode":     code1,
		"displayName": "短信一键创作者",
		"machineId":   "HHM-1234-5678-9012-3456",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("sms-login auto-register failed: %d %s", rec.Code, rec.Body.String())
	}
	if isNew, _ := loginNew["isNewUser"].(bool); !isNew {
		t.Fatalf("expected isNewUser=true on first sms-login, got %v", loginNew)
	}
	coreToken1, _ := loginNew["coreToken"].(string)
	coreUID1, _ := loginNew["coreUserId"].(string)
	friendCode1, _ := loginNew["friendCode"].(string)
	if coreToken1 == "" || coreUID1 == "" || !strings.HasPrefix(friendCode1, "HH-") {
		t.Fatalf("expected bridged coreToken/coreUserId/friendCode, got %v", loginNew)
	}
	// Core token MUST verify cleanly on core auth.Service!
	if _, authU, err := h.authSvc.AuthenticateToken(coreToken1); err != nil || authU.ID != coreUID1 {
		t.Fatalf("coreToken failed core auth.Service validation: err=%v user=%+v", err, authU)
	}

	// Reusing the same one-time SMS code MUST fail!
	rec, _ = h.doJSON(http.MethodPost, "/api/v1/portal/auth/sms-login", map[string]string{
		"phone":   "13812345678",
		"smsCode": code1,
	}, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected replay of used smsCode to fail with 400, got %d", rec.Code)
	}

	// 2. Existing phone uses POST /api/v1/portal/auth/sms-login -> logs into the SAME account (isNewUser=false)
	h.advance(65 * time.Second)
	code2 := h.sendSMS("13812345678", "login")
	rec, loginExisting := h.doJSON(http.MethodPost, "/api/v1/portal/auth/sms-login", map[string]string{
		"phone":   "13812345678",
		"smsCode": code2,
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("sms-login existing failed: %d %s", rec.Code, rec.Body.String())
	}
	if isNew, _ := loginExisting["isNewUser"].(bool); isNew {
		t.Fatalf("expected isNewUser=false on second sms-login, got %v", loginExisting)
	}
	if loginExisting["coreUserId"] != coreUID1 || loginExisting["friendCode"] != friendCode1 {
		t.Fatalf("expected same userId/friendCode on re-login: got %v vs (%s, %s)", loginExisting, coreUID1, friendCode1)
	}

	// 3. Verify Register, Login, WeChatBindPhone, and WeChatPoll ALL invoke bridge and return coreToken/coreUserId/friendCode!
	regCode := h.sendSMS("13822223333", "register")
	rec, regOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username":    "bridge_reg_user",
		"password":    "BridgePass#123",
		"phone":       "13822223333",
		"smsCode":     regCode,
		"displayName": "注册桥接测试",
	}, "")
	if rec.Code != http.StatusOK || regOut["coreToken"] == "" || regOut["coreUserId"] == "" || !strings.HasPrefix(regOut["friendCode"].(string), "HH-") {
		t.Fatalf("register missing bridged fields: %d %v", rec.Code, regOut)
	}

	rec, pwLogin := h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]string{
		"account":  "bridge_reg_user",
		"password": "BridgePass#123",
	}, "")
	if rec.Code != http.StatusOK || pwLogin["coreToken"] == "" || pwLogin["friendCode"] == "" {
		t.Fatalf("login missing bridged fields: %d %v", rec.Code, pwLogin)
	}

	// WeChat QR + bind-phone using purpose="wechat_bind"
	_, qr1 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	_, scan1 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":    qr1["state"].(string),
		"openId":   "wx_bridge_oid_01",
		"unionId":  "wx_bridge_uid_01",
		"nickname": "微信桥接号",
	}, "")
	rec, wxSMS := h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone":   "13833334444",
		"purpose": "wechat_bind",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("wechat_bind SMS failed: %d %s", rec.Code, rec.Body.String())
	}
	rec, wxBind := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/bind-phone", map[string]string{
		"bindToken": scan1["bindToken"].(string),
		"phone":     "13833334444",
		"smsCode":   wxSMS["devCode"].(string),
	}, "")
	if rec.Code != http.StatusOK || wxBind["coreToken"] == "" || wxBind["coreUserId"] == "" || !strings.HasPrefix(wxBind["friendCode"].(string), "HH-") {
		t.Fatalf("wechat bind-phone missing bridged fields: %d %v", rec.Code, wxBind)
	}

	// Second WeChat scan -> poll directly returns authenticated + bridged coreToken/coreUserId/friendCode!
	_, qr2 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	st2 := qr2["state"].(string)
	_, _ = h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":   st2,
		"openId":  "wx_bridge_oid_01",
		"unionId": "wx_bridge_uid_01",
	}, "")
	rec, poll2 := h.doJSON(http.MethodGet, "/api/v1/portal/auth/wechat/poll?state="+st2, nil, "")
	if rec.Code != http.StatusOK || poll2["status"] != WeChatStatusAuthenticated {
		t.Fatalf("wechat poll2 failed: %d %v", rec.Code, poll2)
	}
	if poll2["coreToken"] == "" || poll2["coreUserId"] == "" || !strings.HasPrefix(poll2["friendCode"].(string), "HH-") {
		t.Fatalf("wechat poll missing bridged fields: %v", poll2)
	}

	bridgeMu.Lock()
	totalCalls := len(bridgeCalls)
	bridgeMu.Unlock()
	if totalCalls < 6 {
		t.Fatalf("expected coreSessionBridge invoked across all auth endpoints (>=6), got %d (%v)", totalCalls, bridgeCalls)
	}
}
