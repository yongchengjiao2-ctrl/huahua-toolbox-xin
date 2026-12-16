package cut

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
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
