package soundgw

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func exactCeil(x, n, d int64) int64 {
	p := new(big.Int).Mul(big.NewInt(x), big.NewInt(n))
	q, m := new(big.Int).DivMod(p, big.NewInt(d), new(big.Int))
	if m.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q.Int64()
}

// 五类的全部 31 种组合 × 三种时长 × 两种动作：报价、冻结、结算、余额逐分一致。折扣用八五折会员。
func TestEveryCombinationToTheMicro(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 20_000)
	if _, err := r.m.AdminGiftMonth("alice", "test", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	unit := map[Kind]int64{FX: 300000, Foley: 300001, Music: 400000, Voice: 400000, Ambience: 200000}
	n, discounted := 0, false
	for _, us := range []int64{4_000_000, 9_960_000, 60_000_000} {
		for mask := 1; mask < 32; mask++ {
			var kinds []Kind
			for i, k := range Kinds {
				if mask>>i&1 == 1 {
					kinds = append([]Kind{k}, kinds...) // 故意倒着传
				}
			}
			for _, a := range []Action{Design, Split} {
				n++
				want := exactCeil(200000, us, 1e6) * int64(len(kinds))
				if a == Design {
					want = exactCeil(500000, us, 1e6)
					for _, k := range kinds {
						want += exactCeil(unit[k], us, 1e6)
					}
				}
				before := r.balance("alice")
				q := r.quote("alice", a, kinds, us)
				pay := num(q["payableMicros"])
				_, charge, bps := r.m.CalculateCharge("alice", "x", want, false)
				if num(q["totalMicros"]) != want || pay != charge || num(q["balanceMicros"]) != before {
					t.Fatalf("%s %v %d: 报价 %v，应为 %d/%d", a, kinds, us, q, want, charge)
				}
				discounted = discounted || bps < 10000
				j := r.submit("alice", q["quoteId"].(string), fmt.Sprint("r", n), mediaFor(a, us), 200)
				if num(j["reservedMicros"]) != pay || r.balance("alice") != before-pay {
					t.Fatalf("冻结 %v，应为 %d", j["reservedMicros"], pay)
				}
				id := j["jobId"].(string)
				var all []string
				if a == Design {
					all = []string{"base"}
				}
				for _, k := range kinds {
					all = append(all, string(k))
				}
				var paid int64
				switch n % 3 {
				case 0: // 全退
					r.jobs.finish(t, id, nil)
				case 1:
					if paid = r.jobs.finish(t, id, all); paid != pay {
						t.Fatalf("全部交付扣了 %d，应为 %d", paid, pay)
					}
				case 2:
					if a == Split {
						paid = r.jobs.finish(t, id, all)
						break
					}
					paid = r.jobs.finish(t, id, []string{"base"})
					if exp := exactCeil(pay, exactCeil(500000, us, 1e6), want); paid != exp || paid > pay {
						t.Fatalf("部分结算 %d，应为 %d", paid, exp)
					}
				}
				if r.balance("alice") != before-paid {
					t.Fatalf("余额 %d，应为 %d", r.balance("alice"), before-paid)
				}
				st, _, _, _ := r.m.ExistingState("alice")
				if st.ReservedMicros != 0 {
					t.Fatal("还有没释放的冻结")
				}
			}
		}
	}
	if !discounted {
		t.Fatal("没有测到会员折扣")
	}
}

// 余额刚好够能下单；少 1 微积分就 402，而且不占用报价，补足后同一个报价仍可用。
func TestExactBalance(t *testing.T) {
	r := newRig(t)
	r.live()
	r.put(obj{"baseMicros": 2_500_000, "kinds": obj{"fx": obj{"open": true, "micros": 0}}}, 200)
	r.grant("alice", 10)
	q := r.quote("alice", Design, []Kind{FX}, 4_000_000)
	if num(q["payableMicros"]) != 10_000_000 {
		t.Fatal(q)
	}
	burn, err := r.m.ReserveForApp("cut", "alice", "", "x", "burn", 1, false)
	if err != nil || r.balance("alice") != 9_999_999 {
		t.Fatal(err, r.balance("alice"))
	}
	id := q["quoteId"].(string)
	if v := r.submit("alice", id, "a", mp4Fixture(4_000_000), 402); errCode(v) != "insufficient" {
		t.Fatal(v)
	}
	if _, _, err = r.m.RefundReservation(burn.ID, "x"); err != nil {
		t.Fatal(err)
	}
	r.submit("alice", id, "a", mp4Fixture(4_000_000), 200)
	if r.balance("alice") != 0 {
		t.Fatal(r.balance("alice"))
	}
}

// 单价全填 0 时一分不扣。会员系统把 0 当成「没给价格」按默认 5 积分扣，不能传给它。
func TestFreeIsFree(t *testing.T) {
	r := newRig(t)
	r.live()
	r.put(obj{"baseMicros": 0, "kinds": obj{"fx": obj{"open": true, "micros": 0}}}, 200)
	q := r.quote("alice", Design, []Kind{FX}, 4_000_000)
	j := r.submit("alice", q["quoteId"].(string), "a", mp4Fixture(4_000_000), 200)
	if n := r.jobs.finish(t, j["jobId"].(string), []string{"base", "fx"}); n != 0 || num(j["reservedMicros"]) != 0 {
		t.Fatal(n, j)
	}
	r.grant("alice", 10)
	q = r.quote("alice", Design, []Kind{FX}, 4_000_000)
	j = r.submit("alice", q["quoteId"].(string), "b", mp4Fixture(4_000_000), 200)
	r.jobs.finish(t, j["jobId"].(string), nil)
	if r.balance("alice") != 10_000_000 {
		t.Fatal(r.balance("alice"))
	}
}

// 没开积分扣费：不能切到正式；已经正式的停止接新单，接过的照常做完；管理员测试可以，实付 0。
func TestPointsBillingDisabled(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 100)
	q := r.quote("alice", Design, []Kind{FX}, 4_000_000)
	spare := r.quote("alice", Design, []Kind{FX}, 4_000_000)
	j := r.submit("alice", q["quoteId"].(string), "a", mp4Fixture(4_000_000), 200)
	before := r.balance("alice")

	r.m.SetFirstMonthFreeNoPoints(true)
	if v := r.submit("alice", spare["quoteId"].(string), "b", mp4Fixture(4_000_000), 403); errCode(v) != "closed" {
		t.Fatal(v)
	}
	if v := r.call("alice", "GET", UserPrefix+"config", nil, 200); v["open"] != false {
		t.Fatal(v)
	}
	r.call("alice", "POST", UserPrefix+"quotes", obj{"action": "design", "kinds": []Kind{FX}, "durationUs": 4e6, "configVersion": r.version()}, 403)
	if n := r.jobs.finish(t, j["jobId"].(string), []string{"base", "fx"}); n != num(q["payableMicros"]) || r.balance("alice") != before {
		t.Fatal("接过的单没有按原价结算", n)
	}
	v := r.call("root", "GET", AdminPrefix+"config", nil, 200)
	if !strings.Contains(fmt.Sprint(v["missing"]), "billing") || len(v["warnings"].([]any)) != 1 {
		t.Fatal(v)
	}

	r.put(obj{"mode": "test", "testerIds": []string{"alice"}}, 200)
	if v := r.put(obj{"mode": "live", "confirmLive": true}, 409); errCode(v) != "not_ready" {
		t.Fatal(v)
	}
	q = r.quote("alice", Design, []Kind{FX}, 4_000_000)
	if num(q["payableMicros"]) != 0 || num(q["totalMicros"]) == 0 {
		t.Fatal(q)
	}
	j = r.submit("alice", q["quoteId"].(string), "c", mp4Fixture(4_000_000), 200)
	if n := r.jobs.finish(t, j["jobId"].(string), []string{"base"}); n != 0 {
		t.Fatal(n)
	}
	r.m.SetFirstMonthFreeNoPoints(false)
	r.put(obj{"mode": "live", "confirmLive": true}, 200)
}

func (r *rig) team(points, bps int64) string {
	r.t.Helper()
	r.m.EnsureUserAccount("alice", "")
	v, err := r.m.CreateTeam("root", true, membership.CreateTeamInput{Name: "测试小组", LeaderUserID: "alice", LeaderName: "alice", AdminGrantPoints: points, DiscountBps: bps})
	if err != nil {
		r.t.Fatal(err)
	}
	if _, _, err = r.m.SetUserTeamBillingPreference("alice", v.ID, membership.BillingPrefTeamFirst); err != nil {
		r.t.Fatal(err)
	}
	return v.ID
}
func (r *rig) pool(id string) int64 {
	v, _, err := r.m.GetTeamDetail("alice", true, id)
	if err != nil {
		r.t.Fatal(err)
	}
	return v.PoolAvailableMicros
}

func TestTeamWallet(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 100)
	id := r.team(20, 7_777)
	kinds := []Kind{FX, Foley}
	start := r.balance("alice")

	// 小组优先：小组付，用小组折扣，个人不动。
	q := r.quote("alice", Design, kinds, 9_960_000)
	pay := num(q["payableMicros"])
	if pay != num(q["totalMicros"])*7777/10000 || num(q["balanceMicros"]) != 20_000_000 {
		t.Fatal(q)
	}
	j := r.submit("alice", q["quoteId"].(string), "a", mp4Fixture(9_960_000), 200)
	if num(j["reservedMicros"]) != pay || r.pool(id) != 20_000_000-pay || r.balance("alice") != start {
		t.Fatal(j, r.pool(id))
	}
	paid := r.jobs.finish(t, j["jobId"].(string), []string{"base"})
	left := 20_000_000 - paid
	if r.pool(id) != left || paid >= pay {
		t.Fatal(paid, r.pool(id))
	}

	// 小组不够、个人够：报价就按个人算，冻结也扣个人。
	q = r.quote("alice", Design, kinds, 60_000_000)
	if num(q["payableMicros"]) != num(q["totalMicros"]) || num(q["balanceMicros"]) != start {
		t.Fatal("应由个人付", q)
	}
	j = r.submit("alice", q["quoteId"].(string), "b", mp4Fixture(60_000_000), 200)
	if r.pool(id) != left || r.balance("alice") != start-num(j["reservedMicros"]) {
		t.Fatal("扣错账户")
	}
	r.jobs.finish(t, j["jobId"].(string), nil)

	// 报价后换了付款账户：不建单、不扣钱，要重新报价。
	q = r.quote("alice", Design, kinds, 4_000_000)
	if _, _, err := r.m.SetUserTeamBillingPreference("alice", id, membership.BillingPrefPersonalOnly); err != nil {
		t.Fatal(err)
	}
	if v := r.submit("alice", q["quoteId"].(string), "c", mp4Fixture(4_000_000), 409); errCode(v) != "price_changed" {
		t.Fatal(v)
	}

	// 只用小组但被停用：不偷偷改扣个人。
	if _, _, err := r.m.SetUserTeamBillingPreference("alice", id, membership.BillingPrefTeamOnly); err != nil {
		t.Fatal(err)
	}
	off := false
	if _, err := r.m.UpdateTeamMemberQuota("root", true, membership.UpdateMemberQuotaInput{TeamID: id, MemberUserID: "alice", Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if v := r.call("alice", "POST", UserPrefix+"quotes", obj{"action": Design, "kinds": kinds, "durationUs": 4_000_000, "configVersion": r.version()}, 409); errCode(v) != "payer_unavailable" {
		t.Fatal(v)
	}
	if r.pool(id) != left || r.balance("alice") != start {
		t.Fatal("余额变了")
	}
}

// 小组成员限额也要算进可用余额。
func TestTeamQuota(t *testing.T) {
	r := newRig(t)
	r.live()
	id := r.team(100, 10000)
	limit := int64(3)
	if _, err := r.m.UpdateTeamMemberQuota("root", true, membership.UpdateMemberQuotaInput{TeamID: id, MemberUserID: "alice", DailyLimitPoints: &limit}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.m.SetUserTeamBillingPreference("alice", id, membership.BillingPrefTeamOnly); err != nil {
		t.Fatal(err)
	}
	q := r.quote("alice", Design, []Kind{FX}, 4_000_000)
	if num(q["balanceMicros"]) != 3_000_000 {
		t.Fatal(q)
	}
	r.submit("alice", q["quoteId"].(string), "a", mp4Fixture(4_000_000), 402)
}

func (r *rig) order(total int64, team string) Order {
	return Order{ID: orderID("alice", "direct"), RequestID: "direct", UserID: "alice", TeamID: team, Action: Design, Kinds: []Kind{FX}, DurationUs: 4e6, Lines: []Line{{"base", total - 1}, {"fx", 1}}, TotalMicros: total}
}
func (r *rig) confirm(o Order, payable int64) {
	r.t.Helper()
	q := savedQuote{ID: "q", UserID: o.UserID, TeamID: o.TeamID, Action: o.Action, Kinds: o.Kinds, DurationUs: o.DurationUs, Total: o.TotalMicros, Payable: payable, Lines: o.Lines, ExpiresMs: timeNow().Add(time.Minute).UnixMilli()}
	if err := errors.Join(r.s.store.addQuote(q, timeNow()), r.s.store.claimQuote(q, o.RequestID, o.ID)); err != nil {
		r.t.Fatal(err)
	}
}

// 冻结那一刻价格或账户才变：退回，不按别的数扣，重试结果不变，且调用方会当成「不能冻结」停下。
func TestLedgerRefusesUnconfirmedAmount(t *testing.T) {
	for name, tc := range map[string]struct {
		payable int64
		team    bool
	}{"折扣变了": {4_000_000, false}, "账户变了": {5_000_000, true}} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.grant("alice", 100)
			var id string
			if tc.team {
				id = r.team(100, 10000)
			}
			o := r.order(5_000_000, "")
			r.confirm(o, tc.payable)
			for range 3 {
				if _, _, err := r.jobs.ledger.Reserve(t.Context(), o); !errors.Is(err, ErrRequote) {
					t.Fatal(err)
				}
			}
			if r.balance("alice") != 100_000_000 || tc.team && r.pool(id) != 100_000_000 {
				t.Fatal("没有全退")
			}
		})
	}
	r := newRig(t)
	r.grant("alice", 100)
	if _, _, err := r.jobs.ledger.Reserve(t.Context(), r.order(5_000_000, "")); !errors.Is(err, ErrRequote) {
		t.Fatal("没报价也能冻结", err)
	}
}

// 每个方法重复调用、重启后再调用都只生效一次；已结的不能退，已退的不能扣。
func TestLedgerIdempotent(t *testing.T) {
	r := newRig(t)
	r.grant("alice", 100)
	o := r.order(5_000_000, "")
	r.confirm(o, 5_000_000)
	ctx := t.Context()
	id, n, err := r.jobs.ledger.Reserve(ctx, o)
	if err != nil || n != 5_000_000 {
		t.Fatal(n, err)
	}
	// 模拟会员系统已冻结、本地还没记下就断电。
	if _, err = r.s.store.db.Exec("DELETE FROM ledger"); err != nil {
		t.Fatal(err)
	}
	r.s.Close()
	r.open()
	l := r.jobs.ledger
	if again, _, err := l.Reserve(ctx, o); err != nil || again != id {
		t.Fatal(again, err)
	}
	if _, err = l.Settle(ctx, o, id, n, []string{"music"}); err == nil {
		t.Fatal("结了订单里没有的明细")
	}
	paid, err := l.Settle(ctx, o, id, n, []string{"base"})
	if err != nil || paid != 4_999_999 {
		t.Fatal(paid, err)
	}
	if again, err := l.Settle(ctx, o, id, n, []string{"base", "fx"}); err != nil || again != paid {
		t.Fatal("重复结算改了金额", again, err)
	}
	if l.Refund(ctx, id, "") == nil || r.balance("alice") != 95_000_001 {
		t.Fatal("已结算的被退了", r.balance("alice"))
	}
}

// 会员系统已结算、本地没记完就断电：重试得到同一个数。
func TestSettleResumes(t *testing.T) {
	r := newRig(t)
	r.grant("alice", 100)
	o := r.order(5_000_000, "")
	r.confirm(o, 5_000_000)
	id, n, _ := r.jobs.ledger.Reserve(t.Context(), o)
	paid, err := r.jobs.ledger.Settle(t.Context(), o, id, n, []string{"base"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.s.store.db.Exec("UPDATE ledger SET state='settling'"); err != nil {
		t.Fatal(err)
	}
	if again, err := r.jobs.ledger.Settle(t.Context(), o, id, n, nil); err != nil || again != paid || r.balance("alice") != 100_000_000-paid {
		t.Fatal(again, err)
	}
}

// 部分类别全静音：不收那几类的钱，其余照收，余额对得上；一条都没有就一分不收。
func TestSilentKindsAreFree(t *testing.T) {
	r := newRig(t)
	r.live()
	r.grant("alice", 1000)
	if _, err := r.m.AdminGiftMonth("alice", "test", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	us := int64(9_960_000)
	three := []Kind{FX, Music, Voice}
	for i, tc := range []struct {
		action    Action
		delivered []string
		part, all int64
	}{
		{Design, []string{"base", "fx", "music"}, 4_980_000 + 2_988_000 + 3_984_000, 15_936_000},
		{Design, []string{"base", "voice"}, 4_980_000 + 3_984_000, 15_936_000},
		{Split, []string{"fx", "voice"}, 2, 3},
		{Split, []string{"music"}, 1, 3},
		{Split, []string{"fx", "music", "voice"}, 3, 3},
		{Split, nil, 0, 3}, // 全静音：全退
		{Design, nil, 0, 3},
	} {
		before := r.balance("alice")
		q := r.quote("alice", tc.action, three, us)
		j := r.submit("alice", q["quoteId"].(string), fmt.Sprint("s", i), mediaFor(tc.action, us), 200)
		held := num(j["reservedMicros"])
		paid := r.jobs.finish(t, j["jobId"].(string), tc.delivered)
		if want := exactCeil(held, tc.part, tc.all); paid != want || r.balance("alice") != before-paid {
			t.Fatalf("%s %v 扣 %d，应为 %d", tc.action, tc.delivered, paid, want)
		}
	}
	o := Order{Action: Split, Kinds: three, Lines: []Line{{"fx", 3}, {"music", 3}, {"voice", 3}}, TotalMicros: 9}
	for _, bad := range [][]string{{"foley"}, {"split"}, {"base"}} {
		if _, err := due(o, 9, bad); err == nil {
			t.Fatal("接受了不符的明细", bad)
		}
	}
}
