package membership

import (
	"fmt"
	"testing"
	"time"
)

func TestHH12Finance(t *testing.T) {
	dir := t.TempDir()
	e := reviewEngine(t, dir)
	pendingReview(t, e, "other")
	req := pendingReview(t, e, "u")
	req.ReceivedAt = time.Date(2025, 11, 1, 16, 0, 0, 0, time.UTC)
	if _, err := e.ReviewManual("staff", req); err != nil {
		t.Fatal(err)
	}
	source := e.RefundSources("u")[0]
	if _, _, err := e.ChangeWallet("staff", WalletChange{RequestID: "refund", UserID: "u", Kind: "cash_refund", SourceID: source.LedgerID, RefundFen: 101, RefundNo: "mock", Note: "test"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 31; i++ {
		if _, _, err := e.ChangeWallet("staff", WalletChange{RequestID: fmt.Sprintf("gift-%d", i), UserID: "u", Kind: "promotion", Micros: 125000, Note: "sample"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 21; i++ {
		o, err := e.CreateRechargeOrder("u", "pack_30", "local_sandbox")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if _, _, err = e.ConfirmPaymentCallback(o.ID, "sandbox"); err != nil {
				t.Fatal(err)
			}
		}
	}
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _, rows, orders, r := e.BillingState("u")
	if len(rows) < 33 || len(orders) != 22 || len(r.Issues) > 0 || r.NetReceivedFen != 2899 {
		t.Fatal(len(rows), len(orders), r)
	}
	all := e.Finance(FinanceFilter{Page: 2})
	if all.Pending != 1 || all.PendingFen != 3000 || all.ReceivedFen != 3000 || all.TodayFen != 0 || all.NetReceivedFen != r.NetReceivedFen || all.Total < 53 || len(all.Rows) != 25 || all.Issues != 0 {
		t.Fatalf("unexpected totals %+v", all)
	}
	day := e.Finance(FinanceFilter{Page: 1, Day: "2025-11-02", Channel: "wechat_native", Number: source.LedgerID, UserID: "u"})
	if day.Total != 1 || day.ReceivedFen != 3000 || day.RefundedFen != 0 {
		t.Fatal(day)
	}
	if p := e.Finance(FinanceFilter{Page: 1, UserID: "other", Kind: "pending_review"}); p.Total != 1 || p.Pending != 1 || p.ReceivedFen != 0 {
		t.Fatal(p)
	}
	for i, l := range e.data.Ledgers {
		if l.ID == source.LedgerID {
			e.data.Ledgers[i].ReceivedFen++
		}
	}
	bad := e.Finance(FinanceFilter{Page: 1, Kind: "issue"})
	if bad.Issues < 1 || bad.ReceivedFen != 0 {
		t.Fatal(bad)
	}
	if x := e.Finance(FinanceFilter{}); x.NetReceivedFen != 0 {
		t.Fatal("invalid pair counted", x)
	}
}
