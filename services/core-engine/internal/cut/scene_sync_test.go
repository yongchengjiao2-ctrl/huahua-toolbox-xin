package cut

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestSceneSync(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg")
	}
	tmp := t.TempDir()
	vid, voice := filepath.Join(tmp, "test.mp4"), filepath.Join(tmp, "01_英文原声.wav")
	synth(t, e, vid, "-f", "lavfi", "-i", "color=c=red:s=160x120:r=25:d=1", "-f", "lavfi", "-i", "color=c=blue:s=160x120:r=25:d=1", "-filter_complex", "[0:v][1:v]concat=n=2:v=1[v]", "-map", "[v]", "-c:v", "libx264", "-preset", "ultrafast")
	synth(t, e, voice, "-f", "lavfi", "-i", "sine=frequency=440:duration=2")
	p, _ := e.CreateProject("sync", "original")
	e.UpdateSettings(Settings{RequirePlanApproval: true})
	ui := Actor{Kind: "ui"}
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, ui, []string{vid, voice})
	if err != nil || len(added) != 2 {
		t.Fatalf("import: %v", err)
	}
	var audioID string
	for _, tr := range p.Tracks {
		if tr.Kind == TrackAudio {
			audioID = tr.ID
		}
	}
	for _, m := range added {
		track := audioID
		if m.Kind == "video" {
			track = p.MainTrack().ID
		}
		p, _, err = e.Do(p.ID, ui, "", []Op{mustOp("add_clip", map[string]any{"mediaId": m.ID, "trackId": track})})
		if err != nil {
			t.Fatal(err)
		}
	}
	result, err := runScenes(e, &AITask{ProjectID: p.ID, Input: json.RawMessage("{}")}, func(float64) {})
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		PlanID          string
		Cuts, AudioCuts int
	}
	if json.Unmarshal(result, &r) != nil || r.Cuts != 1 || r.AudioCuts != 1 {
		t.Fatal(string(result))
	}
	pl, _ := e.GetPlan(r.PlanID)
	for _, s := range pl.Steps {
		if _, err := Apply(p, s.Op); err != nil {
			t.Fatal(err)
		}
	}
	for _, tr := range []*Track{p.MainTrack(), p.FindTrack(audioID)} {
		if len(tr.Clips) != 2 || tr.Clips[1].StartUs != Second || tr.Clips[1].InUs != Second || tr.Clips[1].EndUs() != 2*Second {
			t.Fatal(tr.Clips)
		}
	}
}
func TestSceneSyncExisting(t *testing.T) {
	left, right := &Clip{ID: "l", DurationUs: Second}, &Clip{ID: "r", StartUs: Second, DurationUs: Second}
	p := &Project{Tracks: []*Track{{Main: true, Clips: []*Clip{left, right}}}}
	for _, a := range []*Track{{AudioRole: "dialogue"}, {AudioRole: "music"}, {AudioRole: "dialogue", Locked: true}} {
		a.Kind = TrackAudio
		a.Clips = []*Clip{{ID: "audio", DurationUs: 2 * Second}}
		p.Tracks = append(p.Tracks, a)
	}
	if n := len(dialogueSteps(p, []*Clip{left, right}, nil)); n != 1 {
		t.Fatalf("expected one split, got %d", n)
	}
	c := &Clip{StartUs: Second, DurationUs: 2 * Second, Speed: 2, Reversed: true}
	if scenePosition(c, Second) != 2500000 {
		t.Fatal("reverse")
	}
}

func TestVoiceSplitUndoAndPlan(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 3, 2)
	ui := Actor{Kind: "ui"}
	_, err := e.AddMedia(p.ID, ui, []*Media{{ID: "voice", Name: "01_英文原声.wav", Path: "/x/voice.wav", Kind: "audio", DurationUs: 5 * Second}})
	if err != nil {
		t.Fatal(err)
	}
	var tid string
	for _, tr := range p.Tracks {
		if tr.Kind == TrackAudio {
			tid = tr.ID
			break
		}
	}
	_, _, err = e.Do(p.ID, ui, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"}), op("add_clip", map[string]any{"mediaId": "mb"})})
	if err != nil {
		t.Fatal(err)
	}
	add := op("add_clip", map[string]any{"mediaId": "voice", "trackId": tid})
	check := func() {
		got, err := e.GetProject(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		a := got.FindTrack(tid).Clips
		if len(a) != 2 || a[0].EndUs() != 3*Second || a[1].InUs != 3*Second || a[1].EndUs() != 5*Second {
			t.Fatalf("wrong split %+v", a)
		}
		if _, _, err = e.Do(p.ID, ui, "", []Op{op("split_voice", map[string]any{})}); err == nil {
			t.Fatal("redundant undo history")
		}
		prev, _, err := e.Undo(p.ID, ui)
		if err != nil || len(prev.FindTrack(tid).Clips) != 0 || len(prev.MainTrack().Clips) != 2 {
			t.Fatalf("undo %v", err)
		}
	}
	if _, _, err = e.Do(p.ID, ui, "", []Op{add}); err != nil {
		t.Fatal(err)
	}
	check()
	e.UpdateSettings(Settings{RequirePlanApproval: true})
	pl, err := e.SubmitPlan(p.ID, "test", "voice", "", []*PlanStep{{Op: add}})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.ApprovePlan(pl.ID, 1, 5); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); time.Since(start) < 4*time.Second; time.Sleep(5 * time.Millisecond) {
		plan, _ := e.GetPlan(pl.ID)
		if plan.Status == "done" {
			check()
			return
		}
	}
	t.Fatal("timeout")
}

func TestVoiceSplitProtection(t *testing.T) {
	main := &Track{ID: "v", Main: true, Clips: []*Clip{{ID: "l", DurationUs: Second}, {ID: "r", StartUs: Second, DurationUs: Second}}}
	p := &Project{Tracks: []*Track{main}}
	for _, track := range []*Track{{ID: "a", Name: "English"}, {ID: "b", Name: "英文原声配乐"}, {ID: "c", Name: "英文", Locked: true}, {ID: "d", Name: "英文", AudioRole: "sfx"}, {ID: "e", Name: "voice"}} {
		track.Kind = TrackAudio
		track.Clips = []*Clip{{ID: track.ID, Kind: "audio", MediaID: "voice", Speed: 1, StartUs: Second / 2, InUs: Second, DurationUs: Second}}
		p.Tracks = append(p.Tracks, track)
	}
	r, err := Apply(p, op("split_voice", map[string]any{}))
	if err != nil || len(r.ClipIDs) != 1 || p.FindTrack("a").Clips[1].InUs != Second+Second/2 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Apply(p, op("split_voice", map[string]any{"clipIds": []string{"b", "c", "d", "e"}}))
	if err != nil || len(r.ClipIDs) != 1 || len(p.FindTrack("e").Clips) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
}
