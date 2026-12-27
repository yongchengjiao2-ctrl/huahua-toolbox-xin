package team

import (
	"context"
	"strings"
	"testing"
)

// HC-20：账本里的旧工具名读取时显示成花花画布，并和新记录合并统计；库里的原始数据不改。
func TestLedgerShowsLegacyCanvasNameAsHuahua(t *testing.T) {
	s, err := NewService(Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	tm, _, err := s.UpsertTeam("owner", "负责人", UpsertTeamInput{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	record := func(ref, tool string, fen int64) {
		if _, _, err := s.RecordExpense(ctx, RecordExpenseInput{TeamID: tm.ID, OwnerUserID: "owner", EntryType: EntryTypeSpend, ToolID: "yingce-collab-canvas", ToolName: tool, ActionDesc: "花花画布 [image_gen]", AmountFen: fen, RefID: ref}); err != nil {
			t.Fatal(err)
		}
	}
	record("old", "", 100)
	record("new", "影策无限画布", 50) // 旧客户端仍传旧名
	if _, err := s.db.Exec(`UPDATE team_spend_ledger SET tool_name = '影策无限画布', action_desc = '影策画布 [image_gen]' WHERE ref_id = 'old'`); err != nil {
		t.Fatal(err)
	}
	sum, err := s.GetExpenseSummary(tm.ID, "all", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Tools) != 1 || sum.Tools[0].ToolName != "花花画布" || sum.Tools[0].SpendFen != 150 {
		t.Fatalf("新旧名称应合并统计：%+v", sum.Tools)
	}
	for _, q := range []string{"花花画布", "影策"} {
		items, total, err := s.ListLedger(tm.ID, LedgerFilter{Query: q})
		if err != nil || len(items) == 0 || (q == "花花画布" && total != 2) {
			t.Fatalf("按 %s 搜索：%d %+v %v", q, total, items, err)
		}
		for _, it := range items {
			if strings.Contains(it.ToolName+it.ActionDesc, "影策") {
				t.Fatalf("仍显示旧名称：%+v", it)
			}
		}
	}
	raw, err := s.ExportLedgerCSV(tm.ID, LedgerFilter{})
	if err != nil || strings.Contains(string(raw), "影策") {
		t.Fatalf("CSV：%v %s", err, raw)
	}
	var stored string
	if err := s.db.QueryRow(`SELECT tool_name FROM team_spend_ledger WHERE ref_id = 'old'`).Scan(&stored); err != nil || stored != "影策无限画布" {
		t.Fatalf("原始账本不应改动：%q %v", stored, err)
	}
}
