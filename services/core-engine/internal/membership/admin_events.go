package membership

import ac "huahua-toolbox/core-engine/internal/admincontract"

// AdminEvents reads the complete history without GetState's lazy account creation,
// expiration processing or 30-row truncation. Exactly one selector is required.
func (e *Engine) AdminEvents(userID, orderID, ledgerID string) []ac.Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.adminEventsLocked(userID, orderID, ledgerID)
}
func (e *Engine) adminEventsLocked(userID, orderID, ledgerID string) []ac.Event {
	var out []ac.Event
	if userID == "" && orderID == "" && ledgerID == "" {
		return nil
	}
	type ref struct{ user, merchant string }
	byMerchant := map[ref]string{}
	for _, o := range e.data.Orders {
		if o == nil || (userID != "" && o.UserID != userID) {
			continue
		}
		if o.MerchantOrderNo != "" {
			k := ref{o.UserID, o.MerchantOrderNo}
			if _, exists := byMerchant[k]; exists {
				byMerchant[k] = ""
			} else {
				byMerchant[k] = o.ID
			}
		}
		if (userID != "" && o.UserID == userID) || (orderID != "" && o.ID == orderID) {
			out = append(out, ac.New("order.created", o.ID, o.CreatedAt, o.Status, ac.Links{UserID: ac.ID(o.UserID), OrderID: ac.ID(o.ID)}))
		}
	}
	for _, l := range e.data.Ledgers {
		if userID != "" && l.UserID != userID || ledgerID != "" && l.ID != ledgerID {
			continue
		}
		var linked string
		switch l.Scene {
		case "cash_refund", "order_reversal":
			if o := e.data.Orders[l.OrderID]; o != nil && o.UserID == l.UserID {
				linked = o.ID
			}
		case "membership_purchase", "points_recharge", "team_recharge":
			if l.UserID != "" {
				linked = byMerchant[ref{l.UserID, l.ReferenceID}]
			}
		}
		if orderID != "" && linked != orderID {
			continue
		}

		out = append(out, ac.New("ledger.posted", l.ID, l.CreatedAt, "succeeded", ac.Links{UserID: ac.ID(l.UserID), LedgerID: ac.ID(l.ID), OrderID: ac.ID(linked)}))
	}
	return out
}
