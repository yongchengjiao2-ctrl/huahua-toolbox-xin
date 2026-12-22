package membership

import (
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
)

type ReviewRequest struct {
	Action      string    `json:"action"` // confirm | reject | direct
	OrderID     string    `json:"orderId"`
	UserID      string    `json:"userId"`
	ProductID   string    `json:"productId"`
	Channel     string    `json:"channel"`
	TradeNo     string    `json:"tradeNo"`
	ReceivedFen int64     `json:"receivedFen"`
	ReceivedAt  time.Time `json:"receivedAt"`
	Reason      string    `json:"reason"`
}

// Kept outside the customer-facing order. Operator identity comes from the authenticated session.
type ManualReview struct {
	ReviewRequest
	ActorID    string    `json:"actorId"`
	ReviewedAt time.Time `json:"reviewedAt"`
}

func receiptChannel(o *RechargeOrder) string {
	if o.Provider == ManualProvider && o.ReceiptChannel != "" {
		return o.ReceiptChannel
	}
	return o.Provider
}

// Both paths hold Engine.mu through the snapshot rename. A trade stays consumed
// even if the original order is later refunded.
func (e *Engine) tradeOwnerLocked(channel, number string) *RechargeOrder {
	for _, o := range e.data.Orders {
		if receiptChannel(o) == channel && strings.TrimSpace(o.ProviderTradeNo) == number && (credited(o) || o.CreditedAt != nil) {
			return o
		}
	}
	return nil
}

type ReviewItem struct {
	Order  *RechargeOrder `json:"order"`
	Review *ManualReview  `json:"review,omitempty"`
	Replay bool           `json:"replay,omitempty"`
}

func (e *Engine) PendingReviewCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, o := range e.data.Orders {
		if o.Provider == ManualProvider && o.Status == "pending_review" {
			n++
		}
	}
	return n
}

func (e *Engine) ReviewQueue() []ReviewItem {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows := []ReviewItem{}
	for _, o := range e.data.Orders {
		if o.Provider != ManualProvider {
			continue
		}
		if o.Status == "pending_review" {
			rows = append(rows, ReviewItem{Order: o})
		} else if review, ok := e.data.ManualReviews[o.ID]; ok {
			rows = append(rows, ReviewItem{Order: o, Review: &review})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Review == nil && b.Review == nil {
			return a.Order.CreatedAt.Before(b.Order.CreatedAt)
		}
		if a.Review == nil || b.Review == nil {
			return a.Review == nil
		}
		return a.Review.ReviewedAt.After(b.Review.ReviewedAt)
	})
	// Keep every actionable order, plus only the most recent 20 decisions.
	firstDone := sort.Search(len(rows), func(i int) bool { return rows[i].Review != nil })
	rows = rows[:min(len(rows), firstDone+20)]
	for i := range rows {
		rows[i].Order = cloneOrder(rows[i].Order)
	}
	return rows
}

func (e *Engine) ReviewManual(actor string, in ReviewRequest) (ReviewItem, error) {
	var notify func()
	defer func() {
		if notify != nil {
			notify()
		}
	}()
	e.mu.Lock()
	defer e.mu.Unlock()
	var empty ReviewItem
	now := e.now()
	if strings.TrimSpace(actor) == "" {
		return empty, errors.New("缺少经办人")
	}
	in.TradeNo = strings.TrimSpace(in.TradeNo)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Action == "reject" {
		if in.Reason == "" || len([]rune(in.Reason)) > 200 {
			return empty, errors.New("请填写 1 至 200 字的驳回原因")
		}
		in.Channel, in.TradeNo, in.ReceivedFen, in.ReceivedAt = "", "", 0, time.Time{}
	} else {
		if in.Action != "confirm" && in.Action != "direct" {
			return empty, errors.New("未知核实操作")
		}
		switch in.Channel {
		case "wechat_native", "alipay", "bank_transfer":
		default:
			return empty, errors.New("请选择实际收款渠道")
		}
		if in.TradeNo == "" || len(in.TradeNo) > 128 || strings.IndexFunc(in.TradeNo, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
			return empty, errors.New("请输入有效外部流水号")
		}
		if in.ReceivedAt.IsZero() || in.ReceivedAt.After(now) || in.ReceivedFen <= 0 {
			return empty, errors.New("实收金额或到账时间无效")
		}
		in.ReceivedAt = in.ReceivedAt.UTC()
		if len([]rune(in.Reason)) > 200 || strings.IndexFunc(in.Reason, unicode.IsControl) >= 0 {
			return empty, errors.New("充值备注限 200 字且不能包含控制字符")
		}
	}
	var o *RechargeOrder
	if in.Action == "direct" {
		if in.OrderID != "" || in.UserID == "" || in.ProductID == "" {
			return empty, errors.New("代充需选择账户和套餐")
		}
		o = e.tradeOwnerLocked(in.Channel, in.TradeNo)
		if o == nil {
			cfg := e.data.CatalogSettings
			p, ok := e.products[in.ProductID]
			if cfg == nil || !cfg.ManualEnabled || !ok || !p.Enabled {
				return empty, errors.New("人工收款或套餐未启用")
			}
			var err error
			o, err = e.buildOrderLocked(in.UserID, e.effectiveProductLocked(p), ManualProvider, "admin", "", "", "", cfg.AdminContact)
			if err != nil {
				return empty, err
			}
		}
		in.OrderID = o.ID
	} else {
		o = e.data.Orders[in.OrderID]
		if o == nil || o.Provider != ManualProvider {
			return empty, ErrManualOrderMissing
		}
		in.UserID, in.ProductID = o.UserID, o.ProductID
	}
	if previous, ok := e.data.ManualReviews[o.ID]; ok {
		if previous.ReviewRequest == in {
			return ReviewItem{Order: cloneOrder(o), Review: &previous, Replay: true}, nil
		}
		return empty, errors.New("该订单或外部流水已处理，请刷新")
	}
	if o.Provider != ManualProvider || (in.Action == "direct" && e.data.Orders[o.ID] != nil) {
		return empty, errors.New("此渠道流水号已入账")
	}
	if in.Action != "direct" && (o.Status != "pending_review" || o.ReportedAt == nil) {
		return empty, errors.New("只能处理用户已申报的待核实订单")
	}
	if in.Action != "reject" && in.ReceivedFen != o.AmountFen {
		return empty, errors.New("实收金额与订单实付不一致")
	}
	review := ManualReview{ReviewRequest: in, ActorID: actor, ReviewedAt: now}
	if e.data.ManualReviews == nil {
		e.data.ManualReviews = map[string]ManualReview{}
	}
	e.data.ManualReviews[o.ID] = review
	next := cloneOrder(o)
	var err error
	if in.Action == "reject" {
		next.Status = "rejected"
		next.RejectionReason = in.Reason
		e.data.Orders[o.ID] = next
		err = e.saveLocked()
		if err != nil {
			e.data.Orders[o.ID] = o
		}
	} else {
		next.ReceiptChannel = in.Channel
		next, _, err = e.creditLocked(next, in.TradeNo, &notify)
	}
	if err != nil {
		delete(e.data.ManualReviews, o.ID)
		return empty, err
	}
	return ReviewItem{Order: cloneOrder(next), Review: &review}, nil
}
