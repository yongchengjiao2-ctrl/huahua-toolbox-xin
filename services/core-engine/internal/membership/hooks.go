package membership

import (
	"context"
	"time"
)

// SpendEvent describes a finalized membership wallet mutation (settlement, refund, or recharge)
// emitted to downstream observers such as the Team Mode SQLite spend ledger.
type SpendEvent struct {
	Context            context.Context `json:"-"`
	UserID             string          `json:"userId"`
	EventType          string          `json:"eventType"` // "spend" | "refund" | "topup"
	Scene              string          `json:"scene"`
	ReferenceID        string          `json:"referenceId"`
	PointsMicros       int64           `json:"pointsMicros"`       // positive magnitude of points involved
	AmountFen          int64           `json:"amountFen"`          // explicit RMB fen if known (e.g. recharge order); 0 => convert from PointsMicros
	BalanceAfterMicros int64           `json:"balanceAfterMicros"` // total available micros after mutation
	Note               string          `json:"note"`
	OccurredAt         time.Time       `json:"occurredAt"`
}

// SpendObserver handles wallet spend/refund/topup notifications outside Engine.mu.
type SpendObserver func(ev SpendEvent)

// SetSpendObserver registers an observer callback invoked after SettleReservation,
// RefundReservation, and ConfirmPaymentCallback persist their state.
func (e *Engine) SetSpendObserver(fn SpendObserver) {
	e.mu.Lock()
	e.spendObserver = fn
	e.mu.Unlock()
}

// SettleReservationWithContext settles an active reservation while forwarding ctx (e.g. team operator identity)
// to any registered SpendObserver.
func (e *Engine) SettleReservationWithContext(ctx context.Context, reservationID string, actualMicros int64) (*BillingReservation, *UserMembershipState, error) {
	return e.settleReservation(ctx, reservationID, actualMicros)
}

// RefundReservationWithContext refunds an active reservation while forwarding ctx to any registered SpendObserver.
func (e *Engine) RefundReservationWithContext(ctx context.Context, reservationID, reason string) (*BillingReservation, *UserMembershipState, error) {
	return e.refundReservation(ctx, reservationID, reason)
}
