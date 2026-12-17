package membership

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	ac "huahua-toolbox/core-engine/internal/admincontract"
)

func openHH07(t *testing.T, dir string) *Engine {
	t.Helper()
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestHH07Cutover(t *testing.T) {
	dir := t.TempDir()
	raw := `{"users":{"a":{"userId":"a","subAvailableMicros":7,"topupAvailableMicros":50200001,"reservedMicros":100,"giftBalanceFen":13},
 "b":{"userId":"b","topupAvailableMicros":81,"lots":[{"id":"kept","bucket":"topup","remainingMicros":81,"initialMicros":81}]}},
 "reservations":{"r":{"id":"r","userId":"a","status":"reserved","reservedMicros":100}},
 "orders":{"o":{"id":"o","merchantOrderNo":"m","userId":"b","status":"credited","amountFen":99,"grantMicros":81}},
 "ledgers":[{"id":"l","userId":"b","type":"topup","scene":"points_recharge","referenceId":"m","deltaMicros":81,"topupAfterMicros":81}]}`
	if err := os.WriteFile(filepath.Join(dir, "membership_ledger_v6.json"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	var lot string
	for i := 0; i < 3; i++ {
		e := openHH07(t, dir)
		for id, want := range map[string]LedgerBalance{"a": {7, 50200001, 100, 13}, "b": {Topup: 81}} {
			r := e.AdminWallet(id).Reconciliation
			if r.Opening != want || r.Closing != want || len(r.Issues) != 0 || (id == "b" && r.ReceivedFen != 99) || (id == "a" && r.ReceivedFen != 0) {
				t.Fatalf("%s %+v", id, r)
			}
		}
		a := e.data.Users["a"]
		if len(a.Lots) != 2 || i > 0 && a.Lots[0].ID != lot || e.data.Users["b"].Lots[0].ID != "kept" || e.data.Cutover.LegacyRows != 1 || len(e.data.Ledgers) != 2 {
			t.Fatal("migration replayed")
		}
		lot = a.Lots[0].ID
	}
	e := openHH07(t, dir)
	if _, err := e.AdminGrantUserCredits("a", 2, 3, "test", "staff"); err != nil {
		t.Fatal(err)
	}
	r := openHH07(t, dir).AdminWallet("a").Reconciliation
	if len(r.Issues) != 0 || r.Closing.Topup != 50200001+2*MicrocreditScale || r.Closing.GiftFen != 16 || r.ReceivedFen != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestHH07Movements(t *testing.T) {
	dir := t.TempDir()
	e := openHH07(t, dir)
	const uid = "local-admin"
	p := e.products["pack_30"]
	p.BonusPoints = 3
	p.BonusFen = 7
	e.products[p.ID] = p
	o, err := e.CreateRechargeOrder(uid, p.ID, "wechat_native")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err = e.ConfirmPaymentCallback(o.ID, "test-trade"); err != nil {
			t.Fatal(err)
		}
	}
	_, details := e.AdminMoneyPage(uid, "ledger.posted", ac.Pagination{Page: 1, PageSize: 10})
	row := details["ledger.posted:"+ac.ID(e.data.Ledgers[1].ID)]
	if row.OrderID != o.ID || row.GiftMicros != 3*MicrocreditScale || row.ReceivedFen != o.AmountFen || row.After.GiftFen != 7 {
		t.Fatalf("%+v", row)
	}
	before := e.AdminWallet(uid).Subscription
	for _, key := range []string{"partial", "full"} {
		res, err := e.ReserveCredits(uid, "canvas_ai_gen", key, 10*MicrocreditScale)
		if err != nil {
			t.Fatal(err)
		}
		w := e.AdminWallet(uid)
		if w.Reserved != res.ReservedMicros || len(w.Reconciliation.Issues) != 0 {
			t.Fatalf("%+v", w)
		}
		back := res.ReservedMicros
		if key == "partial" {
			_, _, err = e.SettleReservation(res.ID, 123)
			back -= 123
		} else {
			_, _, err = e.RefundReservation(res.ID, "test")
		}
		if err != nil {
			t.Fatal(err)
		}
		l := e.data.Ledgers[len(e.data.Ledgers)-1]
		if l.DeltaMicros != back || l.ReversalMicros != back || l.ReversalRef != res.ID || l.DeltaReservedMicros != -res.ReservedMicros {
			t.Fatalf("%+v", l)
		}
	}
	e = openHH07(t, dir)
	r := e.AdminWallet(uid).Reconciliation
	if len(r.Issues) != 0 || r.Closing.Subscription != before-123 || r.Closing.Reserved != 0 || r.ReceivedFen != o.AmountFen {
		t.Fatalf("%+v", r)
	}
	e.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	_, _, ls, _ := e.GetState(uid)
	if ls[0].Type != "expire" || ls[0].DeltaMicros != 123-before || len(e.AdminWallet(uid).Reconciliation.Issues) != 0 {
		t.Fatal("expiry not posted")
	}
	e.data.Orders[o.ID].AmountFen++
	r = e.AdminWallet(uid).Reconciliation
	if r.ReceivedFen != 0 || !slices.Contains(r.Issues, "receipt_mismatch:"+o.ID) {
		t.Fatalf("%+v", r)
	}
	e.data.Ledgers = append(e.data.Ledgers, e.data.Ledgers[1])
	r = e.AdminWallet(uid).Reconciliation
	if r.ReceivedFen != 0 || !slices.Contains(r.Issues, "receipt_count:"+o.ID) {
		t.Fatalf("%+v", r)
	}
}

func TestHH07CorruptSnapshot(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "membership_ledger_v6.json")
	if err := os.WriteFile(name, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEngine(dir); err == nil {
		t.Fatal("accepted broken snapshot")
	}
	if raw, err := os.ReadFile(name); err != nil || string(raw) != "{" {
		t.Fatal("overwrote broken snapshot")
	}
}

func TestHH07ReceiptScope(t *testing.T) {
	e := openHH07(t, t.TempDir())
	for _, id := range []string{"a", "b", "sandbox"} {
		provider := "wechat_native"
		if id == "sandbox" {
			provider = "local_sandbox"
		}
		o, err := e.CreateRechargeOrder(id, "pack_30", provider)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = e.ConfirmPaymentCallback(o.ID, "same-number-"+id); err != nil {
			t.Fatal(err)
		}
		// Legacy snapshots could contain duplicate receipts before HH-10.
		e.data.Orders[o.ID].ProviderTradeNo = "same-number"
	}
	_, paid := e.AdminBoardSnapshot()
	if paid["sandbox"] != 0 {
		t.Fatal("sandbox counted as income")
	}
	for _, id := range []string{"a", "b", "sandbox"} {
		r := e.AdminWallet(id).Reconciliation
		if r.ReceivedFen != 0 || (id == "sandbox") != (len(r.Issues) == 0) {
			t.Fatalf("%s %+v", id, r)
		}
	}
}
