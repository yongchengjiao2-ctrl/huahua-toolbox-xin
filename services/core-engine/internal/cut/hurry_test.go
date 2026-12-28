package cut

import (
	"encoding/json"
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
