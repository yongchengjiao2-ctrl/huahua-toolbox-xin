package team_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/team"
	"huahua-toolbox/core-engine/internal/yingce"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func intPtr(i int) *int       { return &i }
func int64Ptr(i int64) *int64 { return &i }

func TestSQLitePersistenceAndTeamLifecycle(t *testing.T) {
	dir := t.TempDir()
	svc, err := team.NewService(team.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	dbStat := svc.DatabaseStatus()
	if !dbStat.Ready || dbStat.JournalMode != "wal" {
		t.Fatalf("expected WAL sqlite ready, got %+v", dbStat)
	}
	if _, err := os.Stat(filepath.Join(dir, "huahua_team_v6.db")); err != nil {
		t.Fatalf("expected huahua_team_v6.db to exist: %v", err)
	}

	tm, ownerSeat, err := svc.UpsertTeam("owner_u1", "王总", team.UpsertTeamInput{
		Name:             strPtr("花花短剧一部"),
		MaxSeats:         intPtr(5),
		PointsPerYuan:    int64Ptr(100),
		MonthlyBudgetFen: int64Ptr(50000),
		MachineID:        "HHM-1111-2222-3333-4444",
	})
	if err != nil {
		t.Fatalf("UpsertTeam failed: %v", err)
	}
	if tm.Name != "花花短剧一部" || !tm.Enabled || tm.MaxSeats != 5 || tm.PointsPerYuan != 100 {
		t.Fatalf("unexpected team config: %+v", tm)
	}
	if !strings.HasPrefix(tm.InviteCode, "HHT-") {
		t.Fatalf("expected HHT-* invite code, got %q", tm.InviteCode)
	}
	if ownerSeat == nil || ownerSeat.SeatCode != "S01" || ownerSeat.Role != team.RoleOwner {
		t.Fatalf("expected auto-created S01 owner seat, got %+v", ownerSeat)
	}

	// Rotate invite code
	newCode, err := svc.RotateInviteCode(tm.ID)
	if err != nil || newCode == tm.InviteCode || !strings.HasPrefix(newCode, "HHT-") {
		t.Fatalf("RotateInviteCode failed: newCode=%q err=%v", newCode, err)
	}

	// Add named seats
	wang, err := svc.AddMember(tm.ID, team.AddMemberInput{
		DisplayName:      "剪辑师-小王",
		Role:             team.RoleMember,
		PIN:              "2468",
		MonthlyBudgetFen: 1500, // ¥15.00
	})
	if err != nil {
		t.Fatalf("AddMember wang failed: %v", err)
	}
	if wang.SeatCode != "S02" || !wang.HasPIN {
		t.Fatalf("unexpected wang seat: %+v", wang)
	}

	// Close & reopen DB to verify true SQLite persistence on disk
	if err := svc.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	svc2, err := team.NewService(team.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("reopen NewService failed: %v", err)
	}
	defer svc2.Close()

	reloaded, err := svc2.GetTeamByOwner("owner_u1")
	if err != nil {
		t.Fatalf("GetTeamByOwner after reopen failed: %v", err)
	}
	if reloaded.InviteCode != newCode || reloaded.MonthlyBudgetFen != 50000 {
		t.Fatalf("reloaded team mismatch: %+v", reloaded)
	}
	members, err := svc2.ListMembers(reloaded.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("expected 2 persisted members, got len=%d err=%v", len(members), err)
	}
}

func TestPINVerificationSeatTokenAndMultiDeviceLicensing(t *testing.T) {
	dir := t.TempDir()
	svc, err := team.NewService(team.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Close()

	tm, ownerSeat, err := svc.UpsertTeam("shared_acc", "工作室主号", team.UpsertTeamInput{
		Name:     strPtr("共享剪辑组"),
		MaxSeats: intPtr(2),
	})
	if err != nil {
		t.Fatalf("UpsertTeam: %v", err)
	}
	xiaoLi, err := svc.AddMember(tm.ID, team.AddMemberInput{
		DisplayName: "导演-小李",
		PIN:         "8899",
	})
	if err != nil {
		t.Fatalf("AddMember: %v", err)
	}

	// Wrong PIN must be rejected
	if _, _, err := svc.SelectSeat(tm.ID, xiaoLi.ID, "0000", "HHM-AAAA-BBBB-CCCC-DDDD", "PC-Li", "10.0.0.2"); !errors.Is(err, team.ErrInvalidPIN) {
		t.Fatalf("expected ErrInvalidPIN, got %v", err)
	}

	// Correct PIN succeeds and returns valid HMAC seat token
	selected, token, err := svc.SelectSeat(tm.ID, xiaoLi.ID, "8899", "HHM-AAAA-BBBB-CCCC-DDDD", "PC-Li", "10.0.0.2")
	if err != nil {
		t.Fatalf("SelectSeat with valid PIN failed: %v", err)
	}
	if selected.ID != xiaoLi.ID || !svc.VerifySeatToken(token, tm.ID, xiaoLi.ID) {
		t.Fatalf("expected valid HMAC seat token for xiaoLi")
	}
	// Token MUST NOT validate for another member (anti-forgery)
	if svc.VerifySeatToken(token, tm.ID, ownerSeat.ID) {
		t.Fatalf("seat token for xiaoLi must not verify for ownerSeat")
	}
	if svc.VerifySeatToken(token+"tampered", tm.ID, xiaoLi.ID) {
		t.Fatalf("tampered seat token must not verify")
	}

	// Wire CanShareAccountMachine into licensing.Engine with EnforceSingleMachinePerAccount = true
	licDir := t.TempDir()
	licEng, err := licensing.NewEngine(licensing.Config{
		DataDir: licDir,
		Mode:    "server",
	})
	if err != nil {
		t.Fatalf("licensing.NewEngine: %v", err)
	}
	if _, _, err := licEng.UpdateMachineQuota(licensing.MachineQuotaUpdateInput{
		EnforceSingleMachinePerAccount: boolPtr(true),
	}); err != nil {
		t.Fatalf("UpdateMachineQuota: %v", err)
	}
	licEng.SetMultiSeatChecker(svc.CanShareAccountMachine)

	m1 := "HHM-1000-1000-1000-1001"
	m2 := "HHM-AAAA-BBBB-CCCC-DDDD" // already bound by xiaoLi
	m3 := "HHM-3000-3000-3000-3003" // exceeds maxSeats=2

	// Primary device m1 binds account
	if err := licEng.ValidateAndBindAccountMachine("shared_acc", "studio", m1, false, "10.0.0.1"); err != nil {
		t.Fatalf("m1 login should succeed: %v", err)
	}
	// Second device m2 allowed by Team Mode (2/2 seats)
	if err := licEng.ValidateAndBindAccountMachine("shared_acc", "studio", m2, false, "10.0.0.2"); err != nil {
		t.Fatalf("m2 login should be authorized by Team Mode: %v", err)
	}
	// Third device m3 MUST be rejected because maxSeats=2 is full!
	if err := licEng.ValidateAndBindAccountMachine("shared_acc", "studio", m3, false, "10.0.0.3"); err == nil {
		t.Fatalf("m3 login should be rejected when maxSeats=2 is full")
	}
}

func TestMultiMemberSpendAttributionSummaryAndCSV(t *testing.T) {
	dir := t.TempDir()

	svc, err := team.NewService(team.Config{
		DataDir: dir,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	memEng, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}
	memEng.SetSpendObserver(svc.ObserveMembershipEvent)

	// Setup shared account with plenty of points via verified recharge callback
	ownerID := "studio_master"
	tm, ownerSeat, err := svc.UpsertTeam(ownerID, "花花总监", team.UpsertTeamInput{
		Name:             strPtr("漫剧联合团队"),
		MaxSeats:         intPtr(10),
		PointsPerYuan:    int64Ptr(100), // 100 pts = ¥1.00 (1 pt = ¥0.01)
		MonthlyBudgetFen: int64Ptr(10000),
	})
	if err != nil {
		t.Fatalf("UpsertTeam: %v", err)
	}

	xiaoWang, err := svc.AddMember(tm.ID, team.AddMemberInput{
		DisplayName:      "剪辑师-小王",
		MonthlyBudgetFen: 1500, // ¥15.00 budget -> will exceed!
	})
	if err != nil {
		t.Fatalf("AddMember xiaoWang: %v", err)
	}
	xiaoZhang, err := svc.AddMember(tm.ID, team.AddMemberInput{
		DisplayName:      "后期-小张",
		MonthlyBudgetFen: 5000, // ¥50.00 budget
	})
	if err != nil {
		t.Fatalf("AddMember xiaoZhang: %v", err)
	}
	idleSeat, err := svc.AddMember(tm.ID, team.AddMemberInput{
		DisplayName: "实习生-小赵",
	})
	if err != nil {
		t.Fatalf("AddMember idleSeat: %v", err)
	}

	// 1. Recharge ¥98.00 (1000+180 points) on shared account -> triggers SpendObserver topup
	ord, err := memEng.CreateRechargeOrder(ownerID, "pack_98", "wechat_native")
	if err != nil {
		t.Fatalf("CreateRechargeOrder: %v", err)
	}
	if _, _, err := memEng.ConfirmPaymentCallback(ord.ID, "WX-TRD-001"); err != nil {
		t.Fatalf("ConfirmPaymentCallback: %v", err)
	}
	// Replay callback must be 100% idempotent
	if _, _, err := memEng.ConfirmPaymentCallback(ord.ID, "WX-TRD-001"); err != nil {
		t.Fatalf("ConfirmPaymentCallback replay: %v", err)
	}

	// 2. 小王 runs 831_video_gen (25 pts = ¥0.25) via membership SettleReservationWithContext
	ctxWang := team.WithOperator(context.Background(), team.OperatorInfo{
		TeamID:      tm.ID,
		OwnerUserID: ownerID,
		MemberID:    xiaoWang.ID,
		MemberName:  xiaoWang.DisplayName,
		SeatCode:    xiaoWang.SeatCode,
		MachineID:   "HHM-WANG-0001-0001-0001",
		Verified:    true,
	})
	res1, err := memEng.ReserveCredits(ownerID, "831_video_gen", "idem_wang_1", 25*membership.MicrocreditScale)
	if err != nil {
		t.Fatalf("ReserveCredits res1: %v", err)
	}
	if _, _, err := memEng.SettleReservationWithContext(ctxWang, res1.ID, 25*membership.MicrocreditScale); err != nil {
		t.Fatalf("SettleReservationWithContext res1: %v", err)
	}

	// 3. 小王 also records an explicit ¥20.00 Yingce GPU render spend (exceeds ¥15.00 budget!)
	e1, dedup1, err := svc.RecordExpense(ctxWang, team.RecordExpenseInput{
		TeamID:     tm.ID,
		EntryType:  team.EntryTypeSpend,
		ToolID:     "yingce-collab-canvas",
		ToolName:   "影策无限画布",
		ActionDesc: "第1-5集漫剧分镜批量出图",
		AmountFen:  2000, // ¥20.00
		RefID:      "batch_wang_ep1_5",
	})
	if err != nil || dedup1 || e1.AmountFen != 2000 {
		t.Fatalf("RecordExpense wang failed: entry=%+v dedup=%v err=%v", e1, dedup1, err)
	}
	// Duplicate ref_id must deduplicate without double-counting!
	_, dedup2, err := svc.RecordExpense(ctxWang, team.RecordExpenseInput{
		TeamID:    tm.ID,
		EntryType: team.EntryTypeSpend,
		ToolID:    "yingce-collab-canvas",
		AmountFen: 2000,
		RefID:     "batch_wang_ep1_5",
	})
	if err != nil || !dedup2 {
		t.Fatalf("expected deduplicated=true for duplicate ref_id, got dedup=%v err=%v", dedup2, err)
	}

	// 4. 小张 uses Yingce BillingBridge /api/v1/yingce/billing/settle -> 150 units = ¥1.50
	yingceBridge := yingce.NewBillingBridge(memEng)
	yingceBridge.SetUsageObserver(svc.ObserveYingceUsage)
	mux := http.NewServeMux()
	yingceBridge.RegisterRoutes(mux, func(r *http.Request) (string, string, string, bool) {
		return ownerID, "studio_master", "member", true
	})

	ctxZhang := team.WithOperator(context.Background(), team.OperatorInfo{
		TeamID:      tm.ID,
		OwnerUserID: ownerID,
		MemberID:    xiaoZhang.ID,
		MemberName:  xiaoZhang.DisplayName,
		SeatCode:    xiaoZhang.SeatCode,
		MachineID:   "HHM-ZHNG-0002-0002-0002",
		Verified:    true,
	})
	settleBody := `{"reservationId":"yc_r1","taskId":"yc_task_99","action":"video_gen","model":"seedance-2.0","usedUnits":150}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/yingce/billing/settle", strings.NewReader(settleBody)).WithContext(ctxZhang)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("yingce settle expected 200, got %d", rr.Code)
	}

	// 5. 小张 has a failed TTS reservation refunded (10 pts = ¥0.10)
	res2, err := memEng.ReserveCredits(ownerID, "tts_synth", "idem_zhang_refund", 10*membership.MicrocreditScale)
	if err != nil {
		t.Fatalf("ReserveCredits res2: %v", err)
	}
	if _, _, err := memEng.RefundReservationWithContext(ctxZhang, res2.ID, "测试超时退回"); err != nil {
		t.Fatalf("RefundReservationWithContext res2: %v", err)
	}

	// Verify SQLite GROUP BY ExpenseSummary
	summary, err := svc.GetExpenseSummary(tm.ID, "month", "", "")
	if err != nil {
		t.Fatalf("GetExpenseSummary failed: %v", err)
	}
	// Expected spend: 小王 (25 fen + 2000 fen = 2025 fen) + 小张 (150 fen) = 2175 fen (¥21.75)
	if summary.TotalSpendFen != 2175 {
		t.Fatalf("expected TotalSpendFen=2175, got %d (summary=%+v)", summary.TotalSpendFen, summary)
	}
	if summary.TotalTopupFen != 9800 {
		t.Fatalf("expected TotalTopupFen=9800, got %d", summary.TotalTopupFen)
	}
	if summary.TotalRefundFen != 10 {
		t.Fatalf("expected TotalRefundFen=10, got %d", summary.TotalRefundFen)
	}
	if summary.NetSpendFen != 2165 {
		t.Fatalf("expected NetSpendFen=2165, got %d", summary.NetSpendFen)
	}
	if summary.ActiveMemberCount != 2 {
		t.Fatalf("expected ActiveMemberCount=2, got %d", summary.ActiveMemberCount)
	}
	if len(summary.Members) != 4 {
		t.Fatalf("expected 4 members in summary, got %d", len(summary.Members))
	}
	// Top spender MUST be 小王 with overBudget=true
	top := summary.Members[0]
	if top.MemberID != xiaoWang.ID || top.SpendFen != 2025 || !top.OverBudget || top.TopTool != "影策无限画布" {
		t.Fatalf("unexpected top spender: %+v", top)
	}
	// Second spender MUST be 小张 with spendFen=150, overBudget=false
	second := summary.Members[1]
	if second.MemberID != xiaoZhang.ID || second.SpendFen != 150 || second.OverBudget || second.RefundFen != 10 {
		t.Fatalf("unexpected second spender: %+v", second)
	}
	if len(summary.Tools) < 2 || summary.Tools[0].ToolID != "yingce-collab-canvas" {
		t.Fatalf("unexpected tool distribution: %+v", summary.Tools)
	}
	if len(summary.DailyTrend) == 0 {
		t.Fatalf("expected non-empty dailyTrend")
	}
	var trendSpend, trendTopup, trendRefund int64
	for _, pt := range summary.DailyTrend {
		if _, parseErr := time.Parse("2006-01-02", pt.Date); parseErr != nil {
			t.Fatalf("invalid dailyTrend date %q: %v", pt.Date, parseErr)
		}
		trendSpend += pt.SpendFen
		trendTopup += pt.TopupFen
		trendRefund += pt.RefundFen
	}
	if trendSpend != 2175 || trendTopup != 9800 || trendRefund != 10 {
		t.Fatalf("unexpected dailyTrend totals: %+v", summary.DailyTrend)
	}

	// Verify filtered ledger
	wangItems, wangTotal, err := svc.ListLedger(tm.ID, team.LedgerFilter{MemberID: xiaoWang.ID, EntryType: team.EntryTypeSpend})
	if err != nil || wangTotal != 2 || len(wangItems) != 2 {
		t.Fatalf("expected 2 spend entries for xiaoWang, got total=%d len=%d err=%v", wangTotal, len(wangItems), err)
	}

	// Verify UTF-8 BOM CSV export
	csvBytes, err := svc.ExportLedgerCSV(tm.ID, team.LedgerFilter{})
	if err != nil {
		t.Fatalf("ExportLedgerCSV failed: %v", err)
	}
	if !bytes.HasPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM prefix in CSV")
	}
	csvStr := string(csvBytes[3:])
	if !strings.Contains(csvStr, "时间,成员,席位号,类型,使用工具,操作明细,消耗积分,费用(元),关联单号,设备码") {
		t.Fatalf("missing expected Chinese CSV header: %s", csvStr)
	}
	if !strings.Contains(csvStr, "剪辑师-小王") || !strings.Contains(csvStr, "20.00") || !strings.Contains(csvStr, "后期-小张") {
		t.Fatalf("CSV missing member spend records: %s", csvStr)
	}

	// Verify soft-disable vs hard-delete member
	deletedWang, err := svc.RemoveOrDisableMember(tm.ID, xiaoWang.ID)
	if err != nil || deletedWang {
		t.Fatalf("member with spend history must be soft-disabled (deleted=false), got deleted=%v err=%v", deletedWang, err)
	}
	deletedIdle, err := svc.RemoveOrDisableMember(tm.ID, idleSeat.ID)
	if err != nil || !deletedIdle {
		t.Fatalf("member with 0 spend history must be hard-deleted (deleted=true), got deleted=%v err=%v", deletedIdle, err)
	}
	if _, err := svc.RemoveOrDisableMember(tm.ID, ownerSeat.ID); err == nil {
		t.Fatalf("owner seat must never be removable")
	}
}

func TestInviteJoinWorkspaceDelegationAndHTTPRoutes(t *testing.T) {
	dir := t.TempDir()
	svc, err := team.NewService(team.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	tm, _, err := svc.UpsertTeam("boss_1", "老板", team.UpsertTeamInput{Name: strPtr("短剧联创团队")})
	if err != nil {
		t.Fatalf("UpsertTeam: %v", err)
	}

	// Teammate with separate account joins via invite code
	joinedTeam, member, token, err := svc.JoinByInviteCode("editor_2", tm.InviteCode, "剪辑-阿杰", "HHM-EDIT-0002-0002-0002", "MacBook", "10.0.0.9")
	if err != nil {
		t.Fatalf("JoinByInviteCode: %v", err)
	}
	if joinedTeam.ID != tm.ID || member.BoundUserID != "editor_2" || !svc.VerifySeatToken(token, tm.ID, member.ID) {
		t.Fatalf("unexpected join result: team=%+v member=%+v", joinedTeam, member)
	}
	if resolved := svc.ResolveWorkspaceOwner("editor_2"); resolved != "boss_1" {
		t.Fatalf("expected ResolveWorkspaceOwner(editor_2)=boss_1, got %q", resolved)
	}

	// Register & list shared resources via HTTP API
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux, team.RouteOptions{
		RequireAuth: func(w http.ResponseWriter, r *http.Request) (string, string, string, string, bool) {
			return "boss_1", "boss", "老板", "admin", true
		},
		GetLiveResources: func(ownerUserID string, t *team.Team) []team.LiveResourceBucket {
			return []team.LiveResourceBucket{
				{Type: "dramas", Title: "共享剧集台账", Count: 12, Enabled: true, ToolID: "drama-registry"},
			}
		},
	})

	// GET /api/v1/team/state
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/team/state", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/team/state status=%d body=%s", rr.Code, rr.Body.String())
	}
	var stResp team.TeamStateResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &stResp); err != nil || !stResp.Enabled || len(stResp.Members) != 2 {
		t.Fatalf("unexpected state response: err=%v resp=%+v", err, stResp)
	}

	// POST /api/v1/team/resources
	resBody := `{"resourceType":"drama","resourceId":"ep_01_10","title":"霸总归来 1-10集素材库"}`
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, httptest.NewRequest(http.MethodPost, "/api/v1/team/resources", strings.NewReader(resBody)))
	if rr2.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/team/resources status=%d body=%s", rr2.Code, rr2.Body.String())
	}

	// GET /api/v1/team/resources
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, httptest.NewRequest(http.MethodGet, "/api/v1/team/resources", nil))
	if rr3.Code != http.StatusOK || !strings.Contains(rr3.Body.String(), "霸总归来") || !strings.Contains(rr3.Body.String(), "共享剧集台账") {
		t.Fatalf("GET /api/v1/team/resources unexpected body: %s", rr3.Body.String())
	}
}
