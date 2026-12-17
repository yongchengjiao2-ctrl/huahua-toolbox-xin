package membership

import (
	"fmt"
	ac "huahua-toolbox/core-engine/internal/admincontract"
	"testing"
)

func TestHH06BoardAndSettlement(t *testing.T) {
	e := &Engine{}
	e.data.Orders = map[string]*RechargeOrder{}
	for n := 1; n <= 24; n++ {
		id := fmt.Sprint(n)
		e.data.Orders[id] = &RechargeOrder{ID: id, UserID: "u", Status: "credited", AmountFen: 100}
	}
	e.data.Orders["pending"] = &RechargeOrder{ID: "pending", UserID: "u", Status: "pending", AmountFen: 900}
	_, paid := e.AdminBoardSnapshot()
	if paid["u"] != 2400 {
		t.Fatal("truncated or unpaid orders included")
	}
	e.data.Reservations = map[string]*BillingReservation{"r": {UserID: "u", SettledMicros: 750000}}
	e.data.Ledgers = []LedgerEntry{{ID: "l", UserID: "u", Type: "settle", ReferenceID: "r"}, {ID: "x", UserID: "other", Type: "settle", ReferenceID: "r"}}
	page, details := e.AdminMoneyPage("u", "ledger.posted", ac.Pagination{Page: 1, PageSize: 10})
	if page.Total != 1 || len(details) != 1 {
		t.Fatal("unrelated ledger")
	}
	d := details["ledger.posted:l"]
	if d.SettledMicros == nil || *d.SettledMicros != 750000 || *d.DeltaMicros != 0 {
		t.Fatal("settlement confused with balance delta")
	}
	_, details = e.AdminMoneyPage("other", "ledger.posted", ac.Pagination{Page: 1, PageSize: 10})
	if details["ledger.posted:x"].SettledMicros != nil {
		t.Fatal("other account settlement")
	}
}
