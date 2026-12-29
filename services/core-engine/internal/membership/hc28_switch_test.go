package membership

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

// HC-28 · 积分收费开关切换时，进行中的任务按开始时冻结的金额结算。

const hc28Price = 10 * MicrocreditScale

func hc28Engine(t *testing.T) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	return e, dir
}

func hc28Team(t *testing.T, e *Engine, uid string, points int64) string {
	t.Helper()
	team, err := e.CreateTeam(uid, true, CreateTeamInput{Name: "HC28", LeaderUserID: uid, LeaderName: uid, AdminGrantPoints: points})
	if err != nil {
		t.Fatal(err)
	}
	return team.ID
}

// 每种「开始时开关状态 × 个人/小组 × 成功/失败」都来回切换后再收尾。
func TestHC28InFlightKeepsFrozenAmount(t *testing.T) {
	for _, billing := range []bool{true, false} {
		for _, useTeam := range []bool{false, true} {
			for _, succeed := range []bool{true, false} {
				t.Run(fmt.Sprintf("billing=%v/team=%v/ok=%v", billing, useTeam, succeed), func(t *testing.T) {
					e, dir := hc28Engine(t)
					uid, team := "hc28_u", ""
					e.EnsureUserAccount(uid, uid)
					if useTeam {
						team = hc28Team(t, e, uid, 500)
					}
					balance := func(e *Engine) (avail, reserved int64) {
						if useTeam {
							s, _, err := e.GetTeamDetail(uid, true, team)
							if err != nil {
								t.Fatal(err)
							}
							return s.PoolAvailableMicros, s.PoolReservedMicros
						}
						u, _, _, _ := e.GetState(uid)
						return u.TotalAvailableMicros(), u.ReservedMicros
					}
					start, _ := balance(e)
					e.SetFirstMonthFreeNoPoints(!billing)
					res, err := e.ReserveCreditsWithTeam(uid, team, "image_gen", "k", hc28Price, false)
					if err != nil {
						t.Fatal(err)
					}
					var want int64
					if billing {
						want = hc28Price
					}
					if res.ReservedMicros != want {
						t.Fatalf("冻结 %d，应为 %d", res.ReservedMicros, want)
					}
					// 切换并重启，再收尾
					e.SetFirstMonthFreeNoPoints(billing)
					if e, err = NewEngine(dir); err != nil {
						t.Fatal(err)
					}
					e.SetFirstMonthFreeNoPoints(billing)
					// 同一个请求重试：拿回原来的冻结单，不按新开关重新冻结
					if again, err := e.ReserveCreditsWithTeam(uid, team, "image_gen", "k", hc28Price, false); err != nil || again.ID != res.ID || again.ReservedMicros != want {
						t.Fatalf("retry %+v %v", again, err)
					}
					for range 2 { // 重复收尾不重复扣、退
						if succeed {
							_, _, err = e.SettleReservation(res.ID, hc28Price)
						} else {
							_, _, err = e.RefundReservation(res.ID, "失败")
						}
						if err != nil {
							t.Fatal(err)
						}
					}
					if !succeed {
						want = 0
					}
					if avail, reserved := balance(e); avail != start-want || reserved != 0 {
						t.Fatalf("可用 %d→%d（应扣 %d），冻结 %d", start, avail, want, reserved)
					}
				})
			}
		}
	}
}

// 关闭收费时小组积分池不扣，成员额度用完也不拦；打开后立即按价扣并受额度限制。
func TestHC28TeamPoolFreeWhenBillingOff(t *testing.T) {
	e, _ := hc28Engine(t)
	uid := "hc28_leader"
	team := hc28Team(t, e, uid, 100)
	e.mu.Lock()
	m := e.data.Teams[team].Members[uid]
	m.DailyLimitMicros, m.DailyUsedMicros = MicrocreditScale, 5*MicrocreditScale
	m.DailyKey, m.MonthlyKey = "", ""
	k, mk := dayMonthKeys(e.now())
	m.DailyKey, m.MonthlyKey = k, mk
	e.mu.Unlock()
	e.SetFirstMonthFreeNoPoints(true)
	res, err := e.ReserveCreditsWithTeam(uid, team, "tts_synth", "", 0, false)
	if err != nil || res.ReservedMicros != 0 || res.TeamID != team {
		t.Fatalf("%+v %v", res, err)
	}
	if _, _, err = e.SettleReservation(res.ID, res.ReservedMicros); err != nil {
		t.Fatal(err)
	}
	s, _, _ := e.GetTeamDetail(uid, true, team)
	if s.PoolAvailableMicros != 100*MicrocreditScale || s.PoolReservedMicros != 0 {
		t.Fatalf("小组积分池不应变化: %+v", s)
	}
	e.SetFirstMonthFreeNoPoints(false)
	if _, err = e.ReserveCreditsWithTeam(uid, team, "tts_synth", "", 0, false); err == nil {
		t.Fatal("打开收费后应受成员额度限制")
	}
}

// 多账号并发冻结、结算、退回，同时不停切换：余额 = 初始 − 实际结算，不出负数、不留冻结。
func TestHC28ConcurrentToggle(t *testing.T) {
	e, dir := hc28Engine(t)
	const users, jobs = 4, 12
	start := map[string]int64{}
	for i := range users {
		uid := fmt.Sprintf("hc28_c%d", i)
		e.EnsureUserAccount(uid, uid)
		u, _, _, _ := e.GetState(uid)
		start[uid] = u.TotalAvailableMicros()
	}
	stop := make(chan struct{})
	var toggler, wg sync.WaitGroup
	toggler.Go(func() {
		for on := true; ; on = !on {
			select {
			case <-stop:
				return
			default:
				e.SetFirstMonthFreeNoPoints(on)
			}
		}
	})
	settled := map[string]*atomic.Int64{}
	var denied atomic.Int32
	for uid := range start {
		settled[uid] = new(atomic.Int64)
		for j := range jobs {
			wg.Go(func() {
				res, err := e.ReserveCredits(uid, "image_gen", fmt.Sprintf("j%d", j), 30*MicrocreditScale)
				if err != nil {
					denied.Add(1) // 余额不足，正常
					return
				}
				if res.ReservedMicros != 0 && res.ReservedMicros != 30*MicrocreditScale {
					t.Errorf("冻结额只能是 0 或全价: %d", res.ReservedMicros)
				}
				if j%3 == 0 {
					_, _, err = e.RefundReservation(res.ID, "取消")
				} else {
					var got *BillingReservation
					if got, _, err = e.SettleReservation(res.ID, 30*MicrocreditScale); err == nil {
						if got.SettledMicros != res.ReservedMicros {
							t.Errorf("结算 %d ≠ 冻结 %d", got.SettledMicros, res.ReservedMicros)
						}
						settled[uid].Add(got.SettledMicros)
					}
				}
				if err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	close(stop)
	toggler.Wait()
	again, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	for uid, begin := range start {
		for _, eng := range []*Engine{e, again} {
			u, _, _, _ := eng.GetState(uid)
			if u.TotalAvailableMicros() != begin-settled[uid].Load() || u.TotalAvailableMicros() < 0 || u.ReservedMicros != 0 {
				t.Fatalf("%s: 可用 %d 初始 %d 结算 %d 冻结 %d", uid, u.TotalAvailableMicros(), begin, settled[uid].Load(), u.ReservedMicros)
			}
			for _, lot := range u.Lots {
				if lot.RemainingMicros < 0 {
					t.Fatalf("%s: 批次为负 %+v", uid, lot)
				}
			}
		}
	}
	t.Logf("余额不足被拒 %d 次", denied.Load())
}
