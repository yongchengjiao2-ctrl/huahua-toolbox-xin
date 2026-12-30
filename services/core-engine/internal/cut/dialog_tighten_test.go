package cut

import (
	"context"
	"huahua-toolbox/core-engine/internal/cutjob"
	"strings"
	"testing"
)

func TestDesktopLinkageDisabled(t *testing.T) {
	e, base := twoDialogClips(t)
	e.DisableLinkage()
	p, err := e.GetProject(base.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := p.MainTrack()
	if !m.FreeOnly || !m.Free || m.magnetic() {
		t.Fatal("old draft remained magnetic")
	}
	if _, err = Apply(p, op("set_track", map[string]any{"trackId": m.ID, "free": false})); err == nil {
		t.Fatal("unexpected enable")
	}
	for _, cmd := range []string{"删除第一段，波纹删除", "只删除第一段并合拢", "剪掉第一段"} {
		steps, _, err := e.planDialog(context.Background(), soundSession{}, p, cutjob.DialogTurn{Instruction: cmd}, []cutjob.Action{{Kind: "delete", ClipID: m.Clips[0].ID}}, dialogPass)
		if err != nil || len(steps) != 1 || steps[0].Op.Type != "delete_clips" {
			t.Fatal(steps, err)
		}
	}
	r, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "delete", []Op{op("delete_clips", map[string]any{"clipIds": []string{m.Clips[0].ID}, "ripple": true})})
	if err != nil || r.MainTrack().Clips[0].StartUs != 5*Second {
		t.Fatal("unexpected ripple", err)
	}
	out, _, err := e.Undo(p.ID, Actor{Kind: "ui"})
	if err != nil || !out.MainTrack().FreeOnly || out.MainTrack().magnetic() {
		t.Fatal("undo enabled packing", err)
	}
}

func TestDesktopJoinSpeedUsesPositions(t *testing.T) {
	for _, rate := range []float64{.5, 2, .95} {
		e, base := twoDialogClips(t)
		e.DisableLinkage()
		p, _ := e.GetProject(base.ID)
		prev := timelineHash(p)
		steps, _, err := e.planDialog(context.Background(), soundSession{}, p, cutjob.DialogTurn{Instruction: "主轨变速，首尾相接，不留空隙"}, []cutjob.Action{{Kind: "speed", Scope: "main", Rate: &rate}}, dialogPass)
		if err != nil || len(steps) != 1 || steps[0].Op.Type != "retime_main" {
			t.Fatal(err, len(steps))
		}
		if prev != timelineHash(p) {
			t.Fatal("preview mutated source")
		}
		for _, s := range steps {
			if s.Op.Type == "set_track" {
				t.Fatal("must not toggle packing")
			}
		}
		plan, err := e.submitPlanAt(p.ID, "对话改片", "测试", "", steps, true, &p.Rev)
		if err != nil {
			t.Fatal(err)
		}
		if err = e.ApprovePlan(plan.ID, 6, 10); err != nil {
			t.Fatal(err)
		}
		waitPlanDone(t, e, plan.ID)
		applied, _ := e.GetProject(p.ID)
		m := applied.MainTrack()
		if !m.FreeOnly || len(m.Clips) != 2 || m.Clips[0].EndUs() != m.Clips[1].StartUs || m.Clips[1].Speed != rate {
			t.Fatal("not joined")
		}
		if err = e.UndoPlan(plan.ID, Actor{Kind: "ui"}); err != nil {
			t.Fatal(err)
		}
		out, _ := e.GetProject(p.ID)
		if timelineHash(out) != prev {
			t.Fatal("undo mismatch")
		}
	}
}

func TestPaceProtectsAudioAndCaptions(t *testing.T) {
	e, p := twoDialogClips(t)
	e.DisableLinkage()
	p, _ = e.GetProject(p.ID)
	main := p.MainTrack()
	dialog := &Track{ID: "dialog", Kind: TrackAudio, AudioRole: "dialogue"}
	var shots []paceShot
	for _, c := range main.Clips {
		a := cloneClip(c)
		a.Kind = "audio"
		dialog.Clips = append(dialog.Clips, a)
		shots = append(shots, paceShot{clip: c, at: c.StartUs, end: c.EndUs(), head: 500000, tail: 500000})
	}
	p.Tracks = append(p.Tracks, dialog)
	for _, id := range []string{"zh", "en"} {
		p.Tracks = append(p.Tracks, &Track{ID: "text_" + id, Kind: "text", Clips: []*Clip{{ID: id, Kind: "text", Text: id, StartUs: 4 * Second, DurationUs: 2 * Second}}})
	}
	work := cloneProject(p)
	d := &dialogDraft{p: p, refs: map[string]string{}}
	if err := d.tightenShots(main, shots); err != nil {
		t.Fatal(err)
	}
	if len(d.steps) == 0 || !strings.Contains(d.notes[0], "精简") {
		t.Fatal(d.notes)
	}
	if _, _, err := layoutPlan(work, d.steps, map[string]*OpResult{}); err != nil {
		t.Fatal(err)
	}
	for i, v := range main.Clips {
		a := dialog.Clips[i]
		if !matchDetached(a, v) {
			t.Fatal("detached speech timing mismatch")
		}
	}
	if shots[0].tail != 0 || shots[1].head != 0 {
		t.Fatal("cut through bilingual cue")
	}
	for _, id := range []string{"zh", "en"} {
		_, _, c := p.FindClip(id)
		if c.StartUs != 4*Second-shots[0].head || c.DurationUs != 2*Second {
			t.Fatal("cue drift")
		}
	}
	if main.magnetic() || main.Clips[1].StartUs != main.Clips[0].EndUs() {
		t.Fatal("unexpected gap or packing")
	}
}

func TestPaceEvidence(t *testing.T) {
	s := paceEvidence{motion: make([]float64, 20), levels: make([]float64, 100), hasAudio: true}
	for i := 20; i < 80; i++ {
		s.levels[i] = 0.2
	}
	start, end, silent := s.edges()
	if start != 240000 || end != 240000 || silent {
		t.Fatal(start, end, silent)
	}
	s.motion[0] = 12
	s.motion[19] = 12
	if l, r, _ := s.edges(); l != 0 || r != 0 {
		t.Fatal("action at edges")
	}
	s.levels = nil
	if l, r, zero := s.edges(); l != 0 || r != 0 || zero {
		t.Fatal("missing original audio")
	}
}

func TestRepeatedTakePreservesAlternateEdits(t *testing.T) {
	a := Clip{ID: "a", Kind: "video", MediaID: "source", StartUs: 12 * Second, InUs: 2 * Second, DurationUs: Second, Speed: 1, Volume: 1}
	b := a
	b.ID, b.StartUs = "b", a.EndUs()
	if !repeatedTake(&a, &b) {
		t.Fatal("identical adjacent clip was missed")
	}
	for _, change := range []func(*Clip){
		func(c *Clip) { c.Transform.X += 15 },
		func(c *Clip) { c.Volume = 0 },
		func(c *Clip) { c.Effects = []string{"blur"} },
		func(c *Clip) { c.InUs++ },
		func(c *Clip) { c.Grade = &Grade{} },
		func(c *Clip) { c.FadeInUs = 123400 },
	} {
		alt := b
		change(&alt)
		if repeatedTake(&a, &alt) {
			t.Fatal("alternate edit detected as a duplicate")
		}
	}
	if a.ID != "a" || b.ID != "b" || b.StartUs != a.EndUs() {
		t.Fatal("comparison mutated project")
	}
}
