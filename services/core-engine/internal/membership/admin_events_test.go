package membership

import "testing"

func TestHH03LedgerLinks(t *testing.T) {
	e := &Engine{}
	e.data.Orders = map[string]*RechargeOrder{"o": {ID: "o", UserID: "u", MerchantOrderNo: "merchant"}}
	e.data.Ledgers = []LedgerEntry{
		{ID: "l", UserID: "u", Scene: "points_recharge", ReferenceID: "merchant"},
		{ID: "other", UserID: "v", Scene: "points_recharge", ReferenceID: "merchant"},
		{ID: "gift", UserID: "u", Scene: "admin_grant", ReferenceID: "merchant"},
	}
	if rows := e.AdminEvents("", "o", ""); len(rows) != 2 || rows[1].Links.LedgerID != "l" || rows[1].Links.OrderID != "o" {
		t.Fatal("invalid order join")
	}
	e.data.Orders["duplicate"] = &RechargeOrder{ID: "duplicate", UserID: "u", MerchantOrderNo: "merchant"}
	if rows := e.AdminEvents("", "", "l"); len(rows) != 1 || rows[0].Links.OrderID != "" {
		t.Fatal("ambiguous order should be unrecorded")
	}
	for range 35 {
		e.data.Ledgers = append(e.data.Ledgers, LedgerEntry{UserID: "u"})
	}
	if rows := e.AdminEvents("u", "", ""); len(rows) != 39 {
		t.Fatalf("incomplete history: %d", len(rows))
	}
}
