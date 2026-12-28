package soundgw

import (
	"math/bits"
	"slices"
	"strconv"

	"huahua-toolbox/core-engine/internal/membership"
)

// maxUnitMicros 是单价上限：每秒 1 万积分。60 秒 × 6 行仍远小于 int64。
const maxUnitMicros int64 = 10_000 * membership.MicrocreditScale

const (
	lineBase  = "base"
	lineSplit = "split"
)

var kindNames = map[Kind]string{FX: "特殊音效", Foley: "拟音", Music: "音乐", Voice: "人声", Ambience: "环境声", Full: "完整音轨"}

// ceilRatio 算 ceil(x × n / d)，中间结果用 128 位。要求 x、n ≥ 0，且结果放得进 int64。
func ceilRatio(x, n, d int64) int64 {
	hi, lo := bits.Mul64(uint64(x), uint64(n))
	q, r := bits.Div64(hi, lo, uint64(d))
	if r != 0 {
		q++
	}
	return int64(q)
}

// orderKinds 去重校验并按固定顺序排好；有不认识或重复的返回 false。
func orderKinds(in []Kind) ([]Kind, bool) {
	out := make([]Kind, 0, len(in))
	for _, k := range Kinds {
		if slices.Contains(in, k) {
			out = append(out, k)
		}
	}
	return out, len(out) > 0 && len(out) == len(in)
}

func validDuration(a Action, us int64) bool {
	switch a {
	case Design:
		return us >= MinDesignUs && us <= MaxUs
	case Split:
		return us >= MinSplitUs && us <= MaxUs
	}
	return false
}

// price 按约定第 4 条逐行向上取整再相加。kinds 必须已排好序；没填价或没开放返回 false。
func (c Settings) price(a Action, kinds []Kind, us int64) (lines []Line, total int64, ok bool) {
	add := func(id string, unit int64) {
		m := ceilRatio(unit, us, 1_000_000)
		lines = append(lines, Line{ID: id, Micros: m})
		total += m
	}
	if a == Split {
		if !c.SplitOpen || c.SplitMicros == nil {
			return nil, 0, false
		}
		add(lineSplit, *c.SplitMicros*int64(len(kinds)))
		return lines, total, true
	}
	if c.BaseMicros == nil {
		return nil, 0, false
	}
	add(lineBase, *c.BaseMicros)
	for _, k := range kinds {
		p := c.Kinds[k]
		if !p.Open || p.Micros == nil {
			return nil, 0, false
		}
		add(string(k), *p.Micros)
	}
	return lines, total, true
}

// trackCount 是会写到时间线的条数：多类时另有一条完整音轨。
func trackCount(a Action, kinds []Kind) int {
	if a == Design && len(kinds) > 1 {
		return len(kinds) + 1
	}
	return len(kinds)
}

// label 是积分账本里用户看到的名字。
func label(a Action, us int64) string {
	name := "声音设计"
	if a == Split {
		name = "拆分声音"
	}
	hundredths := (us + 5_000) / 10_000
	return name + " · " + strconv.FormatFloat(float64(hundredths)/100, 'f', -1, 64) + " 秒"
}

// feature 是后台账本和报表用的功能标识。
func feature(a Action) string {
	if a == Split {
		return "cut.sound.split"
	}
	return "cut.sound.design"
}

// payer 是这笔钱由谁付、付多少。Team 为空表示个人积分。
type payer struct {
	Team                 string
	Payable, Balance     int64
	DiscountBps          int64
	teamOnly, teamUsable bool
}

func (p payer) enough() bool { return p.Balance >= p.Payable }

// resolvePayer 只读地算出 membership.Engine.ReserveForApp 会扣谁、扣多少：
//   - 关掉积分计费（首月免费）时个人不扣分，但小组照扣；
//   - 小组取个人会员折扣和小组折扣里更低的一个；
//   - 小组不可用或不够时，只有「小组优先」才会改用个人，且个人要够。
//
// 真正冻结时 ledger 还会核对一次，对不上就退回重报，不会按别的数扣。
func resolvePayer(e *membership.Engine, uid string, total int64) payer {
	st, plan, _, _ := e.ExistingState(uid)
	bps := plan.DiscountBps
	if bps <= 0 {
		bps = 10000
	}
	personal := payer{DiscountBps: bps, Payable: membership.DiscountedMicros(total, bps)}
	if e.PricingAccount(uid, timeNow()).NoPoints {
		personal.DiscountBps, personal.Payable = 0, 0
	}
	if st == nil {
		return personal
	}
	personal.Balance = st.TotalAvailableMicros()
	if st.BillingPreference == membership.BillingPrefPersonalOnly {
		return personal
	}
	only := st.BillingPreference == membership.BillingPrefTeamOnly
	team := payer{Team: st.ActiveTeamID, teamOnly: only, DiscountBps: bps}
	if team.Team != "" {
		if t, _, err := e.GetTeamDetail(uid, false, team.Team); err == nil && t.MyMember != nil {
			if t.DiscountBps > 0 && t.DiscountBps < bps {
				team.DiscountBps = t.DiscountBps
			}
			team.Payable = membership.DiscountedMicros(total, team.DiscountBps)
			m := t.MyMember
			team.Balance = t.PoolAvailableMicros
			for _, q := range [][3]int64{{m.DailyLimitMicros, m.DailyUsedMicros, m.DailyReservedMicros}, {m.MonthlyLimitMicros, m.MonthlyUsedMicros, m.MonthlyReservedMicros}, {m.TotalLimitMicros, m.TotalUsedMicros, m.TotalReservedMicros}} {
				if q[0] > 0 {
					team.Balance = max(0, min(team.Balance, q[0]-q[1]-q[2]))
				}
			}
			team.teamUsable = t.Status == membership.TeamStatusActive && m.Enabled
		}
	}
	if only || team.teamUsable && team.enough() {
		return team
	}
	return personal
}
