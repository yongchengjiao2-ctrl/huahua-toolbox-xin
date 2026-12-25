package cut

import (
	"encoding/json"
	"testing"
)

func echoProject(t *testing.T) (*Engine, string, string) {
	e := testEngine(t)
	p := withMedia(t, e, 20, 20)
	return e, p.ID, p.MainTrack().ID
}

func pair(t *testing.T, p *Project) (video, audio *Clip) {
	t.Helper()
	for _, tr := range p.Tracks {
		for _, c := range tr.Clips {
			if c.Kind == "video" {
				video = c
			}
			if c.Kind == "audio" {
				audio = c
			}
		}
	}
	if video == nil || audio == nil {
		t.Fatal("应当各有一段画面和声音")
	}
	return
}

// 用户工程「666」：外接工具先放视频，再把同一素材当声音放一份，两份一起响。
func TestEchoMutedOnPlace(t *testing.T) {
	v := op("add_clip", map[string]any{"mediaId": "ma", "inUs": Second, "durationUs": 5 * Second, "startUs": 0})
	a := op("add_clip", map[string]any{"mediaId": "ma", "inUs": Second, "durationUs": 5 * Second, "startUs": 0, "asAudio": true})
	for name, ops := range map[string][]Op{"先画面": {v, a}, "先声音": {a, v}} {
		t.Run(name, func(t *testing.T) {
			e, id, _ := echoProject(t)
			before, _ := e.GetProject(id)
			p, res, err := e.Do(id, Actor{Kind: "mcp"}, "", ops)
			if err != nil {
				t.Fatal(err)
			}
			video, audio := pair(t, p)
			if audible(video) || !audible(audio) || res[1].Info == "" {
				t.Fatalf("画面应静音、声音轨应保留：%v %v %q", video.Volume, audio.Volume, res[1].Info)
			}
			if p, _, err = e.Undo(id, Actor{Kind: "ui"}); err != nil || len(p.Tracks) != len(before.Tracks) || p.DurationUs() != 0 {
				t.Fatal("应一步撤销", err)
			}
		})
	}
}

// 分两次提交、按计划执行，结果一样。
func TestEchoMutedAcrossEditsAndPlan(t *testing.T) {
	e, id, _ := echoProject(t)
	e.Settings.Pace, e.Settings.RequirePlanApproval = 50, false
	steps := []*PlanStep{
		{Label: "画面", Op: op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 4 * Second})},
		{Label: "画面", Op: op("add_clip", map[string]any{"mediaId": "ma", "inUs": 6 * Second, "durationUs": 4 * Second})},
		{Label: "声音", Op: op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 4 * Second, "startUs": 0, "asAudio": true})},
		{Label: "声音", Op: op("add_clip", map[string]any{"mediaId": "ma", "inUs": 6 * Second, "durationUs": 4 * Second, "startUs": 4 * Second, "asAudio": true})},
	}
	plan, err := e.submitPlan(id, "test", "两路", "", steps, false)
	if err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	p, _ := e.GetProject(id)
	for _, c := range p.MainTrack().Clips {
		if audible(c) {
			t.Fatal("计划执行后画面仍有声音")
		}
	}
	if len(echoes(p)) != 0 {
		t.Fatal("仍有重复")
	}
}

func TestEchoLeavesOthersAlone(t *testing.T) {
	video := map[string]any{"mediaId": "ma", "inUs": Second, "durationUs": 5 * Second, "startUs": 0}
	for name, a := range map[string]map[string]any{
		"别的素材":   {"mediaId": "mb", "inUs": Second, "durationUs": 5 * Second, "startUs": 0, "asAudio": true},
		"素材另一处":  {"mediaId": "ma", "inUs": 8 * Second, "durationUs": 5 * Second, "startUs": 0, "asAudio": true},
		"错开的回声":  {"mediaId": "ma", "inUs": Second, "durationUs": 5 * Second, "startUs": 200_000, "asAudio": true},
		"时间上不重叠": {"mediaId": "ma", "inUs": 6 * Second, "durationUs": 5 * Second, "startUs": 5 * Second, "asAudio": true},
	} {
		t.Run(name, func(t *testing.T) {
			e, id, _ := echoProject(t)
			p, _, err := e.Do(id, Actor{Kind: "ui"}, "", []Op{op("add_clip", video), op("add_clip", a)})
			if err != nil {
				t.Fatal(err)
			}
			if v, _ := pair(t, p); v.Volume != 1 || len(v.Keyframes) != 0 {
				t.Fatal("误静音了")
			}
		})
	}
}

// 声音只盖住中间一段：其余地方的原声要留着；盖全了就整段静音。
func TestEchoPartial(t *testing.T) {
	e, id, _ := echoProject(t)
	add := func(at, dur int64) Op {
		return op("add_clip", map[string]any{"mediaId": "ma", "inUs": at, "durationUs": dur, "startUs": at, "asAudio": true})
	}
	p, _, err := e.Do(id, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 10 * Second}), add(2*Second, 3*Second)})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := pair(t, p)
	for at, want := range map[int64]float64{0: 1, 1900_000: 1, 2 * Second: 0, 3 * Second: 0, 4900_000: 0, 5_100_000: 1, 9 * Second: 1} {
		if got := AnimValue(v, "volume", at); got != want {
			t.Errorf("%.1f 秒音量 %v，应为 %v", float64(at)/1e6, got, want)
		}
	}
	p, _, err = e.Do(id, Actor{Kind: "ui"}, "", []Op{add(0, 2*Second), add(5*Second, 5*Second)})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ = pair(t, p); v.Volume != 0 || hasKeys(v, "volume") {
		t.Fatalf("盖全了应整段静音：%v %v", v.Volume, v.Keyframes)
	}
}

// 用户自己的音量关键帧和缓动，在没有重复的地方保持原样。
func TestEchoKeepsVolumeCurve(t *testing.T) {
	c := &Clip{ID: "v", Kind: "video", DurationUs: 10 * Second, Speed: 1, Volume: 1, Keyframes: []Keyframe{
		{AtUs: 0, Property: "volume", Value: 0.2, Ease: "inout"}, {AtUs: 0, Property: "scale", Value: 2}, {AtUs: 8 * Second, Property: "volume", Value: 1}}}
	was := cloneClip(c)
	silenceSpan(c, 3*Second, 5*Second)
	for at := int64(0); at <= 10*Second; at += 100_000 {
		want := AnimValue(was, "volume", at)
		if at >= 3*Second && at <= 5*Second {
			want = 0
		}
		if got := AnimValue(c, "volume", at); got < want-0.01 || got > want+0.01 {
			t.Errorf("%.1f 秒音量 %.3f，应为 %.3f", float64(at)/1e6, got, want)
		}
	}
	if len(propKeys(c, "scale")) != 1 {
		t.Fatal("画面关键帧丢了")
	}
}

// 用户把静音的视频重新打开，之后不再替他关掉；旧工程的重复只提示，一键修好、可撤销。
func TestEchoReportAndFix(t *testing.T) {
	e, id, main := echoProject(t)
	p, _, err := e.Do(id, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second}),
		op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second, "startUs": 0, "asAudio": true})})
	if err != nil {
		t.Fatal(err)
	}
	v, a := pair(t, p)
	p, _, err = e.Do(id, Actor{Kind: "ui"}, "", []Op{op("set_clip", map[string]any{"clipId": v.ID, "patch": map[string]any{"volume": 1}}),
		op("trim_clip", map[string]any{"clipId": a.ID, "side": "right", "toUs": 4 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ = pair(t, p); v.Volume != 1 {
		t.Fatal("用户打开的声音又被关掉了")
	}
	if r := echoReport(p); len(r.ClipIDs) != 1 || r.Locked != 0 {
		t.Fatalf("%+v", r)
	}
	lock := func(on bool) Op { return op("set_track", map[string]any{"trackId": main, "locked": on}) }
	if p, _, err = e.Do(id, Actor{Kind: "ui"}, "", []Op{lock(true)}); err != nil || echoReport(p).Locked != 1 {
		t.Fatal(err, echoReport(p))
	}
	if _, _, err = e.Do(id, Actor{Kind: "ui"}, "", []Op{op("fix_echoes", nil)}); err == nil {
		t.Fatal("锁定的轨道不能改")
	}
	p, res, err := e.Do(id, Actor{Kind: "ui"}, "", []Op{lock(false), op("fix_echoes", nil)})
	if err != nil || len(echoReport(p).ClipIDs) != 0 || res[1].Info == "" {
		t.Fatal(err, echoReport(p))
	}
	if p, _, _ = e.Undo(id, Actor{Kind: "ui"}); len(echoReport(p).ClipIDs) != 1 {
		t.Fatal("撤销后应回到原样")
	}
}

// 统一响度不能把已经静音的原声又打开。
func TestNormalizeKeepsMuted(t *testing.T) {
	c := &Clip{ID: "v", MediaID: "m", Kind: "video", DurationUs: Second, Speed: 1}
	b := &Clip{ID: "b", MediaID: "m", Kind: "video", StartUs: Second, DurationUs: Second, Speed: 1, Volume: 1}
	p := &Project{Media: []*Media{{ID: "m", Kind: "video", HasAudio: true}}, Tracks: []*Track{{ID: "main", Main: true, Kind: TrackVideo, Clips: []*Clip{c, b}}}}
	raw, _ := json.Marshal(mixArgs{Action: "normalize", ClipIDs: []string{"v", "b"}, Gains: map[string]float64{"v": 3, "b": 3}})
	if _, err := Apply(p, Op{Type: "mix_audio", Args: raw}); err != nil || c.Volume != 0 || b.Volume <= 1 {
		t.Fatal(err, c.Volume, b.Volume)
	}
}

// 视频倒放时，分离出去、又切成几段的原声要跟着：内容仍和画面对得上；再点一次恢复原样。
func TestReverseTakesDetachedSound(t *testing.T) {
	e, id, main := echoProject(t)
	do := func(ops ...Op) *Project {
		t.Helper()
		p, _, err := e.Do(id, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := do(op("add_clip", map[string]any{"mediaId": "mb", "durationUs": 2 * Second}), op("add_clip", map[string]any{"mediaId": "ma", "inUs": Second, "durationUs": 6 * Second}))
	v := p.FindTrack(main).Clips[1].ID
	p = do(op("detach_audio", map[string]any{"clipId": v}))
	snd := dialogueTracks(p)[0]
	p = do(op("split_clip", map[string]any{"trackId": snd.ID, "atUs": 4 * Second}))
	p = do(op("delete_clips", map[string]any{"clipIds": []string{dialogueTracks(p)[0].Clips[1].ID}}))
	p = do(op("set_clip", map[string]any{"clipId": v, "patch": map[string]any{"reversed": true}}))
	_, _, video := p.FindClip(v)
	a := dialogueTracks(p)[0].Clips[0]
	if !a.Reversed || a.StartUs != 6*Second || a.DurationUs != 2*Second || !sameMoment(&leaf{clip: video}, &leaf{clip: a}, a.StartUs) || !sameMoment(&leaf{clip: video}, &leaf{clip: a}, a.EndUs()) {
		t.Fatalf("原声没有跟着倒放：%+v", a)
	}
	p = do(op("set_clip", map[string]any{"clipId": v, "patch": map[string]any{"reversed": false}}))
	if a = dialogueTracks(p)[0].Clips[0]; a.Reversed || a.StartUs != 2*Second {
		t.Fatalf("取消倒放后没有回到原位：%+v", a)
	}
}
