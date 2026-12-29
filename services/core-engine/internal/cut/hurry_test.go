package cut

import (
	"encoding/json"
	"go/ast"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 对话里加音乐的计划，系统开了「减少动态效果」时执行：以前空指针，还占着引擎的锁。
func TestStillApproveDialogAudio(t *testing.T) {
	e, p, h, _ := audioFixture03(t, 1)
	out := localEditRequest(t, h, "/api/cut/projects/"+p.ID+"/local-edit", map[string]any{"kind": "music", "revision": p.Rev, "count": 1, "libraryOnly": false}, 200)
	id := out["planId"].(string)
	localEditRequest(t, h, "/api/cut/plans/"+id+"/approve", map[string]any{"still": true}, 200)
	waitPlanDone(t, e, id)
}

// 对话改片执行到一半点「立即完成」：不再演示，剩下的全部写完。
func TestFinishStreamedEdits(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	e.Settings.Pace = 1
	var actions []cutjob.Action
	for i := range 20 {
		actions = append(actions, cutjob.Action{Kind: "caption", Text: "字幕", At: int64(i) * Second / 5, Duration: Second / 5})
	}
	ch, off := e.Hub.Subscribe()
	defer off()
	done := make(chan error, 1)
	start := time.Now()
	go func() {
		done <- e.commitPublished(cutjob.Output{Project: p.ID, Rev: p.Rev, Task: "finish", Result: cutjob.Result{Feature: "cut.agent", Edit: &cutjob.Edit{Actions: actions}}})
	}()
	for finished := false; ; {
		select {
		case raw := <-ch:
			var ev struct {
				Type string
				Data json.RawMessage
			}
			if finished || json.Unmarshal(raw, &ev) != nil || ev.Type != "mcp.step" {
				continue
			}
			var step struct{ Batch string }
			_ = json.Unmarshal(ev.Data, &step)
			if err := e.FinishPlan(step.Batch); err != nil {
				t.Fatal(err)
			}
			finished = true
		case err := <-done:
			now, _ := e.GetProject(p.ID)
			if err != nil || !finished || now.Rev != p.Rev+1 {
				t.Fatal(err, finished, now.Rev)
			}
			// 逐步演示至少要 20 × 180 毫秒
			if d := time.Since(start); d > 2*time.Second {
				t.Fatal("点了立即完成还在慢慢演示", d)
			}
			return
		case <-time.After(20 * time.Second):
			t.Fatal("卡住了")
		}
	}
}

// 处理请求时崩溃，网页服务会兜住不退出；这时锁也得放开，否则后面的操作全部卡住。
func TestCrashReleasesLock(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 4)
	pl, err := e.SubmitPlan(p.ID, "test", "", "", []*PlanStep{{Op: op("add_text", map[string]any{"text": "字"})}})
	if err != nil {
		t.Fatal(err)
	}
	crash := func(name string, fn func()) {
		t.Helper()
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal(name, "没有崩溃，测试没起作用")
				}
			}()
			fn()
		}()
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = e.GetSettings()
			_, _ = e.GetPlan(pl.ID)
			_ = e.AI.Tasks("")
			e.updateAnalysis(p.ID, "ma", func(*MediaAnalysis) {})
			e.Export.update(&ExportJob{}, false, func(*ExportJob) {})
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal(name, "崩溃后锁没有放开")
		}
	}
	crash("计划按钮", func() { _ = e.planCtl(pl.ID, func(*EditPlan) error { panic("fixture") }) })
	crash("计划步骤", func() { e.setStep(pl.ID, 0, func(*PlanStep) { panic("fixture") }) })
	crash("提交计划", func() {
		_, _ = e.submitPlanAt(p.ID, "test", "", "", []*PlanStep{{Op: op("add_text", map[string]any{"text": "字"})}}, true, nil, func(*EditPlan) { panic("fixture") })
	})
	crash("分析", func() { e.updateAnalysis(p.ID, "ma", func(*MediaAnalysis) { panic("fixture") }) })
	crash("导出", func() { e.Export.update(&ExportJob{}, false, func(*ExportJob) { panic("fixture") }) })
	e.mu.Lock()
	e.plans[pl.ID].hurry = nil // 点执行时在锁里崩溃，就是原来的问题
	e.mu.Unlock()
	crash("点执行", func() { _ = e.approvePlan(pl.ID, 1, 1, true) })
	task := &AITask{ID: "x", Runs: 1}
	e.AI.mu.Lock()
	e.AI.tasks["x"] = task
	e.AI.mu.Unlock()
	crash("任务", func() { e.AI.update(task, 1, func(*AITask) { panic("fixture") }) })
}

// 每份计划创建时都要带上「立即完成」的开关，漏了就会在点按钮时崩溃。
func TestEveryPlanHasHurry(t *testing.T) {
	_, files, _ := formalSources(t)
	n := 0
	for name, f := range files {
		if !strings.HasPrefix(name, "internal/cut/") {
			continue
		}
		ast.Inspect(f, func(node ast.Node) bool {
			lit, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if id, ok := lit.Type.(*ast.Ident); !ok || id.Name != "EditPlan" {
				return true
			}
			n++
			for _, el := range lit.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok && kv.Key.(*ast.Ident).Name == "hurry" {
					return true
				}
			}
			t.Errorf("%s 新建计划没有带 hurry", name)
			return true
		})
	}
	if n < 5 {
		t.Fatal("没有找全新建计划的地方", n)
	}
}
