package membership

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTeamGroupUnifiedLeaderGovernanceQuotasAndAntiLaundering(t *testing.T) {
	eng, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	leaderID := "leader_zhang"
	memberAID := "member_li"
	memberBID := "member_wang"
	eng.EnsureUserAccount(leaderID, "张组长")
	eng.EnsureUserAccount(memberAID, "编剧小李")
	eng.EnsureUserAccount(memberBID, "分镜小王")

	// 1. Anti-laundering protection: HHCODE license-bound credits MUST NOT be transferable into a shared team pool!
	eng.GrantLicenseBenefits(leaderID, "HHCODE-LOCKED-1", "HHCODE-****", "", 500, 0)
	if _, err := eng.CreateTeam(leaderID, false, CreateTeamInput{
		Name:               "洗白测试组",
		InitialTransferPts: 200,
	}); err == nil {
		t.Fatalf("SECURITY FAILURE: HHCODE license credits were allowed to fund a shared team pool!")
	}

	// 2. Grant independent Topup credits via Redeem Card -> Self-service team creation with 300 pts initial transfer succeeds!
	redeemCode, _, err := eng.GenerateRedeemCode(500, "", "张组长充值卡")
	if err != nil {
		t.Fatalf("GenerateRedeemCode: %v", err)
	}
	if _, _, err := eng.Redeem(leaderID, redeemCode); err != nil {
		t.Fatalf("Redeem: %v", err)
	}

	team, err := eng.CreateTeam(leaderID, false, CreateTeamInput{
		Name:               "花花A组·爆款短剧",
		Description:        "统一负责人管理算力池",
		InitialTransferPts: 300,
	})
	if err != nil {
		t.Fatalf("CreateTeam self-service failed: %v", err)
	}
	if team.PoolAvailableMicros != 300*MicrocreditScale || team.LeaderUserID != leaderID || team.InviteCode == "" {
		t.Fatalf("unexpected created team state: %+v", team)
	}

	// 3. Direct Cashier Order for Team Pool (only unified leader allowed)
	if _, nonLeaderOrdErr := eng.CreateRechargeOrderForTarget(memberAID, "pack_30", "local_sandbox", "desktop", team.ID); nonLeaderOrdErr == nil {
		t.Fatalf("expected non-leader to be blocked from creating team recharge order")
	}
	teamOrd, err := eng.CreateRechargeOrderForTarget(leaderID, "pack_30", "local_sandbox", "desktop", team.ID)
	if err != nil {
		t.Fatalf("CreateRechargeOrderForTarget leader failed: %v", err)
	}
	if _, _, err := eng.ConfirmPaymentCallback(teamOrd.ID, "SAND_TEAM_001"); err != nil {
		t.Fatalf("ConfirmPaymentCallback team order failed: %v", err)
	}
	detailAfterPay, _, err := eng.GetTeamDetail(leaderID, false, team.ID)
	if err != nil {
		t.Fatalf("GetTeamDetail: %v", err)
	}
	expectedPoolAfterPay := 300*MicrocreditScale + teamOrd.GrantMicros
	if detailAfterPay.PoolAvailableMicros != expectedPoolAfterPay {
		t.Fatalf("expected team pool=%d after cashier order, got %d", expectedPoolAfterPay, detailAfterPay.PoolAvailableMicros)
	}

	// 4. Member joins via invite code & unified leader configures per-member daily/monthly/total caps
	joinedView, err := eng.JoinTeamByInviteCode(memberAID, "li_writer", "编剧小李", team.InviteCode)
	if err != nil {
		t.Fatalf("JoinTeamByInviteCode: %v", err)
	}
	if joinedView.MemberCount != 2 {
		t.Fatalf("expected 2 members after join, got %d", joinedView.MemberCount)
	}
	// Regular member invite code view should be masked
	if !strings.Contains(joinedView.InviteCode, "****") {
		t.Fatalf("expected masked invite code for regular member, got %q", joinedView.InviteCode)
	}

	// Non-leader cannot modify quotas
	dailyCap := int64(30)
	monthlyCap := int64(80)
	totalCap := int64(120)
	enabledTrue := true
	if _, fErr := eng.UpdateTeamMemberQuota(memberAID, false, UpdateMemberQuotaInput{
		TeamID:           team.ID,
		MemberUserID:     memberAID,
		DailyLimitPoints: &dailyCap,
	}); !errors.Is(fErr, ErrTeamForbidden) {
		t.Fatalf("expected ErrTeamForbidden when regular member edits own quota, got %v", fErr)
	}

	// Leader sets Daily=30, Monthly=80, Total=120 for memberA, and sets memberA to team_only mode so quota block is tested cleanly
	if _, err := eng.UpdateTeamMemberQuota(leaderID, false, UpdateMemberQuotaInput{
		TeamID:             team.ID,
		MemberUserID:       memberAID,
		Enabled:            &enabledTrue,
		DailyLimitPoints:   &dailyCap,
		MonthlyLimitPoints: &monthlyCap,
		TotalLimitPoints:   &totalCap,
	}); err != nil {
		t.Fatalf("Leader UpdateTeamMemberQuota failed: %v", err)
	}
	if _, _, err := eng.SetUserTeamBillingPreference(memberAID, team.ID, BillingPrefTeamOnly); err != nil {
		t.Fatalf("SetUserTeamBillingPreference: %v", err)
	}

	// 5. MemberA reserves 20 pts -> settles 15 pts (5 pts returned to BOTH team pool & member quota!)
	res1, err := eng.ReserveCreditsWithTeam(memberAID, "", "yingce_video", "idem-t1", 20*MicrocreditScale, false)
	if err != nil {
		t.Fatalf("ReserveCreditsWithTeam 20 pts failed: %v", err)
	}
	if res1.AccountScope != AccountScopeTeam || res1.TeamID != team.ID || res1.ReservedMicros != 20*MicrocreditScale {
		t.Fatalf("unexpected team reservation: %+v", res1)
	}

	// While 20 pts are reserved, trying to reserve another 15 pts (20+15=35 > dailyCap 30) MUST fail!
	if _, overErr := eng.ReserveCreditsWithTeam(memberAID, "", "yingce_video", "idem-over-inflight", 15*MicrocreditScale, false); overErr == nil {
		t.Fatalf("expected daily quota rejection when in-flight reservation + new request > 30 pts")
	}

	// Settle res1 at actual 12 pts -> 8 pts refunded; used today becomes 12 pts!
	settled1, _, err := eng.SettleReservation(res1.ID, 12*MicrocreditScale)
	if err != nil {
		t.Fatalf("SettleReservation team failed: %v", err)
	}
	if settled1.SettledMicros != 12*MicrocreditScale || settled1.RefundedMicros != 8*MicrocreditScale {
		t.Fatalf("unexpected settle numbers: %+v", settled1)
	}

	// Now 12 + 15 = 27 <= 30 daily cap -> succeeds! Then simulate upstream failure -> 100% RefundReservation!
	res2, err := eng.ReserveCreditsWithTeam(memberAID, "", "yingce_image", "idem-t2", 15*MicrocreditScale, false)
	if err != nil {
		t.Fatalf("ReserveCreditsWithTeam 15 pts after settle surplus return failed: %v", err)
	}
	if _, _, err := eng.RefundReservation(res2.ID, "上游超时自动退款"); err != nil {
		t.Fatalf("RefundReservation team failed: %v", err)
	}

	detailAfterRefund, teamLedgers, _ := eng.GetTeamDetail(leaderID, false, team.ID)
	if detailAfterRefund.PoolAvailableMicros != expectedPoolAfterPay-12*MicrocreditScale || detailAfterRefund.PoolReservedMicros != 0 {
		t.Fatalf("expected pool=%d reserved=0 after settle(12)+refund(15), got avail=%d reserved=%d",
			expectedPoolAfterPay-12*MicrocreditScale, detailAfterRefund.PoolAvailableMicros, detailAfterRefund.PoolReservedMicros)
	}
	if len(teamLedgers) < 5 {
		t.Fatalf("expected rich team audit ledgers, got %d", len(teamLedgers))
	}

	// 6. Leader disables memberA's spending switch -> immediate block!
	enabledFalse := false
	if _, err := eng.UpdateTeamMemberQuota(leaderID, false, UpdateMemberQuotaInput{
		TeamID:       team.ID,
		MemberUserID: memberAID,
		Enabled:      &enabledFalse,
	}); err != nil {
		t.Fatalf("disable member failed: %v", err)
	}
	if _, disErr := eng.ReserveCreditsWithTeam(memberAID, "", "yingce_text", "idem-disabled", 2*MicrocreditScale, false); disErr == nil {
		t.Fatalf("expected disabled member to be blocked from spending team pool")
	}

	// 7. Midnight period rollover resets DailyUsedMicros while preserving MonthlyUsedMicros & TotalUsedMicros!
	_, _ = eng.UpdateTeamMemberQuota(leaderID, false, UpdateMemberQuotaInput{
		TeamID:       team.ID,
		MemberUserID: memberAID,
		Enabled:      &enabledTrue,
	})
	baseNow := time.Now()
	eng.now = func() time.Time { return baseNow.Add(26 * time.Hour) }
	// Yesterday used 12 pts; today after rollover memberA can reserve a full 25 pts (<= 30 daily cap)!
	resNextDay, err := eng.ReserveCreditsWithTeam(memberAID, "", "yingce_video", "idem-nextday", 25*MicrocreditScale, false)
	if err != nil {
		t.Fatalf("expected daily quota reset on next day, got error: %v", err)
	}
	_, _, _ = eng.SettleReservation(resNextDay.ID, 25*MicrocreditScale)

	// 8. Leader adds memberB directly and transfers unified leader role to memberB
	if _, err := eng.AddTeamMemberDirect(leaderID, false, team.ID, memberBID, "wang_sb", "分镜小王", 100, 1000, 0); err != nil {
		t.Fatalf("AddTeamMemberDirect: %v", err)
	}
	transferred, err := eng.TransferTeamLeader(leaderID, false, team.ID, memberBID, "分镜小王")
	if err != nil {
		t.Fatalf("TransferTeamLeader: %v", err)
	}
	if transferred.LeaderUserID != memberBID {
		t.Fatalf("expected new leader %s, got %s", memberBID, transferred.LeaderUserID)
	}
}
