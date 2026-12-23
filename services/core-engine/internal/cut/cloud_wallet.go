package cut

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// 积分页（AE-02）：把云端已有的 membership/state?history=1 收窄成界面需要的几项。
// 只读：不下单、不冻结、不结算；余额、冻结和订单以云端返回为准。

type walletOrder struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Provider  string    `json:"provider"`
	Status    string    `json:"status"`
	Points    float64   `json:"points"`
	AmountFen int64     `json:"amountFen"`
	CreatedAt time.Time `json:"createdAt"`
}

// walletChange 是剪辑任务和充值订单之外的一笔积分变动。后台填的备注可能是内部内容，不往外带。
type walletChange struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Micros    int64     `json:"micros"` // 带正负号
	CreatedAt time.Time `json:"createdAt"`
}

type cloudWallet struct {
	BalanceMicros  int64          `json:"balanceMicros"`
	ReservedMicros int64          `json:"reservedMicros"`
	Used30dMicros  int64          `json:"used30dMicros"`
	Orders         []walletOrder  `json:"orders"`
	Changes        []walletChange `json:"changes"`
}

type walletEntry struct {
	ID        string    `json:"id"`
	Scene     string    `json:"scene"`
	Type      string    `json:"type"`
	UserID    string    `json:"userId"`
	Delta     int64     `json:"deltaMicros"`
	Reserved  int64     `json:"deltaReservedMicros"`
	CreatedAt time.Time `json:"createdAt"`
}

// spent is what an entry cost the personal wallet. A settlement releases the
// hold and returns the surplus; the difference is the charge. Later refunds by
// the site reduce usage. Team payments never touch the personal wallet.
func (l walletEntry) spent() int64 {
	switch l.Type {
	case "settle":
		return max(0, -l.Reserved-l.Delta)
	case "points_refund":
		return -max(0, l.Delta)
	}
	return 0
}

// change 挑出要单独列一行的变动。冻结、结算、失败退回已经在任务明细里，买的积分和会员在订单里。
func (l walletEntry) change() (walletChange, bool) {
	switch {
	case l.Delta == 0, l.Type == "reserve", l.Type == "settle", l.Type == "refund", l.Type == "topup", l.Scene == "membership_purchase":
		return walletChange{}, false
	}
	kind := l.Type
	if kind == "grant_sub" {
		kind = "welcome"
	}
	return walletChange{ID: l.ID, Kind: kind, Micros: l.Delta, CreatedAt: l.CreatedAt}, true
}

func (h *AIHub) CloudWallet(ctx context.Context) (*cloudWallet, error) {
	h.mu.Lock()
	user := h.cloudUser
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var state struct {
		User *struct {
			UserID   string `json:"userId"`
			Sub      int64  `json:"subAvailableMicros"`
			Topup    int64  `json:"topupAvailableMicros"`
			Reserved int64  `json:"reservedMicros"`
		} `json:"user"`
		Ledgers []walletEntry `json:"ledgers"`
		Orders  []struct {
			ID          string    `json:"id"`
			UserID      string    `json:"userId"`
			ProductName string    `json:"productName"`
			Provider    string    `json:"provider"`
			Status      string    `json:"status"`
			GrantMicros int64     `json:"grantMicros"`
			AmountFen   int64     `json:"amountFen"`
			CreatedAt   time.Time `json:"createdAt"`
		} `json:"orders"`
	}
	if err := h.cloudJSON(ctx, http.MethodGet, "/api/v1/membership/state?history=1", nil, &state, nil); err != nil {
		return nil, err
	}
	// The cloud decides by token. Refuse anything that is not this account
	// rather than showing another person's wallet.
	if state.User == nil || state.User.UserID == "" || user != nil && user.ID != "" && user.ID != state.User.UserID {
		return nil, errors.New("云端返回的积分账户与当前登录不一致，请重新登录后再试")
	}
	id := state.User.UserID
	out := &cloudWallet{BalanceMicros: state.User.Sub + state.User.Topup, ReservedMicros: state.User.Reserved, Orders: []walletOrder{}, Changes: []walletChange{}}
	since := time.Now().AddDate(0, 0, -30)
	for _, l := range state.Ledgers {
		if l.UserID != id {
			continue
		}
		if l.CreatedAt.After(since) {
			out.Used30dMicros += l.spent()
		}
		if c, ok := l.change(); ok {
			out.Changes = append(out.Changes, c)
		}
	}
	out.Used30dMicros = max(0, out.Used30dMicros)
	for _, o := range state.Orders {
		if o.UserID != id {
			continue
		}
		out.Orders = append(out.Orders, walletOrder{ID: o.ID, Title: o.ProductName, Provider: o.Provider, Status: o.Status, Points: float64(o.GrantMicros) / 1e6, AmountFen: o.AmountFen, CreatedAt: o.CreatedAt})
	}
	return out, nil
}

// nameReceipts adds draft names from this computer. The cloud only ever knows
// the draft's number, so a draft deleted here or made elsewhere has no name.
func (e *Engine) nameReceipts(list *receiptList) {
	names := map[string]string{}
	for _, p := range e.ListProjects() {
		names[p.ID] = p.Name
	}
	for i := range list.Items {
		if r := &list.Items[i]; r.ProjectName == "" && r.ProjectID != "" {
			r.ProjectName = names[r.ProjectID]
		}
	}
}
