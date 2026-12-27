package yingce

import (
	"strings"

	"huahua-toolbox/core-engine/internal/membership"
)

// HC-21：报价与余额判断用哪个小组，和 membership.ReserveForApp 冻结时的选择保持一致：
//   - 指定了小组（团队空间里的任务）：只看这个小组；
//   - 没指定：按账号的扣费偏好，「仅个人」不看小组，其余看当前小组。

func billingPreferenceOf(mem *membership.Engine, userID string) string {
	st, _, _, _ := mem.GetState(userID)
	if st == nil {
		return membership.BillingPrefTeamFirst
	}
	pref := strings.ToLower(strings.TrimSpace(st.BillingPreference))
	if pref == "" {
		pref = membership.BillingPrefTeamFirst
	}
	return pref
}

func billingTeamFor(mem *membership.Engine, userID, explicitTeamID string) *membership.TeamSummaryView {
	if mem == nil {
		return nil
	}
	explicitTeamID = strings.TrimSpace(explicitTeamID)
	if explicitTeamID == "" && billingPreferenceOf(mem, userID) == membership.BillingPrefPersonalOnly {
		return nil
	}
	teams, active, _ := mem.ListUserTeams(userID)
	if explicitTeamID == "" {
		return active
	}
	for _, t := range teams {
		if t != nil && t.ID == explicitTeamID {
			return t
		}
	}
	return nil
}

// TeamMemberUsableMicros 是成员还能从小组积分池使用的积分：池余额与负责人设置的日/月/总额度取最小。
func TeamMemberUsableMicros(t *membership.TeamSummaryView, mem *membership.TeamMember) int64 {
	if t == nil || mem == nil || !mem.Enabled || t.Status != membership.TeamStatusActive {
		return 0
	}
	usable := t.PoolAvailableMicros
	for _, q := range [][3]int64{
		{mem.DailyLimitMicros, mem.DailyUsedMicros, mem.DailyReservedMicros},
		{mem.MonthlyLimitMicros, mem.MonthlyUsedMicros, mem.MonthlyReservedMicros},
		{mem.TotalLimitMicros, mem.TotalUsedMicros, mem.TotalReservedMicros},
	} {
		if q[0] > 0 {
			usable = min(usable, q[0]-q[1]-q[2])
		}
	}
	return max(usable, 0)
}

// QuoteAvailableMicros 是这次生成实际能动用的积分。一次冻结只从一处扣，所以小组和个人取较大者，不相加。
func QuoteAvailableMicros(mem *membership.Engine, userID, explicitTeamID string, personal int64) int64 {
	if mem == nil {
		return personal
	}
	explicit := strings.TrimSpace(explicitTeamID) != ""
	team := billingTeamFor(mem, userID, explicitTeamID)
	var usable int64
	if team != nil {
		mine := team.MyMember
		for _, m := range team.Members {
			if m != nil && m.UserID == userID {
				mine = m
			}
		}
		usable = TeamMemberUsableMicros(team, mine)
	}
	if explicit || billingPreferenceOf(mem, userID) == membership.BillingPrefTeamOnly {
		return usable
	}
	return max(usable, personal)
}
