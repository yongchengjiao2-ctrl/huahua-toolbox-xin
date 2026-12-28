package cut

import (
	"context"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestR17Rough(t *testing.T) {
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	t.Setenv("HUAHUA_CUT_CLOUD_TOKEN", "fixture")
	e := openTestEngine(t)
	p, err := e.CreateProjectWith(ProjectOptions{Name: "fixture", Script: "三色画面"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	video := filepath.Join(t.TempDir(), "colors.mp4")
	synth(t, e, video, "-f", "lavfi", "-i", "color=red:s=160x120:r=25:d=2", "-f", "lavfi", "-i", "color=green:s=160x120:r=25:d=2", "-f", "lavfi", "-i", "color=blue:s=160x120:r=25:d=2", "-filter_complex", "[0][1][2]concat=n=3:v=1:a=0", "-c:v", "libx264", "-pix_fmt", "yuv420p")
	second := filepath.Join(t.TempDir(), "other.mp4")
	data, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(second, data, 0600); err != nil {
		t.Fatal(err)
	}
	p, err = e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "a", Kind: "video", Path: video, DurationUs: 6 * Second}, {ID: "b", Kind: "video", Path: second, DurationUs: 6 * Second}})
	if err != nil {
		t.Fatal(err)
	}
	features := []string{"cut.vision", "cut.copywrite"}
	h := e.AI
	h.mu.Lock()
	c := h.releaseLocked()
	c.data = &catalog.ClientRelease{AppID: "cut", Schema: 1, Revision: 2, Plans: []catalog.ClientPlan{{FeatureID: "cut.copywrite", PlanID: "rough", Hash: "v", Rates: []catalog.PublicRate{{FeatureID: features[0]}, {FeatureID: features[1]}}}}}
	c.gatewayReady = true
	h.cloudUser = &CloudUser{ID: "local"}
	h.catalog = &AICatalog{}
	h.mu.Unlock()
	turn := &agentTurn{Hash: "v", Project: p.ID, Rev: p.Rev, Owner: "local", Instruction: "先蓝后红", FrameRanges: []cutjob.FrameRange{{MediaID: "a", Start: 0, End: Second, Count: 2}}}
	in, err := e.turnInput(ctx, p, features, turn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(in.Script, "先蓝后红") || !strings.Contains(in.Script, p.Script) || p.Script != "三色画面" || len(in.Frames) != 8 || !in.ValidFrames() {
		t.Fatal(in.FrameRefs, in.Script)
	}
	t.Log(in.FrameRefs)
	for i, v := range []int64{260000, 760000, 1000000, 3000000, 5000000, 1000000, 3000000, 5000000} {
		if d := in.FrameRefs[i].At - v; d > 20000 || d < -20000 {
			t.Fatal(i, d)
		}
	}
	replay, err := e.turnInput(ctx, p, features, turn)
	if err != nil || cutjob.Hash(replay) != cutjob.Hash(in) {
		t.Fatal("unstable quote", err)
	}
	turn.FrameRanges[0].End = 7 * Second
	if _, err = e.turnInput(ctx, p, features, turn); err == nil {
		t.Fatal("invalid request")
	}
	out := cutjob.Output{Task: "r", Project: p.ID, Rev: p.Rev, Result: cutjob.Result{Feature: "cut.copywrite", Edit: &cutjob.Edit{Cuts: []cutjob.Cut{{MediaID: "a", In: 4 * Second, Duration: 2 * Second, Caption: "蓝"}, {MediaID: "b", Duration: Second, Caption: "红"}}}}}
	out.Result.Edit.Cuts[1].Sound = "木门"
	if !out.Result.AddRoughSound(cutjob.Result{Feature: "cut.tts", Audio: testWAV(2.5)}, 0) || !out.Result.AddRoughSound(cutjob.Result{Feature: "cut.sfx.text", Audio: testWAV(1.25)}, 2*Second) {
		t.Fatal("audio cues")
	}
	preview := httptest.NewRecorder()
	writePreview(preview, out)
	var check struct {
		AudioTracks []cutjob.RoughAudio
		Digest      string
	}
	if json.Unmarshal(preview.Body.Bytes(), &check) != nil || check.Digest != cutjob.Hash(out) || len(check.AudioTracks) != 2 || check.AudioTracks[1].Start != 2*Second || check.AudioTracks[1].Duration != Second || cutjob.WAVDuration(check.AudioTracks[1].Audio) != 1250000 {
		t.Fatal("bad preview")
	}
	bad := out
	bad.Result.AudioTracks = append([]cutjob.RoughAudio(nil), out.Result.AudioTracks...)
	bad.Result.AudioTracks[1].Start = 0
	if e.commitPublished(bad) == nil {
		t.Fatal("accepted invalid cue")
	}
	if files, _ := filepath.Glob(filepath.Join(e.ProjectDir(p.ID), "generated", "rough-*.wav")); len(files) != 0 {
		t.Fatal("leaked files")
	}
	for i := 0; i < 2; i++ {
		if err = e.commitPublished(out); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.GetProject(p.ID)
	if err != nil || got.DurationUs() != 3*Second || len(got.MainTrack().Clips) != 2 || got.MainTrack().Clips[0].InUs != 4*Second {
		t.Fatal(err)
	}
	captions := 0
	audio := 0
	for _, track := range got.Tracks {
		for _, clip := range track.Clips {
			if clip.Kind == "audio" {
				m := got.FindMedia(clip.MediaID)
				data, err := os.ReadFile(m.Path)
				if err != nil || cutjob.WAVDuration(data) != m.DurationUs {
					t.Fatal("bad audio")
				}
				if clip.StartUs == 0 && clip.DurationUs == 2500000 || clip.StartUs == 2*Second && clip.DurationUs == Second {
					audio++
				}
			}
			if clip.Text == "蓝" && clip.StartUs == 0 || clip.Text == "红" && clip.StartUs == 2*Second {
				captions++
			}
		}
	}
	if audio != 2 {
		t.Fatal("missing audio")
	}
	if captions != 2 {
		t.Fatal("missing captions")
	}
	cancel()
	if _, err = e.publishedInput(ctx, p, features); err == nil {
		t.Fatal("cancel ignored")
	}
}
