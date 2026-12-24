package cut

import (
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const probeW, probeH = 96, 54

func grayFrames(t *testing.T, e *Engine, path string) [][]byte {
	t.Helper()
	b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", path, "-vf", "scale=96:54:flags=area", "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "gray", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for n := probeW * probeH; len(b) >= n; b = b[n:] {
		out = append(out, b[:n])
	}
	return out
}

func frameDiff(a, b []byte) float64 {
	s := 0.0
	for i := range a {
		s += math.Abs(float64(a[i]) - float64(b[i]))
	}
	return s / float64(len(a))
}

func wavSamples(t *testing.T, path string) []int16 {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(b), "data")
	b = b[i+8:]
	out := make([]int16, len(b)/2)
	for k := range out {
		out[k] = int16(binary.LittleEndian.Uint16(b[k*2:]))
	}
	return out
}

// regionFixture：素材 24 帧、草稿 30 帧，片段起点不在整帧上；含变速、曲线变速、倒放、关键帧、转场、特效轨、淡入淡出、压低。
func regionFixture(t *testing.T, e *Engine) *Project {
	t.Helper()
	dir := t.TempDir()
	vid, bgm := filepath.Join(dir, "v.mp4"), filepath.Join(dir, "bgm.wav")
	synth(t, e, vid, "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=14", "-f", "lavfi", "-i", "aevalsrc='0.4*sin(2*PI*(200+60*t)*t)':d=14:s=48000",
		"-shortest", "-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-pix_fmt", "yuv420p", "-c:a", "aac")
	synth(t, e, bgm, "-f", "lavfi", "-i", "aevalsrc='0.3*sin(2*PI*(700+90*t)*t)':d=12:s=48000")
	p, err := e.CreateProject("区域", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	full := &Project{}
	*full = *p
	clip := func(id string, start, in, dur int64) *Clip {
		return &Clip{ID: id, MediaID: "v", Kind: "video", StartUs: start, InUs: in, DurationUs: dur, Speed: 1, Volume: 1, Transform: defaultTransform()}
	}
	a, b, c, d := clip("a", 0, 500_000, 3_010_000), clip("b", 3_010_000, 4*Second, 3*Second), clip("c", 6_010_000, 1*Second, 2*Second), clip("d", 8_010_000, 0, 2*Second)
	a.FadeInUs, a.Speed = 2*Second, 1.5
	a.Keyframes = []Keyframe{{AtUs: 0, Property: "scale", Value: 0.6, Ease: "inout"}, {AtUs: 3 * Second, Property: "scale", Value: 1.4}, {AtUs: 0, Property: "opacity", Value: 1}, {AtUs: 2 * Second, Property: "opacity", Value: 0.4}}
	b.Transition = &Transition{Kind: "dissolve", DurationUs: Second}
	b.Ramp = &SpeedRamp{Points: []RampPoint{{0, 0.6}, {0.5, 2}, {1, 0.6}}}
	b.Speed = 1.3
	c.Reversed, c.FadeOutUs = true, 1500_000
	d.Transition = &Transition{Kind: "wipe_left", DurationUs: 700_000}
	m := &Clip{ID: "m", MediaID: "bgm", Kind: "audio", StartUs: 250_000, DurationUs: 9 * Second, Speed: 1, Volume: 0.8, FadeInUs: 2 * Second, FadeOutUs: 3 * Second,
		Keyframes: []Keyframe{{AtUs: 0, Property: "volume", Value: 0.2}, {AtUs: 5 * Second, Property: "volume", Value: 1}}}
	full.Width, full.Height, full.FPS, full.Ratio = 640, 360, 30, "16:9"
	full.Media = []*Media{{ID: "v", Name: "v", Kind: "video", Path: vid, HasAudio: true, DurationUs: 14 * Second, Width: 320, Height: 180}, {ID: "bgm", Name: "bgm", Kind: "audio", Path: bgm, HasAudio: true, DurationUs: 12 * Second}}
	full.Tracks = []*Track{{ID: "fx", Kind: TrackEffect, Clips: []*Clip{{ID: "e", Kind: "effect", Effects: []string{"glow"}, StartUs: 1_333_333, DurationUs: 700_000}}},
		{ID: "main", Name: "主轨", Kind: TrackVideo, Main: true, Clips: []*Clip{a, b, c, d}}, {ID: "music", Name: "配乐", Kind: TrackAudio, VolumeDB: -3, Clips: []*Clip{m}}}
	return full
}

func exportSnap(t *testing.T, e *Engine, p *Project, o ExportOptions) *ExportJob {
	t.Helper()
	o.Dir = t.TempDir()
	j, err := e.Export.enqueueSnapshot(cloneProject(p), "ui", o)
	if err != nil {
		t.Fatal(err)
	}
	r := waitExport(t, e, j.ID)
	if r.Status != "done" {
		t.Fatalf("导出失败：%s", r.Error)
	}
	return r
}

// 选定区域导出的每一帧、每一个采样，都要和整条导出的同一时刻一样；切口故意落在变速、曲线、倒放、转场、特效、淡入淡出中间。
func TestRegionExportMatchesWhole(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p := regionFixture(t, e)
	before := string(snapshot(p))
	video := ExportOptions{Format: "mp4", Resolution: "source", FPS: 30, Quality: "max"}
	whole := grayFrames(t, e, exportSnap(t, e, p, video).Output)
	sound := wavSamples(t, exportSnap(t, e, p, ExportOptions{Format: "wav", FPS: 30}).Output)
	total := frameOf(p.DurationUs(), 30)
	if n := int64(len(whole)); n < total || n > total+1 {
		t.Fatalf("整条 %d 帧，应约 %d", n, total)
	}
	for _, r := range [][2]int64{{0, 25}, {37, 64}, {41, 60}, {90, 101}, {100, 131}, {137, 170}, {195, 250}, {250, 290}, {271, 294}, {241, 0}} {
		o := video
		o.StartUs, o.EndUs = frameUs(r[0], 30), frameUs(r[1], 30)
		end := r[1]
		if end == 0 {
			end = int64(len(whole))
		}
		j := exportSnap(t, e, p, o)
		got := grayFrames(t, e, j.Output)
		if int64(len(got)) != end-r[0] {
			t.Errorf("区域 %v：%d 帧，应为 %d", r, len(got), end-r[0])
			continue
		}
		for i, f := range got {
			at := int(r[0]) + i
			d := frameDiff(f, whole[at])
			for _, near := range []int{at - 1, at + 1} {
				if near >= 0 && near < len(whole) && d > 1.2 && frameDiff(f, whole[near]) < d {
					t.Errorf("区域 %v 第 %d 帧（整条第 %d 帧）错位：差 %.2f，和第 %d 帧更像", r, i, at, d, near)
				}
			}
			if d > 3 {
				t.Errorf("区域 %v 第 %d 帧和整条导出差 %.2f", r, i, d)
			}
		}
		o = ExportOptions{Format: "wav", FPS: 30, StartUs: o.StartUs, EndUs: o.EndUs}
		w := wavSamples(t, exportSnap(t, e, p, o).Output)
		from := int(math.Round(float64(o.StartUs) * 0.048))
		worst := 0
		for i := 0; i < len(w)/2 && (from+i)*2 < len(sound); i++ {
			worst = max(worst, int(math.Abs(float64(w[i*2])-float64(sound[(from+i)*2]))))
		}
		if want := float64(j.DurationUs) * 0.048; math.Abs(float64(len(w)/2)-want) > 2 || worst > 2 {
			t.Errorf("区域 %v 的声音：%d 个采样（应 %.0f），最大差 %d", r, len(w)/2, want, worst)
		}
	}
	if string(snapshot(p)) != before {
		t.Error("导出改动了草稿")
	}
}

func TestExportRegionBounds(t *testing.T) {
	p := &Project{FPS: 30, Tracks: []*Track{{Kind: TrackText, Clips: []*Clip{{DurationUs: 10*Second + 5000}}}}}
	for _, v := range []struct{ a, b, wa, wb int64 }{{0, 0, 0, 0}, {0, 99 * Second, 0, 0}, {Second + 9000, 0, Second, 10*Second + 5000}, {0, 2*Second - 9000, 0, 2 * Second}, {-5, 3 * Second, 0, 3 * Second}} {
		a, b, err := exportRegion(p, v.a, v.b, 30)
		if err != nil || a != v.wa || b != v.wb {
			t.Errorf("%v 得到 %d %d %v", v, a, b, err)
		}
	}
	for _, v := range [][2]int64{{11 * Second, 0}, {2 * Second, 2*Second + 9000}, {3 * Second, 2 * Second}} {
		if _, _, err := exportRegion(p, v[0], v[1], 30); err == nil {
			t.Errorf("%v 应报错", v)
		}
	}
}

// 剪映草稿的选定区域：时间从 0 开始，素材入点、关键帧、音量在切口处和整条时间线同一刻一致。
func TestRegionJianying(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p := regionFixture(t, e)
	p.Markers = []*Marker{{ID: "x", AtUs: Second / 2}, {ID: "y", AtUs: 2 * Second, Label: "这里"}, {ID: "z", AtUs: 9 * Second}}
	j := exportSnap(t, e, p, ExportOptions{Format: "jianying", StartUs: Second, EndUs: 7 * Second})
	var d jyDraft
	loadJSON(t, filepath.Join(j.Output, "draft_content.json"), &d)
	if d.Duration != 6*Second || j.DurationUs != 6*Second {
		t.Fatalf("时长 %d", d.Duration)
	}
	if m := d.TimeMarks; m == nil || len(m.Items) != 1 || m.Items[0].Range.Start != Second || m.Items[0].Title != "这里" {
		t.Errorf("只留区域里的标记，时间跟着移：%+v", m)
	}
	main, music := d.Tracks[0].Segments, d.Tracks[1].Segments
	if len(main) != 3 || len(music) != 1 {
		t.Fatalf("主轨 %d 段，配乐 %d 段", len(main), len(music))
	}
	if s := main[0]; s.Target.Start != 0 || s.Target.Duration != 2_010_000 || s.Source.Start != 2*Second { // 入点 0.5 秒 + 1 秒 × 1.5 倍速
		t.Errorf("第一段 %+v %+v", s.Target, s.Source)
	}
	if s := main[2]; s.Target.Start+s.Target.Duration != 6*Second {
		t.Errorf("最后一段要截到出点：%+v", s.Target)
	}
	volume := func(at float64) float64 { // 剪映会算出来的音量：关键帧之间直线
		for _, k := range music[0].KFs {
			if k.Property == "KFTypeVolume" {
				for i := 1; i < len(k.List); i++ {
					a, b := k.List[i-1], k.List[i]
					if at <= float64(b.At) {
						return a.Values[0] + (b.Values[0]-a.Values[0])*(at-float64(a.At))/float64(b.At-a.At)
					}
				}
			}
		}
		return -1
	}
	bgm := p.Tracks[2].Clips[0]
	for _, at := range []int64{0, 300_000, Second, 1_250_000, 3 * Second, 5_400_000, 5_900_000} { // 区域内时间
		l := at + Second - bgm.StartUs
		want := AnimValue(bgm, "volume", l) * dbGain(-3) * math.Min(1, float64(l)/float64(bgm.FadeInUs)) * math.Min(1, float64(bgm.DurationUs-l)/float64(bgm.FadeOutUs))
		if got := volume(float64(music[0].Source.Start + at)); math.Abs(got-want) > 0.01 {
			t.Errorf("配乐在 %.2f 秒的音量 %.3f，应为 %.3f", float64(at)/1e6, got, want)
		}
	}
}

// 分离全部原声前后，导出的声音一样：变速、曲线、倒放、淡入淡出、音量关键帧、整轨音量、压低都在。
func TestDetachKeepsMix(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p := regionFixture(t, e)
	main := p.FindTrack("main")
	main.VolumeDB = -4
	main.Clips[1].Keyframes = []Keyframe{{AtUs: 0, Property: "volume", Value: 0.1}, {AtUs: 2 * Second, Property: "volume", Value: 1.2}}
	p.FindTrack("music").Clips[0].DuckDB, p.FindTrack("music").Clips[0].DuckUnder = -14, []string{"main"}
	wav := ExportOptions{Format: "wav"}
	was := wavSamples(t, exportSnap(t, e, p, wav).Output)
	if _, err := Apply(p, Op{Type: "detach_audio", Args: rawArgs(t, map[string]any{"trackId": "main"})}); err != nil {
		t.Fatal(err)
	}
	now := wavSamples(t, exportSnap(t, e, p, wav).Output)
	worst := 0
	for i := range was {
		worst = max(worst, int(math.Abs(float64(was[i])-float64(now[i]))))
	}
	if len(was) != len(now) || worst > 2 {
		t.Errorf("分离前后声音不同：%d / %d 个采样，最大差 %d", len(was), len(now), worst)
	}
}
