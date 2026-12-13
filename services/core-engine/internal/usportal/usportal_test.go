package usportal

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/payment"
)

type testHarness struct {
	t         *testing.T
	dir       string
	mu        sync.Mutex
	curTime   time.Time
	authSvc   *auth.Service
	memberEng *membership.Engine
	payGw     *payment.Gateway
	licEng    *licensing.Engine
	portalSvc *Service
	mux       *http.ServeMux
}

func newTestHarness(t *testing.T, customize func(*Config)) *testHarness {
	t.Helper()
	dir := t.TempDir()
	h := &testHarness{
		t:       t,
		dir:     dir,
		curTime: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
	}
	nowFn := func() time.Time {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.curTime
	}

	authSvc, err := auth.NewService(dir, "server")
	if err != nil {
		t.Fatalf("init auth: %v", err)
	}
	// Seed a real admin user so normal registered users default to RoleMember
	if _, err := authSvc.EnsureBootstrapAdmin("rootadmin", "AdminPass#2026"); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	memberEng, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("init membership: %v", err)
	}
	payGw, err := payment.NewGateway(dir, "server", memberEng, nil)
	if err != nil {
		t.Fatalf("init payment: %v", err)
	}
	_ = payGw.SetAllowSandboxInServer(true)

	licEng, err := licensing.NewEngine(licensing.Config{
		DataDir:    dir,
		AnchorDir:  filepath.Join(dir, "anchor"),
		Mode:       "server",
		Membership: memberEng,
		Now:        nowFn,
	})
	if err != nil {
		t.Fatalf("init licensing: %v", err)
	}

	cfg := Config{
		DataDir:       dir,
		Mode:          "server",
		PublicURL:     "https://us-test.huahua.example",
		DBDriver:      DBDriverLocalStore,
		SMSProvider:   "local",
		SMSDevEcho:    true,
		WeChatDevMock: true,
		Auth:          authSvc,
		Membership:    memberEng,
		Payment:       payGw,
		Licensing:     licEng,
		Now:           nowFn,
	}
	if customize != nil {
		customize(&cfg)
	}
	portalSvc, err := NewService(cfg)
	if err != nil {
		t.Fatalf("init usportal: %v", err)
	}
	mux := http.NewServeMux()
	portalSvc.RegisterRoutes(mux)

	h.authSvc = authSvc
	h.memberEng = memberEng
	h.payGw = payGw
	h.licEng = licEng
	h.portalSvc = portalSvc
	h.mux = mux
	return h
}

func (h *testHarness) advance(d time.Duration) {
	h.mu.Lock()
	h.curTime = h.curTime.Add(d)
	h.mu.Unlock()
}

func (h *testHarness) doJSON(method, path string, body any, token string) (*httptest.ResponseRecorder, map[string]any) {
	h.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.RemoteAddr = "203.0.113.10:54321"
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func (h *testHarness) sendSMS(phone, scene string) string {
	h.t.Helper()
	rec, out := h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone": phone,
		"scene": scene,
	}, "")
	if rec.Code != http.StatusOK {
		h.t.Fatalf("sendSMS(%s, %s) failed: HTTP %d body=%s", phone, scene, rec.Code, rec.Body.String())
	}
	code, _ := out["devCode"].(string)
	if len(code) != 6 {
		h.t.Fatalf("expected 6-digit devCode, got %q", code)
	}
	return code
}

func TestFreeRegisterSMSProtectionAndLogin(t *testing.T) {
	h := newTestHarness(t, nil)

	// 1. Invalid phone rejected
	rec, out := h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone": "12345",
		"scene": "register",
	}, "")
	if rec.Code != http.StatusBadRequest || out["code"] != ErrCodePhoneInvalid {
		t.Fatalf("expected 400 PHONE_INVALID, got %d %v", rec.Code, out)
	}

	// 2. Send valid SMS + verify 60s cooldown rate limiting
	code1 := h.sendSMS("13800138001", "register")
	h.advance(15 * time.Second)
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone": "13800138001",
		"scene": "register",
	}, "")
	if rec.Code != http.StatusTooManyRequests || out["code"] != ErrCodeSMSCooldown {
		t.Fatalf("expected 429 SMS_COOLDOWN within 60s, got %d %v", rec.Code, out)
	}

	// 3. Brute-force protection: 5 wrong attempts invalidate the SMS code permanently
	wrongCode := "000000"
	if code1 == wrongCode {
		wrongCode = "999999"
	}
	for i := 1; i <= 5; i++ {
		rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
			"username": "alice_creator",
			"password": "Password123!",
			"phone":    "13800138001",
			"smsCode":  wrongCode,
		}, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d: expected 400, got %d %v", i, rec.Code, out)
		}
		if i < 5 && out["code"] != ErrCodeSMSInvalid {
			t.Fatalf("attempt %d: expected SMS_CODE_INVALID, got %v", i, out["code"])
		}
		if i == 5 && out["code"] != ErrCodeSMSLocked {
			t.Fatalf("attempt 5: expected SMS_CODE_LOCKED, got %v", out["code"])
		}
	}
	// Even submitting the real original code1 after 5 failures must be rejected!
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "alice_creator",
		"password": "Password123!",
		"phone":    "13800138001",
		"smsCode":  code1,
	}, "")
	if rec.Code != http.StatusBadRequest || out["code"] != ErrCodeSMSLocked {
		t.Fatalf("expected locked code to stay invalid even with correct digits, got %d %v", rec.Code, out)
	}

	// 4. Advance past 60s cooldown, resend code, and register successfully
	h.advance(50 * time.Second)
	code2 := h.sendSMS("13800138001", "register")
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username":    "alice_creator",
		"password":    "Password123!",
		"phone":       "+86 138-0013-8001",
		"smsCode":     code2,
		"displayName": "爱丽丝创作者",
		"machineId":   "HHM-1111-2222-3333-4444",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 register, got %d %s", rec.Code, rec.Body.String())
	}
	token, _ := out["accessToken"].(string)
	if token == "" {
		t.Fatalf("expected non-empty accessToken")
	}

	// Verify account synced to core auth.Service so Windows desktop client can login directly!
	if authUser, _, err := h.authSvc.Login("alice_creator", "Password123!"); err != nil || authUser == nil {
		t.Fatalf("expected desktop authSvc.Login to succeed for portal-registered user: %v", err)
	}

	// 5. Duplicate phone blocked (even with +86 normalization)
	h.advance(65 * time.Second)
	dupCode := h.sendSMS("13800138001", "register")
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "alice_clone",
		"password": "Password123!",
		"phone":    "13800138001",
		"smsCode":  dupCode,
	}, "")
	if rec.Code != http.StatusConflict || out["code"] != ErrCodePhoneDuplicate {
		t.Fatalf("expected 409 PHONE_ALREADY_REGISTERED, got %d %v", rec.Code, out)
	}

	// 6. Duplicate username blocked (case-insensitive)
	otherCode := h.sendSMS("13800138002", "register")
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "ALICE_CREATOR",
		"password": "Password123!",
		"phone":    "13800138002",
		"smsCode":  otherCode,
	}, "")
	if rec.Code != http.StatusConflict || out["code"] != ErrCodeUsernameDuplicate {
		t.Fatalf("expected 409 USERNAME_ALREADY_EXISTS, got %d %v", rec.Code, out)
	}

	// 7. Login via phone + password AND via phone + SMS code
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]string{
		"account":  "13800138001",
		"password": "Password123!",
	}, "")
	if rec.Code != http.StatusOK || out["accessToken"] == "" {
		t.Fatalf("expected phone+password login OK, got %d %v", rec.Code, out)
	}
	h.advance(65 * time.Second)
	loginSMS := h.sendSMS("13800138001", "login")
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]string{
		"loginType": "sms",
		"phone":     "13800138001",
		"smsCode":   loginSMS,
	}, "")
	if rec.Code != http.StatusOK || out["accessToken"] == "" {
		t.Fatalf("expected phone+sms login OK, got %d %v", rec.Code, out)
	}
}

func TestSMSProductionDoesNotEchoPlainCode(t *testing.T) {
	h := newTestHarness(t, func(c *Config) {
		c.SMSDevEcho = false
	})
	rec, out := h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone": "13900139999",
		"scene": "register",
	}, "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d %s", rec.Code, rec.Body.String())
	}
	if _, hasCode := out["devCode"]; hasCode {
		t.Fatalf("production SMS response MUST NOT echo devCode: %v", out)
	}
	if _, hasHint := out["devHint"]; hasHint {
		t.Fatalf("production SMS response MUST NOT echo devHint: %v", out)
	}
}

func TestWeChatQRScanMandatoryPhoneBindAndRelogin(t *testing.T) {
	h := newTestHarness(t, nil)

	// 1. Generate QR session
	rec, qrOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", map[string]string{
		"clientChannel": "web",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("qr create failed: %d %s", rec.Code, rec.Body.String())
	}
	state, _ := qrOut["state"].(string)
	qrSvg, _ := qrOut["qrSvg"].(string)
	if len(state) != 64 || !strings.Contains(qrSvg, "<svg") || !strings.Contains(qrSvg, "<path") {
		t.Fatalf("invalid QR response: stateLen=%d svgPrefix=%q", len(state), qrSvg[:minInt(40, len(qrSvg))])
	}

	// 2. Initial poll -> pending
	rec, pollOut := h.doJSON(http.MethodGet, "/api/v1/portal/auth/wechat/poll?state="+state, nil, "")
	if rec.Code != http.StatusOK || pollOut["status"] != WeChatStatusPending {
		t.Fatalf("expected pending, got %d %v", rec.Code, pollOut)
	}

	// 3. Mock scan (scanned -> confirm -> need_bind_phone)
	rec, scanOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":  state,
		"action": "scan",
	}, "")
	if rec.Code != http.StatusOK || scanOut["status"] != WeChatStatusScanned {
		t.Fatalf("expected scanned, got %d %v", rec.Code, scanOut)
	}
	rec, _ = h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":     state,
		"action":    "confirm",
		"openId":    "wx_open_new_001",
		"unionId":   "wx_union_new_001",
		"nickname":  "花花导演",
		"avatarUrl": "https://cdn.example.com/avatar.png",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("mock confirm failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Poll -> MUST require phone binding with one-time bindToken and NO accessToken yet!
	rec, pollOut = h.doJSON(http.MethodGet, "/api/v1/portal/auth/wechat/poll?state="+state, nil, "")
	if rec.Code != http.StatusOK || pollOut["status"] != WeChatStatusNeedBindPhone {
		t.Fatalf("expected need_bind_phone, got %d %v", rec.Code, pollOut)
	}
	bindToken, _ := pollOut["bindToken"].(string)
	if bindToken == "" {
		t.Fatalf("expected non-empty bindToken")
	}
	if tok, _ := pollOut["accessToken"].(string); tok != "" {
		t.Fatalf("MUST NOT issue accessToken before phone binding!")
	}

	// 5. Complete mandatory phone binding for new phone -> creates official account + issues JWT
	smsCode := h.sendSMS("13700137001", "bind_phone")
	rec, bindOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/bind-phone", map[string]string{
		"bindToken": bindToken,
		"phone":     "13700137001",
		"smsCode":   smsCode,
		"password":  "WeChatPass#123",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("bind-phone failed: %d %s", rec.Code, rec.Body.String())
	}
	jwtTok, _ := bindOut["accessToken"].(string)
	if jwtTok == "" {
		t.Fatalf("expected valid JWT after bind-phone")
	}
	if _, authU, err := h.authSvc.AuthenticateToken(jwtTok); err != nil || authU == nil {
		t.Fatalf("issued JWT failed core authSvc verification: %v", err)
	}

	// 6. One-time bindToken replay MUST be rejected
	h.advance(65 * time.Second)
	smsCodeReplay := h.sendSMS("13700137009", "bind_phone")
	rec, replayOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/bind-phone", map[string]string{
		"bindToken": bindToken,
		"phone":     "13700137009",
		"smsCode":   smsCodeReplay,
	}, "")
	if rec.Code != http.StatusBadRequest || replayOut["code"] != ErrCodeBindTokenInvalid {
		t.Fatalf("expected bindToken replay rejected with 400, got %d %v", rec.Code, replayOut)
	}

	// 7. Second login with SAME WeChat identity -> directly authenticated without re-binding phone!
	rec, qr2 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	state2, _ := qr2["state"].(string)
	rec, login2 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":   state2,
		"action":  "confirm",
		"openId":  "wx_open_new_001",
		"unionId": "wx_union_new_001",
	}, "")
	if rec.Code != http.StatusOK || login2["status"] != WeChatStatusAuthenticated || login2["accessToken"] == "" {
		t.Fatalf("expected instant authenticated on second scan for bound WeChat, got %d %v", rec.Code, login2)
	}
}

func TestWeChatSmartMergeHijackBlockAndProdMockGuard(t *testing.T) {
	h := newTestHarness(t, nil)

	// 1. Register an existing user with phone 13600136001
	regCode := h.sendSMS("13600136001", "register")
	rec, regOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "bob_existing",
		"password": "BobPassword#1",
		"phone":    "13600136001",
		"smsCode":  regCode,
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("register bob failed: %d %s", rec.Code, rec.Body.String())
	}
	existingUserMap := regOut["user"].(map[string]any)
	existingUserID := existingUserMap["id"].(string)

	// 2. WeChat A scans and binds existing phone 13600136001 -> Smart Merge into SAME userId!
	_, qrA := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	_, scanA := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":    qrA["state"].(string),
		"openId":   "wx_open_A",
		"unionId":  "wx_union_A",
		"nickname": "微信A",
	}, "")
	h.advance(65 * time.Second)
	bindSmsA := h.sendSMS("13600136001", "bind_phone")
	rec, mergeOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/bind-phone", map[string]string{
		"bindToken": scanA["bindToken"].(string),
		"phone":     "13600136001",
		"smsCode":   bindSmsA,
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected smart merge 200, got %d %s", rec.Code, rec.Body.String())
	}
	if merged, _ := mergeOut["merged"].(bool); !merged {
		t.Fatalf("expected merged=true, got %v", mergeOut)
	}
	mergedUser := mergeOut["user"].(map[string]any)
	if mergedUser["id"].(string) != existingUserID {
		t.Fatalf("smart merge must keep original userId %s, got %s", existingUserID, mergedUser["id"])
	}

	// 3. WeChat B scans and tries to hijack phone 13600136001 (already bound to WeChat A) -> MUST return 409 PHONE_ALREADY_BOUND_WECHAT!
	_, qrB := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	_, scanB := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":    qrB["state"].(string),
		"openId":   "wx_open_B_attacker",
		"unionId":  "wx_union_B_attacker",
		"nickname": "盗绑微信B",
	}, "")
	h.advance(65 * time.Second)
	bindSmsB := h.sendSMS("13600136001", "bind_phone")
	rec, hijackOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/bind-phone", map[string]string{
		"bindToken": scanB["bindToken"].(string),
		"phone":     "13600136001",
		"smsCode":   bindSmsB,
	}, "")
	if rec.Code != http.StatusConflict || hijackOut["code"] != ErrCodePhoneAlreadyBoundWeChat {
		t.Fatalf("expected 409 PHONE_ALREADY_BOUND_WECHAT, got %d %v", rec.Code, hijackOut)
	}

	// 4. Production mode with WeChatDevMock=false MUST reject mock-scan with 403!
	prodH := newTestHarness(t, func(c *Config) {
		c.WeChatDevMock = false
	})
	_, qrProd := prodH.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	rec, prodOut := prodH.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":  qrProd["state"].(string),
		"openId": "attacker",
	}, "")
	if rec.Code != http.StatusForbidden || prodOut["code"] != ErrCodeWeChatMockDisabled {
		t.Fatalf("expected 403 WECHAT_MOCK_DISABLED in prod mode, got %d %v", rec.Code, prodOut)
	}
}

func TestWeChatOfficialOAuthCallbackFlow(t *testing.T) {
	wxServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/sns/oauth2/access_token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "wx_at_live_123",
				"openid":       "wx_official_oid_888",
				"unionid":      "wx_official_uid_888",
			})
		case "/sns/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"nickname":   "微信官方授权用户",
				"headimgurl": "https://wx.qlogo.cn/head.png",
				"unionid":    "wx_official_uid_888",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer wxServer.Close()

	h := newTestHarness(t, func(c *Config) {
		c.WeChatAppID = "wx_app_real_001"
		c.WeChatAppSecret = "wx_secret_real_001"
		c.WeChatRedirectURI = "https://us-test.huahua.example/api/v1/portal/auth/wechat/callback"
		c.WeChatAPIBase = wxServer.URL
		c.WeChatDevMock = false
	})

	rec, qrOut := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	if rec.Code != http.StatusOK || qrOut["mode"] != "official" {
		t.Fatalf("expected official QR mode, got %d %v", rec.Code, qrOut)
	}
	authURL, _ := qrOut["authorizeUrl"].(string)
	if !strings.HasPrefix(authURL, "https://open.weixin.qq.com/connect/qrconnect?") {
		t.Fatalf("unexpected official authorizeUrl: %s", authURL)
	}

	state := qrOut["state"].(string)
	rec, cbOut := h.doJSON(http.MethodGet, "/api/v1/portal/auth/wechat/callback?code=oauth_code_xyz&state="+state+"&format=json", nil, "")
	if rec.Code != http.StatusOK || cbOut["status"] != WeChatStatusNeedBindPhone || cbOut["bindToken"] == "" {
		t.Fatalf("expected need_bind_phone from official callback, got %d %v", rec.Code, cbOut)
	}
}

func TestDualEndCheckoutAndOrderIDORDefense(t *testing.T) {
	h := newTestHarness(t, nil)

	// Register User A and User B
	codeA := h.sendSMS("13500135001", "register")
	_, regA := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "payer_alice",
		"password": "Password#A",
		"phone":    "13500135001",
		"smsCode":  codeA,
	}, "")
	tokA := regA["accessToken"].(string)

	codeB := h.sendSMS("13500135002", "register")
	_, regB := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "snoop_bob",
		"password": "Password#B",
		"phone":    "13500135002",
		"smsCode":  codeB,
	}, "")
	tokB := regB["accessToken"].(string)

	// 1. Public catalog reachable
	rec, cat := h.doJSON(http.MethodGet, "/api/v1/portal/pay/catalog", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog failed: %d", rec.Code)
	}
	if prods, ok := cat["products"].([]any); !ok || len(prods) == 0 {
		t.Fatalf("expected non-empty products in catalog: %v", cat)
	}

	// 2. User A creates a WEB order
	rec, webOrd := h.doJSON(http.MethodPost, "/api/v1/portal/pay/create", map[string]string{
		"productId":     "pack_30",
		"channel":       payment.ProviderLocalSandbox,
		"clientChannel": "web",
	}, tokA)
	if rec.Code != http.StatusOK {
		t.Fatalf("web checkout failed: %d %s", rec.Code, rec.Body.String())
	}
	webOrderNo := webOrd["orderNo"].(string)
	webOrderID := webOrd["orderId"].(string)
	if webOrd["clientChannel"] != "web" || webOrd["amountCents"].(float64) != 3000 {
		t.Fatalf("unexpected web order fields: %v", webOrd)
	}

	// 3. User A creates a DESKTOP_APP order with machineId
	rec, appOrd := h.doJSON(http.MethodPost, "/api/v1/portal/pay/create", map[string]string{
		"productId":     "sub_pro_m",
		"channel":       payment.ProviderLocalSandbox,
		"clientChannel": "desktop_app",
		"machineId":     "HHM-AAAA-BBBB-CCCC-DDDD",
	}, tokA)
	if rec.Code != http.StatusOK || appOrd["clientChannel"] != "desktop_app" {
		t.Fatalf("desktop_app checkout failed: %d %v", rec.Code, appOrd)
	}

	// 4. Simulate payment confirmation & verify instant wallet credit sync
	if _, _, err := h.payGw.ConfirmLocalSandbox(webOrderID, true); err != nil {
		t.Fatalf("confirm sandbox order failed: %v", err)
	}
	rec, detailA := h.doJSON(http.MethodGet, "/api/v1/portal/pay/order?orderNo="+webOrderNo, nil, tokA)
	if rec.Code != http.StatusOK {
		t.Fatalf("user A query own order failed: %d %s", rec.Code, rec.Body.String())
	}
	ordObj := detailA["order"].(map[string]any)
	if ordObj["status"] != "credited" {
		t.Fatalf("expected credited order status, got %v", ordObj["status"])
	}
	wallet := detailA["wallet"].(map[string]any)
	// Initial 100 welcome points + 330 (300 + 30 bonus) = 430 points
	if wallet["totalPoints"].(float64) < 430 {
		t.Fatalf("expected synced totalPoints >= 430, got %v", wallet["totalPoints"])
	}

	// 5. Cross-user IDOR attack: User B MUST receive 403 ORDER_FORBIDDEN when inspecting User A's order!
	rec, snoopResp := h.doJSON(http.MethodGet, "/api/v1/portal/pay/order?orderNo="+webOrderNo, nil, tokB)
	if rec.Code != http.StatusForbidden || snoopResp["code"] != ErrCodeOrderForbidden {
		t.Fatalf("expected 403 ORDER_FORBIDDEN for cross-user order peek, got %d %v", rec.Code, snoopResp)
	}

	// 6. Paginated history includes both Web + Desktop App orders and supports channel filtering
	rec, listAll := h.doJSON(http.MethodGet, "/api/v1/portal/pay/orders?page=1&pageSize=10", nil, tokA)
	if rec.Code != http.StatusOK || listAll["total"].(float64) != 2 {
		t.Fatalf("expected 2 total orders for user A, got %d %v", rec.Code, listAll)
	}
	rec, listWeb := h.doJSON(http.MethodGet, "/api/v1/portal/pay/orders?clientChannel=web", nil, tokA)
	if rec.Code != http.StatusOK || listWeb["total"].(float64) != 1 {
		t.Fatalf("expected 1 web order for user A, got %d %v", rec.Code, listWeb)
	}
}

func TestPortalPagesAndAdminAccessControl(t *testing.T) {
	h := newTestHarness(t, nil)

	// 1. /portal storefront is publicly accessible (200 OK)
	req := httptest.NewRequest(http.MethodGet, "/portal", nil)
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected /portal 200 OK, got %d", rec.Code)
	}
	htmlBody := rec.Body.String()
	for _, kw := range []string{"开放自由注册", "微信扫码登录", "网页端统一收银台"} {
		if !strings.Contains(htmlBody, kw) {
			t.Fatalf("/portal HTML missing expected section %q", kw)
		}
	}

	// 2. /portal/admin without token -> 401 Unauthorized
	req = httptest.NewRequest(http.MethodGet, "/portal/admin", nil)
	rec = httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected /portal/admin unauthenticated 401, got %d", rec.Code)
	}

	// 3. /portal/admin and /api/v1/portal/admin/overview with normal member token -> 403 Forbidden
	codeM := h.sendSMS("13400134001", "register")
	_, regM := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "regular_member",
		"password": "MemberPass#1",
		"phone":    "13400134001",
		"smsCode":  codeM,
	}, "")
	memberTok := regM["accessToken"].(string)

	req = httptest.NewRequest(http.MethodGet, "/portal/admin", nil)
	req.Header.Set("Authorization", "Bearer "+memberTok)
	rec = httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected /portal/admin non-admin 403, got %d", rec.Code)
	}
	rec, _ = h.doJSON(http.MethodGet, "/api/v1/portal/admin/overview", nil, memberTok)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected admin overview non-admin 403, got %d", rec.Code)
	}

	// 4. Login as bootstrap admin -> /portal/admin & overview return 200 OK
	_, adminLogin := h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]string{
		"account":  "rootadmin",
		"password": "AdminPass#2026",
	}, "")
	adminTok, _ := adminLogin["accessToken"].(string)
	if adminTok == "" {
		t.Fatalf("admin login failed: %v", adminLogin)
	}

	req = httptest.NewRequest(http.MethodGet, "/portal/admin", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "美服建站管理后台") {
		t.Fatalf("expected /portal/admin 200 for admin, got %d", rec.Code)
	}

	rec, overview := h.doJSON(http.MethodGet, "/api/v1/portal/admin/overview", nil, adminTok)
	if rec.Code != http.StatusOK || overview["ok"] != true {
		t.Fatalf("expected admin overview 200, got %d %v", rec.Code, overview)
	}

	// Admin updates site config
	rec, upd := h.doJSON(http.MethodPut, "/api/v1/portal/admin/site-config", map[string]any{
		"siteName":     "花花工具箱 6.0 · 美西洛杉矶节点",
		"announcement": "已完成数据库与 HTTPS 联调",
		"filmSources":  `[{"Name":"测试","Url":"https://example.org/vod"}]`,
		"musicSources": "flower,lx,flower",
	}, adminTok)
	if rec.Code != http.StatusOK || upd["siteConfig"].(map[string]any)["siteName"] != "花花工具箱 6.0 · 美西洛杉矶节点" {
		t.Fatalf("admin site-config update failed: %d %v", rec.Code, upd)
	}
	_, public := h.doJSON(http.MethodGet, "/api/v1/portal/site-info", nil, "")
	sources := public["siteConfig"].(map[string]any)
	if sources["musicSources"] != "" || sources["filmSources"] != "" {
		t.Fatal(sources)
	}
	for _, invalid := range []map[string]any{{"musicSources": "evil.js"}, {"filmSources": `[{"Name":"测试","Url":"file:///bad"}]`}} {
		rec, _ = h.doJSON(http.MethodPut, "/api/v1/portal/admin/site-config", invalid, adminTok)
		if rec.Code != http.StatusBadRequest {
			t.Fatal(rec.Code)
		}
	}
}

func TestPersistenceReloadAndSQLHelpers(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	st1, err := NewLocalTransactionalStore(dir, DBDriverPostgres, "postgres://huahua:supersecret@db.us.example:5432/huahua", true, "offline", func() time.Time { return now })
	if err != nil {
		t.Fatalf("init store 1: %v", err)
	}
	if err := st1.CreateUser(t.Context(), &PortalUser{
		ID: "usr_persist_1", Username: "persist_u", DisplayName: "Persist", Phone: "13100131001", PhoneVerified: true, Role: "member", Status: "active", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}

	// Re-open from disk and ensure user & unique phone index survive restart
	st2, err := NewLocalTransactionalStore(dir, DBDriverLocalStore, "", false, "", func() time.Time { return now })
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	u, found, err := st2.GetUserByPhone(t.Context(), "13100131001")
	if err != nil || !found || u.ID != "usr_persist_1" {
		t.Fatalf("expected persisted user after reopen, found=%v err=%v", found, err)
	}
	if err := st2.CreateUser(t.Context(), &PortalUser{
		ID: "usr_persist_2", Username: "other_u", DisplayName: "Other", Phone: "13100131001", Role: "member", Status: "active", CreatedAt: now, UpdatedAt: now,
	}); err == nil {
		t.Fatalf("expected unique phone index to block duplicate after restart")
	}

	// Verify DSN masking & PostgreSQL placeholder rebinding
	masked := MaskDSN("postgres://huahua:TopSecret99@db.example.com:5432/app")
	if strings.Contains(masked, "TopSecret99") || !strings.Contains(masked, "huahua") {
		t.Fatalf("unexpected masked DSN: %s", masked)
	}
	pgAdp := &SQLStoreAdapter{logicalDriver: DBDriverPostgres}
	rebound := pgAdp.rebind("SELECT * FROM users WHERE username=? AND phone=?")
	if rebound != "SELECT * FROM users WHERE username=$1 AND phone=$2" {
		t.Fatalf("unexpected rebound SQL: %s", rebound)
	}
}

func TestUSServerDeploySuiteIntegrity(t *testing.T) {
	// Resolve repository root from services/core-engine/internal/usportal
	repoRoot := filepath.Clean(filepath.Join("..", "..", "..", ".."))
	usDir := filepath.Join(repoRoot, "deploy", "us-server")

	expectedTables := []string{
		"users",
		"user_oauth_bindings",
		"sms_verification_codes",
		"wechat_qr_sessions",
		"machines",
		"license_codes",
		"payment_orders",
		"wallet_ledger",
		"site_config",
	}

	sqlFiles := []string{
		filepath.Join(usDir, "migrations", "001_init_postgres.sql"),
		filepath.Join(usDir, "migrations", "001_init_mysql.sql"),
		filepath.Join(usDir, "migrations", "001_init_sqlite.sql"),
	}
	for _, f := range sqlFiles {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("missing SQL migration %s: %v", f, err)
		}
		text := string(raw)
		for _, tbl := range expectedTables {
			if !strings.Contains(text, "CREATE TABLE IF NOT EXISTS "+tbl) {
				t.Errorf("migration %s missing CREATE TABLE for %q", filepath.Base(f), tbl)
			}
		}
		for _, constraint := range []string{"uq_users_phone", "uq_oauth_provider_openid", "uq_oauth_provider_user", "uq_payment_orders_merchant_no"} {
			if !strings.Contains(text, constraint) {
				t.Errorf("migration %s missing unique constraint %q", filepath.Base(f), constraint)
			}
		}
	}

	composeRaw, err := os.ReadFile(filepath.Join(usDir, "docker-compose.us-server.yml"))
	if err != nil {
		t.Fatalf("missing docker-compose.us-server.yml: %v", err)
	}
	composeStr := string(composeRaw)
	for _, tok := range []string{"postgres:16-alpine", "001_init_postgres.sql", "huahua-server:", "caddy:2-alpine", "443:443/udp"} {
		if !strings.Contains(composeStr, tok) {
			t.Errorf("docker-compose.us-server.yml missing %q", tok)
		}
	}

	caddyRaw, err := os.ReadFile(filepath.Join(usDir, "Caddyfile"))
	if err != nil {
		t.Fatalf("missing Caddyfile: %v", err)
	}
	for _, tok := range []string{"protocols h1 h2 h3", "reverse_proxy huahua-server:8080", "/ws/*"} {
		if !strings.Contains(string(caddyRaw), tok) {
			t.Errorf("Caddyfile missing %q", tok)
		}
	}

	for _, rel := range []string{".env.us-server.example", "deploy-us.sh", "README_US_DEPLOY.md"} {
		raw, err := os.ReadFile(filepath.Join(usDir, rel))
		if err != nil || len(raw) < 200 {
			t.Fatalf("missing or incomplete deploy file %s: err=%v len=%d", rel, err, len(raw))
		}
	}
}

func TestSMSDailyLimitInternationalPhoneAndWebhookSignature(t *testing.T) {
	var receivedSig string
	var receivedBody []byte
	webhookSecret := "sms-webhook-hmac-secret-2026"
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedSig = r.Header.Get("X-Huahua-SMS-Signature")
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookSrv.Close()

	h := newTestHarness(t, func(c *Config) {
		c.SMSProvider = "webhook"
		c.SMSWebhookURL = hookSrv.URL
		c.SMSWebhookToken = webhookSecret
		c.SMSDevEcho = false
	})

	// Send to US E.164 international phone number + verify real HMAC-SHA256 webhook signature
	rec, out := h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone": "+14155552671",
		"scene": "register",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("E.164 SMS webhook send failed: %d %v", rec.Code, out)
	}
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	_, _ = mac.Write(receivedBody)
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if receivedSig == "" || receivedSig != expectedSig {
		t.Fatalf("webhook HMAC signature mismatch: got=%q want=%q", receivedSig, expectedSig)
	}

	// Verify daily phone limit (10/day) blocks 11th request even after 60s cooldowns
	for i := 1; i < smsDailyPhoneLimit; i++ {
		h.advance(65 * time.Second)
		r, o := h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
			"phone": "+14155552671",
			"scene": "register",
		}, "")
		if r.Code != http.StatusOK {
			t.Fatalf("send #%d should succeed, got %d %v", i+1, r.Code, o)
		}
	}
	h.advance(65 * time.Second)
	rec, out = h.doJSON(http.MethodPost, "/api/v1/portal/sms/send", map[string]string{
		"phone": "+14155552671",
		"scene": "register",
	}, "")
	if rec.Code != http.StatusTooManyRequests || out["code"] != ErrCodeSMSDailyLimit {
		t.Fatalf("expected 429 SMS_DAILY_LIMIT_EXCEEDED on 11th send, got %d %v", rec.Code, out)
	}
}

func TestWeChatSessionAndBindTokenExpiration(t *testing.T) {
	h := newTestHarness(t, nil)

	// 1. QR session expires after 180s
	_, qr1 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	st1 := qr1["state"].(string)
	h.advance(181 * time.Second)
	rec, poll1 := h.doJSON(http.MethodGet, "/api/v1/portal/auth/wechat/poll?state="+st1, nil, "")
	if rec.Code != http.StatusOK || poll1["status"] != WeChatStatusExpired {
		t.Fatalf("expected expired QR after 181s, got %d %v", rec.Code, poll1)
	}
	rec, scanExp := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":  st1,
		"openId": "wx_late",
	}, "")
	if rec.Code != http.StatusGone || scanExp["code"] != ErrCodeWeChatSessionExpired {
		t.Fatalf("expected 410 WECHAT_SESSION_EXPIRED, got %d %v", rec.Code, scanExp)
	}

	// 2. bindToken expires after 10 minutes
	_, qr2 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/qr", nil, "")
	_, scan2 := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/mock-scan", map[string]string{
		"state":  qr2["state"].(string),
		"openId": "wx_bind_timeout",
	}, "")
	bindTok := scan2["bindToken"].(string)
	h.advance(11 * time.Minute)
	sms := h.sendSMS("13300133001", "bind_phone")
	rec, bindExp := h.doJSON(http.MethodPost, "/api/v1/portal/auth/wechat/bind-phone", map[string]string{
		"bindToken": bindTok,
		"phone":     "13300133001",
		"smsCode":   sms,
	}, "")
	if rec.Code != http.StatusBadRequest || bindExp["code"] != ErrCodeBindTokenExpired {
		t.Fatalf("expected 400 BIND_TOKEN_EXPIRED after 11m, got %d %v", rec.Code, bindExp)
	}
}

func TestDeviceStatusAndConcurrentUniqueStoreSafety(t *testing.T) {
	h := newTestHarness(t, nil)

	// Unauthenticated device status -> 401
	rec, _ := h.doJSON(http.MethodGet, "/api/v1/portal/device/status", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated device status, got %d", rec.Code)
	}

	// Authenticated device status -> 200 OK with free quota info
	code := h.sendSMS("13200132001", "register")
	_, reg := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username":  "dev_user",
		"password":  "DevicePass#1",
		"phone":     "13200132001",
		"smsCode":   code,
		"machineId": "HHM-5555-6666-7777-8888",
	}, "")
	tok := reg["accessToken"].(string)
	rec, devOut := h.doJSON(http.MethodGet, "/api/v1/portal/device/status?machineId=HHM-5555-6666-7777-8888", nil, tok)
	if rec.Code != http.StatusOK || devOut["ok"] != true {
		t.Fatalf("expected 200 device status, got %d %v", rec.Code, devOut)
	}

	// Concurrent CreateUser with the SAME phone -> strictly 1 succeeds and all others rejected with conflict
	const workers = 8
	var wg sync.WaitGroup
	var okCount int
	var mu sync.Mutex
	now := time.Now()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := h.portalSvc.Store().CreateUser(t.Context(), &PortalUser{
				ID:          "usr_conc_" + randHex(4),
				Username:    "conc_user_" + randHex(4),
				DisplayName: "Concurrent",
				Phone:       "13299998888",
				Role:        "member",
				Status:      "active",
				CreatedAt:   now,
				UpdatedAt:   now,
			})
			if err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected exactly 1 concurrent user creation to succeed for unique phone, got %d", okCount)
	}
}

func TestQRCodeISO18004FormatInfoAndDarkModule(t *testing.T) {
	// ISO/IEC 18004 Annex C Table C.1 exact 15-bit format codewords for EC Level L (01), masks 0..7
	isoLevelLCodewords := []int{
		0x77C4, // mask 0: 111011111000100
		0x72F3, // mask 1: 111001011110011
		0x7DAA, // mask 2: 111110110101010
		0x789D, // mask 3: 111100010011101
		0x662F, // mask 4: 110011000101111
		0x6318, // mask 5: 110001100011000
		0x6C41, // mask 6: 110110001000001
		0x6976, // mask 7: 110100101110110
	}

	validSet := make(map[int]int, len(isoLevelLCodewords))
	for mask, want := range isoLevelLCodewords {
		got := qrFormatInfoBits(mask)
		if got != want {
			t.Fatalf("qrFormatInfoBits(mask=%d) = 0x%04X, want ISO standard 0x%04X", mask, got, want)
		}
		validSet[want] = mask
	}

	readTopLeftFormat := func(m [][]bool) int {
		bits := 0
		push := func(v bool) {
			bits <<= 1
			if v {
				bits |= 1
			}
		}
		// ISO/IEC 18004 Figure 25 MSB->LSB:
		// (8,0..5), (8,7), (8,8), (7,8), (5..0,8)
		for col := 0; col <= 5; col++ {
			push(m[8][col])
		}
		push(m[8][7])
		push(m[8][8])
		push(m[7][8])
		for row := 5; row >= 0; row-- {
			push(m[row][8])
		}
		return bits
	}

	readSplitFormat := func(m [][]bool) int {
		n := len(m)
		bits := 0
		push := func(v bool) {
			bits <<= 1
			if v {
				bits |= 1
			}
		}
		// ISO/IEC 18004 Figure 25 MSB->LSB:
		// (n-1..n-7, 8) [7 bits] + (8, n-8..n-1) [8 bits]
		for i := 0; i < 7; i++ {
			push(m[n-1-i][8])
		}
		for i := 0; i < 8; i++ {
			push(m[8][n-8+i])
		}
		return bits
	}

	hamming := func(a, b int) int {
		x := a ^ b
		cnt := 0
		for x != 0 {
			cnt += x & 1
			x >>= 1
		}
		return cnt
	}

	payloads := []string{
		"https://us.example.com/p",
		"https://us-test.huahua.example/portal?wechat_mock_state=" + strings.Repeat("a", 64),
		"https://open.weixin.qq.com/connect/qrconnect?appid=wx1234567890abcdef&redirect_uri=https%3A%2F%2Fus-test.huahua.example%2Fapi%2Fv1%2Fportal%2Fauth%2Fwechat%2Fcallback&response_type=code&scope=snsapi_login&state=" + strings.Repeat("b", 64) + "#wechat_redirect",
		"weixin://wxpay/bizpayurl?pr=HuahuaPay2026Test01",
	}

	for _, p := range payloads {
		m, ok := encodeQRCodeMatrix([]byte(p))
		if !ok {
			t.Fatalf("encodeQRCodeMatrix failed for len=%d", len(p))
		}
		n := len(m)
		// 1. Constant dark module at (row=n-8, col=8) MUST be true!
		if !m[n-8][8] {
			t.Fatalf("payload len=%d (size=%d): dark module m[%d][8] was overwritten to false!", len(p), n, n-8)
		}
		// 2. Timing patterns at (6,8) and (8,6) MUST remain dark (8%2==0 -> true)
		if !m[6][8] || !m[8][6] {
			t.Fatalf("payload len=%d: timing pattern corrupted at (6,8)=%v (8,6)=%v", len(p), m[6][8], m[8][6])
		}
		// 3. Top-left and split format strips MUST be identical and have Hamming distance 0 to ISO BCH(15,5) Level-L table!
		tl := readTopLeftFormat(m)
		sp := readSplitFormat(m)
		if tl != sp {
			t.Fatalf("payload len=%d: top-left format 0x%04X != split format 0x%04X", len(p), tl, sp)
		}
		if _, exact := validSet[tl]; !exact {
			minDist := 15
			for _, cw := range isoLevelLCodewords {
				if d := hamming(tl, cw); d < minDist {
					minDist = d
				}
			}
			t.Fatalf("payload len=%d: format bits 0x%04X not in ISO Level-L BCH(15,5) table (min Hamming distance=%d, expected 0)", len(p), tl, minDist)
		}
	}
}

func TestPortalSiteConfigURLValidationAndXSSDefenses(t *testing.T) {
	h := newTestHarness(t, nil)

	// Login as bootstrap admin
	_, adminLogin := h.doJSON(http.MethodPost, "/api/v1/portal/auth/login", map[string]string{
		"account":  "rootadmin",
		"password": "AdminPass#2026",
	}, "")
	adminTok := adminLogin["accessToken"].(string)

	// 1. Reject dangerous URL schemes in downloadWinUrl / downloadMacUrl
	badURLs := []string{
		"javascript:alert(document.cookie)",
		"JAVASCRIPT:void(0)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"//evil.example.com/malware.exe",
	}
	for _, bad := range badURLs {
		rec, out := h.doJSON(http.MethodPut, "/api/v1/portal/admin/site-config", map[string]any{
			"downloadWinUrl": bad,
		}, adminTok)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting malicious downloadWinUrl %q, got %d %v", bad, rec.Code, out)
		}
		rec, out = h.doJSON(http.MethodPut, "/api/v1/portal/admin/site-config", map[string]any{
			"downloadMacUrl": bad,
		}, adminTok)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting malicious downloadMacUrl %q, got %d %v", bad, rec.Code, out)
		}
	}

	// 2. Allow https://, http://, and single-slash relative path
	rec, out := h.doJSON(http.MethodPut, "/api/v1/portal/admin/site-config", map[string]any{
		"downloadWinUrl": "https://cdn.huahua.example/Huahua-6.0-win64.exe",
		"downloadMacUrl": "/downloads/Huahua-6.0-mac.dmg",
	}, adminTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid URLs, got %d %v", rec.Code, out)
	}

	// 3. Inspect /portal and /portal/admin HTML for escHtml, safeHref, sandboxed QR <img>, OAuth redirect takeover, and timer cleanup
	req := httptest.NewRequest(http.MethodGet, "/portal", nil)
	rRec := httptest.NewRecorder()
	h.mux.ServeHTTP(rRec, req)
	frontHTML := rRec.Body.String()
	for _, mustHave := range []string{"function escHtml", "function safeHref", "function renderQrImg", "data:image/svg+xml;charset=utf-8,", "params.get('wechat_state')", "stopWxPoll()", "stopPayPoll()"} {
		if !strings.Contains(frontHTML, mustHave) {
			t.Errorf("/portal HTML missing security/reliability guard %q", mustHave)
		}
	}
	if strings.Contains(frontHTML, ".innerHTML = data.qrSvg") {
		t.Errorf("/portal HTML must never inject raw qrSvg into innerHTML")
	}

	reqAdm := httptest.NewRequest(http.MethodGet, "/portal/admin", nil)
	reqAdm.Header.Set("Authorization", "Bearer "+adminTok)
	aRec := httptest.NewRecorder()
	h.mux.ServeHTTP(aRec, reqAdm)
	adminHTML := aRec.Body.String()
	if !strings.Contains(adminHTML, "function escHtml") || !strings.Contains(adminHTML, "escHtml(u.wechatNickname") {
		t.Errorf("/portal/admin HTML missing escHtml XSS protection on user rows")
	}

	// 4. Verify deploy-us.sh S2S weak secret guard & MySQL 8 strict-mode schema compatibility
	repoRoot := filepath.Clean(filepath.Join("..", "..", "..", ".."))
	usDir := filepath.Join(repoRoot, "deploy", "us-server")
	shRaw, err := os.ReadFile(filepath.Join(usDir, "deploy-us.sh"))
	if err != nil {
		t.Fatalf("read deploy-us.sh: %v", err)
	}
	if !strings.Contains(string(shRaw), "HUAHUA_S2S_APP_SECRET") || !strings.Contains(string(shRaw), "-lt 16") {
		t.Errorf("deploy-us.sh missing HUAHUA_S2S_APP_SECRET weak secret validation")
	}
	mysqlRaw, err := os.ReadFile(filepath.Join(usDir, "migrations", "001_init_mysql.sql"))
	if err != nil {
		t.Fatalf("read 001_init_mysql.sql: %v", err)
	}
	mysqlSQL := string(mysqlRaw)
	if strings.Contains(mysqlSQL, "TEXT         NOT NULL") || strings.Contains(mysqlSQL, "TEXT NOT NULL") {
		t.Errorf("001_init_mysql.sql still contains strict-mode-incompatible TEXT NOT NULL column without default")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestSMSAdminGateway(t *testing.T) {
	h := newTestHarness(t, nil)
	const path = "/api/v1/portal/admin/sms-config"
	if r, _ := h.doJSON("GET", path, nil, ""); r.Code != 401 {
		t.Fatal(r.Code)
	}
	_, login := h.doJSON("POST", "/api/v1/portal/auth/login", map[string]string{"account": "rootadmin", "password": "AdminPass#2026"}, "")
	tok, _ := login["accessToken"].(string)
	req := map[string]string{"url": "http://example.org", "token": "private-test-token"}
	if r, _ := h.doJSON("PUT", path, req, tok); r.Code != 400 {
		t.Fatal(r.Code)
	}
	req["url"] = "https://sms.example.org/send"
	r, out := h.doJSON("PUT", path, req, tok)
	if r.Code != 200 || out["configured"] != true || strings.Contains(r.Body.String(), req["token"]) {
		t.Fatal(r.Code)
	}
	raw, err := os.ReadFile(h.portalSvc.smsPath())
	if err != nil || bytes.Contains(raw, []byte(req["token"])) {
		t.Fatal("storage")
	}
	req["token"] = ""
	if r, _ := h.doJSON("PUT", path, req, tok); r.Code != 200 {
		t.Fatal(r.Code)
	}
	reloaded := &Service{cfg: h.portalSvc.cfg, oauthCfg: h.portalSvc.oauthCfg}
	if reloaded.loadSMS() != nil || reloaded.smsConfig().SMSWebhookToken != "private-test-token" || shouldEchoSMSDevCode(reloaded.smsConfig()) {
		t.Fatal("reload")
	}
	req["url"] = "https://new.example.org/send"
	if r, _ := h.doJSON("PUT", path, req, tok); r.Code != 400 {
		t.Fatal(r.Code)
	}
	if r, out := h.doJSON("PUT", path, map[string]bool{"reset": true}, tok); r.Code != 200 || out["configured"] != false {
		t.Fatal("reset")
	}
}
