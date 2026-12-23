package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// agentBench 是一个不连云端的规划现场，直接调用工具。
type agentBench struct {
	t *testing.T
	e *Engine
	s *agentSession
}

func newAgentBench(t *testing.T, e *Engine, p *Project) *agentBench {
	t.Helper()
	s := &agentSession{AgentRun: AgentRun{ID: "cut_test", ProjectID: p.ID, Status: agentPlanning, CreatedAt: time.Now()}, Base: timelineHash(p), Seq: 1, IDs: map[string]string{}, work: cloneProject(p)}
	e.agents.mu.Lock()
	e.agents.runs[s.ID] = s
	e.agents.mu.Unlock()
	return &agentBench{t, e, s}
}

func (b *agentBench) call(name string, args map[string]any) (map[string]any, toolOutput, error) {
	raw, _ := json.Marshal(args)
	out, err := b.e.agentTool(context.Background(), b.s, cutjob.AgentCall{ID: "c1_0", Name: name, Args: raw})
	var v map[string]any
	_ = json.Unmarshal([]byte(agentJSON(out.Value)), &v)
	return v, out, err
}
func (b *agentBench) must(name string, args map[string]any) map[string]any {
	b.t.Helper()
	v, _, err := b.call(name, args)
	if err != nil {
		b.t.Fatalf("%s: %v", name, err)
	}
	return v
}
func (b *agentBench) refuse(name string, args map[string]any, want string) {
	b.t.Helper()
	steps, before := len(b.s.Steps), string(snapshot(b.s.work))
	if _, _, err := b.call(name, args); err == nil || !strings.Contains(err.Error(), want) {
		b.t.Fatalf("%s %v 应当报「%s」，得到 %v", name, args, want, err)
	}
	if len(b.s.Steps) != steps || string(snapshot(b.s.work)) != before {
		b.t.Fatalf("%s 出错后草案变了", name)
	}
}
func clipAt(v map[string]any, i int) string {
	list, _ := v["clips"].([]any)
	if i >= len(list) {
		return ""
	}
	return list[i].(map[string]any)["id"].(string)
}

// 每个编辑工具都用一遍，核对默认值，再真正执行，结果必须与草案一致。
func TestAgentToolsMatchExecution(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	e.Settings.ExportDir = t.TempDir()
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "口播.mp4"), filepath.Join(dir, "照片.png")}
	synth(t, e, files[0], "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25:duration=20", "-f", "lavfi", "-i", "sine=frequency=300:duration=20", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest")
	synth(t, e, files[1], "-f", "lavfi", "-i", "color=c=green:s=200x100", "-frames:v", "1")
	music := t.TempDir()
	synth(t, e, filepath.Join(music, "轻快音乐.wav"), "-f", "lavfi", "-i", "sine=frequency=200:duration=30")
	if _, err := e.Music.bindPersonal(music, true); err != nil {
		t.Fatal(err)
	}
	p, _ := e.CreateProject("工具", "16:9")
	_, media, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, files)
	if err != nil {
		t.Fatal(err)
	}
	video, photo := media[0].ID, media[1].ID
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": video, "durationUs": 10 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	e.updateAnalysis(p.ID, video, func(a *MediaAnalysis) {
		a.Speech = []SpeechSeg{{StartUs: Second, EndUs: 2 * Second, Text: "第一句。"}, {StartUs: 4 * Second, EndUs: 5 * Second, Text: "第二句。"}, {StartUs: 14 * Second, EndUs: 15 * Second, Text: "没用到。"}}
		a.mark("speech")
	})
	first := res[0].ClipIDs[0]
	b := newAgentBench(t, e, p)
	find := func(id string) *Clip {
		t.Helper()
		_, _, c := b.s.work.FindClip(id)
		if c == nil {
			t.Fatal("草案里没有", id)
		}
		return c
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-6 {
			t.Fatalf("%s = %v，应为 %v", what, got, want)
		}
	}

	split := b.must("split_clip", map[string]any{"clipId": first, "at": 6})
	left, right := clipAt(split, 0), clipAt(split, 1)
	if left != first || right == "" {
		t.Fatal(split)
	}
	b.must("trim_clip", map[string]any{"clipId": right, "start": 7, "end": 9.5})
	if c := find(right); c.StartUs != 6*Second || c.DurationUs != 2500000 || c.InUs != 7*Second {
		t.Fatalf("修剪 %+v", c)
	}
	freeze := b.must("freeze_frame", map[string]any{"clipId": right})
	still, tail := clipAt(freeze, 0), clipAt(freeze, 1)
	if find(still).DurationUs != 2*Second || find(tail).StartUs != find(still).EndUs() {
		t.Fatal("定格默认 2 秒，后一段可以继续引用", freeze)
	}
	b.must("set_transition", map[string]any{"clipId": tail, "kind": "wipe"})
	if tr := find(tail).Transition; tr.Kind != "wipe_left" || tr.DurationUs != Second/2 {
		t.Fatalf("%+v", tr)
	}
	pic := clipAt(b.must("add_clip", map[string]any{"mediaId": photo}), 0)
	if find(pic).DurationUs != 5*Second {
		t.Fatal("照片默认 5 秒", find(pic).DurationUs)
	}
	b.must("set_transform", map[string]any{"clipId": pic, "scale": 1.5, "motion": "push_in"})
	b.must("set_transform", map[string]any{"clipId": tail, "motion": "pull_out", "motionSeconds": 0.5})
	if find(pic).Anim.Combo != "zoom_slow" || find(pic).Transform.Scale != 1.5 || len(find(tail).Keyframes) != 2 {
		t.Fatal("推拉")
	}
	b.must("set_grade", map[string]any{"clipIds": []string{first, pic}, "exposure": 1, "contrast": -25, "saturation": 50, "look": "warm"})
	g := find(pic).Grade
	near("曝光", g.Exposure, .5)
	near("对比", g.Contrast, -.5)
	near("饱和", g.Saturation, .5)
	near("滤镜强度", g.Intensity, 1)
	b.must("set_grade", map[string]any{"clipIds": []string{pic}, "tint": 25})
	if g = find(pic).Grade; g.Tint != .5 || g.Exposure != .5 || g.Look != "warm" {
		t.Fatal("只改传入的项", g)
	}
	b.must("set_grade", map[string]any{"clipIds": []string{pic}, "shadows": 40, "midtones": -30, "highlights": -100})
	if g = find(pic).Grade; g.Shadows != .4 || g.Midtones != -.3 || g.Highlights != -1 || g.Tint != .5 {
		t.Fatal("三段明暗", g)
	}
	b.must("set_audio", map[string]any{"clipIds": []string{first}, "volumeDb": -6, "fadeIn": .2})
	near("音量", find(first).Volume, dbGain(-6))
	title := clipAt(b.must("add_title", map[string]any{"text": "标题", "x": .25, "y": .1}), 0)
	c := find(title)
	near("标题字号", c.Style.Size, 110.0/1080)
	near("标题横向", c.Transform.X, -.5)
	near("标题纵向", c.Transform.Y, .8)
	if c.DurationUs != 3*Second || !c.Style.Bold {
		t.Fatalf("%+v", c)
	}
	b.must("add_title", map[string]any{"clipId": title, "text": "新标题", "color": "#FF0000"})
	if c = find(title); c.Text != "新标题" || c.Style.Color != "#FF0000" || c.Style.Size != 110.0/1080 {
		t.Fatalf("%+v", c.Style)
	}
	caps := b.must("set_captions", map[string]any{"clipIds": []string{first}})
	c = find(clipAt(caps, 0))
	near("字幕字号", c.Style.Size, 64.0/1080)
	near("字幕位置", c.Transform.Y, 1-2*.78)
	if caps["count"] != 2.0 || c.Text != "第一句。" || c.StartUs != Second || c.LinkedTo != first || c.Style.Animation != "karaoke" {
		t.Fatal(caps, c)
	}
	b.must("set_captions", map[string]any{"edits": []map[string]any{{"clipId": c.ID, "text": "改过的字"}}})
	b.must("delete_clips", map[string]any{"clipIds": []string{clipAt(caps, 1)}})

	found := b.must("search_audio", map[string]any{"query": "轻快"})
	items := found["items"].([]any)
	if len(items) != 1 {
		t.Fatal(found)
	}
	song := b.must("import_audio", map[string]any{"id": items[0].(map[string]any)["id"]})["mediaId"].(string)
	bgm := clipAt(b.must("add_clip", map[string]any{"mediaId": song, "start": 0, "duration": 8}), 0)
	b.must("mix_audio", map[string]any{"action": "duck", "clipIds": []string{bgm}})
	near("压低默认", find(bgm).DuckDB, -12)
	track, _, _ := b.s.work.FindClip(bgm)
	b.must("set_track", map[string]any{"trackId": track.ID, "volumeDb": -3})
	// 换位：最上面的轨道下移一格，再移回来
	top := b.s.work.Tracks[0].ID
	b.must("set_track", map[string]any{"trackId": top, "move": "down"})
	if b.s.work.Tracks[1].ID != top {
		t.Fatal("轨道没有下移")
	}
	b.must("set_track", map[string]any{"trackId": top, "move": "up"})
	if b.s.work.Tracks[0].ID != top {
		t.Fatal("轨道没有移回来")
	}
	b.must("move_clip", map[string]any{"clipId": bgm, "start": 1})
	b.must("set_speed", map[string]any{"clipId": bgm, "speed": 2})
	b.must("close_gaps", map[string]any{"trackIds": []string{track.ID}})
	if find(bgm).StartUs != Second || find(bgm).DurationUs != 4*Second {
		t.Fatalf("%+v", find(bgm))
	}
	b.must("mix_audio", map[string]any{"action": "normalize", "clipIds": []string{first}})
	b.must("export", map[string]any{"format": "mp4", "resolution": "720", "quality": "web"})
	b.must("export", map[string]any{"format": "mp4", "resolution": "1080", "quality": "web"})
	b.must("delete_clips", map[string]any{"clipIds": []string{still}}) // 导出之后还能继续改

	// 正式草稿到这里一点没动
	now, _ := e.GetProject(p.ID)
	if timelineHash(now) != b.s.Base || len(now.Media) != 2 {
		t.Fatal("确认前改了正式草稿")
	}
	b.refuse("trim_clip", map[string]any{"clipId": "none", "end": 1}, "没有片段")
	// 时间不在片段里时，告诉模型片段在哪，它才改得对
	b.refuse("trim_clip", map[string]any{"clipId": right, "end": sec(find(right).StartUs) - 1}, fmt.Sprintf("现在是 %.2f 到 %.2f 秒", sec(find(right).StartUs), sec(find(right).EndUs())))
	b.refuse("split_clip", map[string]any{"clipId": first, "at": 99}, "片段内部")
	b.refuse("set_audio", map[string]any{"clipIds": []string{first}, "volumeDb": 13}, "之间")
	b.refuse("set_audio", map[string]any{"clipIds": []string{first, pic}, "volumeDb": 1}, "有声音")
	b.refuse("set_speed", map[string]any{"clipId": first, "speed": 101}, "之间")
	b.refuse("add_title", map[string]any{"text": "x", "size": 601}, "之间")
	b.refuse("set_captions", map[string]any{"cues": []map[string]any{{"start": 0, "end": 1, "text": "x"}}, "size": 27}, "之间")
	b.refuse("set_transition", map[string]any{"clipId": tail, "kind": "none", "path": "/etc"}, "参数不对")
	b.refuse("look_at_media", map[string]any{"mediaId": video, "frames": 13}, "1 到 12")
	b.refuse("export", map[string]any{"format": "avi"}, "不支持")
	b.refuse("approve_plan", nil, "没有这个工具")

	steps := slices.Clone(b.s.Steps)
	i := slices.IndexFunc(steps, func(v *PlanStep) bool { return v.Op.Type == opExport })
	steps = append(slices.Delete(steps, i, i+1), b.s.Steps[i])
	raw, _ := json.Marshal(steps)
	for _, id := range []string{right, still, tail, pic, title, bgm} {
		if bytes.Contains(raw, []byte(id)) {
			t.Fatal("步骤里留着草案编号，执行时会找不到", id)
		}
	}
	plan, err := e.submitPlanAt(p.ID, "花花 Agent", "工具", "", steps, true, nil, func(*EditPlan) {})
	if err != nil {
		t.Fatal(err)
	}
	if last := plan.Steps[len(plan.Steps)-1]; last.RoleName != "交付" {
		t.Fatalf("%+v", last)
	}
	if err = e.ApprovePlan(plan.ID, 6, 5); err != nil {
		t.Fatal(err)
	}
	if done := planEnded(t, e, plan.ID); done.Status != "done" {
		t.Fatal(done.Status, done.Error)
	}
	got, _ := e.GetProject(p.ID)
	want := cloneProject(b.s.work)
	keep := map[string]bool{first: true}
	for _, t := range now.Tracks {
		keep[t.ID] = true
	}
	for _, q := range []*Project{got, want} { // 响度在执行时才测量
		_, _, c := q.FindClip(first)
		c.Volume = 0
	}
	if x, y := canonical(got, keep), canonical(want, keep); x != y {
		t.Fatalf("执行结果和草案不一致\n%s\n%s", x, y)
	}
	if got.FindMedia(song) == nil {
		t.Fatal("音乐没有登记到草稿")
	}
	// 导出在计划完成之后才登记
	jobs := e.Export.List()
	for end := time.Now().Add(5 * time.Second); len(jobs) == 0 && time.Now().Before(end); jobs = e.Export.List() {
		time.Sleep(10 * time.Millisecond)
	}
	if len(jobs) != 1 || jobs[0].Options.Resolution != "1080" || jobs[0].Options.Quality != "standard" || jobs[0].By != "花花 Agent" {
		t.Fatalf("%+v", jobs)
	}
	_ = e.Export.Cancel(jobs[0].ID)
	waitExport(t, e, jobs[0].ID) // 停下来再清理目录
}

func TestAgentLook(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	wide, big := filepath.Join(dir, "宽.mp4"), filepath.Join(dir, "大图.png")
	// 每秒一种灰度，能认出抽到了第几秒
	synth(t, e, wide, "-f", "lavfi", "-i", "color=c=black:s=720x400:r=25:d=12", "-vf", "geq=lum='20*floor(T)+20':cb=128:cr=128", "-c:v", "libx264", "-preset", "ultrafast")
	synth(t, e, big, "-f", "lavfi", "-i", "color=c=red:s=2000x1000", "-frames:v", "1")
	open := func(b []byte) image.Image {
		t.Helper()
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	m := &Media{ID: "v", Name: "宽", Kind: "video", Path: wide, DurationUs: 12 * Second}
	v, err := e.lookAtMedia(context.Background(), m, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	img := open(v.JPEG)
	if img.Bounds().Dx() != 4*360+3*4 || img.Bounds().Dy() != 2*200+4 || fmt.Sprint(v.Times) != "[1 3 5 7 9 11]" {
		t.Fatal(img.Bounds(), v.Times)
	}
	for i, at := range v.Times {
		x, y := (i%4)*364+180, (i/4)*204+150
		g := int(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y)
		if want := int((20*math.Floor(at) + 20 - 16) * 255 / 219); g < want-8 || g > want+8 {
			t.Fatalf("第 %d 格灰度 %d，应约 %d", i+1, g, want)
		}
		if r, _, _, _ := img.At((i%4)*364+1, (i/4)*204+1).RGBA(); r>>8 > 60 {
			t.Fatal("没有角标底色")
		}
	}
	if v, err = e.lookAtMedia(context.Background(), m, 3, []float64{0, 11.99}); err != nil || len(v.Times) != 2 || open(v.JPEG).Bounds().Dx() != 724 {
		t.Fatal(err, v)
	}
	for _, bad := range [][]float64{{13}, {-1}, make([]float64, 13)} {
		if _, err = e.lookAtMedia(context.Background(), m, 0, bad); err == nil {
			t.Fatal("越界时间没有报错", bad)
		}
	}
	if v, err = e.lookAtMedia(context.Background(), &Media{Kind: "image", Path: big}, 0, nil); err != nil || open(v.JPEG).Bounds().Dx() != 768 {
		t.Fatal(err)
	}
	if _, err = e.lookAtMedia(context.Background(), &Media{Kind: "audio", Path: big}, 0, nil); err == nil {
		t.Fatal("声音没有画面")
	}

	// MCP 用同一套实现
	p, _ := e.CreateProject("看", "16:9")
	if _, err = e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{m}); err != nil {
		t.Fatal(err)
	}
	s := NewMCPServer(e)
	tool := func(name, args string) string {
		r := s.Handle(context.Background(), "测试", rpcReq{ID: json.RawMessage("1"), Method: "tools/call", Params: json.RawMessage(`{"name":"` + name + `","arguments":` + args + `}`)})
		b, _ := json.Marshal(r)
		return string(b)
	}
	if out := tool("note_media", `{"projectId":"`+p.ID+`","mediaId":"v","text":"灰度渐变"}`); strings.Contains(out, "isError") {
		t.Fatal(out)
	}
	out := tool("look_at_media", `{"projectId":"`+p.ID+`","mediaId":"v","frames":2}`)
	if !strings.Contains(out, `"type":"image"`) || !strings.Contains(out, "3.0s、9.0s") || !strings.Contains(out, "已有笔记：灰度渐变") {
		t.Fatal(out[:min(400, len(out))])
	}
}

// 成片画面要和真正导出的那一帧一样：倒放、变速、转场、推拉、画中画都在内。
func TestAgentStillMatchesExport(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	a, c := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "c.mp4")
	synth(t, e, a, "-f", "lavfi", "-i", "color=c=red:s=640x360:r=25:d=6", "-vf", "geq=r='40*T':g='X/3':b='Y/2'", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	synth(t, e, c, "-f", "lavfi", "-i", "color=c=blue:s=360x640:r=25:d=6", "-vf", "geq=r='X/2':g='30*T':b='200-Y/4'", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	p, _ := e.CreateProject("画面", "16:9")
	_, media, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{a, c})
	if err != nil {
		t.Fatal(err)
	}
	do := func(typ string, args map[string]any) *OpResult {
		t.Helper()
		_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op(typ, args)})
		if err != nil {
			t.Fatal(err)
		}
		return r[0]
	}
	one := do("add_clip", map[string]any{"mediaId": media[0].ID, "durationUs": 4 * Second}).ClipIDs[0]
	two := do("add_clip", map[string]any{"mediaId": media[1].ID, "durationUs": 4 * Second}).ClipIDs[0]
	do("set_clip", map[string]any{"clipId": one, "patch": map[string]any{"speed": 2, "grade": map[string]any{"look": "warm", "intensity": 1}}})
	do("set_clip", map[string]any{"clipId": two, "patch": map[string]any{"reversed": true, "transitionIn": map[string]any{"kind": "dissolve", "durationUs": Second}, "anim": map[string]any{"combo": "zoom_slow"}}})
	pip := do("add_clip", map[string]any{"mediaId": media[0].ID, "durationUs": 2 * Second}).ClipIDs[0]
	do("move_clip", map[string]any{"clipId": pip, "startUs": 3 * Second, "newTrack": true})
	do("set_clip", map[string]any{"clipId": pip, "patch": map[string]any{"transform": map[string]any{"scale": .3, "x": .6, "y": .6}}})
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Resolution: "480", Quality: "max", FPS: 25})
	if err != nil {
		t.Fatal(err)
	}
	j := waitExport(t, e, job.ID)
	if j.Status != "done" {
		t.Fatal(j.Error)
	}
	now, _ := e.GetProject(p.ID)
	for _, at := range []float64{.52, 1.8, 2.52, 4, 5.8} {
		b, note, err := e.renderStill(context.Background(), now, micro(at))
		if err != nil || note != "" {
			t.Fatal(at, err, note)
		}
		got, err := png.Decode(bytes.NewReader(b))
		if err != nil || got.Bounds().Dx() != 640 || got.Bounds().Dy() != 360 {
			t.Fatal(err, got.Bounds())
		}
		raw, err := exec.Command(e.FFmpeg.FFmpegPath, "-loglevel", "error", "-ss", fmt.Sprint(at), "-i", j.Output, "-frames:v", "1", "-vf", "scale=640:360", "-c:v", "png", "-f", "image2pipe", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		want, _ := png.Decode(bytes.NewReader(raw))
		diff := 0.0
		for y := 0; y < 360; y += 6 {
			for x := 0; x < 640; x += 6 {
				r1, g1, b1, _ := got.At(x, y).RGBA()
				r2, g2, b2, _ := want.At(x, y).RGBA()
				diff += math.Abs(float64(r1)-float64(r2)) + math.Abs(float64(g1)-float64(g2)) + math.Abs(float64(b1)-float64(b2))
			}
		}
		if diff /= 60 * 107 * 3 * 256; diff > 6 {
			_ = os.WriteFile(filepath.Join(os.TempDir(), "still.png"), b, 0o644)
			_ = os.WriteFile(filepath.Join(os.TempDir(), "export.png"), raw, 0o644)
			t.Fatalf("%.2f 秒和导出相差 %.1f", at, diff)
		}
	}
	// 有文字但界面没开：如实说明，并给出应有的文字
	do("add_text", map[string]any{"text": "字幕在这里", "startUs": 0, "durationUs": 2 * Second})
	now, _ = e.GetProject(p.ID)
	if _, note, err := e.renderStill(context.Background(), now, Second); err != nil || !strings.Contains(note, "没有画出文字") || !strings.Contains(note, "字幕在这里") {
		t.Fatal(note, err)
	}
	if _, _, err = e.renderStill(context.Background(), now, 100*Second); err == nil {
		t.Fatal("超出成片")
	}
}

// 执行时程序退出：磁盘上有完成标记就补结算，没有就按没完成退回。
func TestAgentReopenAfterCrash(t *testing.T) {
	SetAgentRetry(time.Hour) // 这里只看状态，不等联网重试
	defer SetAgentRetry(2 * time.Second)
	for _, finished := range []bool{true, false} {
		e := testEngine(t)
		p := withMedia(t, e, 5)
		s := &agentSession{AgentRun: AgentRun{ID: "cut_crash", ProjectID: p.ID, Status: agentRunning, PlanID: "plan_x", CreatedAt: time.Now()}, Owner: "u", Base: timelineHash(p), Digest: "abc", Plan: &EditPlan{ID: "plan_x", ProjectID: p.ID, TaskID: "cut_crash", Status: "running"}}
		if err := e.saveAgentLocked(s); err != nil {
			t.Fatal(err)
		}
		if finished {
			e.mu.Lock()
			e.projects[p.ID].AppliedTasks = map[string]string{"cut_crash": "abc"}
			_ = e.saveLocked(e.projects[p.ID])
			e.mu.Unlock()
		}
		again, err := NewEngine(e.DataDir, "test")
		if err != nil {
			t.Fatal(err)
		}
		v := again.ListAgents(p.ID)
		if len(v) != 1 {
			t.Fatal(len(v))
		}
		want := map[bool][2]string{true: {agentDone, "charging"}, false: {agentStopped, "returning"}}[finished]
		if v[0].Status != want[0] || v[0].Billing != want[1] {
			t.Fatalf("%v %+v", finished, v[0])
		}
	}
}

func TestAgentShrinkKeepsEssentials(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 5)
	b := newAgentBench(t, e, p)
	long := strings.Repeat("台词", 3000)
	for i := range 60 {
		b.s.Rounds = append(b.s.Rounds, agentRound{Calls: []cutjob.AgentCall{{ID: fmt.Sprintf("c%d_0", i+1), Name: "get_transcript", Args: json.RawMessage("{}")}}, Results: []agentReply{{Call: fmt.Sprintf("c%d_0", i+1), Text: long}}})
	}
	b.s.Seq, b.s.KeepText = 61, 20000
	e.shrinkAgentLocked(b.s)
	total := len(b.s.Earlier)
	for _, r := range b.s.Rounds {
		total += r.size()
	}
	if last := b.s.Rounds[len(b.s.Rounds)-1]; last.Results[0].Text != long || total > 20000+len(long) || b.s.Earlier == "" && len(b.s.Rounds) == 60 {
		t.Fatal(total, len(b.s.Rounds))
	}
	if req := e.agentRequestLocked(b.s); !req.Valid() {
		t.Fatal("整理后的请求无效")
	}
	for n := 0; b.s.tighten(); n++ {
		if n > 20 {
			t.Fatal("整理没有尽头")
		}
	}
}
