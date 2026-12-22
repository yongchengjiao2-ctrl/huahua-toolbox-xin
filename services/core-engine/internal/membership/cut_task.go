package membership

import (
	"errors"
	"time"
)

var (
	ErrCutConflict = errors.New("报价或幂等号已绑定其他请求")
	ErrCutBalance  = errors.New("个人钱包可用积分不足")
	ErrCutPayer    = errors.New("当前账户使用小组钱包，请先选择个人钱包")
)

// CutTaskBinding is persisted in the same snapshot as its reservation.
// PriceJSON contains the server's step calculations, never returned to the UI.
type CutTaskBinding struct {
	RuntimeMode   string        `json:"runtimeMode,omitempty"`
	RuntimeRev    int64         `json:"runtimeRev,omitempty"`
	Settlement    CutSettlement `json:"settlement,omitzero"`
	TaskID        string        `json:"taskId"`
	ReservationID string        `json:"reservationId"`
	UserID        string        `json:"userId"`
	QuoteID       string        `json:"quoteId"`
	RequestID     string        `json:"requestId"`
	RequestDigest string        `json:"requestDigest"`
	ConfigHash    string        `json:"configHash"`
	ProjectID     string        `json:"projectId"`
	ProjectRev    int64         `json:"projectRev"`
	FeatureID     string        `json:"featureId"`
	PlanID        string        `json:"planId"`
	PriceJSON     string        `json:"priceSnapshot"`
	Final         int64         `json:"finalMicros"`
	ConfirmedAt   time.Time     `json:"confirmedAt"`
}

func (e *Engine) CutTask(uid, id string) (CutTaskBinding, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, ok := e.data.CutTasks[id]
	if !ok || v.UserID != uid {
		return CutTaskBinding{}, false
	}
	return v, true
}

// ConfirmCut runs check with the locked wallet's current membership. The callback
// must not call back into the wallet. Retries survive quote expiry and restart.
func (e *Engine) ConfirmCut(uid, key, quote, digest string, amount int64, check func(PricingAccount, time.Time) (CutTaskBinding, error)) (CutTaskBinding, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var zero CutTaskBinding
	if uid == "" || key == "" || quote == "" || digest == "" || amount < 0 {
		return zero, ErrCutConflict
	}
	for _, v := range e.data.CutTasks {
		if v.UserID != uid || (v.RequestID != key && v.QuoteID != quote) {
			continue
		}
		if v.RequestID != key || v.QuoteID != quote || v.RequestDigest != digest || v.Final != amount {
			return zero, ErrCutConflict
		}
		return v, nil
	}
	now := e.now()
	task, err := check(e.pricingAccountLocked(uid, now), now)
	if err != nil {
		return zero, err
	}
	if task.RuntimeMode == "test" && amount != 0 || task.Final != amount || task.RequestDigest != digest || task.ConfigHash == "" || task.PriceJSON == "" {
		return zero, ErrCutConflict
	}
	old := e.data.Users[uid]
	u := &UserMembershipState{UserID: uid, DisplayName: uid, CurrentTier: TierFree}
	if old != nil {
		u = cloneUser(old)
	}
	if amount > 0 && (u.BillingPreference == BillingPrefTeamOnly || (u.ActiveTeamID != "" && u.BillingPreference != BillingPrefPersonalOnly)) {
		return zero, ErrCutPayer
	}
	before := u.TotalAvailableMicros()
	for _, lot := range u.Lots {
		if lot.ExpiresAt != nil && !lot.ExpiresAt.After(now) {
			lot.RemainingMicros = 0
		}
	}
	e.recomputeBalancesLocked(u)
	available := u.TotalAvailableMicros()
	if available < amount {
		return zero, ErrCutBalance
	}
	alloc, remaining := allocatePersonal(u, amount)
	if remaining != 0 {
		return zero, ErrCutBalance
	}
	n := len(e.data.Ledgers)
	if available < before {
		e.appendLedgerLocked(u, "expire", available-before, "expiration", "", "积分批次到期")
	}
	e.recomputeBalancesLocked(u)
	u.ReservedMicros += amount
	u.Version++
	u.UpdatedAt = now
	task.TaskID, task.ReservationID = newID("cut"), newID("res")
	task.UserID, task.QuoteID, task.RequestID, task.ConfirmedAt = uid, quote, key, now
	if e.data.CutTasks == nil {
		e.data.CutTasks = map[string]CutTaskBinding{}
	}
	e.data.CutTasks[task.TaskID] = task
	e.data.Users[uid] = u
	res := &BillingReservation{
		AppID: "cut", ID: task.ReservationID, UserID: uid, AccountScope: AccountScopePersonal,
		IdempotencyKey: "cut_task_" + key, Scene: task.FeatureID,
		BaseMicros: amount, DiscountBps: 10000, ReservedMicros: amount,
		Allocations: alloc, Status: ReservationActive, CreatedAt: now, UpdatedAt: now,
	}
	e.data.Reservations[res.ID] = res
	e.appendLedgerLocked(u, "reserve", -amount, res.Scene, res.ID, "剪辑任务确认冻结 "+task.TaskID)
	if err = e.saveLocked(); err != nil {
		delete(e.data.CutTasks, task.TaskID)
		delete(e.data.Reservations, res.ID)
		if old == nil {
			delete(e.data.Users, uid)
		} else {
			e.data.Users[uid] = old
		}
		e.data.Ledgers = e.data.Ledgers[:n]
		return zero, err
	}
	return task, nil
}

// ExecutableCut verifies that the task is still backed by its original hold.
func (e *Engine) ExecutableCut(uid, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.data.CutTasks[id]
	r := e.data.Reservations[t.ReservationID]
	return ok && t.UserID == uid && r != nil && r.UserID == uid && r.AppID == "cut" && r.Status == ReservationActive && r.ReservedMicros == t.Final && r.IdempotencyKey == "cut_task_"+t.RequestID
}
