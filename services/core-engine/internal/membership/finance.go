package membership

import (
	"sort"
	"strings"
	"time"
)

var billingZone = time.FixedZone("CST", 8*3600)

type FinanceFilter struct {
	Day, UserID, Number, Channel, Kind string
	Page                               int // zero for dashboard totals only
}

type FinanceRow struct {
	At                                                                time.Time
	UserID, OrderID, Merchant, Trade, Channel, Status, Product, Issue string
	AmountFen                                                         int64
	Ledger                                                            *LedgerEntry
	// ProductID and ProductKind (membership / points_pack) come from the order;
	// rows without an order leave them empty.
	ProductID   string `json:",omitempty"`
	ProductKind string `json:",omitempty"`
}

func productKind(o *RechargeOrder) string {
	if o.ProductSnapshot != nil && o.ProductSnapshot.Kind != "" {
		return o.ProductSnapshot.Kind
	}
	if o.PlanID != "" {
		return "membership"
	}
	return "points_pack"
}

type FinanceResult struct {
	ReceivedFen, TodayFen, RefundedFen, NetReceivedFen, GiftMicros, PendingFen int64
	Orders, Paid, Unpaid, Pending, Issues, Total, PageSize                     int
	Rows                                                                       []FinanceRow
}

// Finance joins each receipt to its order once. Independent movements (including
// refunds) retain their own posting dates, even when the order is older.
func (e *Engine) Finance(f FinanceFilter) FinanceResult {
	e.mu.Lock()
	r := e.financeLocked(f)
	e.mu.Unlock()
	if f.Page > 0 {
		sort.SliceStable(r.Rows, func(i, j int) bool {
			a, b := r.Rows[i], r.Rows[j]
			if a.At.Equal(b.At) {
				return a.OrderID > b.OrderID
			}
			return a.At.After(b.At)
		})
		start := min((f.Page-1)*r.PageSize, len(r.Rows))
		r.Rows = r.Rows[start:min(start+r.PageSize, len(r.Rows))]
	}
	return r
}

func (e *Engine) financeLocked(f FinanceFilter) FinanceResult {
	d := e.data
	r := FinanceResult{PageSize: 25}
	today := e.now().In(billingZone).Format(time.DateOnly)
	receipts := map[string][]LedgerEntry{}
	trades := tradeCounts(d.Orders)
	for i := range d.Ledgers {
		l := &d.Ledgers[i]
		if receiptCandidate(l) {
			if o := d.Orders[l.OrderID]; o != nil && credited(o) && o.UserID == l.UserID {
				receipts[l.OrderID] = append(receipts[l.OrderID], *l)
			}
		}
	}
	add := func(x FinanceRow, order bool) {
		if f.UserID != "" && x.UserID != f.UserID || f.Channel != "" && x.Channel != f.Channel {
			return
		}
		day := x.At.In(billingZone).Format(time.DateOnly)
		if f.Day != "" && day != f.Day {
			return
		}
		l := x.Ledger
		if f.Number != "" && !strings.Contains(strings.ToLower(x.OrderID+" "+x.Merchant+" "+x.Trade), strings.ToLower(f.Number)) && (l == nil || !strings.Contains(strings.ToLower(l.ID+" "+l.ReferenceID), strings.ToLower(f.Number))) {
			return
		}
		switch f.Kind {
		case "":
		case "gift":
			if l == nil || l.GiftMicros <= 0 {
				return
			}
		case "orders":
			if !order {
				return
			}
		case "ledger":
			if l == nil {
				return
			}
		case "issue":
			if x.Issue == "" {
				return
			}
		default:
			if x.Status != f.Kind {
				return
			}
		}
		if order {
			r.Orders++
		}
		if x.Issue != "" {
			r.Issues++
		} else {
			if order {
				switch x.Status {
				case "credited":
					r.Paid++
					r.ReceivedFen += l.ReceivedFen
					if day == today {
						r.TodayFen += l.ReceivedFen
					}
				case "pending_review":
					r.Pending++
					r.PendingFen += x.AmountFen
				case "pending", "created":
					r.Unpaid++
				}
			}
			if l != nil {
				if l.Type == "cash_refund" {
					r.RefundedFen += l.RefundFen
				}
				r.GiftMicros += l.GiftMicros
			}
		}
		r.Total++
		if f.Page > 0 {
			r.Rows = append(r.Rows, x)
		}
	}
	for i := range d.Ledgers {
		l := &d.Ledgers[i]
		o := d.Orders[l.OrderID]
		if receiptCandidate(l) && o != nil && credited(o) && o.UserID == l.UserID {
			continue
		}

		row := *l
		x := FinanceRow{At: l.CreatedAt, UserID: l.UserID, OrderID: l.OrderID, Status: l.Type, Ledger: &row}
		if o != nil {
			x.Merchant = o.MerchantOrderNo
			x.Channel = receiptChannel(o)
			x.Trade = o.ProviderTradeNo
			x.ProductID, x.ProductKind = o.ProductID, productKind(o)
		}
		if receiptCandidate(l) || l.Type == "cash_refund" && (l.RefundFen <= 0 || o == nil || !credited(o) || o.UserID != l.UserID || receiptIssue(l.OrderID, o, receipts[l.OrderID], trades) != "") {
			x.Issue = "missing_receipt"
		}
		add(x, false)
	}
	for id, o := range d.Orders {
		if o == nil {
			continue
		}
		x := FinanceRow{At: o.CreatedAt, UserID: o.UserID, OrderID: id, Merchant: o.MerchantOrderNo, Trade: o.ProviderTradeNo, Channel: receiptChannel(o), Status: o.Status, Product: o.ProductName, AmountFen: o.AmountFen, ProductID: o.ProductID, ProductKind: productKind(o)}
		if o.ReportedAt != nil && o.Status == "pending_review" {
			x.At = *o.ReportedAt
		}
		if credited(o) {
			x.Status = "credited"
			x.Issue = receiptIssue(id, o, receipts[id], trades)
			if len(receipts[id]) == 1 {
				x.Ledger = &receipts[id][0]
				x.At = x.Ledger.CreatedAt
			}
			if o.CreditedAt != nil {
				x.At = *o.CreditedAt
			}
			if at := d.ManualReviews[id].ReceivedAt; !at.IsZero() {
				x.At = at
			}
		}
		add(x, true)
	}
	r.NetReceivedFen = r.ReceivedFen - r.RefundedFen
	return r
}
