package siteadmin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
)

// =============================================================================
// Shared Test Harness (Real auth.Service + Controlled Clock + Mux)
// =============================================================================

type testHarness struct {
	t             *testing.T
	dir           string
	installerFile string
	installerBody []byte
	authSvc       *auth.Service
	svc           *Service
	mux           *http.ServeMux
	nowMu         sync.Mutex
	curTime       time.Time
	adminToken    string
	memberToken   string
	memberUser    *auth.UserAccount
	actionLogMu   sync.Mutex
	actionLogs    []string
}

func newTestHarness(t *testing.T) *testHarness {
	t.Helper()
	dir := t.TempDir()

	installerBody := []byte("MZ-HUAHUA-TOOLBOX-6.0.0-INSTALLER-PAYLOAD-VERIFIED-BINARY")
	installerPath := filepath.Join(dir, "HuahuaToolbox-Setup-6.0.0-x64.exe")
	if err := os.WriteFile(installerPath, installerBody, 0o644); err != nil {
		t.Fatalf("write test installer: %v", err)
	}

	authSvc, err := auth.NewService(dir, "server")
	if err != nil {
		t.Fatalf("init auth.Service: %v", err)
	}
	if _, err := authSvc.EnsureBootstrapAdmin("rootadmin", "Admin#2026!"); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	_, adminTok, err := authSvc.Login("rootadmin", "Admin#2026!")
	if err != nil {
		t.Fatalf("login admin: %v", err)
	}
	memberAcc, memberTok, err := authSvc.Register("alice_creator", "Creator#2026", "Alice Creator")
	if err != nil {
		t.Fatalf("register member: %v", err)
	}

	h := &testHarness{
		t:             t,
		dir:           dir,
		installerFile: installerPath,
		installerBody: installerBody,
		authSvc:       authSvc,
		curTime:       time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
		adminToken:    adminTok,
		memberToken:   memberTok,
		memberUser:    memberAcc,
	}

	svc, err := NewService(Config{
		DataDir: dir,
		Now:     h.now,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h.svc = svc
	h.mux = http.NewServeMux()
	svc.RegisterRoutes(h.mux, RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			u, err := authSvc.AuthenticateRequest(r)
			if err != nil || u == nil {
				writeSiteErr(w, newSiteError(http.StatusUnauthorized, ErrCodeUnauthorized, "请先登录统一账号", nil))
				return "", "", "", false
			}
			return u.ID, u.Username, string(u.Role), true
		},
		RequireAdmin: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			u, err := authSvc.AuthenticateRequest(r)
			if err != nil || u == nil {
				writeSiteErr(w, newSiteError(http.StatusUnauthorized, ErrCodeUnauthorized, "未登录或令牌已失效", nil))
				return "", "", false
			}
			if u.Role != auth.RoleAdmin {
				writeSiteErr(w, newSiteError(http.StatusForbidden, ErrCodeForbidden, "需要管理员权限", nil))
				return "", "", false
			}
			return u.ID, u.Username, true
		},
		OptionalAuth: func(r *http.Request) (string, string, string, bool) {
			u, err := authSvc.AuthenticateRequest(r)
			if err != nil || u == nil {
				return "", "", "", false
			}
			return u.ID, u.Username, string(u.Role), true
		},
		OnUserAction: func(userID, action, reason string) error {
			h.actionLogMu.Lock()
			h.actionLogs = append(h.actionLogs, userID+":"+action)
			h.actionLogMu.Unlock()
			switch action {
			case ActionRevokeSessions:
				_, err := authSvc.RevokeUser(userID, reason, "rotate_token")
				return err
			case ActionBan:
				_, err := authSvc.RevokeUser(userID, reason, "disable")
				return err
			case ActionUnban:
				_, err := authSvc.RevokeUser(userID, reason, "restore")
				return err
			default:
				return nil
			}
		},
		StatsProvider: func() ExternalOverviewStats {
			return ExternalOverviewStats{
				TotalRegisteredUsers: len(authSvc.ListUsers()),
				ActiveUsers:          len(authSvc.ListUsers()),
				BoundMachines:        12,
				FrozenMachines:       1,
				TotalLicenseCodes:    50,
				ActivatedLicenses:    11,
				TotalOrders:          9,
				TotalRevenueCents:    99800,
			}
		},
		LocalInstallerPath: installerPath,
	})
	return h
}

func (h *testHarness) now() time.Time {
	h.nowMu.Lock()
	defer h.nowMu.Unlock()
	return h.curTime
}

func (h *testHarness) advance(d time.Duration) {
	h.nowMu.Lock()
	h.curTime = h.curTime.Add(d)
	h.nowMu.Unlock()
}

func (h *testHarness) doReq(method, target, token, remoteIP string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if remoteIP != "" {
		req.RemoteAddr = remoteIP + ":54321"
	} else {
		req.RemoteAddr = "203.0.113.10:54321"
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	return rec
}

// =============================================================================
// Test 1: Login Audit Recording, Filtering & Admin User Risk Actions (Auth Linkage)
// =============================================================================

func TestLoginAuditAndAdminUserOperations(t *testing.T) {
	h := newTestHarness(t)
	uid := h.memberUser.ID

	_, err := h.svc.RecordLoginEvent(LoginAuditEvent{
		UserID:        uid,
		Username:      "alice_creator",
		Phone:         "13800138000",
		Method:        LoginMethodPassword,
		ClientSurface: SurfaceWebsite,
		IP:            "198.51.100.11",
		UserAgent:     "Chrome/130",
		MachineID:     "HHM-1111-2222-3333-4444",
		HumanVerified: true,
		Success:       true,
	})
	if err != nil {
		t.Fatalf("RecordLoginEvent #1: %v", err)
	}
	_, err = h.svc.RecordLoginEvent(LoginAuditEvent{
		UserID:        uid,
		Username:      "alice_creator",
		Method:        LoginMethodWeChatQR,
		ClientSurface: SurfaceDesktopApp,
		IP:            "198.51.100.22",
		MachineID:     "HHM-AAAA-BBBB-CCCC-DDDD",
		IsBotSuspect:  true,
		RiskReason:    "异常高频登录",
		Success:       false,
		FailureReason: "密码错误",
	})
	if err != nil {
		t.Fatalf("RecordLoginEvent #2: %v", err)
	}

	// Query filtered logs via HTTP Admin API
	rec := h.doReq(http.MethodGet, "/api/v1/site-admin/login-logs?username=alice&onlyFailed=true&onlyBotSuspect=true", h.adminToken, "", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var logResp struct {
		OK    bool              `json:"ok"`
		Total int               `json:"total"`
		Items []LoginAuditEvent `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &logResp); err != nil {
		t.Fatalf("unmarshal login-logs: %v", err)
	}
	if !logResp.OK || logResp.Total != 1 || len(logResp.Items) != 1 || logResp.Items[0].ClientSurface != SurfaceDesktopApp {
		t.Fatalf("unexpected filtered login logs: %+v", logResp)
	}

	// Admin kicks user offline (revoke_sessions) -> MUST invalidate existing auth.Service JWT!
	oldTok := h.memberToken
	actRec := h.doReq(http.MethodPost, "/api/v1/site-admin/users/action", h.adminToken, "", AdminUserActionRequest{
		UserID:   uid,
		Username: "alice_creator",
		Action:   ActionRevokeSessions,
		Reason:   "疑似凭证泄露强制踢下线",
	}, nil)
	if actRec.Code != http.StatusOK {
		t.Fatalf("revoke_sessions failed: %d %s", actRec.Code, actRec.Body.String())
	}
	if _, _, authErr := h.authSvc.AuthenticateToken(oldTok); authErr == nil {
		t.Fatalf("expected old JWT to be invalidated immediately after revoke_sessions")
	}

	// Admin marks user as bot -> IsUserBlockedOrBot must report IsBot & Blocked
	botRec := h.doReq(http.MethodPost, "/api/v1/site-admin/users/action", h.adminToken, "", AdminUserActionRequest{
		UserID: uid,
		Action: ActionMarkBot,
		Reason: "人工审核确认为脚本号",
	}, nil)
	if botRec.Code != http.StatusOK {
		t.Fatalf("mark_bot failed: %d %s", botRec.Code, botRec.Body.String())
	}
	chk := h.svc.IsUserBlockedOrBot(uid, "198.51.100.11")
	if !chk.IsBot || !chk.Blocked {
		t.Fatalf("expected user to be blocked as bot, got %+v", chk)
	}

	// Admin unmarks bot & forces human check
	_, err = h.svc.AdminOperateUser(AdminUserActionRequest{UserID: uid, Action: ActionUnmarkBot, Reason: "误报解除"})
	if err != nil {
		t.Fatalf("unmark_bot: %v", err)
	}
	_, err = h.svc.AdminOperateUser(AdminUserActionRequest{UserID: uid, Action: ActionForceHumanCheck, Reason: "下次操作需真人验证"})
	if err != nil {
		t.Fatalf("force_human_check: %v", err)
	}
	chk = h.svc.IsUserBlockedOrBot(uid, "198.51.100.11")
	if chk.Blocked || chk.IsBot || !chk.ForceHumanCheck {
		t.Fatalf("expected unblocked with ForceHumanCheck=true, got %+v", chk)
	}

	// Admin bans user -> auth.Service Login must fail & IsUserBlockedOrBot returns IsBanned
	_, err = h.svc.AdminOperateUser(AdminUserActionRequest{UserID: uid, Action: ActionBan, Reason: "违规封号"})
	if err != nil {
		t.Fatalf("ban: %v", err)
	}
	if _, _, loginErr := h.authSvc.Login("alice_creator", "Creator#2026"); loginErr == nil {
		t.Fatalf("expected banned user login to fail in auth.Service")
	}
	if banChk := h.svc.IsUserBlockedOrBot(uid, "198.51.100.11"); !banChk.Blocked || !banChk.IsBanned {
		t.Fatalf("expected IsBanned=true, got %+v", banChk)
	}

	// Admin unbans user -> auth.Service Login succeeds again
	_, err = h.svc.AdminOperateUser(AdminUserActionRequest{UserID: uid, Action: ActionUnban, Reason: "申诉解封"})
	if err != nil {
		t.Fatalf("unban: %v", err)
	}
	if _, _, loginErr := h.authSvc.Login("alice_creator", "Creator#2026"); loginErr != nil {
		t.Fatalf("expected unbanned user login to succeed, got %v", loginErr)
	}
}

// =============================================================================
// Test 2: Payment Destinations CRUD, Default Exclusivity, AES-GCM & ****** Masking
// =============================================================================

func TestPaymentDestinationsCRUDDefaultExclusivityAndAESGCM(t *testing.T) {
	h := newTestHarness(t)
	secretVal1 := "SUPER-SECRET-ALIPAY-PRIVATE-KEY-99887766"
	secretVal2 := "WECHAT-APIV3-SECRET-KEY-XYZ123456"

	// Create Alipay Dest #1 (default=true)
	rec1 := h.doReq(http.MethodPost, "/api/v1/site-admin/payment-destinations", h.adminToken, "", map[string]any{
		"channel":          ChannelAlipay,
		"label":            "主营对公支付宝账户",
		"beneficiaryName":  "花花数字科技工作室",
		"accountMasked":    "hua***@studio.com",
		"settlementTarget": "招商银行对公基本户尾号6618",
		"merchantId":       "2088123456789012",
		"notifyUrl":        "https://api.huahua.example/api/v1/payment/notify/alipay",
		"environment":      EnvProduction,
		"isDefault":        true,
		"enabled":          true,
		"secretConfig": map[string]string{
			"appPrivateKey": secretVal1,
			"alipayPubKey":  "ALIPAY-PUB-KEY-001",
		},
	}, nil)
	if rec1.Code != http.StatusOK {
		t.Fatalf("create dest #1 failed: %d %s", rec1.Code, rec1.Body.String())
	}
	if strings.Contains(rec1.Body.String(), secretVal1) {
		t.Fatalf("SECURITY VIOLATION: POST response leaked plaintext secret!")
	}
	var resp1 struct {
		OK          bool               `json:"ok"`
		Destination PaymentDestination `json:"destination"`
	}
	_ = json.Unmarshal(rec1.Body.Bytes(), &resp1)
	dest1ID := resp1.Destination.ID
	if resp1.Destination.SecretConfig["appPrivateKey"] != SecretMask {
		t.Fatalf("expected masked secret %q, got %q", SecretMask, resp1.Destination.SecretConfig["appPrivateKey"])
	}

	// Create Alipay Dest #2 (default=true) -> MUST mutually exclude Dest #1!
	rec2 := h.doReq(http.MethodPost, "/api/v1/site-admin/payment-destinations", h.adminToken, "", map[string]any{
		"channel":          ChannelAlipay,
		"label":            "备用支付宝企业账户",
		"beneficiaryName":  "花花传媒有限公司",
		"accountMasked":    "bak***@studio.com",
		"settlementTarget": "支付宝企业余额",
		"merchantId":       "2088999988887777",
		"environment":      EnvProduction,
		"isDefault":        true,
		"enabled":          true,
		"secretConfig": map[string]string{
			"appPrivateKey": "BACKUP-ALIPAY-PRIVATE-KEY",
		},
	}, nil)
	if rec2.Code != http.StatusOK {
		t.Fatalf("create dest #2 failed: %d %s", rec2.Code, rec2.Body.String())
	}
	var resp2 struct {
		Destination PaymentDestination `json:"destination"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp2)
	dest2ID := resp2.Destination.ID

	// Create WeChat Native Dest (default=true) -> independent channel!
	rec3 := h.doReq(http.MethodPost, "/api/v1/site-admin/payment-destinations", h.adminToken, "", map[string]any{
		"channel":          ChannelWeChatNative,
		"label":            "微信商户号-花花工作室",
		"beneficiaryName":  "花花工作室",
		"accountMasked":    "尾号8821",
		"settlementTarget": "企业微信商户零钱",
		"merchantId":       "1600008821",
		"environment":      EnvProduction,
		"isDefault":        true,
		"enabled":          true,
		"secretConfig": map[string]string{
			"apiV3Key": secretVal2,
		},
	}, nil)
	if rec3.Code != http.StatusOK {
		t.Fatalf("create wechat dest failed: %d %s", rec3.Code, rec3.Body.String())
	}

	// Verify GET endpoint NEVER echoes plaintext secrets & enforces mutual exclusivity
	getRec := h.doReq(http.MethodGet, "/api/v1/site-admin/payment-destinations", h.adminToken, "", nil, nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET destinations failed: %d", getRec.Code)
	}
	rawGet := getRec.Body.String()
	if strings.Contains(rawGet, secretVal1) || strings.Contains(rawGet, secretVal2) || strings.Contains(rawGet, "BACKUP-ALIPAY-PRIVATE-KEY") {
		t.Fatalf("SECURITY VIOLATION: GET payment-destinations leaked plaintext secret!")
	}
	var listResp struct {
		Items []PaymentDestination `json:"items"`
	}
	_ = json.Unmarshal(getRec.Body.Bytes(), &listResp)
	defaultAlipayCount := 0
	for _, d := range listResp.Items {
		if d.Channel == ChannelAlipay && d.IsDefault {
			defaultAlipayCount++
			if d.ID != dest2ID {
				t.Fatalf("expected dest2 (%s) to be sole default alipay, got %s", dest2ID, d.ID)
			}
		}
		for k, v := range d.SecretConfig {
			if v != SecretMask {
				t.Fatalf("secret key %s expected mask %q, got %q", k, SecretMask, v)
			}
		}
	}
	if defaultAlipayCount != 1 {
		t.Fatalf("expected exactly 1 default alipay destination, got %d", defaultAlipayCount)
	}

	// Verify disk file site_admin_state.json stores AES-256-GCM ciphertext and ZERO plaintext!
	diskBytes, err := os.ReadFile(filepath.Join(h.dir, "site_admin_state.json"))
	if err != nil {
		t.Fatalf("read site_admin_state.json: %v", err)
	}
	diskStr := string(diskBytes)
	if strings.Contains(diskStr, secretVal1) || strings.Contains(diskStr, secretVal2) {
		t.Fatalf("SECURITY VIOLATION: site_admin_state.json contains plaintext payment secret!")
	}
	if !strings.Contains(diskStr, `"v1:`) {
		t.Fatalf("expected AES-256-GCM v1: ciphertext on disk")
	}

	// Updating dest1 with masked "******" preserves its encrypted secret
	_, err = h.svc.UpsertPaymentDestination(PaymentDestination{
		ID:               dest1ID,
		Channel:          ChannelAlipay,
		Label:            "主营对公支付宝账户(已更新标签)",
		SettlementTarget: "招商银行对公基本户尾号6618",
		Enabled:          true,
		SecretConfig: map[string]string{
			"appPrivateKey": SecretMask,
		},
	})
	if err != nil {
		t.Fatalf("update dest1: %v", err)
	}
	decrypted, err := h.svc.DecryptPaymentDestinationSecrets(dest1ID)
	if err != nil {
		t.Fatalf("decrypt dest1 secrets: %v", err)
	}
	if decrypted["appPrivateKey"] != secretVal1 {
		t.Fatalf("expected preserved secret %q, got %q", secretVal1, decrypted["appPrivateKey"])
	}

	// Delete dest2 via HTTP DELETE
	delRec := h.doReq(http.MethodDelete, "/api/v1/site-admin/payment-destinations?id="+dest2ID, h.adminToken, "", nil, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE destination failed: %d %s", delRec.Code, delRec.Body.String())
	}
	// ResolveDestinationForChannel should now fall back cleanly to enabled dest1
	resolved, ok := h.svc.ResolveDestinationForChannel(ChannelAlipay)
	if !ok || resolved.ID != dest1ID {
		t.Fatalf("expected fallback resolve to dest1 (%s), got %+v (ok=%v)", dest1ID, resolved, ok)
	}
}

// =============================================================================
// Test 3: Payout Routing Snapshot Immutability & Financial Reconciliation Ledger
// =============================================================================

func TestPaymentLedgerPerDestinationAndSnapshotImmutability(t *testing.T) {
	h := newTestHarness(t)

	dAlipayA, err := h.svc.UpsertPaymentDestination(PaymentDestination{
		Channel:          ChannelAlipay,
		Label:            "主营支付宝A",
		BeneficiaryName:  "花花工作室",
		AccountMasked:    "a***@studio.com",
		SettlementTarget: "招行基本户6618",
		Environment:      EnvProduction,
		IsDefault:        true,
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("upsert alipay A: %v", err)
	}
	dWeChat, err := h.svc.UpsertPaymentDestination(PaymentDestination{
		Channel:          ChannelWeChatNative,
		Label:            "微信商户B",
		BeneficiaryName:  "花花工作室",
		AccountMasked:    "尾号8821",
		SettlementTarget: "微信商户零钱",
		Environment:      EnvProduction,
		IsDefault:        true,
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("upsert wechat B: %v", err)
	}

	// Yesterday order on Alipay A (website, paid)
	yesterday := h.now().Add(-24 * time.Hour)
	_, err = h.svc.RecordOrderPayoutRouting(OrderPayoutRecord{
		OrderNo:       "ORD-YEST-001",
		UserID:        "u1",
		Username:      "alice",
		Channel:       ChannelAlipay,
		ClientSurface: SurfaceWebsite,
		AmountCents:   3900,
		Status:        PayoutStatusPaid,
		CreatedAt:     yesterday,
		PaidAt:        &yesterday,
	})
	if err != nil {
		t.Fatalf("record yesterday order: %v", err)
	}

	// Today pending order on Alipay A (desktop_app) -> locks Alipay A snapshot
	_, err = h.svc.RecordOrderPayoutRouting(OrderPayoutRecord{
		OrderNo:       "ORD-TODAY-002",
		UserID:        "u2",
		Username:      "bob",
		MachineID:     "HHM-1234-5678-90AB-CDEF",
		Channel:       ChannelAlipay,
		ClientSurface: SurfaceDesktopApp,
		AmountCents:   9800,
		Status:        PayoutStatusPending,
	})
	if err != nil {
		t.Fatalf("record pending order: %v", err)
	}

	// Admin switches Alipay default to a NEW destination Alipay C mid-flight!
	dAlipayC, err := h.svc.UpsertPaymentDestination(PaymentDestination{
		Channel:          ChannelAlipay,
		Label:            "新切支付宝C",
		SettlementTarget: "建行基本户9900",
		Environment:      EnvProduction,
		IsDefault:        true,
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("upsert alipay C: %v", err)
	}

	// ORD-TODAY-002 settles as paid -> MUST preserve original locked snapshot (Alipay A, NOT Alipay C)!
	settled, err := h.svc.RecordOrderPayoutRouting(OrderPayoutRecord{
		OrderNo:     "ORD-TODAY-002",
		Channel:     ChannelAlipay,
		AmountCents: 9800,
		Status:      PayoutStatusPaid,
	})
	if err != nil {
		t.Fatalf("settle ORD-TODAY-002: %v", err)
	}
	if settled.DestinationID != dAlipayA.ID || settled.SettlementTarget != "招行基本户6618" {
		t.Fatalf("order destination snapshot mutated! expected %s, got %s (%s)", dAlipayA.ID, settled.DestinationID, settled.SettlementTarget)
	}

	// New order on Alipay -> routes to Alipay C (website, paid today)
	_, err = h.svc.RecordOrderPayoutRouting(OrderPayoutRecord{
		OrderNo:       "ORD-TODAY-003",
		UserID:        "u3",
		Channel:       ChannelAlipay,
		ClientSurface: SurfaceWebsite,
		AmountCents:   32900,
		Status:        PayoutStatusPaid,
	})
	if err != nil {
		t.Fatalf("record ORD-TODAY-003: %v", err)
	}

	// Order on WeChat B (website, paid today)
	_, err = h.svc.RecordOrderPayoutRouting(OrderPayoutRecord{
		OrderNo:       "ORD-TODAY-004",
		UserID:        "u4",
		Channel:       ChannelWeChatNative,
		ClientSurface: SurfaceWebsite,
		AmountCents:   3000,
		Status:        PayoutStatusPaid,
	})
	if err != nil {
		t.Fatalf("record ORD-TODAY-004: %v", err)
	}

	// Query ledger via HTTP GET /api/v1/site-admin/payment-ledger
	rec := h.doReq(http.MethodGet, "/api/v1/site-admin/payment-ledger", h.adminToken, "", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET payment-ledger failed: %d %s", rec.Code, rec.Body.String())
	}
	var ledgerResp struct {
		OK     bool               `json:"ok"`
		Ledger PayoutLedgerReport `json:"ledger"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ledgerResp); err != nil {
		t.Fatalf("unmarshal ledger: %v", err)
	}
	l := ledgerResp.Ledger
	if l.TotalOrders != 4 || l.TotalPaidOrders != 4 {
		t.Fatalf("expected 4 total/paid orders, got %d/%d", l.TotalOrders, l.TotalPaidOrders)
	}
	if l.TotalPaidCents != 3900+9800+32900+3000 {
		t.Fatalf("unexpected totalPaidCents: %d", l.TotalPaidCents)
	}
	if l.TodayPaidCents != 9800+32900+3000 {
		t.Fatalf("unexpected todayPaidCents: %d", l.TodayPaidCents)
	}
	if l.WebsiteOrders != 3 || l.DesktopOrders != 1 || l.WebsiteRatio != 0.75 || l.DesktopRatio != 0.25 {
		t.Fatalf("unexpected surface ratio: web=%d desk=%d ratio=%.4f/%.4f", l.WebsiteOrders, l.DesktopOrders, l.WebsiteRatio, l.DesktopRatio)
	}

	byID := make(map[string]DestinationPayoutSummary)
	for _, s := range l.ByDestination {
		byID[s.DestinationID] = s
	}
	sumA := byID[dAlipayA.ID]
	if sumA.TotalPaidCents != 13700 || sumA.TodayPaidCents != 9800 || sumA.TotalPaidYuan != 137.0 || sumA.WebsiteRatio != 0.5 || sumA.DesktopRatio != 0.5 {
		t.Fatalf("unexpected Alipay A summary: %+v", sumA)
	}
	sumC := byID[dAlipayC.ID]
	if sumC.TotalPaidCents != 32900 || sumC.TodayPaidYuan != 329.0 {
		t.Fatalf("unexpected Alipay C summary: %+v", sumC)
	}
	sumW := byID[dWeChat.ID]
	if sumW.TotalPaidCents != 3000 || sumW.PaidOrders != 1 {
		t.Fatalf("unexpected WeChat B summary: %+v", sumW)
	}
}

// =============================================================================
// Test 4: Anti-Bot Challenge SVG No-Leak, One-Time Consumption & Replay Defense
// =============================================================================

func TestAntiBotChallengeNoLeakOneTimeAndReplayProtection(t *testing.T) {
	h := newTestHarness(t)
	clientIP := "198.51.100.77"

	// Repeat 100 times to guarantee zero answer leakage in SVG, prompt, sliderHint, or JSON keys!
	for i := 0; i < 100; i++ {
		rec := h.doReq(http.MethodPost, "/api/v1/site/antibot/challenge", "", clientIP, AntiBotChallengeRequest{
			Scene: SceneRegister,
		}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("issue challenge failed: %d %s", rec.Code, rec.Body.String())
		}
		var rawObj struct {
			OK        bool           `json:"ok"`
			Challenge map[string]any `json:"challenge"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &rawObj); err != nil {
			t.Fatalf("unmarshal raw challenge map: %v", err)
		}
		for _, forbiddenKey := range []string{"answer", "expected", "expectedAns", "solution", "targetSliderX"} {
			if _, exists := rawObj.Challenge[forbiddenKey]; exists {
				t.Fatalf("SECURITY VIOLATION: challenge response exposes forbidden key %q!", forbiddenKey)
			}
		}

		var resp struct {
			OK        bool                     `json:"ok"`
			Challenge AntiBotChallengeResponse `json:"challenge"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal challenge: %v", err)
		}
		ans, _, ok := h.svc.antibot.peekChallengeForTest(resp.Challenge.ChallengeID)
		if !ok || ans == "" {
			t.Fatalf("expected challenge in memory")
		}
		if strings.Contains(resp.Challenge.ImageSVG, ans) ||
			strings.Contains(resp.Challenge.Prompt, ans) ||
			strings.Contains(resp.Challenge.SliderHint, ans) {
			t.Fatalf("SECURITY VIOLATION: SVG/prompt/hint leaked expected answer %q! svg=%s", ans, resp.Challenge.ImageSVG)
		}
		if !strings.Contains(resp.Challenge.ImageSVG, "<svg") || !strings.Contains(resp.Challenge.ImageSVG, "<path") {
			t.Fatalf("expected vector SVG <path> puzzle")
		}
		if strings.Contains(strings.ToLower(resp.Challenge.ImageSVG), "<text") {
			t.Fatalf("SVG must not use plaintext <text> tags")
		}
	}

	// Wrong answer MUST immediately destroy challengeId so replaying with the right answer fails!
	ch, err := h.svc.IssueChallenge(SceneRegister, clientIP)
	if err != nil {
		t.Fatalf("IssueChallenge: %v", err)
	}
	rightAns, _, ok := h.svc.antibot.peekChallengeForTest(ch.ChallengeID)
	if !ok {
		t.Fatalf("challenge missing")
	}

	wrongRec := h.doReq(http.MethodPost, "/api/v1/site/antibot/verify", "", clientIP, VerifyChallengeRequest{
		ChallengeID: ch.ChallengeID,
		Answer:      "99999",
		Scene:       SceneRegister,
	}, nil)
	if wrongRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong answer, got %d", wrongRec.Code)
	}
	// Now try the RIGHT answer on the SAME challengeId -> MUST fail (burned on first attempt!)
	replayRec := h.doReq(http.MethodPost, "/api/v1/site/antibot/verify", "", clientIP, VerifyChallengeRequest{
		ChallengeID: ch.ChallengeID,
		Answer:      rightAns,
		Scene:       SceneRegister,
	}, nil)
	if replayRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when replaying burned challengeId, got %d", replayRec.Code)
	}

	// Fresh challenge with right answer -> succeeds and returns humanPassToken
	ch2, err := h.svc.IssueChallenge(SceneRegister, clientIP)
	if err != nil {
		t.Fatalf("IssueChallenge #2: %v", err)
	}
	rightAns2, _, _ := h.svc.antibot.peekChallengeForTest(ch2.ChallengeID)
	okRec := h.doReq(http.MethodPost, "/api/v1/site/antibot/verify", "", clientIP, VerifyChallengeRequest{
		ChallengeID: ch2.ChallengeID,
		Answer:      rightAns2,
		Scene:       SceneRegister,
	}, nil)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on right answer, got %d: %s", okRec.Code, okRec.Body.String())
	}
	var verResp VerifyChallengeResponse
	_ = json.Unmarshal(okRec.Body.Bytes(), &verResp)
	if !verResp.OK || verResp.HumanPassToken == "" {
		t.Fatalf("expected humanPassToken, got %+v", verResp)
	}
}

// =============================================================================
// Test 5: humanPassToken Scene Binding, IP Binding, Expiry & One-Time Burn
// =============================================================================

func TestAntiBotHumanPassTokenBindingAndOneTimeConsume(t *testing.T) {
	h := newTestHarness(t)
	ipA := "198.51.100.50"
	ipB := "198.51.100.51"

	issueToken := func(scene, ip string) string {
		ch, err := h.svc.IssueChallenge(scene, ip)
		if err != nil {
			t.Fatalf("IssueChallenge: %v", err)
		}
		ans, _, _ := h.svc.antibot.peekChallengeForTest(ch.ChallengeID)
		res, err := h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
			ChallengeID: ch.ChallengeID,
			Answer:      ans,
			Scene:       scene,
		}, ip)
		if err != nil || !res.OK {
			t.Fatalf("VerifyChallenge: %v", err)
		}
		return res.HumanPassToken
	}

	// 1. Cross-scene reuse MUST be rejected
	tokReg := issueToken(SceneRegister, ipA)
	if err := h.svc.ConsumeHumanPassToken(tokReg, SceneDownload, ipA); err == nil {
		t.Fatalf("SECURITY VIOLATION: register token accepted for download scene!")
	}
	// 2. Cross-IP reuse MUST be rejected
	if err := h.svc.ConsumeHumanPassToken(tokReg, SceneRegister, ipB); err == nil {
		t.Fatalf("SECURITY VIOLATION: ipA token accepted for ipB!")
	}
	// 3. Tampered token MUST be rejected
	if err := h.svc.ConsumeHumanPassToken(tokReg+"x", SceneRegister, ipA); err == nil {
		t.Fatalf("SECURITY VIOLATION: tampered HMAC token accepted!")
	}
	// 4. Valid matching (scene, ip) succeeds ONCE
	if err := h.svc.ConsumeHumanPassToken(tokReg, SceneRegister, ipA); err != nil {
		t.Fatalf("expected valid token consume to succeed, got %v", err)
	}
	// 5. Replaying already-consumed token MUST fail (burned on use!)
	if err := h.svc.ConsumeHumanPassToken(tokReg, SceneRegister, ipA); err == nil {
		t.Fatalf("SECURITY VIOLATION: consumed humanPassToken replayed!")
	}
	// 6. Expired token MUST fail
	tokExp := issueToken(SceneLogin, ipA)
	h.advance(humanPassTokenTTL + time.Minute)
	if err := h.svc.ConsumeHumanPassToken(tokExp, SceneLogin, ipA); err == nil {
		t.Fatalf("expected expired humanPassToken to fail")
	}
}

// =============================================================================
// Test 6: Auto-Flag Bot Threshold, IP Blacklist/Whitelist & AntiBot Secret Masking
// =============================================================================

func TestAntiBotAutoFlagBotThresholdAndWhitelistBlacklist(t *testing.T) {
	h := newTestHarness(t)
	threshold := 3
	providerSec := "TURNSTILE-LIVE-SECRET-KEY-991122"
	wl := []string{"192.0.2.100"}
	bl := []string{"192.0.2.200"}

	// Update config via Admin HTTP API
	updRec := h.doReq(http.MethodPost, "/api/v1/site-admin/antibot/config", h.adminToken, "", map[string]any{
		"enabled":              true,
		"provider":             AntiBotProviderBuiltin,
		"siteKey":              "site-key-public-123",
		"providerSecret":       providerSec,
		"autoFlagBotThreshold": threshold,
		"blockFlaggedBots":     true,
		"ipWhitelist":          wl,
		"ipBlacklist":          bl,
	}, nil)
	if updRec.Code != http.StatusOK {
		t.Fatalf("update antibot config failed: %d %s", updRec.Code, updRec.Body.String())
	}
	if strings.Contains(updRec.Body.String(), providerSec) {
		t.Fatalf("SECURITY VIOLATION: POST antibot/config leaked plaintext providerSecret!")
	}

	// Verify GET /api/v1/site-admin/antibot/config returns ****** mask
	getRec := h.doReq(http.MethodGet, "/api/v1/site-admin/antibot/config", h.adminToken, "", nil, nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET antibot/config failed: %d", getRec.Code)
	}
	if strings.Contains(getRec.Body.String(), providerSec) {
		t.Fatalf("SECURITY VIOLATION: GET antibot/config leaked plaintext providerSecret!")
	}
	var cfgResp struct {
		Config AntiBotConfig `json:"config"`
	}
	_ = json.Unmarshal(getRec.Body.Bytes(), &cfgResp)
	if cfgResp.Config.ProviderSecret != SecretMask || !cfgResp.Config.HasProviderSecret {
		t.Fatalf("expected masked providerSecret %q, got %+v", SecretMask, cfgResp.Config)
	}

	// Verify disk file encrypts providerSecret
	diskBytes, _ := os.ReadFile(filepath.Join(h.dir, "site_admin_state.json"))
	if strings.Contains(string(diskBytes), providerSec) {
		t.Fatalf("SECURITY VIOLATION: plaintext providerSecret found on disk!")
	}

	// Blacklisted IP is immediately blocked from issuing challenges & pre-flight check
	if _, err := h.svc.IssueChallenge(SceneLogin, "192.0.2.200"); err == nil {
		t.Fatalf("expected blacklisted IP to be blocked")
	}
	if chk := h.svc.IsUserBlockedOrBot("", "192.0.2.200"); !chk.Blocked || !chk.IPBlacklisted {
		t.Fatalf("expected IPBlacklisted=true, got %+v", chk)
	}

	// Trigger 3 consecutive failed challenges within 10 minutes for attacker IP + user -> auto-flag as bot!
	attackerIP := "198.51.100.88"
	targetUID := h.memberUser.ID
	for i := 0; i < threshold; i++ {
		ch, err := h.svc.IssueChallenge(SceneLogin, attackerIP)
		if err != nil {
			t.Fatalf("issue challenge %d: %v", i, err)
		}
		_, _ = h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
			ChallengeID: ch.ChallengeID,
			Answer:      "wrong",
			Scene:       SceneLogin,
			UserID:      targetUID,
			Username:    "alice_creator",
		}, attackerIP)
	}

	chk := h.svc.IsUserBlockedOrBot(targetUID, attackerIP)
	if !chk.IsBot || !chk.Blocked {
		t.Fatalf("expected IP & user to be auto-flagged and blocked as bot, got %+v", chk)
	}
	ur, ok := h.svc.GetUserRisk(targetUID)
	if !ok || !ur.IsBot || ur.BotFlaggedBy != "auto" {
		t.Fatalf("expected user risk record to show auto bot flag, got %+v", ur)
	}

	// Verify antibot events endpoint logs auto_flagged_bot
	evRec := h.doReq(http.MethodGet, "/api/v1/site-admin/antibot/events?action=auto_flagged_bot&onlySuspect=true", h.adminToken, "", nil, nil)
	if evRec.Code != http.StatusOK {
		t.Fatalf("GET antibot/events failed: %d", evRec.Code)
	}
	var evResp struct {
		Total int            `json:"total"`
		Items []AntiBotEvent `json:"items"`
	}
	_ = json.Unmarshal(evRec.Body.Bytes(), &evResp)
	if evResp.Total < 1 {
		t.Fatalf("expected at least 1 auto_flagged_bot event, got %+v", evResp)
	}

	// Whitelisted IP is exempt from auto-flagging even after threshold failures
	for i := 0; i < threshold+1; i++ {
		ch, _ := h.svc.IssueChallenge(SceneLogin, "192.0.2.100")
		_, _ = h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
			ChallengeID: ch.ChallengeID,
			Answer:      "wrong",
			Scene:       SceneLogin,
		}, "192.0.2.100")
	}
	if wlChk := h.svc.IsUserBlockedOrBot("", "192.0.2.100"); wlChk.Blocked || wlChk.IsBot {
		t.Fatalf("expected whitelisted IP not to be auto-flagged, got %+v", wlChk)
	}
}

// =============================================================================
// Test 7: Anti-Bot Slider Challenge & Real External Turnstile Verification
// =============================================================================

func TestAntiBotSliderVerificationAndExternalProvider(t *testing.T) {
	h := newTestHarness(t)
	ip := "198.51.100.66"

	// Correct arithmetic answer + slider within tolerance passes dual verification
	ch, err := h.svc.IssueChallenge(SceneSMS, ip)
	if err != nil {
		t.Fatalf("IssueChallenge: %v", err)
	}
	ans, targetX, ok := h.svc.antibot.peekChallengeForTest(ch.ChallengeID)
	if !ok {
		t.Fatalf("missing challenge")
	}
	nearX := targetX + 4 // within ±8px tolerance
	res, err := h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
		ChallengeID: ch.ChallengeID,
		Answer:      ans,
		SliderX:     &nearX,
		Scene:       SceneSMS,
	}, ip)
	if err != nil || !res.OK || res.HumanPassToken == "" {
		t.Fatalf("expected arithmetic + aligned slider verification to pass, got res=%+v err=%v", res, err)
	}

	// Correct arithmetic answer + out-of-tolerance sliderX MUST be rejected (auxiliary check enforced)
	chFar, err := h.svc.IssueChallenge(SceneSMS, ip)
	if err != nil {
		t.Fatalf("IssueChallenge #2: %v", err)
	}
	ansFar, targetXFar, ok := h.svc.antibot.peekChallengeForTest(chFar.ChallengeID)
	if !ok {
		t.Fatalf("missing challenge #2")
	}
	farX := targetXFar + sliderTolerancePx + 15
	if _, err := h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
		ChallengeID: chFar.ChallengeID,
		Answer:      ansFar,
		SliderX:     &farX,
		Scene:       SceneSMS,
	}, ip); err == nil {
		t.Fatalf("expected out-of-tolerance sliderX to fail even when arithmetic answer matches")
	}

	// Mock Cloudflare Turnstile verification endpoint
	tsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("secret") == "cf-live-sec" && r.FormValue("response") == "valid-cf-token" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
	}))
	defer tsServer.Close()

	h.svc.antibot.turnstileVerifyURL = tsServer.URL
	prov := AntiBotProviderTurnstile
	sec := "cf-live-sec"
	_, err = h.svc.UpdateAntiBotConfig(AntiBotConfigUpdate{
		Provider:       &prov,
		ProviderSecret: &sec,
	}, "rootadmin")
	if err != nil {
		t.Fatalf("UpdateAntiBotConfig turnstile: %v", err)
	}

	extOK, err := h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
		Scene:         SceneRegister,
		ExternalToken: "valid-cf-token",
	}, ip)
	if err != nil || !extOK.OK || extOK.HumanPassToken == "" {
		t.Fatalf("expected Turnstile external token verification to pass, got %+v err=%v", extOK, err)
	}
	if _, err := h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
		Scene:         SceneRegister,
		ExternalToken: "bad-cf-token",
	}, ip); err == nil {
		t.Fatalf("expected invalid Turnstile external token to fail")
	}
}

// =============================================================================
// Test 7B: Adversarial Security Test — Block SVG Regex Slider-Only Bypass (P2 Fix)
// =============================================================================

func TestAntiBotSliderOnlyRegexBypassBlocked(t *testing.T) {
	h := newTestHarness(t)
	ip := "198.51.100.91"

	issueViaHTTP := func(scene string) (AntiBotChallengeResponse, string, int) {
		rec := h.doReq(http.MethodPost, "/api/v1/site/antibot/challenge", "", ip, AntiBotChallengeRequest{
			Scene: scene,
		}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("issue challenge failed: %d %s", rec.Code, rec.Body.String())
		}
		var wrap struct {
			OK        bool                     `json:"ok"`
			Challenge AntiBotChallengeResponse `json:"challenge"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &wrap); err != nil {
			t.Fatalf("unmarshal challenge: %v", err)
		}
		ans, targetX, ok := h.svc.antibot.peekChallengeForTest(wrap.Challenge.ChallengeID)
		if !ok || ans == "" {
			t.Fatalf("missing challenge in memory")
		}
		return wrap.Challenge, ans, targetX
	}

	// 1. Inspect SVG geometry across 30 challenges: NO fixed y="65.5" / width="22.8" / notch <rect> signatures!
	for i := 0; i < 30; i++ {
		ch, ans, _ := issueViaHTTP(SceneRegister)
		svg := ch.ImageSVG
		if strings.Contains(svg, `y="65.5"`) || strings.Contains(svg, `width="22.8"`) {
			t.Fatalf("SECURITY VIOLATION: SVG still exposes regex-scrapable fixed slider notch attributes! svg=%s", svg)
		}
		// Only the single outer background frame <rect x="0" y="0" ...> is allowed.
		if rectCount := strings.Count(strings.ToLower(svg), "<rect"); rectCount > 1 {
			t.Fatalf("SECURITY VIOLATION: SVG contains %d <rect> elements (want <=1 background frame only), svg=%s", rectCount, svg)
		}
		if strings.Contains(svg, ans) {
			t.Fatalf("SECURITY VIOLATION: SVG leaked arithmetic answer %q", ans)
		}
		if strings.Count(strings.ToLower(svg), "<path") < 10 {
			t.Fatalf("expected obfuscated vector <path> elements in SVG, got svg=%s", svg)
		}
	}

	assertRejected403 := func(label string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusForbidden {
			t.Fatalf("[%s] expected 403 Forbidden, got %d body=%s", label, rec.Code, rec.Body.String())
		}
		var errBody map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("[%s] invalid JSON error body: %v", label, err)
		}
		if errBody["code"] != ErrCodeChallengeInvalid {
			t.Fatalf("[%s] expected code=%q, got %+v", label, ErrCodeChallengeInvalid, errBody)
		}
		if tok, _ := errBody["humanPassToken"].(string); tok != "" {
			t.Fatalf("[%s] SECURITY VIOLATION: rejected request returned humanPassToken!", label)
		}
	}

	// 2. Attack A: Submitting ONLY exact sliderX (empty answer) MUST be blocked with 403 CHALLENGE_INVALID!
	chA, _, targetXA := issueViaHTTP(SceneLogin)
	recA := h.doReq(http.MethodPost, "/api/v1/site/antibot/verify", "", ip, VerifyChallengeRequest{
		ChallengeID: chA.ChallengeID,
		SliderX:     &targetXA,
		Scene:       SceneLogin,
	}, nil)
	assertRejected403("sliderX-only without answer", recA)

	// 3. Attack B: Submitting exact sliderX + WRONG arithmetic answer MUST be blocked with 403 CHALLENGE_INVALID!
	chB, _, targetXB := issueViaHTTP(SceneLogin)
	recB := h.doReq(http.MethodPost, "/api/v1/site/antibot/verify", "", ip, VerifyChallengeRequest{
		ChallengeID: chB.ChallengeID,
		Answer:      "99",
		SliderX:     &targetXB,
		Scene:       SceneLogin,
	}, nil)
	assertRejected403("exact sliderX with wrong answer", recB)

	// 4. Attack C: Submitting legacy "slider:<targetX>" string as Answer MUST be blocked with 403 CHALLENGE_INVALID!
	chC, _, targetXC := issueViaHTTP(SceneLogin)
	recC := h.doReq(http.MethodPost, "/api/v1/site/antibot/verify", "", ip, VerifyChallengeRequest{
		ChallengeID: chC.ChallengeID,
		Answer:      fmt.Sprintf("slider:%d", targetXC),
		Scene:       SceneLogin,
	}, nil)
	assertRejected403("legacy slider:<x> prefix answer bypass", recC)

	// 5. Positive control: Valid arithmetic answer succeeds cleanly and issues one-time humanPassToken.
	chOK, ansOK, targetXOK := issueViaHTTP(SceneLogin)
	recOK := h.doReq(http.MethodPost, "/api/v1/site/antibot/verify", "", ip, VerifyChallengeRequest{
		ChallengeID: chOK.ChallengeID,
		Answer:      ansOK,
		SliderX:     &targetXOK,
		Scene:       SceneLogin,
	}, nil)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid arithmetic + slider verification, got %d body=%s", recOK.Code, recOK.Body.String())
	}
	var okResp VerifyChallengeResponse
	_ = json.Unmarshal(recOK.Body.Bytes(), &okResp)
	if !okResp.OK || okResp.HumanPassToken == "" {
		t.Fatalf("expected valid humanPassToken, got %+v", okResp)
	}
}

// =============================================================================
// Test 8: Software Release URL & FileName Security Validation (Anti-XSS / Traversal)
// =============================================================================

func TestSoftwareReleaseURLSecurityValidation(t *testing.T) {
	h := newTestHarness(t)

	badPayloads := []struct {
		name    string
		payload map[string]any
	}{
		{
			name: "javascript XSS primaryDownloadUrl",
			payload: map[string]any{
				"version":            "6.0.1",
				"channel":            ReleaseChannelStable,
				"fileName":           "HuahuaToolbox-Setup-6.0.1-x64.exe",
				"downloadMode":       DownloadModeCDNRedirect,
				"primaryDownloadUrl": "javascript:alert(document.cookie)",
			},
		},
		{
			name: "data URI primaryDownloadUrl",
			payload: map[string]any{
				"version":            "6.0.1",
				"channel":            ReleaseChannelStable,
				"fileName":           "HuahuaToolbox-Setup-6.0.1-x64.exe",
				"downloadMode":       DownloadModeCDNRedirect,
				"primaryDownloadUrl": "data:text/html,<script>alert(1)</script>",
			},
		},
		{
			name: "file scheme fallbackDownloadUrl",
			payload: map[string]any{
				"version":             "6.0.1",
				"channel":             ReleaseChannelStable,
				"fileName":            "HuahuaToolbox-Setup-6.0.1-x64.exe",
				"downloadMode":        DownloadModeLocalFile,
				"fallbackDownloadUrl": "file:///etc/passwd",
			},
		},
		{
			name: "path traversal fileName",
			payload: map[string]any{
				"version":      "6.0.1",
				"channel":      ReleaseChannelStable,
				"fileName":     "../../Windows/System32/cmd.exe",
				"downloadMode": DownloadModeLocalFile,
			},
		},
	}

	for _, tc := range badPayloads {
		rec := h.doReq(http.MethodPost, "/api/v1/site-admin/releases", h.adminToken, "", tc.payload, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("[%s] expected 400, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Valid AWS S3 / CloudFront https:// URL succeeds
	okRec := h.doReq(http.MethodPost, "/api/v1/site-admin/releases", h.adminToken, "", map[string]any{
		"version":                "6.0.1",
		"channel":                ReleaseChannelStable,
		"fileName":               "HuahuaToolbox-Setup-6.0.1-x64.exe",
		"sha256":                 "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"sizeBytes":              104857600,
		"releaseNotes":           "AWS S3 + CloudFront 全球加速版",
		"downloadMode":           DownloadModeCDNRedirect,
		"primaryDownloadUrl":     "https://d1234567890.cloudfront.net/releases/HuahuaToolbox-Setup-6.0.1-x64.exe",
		"fallbackDownloadUrl":    "https://huahua-releases.s3.us-east-2.amazonaws.com/HuahuaToolbox-Setup-6.0.1-x64.exe",
		"requireLoginToDownload": true,
	}, nil)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid https release, got %d: %s", okRec.Code, okRec.Body.String())
	}
}

// =============================================================================
// Test 9: Download Center Login Gate, Anti-Bot Gate, Local Stream & 302 CDN Redirect
// =============================================================================

func TestDownloadCenterLoginGateAntiBotLocalStreamAndCDNRedirect(t *testing.T) {
	h := newTestHarness(t)
	clientIP := "203.0.113.42"

	// 1. Configure local_file release with requireLoginToDownload=true
	relRec := h.doReq(http.MethodPost, "/api/v1/site-admin/releases", h.adminToken, "", map[string]any{
		"version":                "6.0.0",
		"channel":                ReleaseChannelStable,
		"fileName":               "HuahuaToolbox-Setup-6.0.0-x64.exe",
		"downloadMode":           DownloadModeLocalFile,
		"requireLoginToDownload": true,
		"isActive":               true,
	}, nil)
	if relRec.Code != http.StatusOK {
		t.Fatalf("configure local_file release failed: %d %s", relRec.Code, relRec.Body.String())
	}

	// Unauthenticated download MUST return 401
	unauthRec := h.doReq(http.MethodGet, "/api/v1/site/download/latest", "", clientIP, nil, nil)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when requireLoginToDownload=true and unauthenticated, got %d", unauthRec.Code)
	}

	// Authenticated with unified member JWT -> 200 streaming binary with security headers!
	dlRec := h.doReq(http.MethodGet, "/api/v1/site/download/latest", h.memberToken, clientIP, nil, nil)
	if dlRec.Code != http.StatusOK {
		t.Fatalf("expected 200 local_file stream, got %d: %s", dlRec.Code, dlRec.Body.String())
	}
	if !bytes.Equal(dlRec.Body.Bytes(), h.installerBody) {
		t.Fatalf("downloaded bytes mismatch: got %q", dlRec.Body.String())
	}
	if !strings.Contains(dlRec.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("missing attachment Content-Disposition: %q", dlRec.Header().Get("Content-Disposition"))
	}
	if dlRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff")
	}

	// 2. Enable Anti-Bot requireOnDownload=true -> download without humanPassToken returns 403!
	reqDl := true
	_, err := h.svc.UpdateAntiBotConfig(AntiBotConfigUpdate{RequireOnDownload: &reqDl}, "rootadmin")
	if err != nil {
		t.Fatalf("enable requireOnDownload: %v", err)
	}
	noTokRec := h.doReq(http.MethodGet, "/api/v1/site/download/latest", h.memberToken, clientIP, nil, nil)
	if noTokRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without humanPassToken, got %d", noTokRec.Code)
	}

	// Solve download challenge -> get humanPassToken -> download succeeds ONCE, replay blocked!
	ch, _ := h.svc.IssueChallenge(SceneDownload, clientIP)
	ans, _, _ := h.svc.antibot.peekChallengeForTest(ch.ChallengeID)
	verRes, err := h.svc.VerifyChallenge(context.Background(), VerifyChallengeRequest{
		ChallengeID: ch.ChallengeID,
		Answer:      ans,
		Scene:       SceneDownload,
	}, clientIP)
	if err != nil || !verRes.OK {
		t.Fatalf("verify download challenge: %v", err)
	}
	withTokRec := h.doReq(http.MethodGet, "/api/v1/site/download/latest", h.memberToken, clientIP, nil, map[string]string{
		"X-Human-Pass-Token": verRes.HumanPassToken,
	})
	if withTokRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid humanPassToken, got %d: %s", withTokRec.Code, withTokRec.Body.String())
	}
	replayTokRec := h.doReq(http.MethodGet, "/api/v1/site/download/latest", h.memberToken, clientIP, nil, map[string]string{
		"X-Human-Pass-Token": verRes.HumanPassToken,
	})
	if replayTokRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when reusing burned download humanPassToken, got %d", replayTokRec.Code)
	}

	// 3. Switch to cdn_redirect (AWS S3/CloudFront https URL) -> 302 Found!
	reqDlOff := false
	_, _ = h.svc.UpdateAntiBotConfig(AntiBotConfigUpdate{RequireOnDownload: &reqDlOff}, "rootadmin")
	cdnURL := "https://huahua-us-east-2.s3.us-east-2.amazonaws.com/releases/HuahuaToolbox-Setup-6.0.0-x64.exe"
	_ = h.doReq(http.MethodPost, "/api/v1/site-admin/releases", h.adminToken, "", map[string]any{
		"version":                "6.0.0",
		"channel":                ReleaseChannelStable,
		"fileName":               "HuahuaToolbox-Setup-6.0.0-x64.exe",
		"downloadMode":           DownloadModeCDNRedirect,
		"primaryDownloadUrl":     cdnURL,
		"requireLoginToDownload": true,
		"isActive":               true,
	}, nil)

	cdnRec := h.doReq(http.MethodGet, "/api/v1/site/download/latest", h.memberToken, clientIP, nil, nil)
	if cdnRec.Code != http.StatusFound {
		t.Fatalf("expected 302 Found for cdn_redirect, got %d: %s", cdnRec.Code, cdnRec.Body.String())
	}
	if cdnRec.Header().Get("Location") != cdnURL {
		t.Fatalf("expected Location %q, got %q", cdnURL, cdnRec.Header().Get("Location"))
	}

	// Verify download logs recorded all 3 successful downloads & downloadCount == 3
	dlLogsRec := h.doReq(http.MethodGet, "/api/v1/site-admin/download-logs", h.adminToken, "", nil, nil)
	var dlLogsResp struct {
		Total int           `json:"total"`
		Items []DownloadLog `json:"items"`
	}
	_ = json.Unmarshal(dlLogsRec.Body.Bytes(), &dlLogsResp)
	if dlLogsResp.Total != 3 {
		t.Fatalf("expected 3 download logs, got %d", dlLogsResp.Total)
	}
	latestRel, _ := h.svc.GetLatestSoftwareRelease(ReleaseChannelStable)
	if latestRel.DownloadCount != 3 {
		t.Fatalf("expected release downloadCount=3, got %d", latestRel.DownloadCount)
	}
}

// =============================================================================
// Test 10: Public Info Endpoint Never Leaks Any Secrets or Disk Paths
// =============================================================================

func TestPublicInfoNeverLeaksSecrets(t *testing.T) {
	h := newTestHarness(t)
	secretPay := "ALIPAY-PRIVATE-KEY-NEVER-PUBLIC"
	secretBot := "ANTIBOT-SECRET-NEVER-PUBLIC"
	_, _ = h.svc.UpsertPaymentDestination(PaymentDestination{
		Channel:      ChannelAlipay,
		Label:        "企业收款户",
		Enabled:      true,
		IsDefault:    true,
		SecretConfig: map[string]string{"privateKey": secretPay},
	})
	_, _ = h.svc.UpdateAntiBotConfig(AntiBotConfigUpdate{
		ProviderSecret: &secretBot,
		IPBlacklist:    &[]string{"198.51.100.250"},
	}, "rootadmin")

	rec := h.doReq(http.MethodGet, "/api/v1/site/public-info", "", "", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET public-info failed: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, forbidden := range []string{secretPay, secretBot, "198.51.100.250", h.dir} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("SECURITY VIOLATION: public-info leaked forbidden string %q!", forbidden)
		}
	}
	var resp struct {
		OK   bool           `json:"ok"`
		Site PublicSiteInfo `json:"site"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal public-info: %v", err)
	}
	if !resp.OK || resp.Site.LatestRelease == nil || resp.Site.LatestRelease.Version != "6.0.0" {
		t.Fatalf("unexpected public-info payload: %+v", resp)
	}
	if resp.Site.LatestRelease.SizeBytes != int64(len(h.installerBody)) || resp.Site.LatestRelease.SHA256 == "" {
		t.Fatalf("expected auto-computed installer size & sha256, got size=%d sha=%q",
			resp.Site.LatestRelease.SizeBytes, resp.Site.LatestRelease.SHA256)
	}
}

// =============================================================================
// Test 11: Strict 401/403 RBAC Enforcement Across ALL /api/v1/site-admin/* Routes
// =============================================================================

func TestAllSiteAdminRoutesStrictAuthAndRBAC(t *testing.T) {
	h := newTestHarness(t)

	adminEndpoints := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/site-admin/overview", nil},
		{http.MethodGet, "/api/v1/site-admin/login-logs", nil},
		{http.MethodGet, "/api/v1/site-admin/users/risk", nil},
		{http.MethodPost, "/api/v1/site-admin/users/action", map[string]any{"userId": h.memberUser.ID, "action": ActionForceHumanCheck}},
		{http.MethodGet, "/api/v1/site-admin/payment-destinations", nil},
		{http.MethodPost, "/api/v1/site-admin/payment-destinations", map[string]any{"channel": ChannelAlipay, "label": "RBAC测试户"}},
		{http.MethodDelete, "/api/v1/site-admin/payment-destinations?id=nonexistent", nil},
		{http.MethodGet, "/api/v1/site-admin/payment-ledger", nil},
		{http.MethodGet, "/api/v1/site-admin/antibot/config", nil},
		{http.MethodPost, "/api/v1/site-admin/antibot/config", map[string]any{"enabled": true}},
		{http.MethodGet, "/api/v1/site-admin/antibot/events", nil},
		{http.MethodGet, "/api/v1/site-admin/releases", nil},
		{http.MethodPost, "/api/v1/site-admin/releases", map[string]any{"version": "6.0.2", "fileName": "HuahuaToolbox-Setup-6.0.2-x64.exe"}},
		{http.MethodGet, "/api/v1/site-admin/download-logs", nil},
	}

	for _, ep := range adminEndpoints {
		// 1. Unauthenticated -> MUST return 401
		r401 := h.doReq(ep.method, ep.path, "", "", ep.body, nil)
		if r401.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauthenticated: expected 401, got %d (%s)", ep.method, ep.path, r401.Code, r401.Body.String())
		}

		// 2. Normal member token -> MUST return 403
		r403 := h.doReq(ep.method, ep.path, h.memberToken, "", ep.body, nil)
		if r403.Code != http.StatusForbidden {
			t.Fatalf("%s %s member token: expected 403, got %d (%s)", ep.method, ep.path, r403.Code, r403.Body.String())
		}

		// 3. Admin token -> succeeds (200 or expected 404 for nonexistent delete)
		rAdmin := h.doReq(ep.method, ep.path, h.adminToken, "", ep.body, nil)
		if ep.method == http.MethodDelete {
			if rAdmin.Code != http.StatusNotFound {
				t.Fatalf("%s %s admin delete nonexistent: expected 404, got %d", ep.method, ep.path, rAdmin.Code)
			}
		} else if rAdmin.Code != http.StatusOK {
			t.Fatalf("%s %s admin token: expected 200, got %d (%s)", ep.method, ep.path, rAdmin.Code, rAdmin.Body.String())
		}
	}

	// Verify fail-closed when RequireAdmin is nil
	nilMux := http.NewServeMux()
	h.svc.RegisterRoutes(nilMux, RouteOptions{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/site-admin/overview", nil)
	rec := httptest.NewRecorder()
	nilMux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("nil RequireAdmin must fail closed with 401, got %d", rec.Code)
	}
}

// =============================================================================
// Test 12: Persistence Across Restart, Fusion StoreSnapshot & Concurrent SyncHook
// =============================================================================

func TestStorePersistenceSnapshotAndExternalSQLSyncHook(t *testing.T) {
	dir := t.TempDir()

	var hookMu sync.Mutex
	hookEvents := make([]string, 0, 16)
	var lastSnap StoreSnapshot

	svc1, err := NewService(Config{
		DataDir: dir,
		ExternalSQLSyncHook: func(ctx context.Context, eventType string, snapshot StoreSnapshot) error {
			hookMu.Lock()
			hookEvents = append(hookEvents, eventType)
			lastSnap = snapshot
			hookMu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewService #1: %v", err)
	}

	dest, err := svc1.UpsertPaymentDestination(PaymentDestination{
		Channel:          ChannelAlipay,
		Label:            "支付宝测试账户",
		BeneficiaryName:  "花花实验室",
		AccountMasked:    "alipay***99",
		SettlementTarget: "银行卡尾号1122",
		MerchantID:       "10086",
		Environment:      EnvSandbox,
		IsDefault:        true,
		Enabled:          true,
		SecretConfig:     map[string]string{"privateKey": "ALIPAY-SECRET-9988"},
	})
	if err != nil {
		t.Fatalf("UpsertPaymentDestination: %v", err)
	}

	// Concurrent writes to verify sync.RWMutex & atomic file writes have zero races/deadlocks
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _ = svc1.RecordLoginEvent(LoginAuditEvent{
				UserID:        fmt.Sprintf("usr_%d", idx),
				Username:      fmt.Sprintf("creator_%d", idx),
				Method:        LoginMethodPassword,
				ClientSurface: SurfaceWebsite,
				IP:            fmt.Sprintf("198.51.100.%d", idx+1),
				Success:       true,
			})
		}(i)
	}
	wg.Wait()

	// Verify StoreSnapshot contains encrypted ciphertext, NEVER plaintext
	snap := svc1.ExportStoreSnapshot()
	snapBytes, _ := json.Marshal(snap)
	if strings.Contains(string(snapBytes), "ALIPAY-SECRET-9988") {
		t.Fatalf("SECURITY VIOLATION: StoreSnapshot leaked plaintext secret!")
	}
	if snap.SchemaVersion != stateSchemaVersion || len(snap.PaymentDestinations) != 1 || len(snap.LoginAuditLogs) != 12 {
		t.Fatalf("unexpected snapshot contents: schema=%d dests=%d logins=%d",
			snap.SchemaVersion, len(snap.PaymentDestinations), len(snap.LoginAuditLogs))
	}

	hookMu.Lock()
	evCount := len(hookEvents)
	snapDestCount := len(lastSnap.PaymentDestinations)
	hookMu.Unlock()
	if evCount < 13 || snapDestCount != 1 {
		t.Fatalf("expected ExternalSQLSyncHook fired >=13 times with dest snapshot, got %d (dests=%d)", evCount, snapDestCount)
	}

	// Restart a fresh Service pointing to the SAME dataDir -> verifies atomic disk reload & AES-GCM decrypt!
	svc2, err := NewService(Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewService #2 reload: %v", err)
	}
	reloadedDests := svc2.ListPaymentDestinations("")
	if len(reloadedDests) != 1 || reloadedDests[0].ID != dest.ID || reloadedDests[0].SecretConfig["privateKey"] != SecretMask {
		t.Fatalf("unexpected reloaded destinations: %+v", reloadedDests)
	}
	dec, err := svc2.DecryptPaymentDestinationSecrets(dest.ID)
	if err != nil || dec["privateKey"] != "ALIPAY-SECRET-9988" {
		t.Fatalf("failed to decrypt persisted secret after restart: dec=%+v err=%v", dec, err)
	}
	if svc2.ListLoginLogs(LoginLogFilter{Page: 1, PageSize: 50}).Total != 12 {
		t.Fatalf("expected 12 persisted login logs after restart")
	}
}

// =============================================================================
// Test 13: CompareSemver Strict Semantic Version Comparisons
// =============================================================================

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"6.0.0", "6.0.0", 0},
		{"v6.0.0", "6.0.0", 0},
		{"6.0.0.0", "6.0.0", 0},
		{"6.0.0", "6.0.1", -1},
		{"v6.0.1", "6.0.0", 1},
		{"6.0.0.1", "6.0.0", 1},
		{"6.0.0", "6.0.0.1", -1},
		{"6.1.0-beta.1", "6.1.0", -1},
		{"6.1.0", "6.1.0-beta.1", 1},
		{"6.1.0-beta.1", "6.1.0-beta.2", -1},
		{"6.1.0-beta.10", "6.1.0-beta.2", 1},
		{"6.1.0-alpha.1", "6.1.0-beta.1", -1},
		{"6.1.0-rc.1", "6.1.0-beta.9", 1},
		{"6.1.0+build01", "6.1.0+build99", 0},
		{"6.10.0", "6.2.9", 1},
		{"7.0.0-alpha.1", "6.99.99", 1},
	}
	for _, tc := range cases {
		got := CompareSemver(tc.a, tc.b)
		if got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// =============================================================================
// Test 14: Admin Release Upload (PE MZ + SHA-256 + RBAC) & Updates Check Protocol
// =============================================================================

func TestAdminReleaseUploadAndClientUpdateCheck(t *testing.T) {
	h := newTestHarness(t)

	// 1. Default 6.0.0 release should auto-enrich real fileSizeBytes and sha256 from LocalInstallerPath
	chkSame := h.doReq(http.MethodGet, "/api/v1/site/updates/check?currentVersion=6.0.0&channel=stable", "", "", nil, nil)
	if chkSame.Code != http.StatusOK {
		t.Fatalf("updates/check failed: %d %s", chkSame.Code, chkSame.Body.String())
	}
	var resSame UpdateCheckResult
	if err := json.Unmarshal(chkSame.Body.Bytes(), &resSame); err != nil {
		t.Fatalf("unmarshal updates/check: %v", err)
	}
	wantDefaultHash := sha256.Sum256(h.installerBody)
	if !resSame.OK || resSame.HasUpdate || resSame.LatestVersion != "6.0.0" {
		t.Fatalf("unexpected same-version check result: %+v", resSame)
	}
	if resSame.FileSizeBytes != int64(len(h.installerBody)) || resSame.SHA256 != hex.EncodeToString(wantDefaultHash[:]) {
		t.Fatalf("expected dynamically computed size/sha256, got size=%d sha=%s", resSame.FileSizeBytes, resSame.SHA256)
	}

	buildUploadReq := func(token, fileName string, fileBytes []byte, fields map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		_, _ = fw.Write(fileBytes)
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/site-admin/releases/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.mux.ServeHTTP(rec, req)
		return rec
	}

	newBinary := append([]byte{'M', 'Z'}, bytes.Repeat([]byte("HUAHUA-6.1.0-PAYLOAD-"), 512)...)
	newShaSum := sha256.Sum256(newBinary)
	newShaHex := hex.EncodeToString(newShaSum[:])

	// 2. Strict RBAC: unauthenticated -> 401, normal member -> 403
	if rec401 := buildUploadReq("", "Setup.exe", newBinary, map[string]string{"version": "6.1.0"}); rec401.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth upload, got %d", rec401.Code)
	}
	if rec403 := buildUploadReq(h.memberToken, "Setup.exe", newBinary, map[string]string{"version": "6.1.0"}); rec403.Code != http.StatusForbidden {
		t.Fatalf("expected 403 member upload, got %d", rec403.Code)
	}

	// 3. Reject non-.exe, non-MZ payload, and path-traversal/control-char versions
	if recExt := buildUploadReq(h.adminToken, "Setup.zip", newBinary, map[string]string{"version": "6.1.0"}); recExt.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 non-.exe upload, got %d: %s", recExt.Code, recExt.Body.String())
	}
	if recMagic := buildUploadReq(h.adminToken, "Setup.exe", []byte("NOT-A-PE-BINARY"), map[string]string{"version": "6.1.0"}); recMagic.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 non-MZ upload, got %d: %s", recMagic.Code, recMagic.Body.String())
	}
	for _, badVer := range []string{"../evil", "6.1.0/../../pwn", `6.1.0\evil`, "6.1..0", "6.1.0\r\nX-Inject: 1", "6.1.0\x00"} {
		recUpBadVer := buildUploadReq(h.adminToken, "Setup.exe", newBinary, map[string]string{"version": badVer})
		if recUpBadVer.Code != http.StatusBadRequest || !strings.Contains(recUpBadVer.Body.String(), ErrCodeInvalidRequest) {
			t.Fatalf("expected 400 INVALID_REQUEST for upload bad version %q, got %d: %s", badVer, recUpBadVer.Code, recUpBadVer.Body.String())
		}
		recPostBadVer := h.doReq(http.MethodPost, "/api/v1/site-admin/releases", h.adminToken, "", map[string]any{
			"version":      badVer,
			"channel":      ReleaseChannelStable,
			"fileName":     "HuahuaToolbox-Setup-x64.exe",
			"downloadMode": DownloadModeLocalFile,
		}, nil)
		if recPostBadVer.Code != http.StatusBadRequest || !strings.Contains(recPostBadVer.Body.String(), ErrCodeInvalidRequest) {
			t.Fatalf("expected 400 INVALID_REQUEST for upsert bad version %q, got %d: %s", badVer, recPostBadVer.Code, recPostBadVer.Body.String())
		}
	}

	// 4. Admin uploads genuine 6.1.0 PE installer -> computes exact size & SHA-256 and activates it
	upRec := buildUploadReq(h.adminToken, "HuahuaToolbox-Setup-6.1.0-x64.exe", newBinary, map[string]string{
		"version":                "6.1.0",
		"channel":                "stable",
		"releaseNotes":           "1. 新增软件内流式下载与一键无感更新\n2. 性能优化",
		"mandatory":              "true",
		"requireLoginToDownload": "false",
	})
	if upRec.Code != http.StatusOK {
		t.Fatalf("expected 200 admin upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		OK      bool            `json:"ok"`
		Release SoftwareRelease `json:"release"`
	}
	if err := json.Unmarshal(upRec.Body.Bytes(), &upResp); err != nil {
		t.Fatalf("unmarshal upload resp: %v", err)
	}
	if !upResp.OK || upResp.Release.Version != "6.1.0" || upResp.Release.SHA256 != newShaHex || upResp.Release.SizeBytes != int64(len(newBinary)) || !upResp.Release.Mandatory {
		t.Fatalf("unexpected uploaded release: %+v", upResp.Release)
	}

	active, ok := h.svc.GetLatestSoftwareRelease(ReleaseChannelStable)
	if !ok || active.Version != "6.1.0" || active.ManagedFileName == "" || active.ID != upResp.Release.ID {
		t.Fatalf("uploaded release not active: %+v", active)
	}
	managedPath, resolveErr := h.svc.resolveReleaseFilePath(active, h.installerFile)
	if resolveErr != nil || managedPath != filepath.Join(h.svc.ManagedReleasesDir(), active.ManagedFileName) {
		t.Fatalf("unexpected managed installer %q: %v", active.ManagedFileName, resolveErr)
	}
	if n, hash, e := inspectLocalFileDigest(managedPath); e != nil || n != int64(len(newBinary)) || hash != newShaHex {
		t.Fatalf("managed file integrity %d %s %v", n, hash, e)
	}
	// 5. Client running 6.0.0 checks update -> discovers 6.1.0 with real SHA-256 and downloadUrl
	chkNew := h.doReq(http.MethodGet, "/api/v1/site/updates/check?currentVersion=6.0.0&channel=stable", "", "", nil, nil)
	if chkNew.Code != http.StatusOK {
		t.Fatalf("updates/check for 6.0.0 failed: %d %s", chkNew.Code, chkNew.Body.String())
	}
	var resNew UpdateCheckResult
	if err := json.Unmarshal(chkNew.Body.Bytes(), &resNew); err != nil {
		t.Fatalf("unmarshal updates/check new: %v", err)
	}
	if !resNew.OK || !resNew.HasUpdate || resNew.LatestVersion != "6.1.0" || !resNew.Mandatory || resNew.SHA256 != newShaHex || resNew.FileSizeBytes != int64(len(newBinary)) {
		t.Fatalf("unexpected update check result: %+v", resNew)
	}
	if !strings.Contains(resNew.DownloadURL, "/api/v1/site/download/latest") {
		t.Fatalf("unexpected local_file downloadUrl: %q", resNew.DownloadURL)
	}

	// 6. handleDownloadLatest MUST stream the newly uploaded 6.1.0 managed binary (NOT old h.installerFile!)
	dlRec := h.doReq(http.MethodGet, resNew.DownloadURL, "", "203.0.113.99", nil, nil)
	if dlRec.Code != http.StatusOK {
		t.Fatalf("download latest uploaded release failed: %d %s", dlRec.Code, dlRec.Body.String())
	}
	if !bytes.Equal(dlRec.Body.Bytes(), newBinary) {
		t.Fatalf("expected downloaded bytes to match uploaded 6.1.0 binary (got len=%d want=%d)", dlRec.Body.Len(), len(newBinary))
	}
	if dlRec.Header().Get("X-Huahua-SHA256") != newShaHex {
		t.Fatalf("expected X-Huahua-SHA256=%s, got %q", newShaHex, dlRec.Header().Get("X-Huahua-SHA256"))
	}

	resumed := h.doReq(http.MethodGet, resNew.DownloadURL, "", "203.0.113.99", nil, map[string]string{"Range": "bytes=64-"})
	if resumed.Code != http.StatusPartialContent || !bytes.Equal(resumed.Body.Bytes(), newBinary[64:]) || resumed.Header().Get("ETag") != strconv.Quote(newShaHex) {
		t.Fatal("invalid resumed installer", resumed.Code)
	}
	blocks := h.doReq(http.MethodGet, resNew.DownloadURL+"&blockmap=1", "", "203.0.113.99", nil, nil)
	if blocks.Code != http.StatusOK || !strings.Contains(blocks.Body.String(), newShaHex) || !strings.Contains(blocks.Body.String(), "blocks") {
		t.Fatal("invalid block index", blocks.Code)
	}
	// 7. Beta channel CDN redirect returns validated external URL
	cdnURL := "https://cdn.huahua.example/releases/HuahuaToolbox-Setup-6.2.0-beta.1.exe"
	_, err := h.svc.UpsertSoftwareRelease(SoftwareRelease{
		Version:            "6.2.0-beta.1",
		Channel:            ReleaseChannelBeta,
		FileName:           "HuahuaToolbox-Setup-6.2.0-beta.1.exe",
		DownloadMode:       DownloadModeCDNRedirect,
		PrimaryDownloadURL: cdnURL,
		IsActive:           true,
	})
	if err != nil {
		t.Fatalf("upsert beta cdn release: %v", err)
	}
	chkBeta := h.doReq(http.MethodGet, "/api/v1/site/updates/check?currentVersion=6.1.0&channel=beta", "", "", nil, nil)
	if chkBeta.Code != http.StatusOK {
		t.Fatalf("updates/check beta failed: %d %s", chkBeta.Code, chkBeta.Body.String())
	}
	var resBeta UpdateCheckResult
	_ = json.Unmarshal(chkBeta.Body.Bytes(), &resBeta)
	if !resBeta.HasUpdate || resBeta.DownloadMode != DownloadModeCDNRedirect || resBeta.DownloadURL != cdnURL {
		t.Fatalf("unexpected beta cdn check result: %+v", resBeta)
	}
}
