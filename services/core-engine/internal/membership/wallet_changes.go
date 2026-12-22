package membership

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
)

// WalletChange uses signed microcredits for adjustments. Refund requests always
// specify a positive amount and a source ledger row. No payment gateway is called.
type WalletChange struct {
	RequestID string `json:"requestId"`
	UserID    string `json:"userId"`
	Kind      string `json:"kind"`
	Micros    int64  `json:"micros"`
	BonusFen  int64  `json:"bonusFen,omitempty"`
	SourceID  string `json:"sourceLedgerId,omitempty"`
	RefundFen int64  `json:"refundFen,omitempty"`
	RefundNo  string `json:"refundNo,omitempty"`
	Note      string `json:"note"`
}

type WalletRecord struct {
	WalletChange
	ActorID   string        `json:"actorId"`
	LedgerID  string        `json:"ledgerId"`
	OrderID   string        `json:"orderId,omitempty"`
	Before    LedgerBalance `json:"before"`
	After     LedgerBalance `json:"after"`
	CreatedAt time.Time     `json:"createdAt"`
}

type RefundSource struct {
	LedgerID      string `json:"ledgerId"`
	OrderID       string `json:"orderId,omitempty"`
	Label         string `json:"label"`
	CashFen       int64  `json:"cashFen"`
	ReturnMicros  int64  `json:"returnMicros"`
	ReclaimMicros int64  `json:"reclaimMicros"`
	lotID         string
}

func (e *Engine) RefundSources(uid string) []RefundSource {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.refundSourcesLocked(uid)
}

func (e *Engine) refundSourcesLocked(uid string) []RefundSource {
	// Older lots lack SourceOrderID. Only link an unambiguous match from the
	// same account with the exact credit timestamp, SKU name and original grant.
	type key struct {
		at    time.Time
		name  string
		grant int64
	}
	legacy := map[key]*CreditLot{}
	lots := map[string]*CreditLot{}
	now := e.now()
	if u := e.data.Users[uid]; u != nil {
		for _, lot := range u.Lots {
			if lot.SourceOrderID != "" {
				lots[lot.SourceOrderID] = lot
				continue
			}
			if lot.SourceLicenseCode != "" {
				continue
			}
			k := key{lot.CreatedAt.UTC(), lot.SourceNote, lot.InitialMicros}
			if _, seen := legacy[k]; seen {
				legacy[k] = nil
			} else {
				legacy[k] = lot
			}
		}
	}
	used := map[string]RefundSource{}
	receipts := map[string]int{}
	settlements := map[string]int{}
	trades := map[[2]string]int{}
	for _, o := range e.data.Orders {
		if credited(o) {
			trades[[2]string{receiptChannel(o), strings.TrimSpace(o.ProviderTradeNo)}]++
		}
	}
	for _, l := range e.data.Ledgers {
		if l.UserID != uid {
			continue
		}
		if paymentRow(l) {
			receipts[l.OrderID]++
		}
		if l.Type == "settle" {
			settlements[l.ReferenceID]++
		}
		if l.ReversalRef == "" {
			continue
		}
		v := used[l.ReversalRef]
		switch l.Type {
		case "cash_refund":
			v.CashFen += l.RefundFen
		case "points_refund":
			v.ReturnMicros += l.DeltaMicros
		case "order_reversal":
			v.ReclaimMicros -= l.DeltaMicros
		}
		used[l.ReversalRef] = v
	}
	out := []RefundSource{}
	for i := len(e.data.Ledgers) - 1; i >= 0; i-- {
		l := e.data.Ledgers[i]
		if l.UserID != uid || l.AccountScope == AccountScopeTeam {
			continue
		}
		v := used[l.ID]
		source := RefundSource{LedgerID: l.ID}
		switch {
		case l.Type == "settle":
			r := e.data.Reservations[l.ReferenceID]
			if r == nil || r.UserID != uid || r.Status != ReservationSettled || r.AccountScope == AccountScopeTeam || settlements[l.ReferenceID] != 1 {
				continue
			}
			source.Label = r.Scene + " · " + r.ID
			source.ReturnMicros = r.SettledMicros - v.ReturnMicros
		case paymentRow(l):
			o := e.data.Orders[l.OrderID]
			if o == nil || o.UserID != uid || o.TargetTeamID != "" || !credited(o) || receipts[o.ID] != 1 || o.MerchantOrderNo != l.ReferenceID || l.ReceivedFen != receiptFen(o) || l.DeltaMicros != o.GrantMicros {
				continue
			}
			source.OrderID = o.ID
			source.Label = o.ProductName + " · " + o.MerchantOrderNo
			trade := strings.TrimSpace(o.ProviderTradeNo)
			if trade != "" && trades[[2]string{receiptChannel(o), trade}] == 1 {
				source.CashFen = l.ReceivedFen - v.CashFen
			}
			lot := lots[o.ID]
			if lot == nil && o.CreditedAt != nil {
				lot = legacy[key{o.CreditedAt.UTC(), o.ProductName, o.GrantMicros}]
			}
			if lot != nil && lot.ID != "" && (lot.ExpiresAt == nil || lot.ExpiresAt.After(now)) {
				source.lotID = lot.ID
				source.ReclaimMicros = min(o.GrantMicros-v.ReclaimMicros, lot.RemainingMicros)
			}
		default:
			continue
		}
		if source.ReturnMicros > 0 || source.CashFen > 0 || source.ReclaimMicros > 0 {
			out = append(out, source)
		}
	}
	return out
}

func validOperationID(s string) bool {
	return s != "" && len(s) <= 128 && strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func (e *Engine) ChangeWallet(actor string, in WalletChange) (WalletRecord, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.changeWalletLocked(actor, in)
}

func (e *Engine) changeWalletLocked(actor string, in WalletChange) (WalletRecord, bool, error) {
	var empty WalletRecord
	in.Note = strings.TrimSpace(in.Note)
	in.RefundNo = strings.TrimSpace(in.RefundNo)
	if !validOperationID(in.RequestID) || in.UserID == "" || actor == "" || in.Note == "" || len([]rune(in.Note)) > 240 {
		return empty, false, errors.New("请提供操作编号、用户及 1 至 240 字原因")
	}
	if prior, ok := e.data.WalletRecords[in.RequestID]; ok {
		if prior.WalletChange != in {
			return empty, false, errors.New("操作编号已用于其他变动")
		}
		return prior, true, nil
	}
	// A second submission of the same manual receipt cannot consume another partial refund.
	if in.Kind == "cash_refund" && in.RefundNo != "" {
		for _, prior := range e.data.WalletRecords {
			if prior.RefundNo != in.RefundNo {
				continue
			}
			if prior.UserID == in.UserID && prior.SourceID == in.SourceID && prior.RefundFen == in.RefundFen && in.Micros == 0 && in.BonusFen == 0 {
				return prior, true, nil
			}
			return empty, false, errors.New("退款凭证号已登记")
		}
	}
	if in.Micros > 100000000*MicrocreditScale || in.Micros < -100000000*MicrocreditScale || in.BonusFen < 0 || in.BonusFen > 100000000 || (in.Kind != "admin_grant" && in.BonusFen != 0) {
		return empty, false, errors.New("积分或赠金超出范围")
	}
	if in.Kind != "cash_refund" && (in.RefundFen != 0 || in.RefundNo != "") {
		return empty, false, errors.New("仅现金退款可填写退款金额和凭证号")
	}
	delta := in.Micros
	var orderID string
	var source RefundSource
	if in.SourceID != "" {
		for _, s := range e.refundSourcesLocked(in.UserID) {
			if s.LedgerID == in.SourceID {
				source = s
				break
			}
		}
		if source.LedgerID == "" {
			return empty, false, errors.New("找不到可冲正的原流水")
		}
		orderID = source.OrderID
	}
	var gift bool
	switch in.Kind {
	case "promotion", "membership_gift", "support_compensation", "admin_grant":
		if in.SourceID != "" || delta < 0 || delta == 0 && in.BonusFen == 0 {
			return empty, false, errors.New("赠送或补偿须为正数")
		}
		gift = true
	case "adjustment":
		if delta == 0 || in.SourceID != "" {
			return empty, false, errors.New("调整积分不能为零")
		}
	case "points_refund":
		if delta <= 0 || delta > source.ReturnMicros {
			return empty, false, errors.New("退分超过原结算尚可退回的积分")
		}
	case "order_reversal":
		if delta <= 0 || delta > source.ReclaimMicros {
			return empty, false, errors.New("冲正超过原充值可扣回积分")
		}
		delta = -delta
	case "cash_refund":
		if delta != 0 || in.RefundFen <= 0 || in.RefundFen > source.CashFen || !validOperationID(in.RefundNo) {
			return empty, false, errors.New("请核对原实收、剩余可退金额和人工退款凭证号")
		}
	default:
		return empty, false, errors.New("未知账户变动类型")
	}
	now := e.now()
	old := e.data.Users[in.UserID]
	u := &UserMembershipState{UserID: in.UserID, DisplayName: in.UserID, CurrentTier: TierFree}
	if old != nil {
		u = cloneUser(old)
	}
	before := balanceOf(u)
	if delta > 0 && u.TotalAvailableMicros() > math.MaxInt64-delta || u.GiftBalanceFen > math.MaxInt64-in.BonusFen {
		return empty, false, errors.New("余额超限")
	}
	if delta > 0 {
		u.Lots = append(u.Lots, &CreditLot{ID: newID("lot"), Bucket: BucketTopup, InitialMicros: delta, RemainingMicros: delta, SourceNote: in.Kind, CreatedAt: now})
	} else if delta < 0 {
		need := -delta
		for _, lot := range u.Lots {
			if lot.RemainingMicros <= 0 || lot.ExpiresAt != nil && !lot.ExpiresAt.After(now) || orderID != "" && lot.ID != source.lotID {
				continue
			}
			take := min(need, lot.RemainingMicros)
			if orderID != "" {
				lot.SourceOrderID = orderID
			}
			lot.RemainingMicros -= take
			need -= take
			if need == 0 {
				break
			}
		}
		if need != 0 {
			return empty, false, errors.New("可用积分不足或原订单没有可追溯的剩余积分，不能扣减冻结余额")
		}
	}
	if delta != 0 {
		e.recomputeBalancesLocked(u)
	}
	if u.TotalAvailableMicros() != before.Subscription+before.Topup+delta {
		return empty, false, errors.New("账户与积分批次不一致，请先对账")
	}
	u.GiftBalanceFen += in.BonusFen
	u.Version++
	u.UpdatedAt = now
	n := len(e.data.Ledgers)
	e.appendLedgerFullLocked(u, in.Kind, delta, in.BonusFen, "system", in.Kind, in.SourceID, in.Note)
	l := &e.data.Ledgers[n]
	if gift {
		l.GiftMicros = delta
	}
	if in.SourceID != "" {
		l.ReversalRef = in.SourceID
		l.ReversalMicros = delta
		l.OrderID = orderID
	}
	l.RefundFen = in.RefundFen
	if in.RefundFen > 0 {
		l.Note = fmt.Sprintf("人工现金退款 ¥%d.%02d · %s", in.RefundFen/100, in.RefundFen%100, in.Note)
	}
	record := WalletRecord{WalletChange: in, ActorID: actor, LedgerID: l.ID, OrderID: orderID, Before: before, After: balanceOf(u), CreatedAt: now}
	if e.data.WalletRecords == nil {
		e.data.WalletRecords = map[string]WalletRecord{}
	}
	e.data.WalletRecords[in.RequestID] = record
	e.data.Users[in.UserID] = u
	if err := e.saveLocked(); err != nil {
		delete(e.data.WalletRecords, in.RequestID)
		if old == nil {
			delete(e.data.Users, in.UserID)
		} else {
			e.data.Users[in.UserID] = old
		}
		e.data.Ledgers = e.data.Ledgers[:n]
		return empty, false, err
	}
	return record, false, nil
}
