package membership

import (
	"time"

	ac "huahua-toolbox/core-engine/internal/admincontract"
)

type AdminTier struct {
	PaidTier, CurrentTier                         PlanTier
	PaidTierExpiresAt, TierExpiresAt, TrialEndsAt *time.Time
	Licensed                                      bool
}

// AdminBoardSnapshot avoids creating accounts or trimming orders to GetState's recent 20.
func (e *Engine) AdminBoardSnapshot() (map[string]*AdminTier, map[string]int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	accounts := make(map[string]*AdminTier, len(e.data.Users))
	paid := map[string]int64{}
	for id, u := range e.data.Users {
		if u == nil {
			continue
		}
		tier := &AdminTier{
			Licensed: u.TierSourceLicenseCode != "", PaidTier: u.PaidTier, PaidTierExpiresAt: u.PaidTierExpiresAt,
			CurrentTier: u.CurrentTier, TierExpiresAt: u.TierExpiresAt, TrialEndsAt: u.TrialEndsAt,
		}
		if u.ActiveOfflineLease != nil {
			if lease := e.activeValidOfflineLeaseLocked(u, e.now()); lease != nil && tierRank(lease.Tier) >= tierRank(u.CurrentTier) {
				tier.CurrentTier = lease.Tier
				expires := time.Unix(lease.ExpiresAt, 0)
				if tier.TierExpiresAt == nil || expires.After(*tier.TierExpiresAt) {
					tier.TierExpiresAt = &expires
				}
			}
		}
		accounts[id] = tier
	}
	for _, o := range e.data.Orders {
		if o == nil {
			continue
		}
		if credited(o) {
			paid[o.UserID] += receiptFen(o)
		}
	}
	return accounts, paid
}

type AdminWallet struct {
	Reconciliation LedgerReport `json:"reconciliation"`
	Subscription   int64        `json:"subscriptionMicros"`
	Topup          int64        `json:"topupMicros"`
	Reserved       int64        `json:"reservedMicros"`
	GiftFen        int64        `json:"giftFen"`
	// Paid and Gift split the remaining available points (Subscription+Topup)
	// by where each lot came from. Read-only projection; buckets are unchanged.
	Paid int64 `json:"paidMicros"`
	Gift int64 `json:"giftMicros"`
	// Unattributed covers legacy balances kept without lots (no source known).
	Unattributed int64 `json:"unattributedMicros,omitempty"`
}

// lotPaidLocked returns the cash-backed part of a lot's remaining points.
// A lot is paid only when it came from a credited order with a real receipt;
// that order's bonus points are gift. Cash refunded on the order removes the
// same share of paid points; points reclaimed by order_reversal come off the
// paid part first. Other consumption is split pro rata, because consumption
// records the lot, not which part of it was used. Read-only: nothing is stored.
func (e *Engine) lotPaidLocked(uid string, lot *CreditLot) int64 {
	o := e.data.Orders[lot.SourceOrderID]
	if lot.SourceOrderID == "" || o == nil || o.UserID != uid || !credited(o) || receiptFen(o) <= 0 || o.GrantMicros <= 0 || lot.InitialMicros <= 0 {
		return 0
	}
	var refunded, reclaimed int64
	for i := range e.data.Ledgers {
		l := &e.data.Ledgers[i]
		if l.UserID != uid || l.OrderID != o.ID {
			continue
		}
		switch l.Type {
		case "cash_refund":
			refunded += l.RefundFen
		case "order_reversal":
			reclaimed -= l.DeltaMicros
		}
	}
	receipt := receiptFen(o)
	base := float64(min(max(o.GrantMicros-o.GiftMicros, 0), lot.InitialMicros)) * float64(max(receipt-refunded, 0)) / float64(receipt)
	other := float64(max(lot.InitialMicros-lot.RemainingMicros-reclaimed, 0))
	paid := int64(base - other*base/float64(lot.InitialMicros) - float64(max(reclaimed, 0)))
	return min(max(paid, 0), lot.RemainingMicros)
}

func (e *Engine) AdminWallet(id string) *AdminWallet {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.data.Users[id]
	if u == nil {
		return nil
	}
	w := &AdminWallet{Reconciliation: e.reconcileLocked(u), Reserved: u.ReservedMicros, GiftFen: u.GiftBalanceFen}
	if len(u.Lots) == 0 {
		w.Subscription, w.Topup = u.SubAvailableMicros, u.TopupAvailableMicros
		w.Unattributed = w.Subscription + w.Topup
		return w
	}
	now := e.now()
	for _, lot := range u.Lots {
		if lot == nil || lot.RemainingMicros <= 0 || lot.ExpiresAt != nil && now.After(*lot.ExpiresAt) {
			continue
		}
		if lot.Bucket == BucketSubscription {
			w.Subscription += lot.RemainingMicros
		} else {
			w.Topup += lot.RemainingMicros
		}
		paid := e.lotPaidLocked(id, lot)
		w.Paid += paid
		w.Gift += lot.RemainingMicros - paid
	}
	return w
}

// Match both internal and merchant numbers. Never pick an arbitrary user on duplicates.
func (e *Engine) AdminOrderOwners(number string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var ids []string
	for _, t := range e.data.CutTasks {
		if number != "" && (number == t.ReservationID || number == t.TaskID) {
			ids = append(ids, t.UserID)
		}
	}
	for _, o := range e.data.Orders {
		if number != "" && o != nil && (o.ID == number || o.MerchantOrderNo == number) {
			ids = append(ids, o.UserID)
		}
	}
	return ids
}

type AdminMoneyDetail struct {
	CutOrderID string         `json:"cutOrderId,omitempty"`
	Before     *LedgerBalance `json:"before,omitempty"`
	Posting
	After           *LedgerBalance `json:"after,omitempty"`
	MerchantNo      string         `json:"merchantOrderNo,omitempty"`
	AmountFen       *int64         `json:"amountFen,omitempty"`
	Type            string         `json:"type,omitempty"`
	DeltaMicros     *int64         `json:"deltaMicros,omitempty"`
	TeamDeltaMicros int64          `json:"teamDeltaMicros,omitempty"`
	BonusFen        int64          `json:"deltaBonusFen,omitempty"`
	SettledMicros   *int64         `json:"settledMicros,omitempty"`
}

// AdminMoneyPage joins only this user's visible page to numeric accounting fields.
// A reserve is not a charge. Settlement rows often have a zero balance delta.
func (e *Engine) AdminMoneyPage(uid, kind string, p ac.Pagination) (ac.Page, map[ac.ID]AdminMoneyDetail) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows := e.adminEventsLocked(uid, "", "")
	events := rows[:0]
	for _, ev := range rows {
		if ev.Kind == kind {
			events = append(events, ev)
		}
	}
	page := p.Events(events)
	details := map[ac.ID]AdminMoneyDetail{}
	wanted := map[string]ac.ID{}
	for _, ev := range page.Items {
		if id := ev.Links.OrderID; kind == "order.created" && id != "" {
			if o := e.data.Orders[string(id)]; o != nil && o.UserID == uid {
				amount := o.AmountFen
				details[ev.EventID] = AdminMoneyDetail{MerchantNo: o.MerchantOrderNo, AmountFen: &amount}
			}
		} else if ev.Links.LedgerID != "" {
			wanted[string(ev.Links.LedgerID)] = ev.EventID
		}
	}
	if len(wanted) > 0 {
		cutRefs := map[string]string{}
		for _, t := range e.data.CutTasks {
			if t.UserID == uid {
				cutRefs[t.ReservationID] = t.ReservationID
				if t.Settlement.LedgerID != "" {
					cutRefs[t.Settlement.LedgerID] = t.ReservationID
				}
			}
		}
		started := false
		var prev *LedgerBalance
		for index, l := range e.data.Ledgers {
			if l.UserID != uid {
				continue
			}
			before := prev
			if e.data.Cutover != nil && index >= e.data.Cutover.LegacyRows && !started {
				opening := e.data.Cutover.Opening[uid]
				before = &opening
				started = true
			}
			after := l.balance()
			prev = &after
			key, ok := wanted[l.ID]
			if !ok {
				continue
			}
			delta := l.DeltaMicros
			detail := AdminMoneyDetail{Before: before, Posting: l.Posting, After: &after, Type: l.Type, DeltaMicros: &delta, TeamDeltaMicros: l.TeamDeltaMicros, BonusFen: l.DeltaBonusFen}
			switch l.Type {
			case "reserve", "settle", "refund":
				detail.CutOrderID = cutRefs[l.ReferenceID]
			case "points_refund":
				detail.CutOrderID = cutRefs[l.ReversalRef]
			}
			if l.Type == "settle" || l.Type == "team_settle" {
				if res := e.data.Reservations[l.ReferenceID]; res != nil && res.UserID == uid {
					amount := res.SettledMicros
					detail.SettledMicros = &amount
				}
			}
			details[key] = detail
		}
	}
	return page, details
}
