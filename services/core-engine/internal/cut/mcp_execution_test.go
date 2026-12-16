package cut

import (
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
