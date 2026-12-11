package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/licensing"
)

func TestM7_HTTP_FreeTrials_AccountSwitchNoReset_ToolGates_And_OneMachineOneCode(t *testing.T) {
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0") // 本用例验证首月免费期之外的付费门槛
	srvApp, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		PublicURL: "https://studio.huahua.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	srv := httptest.NewServer(srvApp.Handler)
	defer srv.Close()

	doJSON := func(method, path, token, machineID string, body any) (*http.Response, map[string]any) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if machineID != "" {
			req.Header.Set(licensing.HeaderMachineID, machineID)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, path, err)
		}
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		_ = res.Body.Close()
		return res, out
	}

	machA := "HHM-HTTP-MACA-0001-AAAA"
	machB := "HHM-HTTP-MACB-0002-BBBB"

	// 1. Bootstrap official Admin, then register userA on machA
	adminTok, _ := bootstrapAdminHelper(t, srvApp, srv.URL, "m7_root_admin", "Admin#2026!")

	resRegA, dataRegA := doJSON(http.MethodPost, "/api/v1/auth/register", "", machA, map[string]any{
		"username":    "m7_user_a",
		"password":    "UserA#2026!",
		"displayName": "创作者A",
	})
	if resRegA.StatusCode != http.StatusOK {
		t.Fatalf("register userA failed (%d): %v", resRegA.StatusCode, dataRegA)
	}
	tokA := dataRegA["token"].(string)

	// Invalid machineId header in --mode server must return 400 INVALID_MACHINE_ID
	resBadMach, dataBadMach := doJSON(http.MethodGet, "/api/v1/license/status", tokA, "BAD-MACHINE-FORMAT", nil)
	if resBadMach.StatusCode != http.StatusBadRequest || dataBadMach["errorCode"] != licensing.ErrCodeInvalidMachineID {
		t.Fatalf("expected 400 INVALID_MACHINE_ID on malformed header, got %d %v", resBadMach.StatusCode, dataBadMach)
	}

	// 2. Admin sets global defaultMachineFreeUses = 3
	resQuota, _ := doJSON(http.MethodPost, "/api/v1/admin/licenses/machine-quota", adminTok, "", map[string]any{
		"defaultMachineFreeUses": 3,
	})
	if resQuota.StatusCode != http.StatusOK {
		t.Fatalf("set defaultMachineFreeUses=3 failed: %d", resQuota.StatusCode)
	}

	// 3. userA consumes 3 free uses on machA (including idempotency verification)
	for i := 0; i < 3; i++ {
		resIdem, dataIdem := doJSON(http.MethodPost, "/api/v1/license/consume", tokA, machA, map[string]any{
			"featureId":      "editing.roughcut_run",
			"idempotencyKey": "http-idem-key-1",
		})
		if resIdem.StatusCode != http.StatusOK || int(dataIdem["freeRemaining"].(float64)) != 2 {
			t.Fatalf("idempotent HTTP consume #%d expected rem=2, got %d %v", i+1, resIdem.StatusCode, dataIdem)
		}
	}

	// Use #2: real AI Combat Prompt tool endpoint
	resTool2, dataTool2 := doJSON(http.MethodPost, "/api/v1/creation/combat-prompt", tokA, machA, map[string]any{
		"storyText":      "暴雨夜破庙，白衣剑客拔剑迎战黑衣刺客，竹叶飞溅，双刃交击。",
		"targetTotalSec": 15,
		"style":          "wuxia_sword",
	})
	if resTool2.StatusCode != http.StatusOK {
		t.Fatalf("tool call #2 failed (%d): %v", resTool2.StatusCode, dataTool2)
	}

	// Use #3: real BGM Recommendation tool endpoint
	resTool3, dataTool3 := doJSON(http.MethodPost, "/api/v1/creation/bgm-recommend", tokA, machA, map[string]any{
		"scriptExcerpt": "绝境反击，战鼓雷鸣，命运逆转。",
	})
	if resTool3.StatusCode != http.StatusOK {
		t.Fatalf("tool call #3 failed (%d): %v", resTool3.StatusCode, dataTool3)
	}

	// Use #4: Free trials are now 0/3 -> MUST return 402 Payment Required with TRIAL_EXHAUSTED!
	resTool4, dataTool4 := doJSON(http.MethodPost, "/api/v1/creation/combat-prompt", tokA, machA, map[string]any{
		"storyText":      "第四次调用应被免费次数闸门拦截",
		"targetTotalSec": 15,
	})
	if resTool4.StatusCode != http.StatusPaymentRequired || dataTool4["errorCode"] != licensing.ErrCodeTrialExhausted {
		t.Fatalf("expected 402 TRIAL_EXHAUSTED on 4th call, got %d %v", resTool4.StatusCode, dataTool4)
	}

	// 4. Register a brand-new second account userB on the SAME machA -> free uses MUST NOT reset!
	resRegB, dataRegB := doJSON(http.MethodPost, "/api/v1/auth/register", "", machA, map[string]any{
		"username":    "m7_user_b",
		"password":    "UserB#2026!",
		"displayName": "同机新号B",
	})
	if resRegB.StatusCode != http.StatusOK {
		t.Fatalf("register userB failed: %d", resRegB.StatusCode)
	}
	tokB := dataRegB["token"].(string)

	resBobTry, dataBobTry := doJSON(http.MethodPost, "/api/v1/creation/combat-prompt", tokB, machA, map[string]any{
		"storyText":      "同机切换新账号尝试白嫖免费次数",
		"targetTotalSec": 15,
	})
	if resBobTry.StatusCode != http.StatusPaymentRequired || dataBobTry["errorCode"] != licensing.ErrCodeTrialExhausted {
		t.Fatalf("ACCOUNT SWITCH RESET BUG OVER HTTP: expected 402 TRIAL_EXHAUSTED for userB on machA, got %d %v", resBobTry.StatusCode, dataBobTry)
	}

	// 5. Admin generates a One-Machine-One-Code license (pure perpetual code without wallet tier so unbind cleanly revokes machA access)
	resGen, dataGen := doJSON(http.MethodPost, "/api/v1/admin/licenses/generate", adminTok, "", map[string]any{
		"count":    1,
		"planType": "perpetual",
		"note":     "M7集成验收一机一码",
	})
	if resGen.StatusCode != http.StatusOK {
		t.Fatalf("admin generate license failed (%d): %v", resGen.StatusCode, dataGen)
	}
	code := dataGen["codes"].([]any)[0].(string)

	// machA activates code -> succeeds and immediately unlocks controlled tools!
	resActA, dataActA := doJSON(http.MethodPost, "/api/v1/license/activate", tokA, machA, map[string]any{
		"code": code,
	})
	if resActA.StatusCode != http.StatusOK || dataActA["activated"] != true {
		t.Fatalf("machA activate failed (%d): %v", resActA.StatusCode, dataActA)
	}

	resAfterAct, _ := doJSON(http.MethodPost, "/api/v1/creation/combat-prompt", tokA, machA, map[string]any{
		"storyText":      "激活一机一码后无限畅用",
		"targetTotalSec": 15,
	})
	if resAfterAct.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on machA after license activation, got %d", resAfterAct.StatusCode)
	}

	// machB tries to activate the SAME code -> MUST return 403 MACHINE_MISMATCH!
	resActB, dataActB := doJSON(http.MethodPost, "/api/v1/license/activate", tokB, machB, map[string]any{
		"code": code,
	})
	if resActB.StatusCode != http.StatusForbidden || dataActB["errorCode"] != licensing.ErrCodeMachineMismatch {
		t.Fatalf("expected 403 MACHINE_MISMATCH when machB activates machA's code, got %d %v", resActB.StatusCode, dataActB)
	}

	// userA (bound to machA) tries calling tool from unauthorized machB -> MUST return 403 MACHINE_MISMATCH!
	resCrossCall, dataCrossCall := doJSON(http.MethodPost, "/api/v1/creation/combat-prompt", tokA, machB, map[string]any{
		"storyText":      "异机调用测试",
		"targetTotalSec": 15,
	})
	if resCrossCall.StatusCode != http.StatusForbidden || dataCrossCall["errorCode"] != licensing.ErrCodeMachineMismatch {
		t.Fatalf("expected 403 MACHINE_MISMATCH when machA user calls tool from machB, got %d %v", resCrossCall.StatusCode, dataCrossCall)
	}

	// Admin unbinds code -> machB activates successfully, and machA loses license!
	resUnbind, _ := doJSON(http.MethodPost, "/api/v1/admin/licenses/unbind", adminTok, "", map[string]any{
		"code":   code,
		"reason": "更换主力工作站",
	})
	if resUnbind.StatusCode != http.StatusOK {
		t.Fatalf("admin unbind failed: %d", resUnbind.StatusCode)
	}

	resActB2, _ := doJSON(http.MethodPost, "/api/v1/license/activate", tokA, machB, map[string]any{
		"code": code,
	})
	if resActB2.StatusCode != http.StatusOK {
		t.Fatalf("machB activate after unbind failed: %d", resActB2.StatusCode)
	}
	resCallB2, _ := doJSON(http.MethodPost, "/api/v1/creation/combat-prompt", tokA, machB, map[string]any{
		"storyText":      "解绑换机后在新电脑正常使用",
		"targetTotalSec": 15,
	})
	if resCallB2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on machB after re-activation, got %d", resCallB2.StatusCode)
	}

	// Original machA (with 0 free trials left) now gets 402 TRIAL_EXHAUSTED for userB!
	resOldMachA, dataOldMachA := doJSON(http.MethodPost, "/api/v1/creation/combat-prompt", tokB, machA, map[string]any{
		"storyText":      "原设备已失去该一机一码授权",
		"targetTotalSec": 15,
	})
	if resOldMachA.StatusCode != http.StatusPaymentRequired || dataOldMachA["errorCode"] != licensing.ErrCodeTrialExhausted {
		t.Fatalf("expected 402 TRIAL_EXHAUSTED on unbound machA, got %d %v", resOldMachA.StatusCode, dataOldMachA)
	}
}

func TestM7_ReferenceAccountServer_S2S_BidirectionalHMAC_SecretMasking_And_SingleMachineLogin(t *testing.T) {
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0") // 本用例验证首月免费期之外的付费门槛
	const (
		s2sAppID     = "hh_s2s_cluster_01"
		s2sAppSecret = "s2s_top_secret_hmac_key_2026_dont_leak"
	)

	// 1. Spin up Reference External Account & License Server (core-engine --mode server)
	extApp, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(ext server): %v", err)
	}
	extSrv := httptest.NewServer(extApp.Handler)
	defer extSrv.Close()

	extAdminTok, _ := bootstrapAdminHelper(t, extApp, extSrv.URL, "ext_admin", "Admin#2026!")

	// Configure S2S AppID + AppSecret on Reference Server & enable enforceSingleMachinePerAccount
	saveSrvCfgBody, _ := json.Marshal(map[string]any{
		"mode":                         "builtin",
		"appId":                        s2sAppID,
		"appSecret":                    s2sAppSecret,
		"acceptIncomingSignedRequests": true,
	})
	reqSaveSrv, _ := http.NewRequest(http.MethodPost, extSrv.URL+"/api/v1/admin/account-server/config", bytes.NewReader(saveSrvCfgBody))
	reqSaveSrv.Header.Set("Authorization", "Bearer "+extAdminTok)
	reqSaveSrv.Header.Set("Content-Type", "application/json")
	resSaveSrv, err := http.DefaultClient.Do(reqSaveSrv)
	if err != nil || resSaveSrv.StatusCode != http.StatusOK {
		t.Fatalf("save server s2s config failed: err=%v status=%d", err, resSaveSrv.StatusCode)
	}
	_ = resSaveSrv.Body.Close()

	// Verify GET /api/v1/admin/account-server/config NEVER echoes plaintext appSecret!
	reqGetCfg, _ := http.NewRequest(http.MethodGet, extSrv.URL+"/api/v1/admin/account-server/config", nil)
	reqGetCfg.Header.Set("Authorization", "Bearer "+extAdminTok)
	resGetCfg, err := http.DefaultClient.Do(reqGetCfg)
	if err != nil || resGetCfg.StatusCode != http.StatusOK {
		t.Fatalf("get account-server config failed: %v", err)
	}
	rawCfgGet, _ := io.ReadAll(resGetCfg.Body)
	_ = resGetCfg.Body.Close()
	if strings.Contains(string(rawCfgGet), s2sAppSecret) || !strings.Contains(string(rawCfgGet), `"******"`) {
		t.Fatalf("SECURITY FAILURE: GET /api/v1/admin/account-server/config leaked appSecret or missed mask: %s", string(rawCfgGet))
	}

	// Enable enforceSingleMachinePerAccount on Reference Server & create a team account
	polBody, _ := json.Marshal(map[string]any{"enforceSingleMachinePerAccount": true})
	reqPol, _ := http.NewRequest(http.MethodPost, extSrv.URL+"/api/v1/admin/licenses/machine-quota", bytes.NewReader(polBody))
	reqPol.Header.Set("Authorization", "Bearer "+extAdminTok)
	reqPol.Header.Set("Content-Type", "application/json")
	resPol, _ := http.DefaultClient.Do(reqPol)
	_ = resPol.Body.Close()

	createUserBody, _ := json.Marshal(map[string]any{
		"username":    "vip_editor",
		"password":    "VipPass#2026",
		"displayName": "签约剪辑师",
		"role":        "member",
	})
	reqCU, _ := http.NewRequest(http.MethodPost, extSrv.URL+"/api/v1/admin/users/create", bytes.NewReader(createUserBody))
	reqCU.Header.Set("Authorization", "Bearer "+extAdminTok)
	reqCU.Header.Set("Content-Type", "application/json")
	resCU, _ := http.DefaultClient.Do(reqCU)
	_ = resCU.Body.Close()

	// 2. Forged S2S signature to Reference Server MUST be blocked with 403 SIGNATURE_INVALID!
	reqForgedS2S, _ := http.NewRequest(http.MethodPost, extSrv.URL+"/api/v1/license/handshake",
		strings.NewReader(`{"machineId":"HHM-1111-2222-3333-4444"}`))
	reqForgedS2S.Header.Set("Content-Type", "application/json")
	reqForgedS2S.Header.Set(licensing.HeaderAppID, s2sAppID)
	reqForgedS2S.Header.Set(licensing.HeaderTimestamp, "1764900000")
	reqForgedS2S.Header.Set(licensing.HeaderNonce, "badnonce")
	reqForgedS2S.Header.Set(licensing.HeaderSignature, "deadbeef0000")
	resForgedS2S, err := http.DefaultClient.Do(reqForgedS2S)
	if err != nil {
		t.Fatalf("forged S2S request err: %v", err)
	}
	_ = resForgedS2S.Body.Close()
	if resForgedS2S.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on forged S2S signature, got %d", resForgedS2S.StatusCode)
	}

	// 3. Spin up Client Instance (--mode local) pointing in `remote` mode to extSrv!
	t.Setenv("HUAHUA_TEST_MACHINE_ID", "HHM-CLNT-WORK-0001-AAAA")
	localApp, err := BuildApp(AppConfig{
		Mode:      "local",
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(local): %v", err)
	}
	localSrv := httptest.NewServer(localApp.Handler)
	defer localSrv.Close()

	saveClientCfg, _ := json.Marshal(map[string]any{
		"mode":      "remote",
		"serverUrl": extSrv.URL,
		"appId":     s2sAppID,
		"appSecret": s2sAppSecret,
	})
	resSaveClient, err := http.Post(localSrv.URL+"/api/v1/admin/account-server/config", "application/json", bytes.NewReader(saveClientCfg))
	if err != nil || resSaveClient.StatusCode != http.StatusOK {
		t.Fatalf("save client remote config failed: err=%v status=%d", err, resSaveClient.StatusCode)
	}
	_ = resSaveClient.Body.Close()

	// Test One-Click Connectivity Probe (`POST /api/v1/admin/account-server/test`)
	resProbe, err := http.Post(localSrv.URL+"/api/v1/admin/account-server/test", "application/json", strings.NewReader(`{}`))
	if err != nil || resProbe.StatusCode != http.StatusOK {
		t.Fatalf("account-server/test probe failed: err=%v status=%d", err, resProbe.StatusCode)
	}
	var probeOut map[string]any
	_ = json.NewDecoder(resProbe.Body).Decode(&probeOut)
	_ = resProbe.Body.Close()
	if probeOut["signatureVerified"] != true {
		t.Fatalf("expected signatureVerified=true on probe, got %v", probeOut)
	}

	// External login on Machine-1 succeeds and binds vip_editor -> HHM-CLNT-WORK-0001-AAAA
	resLogin1, err := http.Post(localSrv.URL+"/api/v1/auth/external-login", "application/json",
		strings.NewReader(`{"username":"vip_editor","password":"VipPass#2026"}`))
	if err != nil || resLogin1.StatusCode != http.StatusOK {
		t.Fatalf("external-login on Machine-1 failed: err=%v status=%d", err, resLogin1.StatusCode)
	}
	_ = resLogin1.Body.Close()

	// Switch simulated local hardware to Machine-2 -> login succeeds and rebinds to Machine-2
	t.Setenv("HUAHUA_TEST_MACHINE_ID", "HHM-CLNT-WORK-0002-BBBB")
	resLogin2, err := http.Post(localSrv.URL+"/api/v1/auth/external-login", "application/json",
		strings.NewReader(`{"username":"vip_editor","password":"VipPass#2026"}`))
	if err != nil {
		t.Fatalf("external-login on Machine-2 err: %v", err)
	}
	var login2Out map[string]any
	_ = json.NewDecoder(resLogin2.Body).Decode(&login2Out)
	_ = resLogin2.Body.Close()
	// v6.9.8：取消一机一码换机限制——换电脑登录直接成功（同一时间只保留最新登录的电脑在线）
	if resLogin2.StatusCode != http.StatusOK {
		t.Fatalf("expected Machine-2 login to succeed and rebind, got %d %v", resLogin2.StatusCode, login2Out)
	}
}

func TestM7_Adversarial_HTTP_IdempotencyHeaderBlockedOnTools_And_BonusCodeUnbindIsolation(t *testing.T) {
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0") // 本用例验证首月免费期之外的付费门槛
	srvApp, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	srv := httptest.NewServer(srvApp.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, srvApp, srv.URL, "adv_admin", "Admin#2026!")
	userTok, _ := registerHelper(t, srv.URL, "adv_user", "User#2026!", "测试用户")

	machA := "HHM-ADV0-0001-AAAA-1111"
	machC := "HHM-ADV0-0003-CCCC-3333"

	doReqWithHeaders := func(method, path, token, machineID, idemHdr string, body any) (*http.Response, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if machineID != "" {
			req.Header.Set(licensing.HeaderMachineID, machineID)
		}
		if idemHdr != "" {
			req.Header.Set("X-Huahua-Idempotency-Key", idemHdr)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		_ = res.Body.Close()
		return res, out
	}

	// Set defaultMachineFreeUses = 1
	doReqWithHeaders(http.MethodPost, "/api/v1/admin/licenses/machine-quota", adminTok, "", "", map[string]any{
		"defaultMachineFreeUses": 1,
		"machineId":              machC,
		"freeTotal":              0,
	})

	// 1. Trigger a 400 Bad Request with X-Huahua-Idempotency-Key="evil-key" -> must NOT mint a free-pass token!
	rBad, _ := doReqWithHeaders(http.MethodPost, "/api/v1/creation/combat-prompt", userTok, machA, "evil-key", map[string]any{
		"storyText": "", // Invalid empty storyText -> 400 rollback
	})
	if rBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty storyText, got %d", rBad.StatusCode)
	}

	// 2. First valid call on machA with X-Huahua-Idempotency-Key="evil-key" consumes the 1 free use (1 -> 0)
	rOk1, _ := doReqWithHeaders(http.MethodPost, "/api/v1/creation/combat-prompt", userTok, machA, "evil-key", map[string]any{
		"storyText":      "第一段真实打戏消耗唯一一次免费额度",
		"targetTotalSec": 15,
	})
	if rOk1.StatusCode != http.StatusOK {
		t.Fatalf("expected 1st valid call to succeed, got %d", rOk1.StatusCode)
	}

	// 3. Second valid call reusing SAME X-Huahua-Idempotency-Key="evil-key" MUST be blocked with 402 TRIAL_EXHAUSTED!
	rBypassAttempt, outBypass := doReqWithHeaders(http.MethodPost, "/api/v1/creation/bgm-recommend", userTok, machA, "evil-key", map[string]any{
		"scriptExcerpt": "企图复用 X-Huahua-Idempotency-Key 白嫖新工具调用",
	})
	if rBypassAttempt.StatusCode != http.StatusPaymentRequired || outBypass["errorCode"] != licensing.ErrCodeTrialExhausted {
		t.Fatalf("IDEMPOTENCY HEADER BYPASS ON TOOL ROUTE: expected 402 TRIAL_EXHAUSTED, got %d %v", rBypassAttempt.StatusCode, outBypass)
	}

	// 4. Activate built-in HHCODE-DEMO-2026-VIP8 (which carries grantPoints=300, grantTier="pro_yearly") on machA -> works on machA
	rActDemo, _ := doReqWithHeaders(http.MethodPost, "/api/v1/license/activate", userTok, machA, "", map[string]any{
		"code": "HHCODE-DEMO-2026-VIP8",
	})
	if rActDemo.StatusCode != http.StatusOK {
		t.Fatalf("activate HHCODE-DEMO-2026-VIP8 failed: %d", rActDemo.StatusCode)
	}
	rUseDemo, _ := doReqWithHeaders(http.MethodPost, "/api/v1/creation/bgm-recommend", userTok, machA, "", map[string]any{
		"scriptExcerpt": "激活随码权益后在 machA 正常使用",
	})
	if rUseDemo.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on machA with active HHCODE-DEMO-2026-VIP8, got %d", rUseDemo.StatusCode)
	}

	// 5. Admin unbinds HHCODE-DEMO-2026-VIP8 -> BOTH machA and machC MUST immediately return 402 TRIAL_EXHAUSTED!
	rUnbindDemo, _ := doReqWithHeaders(http.MethodPost, "/api/v1/admin/licenses/unbind", adminTok, "", "", map[string]any{
		"code":   "HHCODE-DEMO-2026-VIP8",
		"reason": "验证随码附赠积分与会员解绑回收隔离",
	})
	if rUnbindDemo.StatusCode != http.StatusOK {
		t.Fatalf("unbind HHCODE-DEMO-2026-VIP8 failed: %d", rUnbindDemo.StatusCode)
	}

	for _, targetMach := range []string{machA, machC} {
		rAfterUnbind, outAfter := doReqWithHeaders(http.MethodPost, "/api/v1/creation/bgm-recommend", userTok, targetMach, "", map[string]any{
			"scriptExcerpt": "解绑后原设备与异机均不可凭残留随码权益穿透",
		})
		if rAfterUnbind.StatusCode != http.StatusPaymentRequired || outAfter["errorCode"] != licensing.ErrCodeTrialExhausted {
			t.Fatalf("ATTACHED BENEFIT UNBIND LEAK on %s: expected 402 TRIAL_EXHAUSTED, got %d %v", targetMach, rAfterUnbind.StatusCode, outAfter)
		}
	}
}
