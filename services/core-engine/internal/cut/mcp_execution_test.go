package cut

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestMCPManualExportOnly(t *testing.T) {
	for _, tool := range mcpTools() {
		if tool.Name == "export_video" {
			t.Fatal("MCP must not enqueue exports")
		}
	}
}
func TestMCPBatchOrdering(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10, 6)
	e.UpdateSettings(Settings{RequirePlanApproval: false, Cursors: 4, Pace: 1})
	var steps []*PlanStep
	for i := 0; i < 8; i++ {
		steps = append(steps, &PlanStep{Op: op("add_clip", map[string]any{"mediaId": []string{"ma", "mb"}[i%2]})})
	}
	plan, err := e.SubmitPlan(p.ID, "test", "batch", "", steps)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for plan.Status != "done" {
		if plan.Status == "failed" || time.Now().After(deadline) {
			t.Fatalf("plan status %s: %v", plan.Status, plan.Error)
		}
		time.Sleep(10 * time.Millisecond)
		plan, err = e.GetPlan(plan.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	saved, err := e.GetProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	clips := saved.MainTrack().Clips
	if len(clips) != len(steps) {
		t.Fatal("missing clips")
	}
	for i, step := range plan.Steps {
		if step.Cursor != i%4 || step.Result.ClipIDs[0] != clips[i].ID {
			t.Fatalf("unexpected cursor or append order at %d", i)
		}
	}
}

func TestMCPProgressBeforeCommit(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10, 6)
	before, _ := e.GetProject(p.ID)
	ch, unsub := e.Hub.Subscribe()
	defer unsub()
	ops := []Op{op("add_clip", map[string]any{"mediaId": "ma"}), op("add_clip", map[string]any{"mediaId": "mb"})}
	for _, stop := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, _, err := e.doMCPBatch(ctx, p.ID, Actor{Kind: "mcp", Name: "codex"}, "batch", ops)
			done <- err
		}()
		n := 0
		for {
			select {
			case raw := <-ch:
				var event Event
				if err := json.Unmarshal(raw, &event); err != nil {
					t.Fatal(err)
				}
				if event.Type != "mcp.step" {
					continue
				}
				n++
				if n == 1 {
					live, _ := e.GetProject(p.ID)
					if live.Rev != before.Rev {
						t.Fatal("batch was visible before commit")
					}
					if stop {
						cancel()
					}
				}
			case err := <-done:
				cancel()
				live, _ := e.GetProject(p.ID)
				if stop {
					if err != context.Canceled || live.Rev != before.Rev {
						t.Fatal("cancelled transaction changed project")
					}
				} else if err != nil || n != 2 || live.Rev != before.Rev+1 || len(live.MainTrack().Clips) != 2 {
					t.Fatalf("steps=%d err=%v", n, err)
				}
				goto next
			case <-time.After(3 * time.Second):
				cancel()
				t.Fatal("batch timeout")
			}
		}
	next:
	}
}
