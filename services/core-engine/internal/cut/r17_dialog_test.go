package cut

import (
	"context"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/cutjob"
	"testing"
	"time"
)

func TestR17Dialog(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10, 10)
	_, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "audio", Kind: "audio", Name: "test", Path: "/x/test.wav", DurationUs: 3 * Second, HasAudio: true}})
	if err != nil {
		t.Fatal(err)
	}
	p, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "seed", []Op{op("add_clip", map[string]any{"mediaId": "ma"}), op("add_clip", map[string]any{"mediaId": "mb"}), op("add_text", map[string]any{"text": "old"})})
	if err != nil {
		t.Fatal(err)
	}
	first, second, text := r[0].ClipIDs[0], r[1].ClipIDs[0], r[2].ClipIDs[0]
	v := .4
	actions := []cutjob.Action{
		{Kind: "volume", ClipID: first, Volume: &v},
		{Kind: "transition", ClipID: second, Transition: "dissolve", Duration: 300000},
		{Kind: "subtitle", ClipID: text, Text: "新字幕"},
		{Kind: "caption", Text: "添字幕", At: Second, Duration: Second},
		{Kind: "music", MediaID: "audio", At: 0, Duration: Second},
		{Kind: "sfx", MediaID: "audio", At: Second, Duration: Second},
		{Kind: "trim", ClipID: second, At: 18 * Second},
		{Kind: "split", ClipID: first, At: 5 * Second},
		{Kind: "move", ClipID: second, At: 0},
		{Kind: "delete", ClipID: text},
	}
	out := cutjob.Output{Project: p.ID, Rev: p.Rev, Task: "edit", Result: cutjob.Result{Feature: "cut.agent", Edit: &cutjob.Edit{Actions: actions}}}
	ch, off := e.Hub.Subscribe()
	defer off()
	for _, stop := range []bool{true, false} {
		start := time.Now()
		done := make(chan error, 1)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() { done <- e.commitPublishedContext(ctx, out) }()
		n := 0
		var batch string
		var elapsed time.Duration
		for {
			select {
			case raw := <-ch:
				var ev struct {
					Type string
					Data json.RawMessage
				}
				if json.Unmarshal(raw, &ev) != nil || ev.Type != "mcp.step" {
					continue
				}
				var step struct {
					Batch string
					Index int
				}
				if json.Unmarshal(ev.Data, &step) != nil || step.Index != n+1 {
					t.Fatal("out of order")
				}
				n++
				batch = step.Batch
				if n == 1 {
					elapsed = time.Since(start)
					if e.PausePlan(batch) != nil {
						t.Fatal("pause")
					}
					time.Sleep(260 * time.Millisecond)
					current, _ := e.GetProject(p.ID)
					if current.Rev != p.Rev {
						t.Fatal("early commit")
					}
					plan, _ := e.GetPlan(batch)
					if plan.Steps[1].Status != "waiting" {
						t.Fatal("advanced while paused")
					}
					if stop {
						err = e.StopPlan(batch)
					} else {
						err = e.ResumePlan(batch)
					}
					if err != nil {
						t.Fatal(err)
					}
				}
			case err := <-done:
				current, _ := e.GetProject(p.ID)
				if stop {
					if err != context.Canceled || n != 1 || current.Rev != p.Rev {
						t.Fatal("cancel", err, n)
					}
					goto next
				}
				t.Logf("first event %v / committed %v / steps %d", elapsed, time.Since(start), n)
				if err != nil || n != len(actions) || current.Rev != p.Rev+1 {
					t.Fatal(err, n)
				}
				if e.commitPublished(out) != nil {
					t.Fatal("retry")
				}
				nextTurn := cutjob.Output{Project: p.ID, Rev: current.Rev, Task: "second-edit", Result: cutjob.Result{Feature: "cut.agent", Edit: &cutjob.Edit{Actions: []cutjob.Action{{Kind: "caption", Text: "第二轮", Duration: Second}}}}}
				if err = e.commitPublished(nextTurn); err != nil {
					t.Fatal(err)
				}
				if _, _, err = e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
					t.Fatal(err)
				}
				if err = e.UndoPlan(batch, Actor{Kind: "ui"}); err != nil {
					t.Fatal(err)
				}
				restored, _ := e.GetProject(p.ID)
				if len(restored.MainTrack().Clips) != 2 || restored.MainTrack().Clips[0].DurationUs != 10*Second {
					t.Fatal("undo")
				}
				goto next
			case <-time.After(5 * time.Second):
				t.Fatal("timeout")
			}
		}
	next:
	}
}

func TestR17Replay(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	h := NewMCPServer(e)
	req := `{"jsonrpc":"2.0","id":77,"method":"tools/call","params":{"name":"add_clip","arguments":{"mediaId":"ma"}}}`
	_, sid := rpc(t, h, "", req, "")
	rpc(t, h, "", req, sid)
	got, _ := e.GetProject(p.ID)
	if len(got.MainTrack().Clips) != 1 {
		t.Fatal("replay")
	}
}
