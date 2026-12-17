package membership

import (
	"fmt"
	"sort"
	"strings"
)

// Posting extends the existing available delta. Gift and reversal are subsets
// of the movement, never extra balances to be added to the wallet.
type Posting struct {
	RefundFen           int64  `json:"refundFen,omitempty"`
	OrderID             string `json:"orderId,omitempty"`
	ReceivedFen         int64  `json:"receivedFen,omitempty"`
	GiftMicros          int64  `json:"giftMicros,omitempty"`
	DeltaReservedMicros int64  `json:"deltaReservedMicros,omitempty"`
	ReversalMicros      int64  `json:"reversalMicros,omitempty"`
	ReversalRef         string `json:"reversalRef,omitempty"`
}

func (e *Engine) postingLocked(uid, kind string, delta int64, ref string) (p Posting) {
	switch kind {
	case "admin_grant", "grant_sub":
		p.GiftMicros = delta
	case "reserve":
		p.DeltaReservedMicros = -delta
	case "refund", "settle":
		if r := e.data.Reservations[ref]; r != nil && r.UserID == uid && r.AccountScope != AccountScopeTeam {
			if kind == "settle" && delta == 0 {
				delta = r.RefundedMicros
			}
			p.DeltaReservedMicros = -r.ReservedMicros
		}
		if delta > 0 {
			p.ReversalMicros, p.ReversalRef = delta, ref
		}
	case "revoke_license":
		p.ReversalMicros = delta // original reference remains in the existing row
	}
	return
}

func receiptFen(o *RechargeOrder) int64 {
	if o.Provider == "local_sandbox" || o.CheckoutMode == "sandbox" {
		return 0
	}
	return o.AmountFen
}

func (l *LedgerEntry) attachReceipt(o *RechargeOrder) {
	l.OrderID, l.ReceivedFen, l.GiftMicros = o.ID, receiptFen(o), o.GiftMicros
}

type LedgerBalance struct {
	Subscription int64 `json:"subscriptionMicros"`
	Topup        int64 `json:"topupMicros"`
	Reserved     int64 `json:"reservedMicros"`
	GiftFen      int64 `json:"giftFen"`
}

func (l LedgerEntry) balance() LedgerBalance {
	return LedgerBalance{l.SubAfterMicros, l.TopupAfterMicro, l.ReservedAfter, l.BonusFenAfter}
}
func balanceOf(u *UserMembershipState) LedgerBalance {
	return LedgerBalance{u.SubAvailableMicros, u.TopupAvailableMicros, u.ReservedMicros, u.GiftBalanceFen}
}

type LedgerCutover struct {
	Version    int                      `json:"version"`
	LegacyRows int                      `json:"legacyRows"`
	Opening    map[string]LedgerBalance `json:"opening"`
}

func paymentRow(l LedgerEntry) bool {
	return l.Type == "topup" && l.Scene == "points_recharge" ||
		l.Type == "grant_sub" && l.Scene == "membership_purchase" ||
		l.Type == "team_recharge" && l.Scene == "team_recharge"
}

func receiptCandidate(l *LedgerEntry) bool {
	return l.Type != "cash_refund" && (paymentRow(*l) || l.OrderID != "" && l.Type != "order_reversal" || l.ReceivedFen != 0)
}

func credited(o *RechargeOrder) bool {
	status := strings.ToLower(strings.TrimSpace(o.Status))
	return status == "credited" || status == "paid" || status == "succeeded"
}

// Migrate once under startup exclusivity. Never replay grants from historical
// rows: v6 snapshots already include them and may lack expiry/settlement deltas.
func (e *Engine) migrateLedger() error {
	d := &e.data
	if d.Users == nil || d.Orders == nil || d.Reservations == nil || d.RedeemCards == nil {
		return fmt.Errorf("invalid membership maps")
	}
	for id, u := range d.Users {
		if u == nil || u.UserID != id {
			return fmt.Errorf("invalid membership user %q", id)
		}
		for _, lot := range u.Lots {
			if lot == nil {
				return fmt.Errorf("invalid lot for %q", id)
			}
		}
	}
	for id, o := range d.Orders {
		if o == nil {
			return fmt.Errorf("invalid order %q", id)
		}
	}
	for id, res := range d.Reservations {
		if res == nil {
			return fmt.Errorf("invalid reservation %q", id)
		}
	}
	if c := d.Cutover; c != nil {
		if c.Version != 1 || c.LegacyRows < 0 || c.LegacyRows > len(d.Ledgers) || c.Opening == nil {
			return fmt.Errorf("invalid membership ledger cutover")
		}
		return nil
	}
	c := &LedgerCutover{1, len(d.Ledgers), map[string]LedgerBalance{}}
	for id, u := range d.Users {
		c.Opening[id] = balanceOf(u)
		if len(u.Lots) != 0 {
			continue
		}
		// Balance-only snapshots need spendable lots, without changing totals.
		for _, b := range []struct {
			bucket BucketType
			amount int64
		}{{BucketSubscription, u.SubAvailableMicros}, {BucketTopup, u.TopupAvailableMicros}} {
			if b.amount <= 0 {
				continue
			}
			lot := &CreditLot{ID: newID("lot"), Bucket: b.bucket, InitialMicros: b.amount, RemainingMicros: b.amount, CreatedAt: e.now(), SourceNote: "旧余额结转"}
			if b.bucket == BucketSubscription {
				lot.ExpiresAt = u.TierExpiresAt
			}
			u.Lots = append(u.Lots, lot)
		}
	}
	type key struct{ user, merchant string }
	orders := map[key]*RechargeOrder{}
	for _, o := range d.Orders {
		if o == nil || o.MerchantOrderNo == "" {
			continue
		}
		k := key{o.UserID, o.MerchantOrderNo}
		if _, seen := orders[k]; seen {
			orders[k] = nil
		} else {
			orders[k] = o
		}
	}
	for i := range d.Ledgers {
		l := &d.Ledgers[i]
		if paymentRow(*l) {
			if o := orders[key{l.UserID, l.ReferenceID}]; o != nil && credited(o) {
				l.attachReceipt(o)
			}
		} else if l.AccountScope != AccountScopeTeam {
			l.Posting = e.postingLocked(l.UserID, l.Type, l.DeltaMicros, l.ReferenceID)
		}
	}
	d.Cutover = c
	return e.saveLocked()
}

type LedgerReport struct {
	RefundedFen    int64         `json:"refundedFen"`
	NetReceivedFen int64         `json:"netReceivedFen"`
	Opening        LedgerBalance `json:"opening"`
	Closing        LedgerBalance `json:"closing"`
	ReceivedFen    int64         `json:"receivedFen"` // verified order/row pairs, including pre-cutover history
	Issues         []string      `json:"issues"`
}

// Read the complete account under the wallet lock. Closing is the posted
// balance; the wallet view separately excludes lots pending lazy expiry.
func (e *Engine) reconcileLocked(u *UserMembershipState) LedgerReport {
	d := &e.data
	r := LedgerReport{Opening: d.Cutover.Opening[u.UserID], Closing: balanceOf(u), Issues: []string{}}
	issue := func(code, id string) { r.Issues = append(r.Issues, code+":"+id) }
	prev := r.Opening
	var lastLegacy *LedgerEntry
	receipts := map[string][]LedgerEntry{}
	refunds := map[string]int64{}
	for i := range d.Ledgers {
		l := &d.Ledgers[i]
		if l.UserID != u.UserID {
			continue
		}
		if l.Type == "cash_refund" {
			if o := d.Orders[l.OrderID]; o == nil || o.UserID != u.UserID || !credited(o) || l.RefundFen <= 0 {
				issue("unmatched_refund", l.ID)
			} else {
				refunds[l.OrderID] += l.RefundFen
			}
		} else if receiptCandidate(l) {
			if o := d.Orders[l.OrderID]; o == nil || o.UserID != u.UserID || !credited(o) {
				issue("unmatched_receipt", l.ID)
			} else {
				receipts[l.OrderID] = append(receipts[l.OrderID], *l)
			}
		}
		if i < d.Cutover.LegacyRows {
			lastLegacy = l
			continue
		}
		after := l.balance()
		if prev.Subscription+prev.Topup+l.DeltaMicros != after.Subscription+after.Topup ||
			prev.Reserved+l.DeltaReservedMicros != after.Reserved || prev.GiftFen+l.DeltaBonusFen != after.GiftFen {
			issue("movement", l.ID)
		}
		prev = after
	}
	if lastLegacy != nil && lastLegacy.balance() != r.Opening {
		issue("legacy_balance", lastLegacy.ID)
	}
	if r.Closing.Subscription < 0 || r.Closing.Topup < 0 || r.Closing.GiftFen < 0 || r.Closing.Reserved < 0 {
		issue("negative_balance", u.UserID)
	}
	if prev != r.Closing {
		issue("closing", u.UserID)
	}
	var sub, topup, frozen int64
	for _, lot := range u.Lots {
		if lot.RemainingMicros < 0 {
			issue("negative_lot", lot.ID)
		}
		if lot.Bucket == BucketSubscription {
			sub += lot.RemainingMicros
		} else {
			topup += lot.RemainingMicros
		}
	}
	for _, res := range d.Reservations {
		if res != nil && res.UserID == u.UserID && res.AccountScope != AccountScopeTeam && res.Status == ReservationActive {
			frozen += res.ReservedMicros
		}
	}
	if sub != r.Closing.Subscription || topup != r.Closing.Topup {
		issue("lots", u.UserID)
	}
	if frozen != r.Closing.Reserved {
		issue("reserved", u.UserID)
	}
	trades := tradeCounts(d.Orders)
	for id, o := range d.Orders {
		if o == nil || o.UserID != u.UserID || !credited(o) {
			continue
		}
		if code := receiptIssue(id, o, receipts[id], trades); code != "" {
			issue(code, id)
			continue
		}
		l := receipts[id][0]
		r.ReceivedFen += l.ReceivedFen
		if refunds[id] > l.ReceivedFen {
			issue("refund_excess", id)
		}
		r.RefundedFen += refunds[id]
	}
	r.NetReceivedFen = r.ReceivedFen - r.RefundedFen
	sort.Strings(r.Issues)
	return r
}

type trade struct{ provider, number string }

func tradeCounts(orders map[string]*RechargeOrder) map[trade]int {

	trades := map[trade]int{}
	for _, o := range orders {
		if o != nil && credited(o) && o.ProviderTradeNo != "" {
			trades[trade{receiptChannel(o), strings.TrimSpace(o.ProviderTradeNo)}]++
		}
	}

	return trades
}
func receiptIssue(id string, o *RechargeOrder, rows []LedgerEntry, trades map[trade]int) string {
	if trades[trade{receiptChannel(o), strings.TrimSpace(o.ProviderTradeNo)}] > 1 {
		return "duplicate_trade"
	}

	if len(rows) != 1 {
		return "receipt_count"
	}
	l := rows[0]
	amount := l.DeltaMicros
	if l.AccountScope == AccountScopeTeam {
		amount = l.TeamDeltaMicros
	}
	if !paymentRow(l) || l.UserID != o.UserID || o.ID != id || o.MerchantOrderNo == "" || l.ReferenceID != o.MerchantOrderNo || l.TeamID != o.TargetTeamID ||
		amount != o.GrantMicros || l.GiftMicros != o.GiftMicros || l.ReceivedFen != receiptFen(o) || o.AmountFen < 0 ||
		(l.AccountScope != AccountScopeTeam && l.DeltaBonusFen != o.BonusFen) {
		return "receipt_mismatch"
	}

	return ""
}
