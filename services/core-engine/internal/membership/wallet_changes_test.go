package membership

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	ac "huahua-toolbox/core-engine/internal/admincontract"
)

func TestHH11ManualRefundCap(t *testing.T) {
	dir := t.TempDir()
	e := reviewEngine(t, dir)
	req := pendingReview(t, e, "u")
	result, err := e.ReviewManual("staff", req)
	if err != nil {
		t.Fatal(err)
	}
	source := e.RefundSources("u")[0]
	in := WalletChange{RequestID: "partial", UserID: "u", Kind: "cash_refund", SourceID: source.LedgerID, RefundFen: 1001, RefundNo: "fixture-1", Note: "manual sample"}
	path := e.storageFile
	e.storageFile += "/invalid"
	if _, _, err = e.ChangeWallet("staff", in); err == nil {
		t.Fatal("ignored storage failure")
	}
	e.storageFile = path
	if e.RefundSources("u")[0].CashFen != 3000 || len(e.data.WalletRecords) != 0 {
		t.Fatal("failed write changed refundable balance")
	}
	var applied atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			row, replay, err := e.ChangeWallet("staff", in)
			if err != nil || row.Before != row.After || row.OrderID != result.Order.ID {
				t.Error(err, row)
			}
			if !replay {
				applied.Add(1)
			}
		}()
	}
	wg.Wait()
	if applied.Load() != 1 {
		t.Fatal("duplicate refund")
	}
	e, err = NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	in.RequestID = "retry"
	if _, replay, err := e.ChangeWallet("staff", in); err != nil || !replay {
		t.Fatal("receipt replay", err)
	}
	in.RefundNo = "fixture-2"
	in.RefundFen = 2000
	if _, _, err = e.ChangeWallet("staff", in); err == nil {
		t.Fatal("over refund")
	}
	in.RefundFen = 1999
	in.UserID = "other"
	if _, _, err = e.ChangeWallet("staff", in); err == nil {
		t.Fatal("foreign order")
	}
	in.UserID = "u"
	if _, _, err = e.ChangeWallet("staff", in); err != nil {
		t.Fatal(err)
	}
	r := e.AdminWallet("u").Reconciliation
	if len(r.Issues) != 0 || r.ReceivedFen != 3000 || r.RefundedFen != 3000 || r.NetReceivedFen != 0 || r.Closing.Topup != 330*MicrocreditScale {
		t.Fatalf("%+v", r)
	}
	original, _ := e.GetOrder(source.OrderID)
	if original.Status != "credited" || original.AmountFen != 3000 || original.ProviderTradeNo != req.TradeNo {
		t.Fatal("original payment changed")
	}
	if len(e.AdminEvents("", source.OrderID, "")) != 4 {
		t.Fatal("original order, payment and two refunds required")
	}
}

func TestHH11GiftsAdjustmentsAndReturns(t *testing.T) {
	e := reviewEngine(t, t.TempDir())
	for i, k := range []string{"promotion", "membership_gift", "support_compensation", "adjustment"} {
		delta := int64(10 * MicrocreditScale)
		if k == "adjustment" {
			delta = -1
		}
		in := WalletChange{RequestID: fmt.Sprint(i), UserID: "u", Micros: delta, Kind: k, Note: "test"}
		rec, _, err := e.ChangeWallet("finance", in)
		if err != nil || rec.After.Topup-rec.Before.Topup != delta {
			t.Fatal(rec, err)
		}
		in.Micros++
		if _, _, err = e.ChangeWallet("finance", in); err == nil {
			t.Fatal("changed replay")
		}
	}
	res, err := e.ReserveCredits("u", "canvas_ai_gen", "test-res", 5*MicrocreditScale)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.ChangeWallet("staff", WalletChange{RequestID: "excess", UserID: "u", Kind: "adjustment", Micros: -29 * MicrocreditScale, Note: "test"}); err == nil {
		t.Fatal("used frozen funds")
	}
	if _, _, err = e.SettleReservation(res.ID, 1234567); err != nil {
		t.Fatal(err)
	}
	source := e.RefundSources("u")[0]
	in := WalletChange{RequestID: "return", UserID: "u", Kind: "points_refund", Micros: 1234567, SourceID: source.LedgerID, Note: "correction"}
	rec, _, err := e.ChangeWallet("finance", in)
	if err != nil {
		t.Fatal(err)
	}
	if _, replay, err := e.ChangeWallet("finance", in); err != nil || !replay {
		t.Fatal("repeat", err)
	}
	in.RequestID = "more"
	if _, _, err = e.ChangeWallet("finance", in); err == nil {
		t.Fatal("over return")
	}
	wallet := e.AdminWallet("u")
	if wallet.Topup != 30*MicrocreditScale-1 || wallet.Reserved != 0 || wallet.Reconciliation.ReceivedFen != 0 || len(wallet.Reconciliation.Issues) > 0 {
		t.Fatal(wallet)
	}
	_, rows := e.AdminMoneyPage("u", "ledger.posted", ac.Pagination{Page: 1, PageSize: 20})
	d := rows[ac.ID("ledger.posted:"+rec.LedgerID)]
	if d.Before == nil || *d.Before != rec.Before || *d.After != rec.After || d.ReversalRef != source.LedgerID || d.GiftMicros != 0 {
		t.Fatal(d)
	}
	for _, d := range rows {
		if d.Before == nil || d.After == nil || d.ReceivedFen != 0 {
			t.Fatal(d)
		}
	}
}

func TestHH11OrderReversal(t *testing.T) {
	e := reviewEngine(t, t.TempDir())
	req := pendingReview(t, e, "u")
	if _, err := e.ReviewManual("staff", req); err != nil {
		t.Fatal(err)
	}
	if _, err := e.AdminGrantUserCredits("u", 100, 0, "extra", "staff"); err != nil {
		t.Fatal(err)
	}
	source := e.RefundSources("u")[0]
	in := WalletChange{RequestID: "reverse", UserID: "u", Kind: "order_reversal", SourceID: source.LedgerID, Micros: 330 * MicrocreditScale, Note: "test"}
	if _, _, err := e.ChangeWallet("staff", in); err != nil {
		t.Fatal(err)
	}
	in.RequestID = "other"
	in.Micros = 1
	if _, _, err := e.ChangeWallet("staff", in); err == nil {
		t.Fatal("took unrelated points")
	}
	w := e.AdminWallet("u")
	if w.Topup != 100*MicrocreditScale || len(w.Reconciliation.Issues) > 0 || w.Reconciliation.ReceivedFen != 3000 {
		t.Fatal(w)
	}
	if src := e.RefundSources("u")[0]; src.CashFen != 3000 || src.ReclaimMicros != 0 {
		t.Fatal(src)
	}
}
