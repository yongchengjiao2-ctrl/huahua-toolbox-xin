package entitlement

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

	"huahua-toolbox/core-engine/internal/catalog"
)

func newTestService(t *testing.T, clock *time.Time) *Service {
	t.Helper()
	nowFn := time.Now
	if clock != nil {
		nowFn = func() time.Time { return *clock }
	}
	svc, err := NewService(Config{
		DataDir:             t.TempDir(),
		DefaultMachineTrial: 10,
		InitialAntiCrack:    AntiCrackL2CloudCore,
		Now:                 nowFn,
	})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	return svc
}

func TestCatalogCoverageAndDefaultTiers(t *testing.T) {
	svc := newTestService(t, nil)

	rules := svc.ListFeatureRules()
	if len(rules) != 47 {
		t.Fatalf("expected 47 total features (45 catalog + 2 skill hub granular rules), got %d", len(rules))
	}

	// Ensure every single tool in catalog.AllTools() has a rule in the matrix.
	for _, tool := range catalog.AllTools() {
		r, ok := svc.GetFeatureRule(tool.ID)
		if !ok {
			t.Errorf("catalog tool %q (%s) missing from entitlement matrix", tool.ID, tool.Name)
			continue
		}
		if !IsValidUnlockTier(r.UnlockTier) {
			t.Errorf("tool %q has invalid unlock tier %q", tool.ID, r.UnlockTier)
		}
	}

	// Ensure both Skill Hub items exist with exact expected tiers.
	browseRule, ok := svc.GetFeatureRule("skill-hub-browse")
	if !ok || browseRule.UnlockTier != TierFreeForever {
		t.Fatalf("expected skill-hub-browse to be free_forever, got ok=%v tier=%q", ok, browseRule.UnlockTier)
	}
	importProRule, ok := svc.GetFeatureRule("skill-hub-import-pro")
	if !ok || importProRule.UnlockTier != TierPaidOnly || !importProRule.CloudCoreProtected {
		t.Fatalf("expected skill-hub-import-pro to be paid_only + cloudCoreProtected, got %+v", importProRule)
	}

	var freeCnt, trialCnt, paidCnt, standaloneCnt int
	for _, r := range rules {
		switch r.UnlockTier {
		case TierFreeForever:
			freeCnt++
		case TierTrialThenPaid:
			trialCnt++
		case TierPaidOnly:
			paidCnt++
		}
		if r.StandaloneDownloadable {
			standaloneCnt++
		}
		if r.DisplayPriceNote == "" {
			t.Errorf("expected default displayPriceNote on feature %q", r.FeatureID)
		}
	}
	if freeCnt != 18 || trialCnt != 12 || paidCnt != 17 {
		t.Fatalf("unexpected tier counts: free=%d trial=%d paid=%d (want 18/12/17)", freeCnt, trialCnt, paidCnt)
	}
	if standaloneCnt != 16 {
		t.Fatalf("expected 16 default standaloneDownloadable tools, got %d", standaloneCnt)
	}
	for _, saID := range []string{"huahua-edit", "drama-roughcut", "smart-mix", "first-frame", "combat-prompt", "desktop-pet", "usage-guide"} {
		if r, ok := svc.GetFeatureRule(saID); !ok || !r.StandaloneDownloadable {
			t.Errorf("expected %q to default to standaloneDownloadable=true, got %+v", saID, r)
		}
	}
	for _, nonSaID := range []string{"home", "admin-settings", "skill-hub-browse", "skill-hub-import-pro"} {
		if r, ok := svc.GetFeatureRule(nonSaID); !ok || r.StandaloneDownloadable {
			t.Errorf("expected %q to default to standaloneDownloadable=false, got %+v", nonSaID, r)
		}
	}

	// Verify key core IP features are marked cloudCoreProtected.
	for _, id := range []string{
		"combat-prompt",
		"overseas-drama-ranking",
		"yingce-collab-canvas",
		"huahua-edit",
		"codex-edit",
		"drama-roughcut",
		"production-workflow",
		"series-workflow",
		"smart-mix",
		"bgm-recommender",
		"ai-manga-assistant",
		"skill-hub-import-pro",
	} {
		r, ok := svc.GetFeatureRule(id)
		if !ok || !r.CloudCoreProtected {
			t.Errorf("expected %q to have cloudCoreProtected=true, got %+v", id, r)
		}
	}
}

func TestThreeTierAccessDecisions(t *testing.T) {
	svc := newTestService(t, nil)

	freeUserWithTrial := UserEntitlementState{
		UserID:         "usr_free_1",
		Role:           "member",
		MachineID:      "HW-FREE-001",
		MembershipTier: "free",
		FreeTotal:      10,
		FreeUsed:       4,
		FreeRemaining:  6,
	}

	// 1. free_forever is always allowed with zero trial charge.
	dHome := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "home", User: freeUserWithTrial})
	if !dHome.Allowed || dHome.ReasonCode != ReasonFreeForever || dHome.StatusLabel != StatusLabelFreeForever || dHome.RequiresTrialCharge {
		t.Fatalf("unexpected decision for free_forever: %+v", dHome)
	}

	// 2. trial_then_paid allows trial when remaining > 0.
	dTrial := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "first-frame", User: freeUserWithTrial})
	if !dTrial.Allowed || dTrial.ReasonCode != ReasonTrialAllowed || dTrial.StatusLabel != StatusLabelTrialActive || !dTrial.RequiresTrialCharge {
		t.Fatalf("unexpected decision for trial_then_paid with quota: %+v", dTrial)
	}

	// 3. paid_only MUST strictly deny free user with 402 FEATURE_LOCKED_PAID_ONLY even if FreeRemaining > 0!
	dPaid := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "combat-prompt", User: freeUserWithTrial})
	if dPaid.Allowed || dPaid.ReasonCode != ReasonFeatureLockedPaidOnly || dPaid.HTTPStatus != http.StatusPaymentRequired || dPaid.StatusLabel != StatusLabelLockedPaid || !dPaid.CloudOnly {
		t.Fatalf("expected 402 FEATURE_LOCKED_PAID_ONLY + cloudOnly for free user on combat-prompt, got: %+v", dPaid)
	}

	// 4. Exhausted trial user: free_forever STILL works, trial_then_paid returns 402 TRIAL_EXHAUSTED.
	exhaustedUser := freeUserWithTrial
	exhaustedUser.FreeRemaining = 0
	exhaustedUser.FreeUsed = 10

	if d := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "team-chat", User: exhaustedUser}); !d.Allowed || d.ReasonCode != ReasonFreeForever {
		t.Fatalf("free_forever should remain allowed even when trial exhausted, got: %+v", d)
	}
	if d := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "first-frame", User: exhaustedUser}); d.Allowed || d.ReasonCode != ReasonTrialExhausted || d.HTTPStatus != http.StatusPaymentRequired {
		t.Fatalf("expected 402 TRIAL_EXHAUSTED on first-frame, got: %+v", d)
	}

	// 5. Paid membership unlocks both trial_then_paid and paid_only with PAID_UNLOCKED & 「已付费解锁」.
	paidMember := exhaustedUser
	paidMember.MembershipTier = "pro_monthly"
	paidMember.HasPaidMember = true

	dMember := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "combat-prompt", User: paidMember})
	if !dMember.Allowed || dMember.ReasonCode != ReasonPaidUnlocked || dMember.StatusLabel != StatusLabelPaidUnlocked || dMember.RequiresTrialCharge {
		t.Fatalf("expected PAID_UNLOCKED for pro_monthly member, got: %+v", dMember)
	}

	// 6. Valid one-machine-one-code license also unlocks paid_only.
	licensedUser := exhaustedUser
	licensedUser.HasValidLicense = true
	licensedUser.LicenseCode = "HH-PRO-2026-ABCD"
	if d := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "overseas-drama-ranking", User: licensedUser}); !d.Allowed || d.ReasonCode != ReasonPaidUnlocked || d.AccessSource != "license" {
		t.Fatalf("expected license unlock on overseas-drama-ranking, got: %+v", d)
	}

	// 7. Frozen machine is blocked with 403 MACHINE_FROZEN on non-free tools.
	frozenUser := paidMember
	frozenUser.MachineFrozen = true
	if d := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "combat-prompt", User: frozenUser}); d.Allowed || d.ReasonCode != ReasonMachineFrozen || d.HTTPStatus != http.StatusForbidden {
		t.Fatalf("expected 403 MACHINE_FROZEN on frozen device, got: %+v", d)
	}

	// 8. GetMatrixForUser returns exact Chinese labels & summary for free user with trial quota.
	matrix := svc.GetMatrixForUser(freeUserWithTrial)
	if matrix.Summary.TotalFeatures != 47 || matrix.Summary.FreeForeverCount != 18 || matrix.Summary.TrialThenPaidCount != 12 || matrix.Summary.PaidOnlyCount != 17 {
		t.Fatalf("unexpected matrix summary: %+v", matrix.Summary)
	}
	if matrix.Summary.LockedCount != 17 || matrix.Summary.TrialActiveCount != 12 || matrix.Summary.UnlockedCount != 30 {
		t.Fatalf("unexpected unlock counts for free user with trial: %+v", matrix.Summary)
	}
	seenLabels := map[string]bool{}
	for _, it := range matrix.Items {
		seenLabels[it.StatusLabel] = true
	}
	for _, want := range []string{StatusLabelFreeForever, StatusLabelTrialActive, StatusLabelLockedPaid} {
		if !seenLabels[want] {
			t.Errorf("expected Chinese status label %q in user matrix", want)
		}
	}
}

func TestAdminHotUpdateAndPersistence(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, InitialAntiCrack: AntiCrackL2CloudCore})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	freeUser := UserEntitlementState{
		UserID:         "usr_hot_1",
		MachineID:      "HW-HOT-001",
		MembershipTier: "free",
		FreeTotal:      10,
		FreeRemaining:  5,
	}

	// Initially overseas-drama-ranking is paid_only -> blocked.
	if d := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "overseas-drama-ranking", User: freeUser}); d.Allowed || d.ReasonCode != ReasonFeatureLockedPaidOnly {
		t.Fatalf("expected initial lock on overseas-drama-ranking, got: %+v", d)
	}

	// Admin hot-switches overseas-drama-ranking to trial_then_paid while keeping cloudCoreProtected=true.
	updated, err := svc.AdminUpdateFeatureRule("overseas-drama-ranking", TierTrialThenPaid, true)
	if err != nil {
		t.Fatalf("AdminUpdateFeatureRule failed: %v", err)
	}
	if updated.UnlockTier != TierTrialThenPaid || !updated.CloudCoreProtected {
		t.Fatalf("unexpected updated rule: %+v", updated)
	}

	// Free user immediately gains TRIAL_ALLOWED!
	if d := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "overseas-drama-ranking", User: freeUser}); !d.Allowed || d.ReasonCode != ReasonTrialAllowed || !d.CloudOnly {
		t.Fatalf("expected immediate hot-update TRIAL_ALLOWED + cloudOnly, got: %+v", d)
	}

	// Admin toggles AllowTrialOverride on combat-prompt (remains paid_only tier, but allows limited trial).
	allowTrial := true
	if _, err := svc.AdminUpdateFeatureRuleAdvanced(FeatureRuleUpdateInput{
		FeatureID:          "combat-prompt",
		AllowTrialOverride: &allowTrial,
		UpdatedBy:          "boss_admin",
	}); err != nil {
		t.Fatalf("AdminUpdateFeatureRuleAdvanced failed: %v", err)
	}
	if d := svc.EvaluateAccess(AccessEvalRequest{FeatureID: "combat-prompt", User: freeUser}); !d.Allowed || d.ReasonCode != ReasonTrialAllowed {
		t.Fatalf("expected trial override to unlock combat-prompt for trial user, got: %+v", d)
	}

	// Reload fresh Service from the same DataDir and verify hot updates persisted!
	reloaded, err := NewService(Config{DataDir: dir})
	if err != nil {
		t.Fatalf("reload NewService failed: %v", err)
	}
	r1, ok := reloaded.GetFeatureRule("overseas-drama-ranking")
	if !ok || r1.UnlockTier != TierTrialThenPaid || !r1.CloudCoreProtected {
		t.Fatalf("expected persisted rule after restart, got: %+v", r1)
	}
	r2, ok := reloaded.GetFeatureRule("combat-prompt")
	if !ok || !r2.AllowTrialOverride {
		t.Fatalf("expected persisted allowTrialOverride on combat-prompt, got: %+v", r2)
	}
}

func TestCloudVaultEncryptionZeroLeakAndNoStoreHeaders(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, InitialAntiCrack: AntiCrackL2CloudCore})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	const secretDirective = "SUPER_SECRET_CORE_DIRECTIVE_998877_NEVER_EXPOSED_TO_CLIENT"
	const secretPrivateBlock = "PRIVATE_INTERNAL_CHOREOGRAPHY_FORMULA_665544"
	const unusedLexiconText = "UNUSED_STYLE_SECRET_LEXICON_SHOULD_NOT_LEAK"

	meta, err := svc.AdminUpsertVaultAsset(UpsertVaultAssetInput{
		ID:              "combat-custom-secret",
		FeatureID:       "combat-prompt",
		Name:            "商业机密打戏模板测试",
		Category:        VaultCategoryCombatLexicon,
		RequiredParams:  []string{"hero", "style"},
		SystemDirective: secretDirective,
		SecretWeights: map[string]float64{
			"secret_alpha_coeff": 0.63,
			"secret_beta_coeff":  0.37,
		},
		LexiconEntries: map[string]string{
			"sword": "长剑破风低机位跟拍，寒光弧线精准切镜",
			"spear": unusedLexiconText,
		},
		RenderTemplate: "[[PRIVATE:" + secretPrivateBlock + "]]分镜主角：{{hero}}\n技法执行：{{#lexicon:style}}\n综合评分：{{computed.score}}",
		UpdatedBy:      "admin_tester",
	})
	if err != nil {
		t.Fatalf("AdminUpsertVaultAsset failed: %v", err)
	}
	if !meta.Encrypted || meta.SHA256Digest == "" {
		t.Fatalf("expected encrypted metadata with digest, got %+v", meta)
	}

	// 1. Verify zero plaintext secret on disk (AES-256-GCM at rest).
	vaultDiskBytes, err := os.ReadFile(filepath.Join(dir, "entitlement_cloud_vault.json"))
	if err != nil {
		t.Fatalf("read vault file failed: %v", err)
	}
	diskStr := string(vaultDiskBytes)
	for _, forbidden := range []string{secretDirective, secretPrivateBlock, unusedLexiconText, "secret_alpha_coeff", "长剑破风低机位跟拍"} {
		if strings.Contains(diskStr, forbidden) {
			t.Fatalf("SECURITY VIOLATION: plaintext secret %q found on disk in cloud vault file!", forbidden)
		}
	}

	// Setup HTTP test server with user role switcher via header.
	mux := http.NewServeMux()
	opts := RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			uid := r.Header.Get("X-Test-User")
			if uid == "" {
				return "", "", "", false
			}
			role := r.Header.Get("X-Test-Role")
			if role == "" {
				role = "member"
			}
			return uid, uid, role, true
		},
		RequireAdmin: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			if r.Header.Get("X-Test-Role") == "admin" {
				return r.Header.Get("X-Test-User"), "admin", true
			}
			return "", "", false
		},
		ResolveUserState: func(r *http.Request, userID, username, role string) UserEntitlementState {
			paid := r.Header.Get("X-Test-Paid") == "1"
			return UserEntitlementState{
				UserID:         userID,
				Username:       username,
				Role:           role,
				IsAdmin:        role == "admin",
				MachineID:      r.Header.Get(HeaderMachineID),
				HasPaidMember:  paid,
				MembershipTier: map[bool]string{true: "pro_yearly", false: "free"}[paid],
				FreeTotal:      10,
				FreeRemaining:  8,
			}
		},
	}
	svc.RegisterRoutes(mux, opts)

	// 2. Free user calling /api/v1/entitlement/cloud-exec on paid_only asset -> MUST return 402 FEATURE_LOCKED_PAID_ONLY.
	freeBody := `{"assetId":"combat-custom-secret","params":{"hero":"萧炎","style":"sword"}}`
	reqFree := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/cloud-exec", strings.NewReader(freeBody))
	reqFree.Header.Set("X-Test-User", "usr_free")
	reqFree.Header.Set(HeaderMachineID, "HW-FREE-99")
	recFree := httptest.NewRecorder()
	mux.ServeHTTP(recFree, reqFree)

	if recFree.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 Payment Required for free user on paid_only cloud-exec, got %d body=%s", recFree.Code, recFree.Body.String())
	}
	var errResp map[string]any
	_ = json.Unmarshal(recFree.Body.Bytes(), &errResp)
	if errResp["errorCode"] != ReasonFeatureLockedPaidOnly {
		t.Fatalf("expected errorCode=%s, got %+v", ReasonFeatureLockedPaidOnly, errResp)
	}

	// 3. Paid user calling /api/v1/entitlement/cloud-exec -> 200 OK, rendered output, ZERO secret leakage, strict no-store headers!
	reqPaid := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/cloud-exec", strings.NewReader(freeBody))
	reqPaid.Header.Set("X-Test-User", "usr_vip")
	reqPaid.Header.Set("X-Test-Paid", "1")
	reqPaid.Header.Set(HeaderMachineID, "HW-VIP-01")
	recPaid := httptest.NewRecorder()
	mux.ServeHTTP(recPaid, reqPaid)

	if recPaid.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for paid user cloud-exec, got %d body=%s", recPaid.Code, recPaid.Body.String())
	}
	if cc := recPaid.Header().Get("Cache-Control"); cc != HeaderCacheControlNoStore {
		t.Fatalf("expected Cache-Control=%q, got %q", HeaderCacheControlNoStore, cc)
	}
	if pragma := recPaid.Header().Get("Pragma"); pragma != "no-cache" {
		t.Fatalf("expected Pragma=no-cache, got %q", pragma)
	}
	if prot := recPaid.Header().Get(HeaderHuahuaProtection); prot != HeaderProtectionValue {
		t.Fatalf("expected %s=%q, got %q", HeaderHuahuaProtection, HeaderProtectionValue, prot)
	}

	rawResp := recPaid.Body.String()
	for _, forbidden := range []string{secretDirective, secretPrivateBlock, unusedLexiconText, "secret_alpha_coeff", "{{hero}}", "{{#lexicon"} {
		if strings.Contains(rawResp, forbidden) {
			t.Fatalf("SECURITY VIOLATION: secret/template string %q leaked in cloud-exec HTTP response: %s", forbidden, rawResp)
		}
	}
	var execRes CloudExecResult
	if err := json.Unmarshal(recPaid.Body.Bytes(), &execRes); err != nil {
		t.Fatalf("decode CloudExecResult failed: %v", err)
	}
	if !strings.Contains(execRes.Output, "萧炎") || !strings.Contains(execRes.Output, "长剑破风低机位跟拍") {
		t.Fatalf("expected rendered output to include caller params & matched lexicon, got: %q", execRes.Output)
	}

	// 4. Admin vault list returns metadata only, zero plaintext secrets.
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/admin/anticrack/vault", nil)
	reqList.Header.Set("X-Test-User", "usr_admin")
	reqList.Header.Set("X-Test-Role", "admin")
	recList := httptest.NewRecorder()
	mux.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200 on admin vault list, got %d", recList.Code)
	}
	if strings.Contains(recList.Body.String(), secretDirective) || strings.Contains(recList.Body.String(), "encryptedBody") {
		t.Fatalf("admin vault metadata list must never expose secrets or ciphertext body")
	}
}

func TestL3StrictDRM_RollingToken_AntiScrape429_AndWatermarkTrace(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)

	// Configure L3_STRICT_DRM via admin HTTP API with tight anti-scrape burst threshold (3 req / 5s).
	mux := http.NewServeMux()
	opts := RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			uid := r.Header.Get("X-Test-User")
			if uid == "" {
				return "", "", "", false
			}
			role := r.Header.Get("X-Test-Role")
			if role == "" {
				role = "member"
			}
			return uid, uid, role, true
		},
		RequireAdmin: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			if r.Header.Get("X-Test-Role") == "admin" {
				return r.Header.Get("X-Test-User"), "superadmin", true
			}
			return "", "", false
		},
		ResolveUserState: func(r *http.Request, userID, username, role string) UserEntitlementState {
			return UserEntitlementState{
				UserID:          userID,
				Username:        username,
				Role:            role,
				IsAdmin:         role == "admin",
				MachineID:       r.Header.Get(HeaderMachineID),
				HasValidLicense: true,
				MembershipTier:  "studio_flagship",
				HasPaidMember:   true,
			}
		},
	}
	svc.RegisterRoutes(mux, opts)

	// Switch to L3_STRICT_DRM via admin endpoint.
	cfgBody := `{"level":"L3_STRICT_DRM","sessionTokenTtlSeconds":600,"rateLimitWindowSeconds":60,"rateLimitMaxRequests":5,"burstWindowSeconds":5,"burstThresholdRequests":3}`
	reqCfg := httptest.NewRequest(http.MethodPost, "/api/v1/admin/anticrack/config", strings.NewReader(cfgBody))
	reqCfg.Header.Set("X-Test-User", "admin_01")
	reqCfg.Header.Set("X-Test-Role", "admin")
	recCfg := httptest.NewRecorder()
	mux.ServeHTTP(recCfg, reqCfg)
	if recCfg.Code != http.StatusOK {
		t.Fatalf("failed to set L3_STRICT_DRM: %d %s", recCfg.Code, recCfg.Body.String())
	}

	cfg := svc.GetAntiCrackConfig()
	if cfg.Level != AntiCrackL3StrictDRM || !cfg.DesktopPolicy.DisableDevTools || !cfg.DesktopPolicy.DisableContextMenu || !cfg.DesktopPolicy.BlockLocalCacheDump {
		t.Fatalf("L3 desktop policy invariants not enforced: %+v", cfg)
	}

	execPayload := `{"assetId":"combat-seedance-v2-core","params":{"hero":"陆雪琪","scene":"青云暴雨夜","style":"wuxia_sword"}}`

	// 1. Missing rolling session token in L3 -> 401 SESSION_TOKEN_MISSING.
	reqNoTok := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/cloud-exec", strings.NewReader(execPayload))
	reqNoTok.Header.Set("X-Test-User", "usr_leaker_42")
	reqNoTok.Header.Set(HeaderMachineID, "HW-LEAK-8899")
	recNoTok := httptest.NewRecorder()
	mux.ServeHTTP(recNoTok, reqNoTok)
	if recNoTok.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when rolling token missing in L3, got %d body=%s", recNoTok.Code, recNoTok.Body.String())
	}

	// 2. Mint valid L3 rolling session token bound to usr_leaker_42 + HW-LEAK-8899 + nonce.
	reqMint := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/session-token", strings.NewReader(`{"machineId":"HW-LEAK-8899"}`))
	reqMint.Header.Set("X-Test-User", "usr_leaker_42")
	recMint := httptest.NewRecorder()
	mux.ServeHTTP(recMint, reqMint)
	if recMint.Code != http.StatusOK {
		t.Fatalf("mint rolling token failed: %d %s", recMint.Code, recMint.Body.String())
	}
	var mintResp struct {
		OK           bool                `json:"ok"`
		SessionToken RollingSessionToken `json:"sessionToken"`
	}
	if err := json.Unmarshal(recMint.Body.Bytes(), &mintResp); err != nil || mintResp.SessionToken.Token == "" {
		t.Fatalf("invalid mint response: %v %s", err, recMint.Body.String())
	}
	if mintResp.SessionToken.TTLSeconds > MaxL3RollingTokenTTLSeconds {
		t.Fatalf("L3 session token TTL exceeded 15 minutes: %d", mintResp.SessionToken.TTLSeconds)
	}

	// 3. Wrong machineId with stolen token -> rejected 401 SESSION_TOKEN_INVALID!
	reqStolen := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/cloud-exec", strings.NewReader(execPayload))
	reqStolen.Header.Set("X-Test-User", "usr_leaker_42")
	reqStolen.Header.Set(HeaderMachineID, "HW-OTHER-PC")
	reqStolen.Header.Set(HeaderSessionToken, mintResp.SessionToken.Token)
	reqStolen.Header.Set(HeaderSessionNonce, mintResp.SessionToken.Nonce)
	recStolen := httptest.NewRecorder()
	mux.ServeHTTP(recStolen, reqStolen)
	if recStolen.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when rolling token machineId mismatches, got %d", recStolen.Code)
	}

	// 4. Valid L3 requests 1..3 succeed and embed invisible forensic watermark; request 4 triggers 429 ANTI_SCRAPE_THROTTLED!
	var watermarkedOutput string
	for i := 1; i <= 4; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/cloud-exec", strings.NewReader(execPayload))
		req.RemoteAddr = "203.0.113.77:54321"
		req.Header.Set("X-Test-User", "usr_leaker_42")
		req.Header.Set(HeaderMachineID, "HW-LEAK-8899")
		req.Header.Set(HeaderSessionToken, mintResp.SessionToken.Token)
		req.Header.Set(HeaderSessionNonce, mintResp.SessionToken.Nonce)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if i <= 3 {
			if rec.Code != http.StatusOK {
				t.Fatalf("L3 request #%d expected 200, got %d body=%s", i, rec.Code, rec.Body.String())
			}
			var res CloudExecResult
			_ = json.Unmarshal(rec.Body.Bytes(), &res)
			if !res.Watermarked || !res.DesktopPolicy.DisableDevTools {
				t.Fatalf("expected watermarked=true and disableDevTools=true in L3, got %+v", res)
			}
			if rec.Header().Get(HeaderDRMPolicy) == "" {
				t.Fatalf("expected %s header in L3 response", HeaderDRMPolicy)
			}
			watermarkedOutput = res.Output
		} else {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("expected 429 ANTI_SCRAPE_THROTTLED on 4th rapid request, got %d body=%s", rec.Code, rec.Body.String())
			}
			var errMap map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &errMap)
			if errMap["errorCode"] != ErrCodeAntiScrapeThrottled {
				t.Fatalf("expected errorCode=%s, got %+v", ErrCodeAntiScrapeThrottled, errMap)
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Fatalf("expected Retry-After header on 429 response")
			}
		}
	}

	// Verify risk alert was recorded & visible to admin.
	alerts := svc.ListRiskAlerts(10)
	if len(alerts) == 0 || alerts[0].UserID != "usr_leaker_42" || alerts[0].MachineID != "HW-LEAK-8899" {
		t.Fatalf("expected anti-scrape risk alert recorded for usr_leaker_42, got %+v", alerts)
	}

	// 5. Admin pastes leaked watermarked output into /api/v1/admin/anticrack/trace-watermark -> 100% traces usr_leaker_42 + HW-LEAK-8899!
	traceReqBytes, _ := json.Marshal(map[string]string{"text": watermarkedOutput})
	reqTrace := httptest.NewRequest(http.MethodPost, "/api/v1/admin/anticrack/trace-watermark", bytes.NewReader(traceReqBytes))
	reqTrace.Header.Set("X-Test-User", "admin_01")
	reqTrace.Header.Set("X-Test-Role", "admin")
	recTrace := httptest.NewRecorder()
	mux.ServeHTTP(recTrace, reqTrace)
	if recTrace.Code != http.StatusOK {
		t.Fatalf("trace-watermark failed: %d %s", recTrace.Code, recTrace.Body.String())
	}
	var traceResp struct {
		OK        bool             `json:"ok"`
		Watermark WatermarkPayload `json:"watermark"`
	}
	if err := json.Unmarshal(recTrace.Body.Bytes(), &traceResp); err != nil {
		t.Fatalf("decode trace-watermark response failed: %v", err)
	}
	if !traceResp.Watermark.Found || !traceResp.Watermark.Verified ||
		traceResp.Watermark.UserID != "usr_leaker_42" || traceResp.Watermark.MachineID != "HW-LEAK-8899" {
		t.Fatalf("watermark trace mismatch: %+v", traceResp.Watermark)
	}

	// 6. Advance clock by 11 minutes (> 600s TTL) -> rolling session token MUST expire with 401 SESSION_TOKEN_EXPIRED!
	now = now.Add(11 * time.Minute)
	if _, err := svc.VerifyRollingSessionToken(mintResp.SessionToken.Token, "usr_leaker_42", "HW-LEAK-8899", mintResp.SessionToken.Nonce); err == nil {
		t.Fatalf("expected expired rolling session token to fail verification")
	} else if domErr, ok := err.(*DomainError); !ok || domErr.ErrorCode != ErrCodeSessionTokenExpired {
		t.Fatalf("expected SESSION_TOKEN_EXPIRED, got %v", err)
	}
}

func TestInvisibleWatermarkZeroVisibleDiffPartialLeakAndTamperGuard(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	ts := time.Date(2026, 12, 5, 12, 34, 56, 0, time.UTC)
	original := "第一段：主角雨夜拔剑迎敌，低机位推轨跟拍。\n第二段：三连格挡火花四溅，慢镜定格转反刺。\n第三段：尾帧落势定格，衔接下一分镜。"

	marked := InjectInvisibleWatermark(original, "usr_alpha_99", "HW-MAC-776655", ts, key)
	if marked == original {
		t.Fatalf("expected watermark to embed invisible characters")
	}
	if stripped := StripInvisibleWatermark(marked); stripped != original {
		t.Fatalf("StripInvisibleWatermark must match original byte-for-byte!\ngot:  %q\nwant: %q", stripped, original)
	}

	// Full extraction
	wm := ExtractInvisibleWatermark(marked, key)
	if !wm.Found || !wm.Verified || wm.UserID != "usr_alpha_99" || wm.MachineID != "HW-MAC-776655" || wm.IssuedAtUnix != ts.Unix() || wm.MatchCount < 2 {
		t.Fatalf("full watermark extraction failed: %+v", wm)
	}

	// Partial copy-paste leak: attacker deletes the entire third line & trailing frame, keeping only lines 1-2.
	cutIdx := strings.Index(marked, "第三段")
	if cutIdx <= 0 {
		t.Fatalf("unexpected test string layout")
	}
	partialLeak := marked[:cutIdx]
	wmPartial := ExtractInvisibleWatermark(partialLeak, key)
	if !wmPartial.Found || !wmPartial.Verified || wmPartial.UserID != "usr_alpha_99" || wmPartial.MachineID != "HW-MAC-776655" {
		t.Fatalf("partial leak watermark extraction failed: %+v", wmPartial)
	}

	// Wrong HMAC key must NOT verify as authentic!
	wrongKey := []byte("fedcba9876543210fedcba9876543210")
	wmWrongKey := ExtractInvisibleWatermark(marked, wrongKey)
	if wmWrongKey.Found || wmWrongKey.Verified || wmWrongKey.TamperedFrames == 0 {
		t.Fatalf("expected wrong key to reject watermark authenticity, got: %+v", wmWrongKey)
	}

	// Corrupted/tampered single zero-width rune inside frame must be rejected!
	tampered := strings.Replace(marked, string(zwSym00), string(zwSym11), 1)
	// Strip second intact frame so only the tampered frame remains.
	tamperedSingle := tampered[:cutIdx]
	wmTampered := ExtractInvisibleWatermark(tamperedSingle, key)
	if wmTampered.Found || wmTampered.Verified || wmTampered.TamperedFrames == 0 {
		t.Fatalf("expected tampered watermark frame to be rejected, got: %+v", wmTampered)
	}
}

func TestEnforceMiddleware402AndRawExportBlock(t *testing.T) {
	svc := newTestService(t, nil)

	innerMux := http.NewServeMux()
	innerMux.HandleFunc("/api/v1/chat/messages", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "feature": "team-chat"})
	})
	innerMux.HandleFunc("/api/v1/overseas-ranking/analytics", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "feature": "overseas-drama-ranking"})
	})

	opts := RouteOptions{
		OptionalAuth: func(r *http.Request) (string, string, string, bool) {
			uid := r.Header.Get("X-Test-User")
			if uid == "" {
				return "", "", "", false
			}
			return uid, uid, "member", true
		},
		ResolveUserState: func(r *http.Request, userID, username, role string) UserEntitlementState {
			paid := r.Header.Get("X-Test-Paid") == "1"
			return UserEntitlementState{
				UserID:        userID,
				MachineID:     "HW-MW-01",
				HasPaidMember: paid,
				FreeTotal:     10,
				FreeRemaining: 10,
			}
		},
	}

	handler := svc.EnforceMiddleware(opts)(innerMux)

	// 1. Free user hits free_forever route -> 200 OK.
	reqFreeChat := httptest.NewRequest(http.MethodGet, "/api/v1/chat/messages", nil)
	reqFreeChat.Header.Set("X-Test-User", "usr_free")
	recChat := httptest.NewRecorder()
	handler.ServeHTTP(recChat, reqFreeChat)
	if recChat.Code != http.StatusOK {
		t.Fatalf("expected 200 on free_forever chat route, got %d", recChat.Code)
	}

	// 2. Free user hits paid_only route -> 402 FEATURE_LOCKED_PAID_ONLY!
	reqFreeBI := httptest.NewRequest(http.MethodGet, "/api/v1/overseas-ranking/analytics", nil)
	reqFreeBI.Header.Set("X-Test-User", "usr_free")
	recFreeBI := httptest.NewRecorder()
	handler.ServeHTTP(recFreeBI, reqFreeBI)
	if recFreeBI.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on paid_only route for free user, got %d body=%s", recFreeBI.Code, recFreeBI.Body.String())
	}
	var denied map[string]any
	_ = json.Unmarshal(recFreeBI.Body.Bytes(), &denied)
	if denied["reasonCode"] != ReasonFeatureLockedPaidOnly {
		t.Fatalf("expected reasonCode=%s, got %+v", ReasonFeatureLockedPaidOnly, denied)
	}

	// 3. Paid user hits paid_only cloud-core route -> 200 OK + no-store cloud protection headers!
	reqPaidBI := httptest.NewRequest(http.MethodGet, "/api/v1/overseas-ranking/analytics", nil)
	reqPaidBI.Header.Set("X-Test-User", "usr_vip")
	reqPaidBI.Header.Set("X-Test-Paid", "1")
	recPaidBI := httptest.NewRecorder()
	handler.ServeHTTP(recPaidBI, reqPaidBI)
	if recPaidBI.Code != http.StatusOK {
		t.Fatalf("expected 200 for paid user on overseas-ranking, got %d", recPaidBI.Code)
	}
	if recPaidBI.Header().Get("Cache-Control") != HeaderCacheControlNoStore || recPaidBI.Header().Get(HeaderHuahuaProtection) != HeaderProtectionValue {
		t.Fatalf("missing cloud protection headers on cloud-core route: CC=%q Prot=%q", recPaidBI.Header().Get("Cache-Control"), recPaidBI.Header().Get(HeaderHuahuaProtection))
	}

	// 4. Paid user attempting raw template export (?rawTemplate=1) under L2 -> 403 CLOUD_CORE_LOCAL_FORBIDDEN!
	reqRaw := httptest.NewRequest(http.MethodGet, "/api/v1/overseas-ranking/analytics?rawTemplate=1", nil)
	reqRaw.Header.Set("X-Test-User", "usr_vip")
	reqRaw.Header.Set("X-Test-Paid", "1")
	recRaw := httptest.NewRecorder()
	handler.ServeHTTP(recRaw, reqRaw)
	if recRaw.Code != http.StatusForbidden {
		t.Fatalf("expected 403 CLOUD_CORE_LOCAL_FORBIDDEN on raw template export attempt, got %d body=%s", recRaw.Code, recRaw.Body.String())
	}
}

func TestAdminEndpointsStrictRBAC401And403(t *testing.T) {
	svc := newTestService(t, nil)
	mux := http.NewServeMux()

	// Wire RequireAuth without RequireAdmin to verify built-in 401/403 enforcement,
	// AND test explicit RequireAdmin path as well.
	opts := RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			tok := r.Header.Get("Authorization")
			switch tok {
			case "Bearer member-token":
				return "usr_mem", "member1", "member", true
			case "Bearer admin-token":
				return "usr_adm", "admin1", "admin", true
			default:
				return "", "", "", false
			}
		},
	}
	svc.RegisterRoutes(mux, opts)

	adminEndpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/admin/entitlement/rules", ""},
		{http.MethodPost, "/api/v1/admin/entitlement/rules", `{"featureId":"home","unlockTier":"free_forever"}`},
		{http.MethodPost, "/api/v1/admin/entitlement/rules/batch", `{"rules":[{"featureId":"home","unlockTier":"free_forever"}]}`},
		{http.MethodGet, "/api/v1/admin/anticrack/config", ""},
		{http.MethodPost, "/api/v1/admin/anticrack/config", `{"level":"L2_CLOUD_CORE"}`},
		{http.MethodGet, "/api/v1/admin/anticrack/vault", ""},
		{http.MethodPost, "/api/v1/admin/anticrack/vault", `{"id":"test-v1","featureId":"combat-prompt","renderTemplate":"ok {{x}}"}`},
		{http.MethodPost, "/api/v1/admin/anticrack/trace-watermark", `{"text":"sample text"}`},
	}

	for _, ep := range adminEndpoints {
		// 1. Unauthenticated -> 401
		reqUnauth := httptest.NewRequest(ep.method, ep.path, strings.NewReader(ep.body))
		recUnauth := httptest.NewRecorder()
		mux.ServeHTTP(recUnauth, reqUnauth)
		if recUnauth.Code != http.StatusUnauthorized {
			t.Errorf("%s %s (unauthenticated): want 401, got %d body=%s", ep.method, ep.path, recUnauth.Code, recUnauth.Body.String())
		}

		// 2. Non-admin member -> 403
		reqMember := httptest.NewRequest(ep.method, ep.path, strings.NewReader(ep.body))
		reqMember.Header.Set("Authorization", "Bearer member-token")
		recMember := httptest.NewRecorder()
		mux.ServeHTTP(recMember, reqMember)
		if recMember.Code != http.StatusForbidden {
			t.Errorf("%s %s (member): want 403, got %d body=%s", ep.method, ep.path, recMember.Code, recMember.Body.String())
		}

		// 3. Admin -> 200
		reqAdmin := httptest.NewRequest(ep.method, ep.path, strings.NewReader(ep.body))
		reqAdmin.Header.Set("Authorization", "Bearer admin-token")
		recAdmin := httptest.NewRecorder()
		mux.ServeHTTP(recAdmin, reqAdmin)
		if recAdmin.Code != http.StatusOK {
			t.Errorf("%s %s (admin): want 200, got %d body=%s", ep.method, ep.path, recAdmin.Code, recAdmin.Body.String())
		}
	}
}

func TestUserMatrixAndCheckHTTPHandlers(t *testing.T) {
	svc := newTestService(t, nil)
	mux := http.NewServeMux()
	opts := RouteOptions{
		OptionalAuth: func(r *http.Request) (string, string, string, bool) {
			return "usr_probe", "probe", "member", true
		},
		ResolveUserState: func(r *http.Request, userID, username, role string) UserEntitlementState {
			return UserEntitlementState{
				UserID:         userID,
				Username:       username,
				Role:           role,
				MachineID:      "HW-PROBE-1",
				MembershipTier: "free",
				FreeTotal:      10,
				FreeRemaining:  4,
			}
		},
	}
	svc.RegisterRoutes(mux, opts)

	// 1. GET /api/v1/entitlement/matrix returns all 46 items.
	reqMat := httptest.NewRequest(http.MethodGet, "/api/v1/entitlement/matrix", nil)
	recMat := httptest.NewRecorder()
	mux.ServeHTTP(recMat, reqMat)
	if recMat.Code != http.StatusOK {
		t.Fatalf("GET /matrix failed: %d %s", recMat.Code, recMat.Body.String())
	}
	var matResp struct {
		OK      bool                `json:"ok"`
		Summary MatrixSummary       `json:"summary"`
		Items   []UserFeatureStatus `json:"items"`
	}
	if err := json.Unmarshal(recMat.Body.Bytes(), &matResp); err != nil {
		t.Fatalf("decode matrix failed: %v", err)
	}
	if len(matResp.Items) != 47 || matResp.Summary.TotalFeatures != 47 {
		t.Fatalf("expected 47 features from /matrix, got items=%d summary=%+v", len(matResp.Items), matResp.Summary)
	}

	// 2. GET /api/v1/entitlement/matrix?tier=paid_only filters accurately to 17 items.
	reqFiltered := httptest.NewRequest(http.MethodGet, "/api/v1/entitlement/matrix?tier=paid_only", nil)
	recFiltered := httptest.NewRecorder()
	mux.ServeHTTP(recFiltered, reqFiltered)
	var filtResp struct {
		Items []UserFeatureStatus `json:"items"`
	}
	_ = json.Unmarshal(recFiltered.Body.Bytes(), &filtResp)
	if len(filtResp.Items) != 17 {
		t.Fatalf("expected 17 paid_only items, got %d", len(filtResp.Items))
	}

	// 3. POST /api/v1/entitlement/check (probe mode) returns 200 + allowed=false + FEATURE_LOCKED_PAID_ONLY.
	reqProbe := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/check", strings.NewReader(`{"featureId":"combat-prompt"}`))
	recProbe := httptest.NewRecorder()
	mux.ServeHTTP(recProbe, reqProbe)
	if recProbe.Code != http.StatusOK {
		t.Fatalf("probe check expected 200, got %d", recProbe.Code)
	}
	var probeResp struct {
		Allowed  bool           `json:"allowed"`
		Decision AccessDecision `json:"decision"`
	}
	_ = json.Unmarshal(recProbe.Body.Bytes(), &probeResp)
	if probeResp.Allowed || probeResp.Decision.ReasonCode != ReasonFeatureLockedPaidOnly || probeResp.Decision.HTTPStatus != http.StatusPaymentRequired {
		t.Fatalf("unexpected probe check decision: %+v", probeResp)
	}

	// 4. POST /api/v1/entitlement/check with enforce=true returns 402 Payment Required directly.
	reqEnf := httptest.NewRequest(http.MethodPost, "/api/v1/entitlement/check", strings.NewReader(`{"featureId":"combat-prompt","enforce":true}`))
	recEnf := httptest.NewRecorder()
	mux.ServeHTTP(recEnf, reqEnf)
	if recEnf.Code != http.StatusPaymentRequired {
		t.Fatalf("enforced check expected 402, got %d body=%s", recEnf.Code, recEnf.Body.String())
	}
}

func TestAntiCrackLevelsAndCiphertextTamperDetection(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, InitialAntiCrack: AntiCrackL1Standard})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// L1 permits local caching.
	if allowed, _ := svc.CheckLocalStoragePolicy("combat-prompt"); !allowed {
		t.Fatalf("expected L1_STANDARD to allow local storage policy")
	}

	// Switch to L2_CLOUD_CORE -> forbids local storage for cloudCoreProtected assets.
	l2 := AntiCrackL2CloudCore
	if _, err := svc.UpdateAntiCrackConfig(AntiCrackConfigUpdateInput{Level: &l2}); err != nil {
		t.Fatalf("switch to L2 failed: %v", err)
	}
	if allowed, _ := svc.CheckLocalStoragePolicy("combat-prompt"); allowed {
		t.Fatalf("expected L2_CLOUD_CORE to forbid local storage for combat-prompt")
	}
	if allowed, _ := svc.CheckLocalStoragePolicy("home"); !allowed {
		t.Fatalf("expected non-cloud-core free tool home to remain local-allowed")
	}

	// Switch to L3 with nonce replay guard enabled -> second use of same token/nonce is blocked.
	l3 := AntiCrackL3StrictDRM
	replayGuard := true
	if _, err := svc.UpdateAntiCrackConfig(AntiCrackConfigUpdateInput{
		Level:                   &l3,
		EnforceNonceReplayGuard: &replayGuard,
	}); err != nil {
		t.Fatalf("switch to L3 failed: %v", err)
	}
	tok, err := svc.IssueRollingSessionToken("usr_replay", "HW-REPLAY-1", "cloud_vault_exec")
	if err != nil {
		t.Fatalf("IssueRollingSessionToken failed: %v", err)
	}
	if _, err := svc.VerifyRollingSessionToken(tok.Token, "usr_replay", "HW-REPLAY-1", tok.Nonce); err != nil {
		t.Fatalf("first rolling token verification should succeed: %v", err)
	}
	if _, err := svc.VerifyRollingSessionToken(tok.Token, "usr_replay", "HW-REPLAY-1", tok.Nonce); err == nil {
		t.Fatalf("expected second reuse of same nonce to be rejected when EnforceNonceReplayGuard=true")
	}

	// Tamper with encrypted ciphertext in memory -> AES-256-GCM MUST fail decryption!
	svc.vault.mu.Lock()
	orig := svc.vault.assets["combat-seedance-v2-core"].EncryptedBody
	svc.vault.assets["combat-seedance-v2-core"].EncryptedBody = orig[:len(orig)-4] + "AAAA"
	svc.vault.mu.Unlock()

	tok2, _ := svc.IssueRollingSessionToken("usr_vip", "HW-VIP-2", "cloud_vault_exec")
	_, execErr := svc.ExecuteCloudAsset(CloudExecRequest{
		AssetID:      "combat-seedance-v2-core",
		MachineID:    "HW-VIP-2",
		SessionToken: tok2.Token,
		Nonce:        tok2.Nonce,
		Params:       map[string]string{"hero": "A", "scene": "B", "style": "wuxia_sword"},
		User: UserEntitlementState{
			UserID:        "usr_vip",
			MachineID:     "HW-VIP-2",
			HasPaidMember: true,
		},
	})
	if execErr == nil {
		t.Fatalf("expected tampered AES-256-GCM ciphertext to fail execution")
	}
	if domErr, ok := execErr.(*DomainError); !ok || domErr.ErrorCode != ErrCodeVaultDecryptionFailed {
		t.Fatalf("expected VAULT_DECRYPTION_FAILED, got %v", execErr)
	}
}

func TestConcurrentEvaluateCloudExecAndHotUpdate(t *testing.T) {
	svc := newTestService(t, nil)
	antiScrapeOff := false
	_, _ = svc.UpdateAntiCrackConfig(AntiCrackConfigUpdateInput{AntiScrapeEnabled: &antiScrapeOff})

	var wg sync.WaitGroup
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			user := UserEntitlementState{
				UserID:        "usr_conc",
				MachineID:     "HW-CONC",
				HasPaidMember: idx%2 == 0,
				FreeTotal:     10,
				FreeRemaining: 5,
			}
			for i := 0; i < 10; i++ {
				_ = svc.EvaluateAccess(AccessEvalRequest{FeatureID: "combat-prompt", User: user})
				_ = svc.GetMatrixForUser(user)
				if user.HasPaidMember {
					if _, err := svc.ExecuteCloudAsset(CloudExecRequest{
						AssetID:   "overseas-bi-scoring-weights",
						MachineID: "HW-CONC",
						Params:    map[string]string{"platform": "ReelShort", "theme": "werewolf", "episodes": "65"},
						User:      user,
					}); err != nil {
						t.Errorf("concurrent ExecuteCloudAsset failed: %v", err)
					}
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestStandaloneDownloadableHotUpdateBatchRestartAndPublicMatrixZeroLeak(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, InitialAntiCrack: AntiCrackL2CloudCore})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// Seed sensitive vault asset & switch to L3 to verify public-matrix leaks ZERO secrets/DRM state.
	const secretVaultDirective = "SUPER_SECRET_PUBLIC_LEAK_GUARD_DIRECTIVE_884422"
	if _, err := svc.AdminUpsertVaultAsset(UpsertVaultAssetInput{
		ID:              "vault-secret-id-999",
		FeatureID:       "combat-prompt",
		Name:            "机密打戏资产",
		Category:        VaultCategoryCombatLexicon,
		SystemDirective: secretVaultDirective,
		RenderTemplate:  "output={{x}}",
		UpdatedBy:       "super_secret_admin_account",
	}); err != nil {
		t.Fatalf("AdminUpsertVaultAsset failed: %v", err)
	}
	l3 := AntiCrackL3StrictDRM
	if _, err := svc.UpdateAntiCrackConfig(AntiCrackConfigUpdateInput{
		Level:     &l3,
		UpdatedBy: "super_secret_admin_account",
	}); err != nil {
		t.Fatalf("UpdateAntiCrackConfig L3 failed: %v", err)
	}

	mux := http.NewServeMux()
	opts := RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
			switch r.Header.Get("Authorization") {
			case "Bearer admin-tok":
				return "usr_admin", "super_secret_admin_account", "admin", true
			case "Bearer member-tok":
				return "usr_mem", "normal_member", "member", true
			default:
				return "", "", "", false
			}
		},
		RequireAdmin: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			if r.Header.Get("Authorization") == "Bearer admin-tok" {
				return "usr_admin", "super_secret_admin_account", true
			}
			return "", "", false
		},
	}
	svc.RegisterRoutes(mux, opts)

	// 1. Unauthenticated guest accesses GET /api/v1/entitlement/public-matrix -> 200 OK with default 16 standalone tools.
	reqPub1 := httptest.NewRequest(http.MethodGet, "/api/v1/entitlement/public-matrix", nil)
	recPub1 := httptest.NewRecorder()
	mux.ServeHTTP(recPub1, reqPub1)
	if recPub1.Code != http.StatusOK {
		t.Fatalf("expected 200 on guest GET /public-matrix, got %d body=%s", recPub1.Code, recPub1.Body.String())
	}
	var pubResp1 struct {
		OK              bool                   `json:"ok"`
		Summary         PublicCatalogSummary   `json:"summary"`
		FreeCount       int                    `json:"freeCount"`
		TrialCount      int                    `json:"trialCount"`
		PaidCount       int                    `json:"paidCount"`
		StandaloneCount int                    `json:"standaloneCount"`
		Items           []PublicCatalogFeature `json:"items"`
	}
	if err := json.Unmarshal(recPub1.Body.Bytes(), &pubResp1); err != nil {
		t.Fatalf("decode public-matrix failed: %v", err)
	}
	if !pubResp1.OK || len(pubResp1.Items) != 47 ||
		pubResp1.Summary.TotalFeatures != 47 ||
		pubResp1.Summary.FreeCount != 18 || pubResp1.FreeCount != 18 ||
		pubResp1.Summary.TrialCount != 12 || pubResp1.TrialCount != 12 ||
		pubResp1.Summary.PaidCount != 17 || pubResp1.PaidCount != 17 ||
		pubResp1.Summary.StandaloneCount != 16 || pubResp1.StandaloneCount != 16 {
		t.Fatalf("unexpected initial public-matrix summary: %+v", pubResp1.Summary)
	}

	// Verify optional ?standalone=true filter on public-matrix returns exactly 16 items.
	reqPubSA := httptest.NewRequest(http.MethodGet, "/api/v1/entitlement/public-matrix?standalone=true", nil)
	recPubSA := httptest.NewRecorder()
	mux.ServeHTTP(recPubSA, reqPubSA)
	var pubSAResp struct {
		Items []PublicCatalogFeature `json:"items"`
	}
	_ = json.Unmarshal(recPubSA.Body.Bytes(), &pubSAResp)
	if len(pubSAResp.Items) != 16 {
		t.Fatalf("expected 16 items for ?standalone=true, got %d", len(pubSAResp.Items))
	}

	// 2. Single update via POST /api/v1/admin/entitlement/rules omitting standaloneDownloadable MUST NOT clobber true->false!
	reqKeepSA := httptest.NewRequest(http.MethodPost, "/api/v1/admin/entitlement/rules",
		strings.NewReader(`{"featureId":"huahua-edit","unlockTier":"trial_then_paid","note":"INTERNAL_ADMIN_SECRET_NOTE_777"}`))
	reqKeepSA.Header.Set("Authorization", "Bearer admin-tok")
	recKeepSA := httptest.NewRecorder()
	mux.ServeHTTP(recKeepSA, reqKeepSA)
	if recKeepSA.Code != http.StatusOK {
		t.Fatalf("single update failed: %d %s", recKeepSA.Code, recKeepSA.Body.String())
	}
	rHuahua, _ := svc.GetFeatureRule("huahua-edit")
	if !rHuahua.StandaloneDownloadable || rHuahua.UnlockTier != TierTrialThenPaid || rHuahua.DisplayPriceNote != DefaultDisplayPriceNote(TierTrialThenPaid) {
		t.Fatalf("omitting standaloneDownloadable must preserve true and auto-sync default price note; got %+v", rHuahua)
	}

	// 3. Single update toggling standaloneDownloadable=false + custom displayPriceNote on huahua-edit.
	reqToggleOff := httptest.NewRequest(http.MethodPost, "/api/v1/admin/entitlement/rules",
		strings.NewReader(`{"featureId":"huahua-edit","standaloneDownloadable":false,"displayPriceNote":"全功能套件内置专享"}`))
	reqToggleOff.Header.Set("Authorization", "Bearer admin-tok")
	recToggleOff := httptest.NewRecorder()
	mux.ServeHTTP(recToggleOff, reqToggleOff)
	if recToggleOff.Code != http.StatusOK {
		t.Fatalf("toggle standaloneDownloadable=false failed: %d %s", recToggleOff.Code, recToggleOff.Body.String())
	}
	if r, _ := svc.GetFeatureRule("huahua-edit"); r.StandaloneDownloadable || r.DisplayPriceNote != "全功能套件内置专享" {
		t.Fatalf("expected huahua-edit standaloneDownloadable=false + custom note, got %+v", r)
	}

	// 4. Batch update via POST /api/v1/admin/entitlement/rules/batch (wrapped object payload).
	batchBody := `{
		"rules": [
			{"featureId":"overseas-drama-ranking","unlockTier":"trial_then_paid","standaloneDownloadable":true,"displayPriceNote":"限时10次试用后按次","allowTrialOverride":false},
			{"featureId":"yingce-collab-canvas","standaloneDownloadable":true,"displayPriceNote":"专业会员/独立版专享"},
			{"featureId":"first-frame","unlockTier":"free_forever"}
		]
	}`
	reqBatch := httptest.NewRequest(http.MethodPost, "/api/v1/admin/entitlement/rules/batch", strings.NewReader(batchBody))
	reqBatch.Header.Set("Authorization", "Bearer admin-tok")
	recBatch := httptest.NewRecorder()
	mux.ServeHTTP(recBatch, reqBatch)
	if recBatch.Code != http.StatusOK {
		t.Fatalf("POST /rules/batch failed: %d %s", recBatch.Code, recBatch.Body.String())
	}

	// Also verify raw JSON array support on /api/v1/admin/entitlement/rules/batch and atomic rollback on invalid entry.
	reqBadBatch := httptest.NewRequest(http.MethodPost, "/api/v1/admin/entitlement/rules/batch",
		strings.NewReader(`[{"featureId":"home","standaloneDownloadable":true},{"featureId":"nonexistent-tool","unlockTier":"free_forever"}]`))
	reqBadBatch.Header.Set("Authorization", "Bearer admin-tok")
	recBadBatch := httptest.NewRecorder()
	mux.ServeHTTP(recBadBatch, reqBadBatch)
	if recBadBatch.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on invalid batch item, got %d body=%s", recBadBatch.Code, recBadBatch.Body.String())
	}
	if rHome, _ := svc.GetFeatureRule("home"); rHome.StandaloneDownloadable {
		t.Fatalf("failed batch must not partially mutate earlier item 'home'")
	}

	// Verify live guest GET /api/v1/entitlement/public-matrix immediately reflects ALL updates AND leaks ZERO secrets!
	reqPub2 := httptest.NewRequest(http.MethodGet, "/api/v1/entitlement/public-matrix", nil)
	recPub2 := httptest.NewRecorder()
	mux.ServeHTTP(recPub2, reqPub2)
	if recPub2.Code != http.StatusOK {
		t.Fatalf("GET /public-matrix #2 failed: %d %s", recPub2.Code, recPub2.Body.String())
	}
	rawPublicBody := recPub2.Body.String()
	for _, forbidden := range []string{
		secretVaultDirective,
		"vault-secret-id-999",
		"combat-seedance-v2-core",
		"coreAssetIds",
		"INTERNAL_ADMIN_SECRET_NOTE_777",
		"super_secret_admin_account",
		"updatedBy",
		"cloudCoreProtected",
		"antiCrackLevel",
		"L3_STRICT_DRM",
		"desktopPolicy",
		"allowTrialOverride",
		"userId",
		"machineId",
		"licenseCode",
		"encryptedBody",
		"masterKey",
	} {
		if strings.Contains(rawPublicBody, forbidden) {
			t.Fatalf("SECURITY VIOLATION: GET /api/v1/entitlement/public-matrix leaked forbidden token %q!", forbidden)
		}
	}

	var pubResp2 struct {
		Summary PublicCatalogSummary   `json:"summary"`
		Items   []PublicCatalogFeature `json:"items"`
	}
	if err := json.Unmarshal(recPub2.Body.Bytes(), &pubResp2); err != nil {
		t.Fatalf("decode public-matrix #2 failed: %v", err)
	}
	// Standalone count: started at 16, huahua-edit(-1), overseas-drama-ranking(+1), yingce-collab-canvas(+1) = 17.
	// Tiers: started 18/12/17 -> huahua-edit(paid->trial), overseas-drama-ranking(paid->trial), first-frame(trial->free) => 19 / 13 / 15.
	if pubResp2.Summary.FreeCount != 19 || pubResp2.Summary.TrialCount != 13 || pubResp2.Summary.PaidCount != 15 || pubResp2.Summary.StandaloneCount != 17 {
		t.Fatalf("unexpected updated public-matrix summary: %+v (want free=19 trial=13 paid=15 standalone=17)", pubResp2.Summary)
	}

	// 5. Full service restart from the same DataDir MUST preserve every single standaloneDownloadable & displayPriceNote edit!
	reloaded, err := NewService(Config{DataDir: dir})
	if err != nil {
		t.Fatalf("reload NewService failed: %v", err)
	}
	rHuahua2, _ := reloaded.GetFeatureRule("huahua-edit")
	if rHuahua2.StandaloneDownloadable || rHuahua2.UnlockTier != TierTrialThenPaid || rHuahua2.DisplayPriceNote != "全功能套件内置专享" {
		t.Fatalf("huahua-edit did not survive restart: %+v", rHuahua2)
	}
	rOverseas2, _ := reloaded.GetFeatureRule("overseas-drama-ranking")
	if !rOverseas2.StandaloneDownloadable || rOverseas2.UnlockTier != TierTrialThenPaid || rOverseas2.DisplayPriceNote != "限时10次试用后按次" {
		t.Fatalf("overseas-drama-ranking did not survive restart: %+v", rOverseas2)
	}
	rCanvas2, _ := reloaded.GetFeatureRule("yingce-collab-canvas")
	if !rCanvas2.StandaloneDownloadable || rCanvas2.DisplayPriceNote != "专业会员/独立版专享" {
		t.Fatalf("yingce-collab-canvas did not survive restart: %+v", rCanvas2)
	}
	rFirst2, _ := reloaded.GetFeatureRule("first-frame")
	if !rFirst2.StandaloneDownloadable || rFirst2.UnlockTier != TierFreeForever || rFirst2.DisplayPriceNote != DefaultDisplayPriceNote(TierFreeForever) {
		t.Fatalf("first-frame did not survive restart: %+v", rFirst2)
	}
	pubAfterRestart := reloaded.GetPublicCatalogPolicy()
	if pubAfterRestart.Summary.StandaloneCount != 17 || pubAfterRestart.Summary.FreeCount != 19 || pubAfterRestart.Summary.PaidCount != 15 {
		t.Fatalf("public catalog summary mismatch after restart: %+v", pubAfterRestart.Summary)
	}

	// Verify UserMatrixItem / FeatureMatrixItem carries standaloneDownloadable & displayPriceNote too.
	mat := reloaded.GetMatrixForUser(UserEntitlementState{UserID: "u_check", FreeTotal: 10, FreeRemaining: 5})
	if mat.Summary.StandaloneCount != 17 {
		t.Fatalf("expected user matrix summary standaloneCount=17, got %d", mat.Summary.StandaloneCount)
	}
	var foundItem *FeatureMatrixItem
	for i := range mat.Items {
		if mat.Items[i].FeatureID == "overseas-drama-ranking" {
			foundItem = &mat.Items[i]
			break
		}
	}
	if foundItem == nil || !foundItem.StandaloneDownloadable || foundItem.DisplayPriceNote != "限时10次试用后按次" {
		t.Fatalf("expected FeatureMatrixItem to reflect standaloneDownloadable & displayPriceNote, got %+v", foundItem)
	}

	// 6. Verify legacy SchemaVersion=1 rules JSON without standaloneDownloadable preserves the 16 default standalone tools.
	legacyDir := t.TempDir()
	legacyJSON := `{
		"schemaVersion": 1,
		"rules": {
			"huahua-edit": {
				"featureId": "huahua-edit",
				"unlockTier": "trial_then_paid",
				"cloudCoreProtected": true,
				"enabled": true
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(legacyDir, "entitlement_rules_v6.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("write legacy v1 json failed: %v", err)
	}
	legacySvc, err := NewService(Config{DataDir: legacyDir})
	if err != nil {
		t.Fatalf("NewService legacy v1 failed: %v", err)
	}
	if r, _ := legacySvc.GetFeatureRule("huahua-edit"); !r.StandaloneDownloadable || r.UnlockTier != TierTrialThenPaid {
		t.Fatalf("legacy v1 load must preserve default standaloneDownloadable=true on huahua-edit, got %+v", r)
	}
	if pub := legacySvc.GetPublicCatalogPolicy(); pub.Summary.StandaloneCount != 16 {
		t.Fatalf("legacy v1 load expected 16 default standalone tools, got %d", pub.Summary.StandaloneCount)
	}
}

func TestExpiredAccountAllTools(t *testing.T) {
	svc := newTestService(t, nil)
	allowed := map[UnlockTier]int{}
	total := map[UnlockTier]int{}
	for _, rule := range svc.ListFeatureRules() {
		total[rule.UnlockTier]++
		user := UserEntitlementState{UserID: "expired", Role: "member", MembershipTier: "free", FreeTotal: 10, FreeUsed: 10}
		check := func() AccessDecision {
			return svc.EvaluateAccess(AccessEvalRequest{FeatureID: rule.FeatureID, User: user})
		}
		decision := check()
		if decision.Allowed {
			allowed[rule.UnlockTier]++
		}
		if decision.Allowed != (rule.UnlockTier == TierFreeForever) {
			t.Errorf("%s: %s", rule.FeatureID, decision.ReasonCode)
		}
		user.PaidTopupMicros = 1000000
		if rule.UnlockTier == TierPaidOnly && !rule.AllowCreditUnlock && check().Allowed {
			t.Errorf("topup unlocked %s", rule.FeatureID)
		}
		user.PaidTopupMicros = 0
		user.FreeRemaining = 1
		if rule.UnlockTier == TierTrialThenPaid && !check().Allowed {
			t.Errorf("trial denied %s", rule.FeatureID)
		}
	}
	t.Logf("total %v allowed %v", total, allowed)
}
