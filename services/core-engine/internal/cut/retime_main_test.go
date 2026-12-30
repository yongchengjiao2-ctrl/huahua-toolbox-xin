package cut

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func retimeFixture(t *testing.T) (*Engine, *Project, []string) {
	t.Helper()
	e, p := twoDialogClips(t)
	e.DisableLinkage()
	ids := []string{p.MainTrack().Clips[0].ID, p.MainTrack().Clips[1].ID}
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "原声与跨镜字幕", []Op{
		mustOp("detach_audio", map[string]any{"clipIds": ids}),
		mustOp("set_captions", map[string]any{"exact": true, "cues": []CaptionCue{
			{StartUs: Second, DurationUs: 2 * Second, Text: "第一句"},
			{StartUs: 4 * Second, DurationUs: 2 * Second, Text: "跨镜头的第二句"},
			{StartUs: 7 * Second, DurationUs: Second, Text: "第三句"},
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return e, p, ids
}
func checkRetimeFixture(t *testing.T, p *Project) *Track {
	t.Helper()
	video := p.MainTrack().Clips
	if len(video) != 2 || video[1].StartUs != video[0].EndUs() {
		t.Fatal("gap or unexpected clip")
	}
	for _, c := range video {
		tr, voice, err := pairedDialogue(p, c)
		if err != nil || voice == nil || tr == nil || voice.Volume != 1 || c.Volume != 0 {
			t.Fatal("original audio drift or gain change")
		}
	}
	for _, tr := range p.Tracks {
		if tr.Kind == TrackText && len(tr.Clips) == 3 {
			return tr
		}
	}
	t.Fatal("missing subtitles")
	return nil
}
func TestRetimeMainCompanionsAndUndo(t *testing.T) {
	e, p, ids := retimeFixture(t)
	actor := Actor{Kind: "ui"}
	for _, tc := range []mainTiming{
		{ClipIDs: ids, Close: true, Speed: dialogNumber(2)},
		{ClipIDs: ids, Close: true, Speed: dialogNumber(.5)},
		{ClipIDs: ids, Close: true, Ramp: &SpeedRamp{Preset: "hero"}},
		{ClipIDs: ids, Close: true, Ramp: &SpeedRamp{Preset: "montage"}},
	} {
		now, _, err := e.Do(p.ID, actor, "整组变速", []Op{mustOp("retime_main", tc)})
		if err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
		track := checkRetimeFixture(t, now)
		if tc.Speed != nil {
			for i, c := range track.Clips {
				original := checkRetimeFixture(t, p).Clips[i]
				if c.StartUs != int64(float64(original.StartUs) / *tc.Speed) || c.DurationUs != int64(float64(original.DurationUs) / *tc.Speed) {
					t.Fatalf("cue %d not synchronized", i)
				}
			}
		} else {
			if track.Clips[1].StartUs >= now.MainTrack().Clips[0].EndUs() || track.Clips[1].EndUs() <= now.MainTrack().Clips[1].StartUs {
				t.Fatal("cross-cut caption lost")
			}
			for _, v := range now.MainTrack().Clips {
				if v.Ramp == nil {
					t.Fatal("no speed curve")
				}
			}
		}
		restored, _, err := e.Undo(p.ID, actor)
		if err != nil || !bytes.Equal(snapshot(&Project{Tracks: p.Tracks}), snapshot(&Project{Tracks: restored.Tracks})) {
			t.Fatal("undo did not restore voices and subtitles", err)
		}
	}
}
func TestRetimeMainLocksAreAtomic(t *testing.T) {
	e, p, ids := retimeFixture(t)
	actor := Actor{Kind: "ui"}
	for _, id := range []string{p.MainTrack().ID, checkRetimeFixture(t, p).ID, dialogueTracks(p)[0].ID} {
		locked, _, err := e.Do(p.ID, actor, "锁轨", []Op{mustOp("set_track", map[string]any{"trackId": id, "locked": true})})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = e.Do(p.ID, actor, "不能部分变速", []Op{mustOp("retime_main", mainTiming{ClipIDs: ids, Close: true, Speed: dialogNumber(2)})}); err == nil {
			t.Fatal("edited locked track")
		}
		after, _ := e.GetProject(p.ID)
		if !bytes.Equal(snapshot(after), snapshot(locked)) {
			t.Fatal("partial operation on locked track")
		}
		if _, _, err = e.Undo(p.ID, actor); err != nil {
			t.Fatal(err)
		}
	}
}
func TestRetimeMainLinkagePersistAndInspector(t *testing.T) {
	e, p, ids := retimeFixture(t)
	actor := Actor{Kind: "ui"}
	set := func(ops ...Op) *Project {
		next, _, err := e.Do(p.ID, actor, "修改主轨", ops)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	link := func(on bool) Op {
		return mustOp("set_track", map[string]any{"trackId": p.MainTrack().ID, "linkage": on})
	}
	persisted := func(on bool) {
		raw, err := os.ReadFile(filepath.Join(e.ProjectDir(p.ID), "project.json"))
		if err != nil {
			t.Fatal(err)
		}
		loaded := restore(raw)
		fixTrackPositions(loaded.Tracks)
		tr := loaded.MainTrack()
		if tr.magnetic() != on || tr.Free == on || tr.AutoJoin != on || tr.FreeOnly == on {
			t.Fatalf("opt-in not persisted: %+v", tr)
		}
	}
	if p.MainTrack().magnetic() {
		t.Fatal("legacy desktop should open with linkage off")
	}
	gapped := set(mustOp("retime_main", mainTiming{ClipIDs: ids, Speed: dialogNumber(2)}))
	if gapped.MainTrack().Clips[1].StartUs != 5*Second {
		t.Fatal("explicit keep position ignored")
	}
	joined := set(link(true))
	checkRetimeFixture(t, joined)
	persisted(true)
	next := set(mustOp("set_clip", map[string]any{"clipId": ids[0], "patch": map[string]any{"speed": 1}}))
	track := checkRetimeFixture(t, next)
	if next.MainTrack().Clips[1].StartUs != 5*Second || track.Clips[2].StartUs != 6*Second {
		t.Fatalf("inspector linkage drift %d, %d", next.MainTrack().Clips[1].StartUs, track.Clips[2].StartUs)
	}
	set(link(false))
	persisted(false)
}
