package cut

import (
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func rawArgs(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 主轨 6 段：1、2、3 有声，4 已静音，5 的素材没有声音，6 是图片；另有一条画中画，和 1 重叠。
func detachProject() *Project {
	clip := func(id, media, kind string, start int64) *Clip {
		return &Clip{ID: id, MediaID: media, Kind: kind, StartUs: start, DurationUs: Second, Speed: 1, Volume: 1, Transform: defaultTransform()}
	}
	main := &Track{ID: "main", Name: "主轨", Kind: TrackVideo, Main: true, VolumeDB: -6, Clips: []*Clip{
		clip("c1", "m", "video", 0), clip("c2", "m", "video", Second), clip("c3", "m", "video", 2*Second),
		clip("c4", "m", "video", 3*Second), clip("c5", "quiet", "video", 4*Second), clip("c6", "pic", "image", 5*Second)}}
	main.Clips[0].FadeInUs, main.Clips[1].Speed, main.Clips[3].Volume = 200_000, 2, 0
	main.Clips[2].Keyframes = []Keyframe{{AtUs: 0, Property: "volume", Value: 0.2}, {AtUs: Second, Property: "volume", Value: 1}, {AtUs: 0, Property: "scale", Value: 1.2}}
	pip := &Track{ID: "pip", Name: "画中画", Kind: TrackVideo, Clips: []*Clip{clip("p1", "m", "video", 0)}}
	return &Project{Width: 1080, Height: 1920, FPS: 30, Media: []*Media{{ID: "m", Kind: "video", HasAudio: true, DurationUs: 60 * Second},
		{ID: "quiet", Kind: "video", DurationUs: 60 * Second}, {ID: "pic", Kind: "image"}}, Tracks: []*Track{pip, main}}
}

func dialogueTracks(p *Project) (out []*Track) {
	for _, t := range p.Tracks {
		if t.Kind == TrackAudio && t.AudioRole == "dialogue" {
			out = append(out, t)
		}
	}
	return
}

// 用户选中多段再「分离原声」：要一次全分离，连续片段在同一条轨道，跳过的说清楚。
func TestDetachSelection(t *testing.T) {
	p := detachProject()
	music := &Clip{ID: "bgm", MediaID: "m", Kind: "audio", DurationUs: Second, Speed: 1, Volume: 1, DuckDB: -12, DuckUnder: []string{"main"}}
	p.Tracks = append(p.Tracks, &Track{ID: "music", Kind: TrackAudio, AudioRole: "music", Clips: []*Clip{music}})
	r, err := Apply(p, Op{Type: "detach_audio", Args: rawArgs(t, map[string]any{"clipIds": []string{"c1", "c2", "c3", "c4", "c5", "c6"}})})
	if err != nil {
		t.Fatal(err)
	}
	ds := dialogueTracks(p)
	if len(r.ClipIDs) != 3 || len(ds) != 1 || len(ds[0].Clips) != 3 {
		t.Fatalf("应分离 3 段到同一条轨道：%d 段，%d 条轨道", len(r.ClipIDs), len(ds))
	}
	for _, w := range []string{"3 段", "没有声音 2 段", "已静音或已分离 1 段"} {
		if !strings.Contains(r.Info, w) {
			t.Errorf("说明里缺少「%s」：%s", w, r.Info)
		}
	}
	a := ds[0].Clips
	if ds[0].VolumeDB != -6 {
		t.Errorf("主轨的整轨音量要带过去：%v", ds[0].VolumeDB)
	}
	if a[0].FadeInUs != 200_000 || a[1].Speed != 2 || len(a[2].Keyframes) != 2 {
		t.Errorf("淡入、变速、音量关键帧要保留：%+v", a)
	}
	if len(music.DuckUnder) != 2 || music.DuckUnder[1] != ds[0].ID {
		t.Errorf("指定在主轨有声时压低的音乐，分离后要跟着新轨道压低：%v", music.DuckUnder)
	}
	if _, err := Apply(p, Op{Type: "detach_audio", Args: rawArgs(t, map[string]any{"clipIds": []string{"c1", "c5"}})}); err == nil {
		t.Error("一段都分离不了时要报错，不能悄悄成功")
	}
}

// 分离整条轨道；画中画和主轨重叠，各占一条，不混在一起。
func TestDetachTrack(t *testing.T) {
	p := detachProject()
	if r, err := Apply(p, Op{Type: "detach_audio", Args: rawArgs(t, map[string]any{"trackId": "main"})}); err != nil || len(r.ClipIDs) != 3 {
		t.Fatal(r, err)
	}
	if _, err := Apply(p, Op{Type: "detach_audio", Args: rawArgs(t, map[string]any{"trackId": "pip"})}); err != nil {
		t.Fatal(err)
	}
	if ds := dialogueTracks(p); len(ds) != 2 || len(ds[0].Clips)+len(ds[1].Clips) != 4 {
		t.Fatalf("主轨和画中画各一条：%d", len(ds))
	}
	p = detachProject()
	p.Tracks[0].Hidden = true // 隐藏的画面轨本来就不出声
	if _, err := Apply(p, Op{Type: "detach_audio", Args: rawArgs(t, map[string]any{"trackId": "pip"})}); err == nil {
		t.Error("隐藏轨道分离后会突然有声音")
	}
}

// 多选「移到新轨道」：同一条轨道来的片段放到同一条新轨道，时间不变。
func TestMoveSelectionToNewTrack(t *testing.T) {
	p := detachProject()
	r, err := Apply(p, Op{Type: "move_clip", Args: rawArgs(t, map[string]any{"clipIds": []string{"c2", "c3"}, "newTrack": true})})
	if err != nil {
		t.Fatal(err)
	}
	tr := p.FindTrack(r.TrackID)
	if tr == nil || tr.Main || len(tr.Clips) != 2 || tr.Clips[0].StartUs != Second || tr.Clips[1].StartUs != 2*Second {
		t.Fatalf("%+v", tr)
	}
}

// 分割定格片段，右半段要还是同一帧画面。
func TestSplitFreezeKeepsFrame(t *testing.T) {
	c := &Clip{ID: "f", MediaID: "m", Kind: "freeze", InUs: 700_000, DurationUs: 3 * Second}
	p := &Project{Media: []*Media{{ID: "m", Kind: "video", DurationUs: 60 * Second}}, Tracks: []*Track{{ID: "main", Main: true, Kind: TrackVideo, Clips: []*Clip{c}}}}
	if _, err := Apply(p, Op{Type: "split_clip", Args: rawArgs(t, map[string]any{"clipId": "f", "atUs": Second})}); err != nil {
		t.Fatal(err)
	}
	if in := p.Tracks[0].Clips[1].InUs; in != 700_000 {
		t.Fatalf("定格画面变成了 %d 处的画面", in)
	}
}

type jyDraft struct {
	Duration  int64 `json:"duration"`
	TimeMarks *struct {
		ID    string `json:"id"`
		Items []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Color string `json:"color"`
			Range struct {
				Start    int64 `json:"start"`
				Duration int64 `json:"duration"`
			} `json:"time_range"`
		} `json:"mark_items"`
	} `json:"time_marks"`
	Materials map[string][]map[string]any `json:"materials"`
	Tracks    []struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		Segments []struct {
			MaterialID string `json:"material_id"`
			Clip       struct {
				Scale struct{ X, Y float64 } `json:"scale"`
			} `json:"clip"`
			Target struct{ Start, Duration int64 } `json:"target_timerange"`
			Source struct{ Start, Duration int64 } `json:"source_timerange"`
			Volume float64                         `json:"volume"`
			Refs   []string                        `json:"extra_material_refs"`
			KFs    []struct {
				Property string `json:"property_type"`
				List     []struct {
					At     int64     `json:"time_offset"`
					Values []float64 `json:"values"`
				} `json:"keyframe_list"`
			} `json:"common_keyframes"`
		} `json:"segments"`
	} `json:"tracks"`
}

func jyWrite(t *testing.T, e *Engine, p *Project) (jyDraft, []string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "草稿")
	r, err := e.WriteJianyingDraft(t.Context(), p, dir, "", false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var d jyDraft
	loadJSON(t, filepath.Join(dir, "draft_content.json"), &d)
	return d, r.Warnings
}

// 剪映字号按画布短边算：同样高的字，竖屏和横屏换算出来的「字号 × 缩放」要让像素高一致；小字不低于剪映下限，用缩放补。
func TestJianyingTextSize(t *testing.T) {
	e := testEngine(t)
	for _, v := range []struct {
		w, h int
		size float64
	}{{1080, 1920, 0.029}, {1080, 1920, 0.055}, {1920, 1080, 0.055}, {1920, 1080, 0.022}, {1080, 1080, 0.04}, {2160, 3840, 0.029}} {
		c := &Clip{ID: "t", Kind: "caption", Text: "中文😀", DurationUs: Second, Transform: defaultTransform(), Style: &TextStyle{Size: v.size, Color: "#fff"},
			Keyframes: []Keyframe{{AtUs: 0, Property: "scale", Value: 1}, {AtUs: Second, Property: "scale", Value: 2}}}
		p := &Project{Width: v.w, Height: v.h, FPS: 30, Tracks: []*Track{{ID: "x", Kind: TrackText, Clips: []*Clip{c}}}}
		d, _ := jyWrite(t, e, p)
		var content struct {
			Styles []struct {
				Size  float64
				Range []int
			}
		}
		if err := json.Unmarshal([]byte(d.Materials["texts"][0]["content"].(string)), &content); err != nil {
			t.Fatal(err)
		}
		seg := d.Tracks[0].Segments[0]
		size, scale := content.Styles[0].Size, seg.Clip.Scale.X
		got := size * scale * float64(min(v.w, v.h)) / 145
		if want := v.size * float64(v.h); math.Abs(got/want-1) > 0.005 {
			t.Errorf("%dx%d 字号 %.3f：剪映里 %.1f 像素，应为 %.1f", v.w, v.h, v.size, got, want)
		}
		if size < 5 || size != math.Trunc(size) {
			t.Errorf("剪映字号 %.2f 应是不小于 5 的整数", size)
		}
		if k := seg.KFs[0].List; math.Abs(k[0].Values[0]-scale) > 1e-6 || math.Abs(k[1].Values[0]-2*scale) > 1e-6 {
			t.Errorf("缩放关键帧要乘上同一个倍数：%v，倍数 %v", k, scale)
		}
		if r := content.Styles[0].Range; r[1] != 4 {
			t.Errorf("样式范围按 UTF-16 算，表情占两位：%v", r)
		}
	}
}

// 时间线标记写进草稿，带文字、颜色、时间。
func TestJianyingMarkers(t *testing.T) {
	e := testEngine(t)
	p := &Project{Width: 1080, Height: 1920, FPS: 30, Markers: []*Marker{{ID: "b", AtUs: 2 * Second, Color: "#FFD27A"}, {ID: "a", AtUs: Second, Label: "转折", Color: "#FF5FA2"}},
		Tracks: []*Track{{ID: "x", Kind: TrackText, Clips: []*Clip{{ID: "t", Kind: "text", Text: "字", DurationUs: 4 * Second, Transform: defaultTransform()}}}}}
	d, warns := jyWrite(t, e, p)
	if d.TimeMarks == nil || d.TimeMarks.ID == "" || len(d.TimeMarks.Items) != 2 {
		t.Fatalf("标记没有写进去：%+v %v", d.TimeMarks, warns)
	}
	a, b := d.TimeMarks.Items[0], d.TimeMarks.Items[1]
	if a.Title != "转折" || a.Color != "#ff5fa2" || a.Range.Start != Second || a.Range.Duration != 0 || b.Range.Start != 2*Second || b.Color != "#ffd27a" || b.Title == "" {
		t.Fatalf("%+v %+v", a, b)
	}
	if strings.Contains(strings.Join(warns, ""), "标记没有写入") {
		t.Error(warns)
	}
}

// 视频和声音的关键帧，剪映按素材时间记（真实草稿：素材从 153379996 开始的片段，第一个关键帧就在 153379996）。
func TestJianyingKeyframesInSourceTime(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	vid := filepath.Join(t.TempDir(), "v.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "testsrc2=s=160x90:r=30:d=8", "-f", "lavfi", "-i", "sine=d=8", "-shortest", "-pix_fmt", "yuv420p")
	c := &Clip{ID: "c", MediaID: "m", Kind: "video", InUs: 3 * Second, DurationUs: 2 * Second, Speed: 2, Volume: 1, Transform: defaultTransform()}
	for _, prop := range []string{"x", "y", "scale", "rotation", "opacity", "volume"} {
		c.Keyframes = append(c.Keyframes, Keyframe{AtUs: 0, Property: prop, Value: 0.5}, Keyframe{AtUs: Second, Property: prop, Value: 1})
	}
	p := &Project{Width: 1080, Height: 1920, FPS: 30, Media: []*Media{{ID: "m", Kind: "video", Path: vid, HasAudio: true, DurationUs: 8 * Second}},
		Tracks: []*Track{{ID: "main", Main: true, Kind: TrackVideo, Clips: []*Clip{c}}}}
	d, _ := jyWrite(t, e, p)
	seg := d.Tracks[0].Segments[0]
	if len(seg.KFs) != 6 {
		t.Fatalf("六种关键帧都要写：%+v", seg.KFs)
	}
	for _, k := range seg.KFs {
		if k.List[0].At != 3*Second || k.List[1].At != 5*Second {
			t.Errorf("%s 应在素材的 3 秒和 5 秒处：%+v", k.Property, k.List)
		}
	}
}
