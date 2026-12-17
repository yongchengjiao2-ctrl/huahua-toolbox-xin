package membership

import "time"

// ReportEntry contains no payment notes, bank references, prompts or credentials.
type ReportEntry struct {
	At                                                               time.Time
	User, Team, Kind, Ledger, Source, Order, Reservation, App, Issue string
	ReceivedFen, RefundFen, GiftMicros, GiftFen, Charged, Returned   int64
	Available, Frozen                                                int64
}

// ReportEntries uses the same receipt validation as Finance. Date ranges apply to
// postings, never to the current stock of points shared by all applications.
func (e *Engine) ReportEntries(uid string) []ReportEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	all := e.financeLocked(FinanceFilter{UserID: uid, Page: 1})
	refs := map[string]string{}
	for _, x := range all.Rows {
		if l := x.Ledger; l != nil && (l.Type == "settle" || l.Type == "team_settle") {
			refs[l.ID] = l.ReferenceID
		}
	}
	seen := map[string]bool{}
	rows := []ReportEntry{}
	for _, x := range all.Rows {
		l := x.Ledger
		entry := ReportEntry{At: x.At, User: x.UserID, Order: x.OrderID, Issue: x.Issue, Kind: x.Status}
		if l != nil {
			entry.Ledger, entry.Source, entry.Team = l.ID, l.ReversalRef, l.TeamID
		}
		if x.Issue != "" {
			rows = append(rows, entry)
			continue
		}
		if l == nil {
			continue
		}
		if x.Status == "credited" {
			entry.ReceivedFen = l.ReceivedFen
		}
		if l.Type == "cash_refund" {
			entry.RefundFen = l.RefundFen
		}
		entry.GiftMicros = l.GiftMicros
		if l.DeltaBonusFen > 0 {
			entry.GiftFen = l.DeltaBonusFen
		}
		switch l.Type {
		case "settle", "team_settle", "points_refund":
			id := l.ReferenceID
			if l.Type == "points_refund" {
				id = refs[l.ReversalRef]
			}
			r := e.data.Reservations[id]
			if r == nil || r.UserID != l.UserID || r.Status != ReservationSettled {
				entry.Issue = "结算关联异常"
			} else {
				entry.Reservation, entry.App, entry.Team = id, r.AppID, r.TeamID
				if l.Type == "points_refund" {
					entry.Returned = l.DeltaMicros
				} else if seen[id] {
					entry.Issue = "重复结算"
				} else {
					seen[id] = true
					entry.Charged = r.SettledMicros
				}
			}
		default:
			if entry.ReceivedFen == 0 && entry.RefundFen == 0 && entry.GiftMicros == 0 && entry.GiftFen == 0 {
				continue
			}
		}
		rows = append(rows, entry)
	}
	now := e.now()
	for id, u := range e.data.Users {
		if uid != "" && uid != id {
			continue
		}
		rows = append(rows, ReportEntry{At: now, User: id, Kind: "balance", Available: u.TotalAvailableMicros(), Frozen: u.ReservedMicros})
	}
	if uid == "" {
		for id, t := range e.data.Teams {
			if t != nil {
				rows = append(rows, ReportEntry{At: now, Team: id, Kind: "balance", Available: t.PoolAvailableMicros, Frozen: t.PoolReservedMicros})
			}
		}
	}
	return rows
}
