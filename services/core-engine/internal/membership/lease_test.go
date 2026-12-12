package membership

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOfflineLease_Free7Days_And_Paid30Days(t *testing.T) {
	serverDir := t.TempDir()
	localDir := t.TempDir()

	serverEng, err := NewEngine(serverDir)
	if err != nil {
		t.Fatalf("new server engine: %v", err)
	}
	enableLegacyTierProductsForTest(serverEng)
	baseNow := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	serverEng.SetClock(func() time.Time { return baseNow })

	// 1. Free user gets 7-day offline lease
	serverEng.EnsureUserAccount("usr_free", "FreeCreator")
	freeLease, err := serverEng.IssueOfflineLease("usr_free", "freecreator", "FreeCreator", "https://cloud.huahua.example")
	if err != nil {
		t.Fatalf("issue free lease: %v", err)
	}
	if freeLease.Tier != TierFree {
		t.Fatalf("expected free tier, got %s", freeLease.Tier)
	}
	if gotWindow := freeLease.ExpiresAt - freeLease.IssuedAt; gotWindow != 7*86400 {
		t.Fatalf("expected 7 days (604800s) for free tier, got %ds", gotWindow)
	}
	if freeLease.DiscountBps != 10000 || freeLease.MaxConcurrentTasks != 2 || freeLease.MaxCollabEditors != 2 {
		t.Fatalf("unexpected free entitlements: %+v", freeLease)
	}

	// 2. Paid tiers (Pro Monthly, Pro Yearly, Studio Flagship) all get 30-day offline leases
	paidCases := []struct {
		productID string
		wantTier  PlanTier
		wantDisc  int64
		wantTasks int
		wantEds   int
	}{
		{"sub_pro_m", TierProMonth, 9000, 6, 8},
		{"sub_pro_y", TierProYear, 8000, 12, 16},
		{"sub_studio", TierStudioPro, 7500, 32, 50},
	}

	for _, tc := range paidCases {
		uid := "usr_" + string(tc.wantTier)
		serverEng.EnsureUserAccount(uid, uid)
		ord, err := serverEng.CreateRechargeOrder(uid, tc.productID, "wechat_native")
		if err != nil {
			t.Fatalf("create order %s: %v", tc.productID, err)
		}
		if _, _, err := serverEng.ConfirmPaymentCallback(ord.ID, "WX_TEST_"+tc.productID); err != nil {
			t.Fatalf("confirm order %s: %v", tc.productID, err)
		}
		lease, err := serverEng.IssueOfflineLeaseForMachine(uid, uid, uid, "https://cloud.huahua.example", "", "HHM-TEST-PC01-AAAA-1111")
		if err != nil {
			t.Fatalf("issue paid lease %s: %v", tc.wantTier, err)
		}
		if lease.Tier != tc.wantTier {
			t.Fatalf("want tier %s, got %s", tc.wantTier, lease.Tier)
		}
		if gotWindow := lease.ExpiresAt - lease.IssuedAt; gotWindow != 30*86400 {
			t.Fatalf("expected 30 days (2592000s) for %s, got %ds", tc.wantTier, gotWindow)
		}
		if lease.DiscountBps != tc.wantDisc || lease.MaxConcurrentTasks != tc.wantTasks || lease.MaxCollabEditors != tc.wantEds {
			t.Fatalf("unexpected entitlements for %s: %+v", tc.wantTier, lease)
		}

		// Import into local engine and verify offline entitlements take effect
		localEng, err := NewEngine(localDir + "_" + string(tc.wantTier))
		if err != nil {
			t.Fatalf("new local engine: %v", err)
		}
		localEng.SetClock(func() time.Time { return baseNow.Add(2 * time.Hour) })
		localEng.SetLocalMachineID("HHM-TEST-PC01-AAAA-1111")
		if err := localEng.SetTrustedLeasePublicKey(serverEng.LeasePublicKeyHex()); err != nil {
			t.Fatalf("pin trusted pubkey: %v", err)
		}

		verified, st, plan, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: lease})
		if err != nil {
			t.Fatalf("import lease %s: %v", tc.wantTier, err)
		}
		if verified.Tier != tc.wantTier || st.CurrentTier != tc.wantTier || plan.ID != tc.wantTier {
			t.Fatalf("offline tier not applied: verified=%s user=%s plan=%s", verified.Tier, st.CurrentTier, plan.ID)
		}
		if plan.DiscountBps != tc.wantDisc || plan.MaxCollabEditors != tc.wantEds || plan.MaxConcurrentTasks != tc.wantTasks {
			t.Fatalf("offline plan limits mismatch: %+v", plan)
		}

		// Advance clock past 30-day lease expiry -> local engine must automatically revert to Free tier
		localEng.SetClock(func() time.Time { return baseNow.Add(31 * 24 * time.Hour) })
		expiredState, expiredPlan, _, _ := localEng.GetState("local-admin")
		if expiredState.CurrentTier != TierFree || expiredPlan.ID != TierFree {
			t.Fatalf("expected automatic fallback to free after 30d lease expiry, got %s / %s", expiredState.CurrentTier, expiredPlan.ID)
		}
	}
}

func TestOfflineLease_TamperForgeryAndExpiryRejected(t *testing.T) {
	serverEng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("server engine: %v", err)
	}
	localEng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("local engine: %v", err)
	}
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	serverEng.SetClock(func() time.Time { return now })
	localEng.SetClock(func() time.Time { return now })
	localEng.SetLocalMachineID("HHM-TEST-TAMP-0001-AAAA")

	if err := localEng.SetTrustedLeasePublicKey(serverEng.LeasePublicKeyHex()); err != nil {
		t.Fatalf("set trusted pubkey: %v", err)
	}

	serverEng.EnsureUserAccount("usr_pro", "ProUser")
	ord, _ := serverEng.CreateRechargeOrder("usr_pro", "sub_pro_m", "alipay")
	_, _, _ = serverEng.ConfirmPaymentCallback(ord.ID, "ALI_1001")

	validLease, err := serverEng.IssueOfflineLeaseForMachine("usr_pro", "pro_user", "ProUser", "https://cloud.huahua.example", "", "HHM-TEST-TAMP-0001-AAAA")
	if err != nil {
		t.Fatalf("issue valid lease: %v", err)
	}

	// 1. Tamper outer JSON field (Tier escalated to studio_flagship) while keeping original token
	tamperedField := *validLease
	tamperedField.Tier = TierStudioPro
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: &tamperedField}); !errors.Is(err, ErrLeaseTampered) {
		t.Fatalf("expected ErrLeaseTampered on outer field mutation, got %v", err)
	}

	// 2. Tamper inside base64 payload of HHL1 token (escalate discountBps to 5000)
	parts := strings.Split(validLease.Token, ".")
	rawPayload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var mutatedPayload OfflineLeasePayload
	_ = json.Unmarshal(rawPayload, &mutatedPayload)
	mutatedPayload.DiscountBps = 5000
	mutatedBytes, _ := json.Marshal(mutatedPayload)
	forgedToken := LeaseTokenPrefix + "." + base64.RawURLEncoding.EncodeToString(mutatedBytes) + "." + parts[2]
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Token: forgedToken}); !errors.Is(err, ErrLeaseInvalidSignature) {
		t.Fatalf("expected ErrLeaseInvalidSignature on payload mutation, got %v", err)
	}

	// 3. Corrupt 1 byte in signature
	sigBytes, _ := hex.DecodeString(validLease.Signature)
	sigBytes[0] ^= 0xFF
	badSigToken := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(sigBytes)
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Token: badSigToken}); !errors.Is(err, ErrLeaseInvalidSignature) {
		t.Fatalf("expected ErrLeaseInvalidSignature on corrupted signature, got %v", err)
	}

	// 4. Forged lease signed by an attacker's rogue Ed25519 private key
	roguePub, roguePriv, _ := ed25519.GenerateKey(rand.Reader)
	roguePayload := validLease.OfflineLeasePayload
	roguePayload.Tier = TierStudioPro
	roguePayload.KeyID = ed25519KeyID(roguePub)
	roguePayloadBytes, _ := json.Marshal(roguePayload)
	rogueSig := ed25519.Sign(roguePriv, roguePayloadBytes)
	rogueToken := LeaseTokenPrefix + "." + base64.RawURLEncoding.EncodeToString(roguePayloadBytes) + "." + base64.RawURLEncoding.EncodeToString(rogueSig)
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{
		Token:     rogueToken,
		PublicKey: hex.EncodeToString(roguePub),
	}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("expected ErrLeaseUntrustedKey for rogue keypair, got %v", err)
	}

	// 5. Expired lease rejected on import
	localEng.SetClock(func() time.Time { return now.Add(31 * 24 * time.Hour) })
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: validLease}); !errors.Is(err, ErrLeaseExpired) {
		t.Fatalf("expected ErrLeaseExpired, got %v", err)
	}
}

func TestOfflineLease_HMACSHA256_SharedSecret(t *testing.T) {
	serverEng, _ := NewEngine(t.TempDir())
	localEng, _ := NewEngine(t.TempDir())

	serverEng.SetLeaseSharedSecret("huahua-shared-enterprise-secret-2026")
	serverEng.EnsureUserAccount("usr_ent", "EnterpriseUser")
	code, _, _ := serverEng.GenerateRedeemCode(1000, string(TierProYear), "annual vip")
	_, _, _ = serverEng.Redeem("usr_ent", code)

	localEng.SetLocalMachineID("HHM-TEST-HMAC-0001-AAAA")
	lease, err := serverEng.IssueOfflineLeaseForMachine("usr_ent", "ent_user", "EnterpriseUser", "https://ent.huahua.io", LeaseAlgHMAC256, "HHM-TEST-HMAC-0001-AAAA")
	if err != nil {
		t.Fatalf("issue hmac lease: %v", err)
	}
	if lease.Alg != LeaseAlgHMAC256 {
		t.Fatalf("expected HMAC-SHA256 alg, got %s", lease.Alg)
	}

	// Wrong secret must fail verification
	localEng.SetLeaseSharedSecret("wrong-secret")
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: lease}); !errors.Is(err, ErrLeaseInvalidSignature) {
		t.Fatalf("expected signature failure with wrong HMAC secret, got %v", err)
	}

	// Matching secret succeeds when no Ed25519 key is pinned on local engine
	localEng.SetLeaseSharedSecret("huahua-shared-enterprise-secret-2026")
	verified, _, plan, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: lease})
	if err != nil {
		t.Fatalf("import hmac lease with matching secret failed: %v", err)
	}
	if verified.Tier != TierProYear || plan.DiscountBps != 8000 {
		t.Fatalf("unexpected imported HMAC lease state: %+v / %+v", verified, plan)
	}

	// Once an Ed25519 public key is pinned on local engine, HMAC-SHA256 leases MUST be rejected (anti-algorithm-confusion!)
	if err := localEng.SetTrustedLeasePublicKey(serverEng.LeasePublicKeyHex()); err != nil {
		t.Fatalf("pin ed25519 pubkey: %v", err)
	}
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: lease}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("expected ErrLeaseUntrustedKey when HMAC lease is imported onto Ed25519-pinned engine, got %v", err)
	}
}

func TestOfflineLease_AdversarialTrustRootBypassesBlocked(t *testing.T) {
	legitServer, _ := NewEngine(t.TempDir())
	attackerServer, _ := NewEngine(t.TempDir())
	enableLegacyTierProductsForTest(legitServer, attackerServer)
	localDataDir := t.TempDir()
	localEng, _ := NewEngine(localDataDir)
	const pcA = "HHM-P006-PCA0-0001-AAAA"
	localEng.SetLocalMachineID(pcA)

	legitServer.EnsureUserAccount("usr_basic", "BasicUser")
	legitLease, err := legitServer.IssueOfflineLeaseForMachine("usr_basic", "basic_user", "BasicUser", "https://cloud-a.huahua.io", "", pcA)
	if err != nil {
		t.Fatalf("issue legit lease: %v", err)
	}

	// P0-06: Fresh unpinned engine MUST reject unconstrained TOFU import (even for a validly signed lease!)
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{
		Lease:     legitLease,
		PublicKey: legitLease.PublicKey,
	}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("TOFU BYPASS! Expected ErrLeaseUntrustedKey on unpinned engine, got %v", err)
	}

	// Explicitly pin official server key -> now legitimate lease imports cleanly
	if err := localEng.SetTrustedLeasePublicKey(legitServer.LeasePublicKeyHex()); err != nil {
		t.Fatalf("pin legit server key: %v", err)
	}
	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{
		Lease:     legitLease,
		PublicKey: legitLease.PublicKey,
	}); err != nil {
		t.Fatalf("explicitly pinned import failed: %v", err)
	}
	if localEng.TrustedLeasePublicKeyHex() != strings.ToLower(legitServer.LeasePublicKeyHex()) {
		t.Fatalf("failed to pin global TrustedLeasePublicKey: got %q", localEng.TrustedLeasePublicKeyHex())
	}

	// Vector A: Attacker mints studio_flagship lease with their own Ed25519 key under a DIFFERENT issuer
	attackerServer.EnsureUserAccount("usr_evil", "EvilUser")
	ord, _ := attackerServer.CreateRechargeOrder("usr_evil", "sub_studio", "alipay")
	_, _, _ = attackerServer.ConfirmPaymentCallback(ord.ID, "EVIL_TX")
	evilDiffIssuerLease, _ := attackerServer.IssueOfflineLeaseForMachine("usr_evil", "evil_user", "EvilUser", "https://rogue-issuer.attacker.org", "", pcA)

	if _, _, _, err := localEng.ImportOfflineLease("local-admin", ImportLeaseInput{
		Lease:     evilDiffIssuerLease,
		PublicKey: evilDiffIssuerLease.PublicKey,
	}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("Vector A bypass! Expected ErrLeaseUntrustedKey on rogue key, got %v", err)
	}

	// Verify persistence across local engine restart: pinned trust root still blocks rogue key after reload!
	reloadedLocal, err := NewEngine(localDataDir)
	if err != nil {
		t.Fatalf("reload local engine: %v", err)
	}
	reloadedLocal.SetLocalMachineID(pcA)
	if _, _, _, err := reloadedLocal.ImportOfflineLease("local-admin", ImportLeaseInput{
		Lease:     evilDiffIssuerLease,
		PublicKey: evilDiffIssuerLease.PublicKey,
	}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("Vector A bypass after restart! Expected ErrLeaseUntrustedKey, got %v", err)
	}

	// Clearing trusted key MUST NOT re-enable TOFU (import of rogue key STILL fails with ErrLeaseUntrustedKey!)
	if err := reloadedLocal.SetTrustedLeasePublicKey(""); err != nil {
		t.Fatalf("clear non-env key: %v", err)
	}
	if _, _, _, err := reloadedLocal.ImportOfflineLease("local-admin", ImportLeaseInput{
		Lease:     evilDiffIssuerLease,
		PublicKey: evilDiffIssuerLease.PublicKey,
	}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("CLEAR-TO-TOFU BYPASS! Expected ErrLeaseUntrustedKey after clearing trusted key, got %v", err)
	}

	// Vector B: Environment variable HUAHUA_LEASE_PUBLIC_KEY locks trust root against SetTrustedLeasePublicKey overwrite/clear
	t.Setenv("HUAHUA_LEASE_PUBLIC_KEY", legitServer.LeasePublicKeyHex())
	envLockedEng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("init env-locked engine: %v", err)
	}
	envLockedEng.SetLocalMachineID(pcA)
	if !envLockedEng.IsLeasePublicKeyEnvPinned() {
		t.Fatal("expected envPinnedPubKey == true")
	}
	if err := envLockedEng.SetTrustedLeasePublicKey(attackerServer.LeasePublicKeyHex()); !errors.Is(err, ErrLeaseEnvKeyLocked) {
		t.Fatalf("Vector B bypass! Expected ErrLeaseEnvKeyLocked on overwrite, got %v", err)
	}
	if err := envLockedEng.SetTrustedLeasePublicKey(""); !errors.Is(err, ErrLeaseEnvKeyLocked) {
		t.Fatalf("Vector B bypass! Expected ErrLeaseEnvKeyLocked on clear, got %v", err)
	}

	// Vector C: Self-signed HMAC-SHA256 lease when HUAHUA_LEASE_SECRET is unset MUST be rejected (both env-pinned and unpinned!)
	attackerServer.SetLeaseSharedSecret("attacker-self-chosen-secret")
	evilHMACLease, err := attackerServer.IssueOfflineLeaseForMachine("usr_evil", "evil_user", "EvilUser", "https://rogue.io", LeaseAlgHMAC256, pcA)
	if err != nil {
		t.Fatalf("mint evil hmac lease: %v", err)
	}
	if _, _, _, err := envLockedEng.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: evilHMACLease}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("Vector C (pinned) bypass! Expected ErrLeaseUntrustedKey, got %v", err)
	}
	t.Setenv("HUAHUA_LEASE_PUBLIC_KEY", "")
	freshUnpinnedLocal, _ := NewEngine(t.TempDir())
	freshUnpinnedLocal.SetLocalMachineID(pcA)
	if _, _, _, err := freshUnpinnedLocal.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: evilHMACLease}); !errors.Is(err, ErrLeaseInvalidSignature) {
		t.Fatalf("Vector C (unpinned) bypass! Expected ErrLeaseInvalidSignature on unconfigured HMAC lease, got %v", err)
	}
}

func TestP0_06_OfflineLease_OfficialKeySet_MachineBinding_And_ClockRollback(t *testing.T) {
	serverA, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("serverA: %v", err)
	}
	serverB, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("serverB: %v", err)
	}
	attackerServer, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("attackerServer: %v", err)
	}

	baseNow := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	serverA.SetClock(func() time.Time { return baseNow })
	serverB.SetClock(func() time.Time { return baseNow })
	attackerServer.SetClock(func() time.Time { return baseNow })

	// Upgrade usr_vip on serverA & serverB to Studio Flagship
	enableLegacyTierProductsForTest(serverA, serverB, attackerServer)
	for _, srv := range []*Engine{serverA, serverB, attackerServer} {
		srv.EnsureUserAccount("usr_vip", "VIPCreator")
		ord, _ := srv.CreateRechargeOrder("usr_vip", "sub_studio", "alipay")
		_, _, _ = srv.ConfirmPaymentCallback(ord.ID, "TX_STUDIO")
	}

	const (
		machineA = "HHM-P006-MCHA-0001-1111"
		machineB = "HHM-P006-MCHB-0002-2222"
	)

	// 1. Compiled-in official key set supports multi-key rotation and locks against runtime tampering!
	origOfficial := OfficialLeasePublicKeysHex
	OfficialLeasePublicKeysHex = serverA.LeasePublicKeyHex() + "," + serverB.LeasePublicKeyHex()
	t.Cleanup(func() { OfficialLeasePublicKeysHex = origOfficial })

	localDirA := t.TempDir()
	localA, err := NewEngine(localDirA)
	if err != nil {
		t.Fatalf("localA: %v", err)
	}
	localA.SetClock(func() time.Time { return baseNow.Add(1 * time.Hour) })
	localA.SetLocalMachineID(machineA)

	if err := localA.SetTrustedLeasePublicKey(""); !errors.Is(err, ErrLeaseEnvKeyLocked) {
		t.Fatalf("expected OfficialLeasePublicKeysHex to lock SetTrustedLeasePublicKey, got %v", err)
	}

	// Attacker lease signed by key outside official set -> REJECTED!
	attackerLease, _ := attackerServer.IssueOfflineLeaseForMachine("usr_vip", "vip", "VIP", "https://evil.test", "", machineA)
	if _, _, _, err := localA.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: attackerLease}); !errors.Is(err, ErrLeaseUntrustedKey) {
		t.Fatalf("expected ErrLeaseUntrustedKey for key outside official key set, got %v", err)
	}

	// 2. Unbound lease (empty machineId) -> REJECTED with ErrLeaseMachineMismatch!
	unboundLease, err := serverA.IssueOfflineLease("usr_vip", "vip", "VIP", "https://official.huahua.pro")
	if err != nil {
		t.Fatalf("issue unbound lease: %v", err)
	}
	if _, _, _, err := localA.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: unboundLease}); !errors.Is(err, ErrLeaseMachineMismatch) {
		t.Fatalf("expected ErrLeaseMachineMismatch for unbound lease without machineId, got %v", err)
	}

	// 3. Machine-A bound lease works on Machine-A, but copying to Machine-B is REJECTED with ErrLeaseMachineMismatch!
	leaseForA, err := serverB.IssueOfflineLeaseForMachine("usr_vip", "vip", "VIP", "https://official.huahua.pro", "", machineA)
	if err != nil {
		t.Fatalf("issue leaseForA: %v", err)
	}

	// Tampering flat machineId alongside signed token -> ErrLeaseTampered!
	tamperedMach := *leaseForA
	tamperedMach.MachineID = machineB
	if _, _, _, err := localA.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: &tamperedMach}); !errors.Is(err, ErrLeaseTampered) {
		t.Fatalf("expected ErrLeaseTampered when outer machineId diverges from signed payload, got %v", err)
	}

	// Copying Machine-A's valid signed lease to Machine-B -> ErrLeaseMachineMismatch!
	localB, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("localB: %v", err)
	}
	localB.SetClock(func() time.Time { return baseNow.Add(1 * time.Hour) })
	localB.SetLocalMachineID(machineB)
	if _, _, _, err := localB.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: leaseForA}); !errors.Is(err, ErrLeaseMachineMismatch) {
		t.Fatalf("CROSS-MACHINE BYPASS! Expected ErrLeaseMachineMismatch on Machine-B, got %v", err)
	}

	// Rolling system clock BEFORE lease IssuedAt prior to import -> ErrLeaseClockRollback!
	localA.SetClock(func() time.Time { return baseNow.Add(-2 * time.Hour) })
	if _, _, _, err := localA.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: leaseForA}); !errors.Is(err, ErrLeaseClockRollback) {
		t.Fatalf("PRE-IMPORT CLOCK ROLLBACK BYPASS! Expected ErrLeaseClockRollback, got %v", err)
	}

	// Genuine import on Machine-A at Day 0 + 1h succeeds (using 2nd official rotated key serverB)!
	localA.SetClock(func() time.Time { return baseNow.Add(1 * time.Hour) })
	_, stA, planA, err := localA.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: leaseForA})
	if err != nil || stA.CurrentTier != TierStudioPro || planA.DiscountBps != 7500 {
		t.Fatalf("expected valid machine-A lease import to activate studio_flagship, got err=%v tier=%s", err, stA.CurrentTier)
	}
	if paid, _ := localA.HasPaidEntitlement("local-admin"); !paid {
		t.Fatalf("expected HasPaidEntitlement=true on active machine-A lease")
	}

	// Copying persisted membership_ledger_v6.json disk directory from PC-A onto PC-B MUST NOT grant Studio tier on PC-B!
	stolenDiskOnB, err := NewEngine(localDirA)
	if err != nil {
		t.Fatalf("open PC-A disk on PC-B: %v", err)
	}
	stolenDiskOnB.SetClock(func() time.Time { return baseNow.Add(2 * time.Hour) })
	stolenDiskOnB.SetLocalMachineID(machineB)
	stStolen, planStolen, _, _ := stolenDiskOnB.GetState("local-admin")
	if stStolen.CurrentTier != TierFree || planStolen.ID != TierFree || stStolen.ActiveOfflineLease != nil {
		t.Fatalf("DISK COPY BYPASS! Stolen PC-A ledger granted %s on PC-B", stStolen.CurrentTier)
	}
	if paidStolen, _ := stolenDiskOnB.HasPaidEntitlement("local-admin"); paidStolen {
		t.Fatalf("DISK COPY BYPASS! HasPaidEntitlement returned true on PC-B for PC-A's lease")
	}

	// 4. Advance Machine-A clock to Day 20 -> persists highWaterUnix = Day 20!
	day20 := baseNow.Add(20 * 24 * time.Hour)
	localA.SetClock(func() time.Time { return day20 })
	stDay20, _, _, _ := localA.GetState("local-admin")
	if stDay20.CurrentTier != TierStudioPro {
		t.Fatalf("expected active studio_flagship on Day 20, got %s", stDay20.CurrentTier)
	}
	if localA.LeaseHighWaterUnix() < day20.Unix() {
		t.Fatalf("expected LeaseHighWaterUnix >= Day 20 (%d), got %d", day20.Unix(), localA.LeaseHighWaterUnix())
	}

	// Attacker rolls Windows clock back to Day 1 and restarts app -> persisted highWaterUnix MUST invalidate lease!
	restartedA, err := NewEngine(localDirA)
	if err != nil {
		t.Fatalf("restart localA: %v", err)
	}
	restartedA.SetLocalMachineID(machineA)
	restartedA.SetClock(func() time.Time { return baseNow.Add(24 * time.Hour) }) // Rolled back 19 days!

	stRolled, planRolled, _, _ := restartedA.GetState("local-admin")
	if stRolled.CurrentTier != TierFree || planRolled.ID != TierFree || stRolled.ActiveOfflineLease != nil {
		t.Fatalf("CLOCK ROLLBACK BYPASS! Expected TierFree after rolling clock back 19 days, got tier=%s lease=%+v", stRolled.CurrentTier, stRolled.ActiveOfflineLease)
	}
	if paidRolled, _ := restartedA.HasPaidEntitlement("local-admin"); paidRolled {
		t.Fatalf("CLOCK ROLLBACK BYPASS! HasPaidEntitlement stayed true after rolling clock back")
	}
	_, chargeRolled, _ := restartedA.CalculateCharge("local-admin", "canvas_ai_gen", 0, false)
	if chargeRolled != 10*MicrocreditScale {
		t.Fatalf("CLOCK ROLLBACK BYPASS! Expected full 10 pts charge after rollback, got %d", chargeRolled)
	}
	// Attempting to re-import lease while clock is rolled back -> ErrLeaseClockRollback!
	if _, _, _, err := restartedA.ImportOfflineLease("local-admin", ImportLeaseInput{Lease: leaseForA}); !errors.Is(err, ErrLeaseClockRollback) {
		t.Fatalf("CLOCK ROLLBACK RE-IMPORT BYPASS! Expected ErrLeaseClockRollback, got %v", err)
	}

	// 5. Advance past Day 30 expiry (Day 31), then nudge clock back 2 minutes (inside 5-min tolerance) before ExpiresAt -> MUST STILL stay expired via highWaterUnix!
	day31 := baseNow.Add(30*24*time.Hour + 60*time.Second)
	restartedA.SetClock(func() time.Time { return day31 })
	stExp, _, _, _ := restartedA.GetState("local-admin")
	if stExp.CurrentTier != TierFree {
		t.Fatalf("expected expired lease on Day 30+60s, got %s", stExp.CurrentTier)
	}
	// Roll back 2 minutes (now < ExpiresAt, within 5-min skew window, but highWaterUnix > ExpiresAt!)
	restartedA.SetClock(func() time.Time { return baseNow.Add(30*24*time.Hour - 60*time.Second) })
	stNudged, _, _, _ := restartedA.GetState("local-admin")
	if stNudged.CurrentTier != TierFree {
		t.Fatalf("SMALL ROLLBACK RESURRECTION BYPASS! Expected lease to remain expired via highWaterUnix, got %s", stNudged.CurrentTier)
	}
}

// enableLegacyTierProductsForTest re-lists the yearly / studio products (off sale by default)
// so lease tests can still cover subscribers who bought those tiers earlier.
func enableLegacyTierProductsForTest(engines ...*Engine) {
	for _, e := range engines {
		e.mu.Lock()
		for _, id := range []string{"sub_pro_y", "sub_studio"} {
			if p, ok := e.products[id]; ok {
				p.Enabled = true
				e.products[id] = p
			}
		}
		e.mu.Unlock()
	}
}
