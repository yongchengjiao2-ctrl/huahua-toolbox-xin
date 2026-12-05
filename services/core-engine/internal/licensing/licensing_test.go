package licensing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestHardwareIdentityFormatLatencyAndLocalAntiSpoof(t *testing.T) {
	start := time.Now()
	id1 := CollectHardwareIdentity()
	elapsed := time.Since(start)
	id2 := CollectHardwareIdentity()

	if elapsed > 100*time.Millisecond {
		t.Fatalf("hardware identity collection took %v, expected <100ms", elapsed)
	}
	re := regexp.MustCompile(`^HHM-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$`)
	if !re.MatchString(id1.MachineID) {
		t.Fatalf("machineId %q does not match HHM-XXXX-XXXX-XXXX-XXXX", id1.MachineID)
	}
	if id1.MachineID != id2.MachineID || id1.FingerprintHash != id2.FingerprintHash {
		t.Fatalf("hardware identity unstable across calls: %+v vs %+v", id1, id2)
	}
	if len(id1.FingerprintHash) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex fingerprintHash, got %q", id1.FingerprintHash)
	}

	// In --mode local, spoofing X-Huahua-Machine-Id header or body machineId MUST be ignored!
	eng, err := NewEngine(Config{
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		Mode:      "local",
	})
	if err != nil {
		t.Fatalf("NewEngine(local): %v", err)
	}
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/v1/license/consume", nil)
	spoofReq.Header.Set(HeaderMachineID, "HHM-FAKE-HEAD-ER99-0001")
	resolved, err := eng.ResolveRequestMachineID(spoofReq, "HHM-FAKE-BODY-ID99-0002")
	if err != nil {
		t.Fatalf("ResolveRequestMachineID(local): %v", err)
	}
	if resolved != id1.MachineID {
		t.Fatalf("SECURITY FAILURE: local mode accepted spoofed machineId %q instead of real %q", resolved, id1.MachineID)
	}

	// Controlled simulation via HUAHUA_TEST_MACHINE_ID works cleanly
	t.Setenv("HUAHUA_TEST_MACHINE_ID", "HHM-SIMU-MACH-INE0-0009")
	simResolved, err := eng.ResolveRequestMachineID(spoofReq, "HHM-FAKE-BODY-ID99-0002")
	if err != nil || simResolved != "HHM-SIMU-MACH-INE0-0009" {
		t.Fatalf("expected HUAHUA_TEST_MACHINE_ID override, got %q err=%v", simResolved, err)
	}
}

func TestPerMachineFreeQuota_Concurrency_Idempotency_AccountSwitch_And_AnchorAntiReset(t *testing.T) {
	dataDir1 := filepath.Join(t.TempDir(), "data1")
	anchorDir := filepath.Join(t.TempDir(), "machine-anchor")
	memDir := t.TempDir()

	memEng, err := membership.NewEngine(memDir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	// Initialize two free-tier accounts (each gets 100 free registration welcome points, NOT paid topup!)
	memEng.EnsureUserAccount("usr_alice", "Alice")
	memEng.EnsureUserAccount("usr_bob", "Bob")

	t.Setenv("HUAHUA_TEST_MACHINE_ID", "HHM-QUOT-TEST-0001-AAAA")

	eng1, err := NewEngine(Config{
		DataDir:    dataDir1,
		AnchorDir:  anchorDir,
		Mode:       "local",
		Membership: memEng,
	})
	if err != nil {
		t.Fatalf("NewEngine 1: %v", err)
	}

	ctx := context.Background()
	machID := "HHM-QUOT-TEST-0001-AAAA"

	// 1. Idempotency test: 5 calls with the same idempotencyKey must only consume 1 free trial!
	for i := 0; i < 5; i++ {
		res, err := eng1.CheckAndConsumeAccess(ctx, ConsumeInput{
			MachineID:      machID,
			UserID:         "usr_alice",
			FeatureID:      "editing.roughcut_run",
			IdempotencyKey: "idem-req-001",
		}, true)
		if err != nil {
			t.Fatalf("idempotent call #%d failed: %v", i+1, err)
		}
		if res.FreeUsed != 1 || res.FreeRemaining != 9 {
			t.Fatalf("expected freeUsed=1 freeRemaining=9 on idempotent call #%d, got used=%d rem=%d", i+1, res.FreeUsed, res.FreeRemaining)
		}
		if i > 0 && !res.IdempotentReplay {
			t.Fatalf("expected IdempotentReplay=true on replay #%d", i+1)
		}
	}

	// 2. Consume 4 more uses as usr_alice (total used = 5, remaining = 5)
	for i := 0; i < 4; i++ {
		res, err := eng1.CheckAndConsumeAccess(ctx, ConsumeInput{
			MachineID: machID,
			UserID:    "usr_alice",
			FeatureID: "creation.tts_synthesize",
		}, true)
		if err != nil || res.FreeRemaining != 9-(i+1) {
			t.Fatalf("alice consume #%d: err=%v res=%+v", i+1, err, res)
		}
	}

	// 3. Switch to newly registered second account usr_bob on the SAME machineId -> free quota MUST NOT reset!
	resBob, err := eng1.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID: machID,
		UserID:    "usr_bob",
		FeatureID: "831.video_batch",
	}, true)
	if err != nil {
		t.Fatalf("bob consume failed: %v", err)
	}
	if resBob.FreeUsed != 6 || resBob.FreeRemaining != 4 {
		t.Fatalf("ACCOUNT SWITCH RESET BUG: expected freeUsed=6 freeRemaining=4 for usr_bob on same machine, got used=%d rem=%d",
			resBob.FreeUsed, resBob.FreeRemaining)
	}

	// 4. Delete software data-dir completely to simulate user clearing app cache -> Anchor MUST preserve freeUsed=6!
	if err := os.RemoveAll(dataDir1); err != nil {
		t.Fatalf("remove dataDir1: %v", err)
	}
	dataDir2 := filepath.Join(t.TempDir(), "data2-fresh")
	eng2, err := NewEngine(Config{
		DataDir:    dataDir2,
		AnchorDir:  anchorDir,
		Mode:       "local",
		Membership: memEng,
	})
	if err != nil {
		t.Fatalf("NewEngine 2 after cache wipe: %v", err)
	}
	stAfterWipe, err := eng2.GetStatus(ctx, machID, "usr_bob", "127.0.0.1")
	if err != nil {
		t.Fatalf("GetStatus after wipe: %v", err)
	}
	if stAfterWipe.FreeUsed != 6 || stAfterWipe.FreeRemaining != 4 {
		t.Fatalf("CACHE WIPE RESET BUG: expected anchor to restore freeUsed=6 freeRemaining=4, got used=%d rem=%d",
			stAfterWipe.FreeUsed, stAfterWipe.FreeRemaining)
	}

	// 5. Concurrent CAS race: 30 goroutines compete for the remaining 4 uses -> strictly 4 succeed, 26 get 402 TRIAL_EXHAUSTED!
	var okCount int32
	var exhaustedCount int32
	var wg sync.WaitGroup
	for g := 0; g < 30; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, cErr := eng2.CheckAndConsumeAccess(ctx, ConsumeInput{
				MachineID: machID,
				UserID:    "usr_bob",
				FeatureID: "canvas.ai_generate",
			}, true)
			if cErr == nil {
				atomic.AddInt32(&okCount, 1)
				return
			}
			le, ok := cErr.(*LicenseError)
			if ok && le.HTTPStatus == http.StatusPaymentRequired && le.ErrorCode == ErrCodeTrialExhausted {
				atomic.AddInt32(&exhaustedCount, 1)
			} else {
				t.Errorf("unexpected error in concurrent consume: %v", cErr)
			}
		}(g)
	}
	wg.Wait()

	if okCount != 4 || exhaustedCount != 26 {
		t.Fatalf("CONCURRENCY CAS FAILURE: expected 4 successes and 26 TRIAL_EXHAUSTED, got ok=%d exhausted=%d", okCount, exhaustedCount)
	}

	// 6. N+1th call strictly returns 402 TRIAL_EXHAUSTED with machine quota metadata
	_, errNext := eng2.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID: machID,
		UserID:    "usr_alice",
		FeatureID: "editing.codex_execute",
	}, true)
	le, ok := errNext.(*LicenseError)
	if !ok || le.HTTPStatus != http.StatusPaymentRequired || le.ErrorCode != ErrCodeTrialExhausted || le.FreeUsed != 10 || le.FreeRemaining != 0 {
		t.Fatalf("expected 402 TRIAL_EXHAUSTED (10/10), got err=%#v", errNext)
	}

	// 7. Tampering with anchor file on disk + wiping dataDir MUST detect tampering and keep freeRemaining=0!
	anchorFile := filepath.Join(anchorDir, "hw_trial_anchor_v6.sig")
	if err := os.WriteFile(anchorFile, []byte(`{"ver":"HHA1","ct":"forged","sig":"deadbeef"}`), 0o600); err != nil {
		t.Fatalf("tamper anchor file: %v", err)
	}
	eng3, err := NewEngine(Config{
		DataDir:    filepath.Join(t.TempDir(), "data3-tampered"),
		AnchorDir:  anchorDir,
		Mode:       "local",
		Membership: memEng,
	})
	if err != nil {
		t.Fatalf("NewEngine 3: %v", err)
	}
	_, errTampered := eng3.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID: machID,
		UserID:    "usr_alice",
		FeatureID: "editing.codex_execute",
	}, true)
	leTamp, ok := errTampered.(*LicenseError)
	if !ok || leTamp.ErrorCode != ErrCodeTrialExhausted {
		t.Fatalf("expected tampered anchor to lock free trials to TRIAL_EXHAUSTED, got %v", errTampered)
	}
}

func TestOneMachineOneCode_Activate_CrossMachineMismatch_AdminUnbind_And_Rebind(t *testing.T) {
	eng, err := NewEngine(Config{
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		Mode:      "server",
	})
	if err != nil {
		t.Fatalf("NewEngine(server): %v", err)
	}
	ctx := context.Background()
	machineA := "HHM-MACH-INEA-0001-1111"
	machineB := "HHM-MACH-INEB-0002-2222"

	// Set Machine-A free quota to 0 so Machine-A has zero free trials left
	zero := 0
	if _, _, err := eng.UpdateMachineQuota(MachineQuotaUpdateInput{
		MachineID: machineA,
		FreeTotal: &zero,
	}); err != nil {
		t.Fatalf("set machineA quota=0: %v", err)
	}

	// Confirm Machine-A gets TRIAL_EXHAUSTED before activation
	if _, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID: machineA,
		UserID:    "usr_vip",
		FeatureID: "831.video_batch",
	}, true); err == nil {
		t.Fatalf("expected Machine-A with 0 free uses to fail before activation")
	}

	// Admin generates a perpetual One-Machine-One-Code license
	codes, _, err := eng.GenerateLicenses(GenerateCodesInput{
		Count:    1,
		PlanType: PlanPerpetual,
		Note:     "一机一码测试卡",
	})
	if err != nil || len(codes) != 1 {
		t.Fatalf("GenerateLicenses: %v", err)
	}
	code := codes[0]

	// 1. Machine-A activates the code -> succeeds!
	actA, err := eng.Activate(ctx, ActivateInput{
		Code:        code,
		MachineID:   machineA,
		UserID:      "usr_vip",
		DeviceLabel: "Studio-PC-A",
	})
	if err != nil || !actA.Activated || actA.Recovered {
		t.Fatalf("Machine-A first activation failed: err=%v res=%+v", err, actA)
	}

	// Same-machine reinstall/re-verify on Machine-A -> recovers smoothly!
	recovA, err := eng.Activate(ctx, ActivateInput{
		Code:      code,
		MachineID: machineA,
		UserID:    "usr_vip",
	})
	if err != nil || !recovA.Activated || !recovA.Recovered {
		t.Fatalf("Machine-A same-machine recovery failed: err=%v res=%+v", err, recovA)
	}

	// 2. Machine-A now enjoys unlimited access even though freeTotal == 0!
	for i := 0; i < 15; i++ {
		cRes, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
			MachineID: machineA,
			UserID:    "usr_vip",
			FeatureID: "canvas.ai_generate",
		}, true)
		if err != nil || cRes.AccessType != "license" {
			t.Fatalf("Machine-A post-activation call #%d failed: err=%v res=%+v", i+1, err, cRes)
		}
	}

	// 3. Machine-B tries to activate the SAME code -> MUST return 403 MACHINE_MISMATCH!
	_, errActB := eng.Activate(ctx, ActivateInput{
		Code:      code,
		MachineID: machineB,
		UserID:    "usr_other",
	})
	leActB, ok := errActB.(*LicenseError)
	if !ok || leActB.HTTPStatus != http.StatusForbidden || leActB.ErrorCode != ErrCodeMachineMismatch {
		t.Fatalf("expected 403 MACHINE_MISMATCH when Machine-B activates Machine-A's code, got %#v", errActB)
	}

	// 4. usr_vip (bound to Machine-A) tries calling controlled feature on unauthorized Machine-B -> MUST return 403 MACHINE_MISMATCH!
	_, errCallB := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID: machineB,
		UserID:    "usr_vip",
		FeatureID: "editing.roughcut_run",
	}, true)
	leCallB, ok := errCallB.(*LicenseError)
	if !ok || leCallB.HTTPStatus != http.StatusForbidden || leCallB.ErrorCode != ErrCodeMachineMismatch {
		t.Fatalf("expected 403 MACHINE_MISMATCH when Machine-A account calls from Machine-B, got %#v", errCallB)
	}

	// Also passing Machine-A's licenseCode explicitly from Machine-B -> MUST return 403 MACHINE_MISMATCH!
	_, errExplicitB := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID:   machineB,
		UserID:      "usr_guest",
		LicenseCode: code,
		FeatureID:   "editing.roughcut_run",
	}, true)
	leExpB, ok := errExplicitB.(*LicenseError)
	if !ok || leExpB.HTTPStatus != http.StatusForbidden || leExpB.ErrorCode != ErrCodeMachineMismatch {
		t.Fatalf("expected 403 MACHINE_MISMATCH when Machine-B passes Machine-A's licenseCode, got %#v", errExplicitB)
	}

	// 5. Admin executes Unbind -> Machine-B activates successfully, and original Machine-A loses license!
	unboundLic, _, err := eng.Unbind(UnbindInput{
		Code:   code,
		Reason: "用户更换新工作站申请解绑",
	})
	if err != nil || unboundLic.BoundMachineID != "" || unboundLic.UnbindCount != 1 {
		t.Fatalf("Admin Unbind failed: err=%v lic=%+v", err, unboundLic)
	}

	actB2, err := eng.Activate(ctx, ActivateInput{
		Code:        code,
		MachineID:   machineB,
		UserID:      "usr_vip",
		DeviceLabel: "Studio-PC-B",
	})
	if err != nil || !actB2.Activated || actB2.License.BoundMachineID != machineB {
		t.Fatalf("Machine-B activation after unbind failed: err=%v res=%+v", err, actB2)
	}

	// Machine-B now succeeds with accessType=="license"
	resB, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID: machineB,
		UserID:    "usr_vip",
		FeatureID: "canvas.ai_generate",
	}, true)
	if err != nil || resB.AccessType != "license" {
		t.Fatalf("Machine-B call after rebind failed: err=%v res=%+v", err, resB)
	}

	// Original Machine-A has lost the license (and since usr_vip is now bound to Machine-B, or another user on Machine-A with 0 trials):
	_, errOldA := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID: machineA,
		UserID:    "usr_local_a",
		FeatureID: "canvas.ai_generate",
	}, true)
	leOldA, ok := errOldA.(*LicenseError)
	if !ok || leOldA.HTTPStatus != http.StatusPaymentRequired || leOldA.ErrorCode != ErrCodeTrialExhausted {
		t.Fatalf("expected unbound Machine-A (0 free trials) to lose authorization and return TRIAL_EXHAUSTED, got %#v", errOldA)
	}
}

func TestEnforceSingleMachinePerAccountAndFrozenDevice(t *testing.T) {
	eng, err := NewEngine(Config{
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		Mode:      "server",
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	enforceTrue := true
	if _, _, err := eng.UpdateMachineQuota(MachineQuotaUpdateInput{
		EnforceSingleMachinePerAccount: &enforceTrue,
	}); err != nil {
		t.Fatalf("enable enforceSingleMachinePerAccount: %v", err)
	}

	mach1 := "HHM-ACCB-0001-AAAA-1111"
	mach2 := "HHM-ACCB-0002-BBBB-2222"

	// First login on mach1 binds usr_director -> mach1
	if err := eng.ValidateAndBindAccountMachine("usr_director", "director", mach1, false, "10.0.0.1"); err != nil {
		t.Fatalf("first login on mach1 failed: %v", err)
	}
	// Repeat login on mach1 succeeds
	if err := eng.ValidateAndBindAccountMachine("usr_director", "director", mach1, false, "10.0.0.1"); err != nil {
		t.Fatalf("repeat login on mach1 failed: %v", err)
	}

	// Login on mach2 MUST be blocked with 403 ACCOUNT_MACHINE_BOUND!
	errMach2 := eng.ValidateAndBindAccountMachine("usr_director", "director", mach2, false, "10.0.0.2")
	le, ok := errMach2.(*LicenseError)
	if !ok || le.HTTPStatus != http.StatusForbidden || le.ErrorCode != ErrCodeAccountMachineBound {
		t.Fatalf("expected 403 ACCOUNT_MACHINE_BOUND on second machine login, got %#v", errMach2)
	}

	// Admin unbinds usr_director -> login on mach2 now succeeds and binds mach2!
	if _, _, err := eng.Unbind(UnbindInput{UserID: "usr_director", Reason: "换机解绑"}); err != nil {
		t.Fatalf("unbind account: %v", err)
	}
	if err := eng.ValidateAndBindAccountMachine("usr_director", "director", mach2, false, "10.0.0.2"); err != nil {
		t.Fatalf("login on mach2 after unbind failed: %v", err)
	}

	// Freeze mach2 -> both login and consume must return 403 MACHINE_FROZEN!
	if _, _, err := eng.UpdateMachineQuota(MachineQuotaUpdateInput{
		MachineID: mach2,
		Status:    MachineStatusFrozen,
	}); err != nil {
		t.Fatalf("freeze mach2: %v", err)
	}
	errFrozen := eng.ValidateAndBindAccountMachine("usr_director", "director", mach2, false, "10.0.0.2")
	leFrozen, ok := errFrozen.(*LicenseError)
	if !ok || leFrozen.HTTPStatus != http.StatusForbidden || leFrozen.ErrorCode != ErrCodeMachineFrozen {
		t.Fatalf("expected 403 MACHINE_FROZEN, got %#v", errFrozen)
	}
}

func TestRemoteAdapter_BidirectionalHMAC_EndToEnd_UnsignedTamperRejection_And_HybridFallback(t *testing.T) {
	const (
		testAppID     = "hh_app_studio_prod"
		testAppSecret = "super_secret_hmac_key_2026_external_server"
	)

	// Simulate user's custom-built External Account & License Server via httptest.Server
	var tamperUnsignedResponse atomic.Bool
	var mockBoundMachine sync.Map // code -> machineId
	var mockFreeRemaining atomic.Int32
	mockFreeRemaining.Store(2)

	var replayOldResponse atomic.Bool
	var fixedDuplicateRespNonce string
	var capturedOldHeaders http.Header
	var capturedOldBody []byte

	extMux := http.NewServeMux()
	writeSigned := func(w http.ResponseWriter, r *http.Request, statusCode int, payload any) {
		if replayOldResponse.Load() && len(capturedOldBody) > 0 {
			for k, vals := range capturedOldHeaders {
				for _, v := range vals {
					w.Header().Add(k, v)
				}
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(capturedOldBody)
			return
		}
		rawResp, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json")
		if !tamperUnsignedResponse.Load() {
			reqNonce := r.Header.Get(HeaderNonce)
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			nonce := randomHex16()
			if fixedDuplicateRespNonce != "" {
				nonce = fixedDuplicateRespNonce
			}
			path := CanonicalRequestPath(r.URL)
			sig := SignResponseHMAC(testAppSecret, statusCode, path, reqNonce, ts, nonce, rawResp)
			w.Header().Set(HeaderTimestamp, ts)
			w.Header().Set(HeaderNonce, nonce)
			w.Header().Set(HeaderSignature, sig)
			if statusCode == http.StatusOK && len(capturedOldBody) == 0 {
				capturedOldHeaders = w.Header().Clone()
				capturedOldBody = append([]byte(nil), rawResp...)
			}
		}
		w.WriteHeader(statusCode)
		_, _ = w.Write(rawResp)
	}

	verifyInbound := func(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
		body, _ := io.ReadAll(r.Body)
		gotApp := r.Header.Get(HeaderAppID)
		gotTS := r.Header.Get(HeaderTimestamp)
		gotNonce := r.Header.Get(HeaderNonce)
		gotSig := r.Header.Get(HeaderSignature)
		expected := SignRequestHMAC(testAppSecret, r.Method, CanonicalRequestPath(r.URL), gotTS, gotNonce, body)
		if gotApp != testAppID || !strings.EqualFold(gotSig, expected) {
			writeSigned(w, r, http.StatusForbidden, map[string]any{
				"ok":        false,
				"errorCode": ErrCodeSignatureInvalid,
				"error":     "external server rejected invalid client signature",
			})
			return nil, false
		}
		return body, true
	}

	extMux.HandleFunc("/api/v1/license/handshake", func(w http.ResponseWriter, r *http.Request) {
		body, ok := verifyInbound(w, r)
		if !ok {
			return
		}
		var in HandshakeInput
		_ = json.Unmarshal(body, &in)
		rem := int(mockFreeRemaining.Load())
		writeSigned(w, r, http.StatusOK, HandshakeResult{
			OK:            true,
			MachineID:     in.MachineID,
			Status:        MachineStatusActive,
			FreeTotal:     2,
			FreeUsed:      2 - rem,
			FreeRemaining: rem,
			Activated:     false,
			SignedVoucher: "HHLV1.ext.sig",
			ServerTime:    time.Now().UTC().Format(time.RFC3339),
		})
	})

	extMux.HandleFunc("/api/v1/auth/external-login", func(w http.ResponseWriter, r *http.Request) {
		body, ok := verifyInbound(w, r)
		if !ok {
			return
		}
		var in ExternalLoginInput
		_ = json.Unmarshal(body, &in)
		if in.Username != "ext_creator" || in.Password != "Pass#888" {
			writeSigned(w, r, http.StatusUnauthorized, map[string]any{"error": "密码错误"})
			return
		}
		writeSigned(w, r, http.StatusOK, map[string]any{
			"ok":          true,
			"userId":      "usr_ext_99",
			"username":    "ext_creator",
			"displayName": "自研服创作者",
			"role":        "member",
			"machineId":   in.MachineID,
		})
	})

	extMux.HandleFunc("/api/v1/license/activate", func(w http.ResponseWriter, r *http.Request) {
		body, ok := verifyInbound(w, r)
		if !ok {
			return
		}
		var in ActivateInput
		_ = json.Unmarshal(body, &in)
		actual, loaded := mockBoundMachine.LoadOrStore(in.Code, in.MachineID)
		if loaded && actual.(string) != in.MachineID {
			writeSigned(w, r, http.StatusForbidden, map[string]any{
				"ok":        false,
				"errorCode": ErrCodeMachineMismatch,
				"error":     "该激活码已绑定其他设备，遵循一机一码规则",
				"machineId": in.MachineID,
			})
			return
		}
		writeSigned(w, r, http.StatusOK, ActivateResult{
			OK:        true,
			Activated: true,
			Recovered: loaded,
			MachineID: in.MachineID,
			License: &LicenseCode{
				Code:           in.Code,
				PlanType:       PlanPerpetual,
				BoundMachineID: in.MachineID,
			},
		})
	})

	extMux.HandleFunc("/api/v1/license/consume", func(w http.ResponseWriter, r *http.Request) {
		body, ok := verifyInbound(w, r)
		if !ok {
			return
		}
		var in ConsumeInput
		_ = json.Unmarshal(body, &in)
		// Check if machine activated
		isAct := false
		mockBoundMachine.Range(func(_, v any) bool {
			if v.(string) == in.MachineID {
				isAct = true
				return false
			}
			return true
		})
		if isAct {
			writeSigned(w, r, http.StatusOK, ConsumeResult{
				OK:         true,
				ReceiptID:  "ext_rcpt_lic",
				MachineID:  in.MachineID,
				FeatureID:  in.FeatureID,
				AccessType: "license",
				Activated:  true,
			})
			return
		}
		rem := mockFreeRemaining.Add(-1)
		if rem < 0 {
			mockFreeRemaining.Store(0)
			writeSigned(w, r, http.StatusPaymentRequired, map[string]any{
				"ok":            false,
				"errorCode":     ErrCodeTrialExhausted,
				"error":         "外部服判定本机免费次数已耗尽",
				"machineId":     in.MachineID,
				"freeTotal":     2,
				"freeUsed":      2,
				"freeRemaining": 0,
			})
			return
		}
		writeSigned(w, r, http.StatusOK, ConsumeResult{
			OK:            true,
			ReceiptID:     "ext_rcpt_try",
			MachineID:     in.MachineID,
			FeatureID:     in.FeatureID,
			AccessType:    "free_trial",
			FreeTotal:     2,
			FreeUsed:      2 - int(rem),
			FreeRemaining: int(rem),
		})
	})

	extSrv := httptest.NewServer(extMux)
	defer extSrv.Close()

	clientDataDir := t.TempDir()
	eng, err := NewEngine(Config{
		DataDir:   clientDataDir,
		AnchorDir: t.TempDir(),
		Mode:      "local",
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// Save remote adapter config and verify secret is encrypted on disk & masked in PublicView!
	pubCfg, err := eng.Remote().SaveConfig(SaveAccountServerConfigInput{
		Mode:      AdapterModeRemote,
		ServerURL: extSrv.URL,
		AppID:     testAppID,
		AppSecret: testAppSecret,
		TimeoutMs: 4000,
	})
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if pubCfg.AppSecretMasked != "******" || !pubCfg.HasAppSecret {
		t.Fatalf("expected masked appSecret '******', got %+v", pubCfg)
	}
	rawCfgDisk, err := os.ReadFile(filepath.Join(clientDataDir, "config", "account-server.json"))
	if err != nil {
		t.Fatalf("read saved account-server.json: %v", err)
	}
	if strings.Contains(string(rawCfgDisk), testAppSecret) {
		t.Fatalf("SECURITY FAILURE: plaintext appSecret leaked in account-server.json!")
	}

	ctx := context.Background()
	machA := "HHM-REMT-0001-AAAA-1111"
	machB := "HHM-REMT-0002-BBBB-2222"

	// 1. Handshake & External Login over signed HMAC channel
	hs, err := eng.Handshake(ctx, HandshakeInput{MachineID: machA, AppVersion: "6.0.0"})
	if err != nil || !hs.OK || hs.FreeRemaining != 2 {
		t.Fatalf("Remote Handshake failed: err=%v hs=%+v", err, hs)
	}
	extUser, err := eng.Remote().RemoteExternalLogin(ctx, ExternalLoginInput{
		Username:  "ext_creator",
		Password:  "Pass#888",
		MachineID: machA,
	})
	if err != nil || extUser.UserID != "usr_ext_99" {
		t.Fatalf("RemoteExternalLogin failed: err=%v user=%+v", err, extUser)
	}

	// 2. Consume 2 free uses on machA -> 3rd returns 402 TRIAL_EXHAUSTED from external server!
	for i := 0; i < 2; i++ {
		if _, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machA, UserID: "usr_ext_99", FeatureID: "tts"}, true); err != nil {
			t.Fatalf("remote consume #%d: %v", i+1, err)
		}
	}
	_, errExh := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machA, UserID: "usr_ext_99", FeatureID: "tts"}, true)
	if le, ok := errExh.(*LicenseError); !ok || le.ErrorCode != ErrCodeTrialExhausted || le.HTTPStatus != http.StatusPaymentRequired {
		t.Fatalf("expected 402 TRIAL_EXHAUSTED from remote server, got %#v", errExh)
	}

	// 3. Activate One-Machine-One-Code on machA via remote server -> machA succeeds, machB gets MACHINE_MISMATCH!
	if _, err := eng.Activate(ctx, ActivateInput{Code: "HHCODE-EXTS-9999-AAAA", MachineID: machA, UserID: "usr_ext_99"}); err != nil {
		t.Fatalf("remote activate machA: %v", err)
	}
	_, errMis := eng.Activate(ctx, ActivateInput{Code: "HHCODE-EXTS-9999-AAAA", MachineID: machB, UserID: "usr_ext_99"})
	if le, ok := errMis.(*LicenseError); !ok || le.ErrorCode != ErrCodeMachineMismatch {
		t.Fatalf("expected remote MACHINE_MISMATCH on machB, got %#v", errMis)
	}

	// 4. Forged / Unsigned response from remote server -> MUST be strictly rejected with SIGNATURE_INVALID!
	tamperUnsignedResponse.Store(true)
	_, errForged := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machA, UserID: "usr_ext_99", FeatureID: "tts"}, true)
	leForged, ok := errForged.(*LicenseError)
	if !ok || leForged.ErrorCode != ErrCodeSignatureInvalid {
		t.Fatalf("SECURITY FAILURE: client failed to block unsigned/forged remote server response! got %#v", errForged)
	}
	tamperUnsignedResponse.Store(false)

	// 4b. MITM replaying a previously captured valid 200 OK signed response onto a new request -> MUST fail reqNonce binding with SIGNATURE_INVALID!
	replayOldResponse.Store(true)
	_, errReplayed := eng.Handshake(ctx, HandshakeInput{MachineID: machA, AppVersion: "6.0.0"})
	if leRep, ok := errReplayed.(*LicenseError); !ok || leRep.ErrorCode != ErrCodeSignatureInvalid {
		t.Fatalf("SECURITY FAILURE: client failed to block replayed response bound to old reqNonce! got %#v", errReplayed)
	}
	replayOldResponse.Store(false)

	// 4c. Server reusing duplicate respNonce across two responses -> 2nd response MUST be blocked by seenRespNonces!
	fixedDuplicateRespNonce = "dup_resp_nonce_999999"
	if _, err := eng.Handshake(ctx, HandshakeInput{MachineID: machA, AppVersion: "6.0.0"}); err != nil {
		t.Fatalf("first call with fresh respNonce failed: %v", err)
	}
	_, errDupRespNonce := eng.Handshake(ctx, HandshakeInput{MachineID: machA, AppVersion: "6.0.0"})
	if leDup, ok := errDupRespNonce.(*LicenseError); !ok || leDup.ErrorCode != ErrCodeSignatureInvalid {
		t.Fatalf("SECURITY FAILURE: client failed to block duplicate respNonce! got %#v", errDupRespNonce)
	}
	fixedDuplicateRespNonce = ""

	// 5. Switch to hybrid_fallback mode: activate online, then shut down external server -> offline lease keeps working!
	_, err = eng.Remote().SaveConfig(SaveAccountServerConfigInput{
		Mode:      AdapterModeHybrid,
		ServerURL: extSrv.URL,
		AppID:     testAppID,
		AppSecret: "******", // Keeps existing encrypted secret!
	})
	if err != nil {
		t.Fatalf("SaveConfig(hybrid): %v", err)
	}
	if _, err := eng.Activate(ctx, ActivateInput{Code: "HHCODE-EXTS-9999-AAAA", MachineID: machA, UserID: "usr_ext_99"}); err != nil {
		t.Fatalf("hybrid online activate: %v", err)
	}
	extSrv.Close() // Simulate complete external server outage!

	offRes, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machA, UserID: "usr_ext_99", FeatureID: "tts"}, true)
	if err != nil || !offRes.OK || offRes.AccessType != "license" {
		t.Fatalf("expected hybrid_fallback to survive server outage via local signed lease, got err=%v res=%+v", err, offRes)
	}
}

func TestAdversarial_IdempotencyKey_SecurityOrder_Scope_And_RefundPurge(t *testing.T) {
	eng, err := NewEngine(Config{
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		Mode:      "server",
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	ctx := context.Background()
	mach := "HHM-IDEM-SEC0-0001-AAAA"
	two := 2
	_, _, _ = eng.UpdateMachineQuota(MachineQuotaUpdateInput{MachineID: mach, FreeTotal: &two})

	// 1. Failed tool execution rolled back via RefundConsumption MUST purge IdempotencyCache!
	rcptFail, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID:      mach,
		UserID:         "usr_1",
		FeatureID:      "editing.roughcut_run",
		IdempotencyKey: "key-fail-rollback",
	}, false)
	if err != nil {
		t.Fatalf("initial reserve failed: %v", err)
	}
	eng.RefundConsumption(rcptFail) // Simulate 400 Bad Request rollback!

	// Calling again with "key-fail-rollback" MUST NOT get a free uncharged replay (must deduct real quota: 2 -> 1)!
	rcptReal, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID:      mach,
		UserID:         "usr_1",
		FeatureID:      "editing.roughcut_run",
		IdempotencyKey: "key-fail-rollback",
	}, true)
	if err != nil || rcptReal.IdempotentReplay || rcptReal.FreeUsed != 1 || rcptReal.FreeRemaining != 1 {
		t.Fatalf("REFUND CACHE LEAK: expected real deduction (used=1, replay=false), got %+v err=%v", rcptReal, err)
	}

	// 2. Reusing same idempotencyKey across DIFFERENT FeatureID or DIFFERENT UserID MUST NOT hit cache!
	rcptDiffFeat, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID:      mach,
		UserID:         "usr_1",
		FeatureID:      "creation.tts_synthesize", // Different feature!
		IdempotencyKey: "key-fail-rollback",
	}, true)
	if err != nil || rcptDiffFeat.IdempotentReplay || rcptDiffFeat.FreeUsed != 2 || rcptDiffFeat.FreeRemaining != 0 {
		t.Fatalf("CROSS-FEATURE IDEMPOTENCY BYPASS: expected 2nd deduction (used=2, rem=0), got %+v err=%v", rcptDiffFeat, err)
	}

	// Different user with same idempotencyKey now hits 402 TRIAL_EXHAUSTED because rem == 0!
	_, errDiffUser := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID:      mach,
		UserID:         "usr_2",
		FeatureID:      "editing.roughcut_run",
		IdempotencyKey: "key-fail-rollback",
	}, true)
	if le, ok := errDiffUser.(*LicenseError); !ok || le.ErrorCode != ErrCodeTrialExhausted {
		t.Fatalf("CROSS-USER IDEMPOTENCY BYPASS: expected 402 TRIAL_EXHAUSTED for usr_2, got %#v", errDiffUser)
	}

	// 3. Freezing machine MUST block even a genuine same-user same-feature idempotencyKey replay!
	_, _, _ = eng.UpdateMachineQuota(MachineQuotaUpdateInput{MachineID: mach, Status: MachineStatusFrozen})
	_, errFrozenReplay := eng.CheckAndConsumeAccess(ctx, ConsumeInput{
		MachineID:      mach,
		UserID:         "usr_1",
		FeatureID:      "editing.roughcut_run",
		IdempotencyKey: "key-fail-rollback",
	}, true)
	if le, ok := errFrozenReplay.(*LicenseError); !ok || le.ErrorCode != ErrCodeMachineFrozen {
		t.Fatalf("FROZEN BYPASS VIA IDEMPOTENCY: expected 403 MACHINE_FROZEN, got %#v", errFrozenReplay)
	}
}

func TestAdversarial_LicenseAttachedBenefits_Unbind_Revoke_And_UsesPackExhaustion_ZeroLeak(t *testing.T) {
	memEng, err := membership.NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	memEng.EnsureUserAccount("usr_pro", "ProTest")

	eng, err := NewEngine(Config{
		DataDir:    t.TempDir(),
		AnchorDir:  t.TempDir(),
		Mode:       "server",
		Membership: memEng,
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	ctx := context.Background()
	machA := "HHM-BNFT-0001-AAAA-1111"
	machB := "HHM-BNFT-0002-BBBB-2222"
	machC := "HHM-BNFT-0003-CCCC-3333"
	zero := 0
	for _, m := range []string{machA, machB, machC} {
		_, _, _ = eng.UpdateMachineQuota(MachineQuotaUpdateInput{MachineID: m, FreeTotal: &zero})
	}

	// Generate code WITH attached grantPoints=500 & grantTier="pro_yearly" (default admin batch params!)
	codes, _, err := eng.GenerateLicenses(GenerateCodesInput{
		Count:       1,
		PlanType:    PlanDays365,
		GrantPoints: 500,
		GrantTier:   "pro_yearly",
	})
	if err != nil {
		t.Fatalf("GenerateLicenses: %v", err)
	}
	code := codes[0]

	// Activate on machA
	if _, err := eng.Activate(ctx, ActivateInput{Code: code, MachineID: machA, UserID: "usr_pro"}); err != nil {
		t.Fatalf("Activate machA: %v", err)
	}
	// HasPaidEntitlement MUST be false because points/tier came from a machine-bound HHCODE, NOT independent paid order!
	if hasPaid, _ := memEng.HasPaidEntitlement("usr_pro"); hasPaid {
		t.Fatalf("SECURITY FAILURE: HHCODE attached benefits leaked into multi-machine HasPaidEntitlement=true!")
	}

	// Admin unbinds code from machA -> machA AND machC MUST BOTH return 402 TRIAL_EXHAUSTED (zero multi-machine free ride!)
	if _, _, err := eng.Unbind(UnbindInput{Code: code, Reason: "解绑换机测试"}); err != nil {
		t.Fatalf("Unbind: %v", err)
	}
	for _, m := range []string{machA, machC} {
		_, cErr := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: m, UserID: "usr_pro", FeatureID: "tts"}, true)
		if le, ok := cErr.(*LicenseError); !ok || le.ErrorCode != ErrCodeTrialExhausted {
			t.Fatalf("UNBIND PRIVILEGE LEAK on %s: expected 402 TRIAL_EXHAUSTED, got %#v", m, cErr)
		}
	}

	// Re-activate on machB -> works on machB; then Revoke -> machB immediately loses access!
	if _, err := eng.Activate(ctx, ActivateInput{Code: code, MachineID: machB, UserID: "usr_pro"}); err != nil {
		t.Fatalf("Activate machB: %v", err)
	}
	if _, _, err := eng.Unbind(UnbindInput{Code: code, Revoke: true, Reason: "违规吊销"}); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	_, errRevokedB := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machB, UserID: "usr_pro", FeatureID: "tts"}, true)
	if le, ok := errRevokedB.(*LicenseError); !ok || le.ErrorCode != ErrCodeTrialExhausted {
		t.Fatalf("REVOKE PRIVILEGE LEAK on machB: expected 402 TRIAL_EXHAUSTED, got %#v", errRevokedB)
	}

	// Test uses_pack exhaustion: once RemainingUses hits 0 on machA, calling on machD (which has 2 free uses) must NOT return false MACHINE_MISMATCH, and machA must return 402!
	packCodes, _, _ := eng.GenerateLicenses(GenerateCodesInput{
		Count:       1,
		PlanType:    PlanUsesPack,
		GrantUses:   1,
		GrantPoints: 100,
		GrantTier:   "pro_monthly",
	})
	if _, err := eng.Activate(ctx, ActivateInput{Code: packCodes[0], MachineID: machA, UserID: "usr_pro"}); err != nil {
		t.Fatalf("Activate uses_pack: %v", err)
	}
	// Consume the single pack use on machA -> succeeds
	if _, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machA, UserID: "usr_pro", FeatureID: "tts"}, true); err != nil {
		t.Fatalf("consume uses_pack #1: %v", err)
	}
	// 2nd call on machA -> pack exhausted & freeTotal=0 -> MUST return 402 TRIAL_EXHAUSTED!
	_, errPackExh := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machA, UserID: "usr_pro", FeatureID: "tts"}, true)
	if le, ok := errPackExh.(*LicenseError); !ok || le.ErrorCode != ErrCodeTrialExhausted {
		t.Fatalf("USES_PACK EXHAUSTION LEAK on machA: expected 402 TRIAL_EXHAUSTED, got %#v", errPackExh)
	}
	// On a fresh machD (which has default 10 free trials), usr_pro can use machD's free trials without false MACHINE_MISMATCH lock from an exhausted uses_pack!
	machD := "HHM-BNFT-0004-DDDD-4444"
	resD, errD := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: machD, UserID: "usr_pro", FeatureID: "tts"}, true)
	if errD != nil || resD.AccessType != "free_trial" {
		t.Fatalf("expected exhausted uses_pack not to falsely block machD free_trial, got res=%+v err=%v", resD, errD)
	}
}

func TestAdversarial_StickyAnchorTamperCannotBeWashedByQuotaIncrease(t *testing.T) {
	anchorDir := t.TempDir()
	mach := "HHM-TAMP-STCK-0001-AAAA"
	t.Setenv("HUAHUA_TEST_MACHINE_ID", mach)

	// Write forged/corrupted anchor file
	if err := os.WriteFile(filepath.Join(anchorDir, "hw_trial_anchor_v6.sig"), []byte("corrupted-by-user"), 0o600); err != nil {
		t.Fatalf("write corrupt anchor: %v", err)
	}

	eng1, err := NewEngine(Config{DataDir: t.TempDir(), AnchorDir: anchorDir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewEngine 1: %v", err)
	}
	// Admin raises quota to 12 (without ResetFreeUsed) -> user consumes #11 & #12 which triggers SyncHighWaterMark(11)
	twelve := 12
	_, _, _ = eng1.UpdateMachineQuota(MachineQuotaUpdateInput{MachineID: mach, FreeTotal: &twelve})
	if _, err := eng1.CheckAndConsumeAccess(context.Background(), ConsumeInput{MachineID: mach, UserID: "local-admin", FeatureID: "tts"}, true); err != nil {
		// Wait: on tampered anchor, getOrCreateMachineLocked clamps FreeUsed = max(FreeUsed, FreeTotal) = 12!
		// Even if SyncHighWaterMark is called directly, verify sticky tamper persists!
		_ = eng1.anchor.SyncHighWaterMark(mach, 15)
	}

	// Wipe data-dir again and boot eng2 with default 10 uses -> sticky Tampered flag in anchor MUST still report tampered=true and lock FreeRemaining=0!
	eng2, err := NewEngine(Config{DataDir: t.TempDir(), AnchorDir: anchorDir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewEngine 2: %v", err)
	}
	_, tampered, _ := eng2.anchor.ReadHighWaterMark(mach)
	if !tampered {
		t.Fatalf("STICKY TAMPER WASHED BUG: expected ReadHighWaterMark to preserve tampered=true after SyncHighWaterMark!")
	}
	st, _ := eng2.GetStatus(context.Background(), mach, "local-admin", "127.0.0.1")
	if st.FreeRemaining != 0 {
		t.Fatalf("expected FreeRemaining=0 on sticky tampered anchor, got %d", st.FreeRemaining)
	}
}

func TestDocSpec_NodeJSSnippet_ByteExactLiveInterop(t *testing.T) {
	nodeExe, err := exec.LookPath("node")
	if err != nil {
		fallback := `C:\Program Files\nodejs\node.exe`
		if _, sErr := os.Stat(fallback); sErr == nil {
			nodeExe = fallback
		} else {
			t.Skip("node not installed, skipping live doc server.mjs interop test")
		}
	}

	specPath := filepath.Join("..", "..", "..", "..", "docs", "ACCOUNT_LICENSE_SERVER_SPEC.md")
	rawSpec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read ACCOUNT_LICENSE_SERVER_SPEC.md: %v", err)
	}
	specStr := string(rawSpec)
	startIdx := strings.Index(specStr, "```javascript")
	if startIdx < 0 {
		t.Fatalf("missing ```javascript block in ACCOUNT_LICENSE_SERVER_SPEC.md")
	}
	afterStart := specStr[startIdx+len("```javascript"):]
	endIdx := strings.Index(afterStart, "```")
	if endIdx < 0 {
		t.Fatalf("unterminated ```javascript block in ACCOUNT_LICENSE_SERVER_SPEC.md")
	}
	jsCode := strings.TrimSpace(afterStart[:endIdx])

	// Pick a free ephemeral TCP port for the extracted server.mjs
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	jsCode = strings.Replace(jsCode, ".listen(9090,", fmt.Sprintf(".listen(%d, '127.0.0.1',", port), 1)
	mjsPath := filepath.Join(t.TempDir(), "server.mjs")
	if err := os.WriteFile(mjsPath, []byte(jsCode), 0o600); err != nil {
		t.Fatalf("write server.mjs: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, nodeExe, mjsPath)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start node server.mjs: %v", err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()

	// Wait up to 3s for port readiness
	srvURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		conn, dErr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 80*time.Millisecond)
		if dErr == nil {
			_ = conn.Close()
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	eng, err := NewEngine(Config{DataDir: t.TempDir(), AnchorDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	if _, err := eng.Remote().SaveConfig(SaveAccountServerConfigInput{
		Mode:      AdapterModeRemote,
		ServerURL: srvURL,
		AppID:     "hh_demo_app",
		AppSecret: "my_super_secret_2026",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	mach := "HHM-NODE-SPEC-0001-AAAA"
	hs, err := eng.Handshake(ctx, HandshakeInput{MachineID: mach, AppVersion: "6.0.0"})
	if err != nil || !hs.OK || hs.FreeRemaining != 10 {
		t.Fatalf("live interop Handshake against doc server.mjs failed: err=%v hs=%+v", err, hs)
	}
	cRes, err := eng.CheckAndConsumeAccess(ctx, ConsumeInput{MachineID: mach, UserID: "usr_1", FeatureID: "tts", IdempotencyKey: "k1"}, true)
	if err != nil || cRes.FreeRemaining != 9 {
		t.Fatalf("live interop Consume against doc server.mjs failed: err=%v res=%+v", err, cRes)
	}
	actRes, err := eng.Activate(ctx, ActivateInput{Code: "HHCODE-NODE-2026-0001", MachineID: mach, UserID: "usr_1"})
	if err != nil || !actRes.Activated {
		t.Fatalf("live interop Activate against doc server.mjs failed: err=%v res=%+v", err, actRes)
	}
	stRes, err := eng.GetStatus(ctx, mach, "usr_1", "127.0.0.1")
	if err != nil || !stRes.Activated {
		t.Fatalf("live interop Status against doc server.mjs failed: err=%v res=%+v", err, stRes)
	}
}

func TestP0_04_NoHardcodedDemoLicenseCodeInProduction(t *testing.T) {
	origIsTesting := runtimeIsTesting
	t.Cleanup(func() { runtimeIsTesting = origIsTesting })

	origEnv, hadEnv := os.LookupEnv("HUAHUA_SEED_DEMO_CODES")
	_ = os.Unsetenv("HUAHUA_SEED_DEMO_CODES")
	t.Cleanup(func() {
		if hadEnv {
			_ = os.Setenv("HUAHUA_SEED_DEMO_CODES", origEnv)
		} else {
			_ = os.Unsetenv("HUAHUA_SEED_DEMO_CODES")
		}
	})

	ctx := context.Background()
	mach := "HHM-PROD-0001-AAAA-1111"

	// 1. Production mode without HUAHUA_SEED_DEMO_CODES=true -> HHCODE-DEMO-2026-VIP8 MUST NOT exist!
	runtimeIsTesting = func() bool { return false }
	prodEng, err := NewEngine(Config{
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		Mode:      "server",
	})
	if err != nil {
		t.Fatalf("NewEngine(prod): %v", err)
	}
	_, errAct := prodEng.Activate(ctx, ActivateInput{
		Code:      "HHCODE-DEMO-2026-VIP8",
		MachineID: mach,
		UserID:    "usr_attacker",
	})
	le, ok := errAct.(*LicenseError)
	if !ok || le.ErrorCode != ErrCodeLicenseNotFound {
		t.Fatalf("P0-04 BACKDOOR! Expected LICENSE_NOT_FOUND for HHCODE-DEMO-2026-VIP8 in production, got %#v", errAct)
	}
	lics, _, _, _, _ := prodEng.ListAdminOverview()
	if len(lics) != 0 {
		t.Fatalf("P0-04 BACKDOOR! Expected 0 pre-seeded licenses in production, got %d", len(lics))
	}

	// 2. Explicit HUAHUA_SEED_DEMO_CODES=true in production mode -> seeds demo code cleanly
	t.Setenv("HUAHUA_SEED_DEMO_CODES", "true")
	optInEng, err := NewEngine(Config{
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		Mode:      "server",
	})
	if err != nil {
		t.Fatalf("NewEngine(prod opt-in): %v", err)
	}
	resOptIn, err := optInEng.Activate(ctx, ActivateInput{
		Code:      "HHCODE-DEMO-2026-VIP8",
		MachineID: mach,
		UserID:    "usr_eval",
	})
	if err != nil || !resOptIn.Activated {
		t.Fatalf("expected HUAHUA_SEED_DEMO_CODES=true to allow demo code activation, got err=%v res=%+v", err, resOptIn)
	}

	// 3. Explicit HUAHUA_SEED_DEMO_CODES=false suppresses seeding even when runtimeIsTesting=true
	runtimeIsTesting = func() bool { return true }
	t.Setenv("HUAHUA_SEED_DEMO_CODES", "false")
	optOutEng, err := NewEngine(Config{
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		Mode:      "server",
	})
	if err != nil {
		t.Fatalf("NewEngine(test opt-out): %v", err)
	}
	if _, err := optOutEng.Activate(ctx, ActivateInput{Code: "HHCODE-DEMO-2026-VIP8", MachineID: mach, UserID: "usr_x"}); err == nil {
		t.Fatalf("expected HUAHUA_SEED_DEMO_CODES=false to suppress demo code seeding")
	}
}

func TestP0_05_ProductionIgnoresTestMachineIDAndAnchorDirEnvBackdoors(t *testing.T) {
	origIsTesting := runtimeIsTesting
	t.Cleanup(func() { runtimeIsTesting = origIsTesting })

	// Capture genuine hardware ID with test env unset
	t.Setenv("HUAHUA_TEST_MACHINE_ID", "")
	realID := CollectHardwareIdentity()
	if realID.MachineID == "" {
		t.Fatal("failed to collect genuine host hardware ID")
	}

	// Simulate production release binary (testing.Testing() == false)
	runtimeIsTesting = func() bool { return false }

	attackerMachine := "HHM-FREE-0001-0001-0001"
	attackerAnchor := filepath.Join(t.TempDir(), "attacker-redirected-anchor")
	t.Setenv("HUAHUA_TEST_MACHINE_ID", attackerMachine)
	t.Setenv("HUAHUA_LICENSE_ANCHOR_DIR", attackerAnchor)

	// 1. CollectHardwareIdentity MUST completely ignore HUAHUA_TEST_MACHINE_ID in production!
	prodID := CollectHardwareIdentity()
	if prodID.MachineID != realID.MachineID {
		t.Fatalf("P0-05 BACKDOOR! CollectHardwareIdentity accepted HUAHUA_TEST_MACHINE_ID=%q in production (got %q, want %q)",
			attackerMachine, prodID.MachineID, realID.MachineID)
	}

	// 2. DefaultAnchorDir MUST completely ignore HUAHUA_LICENSE_ANCHOR_DIR and MUST NOT use .test-hw-anchor in production!
	dataDir := t.TempDir()
	resolvedAnchor := DefaultAnchorDir(dataDir)
	if resolvedAnchor == attackerAnchor {
		t.Fatalf("P0-05 BACKDOOR! DefaultAnchorDir accepted HUAHUA_LICENSE_ANCHOR_DIR=%q in production", attackerAnchor)
	}
	if strings.Contains(resolvedAnchor, ".test-hw-anchor") {
		t.Fatalf("P0-05 BACKDOOR! DefaultAnchorDir fell back to test anchor isolation in production: %q", resolvedAnchor)
	}

	// 3. NewEngine in local mode MUST ignore HUAHUA_TEST_MACHINE_ID & MachineIDFlag spoof attempts in production!
	// (Use explicit Config.AnchorDir so test does not touch real host %APPDATA% anchor file.)
	prodEng, err := NewEngine(Config{
		DataDir:       t.TempDir(),
		AnchorDir:     t.TempDir(),
		Mode:          "local",
		MachineIDFlag: "HHM-FLAG-SP00-F001-0001",
	})
	if err != nil {
		t.Fatalf("NewEngine(prod local): %v", err)
	}
	if got := prodEng.HostIdentity().MachineID; got != realID.MachineID {
		t.Fatalf("P0-05 BACKDOOR! Engine.HostIdentity() returned %q instead of real %q in production", got, realID.MachineID)
	}
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/v1/license/consume", nil)
	spoofReq.Header.Set(HeaderMachineID, "HHM-HDR0-SP00-F001-0002")
	resolvedReqID, err := prodEng.ResolveRequestMachineID(spoofReq, "HHM-BODY-SP00-F001-0003")
	if err != nil || resolvedReqID != realID.MachineID {
		t.Fatalf("P0-05 BACKDOOR! ResolveRequestMachineID returned %q (err=%v), want real %q", resolvedReqID, err, realID.MachineID)
	}

	// 4. Explicit constructor option Config.TestMachineID works cleanly for programmatic test injection
	ctorEng, err := NewEngine(Config{
		DataDir:       t.TempDir(),
		AnchorDir:     t.TempDir(),
		Mode:          "local",
		TestMachineID: "HHM-CTOR-INJC-0001-AAAA",
	})
	if err != nil {
		t.Fatalf("NewEngine(ctor TestMachineID): %v", err)
	}
	if got := ctorEng.HostIdentity().MachineID; got != "HHM-CTOR-INJC-0001-AAAA" {
		t.Fatalf("expected explicit Config.TestMachineID to work, got %q", got)
	}
}


