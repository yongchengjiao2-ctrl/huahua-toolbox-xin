package soundgw

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/cutgw"
)

// billing 是用到的 cutgw 计费方法，MembershipBilling 已全部实现。
type billing interface {
	cutgw.Billing
	ReserveOnce(user, team, scene, key string, micros int64) (id string, reserved int64, err error)
}

// 冻结单在本地的状态。settling 表示金额已定、正在写会员账本，重试必须用同一个数。
const (
	held     = "held"
	settling = "settling"
	settled  = "settled"
	refunded = "refunded"
)

// freePrefix 标记没有动用积分的单：会员系统会把 0 元当成「没指定价格」按默认价扣，所以不能传给它。
const freePrefix = "free_"

type ledger struct {
	mu sync.Mutex
	db *sql.DB
	b  billing
}

type entry struct {
	reservation, state string
	reserved, charged  int64
}

func (l *ledger) find(column, value string) (e entry, err error) {
	err = l.db.QueryRow("SELECT reservation,state,reserved,charged FROM ledger WHERE "+column+"=?", value).Scan(&e.reservation, &e.state, &e.reserved, &e.charged)
	return e, err
}

func (l *ledger) insert(o Order, id string, reserved int64, state string) error {
	now := timeNow().UnixMilli()
	_, err := l.db.Exec("INSERT INTO ledger(order_id,reservation,user_id,team_id,feature,label,reserved,charged,state,created_ms,updated_ms) VALUES(?,?,?,?,?,?,?,0,?,?,?)", o.ID, id, o.UserID, o.TeamID, feature(o.Action), label(o.Action, o.DurationUs), reserved, state, now, now)
	return err
}

func (l *ledger) move(id, state string, charged int64) error {
	_, err := l.db.Exec("UPDATE ledger SET state=?,charged=?,updated_ms=? WHERE reservation=?", state, charged, timeNow().UnixMilli(), id)
	return err
}

func (l *ledger) Reserve(ctx context.Context, o Order) (string, int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	e, err := l.find("order_id", o.ID)
	if err == nil {
		if e.state == refunded {
			return "", 0, ErrRequote
		}
		return e.reservation, e.reserved, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", 0, err
	}
	// 只冻结用户确认过的报价，而且一分不差。
	var user, team string
	var total, payable int64
	err = l.db.QueryRow("SELECT user_id,team_id,total,payable FROM quotes WHERE order_id=?", o.ID).Scan(&user, &team, &total, &payable)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (user != o.UserID || team != o.TeamID || total != o.TotalMicros) {
		return "", 0, ErrRequote
	}
	if err != nil {
		return "", 0, err
	}
	if total == 0 {
		id := freePrefix + o.ID
		return id, 0, l.insert(o, id, 0, held)
	}
	// 键带 cutgw_sfx_ 前缀时，cutgw 会核对付款账户：被拒绝返回空 id，账户变了返回已冻结的 id。
	id, reserved, err := l.b.ReserveOnce(o.UserID, o.TeamID, label(o.Action, o.DurationUs), "cutgw_sfx_"+o.ID, total)
	if err != nil && id == "" {
		return "", 0, ErrInsufficient
	}
	if err != nil || reserved != payable {
		if err = l.b.Refund(id, "价格变了，请重新确认"); err != nil {
			return "", 0, err
		}
		if err = l.insert(o, id, reserved, refunded); err != nil {
			return "", 0, err
		}
		return "", 0, ErrRequote
	}
	// 写库失败时重试会拿到同一笔冻结，不会多冻。
	return id, reserved, l.insert(o, id, reserved, held)
}

// due 按已交付明细占总价的比例算实扣，向上取整，不超过冻结数。
// 拆分单只有一行 split（单价 × 条数），所以还接受交付的类别，按条数算：拆 3 条有 1 条全静音就收 2/3。
func due(o Order, reserved int64, delivered []string) (int64, error) {
	want := map[string]bool{}
	for _, id := range delivered {
		want[id] = true
	}
	var got, total int64
	for _, line := range o.Lines {
		total += line.Micros
		if want[line.ID] {
			got += line.Micros
			delete(want, line.ID)
		}
	}
	wrong := errors.New("结算明细和订单不符")
	if total != o.TotalMicros {
		return 0, wrong
	}
	of := total
	if o.Action == Split && len(want) > 0 {
		for _, k := range o.Kinds {
			delete(want, string(k))
		}
		if got > 0 {
			return 0, wrong // split 和类别不能混用
		}
		got, of = int64(len(uniq(delivered))), int64(len(o.Kinds))
	}
	if len(want) > 0 {
		return 0, wrong
	}
	if total == 0 || reserved == 0 {
		return 0, nil
	}
	return min(reserved, ceilRatio(reserved, got, of)), nil
}

func uniq(list []string) []string {
	list = slices.Clone(list)
	slices.Sort(list)
	return slices.Compact(list)
}

func (l *ledger) Settle(_ context.Context, o Order, id string, _ int64, delivered []string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, err := l.find("order_id", o.ID)
	if err != nil {
		return 0, err
	}
	if e.reservation != id {
		return 0, errors.New("冻结单和订单不符")
	}
	switch e.state {
	case settled:
		return e.charged, nil
	case refunded:
		return 0, errors.New("这笔冻结已经退回，不能再扣")
	case held:
		// 金额以冻结时落库的数为准，不用调用方传来的。
		if e.charged, err = due(o, e.reserved, delivered); err != nil {
			return 0, err
		}
		if err = l.move(id, settling, e.charged); err != nil {
			return 0, err
		}
	}
	if !strings.HasPrefix(id, freePrefix) {
		if err = l.b.Settle(id, e.charged); err != nil {
			return 0, err
		}
	}
	return e.charged, l.move(id, settled, e.charged)
}

func (l *ledger) Refund(_ context.Context, id, _ string) error {
	if id == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e, err := l.find("reservation", id)
	if err != nil {
		return err
	}
	switch e.state {
	case refunded:
		return nil
	case settling, settled:
		return errors.New("这笔已经结算，不能再退")
	}
	if !strings.HasPrefix(id, freePrefix) {
		// 这句会进用户的积分账本，所以不用调用方给的原因，免得带出内部信息。
		if err = l.b.Refund(id, "没有生成可用的声音"); err != nil {
			return err
		}
	}
	return l.move(id, refunded, 0)
}

// Receipts 给剪辑的积分明细用，一单一行，只有积分。
func (s *Service) Receipts(uid string) []json.RawMessage {
	if s == nil || uid == "" {
		return nil
	}
	rows, err := s.store.db.Query("SELECT order_id,team_id,feature,label,reserved,charged,state,updated_ms FROM ledger WHERE user_id=? ORDER BY updated_ms DESC LIMIT 500", uid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var id, team, feature, name, state string
		var reserved, charged, at int64
		if rows.Scan(&id, &team, &feature, &name, &reserved, &charged, &state, &at) != nil {
			return out
		}
		payer, bill, status := "personal", "pending", "进行中"
		if team != "" {
			payer = "team"
		}
		switch {
		case state == settled && charged > 0:
			bill, status = "charged", "已结算"
		case state == settled:
			bill, status = "uncharged", "未扣费"
		case state == refunded:
			bill, status = "refunded", "已退款"
		}
		raw, _ := json.Marshal(map[string]any{
			"userId": uid, "time": time.UnixMilli(at).UTC(), "receiptId": "sound:" + id, "product": "cut", "capability": feature, "skillName": name, "payer": payer,
			"micros": charged, "reservedMicros": reserved, "billingStatus": bill, "status": status, "success": state == settled, "attempted": true, "simulated": false,
		})
		out = append(out, raw)
	}
	return out
}

// Features 按冻结单号给出功能标识，后台积分账本用它说明这笔钱花在哪。
func (s *Service) Features() map[string]string {
	out := map[string]string{}
	if s == nil {
		return out
	}
	rows, err := s.store.db.Query("SELECT reservation,feature FROM ledger")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil {
			out[id] = name
		}
	}
	return out
}
