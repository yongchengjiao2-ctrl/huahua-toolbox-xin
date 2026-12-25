package usportal

import (
	"bytes"

	"encoding/json"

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

func (h *testHarness) emailCode(email string) string {
	h.t.Helper()
	var code string
	h.portalSvc.mail.config = payment.Config{"password": "test"}
	h.portalSvc.mail.deliver = func(_ payment.Config, _, to, c string) error { code = c; return nil }
	rec, _ := h.doJSON("POST", "/api/v1/portal/email/send", map[string]string{"email": email}, "")
	if rec.Code != 200 || len(code) != 6 || strings.Contains(rec.Body.String(), code) {
		h.t.Fatal("send failed", rec.Code)
	}
	return code
}

func TestDualEndCheckoutAndOrderIDORDefense(t *testing.T) {
	h := newTestHarness(t, nil)

	// Register User A and User B
	codeA := h.emailCode("13500135001@example.org")
	_, regA := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "payer_alice",
		"password": "Password#A",
		"email":    "13500135001@example.org", "emailCode": codeA,
	}, "")
	tokA := regA["accessToken"].(string)

	codeB := h.emailCode("13500135002@example.org")
	_, regB := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "snoop_bob",
		"password": "Password#B",
		"email":    "13500135002@example.org", "emailCode": codeB,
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

	for path, want := range map[string]string{"/portal": "/website/", "/portal/admin": "/admin/"} {
		rec, _ := h.doJSON("GET", path, nil, "")
		if rec.Code != 302 || rec.Header().Get("Location") != want {
			t.Fatal(path)
		}
	}
	codeM := h.emailCode("13400134001@example.org")
	_, regM := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "regular_member",
		"password": "MemberPass#1",
		"email":    "13400134001@example.org", "emailCode": codeM,
	}, "")
	memberTok := regM["accessToken"].(string)

	rec, _ := h.doJSON(http.MethodGet, "/api/v1/portal/admin/overview", nil, memberTok)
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

func TestDeviceStatusAndConcurrentUniqueStoreSafety(t *testing.T) {
	h := newTestHarness(t, nil)

	// Unauthenticated device status -> 401
	rec, _ := h.doJSON(http.MethodGet, "/api/v1/portal/device/status", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated device status, got %d", rec.Code)
	}

	// Authenticated device status -> 200 OK with free quota info
	code := h.emailCode("13200132001@example.org")
	_, reg := h.doJSON(http.MethodPost, "/api/v1/portal/auth/register", map[string]string{
		"username": "dev_user",
		"password": "DevicePass#1",
		"email":    "13200132001@example.org", "emailCode": code,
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

	for _, path := range []string{"/portal", "/portal/admin"} {
		r, _ := h.doJSON("GET", path+"?redirect=https://example.org", nil, "")
		if r.Code != 302 || !strings.HasPrefix(r.Header().Get("Location"), "/") || strings.Contains(r.Header().Get("Location"), "example.org") {
			t.Fatal("unsafe redirect")
		}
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
