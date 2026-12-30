package yingce

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/billingpolicy"
	"huahua-toolbox/core-engine/internal/membership"
)

// HC-28 收尾 · 不扣用户没看到的价格。画布引擎把用户提交时看到的报价带到这里，在冻结之前比较：
//   - 带了上限：实际要扣的更多就拒绝，更便宜照常；
//   - 没带上限：涨价以后，本人确认之前拒绝（见 billingpolicy.Notice）。
// 拒绝时不冻结、不调用上游。

const (
	HeaderMaxCharge = "X-Huahua-Max-Charge"
	// HeaderPriceConfirm=explicit：客户端有确认按钮，必须等用户点确认，不能靠重试通过。
	HeaderPriceConfirm = "X-Huahua-Price-Confirm"

	CodePriceChanged = "huahua_price_changed"
)

// PriceSeen 是随生成请求带来的「用户看到的价格」。
type PriceSeen struct {
	Max      *int64
	Explicit bool
}

func PriceSeenFrom(h http.Header) PriceSeen {
	seen := PriceSeen{Explicit: strings.EqualFold(strings.TrimSpace(h.Get(HeaderPriceConfirm)), "explicit")}
	if v, err := strconv.ParseInt(strings.TrimSpace(h.Get(HeaderMaxCharge)), 10, 64); err == nil && v >= 0 {
		seen.Max = &v
	}
	return seen
}

// PriceChangedError 表示实际要扣的比用户看到的多，或用户还不知道已经开始收费。
type PriceChangedError struct{ Required int64 }

func (e *PriceChangedError) Error() string {
	return fmt.Sprintf("价格已更新，这次要用 %s 积分。没有开始生成，也没有扣费；请确认后再点一次生成", strconv.FormatFloat(float64(e.Required)/float64(membership.MicrocreditScale), 'f', -1, 64))
}

func (tm *TaskManager) SetPriceNotice(n *billingpolicy.Notice) {
	tm.mu.Lock()
	tm.notice = n
	tm.mu.Unlock()
}

func (tm *TaskManager) priceNotice() *billingpolicy.Notice {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.notice
}

func (tm *TaskManager) checkPriceSeen(userID string, payable int64, seen PriceSeen) error {
	if payable <= 0 {
		return nil
	}
	if seen.Max != nil {
		if payable > *seen.Max {
			return &PriceChangedError{Required: payable}
		}
		return nil
	}
	if n := tm.priceNotice(); n != nil && !n.Allow(userID, seen.Explicit) {
		return &PriceChangedError{Required: payable}
	}
	return nil
}

// A team discount or the payment source can change after quoting. A more
// expensive reservation must be released before starting any generation.
func (tm *TaskManager) verifyCanvasCharge(res *membership.BillingReservation, quote *PriceQuote) error {
	if quote == nil || res.ReservedMicros <= quote.PayableMicros {
		return nil
	}
	if _, _, err := tm.membership.RefundReservation(res.ID, "画布冻结超过报价，未发起生成"); err != nil {
		return errors.New("积分冻结状态异常，生成已停止，请联系站长核对账本")
	}
	return &PriceChangedError{Required: res.ReservedMicros}
}

// writePriceChanged 处理价格变化的拒绝；不是这类错误时返回 false。
func writePriceChanged(w http.ResponseWriter, err error) bool {
	var changed *PriceChangedError
	if !errors.As(err, &changed) {
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
		"message": changed.Error(), "type": "huahua_official_gateway_error", "code": CodePriceChanged, "requiredMicros": changed.Required,
	}})
	return true
}

// handlePriceState：GET /huahua/price-state。画布定时读它，version 变了就刷新报价。
func (g *OfficialGateway) handlePriceState(w http.ResponseWriter, userID string) {
	writeGatewayJSON(w, g.priceState(userID))
}

func (g *OfficialGateway) priceState(userID string) map[string]any {
	enabled := !g.membership.FirstMonthFreeNoPoints()
	epoch, acked := int64(0), true
	var version string
	if g.tasks != nil {
		if n := g.tasks.priceNotice(); n != nil {
			epoch, acked = n.Status(userID)
		}
		if ps := g.tasks.PricingStore(); ps != nil {
			version = strconv.FormatInt(ps.GetConfig().UpdatedAt.UnixNano(), 36)
		}
	}
	return map[string]any{"billingEnabled": enabled, "epoch": epoch, "acked": acked || !enabled, "version": fmt.Sprintf("%t.%d.%s", enabled, epoch, version)}
}

// handlePriceAck：POST /huahua/price-ack {epoch}。只有用户在页面上点确认时才会调用。
func (g *OfficialGateway) handlePriceAck(w http.ResponseWriter, r *http.Request, userID string) {
	var in struct {
		Epoch *int64 `json:"epoch"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || in.Epoch == nil || userID == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_json", "确认参数无效")
		return
	}
	if n := g.tasks.priceNotice(); n != nil {
		if err := n.Ack(userID, *in.Epoch); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, billingpolicy.ErrNoticeStale) {
				status = http.StatusConflict
			}
			writeOpenAIError(w, status, "price_ack_failed", err.Error())
			return
		}
	}
	writeGatewayJSON(w, g.priceState(userID))
}

func writeGatewayJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(v)
}

// SetRaiseObserver 注册「画布价格上调」的通知。
func (ps *PricingStore) SetRaiseObserver(fn func()) {
	ps.mu.Lock()
	ps.onRaise = fn
	ps.mu.Unlock()
}

// notifyRaiseLocked 在保存新价格之后调用：有任何价格上调才通知；只降价、只改上下架或显示设置不打扰用户。
func (ps *PricingStore) notifyRaiseLocked(before PricingConfig) {
	if ps.onRaise != nil && (before.BillingMode != ps.config.BillingMode || pricesRaised(priceFields(before), priceFields(ps.config))) {
		ps.onRaise()
	}
}

func priceFields(c PricingConfig) any {
	rules := map[string]any{}
	for prefix, list := range map[string][]ModelPricingRule{"model:": c.ModelRules, "fallback:": c.CategoryFallbacks} {
		for _, r := range list {
			rules[prefix+string(r.Capability)+":"+strings.ToLower(r.ModelID)] = r
		}
	}
	raw, _ := json.Marshal(map[string]any{"flat": c.FlatRates, "kinds": c.EnabledNodeKinds, "rules": rules})
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

// pricesRaised：任一数字变大，或出现新的数字、开关变化，都按涨价处理（宁可多问一次）。
func pricesRaised(before, after any) bool {
	switch next := after.(type) {
	case map[string]any:
		prev, _ := before.(map[string]any)
		for k, v := range next {
			if k == "priceUnit" && prev[k] != v || pricesRaised(prev[k], v) {
				return true
			}
		}
		for k := range prev { // 删掉一条规则会退回默认价，可能更贵
			if _, kept := next[k]; !kept {
				return true
			}
		}
		return false
	case []any:
		prev, _ := before.([]any)
		if len(prev) != len(next) {
			return true
		}
		for i := range next {
			if pricesRaised(prev[i], next[i]) {
				return true
			}
		}
		return false
	case float64:
		prev, _ := before.(float64)
		return next > prev
	case bool:
		return before != nil && before != after
	default: // 名称、说明之类；计费模式在调用处单独比较
		return false
	}
}
