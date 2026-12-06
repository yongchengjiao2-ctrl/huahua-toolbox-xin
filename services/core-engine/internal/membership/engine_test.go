package membership

import (
	"os"
	"testing"
)

func TestMembershipDualBucketAndReservationLifecycle(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	// 1. Default local user starts with 100 subscription experience points
	state, _, _, _ := eng.GetState("local-admin")
	if state.SubAvailableMicros != 100*MicrocreditScale {
		t.Fatalf("expected 100 sub points, got %d", state.SubAvailableMicros)
	}

	// 2. Purchase 300+30 permanent topup pack and confirm callback idempotently
	ord, err := eng.CreateRechargeOrder("local-admin", "pack_30", "wechat_native")
	if err != nil {
		t.Fatalf("CreateRechargeOrder failed: %v", err)
	}
	_, state, err = eng.ConfirmPaymentCallback(ord.ID, "WX20261205001")
	if err != nil {
		t.Fatalf("ConfirmPaymentCallback failed: %v", err)
	}
	// Replay callback must be idempotent!
	_, stateReplay, err := eng.ConfirmPaymentCallback(ord.ID, "WX20261205001")
	if err != nil {
		t.Fatalf("Replay ConfirmPaymentCallback failed: %v", err)
	}
	if stateReplay.TopupAvailableMicros != 330*MicrocreditScale {
		t.Fatalf("expected 330 topup points after idempotent callback, got %d", stateReplay.TopupAvailableMicros)
	}

	// 3. Upgrade to Pro Monthly (9.0折, +1000 sub points)
	subOrd, err := eng.CreateRechargeOrder("local-admin", "sub_pro_m", "alipay")
	if err != nil {
		t.Fatalf("CreateRechargeOrder sub failed: %v", err)
	}
	_, state, err = eng.ConfirmPaymentCallback(subOrd.ID, "ALI20261205002")
	if err != nil {
		t.Fatalf("Confirm sub callback failed: %v", err)
	}
	if state.CurrentTier != TierProMonth || state.SubAvailableMicros != 1100*MicrocreditScale {
		t.Fatalf("unexpected tier/sub balance: tier=%s sub=%d", state.CurrentTier, state.SubAvailableMicros)
	}

	// 4. Reserve 1200 base points -> Pro 9.0折 = 1080 points -> should deduct exclusively from Sub bucket first (1100 -> 20)!
	res, err := eng.ReserveCredits("local-admin", "831_video_gen", "job-1", 1200*MicrocreditScale)
	if err != nil {
		t.Fatalf("ReserveCredits failed: %v", err)
	}
	if res.ReservedMicros != 1080*MicrocreditScale {
		t.Fatalf("expected 1080 reserved with 90%% Pro discount, got %d", res.ReservedMicros)
	}
	stateAfterRes, _, _, _ := eng.GetState("local-admin")
	if stateAfterRes.SubAvailableMicros != 20*MicrocreditScale || stateAfterRes.TopupAvailableMicros != 330*MicrocreditScale {
		t.Fatalf("expected sub=20, topup=330, got sub=%d topup=%d",
			stateAfterRes.SubAvailableMicros/MicrocreditScale, stateAfterRes.TopupAvailableMicros/MicrocreditScale)
	}

	// 5. Partial settle (actual cost 1000 points -> 80 surplus returned!)
	_, stateSettled, err := eng.SettleReservation(res.ID, 1000*MicrocreditScale)
	if err != nil {
		t.Fatalf("SettleReservation failed: %v", err)
	}
	if stateSettled.ReservedMicros != 0 || stateSettled.SubAvailableMicros != 100*MicrocreditScale {
		t.Fatalf("expected 0 reserved & 100 sub after partial settle, got reserved=%d sub=%d",
			stateSettled.ReservedMicros, stateSettled.SubAvailableMicros)
	}

	// 6. Cross-bucket reservation (200 points -> takes 100 from Sub + 100 from Topup) then full Refund on error!
	res2, err := eng.ReserveCredits("local-admin", "canvas_ai_gen", "job-2", 200*MicrocreditScale)
	if err != nil {
		t.Fatalf("ReserveCredits 2 failed: %v", err)
	}
	_, stateRefunded, err := eng.RefundReservation(res2.ID, "upstream timeout")
	if err != nil {
		t.Fatalf("RefundReservation failed: %v", err)
	}
	if stateRefunded.SubAvailableMicros != 100*MicrocreditScale || stateRefunded.TopupAvailableMicros != 330*MicrocreditScale {
		t.Fatalf("expected full rollback to sub=100 topup=330, got sub=%d topup=%d",
			stateRefunded.SubAvailableMicros/MicrocreditScale, stateRefunded.TopupAvailableMicros/MicrocreditScale)
	}

	// 7. Redeem built-in card HUAHUA-VIP-2026 (+500 permanent points)
	stateRedeemed, granted, err := eng.Redeem("local-admin", "HUAHUA-VIP-2026")
	if err != nil || granted != 500*MicrocreditScale {
		t.Fatalf("Redeem failed: err=%v granted=%d", err, granted)
	}
	if stateRedeemed.TopupAvailableMicros != 830*MicrocreditScale {
		t.Fatalf("expected 830 topup points after redeem, got %d", stateRedeemed.TopupAvailableMicros/MicrocreditScale)
	}
}

func TestP0_02_GlobalBYOKCannotZeroSystemChannelBilling(t *testing.T) {
	eng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	// Create a normal user with 100 welcome points and attempt to enable global BYOKModeEnabled flag!
	eng.EnsureUserAccount("usr_byok_attacker", "Attacker")
	st := eng.SetBYOKMode("usr_byok_attacker", true)
	if st.BYOKModeEnabled {
		t.Fatalf("expected BYOKModeEnabled=false under Official-API-Only policy")
	}

	// 1. Quote/CalculateCharge for system channel (byokChannel=false) MUST NOT be zeroed by global BYOKModeEnabled!
	_, reqSystem, _ := eng.CalculateCharge("usr_byok_attacker", "canvas_ai_gen", 0, false)
	if reqSystem != 10*MicrocreditScale {
		t.Fatalf("P0-02 BYPASS! Expected 10 pts for system channel even with global BYOKModeEnabled=true, got %d", reqSystem)
	}

	// 2. ReserveCredits (default system channel) MUST deduct 10 points!
	resSys1, err := eng.ReserveCredits("usr_byok_attacker", "canvas_ai_gen", "sys-call-1", 0)
	if err != nil {
		t.Fatalf("ReserveCredits system call failed: %v", err)
	}
	if resSys1.ReservedMicros != 10*MicrocreditScale {
		t.Fatalf("P0-02 BYPASS! ReserveCredits charged %d instead of 10 pts", resSys1.ReservedMicros)
	}

	// 3. ReserveCreditsForChannel(..., byokChannel=false) MUST deduct 25 points!
	resSys2, err := eng.ReserveCreditsForChannel("usr_byok_attacker", "831_video_gen", "sys-call-2", 0, false)
	if err != nil {
		t.Fatalf("ReserveCreditsForChannel(false) failed: %v", err)
	}
	if resSys2.ReservedMicros != 25*MicrocreditScale {
		t.Fatalf("P0-02 BYPASS! ReserveCreditsForChannel(false) charged %d instead of 25 pts", resSys2.ReservedMicros)
	}
	afterSys, _, _, _ := eng.GetState("usr_byok_attacker")
	if afterSys.TotalAvailableMicros() != 65*MicrocreditScale {
		t.Fatalf("expected 65 pts remaining (100 - 10 - 25), got %.2f", float64(afterSys.TotalAvailableMicros())/float64(MicrocreditScale))
	}

	// 4. Exhausting remaining credits -> system channel call MUST fail even with global BYOKModeEnabled=true!
	if _, err := eng.ReserveCreditsForChannel("usr_byok_attacker", "canvas_ai_gen", "sys-over", 70*MicrocreditScale, false); err == nil {
		t.Fatalf("P0-02 BYPASS! Expected insufficient credits error when calling system channel with 65 pts < 70 pts")
	}

	// 5. Legitimate per-invocation verified private BYOK channel (byokChannel=true) STILL waives platform credits cleanly!
	resBYOK, err := eng.ReserveCreditsForChannel("usr_byok_attacker", "canvas_ai_gen", "private-byok-1", 0, true)
	if err != nil {
		t.Fatalf("legitimate BYOK channel call failed: %v", err)
	}
	if resBYOK.ReservedMicros != 0 {
		t.Fatalf("expected 0 reserved micros for verified private BYOK channel, got %d", resBYOK.ReservedMicros)
	}
	afterBYOK, _, _, _ := eng.GetState("usr_byok_attacker")
	if afterBYOK.TotalAvailableMicros() != 65*MicrocreditScale {
		t.Fatalf("expected balance unchanged at 65 pts after private BYOK call, got %.2f", float64(afterBYOK.TotalAvailableMicros())/float64(MicrocreditScale))
	}
}

func TestP0_04_NoHardcodedDemoRedeemCodeInProduction(t *testing.T) {
	origIsTesting := runtimeIsTesting
	t.Cleanup(func() { runtimeIsTesting = origIsTesting })

	// Save and unset HUAHUA_SEED_DEMO_CODES to simulate clean production startup
	origEnv, hadEnv := os.LookupEnv("HUAHUA_SEED_DEMO_CODES")
	_ = os.Unsetenv("HUAHUA_SEED_DEMO_CODES")
	t.Cleanup(func() {
		if hadEnv {
			_ = os.Setenv("HUAHUA_SEED_DEMO_CODES", origEnv)
		} else {
			_ = os.Unsetenv("HUAHUA_SEED_DEMO_CODES")
		}
	})

	// 1. Production mode (runtimeIsTesting=false, HUAHUA_SEED_DEMO_CODES unset) -> HUAHUA-VIP-2026 MUST NOT exist!
	runtimeIsTesting = func() bool { return false }
	prodEng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("NewEngine(prod): %v", err)
	}
	if _, granted, err := prodEng.Redeem("local-admin", "HUAHUA-VIP-2026"); err == nil || granted != 0 {
		t.Fatalf("P0-04 BACKDOOR! HUAHUA-VIP-2026 succeeded in production without HUAHUA_SEED_DEMO_CODES=true (granted=%d)", granted)
	}

	// 2. Explicit opt-in HUAHUA_SEED_DEMO_CODES=true in production mode -> seeds HUAHUA-VIP-2026 as requested
	t.Setenv("HUAHUA_SEED_DEMO_CODES", "true")
	optInEng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("NewEngine(prod opt-in): %v", err)
	}
	if _, granted, err := optInEng.Redeem("local-admin", "HUAHUA-VIP-2026"); err != nil || granted != 500*MicrocreditScale {
		t.Fatalf("expected opt-in HUAHUA_SEED_DEMO_CODES=true to seed HUAHUA-VIP-2026, got err=%v granted=%d", err, granted)
	}

	// 3. Explicit HUAHUA_SEED_DEMO_CODES=false even when runtimeIsTesting=true -> MUST NOT seed!
	runtimeIsTesting = func() bool { return true }
	t.Setenv("HUAHUA_SEED_DEMO_CODES", "false")
	optOutEng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("NewEngine(test opt-out): %v", err)
	}
	if _, _, err := optOutEng.Redeem("local-admin", "HUAHUA-VIP-2026"); err == nil {
		t.Fatalf("expected HUAHUA_SEED_DEMO_CODES=false to suppress seeding even in test mode")
	}
}
