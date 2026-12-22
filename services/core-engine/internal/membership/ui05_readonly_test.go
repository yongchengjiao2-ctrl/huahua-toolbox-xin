package membership

import (
	"encoding/json"
	"strings"
	"testing"
)

// UI-05: read-only projections for the new admin. Balances, buckets and
// ledger rows must stay exactly as before; only extra fields are added.
func TestUI05WalletPaidGiftSplit(t *testing.T) {
	e := reviewEngine(t, t.TempDir())
	req := pendingReview(t, e, "u")
	if _, err := e.ReviewManual("staff", req); err != nil {
		t.Fatal(err)
	}
	check := func(label string) *AdminWallet {
		t.Helper()
		w := e.AdminWallet("u")
		if w == nil {
			t.Fatal(label, "wallet missing")
		}
		if w.Paid+w.Gift+w.Unattributed != w.Subscription+w.Topup || w.Paid < 0 || w.Gift < 0 {
			t.Fatalf("%s: split %+v does not add up to the two buckets", label, w)
		}
		return w
	}
	// pack_30: 300 paid points + 30 bonus points.
	base := check("after receipt")
	if base.Paid != 300*MicrocreditScale {
		t.Fatalf("paid = %d, want 300 points", base.Paid)
	}
	giftBefore := base.Gift
	if giftBefore < 30*MicrocreditScale {
		t.Fatalf("gift = %d, want at least the 30 bonus points", giftBefore)
	}
	// A promotion adds gift only.
	if _, _, err := e.ChangeWallet("staff", WalletChange{RequestID: "promo", UserID: "u", Kind: "promotion", Micros: 2 * MicrocreditScale, Note: "test"}); err != nil {
		t.Fatal(err)
	}
	w := check("after promotion")
	if w.Paid != base.Paid || w.Gift != giftBefore+2*MicrocreditScale {
		t.Fatalf("promotion moved paid: %+v", w)
	}
	// A sandbox order has no receipt, so its points are not cash-backed.
	o, err := e.CreateRechargeOrder("u", "pack_30", "local_sandbox")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.ConfirmPaymentCallback(o.ID, "sandbox"); err != nil {
		t.Fatal(err)
	}
	w = check("after sandbox")
	if w.Paid != base.Paid {
		t.Fatalf("sandbox points counted as paid: %+v", w)
	}
	raw, _ := json.Marshal(w)
	for _, k := range []string{`"subscriptionMicros"`, `"topupMicros"`, `"reservedMicros"`, `"giftFen"`, `"paidMicros"`, `"giftMicros"`} {
		if !strings.Contains(string(raw), k) {
			t.Fatalf("missing %s in %s", k, raw)
		}
	}
	if strings.Contains(string(raw), "unattributedMicros") {
		t.Fatalf("lot-backed wallet should not report unattributed points: %s", raw)
	}
	// Reclaiming 100 paid points comes off the paid part first.
	var source RefundSource
	for _, s := range e.RefundSources("u") {
		if s.OrderID == req.OrderID {
			source = s
		}
	}
	if source.LedgerID == "" {
		t.Fatal("refund source missing")
	}
	if _, _, err := e.ChangeWallet("staff", WalletChange{RequestID: "reclaim", UserID: "u", Kind: "order_reversal", SourceID: source.LedgerID, Micros: 100 * MicrocreditScale, Note: "test"}); err != nil {
		t.Fatal(err)
	}
	w = check("after reversal")
	if w.Paid != base.Paid-100*MicrocreditScale {
		t.Fatalf("reversal should reduce paid by 100 points: %+v", w)
	}
	// Refunding all the cash leaves no cash-backed points, though the points stay usable.
	if _, _, err := e.ChangeWallet("staff", WalletChange{RequestID: "cash", UserID: "u", Kind: "cash_refund", SourceID: source.LedgerID, RefundFen: 3000, RefundNo: "mock-1", Note: "test"}); err != nil {
		t.Fatal(err)
	}
	w = check("after full refund")
	if w.Paid != 0 {
		t.Fatalf("fully refunded order still counted as paid: %+v", w)
	}
}

func TestUI05FinanceRowProduct(t *testing.T) {
	e := reviewEngine(t, t.TempDir())
	req := pendingReview(t, e, "u")
	if _, err := e.ReviewManual("staff", req); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.ChangeWallet("staff", WalletChange{RequestID: "promo", UserID: "u", Kind: "promotion", Micros: MicrocreditScale, Note: "test"}); err != nil {
		t.Fatal(err)
	}
	r := e.Finance(FinanceFilter{Page: 1, UserID: "u"})
	var order, promo *FinanceRow
	for i := range r.Rows {
		switch {
		case r.Rows[i].OrderID == req.OrderID && r.Rows[i].Status == "credited":
			order = &r.Rows[i]
		case r.Rows[i].Status == "promotion":
			promo = &r.Rows[i]
		}
	}
	if order == nil || promo == nil {
		t.Fatalf("rows missing: %+v", r.Rows)
	}
	if order.ProductID != "pack_30" || order.ProductKind != "points_pack" {
		t.Fatalf("order product = %q / %q", order.ProductID, order.ProductKind)
	}
	raw, _ := json.Marshal(promo)
	if strings.Contains(string(raw), "ProductID") || strings.Contains(string(raw), "ProductKind") {
		t.Fatalf("row without order must keep the old shape: %s", raw)
	}
	if k := productKind(&RechargeOrder{PlanID: "pro_monthly"}); k != "membership" {
		t.Fatal(k)
	}
}
