package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func dialogNumber(v float64) *float64 { return &v }
func dialogPass(string)               {}
func twoDialogClips(t *testing.T) (*Engine, *Project) {
	t.Helper()
	e := testEngine(t)
	p := withMedia(t, e, 5, 5)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "fixture", []Op{
		op("add_clip", map[string]any{"mediaId": "ma"}),
		op("add_clip", map[string]any{"mediaId": "mb", "startUs": 5 * Second}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return e, p
}

func TestDialogPreciseTimingAndUndo(t *testing.T) {
	for _, tc := range []struct {
		cmd, kind                  string
		target                     int
		at                         int64
		rate                       *float64
		firstDuration, secondStart int64
		free                       bool
	}{
		{"第一段右侧裁到第3秒，其他片段不动", "trim", 0, 3 * Second, nil, 3 * Second, 5 * Second, true},
		{"裁到第3秒，自动合拢", "trim", 0, 3 * Second, nil, 3 * Second, 3 * Second, false},
		{"把第二段放到第7秒", "move", 1, 7 * Second, nil, 5 * Second, 7 * Second, true},
		{"只删除第一段，第二段起点不能改变", "delete", 0, 0, nil, 0, 5 * Second, true},
		{"删除第一段，首尾相接", "delete", 0, 0, nil, 0, 0, false},
		{"第一段2倍速，其他都不动", "speed", 0, 0, dialogNumber(2), 2500000, 5 * Second, true},
		{"第一段0.5倍速，主轨首尾相接，不留空隙", "speed", 0, 0, dialogNumber(.5), 10 * Second, 10 * Second, false},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			e, p := twoDialogClips(t)
			main := p.MainTrack()
			prev := timelineHash(p)
			target := main.Clips[tc.target].ID
			a := cutjob.Action{Kind: tc.kind, ClipID: target, At: tc.at, Rate: tc.rate}
			steps, note, err := e.planDialog(context.Background(), soundSession{}, p, cutjob.DialogTurn{Instruction: tc.cmd}, []cutjob.Action{a}, dialogPass)
			if err != nil {
				t.Fatal(err)
			}
			if tc.free != strings.Contains(note, "关闭主轨联动") {
				t.Fatalf("magnet notice %q", note)
			}
			if timelineHash(p) != prev {
				t.Fatal("preview mutated source")
			}
			plan, err := e.submitPlanAt(p.ID, "对话改片", "测试", "", steps, true, &p.Rev)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Status != "pending" {
				t.Fatal("applied without approval")
			}
			if err := e.ApprovePlan(plan.ID, 1, 10); err != nil {
				t.Fatal(err)
			}
			waitPlanDone(t, e, plan.ID)
			applied, err := e.GetProject(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			out := applied.MainTrack()
			last := out.Clips[len(out.Clips)-1]
			if last.ID != main.Clips[1].ID || last.StartUs != tc.secondStart || out.Free != tc.free {
				t.Fatalf("second %s at %d free=%t", last.ID, last.StartUs, out.Free)
			}
			if tc.firstDuration == 0 {
				if len(out.Clips) != 1 {
					t.Fatal("didn't delete")
				}
			} else if len(out.Clips) != 2 || out.Clips[0].DurationUs != tc.firstDuration {
				t.Fatal("wrong duration")
			}
			if err = e.UndoPlan(plan.ID, Actor{Kind: "ui"}); err != nil {
				t.Fatal(err)
			}
			undone, err := e.GetProject(p.ID)
			if err != nil || timelineHash(undone) != prev {
				t.Fatal("undo didn't restore track mode and timing", err)
			}
		})
	}
}

func TestDialogOverlapLockAndExplicitRipple(t *testing.T) {
	e, p := twoDialogClips(t)
	track := p.MainTrack()
	a, b := track.Clips[0].ID, track.Clips[1].ID
	run := func(cmd string, act cutjob.Action) ([]*PlanStep, error) {
		st, _, err := e.planDialog(context.Background(), soundSession{}, p, cutjob.DialogTurn{Instruction: cmd}, []cutjob.Action{act}, dialogPass)
		return st, err
	}
	if _, err := run("移到第2秒", cutjob.Action{Kind: "move", ClipID: b, At: 2 * Second}); err == nil {
		t.Error("overlap accepted")
	}
	if _, err := run("一半速度，后面的片段不动", cutjob.Action{Kind: "speed", ClipID: a, Rate: dialogNumber(.5)}); err == nil {
		t.Error("retime overlap accepted")
	}
	track.Locked = true
	if _, err := run("删除第一段", cutjob.Action{Kind: "delete", ClipID: a}); err == nil {
		t.Error("lock ignored")
	}
	track.Locked = false
	track.Free = true
	track.Clips[1].StartUs = 7 * Second
	steps, err := run("波纹删除第一段", cutjob.Action{Kind: "delete", ClipID: a})
	if err != nil {
		t.Fatal(err)
	}
	work := cloneProject(p)
	if _, err = dryRun(work, steps); err != nil {
		t.Fatal(err)
	}
	if work.MainTrack().Clips[0].StartUs != 2*Second {
		t.Fatal("ripple lost pre-existing gap")
	}
	steps, err = run("变速后首尾相接", cutjob.Action{Kind: "speed", Scope: "main", Rate: dialogNumber(2)})
	if err != nil {
		t.Fatal(err)
	}
	work = cloneProject(p)
	if _, err = dryRun(work, steps); err != nil {
		t.Fatal(err)
	}
	if work.MainTrack().Free || work.MainTrack().Clips[1].StartUs != 2500000 {
		t.Fatal("failed to close gap")
	}
}

func TestDialogAssembleWithReferences(t *testing.T) {
	e := testEngine(t)
	raw := withMedia(t, e, 5, 3)
	p, err := e.GetProject(raw.ID)
	if err != nil {
		t.Fatal(err)
	}
	turn := cutjob.DialogTurn{EditVersion: 2, Instruction: "自动排片，全部2倍速和轻度美颜", Bin: []cutjob.Source{{ID: "ma", Kind: "video", Duration: 5 * Second}, {ID: "mb", Kind: "video", Duration: 3 * Second}}}
	acts := []cutjob.Action{{Kind: "assemble", Scope: "all"}, {Kind: "speed", Scope: "main", Rate: dialogNumber(2)}, {Kind: "beauty", Scope: "main", Strength: dialogNumber(.28)}}
	if v := turn.ValidateActions(acts); v != cutjob.ActionOK {
		t.Fatalf("invalid %d", v)
	}
	steps, _, err := e.planDialog(context.Background(), soundSession{}, p, turn, acts, dialogPass)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		work := cloneProject(p)
		if _, err := dryRun(work, steps); err != nil {
			t.Fatal(err)
		}
		clips := work.MainTrack().Clips
		if len(clips) != 2 || clips[1].StartUs != 2500000 || work.DurationUs() != 4*Second || clips[0].Grade.Beauty != .28 || clips[1].Grade.Beauty != .28 {
			t.Fatal("assembled references did not resolve")
		}
	}
	if p.DurationUs() != 0 {
		t.Fatal("live project changed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err = e.planDialog(ctx, soundSession{}, p, turn, acts, dialogPass); !errors.Is(err, context.Canceled) {
		t.Fatal("not canceled")
	}
}

func TestDialogSplitSelectionAndCaptionMapping(t *testing.T) {
	e, p := twoDialogClips(t)
	a := p.MainTrack().Clips[0].ID
	turn := cutjob.DialogTurn{Instruction: "切开前段并给选中片段柔肤", Selected: []string{a}}
	acts := []cutjob.Action{{Kind: "split", ClipID: a, At: 3 * Second}, {Kind: "split", ClipID: a, At: Second}, {Kind: "beauty", Scope: "selected"}}
	steps, _, err := e.planDialog(context.Background(), soundSession{}, p, turn, acts, dialogPass)
	if err != nil {
		t.Fatal(err)
	}
	work := cloneProject(p)
	if _, err = dryRun(work, steps); err != nil {
		t.Fatal(err)
	}
	m := work.MainTrack()
	if len(m.Clips) != 4 || m.Clips[3].Grade != nil {
		t.Fatal("broadened selection")
	}
	want := map[string]bool{}
	for _, c := range m.Clips[:3] {
		if c.Grade == nil || c.Grade.Beauty == 0 {
			t.Fatal("split lost selection")
		}
		want[c.ID] = true
		if _, err = Apply(work, op("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"speed": 2}})); err != nil {
			t.Fatal(err)
		}
	}
	view := captionTimeline(work, want)
	if len(view.MainTrack().Clips) != 1 || len(work.MainTrack().Clips) != 4 {
		t.Fatal("incorrect speech mapping copy")
	}
	cues := timedCues(view, []timedSeg{{Segment: cutjob.Segment{Start: 400000, End: 4400000, MediaID: "ma", Text: "A sentence across two cuts."}}}, work.DurationUs())
	if len(cues) != 1 || cues[0].StartUs != 200000 || cues[0].DurationUs != 2*Second {
		t.Fatalf("wrong 2x captions: %+v", cues)
	}
}
func TestDialogDedupAndGrade(t *testing.T) {
	sig := func(s string) map[string]bool { return speechShingles([]SpeechSeg{{Text: s}}) }
	known := "A quiet room in the garden. We used to meet here when it snowed."
	seen := []map[string]bool{sig(known)}
	if !coveredTake(seen, sig(strings.ToUpper(known))) || coveredTake(seen, sig(known+" A much longer different ending.")) || coveredTake(seen, sig("We used to meet")) || coveredTake(seen, nil) {
		t.Fatal("unsafe repeated take selection")
	}
	grade := func(level uint8) map[string]float64 {
		return measuredGrade(bytes.Repeat([]byte{level, level, level}, 128), .8)
	}
	if grade(32)["exposure"] <= 0 || grade(220)["exposure"] >= 0 || grade(0)["exposure"] != 0 {
		t.Fatal("exposure not adaptive")
	}
}
func TestDialogBilingualWrapKeepsSpeechBoundaries(t *testing.T) {
	_, p := twoDialogClips(t)
	rows := []BilingualCue{{0, 1310000, "Who told you to open the door to the garden?", "你怎么能这样开门？"}, {1400000, 800000, "Take care.", "保重。"}}
	_, err := Apply(p, op("set_bilingual_captions", map[string]any{"exact": true, "wrap": true, "cues": rows}))
	if err != nil {
		t.Fatal(err)
	}
	a, b := p.Tracks[0], p.Tracks[1]
	if len(a.Clips) != 2 || len(b.Clips) != 2 || !strings.Contains(a.Clips[0].Text, "\n") || b.Clips[0].Text != rows[0].ZH {
		t.Fatal("split the Chinese sentence")
	}
	for i, row := range rows {
		for _, c := range []*Clip{a.Clips[i], b.Clips[i]} {
			if c.StartUs != row.StartUs || c.DurationUs != row.DurationUs {
				t.Fatal("lost speech timing")
			}
			for _, part := range strings.Split(c.Text, "\n") {
				if textEm(part)*c.Style.Size*float64(p.Height) > float64(p.Width)*.861 {
					t.Error("too wide")
				}
			}
		}
	}
	if b.Clips[0].Transform.Y != b.Clips[1].Transform.Y || a.Clips[0].Transform.Y <= a.Clips[1].Transform.Y {
		t.Fatal("overlapping lines")
	}
}

func TestDialogExportRechecksAccessAndRevision(t *testing.T) {
	e, p := twoDialogClips(t)
	var allowed atomic.Bool
	var checks atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/cut/dialog" {
			t.Error("approval should only check availability")
			w.WriteHeader(405)
			return
		}
		checks.Add(1)
		fmt.Fprintf(w, `{"ready":%t}`, allowed.Load())
	}))
	defer s.Close()
	switchUser := func(user string) soundSession {
		b, _ := json.Marshal(map[string]any{"mode": "remote", "url": s.URL, "token": "dialog-fixture", "user": map[string]string{"username": user}})
		if err := os.WriteFile(e.AI.toolboxSessionPath(), b, 0600); err != nil {
			t.Fatal(err)
		}
		l, err := e.AI.currentDialogLogin()
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	login := switchUser("owner")
	propose := func() *EditPlan {
		plan, err := e.submitPlanAt(p.ID, "对话改片", "确认导出", "", []*PlanStep{{Op: op(opExport, ExportOptions{Format: "mp4", Resolution: "source"})}}, true, &p.Rev, func(plan *EditPlan) { plan.DialogExport = true; plan.dialogOwner = login.owner() })
		if err != nil || plan.Status != "pending" || !plan.NeedsApproval || len(e.Export.List()) != 0 {
			t.Fatal(plan, err)
		}
		return plan
	}
	first := propose()
	if err := e.ApprovePlan(first.ID, 1, 10); err == nil || checks.Load() != 1 {
		t.Fatal("approval despite disabled mode")
	}
	allowed.Store(true)
	switchUser("other")
	if err := e.ApprovePlan(first.ID, 1, 10); err == nil || checks.Load() != 1 {
		t.Fatal("another identity could approve")
	}
	switchUser("owner")
	if err := e.DiscardPlan(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.ApprovePlan(first.ID, 1, 10); err == nil {
		t.Fatal("canceled plan started export")
	}
	second := propose()
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "revision", []Op{op("set_clip", map[string]any{"clipId": p.MainTrack().Clips[0].ID, "patch": map[string]any{"volume": .4}})}); err != nil {
		t.Fatal(err)
	}
	if err := e.ApprovePlan(second.ID, 1, 10); err == nil || len(e.Export.List()) != 0 {
		t.Fatal("started export for stale plan")
	}
}

func TestDialogSkinFilterPreservesBackgroundAndAlpha(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("requires ffmpeg")
	}
	const w, h = 96, 48
	raw := make([]byte, 4*w*h)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			noise := byte(((x + y) % 2) * 10)
			rgba := []byte{190 + noise, 132 + noise, 109 + noise, 255}
			if x >= w/2 {
				rgba = []byte{35 + noise, 88 + noise, 191 + noise, 137}
			}
			copy(raw[i:], rgba)
		}
	}
	g := &graph{}
	chain := skinFilters(g, []string{"[0:v]null"}, w, h, .7)
	g.add(strings.Join(chain, ",") + "[v]")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-nostdin", "-v", "error", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", "96x48", "-i", "pipe:0", "-filter_complex", g.String(), "-map", "[v]", "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	c.Stdin = bytes.NewReader(raw)
	got, err := c.Output()
	if err != nil || len(got) != len(raw) {
		t.Fatalf("skin filter: %v bytes %d", err, len(got))
	}
	changed := 0
	for y := 2; y < h-2; y++ {
		for x := 2; x < w-2; x++ {
			i := (y*w + x) * 4
			if got[i+3] != raw[i+3] {
				t.Fatal("alpha changed")
			}
			if x > w/2+2 && !bytes.Equal(got[i:i+3], raw[i:i+3]) {
				t.Fatal("blue background altered")
			}
			if x < w/2-2 && got[i] != raw[i] {
				changed++
			}
		}
	}
	if changed < 500 {
		t.Fatal("no measurable softening in the skin region")
	}
}
