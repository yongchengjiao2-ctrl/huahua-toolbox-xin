package membership

import (
	"context"
	"strings"
	"time"
)

type CutSettlement struct {
	AudioUs  int64     `json:"audioUs,omitempty"`
	Outcome  string    `json:"outcome"`
	Charged  int64     `json:"chargedMicros"`
	Released int64     `json:"releasedMicros"`
	LedgerID string    `json:"ledgerId"`
	At       time.Time `json:"at"`
}

func (e *Engine) boundCutLocked(r *BillingReservation) bool {
	if r.AppID == "cut" && strings.HasPrefix(r.IdempotencyKey, "cut_task_") {
		for _, t := range e.data.CutTasks {
			if t.ReservationID == r.ID {
				return true
			}
		}
	}
	return false
}

func (e *Engine) CutBindings() []CutTaskBinding {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]CutTaskBinding, 0, len(e.data.CutTasks))
	for _, t := range e.data.CutTasks {
		t.PriceJSON = ""
		out = append(out, t)
	}
	return out
}

// FinalizeCut persists the idempotency marker, posting and lot movements together.
// Only the server's terminal execution record determines the outcome.
func (e *Engine) FinalizeCut(uid, id, outcome string) (CutSettlement, error) {
	return e.finalizeCut(uid, id, outcome, 0, 0)
}
func (e *Engine) FinalizeAudioCut(uid, id string, net, audioUs int64) (CutSettlement, error) {
	if net < 0 || audioUs <= 0 {
		return CutSettlement{}, ErrCutConflict
	}
	return e.finalizeCut(uid, id, "applied", net, audioUs)
}
func (e *Engine) finalizeCut(uid, id, outcome string, net, audioUs int64) (CutSettlement, error) {
	var post func()
	e.mu.Lock()
	defer func() {
		e.mu.Unlock()
		if post != nil {
			post()
		}
	}()
	var z CutSettlement
	t, ok := e.data.CutTasks[id]
	if !ok || t.UserID != uid || (t.RuntimeMode == "test" && (net != 0 || t.Final != 0)) || (audioUs > 0 && net == 0 && t.RuntimeMode != "test") {
		return z, ErrCutConflict
	}
	if t.Settlement.LedgerID != "" {
		if t.Settlement.Outcome != outcome || t.Settlement.AudioUs != audioUs || (audioUs > 0 && t.Settlement.Charged != net) {
			return z, ErrCutConflict
		}
		return t.Settlement, nil
	}
	old, base := e.data.Users[uid], e.data.Reservations[t.ReservationID]
	if old == nil || base == nil || base.UserID != uid || base.AppID != "cut" || base.ID != t.ReservationID || base.IdempotencyKey != "cut_task_"+t.RequestID || base.Scene != t.FeatureID || base.AccountScope != AccountScopePersonal || base.Status != ReservationActive || base.ReservedMicros != t.Final || t.Final < 0 || old.ReservedMicros < t.Final {
		return z, ErrCutConflict
	}
	left := t.Final
	for _, a := range base.Allocations {
		if a.Micros < 0 || a.Micros > left {
			return z, ErrCutConflict
		}
		left -= a.Micros
	}
	if left != 0 {
		return z, ErrCutConflict
	}
	u, r := cloneUser(old), cloneReservation(base)
	b := CutSettlement{At: e.now(), Outcome: outcome}
	kind, event := "refund", "refund"
	switch outcome {
	case "applied":
		kind, event = "settle", "spend"
		if audioUs == 0 {
			net = t.Final
		}
		if net > t.Final {
			return z, ErrCutConflict
		}
		b.AudioUs = audioUs
		b.Charged, r.SettledMicros, r.Status = net, net, ReservationSettled
		b.Released = t.Final - net
		r.RefundedMicros = b.Released
		if b.Released > 0 {
			e.returnToLotsLocked(u, r.Allocations, b.Released)
		}
	case "failed", "cancelled", "timed_out", "expired", "interrupted":
		e.returnToLotsLocked(u, r.Allocations, t.Final)
		b.Released, r.RefundedMicros, r.Status = t.Final, t.Final, ReservationRefunded
	default:
		return z, ErrCutConflict
	}
	u.ReservedMicros -= t.Final
	e.recomputeBalancesLocked(u)
	u.Version++
	u.UpdatedAt, r.UpdatedAt = b.At, b.At
	e.data.Users[uid], e.data.Reservations[r.ID] = u, r
	n := len(e.data.Ledgers)
	note := "剪辑任务 " + id + " " + outcome
	if t.RuntimeMode == "test" {
		note += " 管理员测试，用户免扣，供应商可能计费"
	}
	e.appendLedgerLocked(u, kind, b.Released, r.Scene, r.ID, note)
	b.LedgerID = e.data.Ledgers[n].ID
	original := t
	t.Settlement = b
	e.data.CutTasks[id] = t
	if err := e.saveLocked(); err != nil {
		e.data.Users[uid], e.data.Reservations[r.ID], e.data.CutTasks[id] = old, base, original
		e.data.Ledgers = e.data.Ledgers[:n]
		return z, err
	}
	if obs := e.spendObserver; obs != nil && t.Final > 0 {
		ev := SpendEvent{Context: context.Background(), UserID: uid, EventType: event, Scene: r.Scene, ReferenceID: "mem_" + kind + "_" + r.ID, PointsMicros: b.Charged, BalanceAfterMicros: u.TotalAvailableMicros(), Note: note, OccurredAt: b.At}
		if event == "refund" {
			ev.PointsMicros = b.Released
		}
		post = func() { obs(ev) }
	}
	return b, nil
}
