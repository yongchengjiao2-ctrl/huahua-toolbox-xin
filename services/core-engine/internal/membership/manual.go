package membership

import (
	"errors"
	"strings"
)

const ManualProvider = "manual"

var ErrManualOrderMissing = errors.New("未找到本账户的人工充值订单")

func (e *Engine) CreateManualOrder(uid, product, channel, requestID string) (*RechargeOrder, error) {
	return e.createOrder(uid, product, ManualProvider, channel, "", strings.TrimSpace(requestID))
}

// ApplyManualAction never credits a wallet. Ownership, idempotency and the
// transition are checked together under the same lock as payment callbacks.
func (e *Engine) ApplyManualAction(uid, id, action string) (*RechargeOrder, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	o := e.data.Orders[id]
	if uid == "" || o == nil || o.Provider != ManualProvider || o.UserID != uid {
		return nil, ErrManualOrderMissing
	}
	next := *o
	now := e.now()
	switch action {
	case "report":
		if o.ReportedAt != nil {
			return cloneOrder(o), nil
		}
		next.Status = "pending_review"
		next.ReportedAt = &now
	case "cancel":
		if o.CancelledAt != nil {
			return cloneOrder(o), nil
		}
		next.Status = "cancelled"
		next.CancelledAt = &now
	default:
		return nil, errors.New("请选择申报付款或取消订单")
	}
	if o.Status != "pending" {
		return nil, errors.New("仅待付款订单可申报或取消，请刷新订单")
	}
	e.data.Orders[id] = &next
	if err := e.saveLocked(); err != nil {
		e.data.Orders[id] = o
		return nil, err
	}
	return cloneOrder(&next), nil
}
