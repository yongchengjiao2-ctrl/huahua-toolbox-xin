package cutgw

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"huahua-toolbox/core-engine/internal/membership"
)

// Scale：1 积分 = 1,000,000 微积分，与会员系统一致。
const Scale = membership.MicrocreditScale

// Billing 是网关用到的积分接口：调用前冻结，成功后结算，失败退回。
type Billing interface {
	Reserve(userID, teamID, scene string, micros int64) (id string, reserved int64, err error)
	Settle(id string, micros int64) error
	Refund(id, reason string) error
	Balance(userID string) (micros int64, err error)
}

// MembershipBilling 把积分记在花花工具箱的会员系统里（只调用它的公开函数）。
// 会员折扣照常生效：实际冻结 = 单价 × 折扣。
type MembershipBilling struct{ E *membership.Engine }

// Freeze the selected funding account in the quote even when the client
// omitted the team header. Never silently switch to personal funds.
func (b MembershipBilling) sfxTeam(user, team string) (string, error) {
	if b.E == nil {
		return "", errors.New("积分系统未启用")
	}
	if team == "" {
		st, _, _, _ := b.E.GetState(user)
		if st != nil && st.BillingPreference != membership.BillingPrefPersonalOnly {
			team = st.ActiveTeamID
		}
	}
	if team != "" {
		if _, _, err := b.E.GetTeamDetail(user, false, team); err != nil {
			return "", err
		}
	}
	return team, nil
}

var errChargeDenied = errors.New("reservation denied")
var errPayerChanged = errors.New("payer changed")

// Record the actual funding account, including automatic fallback to personal credits.
func reservePayer(b Billing, user, team, scene string, base int64) (id string, amount int64, payer string, err error) {
	switch m := b.(type) {
	case *MembershipBilling:
		return reservePayer(*m, user, team, scene, base)
	case MembershipBilling:
		if m.E == nil {
			return "", 0, "", errors.New("积分系统未启用")
		}
		res, e := m.E.ReserveForApp("cut", user, team, scene, "cutgw_"+randHex(10), base, false)
		if e != nil {
			return "", 0, "", e
		}
		return res.ID, res.ReservedMicros, res.TeamID, nil
	default:
		id, amount, err = b.Reserve(user, team, scene, base)
		return id, amount, team, err
	}
}

func (b MembershipBilling) Reserve(userID, teamID, scene string, micros int64) (string, int64, error) {
	return b.ReserveOnce(userID, teamID, scene, "cutgw_"+randHex(10), micros)
}
func (b MembershipBilling) ReserveOnce(userID, teamID, scene, key string, micros int64) (string, int64, error) {
	if b.E == nil {
		return "", 0, errors.New("积分系统未启用")
	}
	r, err := b.E.ReserveForApp("cut", userID, teamID, scene, key, micros, false)
	if err != nil {
		if strings.HasPrefix(key, "cutgw_sfx_") {
			return "", 0, errors.Join(errChargeDenied, err)
		}
		return "", 0, err
	}
	if strings.HasPrefix(key, "cutgw_sfx_") && r.TeamID != teamID {
		return r.ID, r.ReservedMicros, errPayerChanged
	}
	return r.ID, r.ReservedMicros, nil
}

func (b MembershipBilling) Settle(id string, micros int64) error {
	_, _, err := b.E.SettleReservation(id, micros)
	return err
}

func (b MembershipBilling) Refund(id, reason string) error {
	_, _, err := b.E.RefundReservation(id, reason)
	return err
}

func (b MembershipBilling) Balance(userID string) (int64, error) {
	if b.E == nil {
		return 0, errors.New("积分系统未启用")
	}
	st, _, _, _ := b.E.ExistingState(userID)
	if st == nil || userID == "" || st.UserID != userID {
		return 0, errors.New("账号余额暂不可用")
	}
	return st.TotalAvailableMicros(), nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// TaskBillingEnabled reports whether a user charge is possible. It never
// authorizes a request: that requires a per-user runtime check.
func (g *Gateway) TaskBillingEnabled() bool {
	if !g.deploymentEnabled() {
		return false
	}
	if !g.managedRuntime() {
		return true
	}
	g.runtime.RLock()
	defer g.runtime.RUnlock()
	return g.runtime.state.Mode == "live"
}
func (g *Gateway) deploymentEnabled() bool {
	return g != nil && !g.opt.Locked && !g.opt.Preview && g.opt.Billing != nil
}
