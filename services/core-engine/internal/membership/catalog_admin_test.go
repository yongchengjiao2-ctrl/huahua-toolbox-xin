package membership

import (
	"testing"
	"time"
)

func TestCatalogAdminPricingBonusFenAndPersistence(t *testing.T) {
	dir := t.TempDir()
	eng, err := NewEngine(dir)
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	// 1. Update product price, bonusPoints, bonusFen & welcome gift
	wPts := int64(200)
	wBonusFen := int64(500) // ¥5.00 welcome gift
	updated, err := eng.UpdateCatalogConfig(CatalogUpdateInput{
		WelcomePoints:   &wPts,
		WelcomeBonusFen: &wBonusFen,
		Products: []TopupProduct{
			{ID: "pack_30", Name: "超值 500 积分包", Kind: "points_pack", AmountFen: 5000, BonusFen: 1000, Points: 500, BonusPoints: 100, Badge: "充50赠10元", Enabled: true},
			{ID: "sub_pro_m", Name: "专业月卡特惠", Kind: "membership", PlanID: string(TierProMonth), AmountFen: 2900, BonusFen: 500, Points: 1200, BonusPoints: 200, Badge: "限时特惠", Enabled: true},
		},
	}, "admin")
	if err != nil {
		t.Fatalf("UpdateCatalogConfig failed: %v", err)
	}
	if updated.WelcomePoints != 200 || updated.WelcomeBonusFen != 500 {
		t.Fatalf("unexpected welcome settings: %+v", updated)
	}

	// 2. Reload engine from disk and confirm custom pricing & bonusFen persist
	eng2, err := NewEngine(dir)
	if err != nil {
		t.Fatalf("reload NewEngine failed: %v", err)
	}
	cfg := eng2.GetCatalogConfig()
	if cfg.WelcomePoints != 200 || cfg.WelcomeBonusFen != 500 {
		t.Fatalf("persisted welcome settings mismatch: %+v", cfg)
	}

	// 3. New user receives configured welcome points + welcome bonus amount
	newUser := eng2.EnsureUserAccount("usr_bonus_01", "赠金测试用户")
	if newUser.SubAvailableMicros != 200*MicrocreditScale || newUser.GiftBalanceFen != 500 {
		t.Fatalf("expected 200 pts & 500 bonus fen on register, got sub=%d gift=%d", newUser.SubAvailableMicros, newUser.GiftBalanceFen)
	}

	// 4. Create & credit order on edited product -> exact updated AmountFen, Points+BonusPoints, and BonusFen credited!
	ord, err := eng2.CreateRechargeOrderForChannel("usr_bonus_01", "pack_30", "wechat_native", "web")
	if err != nil {
		t.Fatalf("CreateRechargeOrderForChannel failed: %v", err)
	}
	if ord.AmountFen != 5000 || ord.BonusFen != 1000 || ord.GrantMicros != 600*MicrocreditScale || ord.ClientChannel != "web" {
		t.Fatalf("unexpected custom order snapshot: %+v", ord)
	}
	_, credited, err := eng2.ConfirmPaymentCallback(ord.ID, "WX_BONUS_01")
	if err != nil {
		t.Fatalf("ConfirmPaymentCallback failed: %v", err)
	}
	if credited.TopupAvailableMicros != 600*MicrocreditScale || credited.GiftBalanceFen != 1500 {
		t.Fatalf("expected 600 topup pts & 1500 total gift fen (500+1000), got topup=%d gift=%d", credited.TopupAvailableMicros, credited.GiftBalanceFen)
	}

	// 5. Admin direct grant adds both permanent points & gift balance into unified ledger
	granted, err := eng2.AdminGrantUserCredits("usr_bonus_01", 80, 600, "活动补偿", "admin")
	if err != nil {
		t.Fatalf("AdminGrantUserCredits failed: %v", err)
	}
	if granted.TopupAvailableMicros != 680*MicrocreditScale || granted.GiftBalanceFen != 2100 {
		t.Fatalf("unexpected balances after admin grant: topup=%d gift=%d", granted.TopupAvailableMicros, granted.GiftBalanceFen)
	}

	// 6. Reset defaults restores clean baseline
	resetCfg, err := eng2.UpdateCatalogConfig(CatalogUpdateInput{ResetDefaults: true}, "admin")
	if err != nil || resetCfg.WelcomePoints != 100 || resetCfg.WelcomeBonusFen != 0 {
		t.Fatalf("ResetDefaults failed: err=%v cfg=%+v", err, resetCfg)
	}
}

func TestGiftMonth(t *testing.T) {
	dir := t.TempDir()
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	e.EnsureUserAccount("test", "test")
	registered := time.Now().UTC().Add(-5 * 24 * time.Hour)
	before, _, _, _ := e.GetState("test")
	for i := 1; i <= 2; i++ {
		u, err := e.AdminGiftMonth("test", "", "admin", registered)
		if err != nil || u.PaidTier != TierProMonth || !u.PaidTierExpiresAt.Equal(registered.Add(time.Duration(30+i*30)*24*time.Hour)) || before.GiftBalanceFen != u.GiftBalanceFen {
			t.Fatal("gift", err)
		}
	}
	reload, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	u, _, _, orders := reload.GetState("test")
	if len(orders) != 0 || u.PaidTier != TierProMonth {
		t.Fatal("persistence")
	}
}

func TestGiftExpirationBoundary(t *testing.T) {
	e, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	e.now = func() time.Time { return now }
	e.EnsureUserAccount("expired", "expired")
	e.EndTrialNow("expired")
	u, err := e.AdminGiftMonth("expired", "", "admin", now.Add(-90*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	end := *u.PaidTierExpiresAt
	for _, delta := range []time.Duration{-time.Second, 0, time.Second, 24 * time.Hour} {
		now = end.Add(delta)
		paid, _ := e.HasPaidEntitlement("expired")
		_, plan, _, _ := e.GetState("expired")
		if paid != (delta < 0) || (plan.ID != TierFree) != paid {
			t.Fatalf("offset %s paid %v plan %s", delta, paid, plan.ID)
		}
	}
}
