package main

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// provider.invalid 的请求交给当前的假模型，其他照常。只在启动时挂一次：
// 剪辑端退回积分的后台重试可能比测试活得久，中途换全局变量会有竞争。
type providerOnly struct{}

var provider atomic.Pointer[fakeModel]

func init() {
	http.DefaultTransport.(*http.Transport).RegisterProtocol("https", providerOnly{})
}

func (providerOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if m := provider.Load(); m != nil && r.URL.Host == "provider.invalid" {
		return m.RoundTrip(r)
	}
	return nil, http.ErrSkipAltProtocol
}

// reprice 改「自动切点」的价格，走完整的发布流程，返回新哈希。last 是停在哪一步。
func (rig *agentRig) reprice(points int, last string) string {
	rig.t.Helper()
	const path = "/api/v1/cut/admin/edit-skills"
	v := rig.config("GET", path, nil, 200)
	for _, x := range v["skills"].([]any) {
		if s := x.(object); s["id"] == skillAll {
			s["pricing"].(object)["points"] = points
			rig.config("PUT", path+"?draft=1", object{"rev": v["rev"], "skill": s}, 200)
		}
	}
	rig.act("preview")
	rig.act("pilot")
	rig.pilot()
	if last == "full" {
		rig.act("pass")
		rig.act("full")
	}
	event, err := rig.reg.ReleaseState()
	if err != nil {
		rig.t.Fatal(err)
	}
	for _, h := range event.Candidate {
		if h != rig.hash[skillAll] && !strings.Contains(strings.Join(event.Previous, " "), h) {
			return h
		}
	}
	rig.t.Fatal("没有新哈希")
	return ""
}

// 正式运营时发布新版本：已经冻结积分的任务按自己的版本做完，只扣一次，扣的是旧报价。
func TestAgentSurvivesRelease(t *testing.T) {
	rig := newAgentRigMode(t, true)
	first := func() string { return rig.draft().MainTrack().Clips[0].ID }
	points := 3
	release := func() string {
		old := rig.hash[skillAll]
		points += 2
		hash := rig.reprice(points, "full")
		// 任务表里的每个进行中任务，恢复程序都会检查一遍
		rig.svc.RecoverCuts(time.Now(), false)
		if hash == old {
			t.Fatal("没有换版本")
		}
		return hash
	}
	for _, when := range []string{"规划中", "等待确认", "执行中"} {
		start, before, quoted := rig.balance(), rig.shape(), int64(points)*1000000
		clip, next := first(), ""
		rig.model.reset(func(r modelRequest) modelReply {
			if r.Turn == 1 {
				if when == "规划中" {
					next = release()
				}
				return modelReply{Calls: []modelCall{{"split_clip", object{"clipId": clip, "at": 0.5}}, {"add_title", object{"text": when, "duration": 1}}}}
			}
			return submit()
		})
		run := rig.begin(skillAll, "切一刀")
		if start-rig.balance() != quoted {
			t.Fatal(when, "冻结", start-rig.balance())
		}
		got := rig.wait(run.ID, "waiting")
		if when == "等待确认" {
			next = release()
		}
		if when == "执行中" {
			// 界面开着才会逐步执行；没有界面时一瞬间就做完，赶不上发布
			_, off := rig.engine.Hub.Subscribe()
			defer off()
			rig.api("POST", "/api/cut/plans/"+got.PlanID+"/approve", object{"cursors": 1, "pace": 1}, 200)
			rig.wait(run.ID, "running")
			rig.api("POST", "/api/cut/plans/"+got.PlanID+"/pause", nil, 200) // 停在半路，保证发布真的发生在执行中
			next = release()
			rig.api("POST", "/api/cut/plans/"+got.PlanID+"/resume", nil, 200)
		} else {
			rig.api("POST", "/api/cut/plans/"+got.PlanID+"/approve", object{"still": true}, 200)
		}
		rig.wait(run.ID, "done")
		rig.billing(run.ID, "charged")
		rig.svc.RecoverCuts(time.Now().Add(48*time.Hour), false)
		task, _ := rig.svc.Prices.Members.CutTask(rig.memberID, run.ID)
		if s := task.Settlement; s.Outcome != "applied" || s.Charged != quoted || s.Released != 0 || start-rig.balance() != quoted || rig.shape() == before {
			t.Fatalf("%s：%+v 余额差 %d", when, s, start-rig.balance())
		}
		if task.ConfigHash != rig.hash[skillAll] || task.ConfigHash == next {
			t.Fatal(when, "没有沿用自己的版本")
		}
		// 新任务用新版本：旧哈希不能再报价
		agent := object{"instruction": "x", "hash": rig.hash[skillAll], "owner": rig.memberID, "projectId": rig.project, "revision": rig.draft().Rev, "multi": true}
		rig.api("POST", "/api/cut/task-quotes", object{"projectId": rig.project, "hash": rig.hash[skillAll], "agent": agent}, 400)
		rig.hash[skillAll] = next
		rig.api("GET", "/api/cut/ai/catalog?refresh=1", nil, 200)
		rig.until("同步新版本", func() bool { return strings.Contains(string(rig.api("GET", "/api/cut/ai/catalog", nil, 200)), next) })
	}
}

// 灰度撤回后，测试账号已经确认的任务也按快照做完（HH-31 第 4 条）；从没发布过的哈希一直不行。
func TestReleasedHashOnly(t *testing.T) {
	rig := newAgentRigMode(t, true)
	bind := func(hash string) membership.CutTaskBinding {
		stamp, _ := rig.svc.Prices.Gateway.RuntimeFor(rig.memberID)
		return membership.CutTaskBinding{UserID: rig.memberID, ConfigHash: hash, RuntimeMode: stamp.Mode, RuntimeRev: stamp.Rev}
	}
	old := rig.hash[skillAll]
	pilot := rig.reprice(8, "pilot")
	rig.act("rollback")
	if _, live, err := rig.reg.PublishedFor(rig.memberID); err != nil || strings.Contains(strings.Join(live, " "), pilot) {
		t.Fatal("灰度没有撤回", err)
	}
	for hash, want := range map[string]bool{old: true, pilot: true, strings.Repeat("a", 64): false, "": false} {
		if got := rig.svc.TaskAllowed(bind(hash)); got != want {
			t.Errorf("%.8s 放行 %v，应为 %v", hash, got, want)
		}
	}
	// 编译过、预览过，但没有灰度也没有发布：仍然不行
	v := rig.config("GET", "/api/v1/cut/admin/edit-skills", nil, 200)
	for _, x := range v["skills"].([]any) {
		if s := x.(object); s["id"] == skillAll {
			s["pricing"].(object)["points"] = 9
			rig.config("PUT", "/api/v1/cut/admin/edit-skills?draft=1", object{"rev": v["rev"], "skill": s}, 200)
		}
	}
	rig.act("preview")
	event, _ := rig.reg.ReleaseState()
	history, err := rig.reg.ReleaseHistory()
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, h := range history[0].Candidate {
		if !strings.Contains(strings.Join(event.Stable, " "), h) && h != pilot {
			seen++
			if rig.svc.TaskAllowed(bind(h)) {
				t.Error("只预览过的版本被放行")
			}
		}
	}
	if history[0].Action != "preview" || seen != 1 {
		t.Fatal("没有测到预览版本", history[0].Action, seen)
	}
}

// 发布之后，关闭运营、换模式、停用用户仍然立刻中断并退回。
func TestAgentStopsAfterRelease(t *testing.T) {
	for _, how := range []string{"关闭运营", "切换模式", "停用用户"} {
		t.Run(how, func(t *testing.T) {
			rig := newAgentRigMode(t, true)
			start := rig.balance()
			rig.model.reset(func(r modelRequest) modelReply {
				if r.Turn == 1 {
					return modelReply{Calls: []modelCall{{"split_clip", object{"clipId": rig.draft().MainTrack().Clips[0].ID, "at": 1}}}}
				}
				return submit()
			})
			run := rig.begin(skillAll, "切一刀")
			got := rig.wait(run.ID, "waiting")
			rig.reprice(9, "full")
			rig.svc.RecoverCuts(time.Now(), false)
			if task, _ := rig.svc.Prices.Members.CutTask(rig.memberID, run.ID); task.Settlement.LedgerID != "" {
				t.Fatalf("发布就把任务结束了 %+v", task.Settlement)
			}
			switch how {
			case "关闭运营":
				rig.config("PUT", "/api/v1/cut/admin/runtime-mode", object{"mode": "off", "rev": 1}, 200)
			case "切换模式":
				rig.config("PUT", "/api/v1/cut/admin/runtime-mode", object{"mode": "test", "testerId": rig.memberID, "rev": 1}, 200)
			default:
				rig.config("POST", "/api/v1/admin/users/revoke", object{"userId": rig.memberID, "action": "disable", "reason": "测试"}, 200)
			}
			rig.svc.RecoverCuts(time.Now(), false)
			task, _ := rig.svc.Prices.Members.CutTask(rig.memberID, run.ID)
			if s := task.Settlement; s.Outcome != "interrupted" || s.Charged != 0 || s.Released != 3000000 || rig.balance() != start {
				t.Fatalf("%+v", s)
			}
			rig.api("POST", "/api/cut/plans/"+got.PlanID+"/approve", object{"still": true}, 0)
			if task, _ = rig.svc.Prices.Members.CutTask(rig.memberID, run.ID); task.Settlement.Charged != 0 {
				t.Fatal("中断后又扣了")
			}
			if how != "停用用户" { // 停用后剪辑端登录失效，读不到结果
				rig.billing(run.ID, "returned")
			}
		})
	}
}
