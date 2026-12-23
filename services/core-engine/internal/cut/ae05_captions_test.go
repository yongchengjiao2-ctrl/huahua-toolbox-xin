package cut

import "testing"

// 新草稿自带一条空的「文本」轨，第一次写字幕要用它，不再多出一条空轨。
func TestCaptionsUseEmptyTextTrack(t *testing.T) {
	p := NewProject("字幕", "9:16")
	n := len(p.Tracks)
	for i := range 2 {
		op := mustOp("set_captions", map[string]any{"cues": []CaptionCue{{StartUs: int64(i) * 2 * Second, DurationUs: Second, Text: "你好"}}})
		if _, err := Apply(p, op); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.Tracks) != n || p.Tracks[0].Name != "字幕" || len(p.Tracks[0].Clips) != 2 {
		t.Fatalf("轨道数 %d→%d，第一条 %q 有 %d 句", n, len(p.Tracks), p.Tracks[0].Name, len(p.Tracks[0].Clips))
	}
}

// 走多光标执行（Agent 的计划都走这里）结果也一样。
func TestCaptionPlanUsesEmptyTextTrack(t *testing.T) {
	e := testEngine(t)
	p, err := e.CreateProject("字幕", "9:16")
	if err != nil {
		t.Fatal(err)
	}
	n := len(p.Tracks)
	op := mustOp("set_captions", map[string]any{"cues": []CaptionCue{{Text: "三年了", DurationUs: Second}, {Text: "你还知道回来", StartUs: 2 * Second, DurationUs: Second}}})
	plan, err := e.submitPlan(p.ID, "test", "字幕", "", []*PlanStep{{Label: "写字幕", Group: "字幕", Op: op}}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, pace := range []float64{50} {
		if err := e.ApprovePlan(plan.ID, 2, pace); err != nil {
			t.Fatal(err)
		}
	}
	if got := planEnded(t, e, plan.ID); got.Status != "done" {
		t.Fatal(got.Status, got.Error)
	}
	after, _ := e.GetProject(p.ID)
	for _, tr := range after.Tracks {
		t.Log(tr.Kind, tr.Name, len(tr.Clips))
	}
	if len(after.Tracks) != n {
		t.Fatalf("轨道数 %d→%d", n, len(after.Tracks))
	}
}
