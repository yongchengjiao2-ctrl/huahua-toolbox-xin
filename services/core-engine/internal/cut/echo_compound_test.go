package cut

import (
	"context"
	"encoding/json"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type echoRig struct {
	t  *testing.T
	e  *Engine
	id string
}

func newEchoRig(t *testing.T) *echoRig {
	e, id, _ := echoProject(t)
	return &echoRig{t, e, id}
}

func (r *echoRig) do(ops ...Op) (*Project, []*OpResult) {
	r.t.Helper()
	p, res, err := r.e.Do(r.id, Actor{Kind: "ui"}, "", ops)
	if err != nil {
		r.t.Fatal(err)
	}
	return p, res
}

func compoundOf(p *Project) (out *Clip) {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.Compound != nil {
				out = c
			}
		}
	}
	return
}

func volumes(p *Project) map[string]string {
	out := map[string]string{}
	p.eachClip(func(_ *Track, c *Clip) {
		if c.Compound == nil {
			b, _ := json.Marshal([]any{c.Volume, propKeys(c, "volume")})
			out[c.ID] = string(b)
		}
	})
	return out
}

// 在复合片段里面放原声，也要自动静音视频那份；一步撤销。
func TestEchoInsideCompound(t *testing.T) {
	r := newEchoRig(t)
	p, res := r.do(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second}))
	p, _ = r.do(op("create_compound", map[string]any{"clipIds": res[0].ClipIDs}))
	box := compoundOf(p)
	p, res = r.do(op("add_clip", map[string]any{"compoundId": box.ID, "mediaId": "ma", "durationUs": 5 * Second, "startUs": 0, "asAudio": true}))
	if len(leaves(p)) != 2 || len(echoes(p)) != 0 || res[0].Info == "" {
		t.Fatalf("里面的视频没有静音：%d 段，%d 处重复，%q", len(leaves(p)), len(echoes(p)), res[0].Info)
	}
	for _, l := range leaves(p) {
		if audible(l.clip) != (l.clip.Kind == "audio") {
			t.Fatal("应只留声音轨那份")
		}
	}
	if p, _, err := r.e.Undo(r.id, Actor{Kind: "ui"}); err != nil || len(leaves(p)) != 1 || !audible(leaves(p)[0].clip) {
		t.Fatal("应一步撤销", err)
	}
}

// 外面放一条声音，和复合片段里的视频是同一段：裁剪、变速、套两层以后仍认得；不是同一刻的不误判。
func TestEchoAcrossCompound(t *testing.T) {
	for name, c := range map[string]struct {
		nest, wrongAt bool
		speed         float64
	}{"原样": {}, "套两层": {nest: true}, "两倍速": {speed: 2}, "错开": {wrongAt: true}} {
		t.Run(name, func(t *testing.T) {
			r := newEchoRig(t)
			_, res := r.do(op("add_clip", map[string]any{"mediaId": "ma", "inUs": Second, "durationUs": 8 * Second}))
			p, res := r.do(op("create_compound", map[string]any{"clipIds": res[0].ClipIDs}))
			if c.nest {
				one := res[0].ClipIDs[0]
				_, res = r.do(op("add_clip", map[string]any{"mediaId": "mb", "durationUs": Second}))
				p, _ = r.do(op("create_compound", map[string]any{"clipIds": []string{one, res[0].ClipIDs[0]}}))
			}
			box := compoundOf(p)
			if c.speed > 0 {
				p, _ = r.do(op("set_clip", map[string]any{"clipId": box.ID, "patch": map[string]any{"speed": c.speed}}))
			}
			in := 3 * Second // 外面 2 秒处，里面放到素材 1+2 秒
			if c.speed > 0 {
				in = 5 * Second
			}
			if c.wrongAt {
				in += Second / 2
			}
			p, res = r.do(op("add_clip", map[string]any{"mediaId": "ma", "inUs": in, "durationUs": Second, "startUs": 2 * Second, "asAudio": true}))
			if c.speed > 0 { // 先是原速，对不上；调成两倍速后才是同一刻
				p, res = r.do(op("set_clip", map[string]any{"clipId": res[0].ClipIDs[0], "patch": map[string]any{"speed": c.speed}}))
			}
			var video *Clip
			for _, l := range leaves(p) {
				if l.clip.Kind == "video" && l.clip.MediaID == "ma" {
					video = l.clip
				}
			}
			if c.wrongAt {
				if len(propKeys(video, "volume")) != 0 || video.Volume != 1 {
					t.Fatal("误静音了")
				}
				return
			}
			if len(echoes(p)) != 0 || !hasKeys(video, "volume") || AnimValue(video, "volume", Second/2) != 1 || AnimValue(video, "volume", in-Second+Second/4) != 0 {
				t.Fatalf("只应静音重叠的那一截：%d 处，%v", len(echoes(p)), video.Keyframes)
			}
		})
	}
}

// 新建、解除、复制复合片段：不带来新的重复，也不改原来的音量；用户有意留着的重复原样保留。
func TestCompoundKeepsVolumes(t *testing.T) {
	r := newEchoRig(t)
	_, res := r.do(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second}), op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second, "startUs": 0, "asAudio": true}))
	v, a := res[0].ClipIDs[0], res[1].ClipIDs[0]
	for _, on := range []bool{false, true} {
		if on {
			r.do(op("set_clip", map[string]any{"clipId": v, "patch": map[string]any{"volume": 1}}))
		}
		p, _ := r.e.GetProject(r.id)
		was, n := volumes(p), len(echoes(p))
		p, res = r.do(op("create_compound", map[string]any{"clipIds": []string{v, a}}))
		if got := volumes(p); got[v] != was[v] || got[a] != was[a] || len(echoes(p)) != n {
			t.Fatal("新建后音量变了", got, was)
		}
		box := res[0].ClipIDs[0]
		p, _ = r.do(op("duplicate_clip", map[string]any{"clipId": box}))
		if len(echoes(p)) != 2*n {
			t.Fatal("复制出来的和原来不一样", len(echoes(p)), n)
		}
		p, _, _ = r.e.Undo(r.id, Actor{Kind: "ui"})
		p, _ = r.do(op("dissolve_compound", map[string]any{"clipId": box}))
		if got := volumes(p); got[v] != was[v] || got[a] != was[a] || len(echoes(p)) != n {
			t.Fatal("解除后音量变了", got, was)
		}
	}
}

// 一键修好能修复合片段里面的，也能在里面点；外层轨道锁着时不动。
func TestFixEchoesInsideCompound(t *testing.T) {
	r := newEchoRig(t)
	_, res := r.do(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second}), op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second, "startUs": 0, "asAudio": true}))
	v := res[0].ClipIDs[0]
	p, _ := r.do(op("set_clip", map[string]any{"clipId": v, "patch": map[string]any{"volume": 1}}), op("create_compound", map[string]any{"clipIds": []string{v, res[1].ClipIDs[0]}}))
	box := compoundOf(p)
	if got := echoReport(p); len(got.ClipIDs) != 1 || got.ClipIDs[0] != v {
		t.Fatalf("%+v", got)
	}
	lock := func(on bool) Op {
		return op("set_track", map[string]any{"trackId": p.MainTrack().ID, "locked": on})
	}
	if q, _ := r.do(lock(true)); echoReport(q).Locked != 1 {
		t.Fatal("外层锁定要报出来")
	}
	if _, _, err := r.e.Do(r.id, Actor{Kind: "ui"}, "", []Op{op("fix_echoes", nil)}); err == nil {
		t.Fatal("锁着不能改")
	}
	q, fixed := r.do(lock(false), op("fix_echoes", map[string]any{"compoundId": box.ID}))
	if len(echoes(q)) != 0 || fixed[1].TrackID == "" {
		t.Fatal("没有修好")
	}
}

// 字幕对齐开口：视频在复合片段里面、外面写字幕也认得。
func TestCaptionsHearCompound(t *testing.T) {
	r := newEchoRig(t)
	wave := make([]float32, 20*voicePeakRate)
	for i := 4 * voicePeakRate; i < 8*voicePeakRate; i++ {
		wave[i] = .4
	}
	m := r.e.projects[r.id].Media[0]
	m.Stamp = "compound-onset"
	heardPeaks.Store(peakID(m), wave)
	_, res := r.do(op("add_clip", map[string]any{"mediaId": "ma", "inUs": Second, "durationUs": 10 * Second}))
	p, _ := r.do(op("create_compound", map[string]any{"clipIds": res[0].ClipIDs})) // 开口在 3 秒
	cue := []CaptionCue{{StartUs: 3200_000, DurationUs: Second, Text: "晚了"}}
	for _, scope := range []string{"", compoundOf(p).ID} {
		args := map[string]any{"cues": cue, "replace": true}
		if scope != "" {
			args["compoundId"] = scope
		}
		p, res = r.do(op("set_captions", args))
		var got int64
		p.eachClip(func(_ *Track, c *Clip) {
			if c.ID == res[0].ClipIDs[0] {
				got = c.StartUs
			}
		})
		if got != 2920_000 {
			t.Fatalf("应提前到 2.92 秒，得到 %d（%q）", got, scope)
		}
	}
	if p, res = r.do(op("shift_captions", map[string]any{"compoundId": compoundOf(p).ID, "clipIds": res[0].ClipIDs, "deltaUs": -120_000})); len(res[0].ClipIDs) != 1 {
		t.Fatal("里面的字幕也要能挪")
	}
}

// 倒放的复合片段：里面的素材要准备倒放文件；成片的声音和「里面的声音倒过来」逐采样一致。
func TestReversedCompoundSound(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("没有 ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "a.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=320x180:d=10:r=25", "-f", "lavfi", "-i", "aevalsrc='0.4*sin(2*PI*(200+60*t)*t)':d=10:s=48000", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "256k", src).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	p, _ := e.CreateProject("倒放", "16:9")
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "m", Name: "a", Path: src, Kind: "video", Width: 320, Height: 180, DurationUs: 10 * Second, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	do := func(ops ...Op) (*Project, []*OpResult) {
		t.Helper()
		p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return p, res
	}
	_, res := do(op("add_clip", map[string]any{"mediaId": "m", "inUs": Second, "durationUs": 6 * Second}), op("add_clip", map[string]any{"mediaId": "m", "inUs": 0, "durationUs": 3 * Second}))
	_, res = do(op("create_compound", map[string]any{"clipIds": []string{res[0].ClipIDs[0], res[1].ClipIDs[0]}}))
	box := res[0].ClipIDs[0]
	sound := func() []float64 {
		path, _, err := e.ExtractAudio(context.Background(), p.ID, "", 0, 0, 48000)
		if err != nil {
			t.Fatal(err)
		}
		return pcmOf(t, path)
	}
	forward := sound()
	do(op("set_clip", map[string]any{"clipId": box, "patch": map[string]any{"reversed": true}}))
	worst, bad := revError(sound(), forward)
	t.Logf("最大误差 %.4f，对不上的格 %d/%d", worst, bad, len(forward)/480)
	if bad > 2 { // 两段的接缝处各有一小格
		t.Error("倒放的声音不连贯")
	}
	list := map[string]RevProxy{}
	for i := 0; i < 400; i++ {
		if list, _ = e.ReverseProxies(p.ID); len(list) == 2 {
			ready := 0
			for _, v := range list {
				if v.Status == "ready" {
					ready++
				}
			}
			if ready == 2 {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, v := range list {
		if v.Status != "ready" {
			t.Fatalf("里面的素材没有准备好倒放文件 %+v", v)
		}
	}
	// 里面自己又倒放一次：最终是往前放，不需要倒放文件
	q, _ := e.GetProject(p.ID)
	inner := compoundOf(q).Compound.Tracks
	eachClipIn(inner, func(_ *Track, c *Clip) { c.Reversed = true })
	for _, l := range leaves(q) {
		if l.backward() {
			t.Fatal("倒两次应当是正着放")
		}
		if d := math.Abs(l.source(l.b-1) - l.source(l.a)); d < 1 {
			t.Fatal("时间没有换算对")
		}
	}
}
