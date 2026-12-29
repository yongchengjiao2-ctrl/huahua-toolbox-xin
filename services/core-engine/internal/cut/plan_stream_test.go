package cut

import (
	"encoding/json"
	"testing"
	"time"
)

func TestStreamPlanCommittedTracks(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10, 6)
	e.UpdateSettings(Settings{RequirePlanApproval: true, Cursors: 2, Pace: 1})
	plan, err := e.SubmitPlan(p.ID, "test", "stream", "", []*PlanStep{
		{Op: op("add_clip", map[string]any{"mediaId": "ma"})},
		{Op: op("add_clip", map[string]any{"mediaId": "mb"})},
	})
	if err != nil {
		t.Fatal(err)
	}
	ch, cancel := e.Hub.Subscribe()
	defer cancel()
	initial, err := e.GetProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	rev := initial.Rev
	if err := e.ApprovePlan(plan.ID, 2, 1); err != nil {
		t.Fatal(err)
	}
	patches := 0
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("missing final plan event")
		case raw := <-ch:
			var ev struct {
				Type string
				Rev  int64
				Data json.RawMessage
			}
			if err := json.Unmarshal(raw, &ev); err != nil {
				t.Fatal(err)
			}
			switch ev.Type {
			case "plan.patch":
				var patch planPatch
				if err := json.Unmarshal(ev.Data, &patch); err != nil {
					t.Fatal(err)
				}
				patches++
				main := patch.Tracks[p.MainTrack().ID]
				if patch.Base != rev || ev.Rev != rev+1 || main == nil || len(main.Clips) != patches || len(patch.Tracks) != 1 {
					t.Fatalf("unexpected patch %s", raw)
				}
				rev = ev.Rev
			case "plan":
				var pl EditPlan
				if err := json.Unmarshal(ev.Data, &pl); err != nil {
					t.Fatal(err)
				}
				if pl.Status == "done" {
					if patches != 2 {
						t.Fatalf("already done with %d patches", patches)
					}
					return
				}
			}
		}
	}
}

// 边剪边导入素材：也给界面一份接得上的改动，不然版本断档，后面几段要等整份重读才一起出来。
func TestImportPatchKeepsChain(t *testing.T) {
	e := testEngine(t)
	p, err := e.CreateProject("边剪边导入", "original")
	if err != nil {
		t.Fatal(err)
	}
	ch, cancel := e.Hub.Subscribe()
	defer cancel()
	after, err := e.AddMedia(p.ID, Actor{Kind: "mcp"}, []*Media{{ID: "m_new", Path: "/x.mp4", Name: "x.mp4", Kind: "video", Width: 720, Height: 1280, DurationUs: Second, Folder: "外景"}})
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case <-time.After(3 * time.Second):
			t.Fatal("没有发改动")
		case raw := <-ch:
			var ev struct {
				Type string
				Rev  int64
				Data planPatch
			}
			if json.Unmarshal(raw, &ev) != nil || ev.Type != "plan.patch" {
				continue
			}
			b := ev.Data.Bin
			if ev.Data.Base != p.Rev || ev.Rev != after.Rev || len(ev.Data.Order) != len(after.Tracks) || b == nil || len(b.Media) != 1 || b.Folders[0] != "外景" || b.Width != after.Width || b.Height != after.Height {
				t.Fatalf("%s", raw)
			}
			return
		}
	}
}
