package cutgw

import (
	"crypto/rand"
	"encoding/hex"
	"errors"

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

func (b MembershipBilling) Reserve(userID, teamID, scene string, micros int64) (string, int64, error) {
	if b.E == nil {
		return "", 0, errors.New("积分系统未启用")
	}
	r, err := b.E.ReserveCreditsWithTeam(userID, teamID, scene, "cutgw_"+randHex(10), micros, false)
	if err != nil {
		return "", 0, err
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
	st, _, _, _ := b.E.GetState(userID)
	if st == nil {
		return 0, nil
	}
	return st.TotalAvailableMicros(), nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
