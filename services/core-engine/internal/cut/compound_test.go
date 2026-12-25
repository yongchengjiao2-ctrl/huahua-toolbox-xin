package cut

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 主轨三段（0-5、5-8、8-12），画中画 1-3，音乐 0-10，字幕 6-8。
func compoundFixture(t *testing.T) (*Engine, string, map[string]string) {
	t.Helper()
	e := testEngine(t)
	p := withMedia(t, e, 5, 3, 4)
	ids := map[string]string{}
	do := func(name, typ string, args map[string]any) *OpResult {
		t.Helper()
		_, r, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op(typ, args)})
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if name != "" && len(r[0].ClipIDs) > 0 {
			ids[name] = r[0].ClipIDs[0]
		}
		return r[0]
	}
	for i, n := range []string{"一", "二", "三"} {
		do(n, "add_clip", map[string]any{"mediaId": "m" + string(rune('a'+i))})
	}
	pip := do("", "add_track", map[string]any{"kind": "video", "name": "小窗"}).TrackID
	do("小", "add_clip", map[string]any{"mediaId": "mb", "trackId": pip, "startUs": Second, "durationUs": 2 * Second})
	do("乐", "add_clip", map[string]any{"mediaId": "mc", "asAudio": true, "startUs": 0})
	do("字", "add_text", map[string]any{"text": "字幕", "startUs": 6 * Second, "durationUs": 2 * Second})
	return e, p.ID, ids
}

// 每段一行：轨道类型、名字、起点、入点、时长、编号
func layoutOf(p *Project) string {
	var b strings.Builder
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			j, _ := json.Marshal([]any{t.Kind, t.Name, c.ID, c.StartUs, c.InUs, c.DurationUs, c.Speed, c.Volume, c.Transition})
			b.Write(append(j, '\n'))
		}
	}
	return b.String()
}

func TestCompoundCreateDissolveUndo(t *testing.T) {
	e, pid, id := compoundFixture(t)
	get := func() *Project { p, _ := e.GetProject(pid); return p }
	run := func(typ string, args map[string]any) (*OpResult, error) {
		_, r, err := e.Do(pid, Actor{Kind: "ui"}, "", []Op{op(typ, args)})
		if err != nil {
			return nil, err
		}
		return r[0], nil
	}
	must := func(typ string, args map[string]any) *OpResult {
		t.Helper()
		r, err := run(typ, args)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		return r
	}
	must("set_clip", map[string]any{"clipId": id["二"], "patch": map[string]any{"transitionIn": map[string]any{"kind": "dissolve", "durationUs": Second}}})
	before := layoutOf(get())
	if strings.Contains(string(snapshot(get())), "compound") {
		t.Error("没有复合片段的草稿不该多出字段")
	}
	cid := must("create_compound", map[string]any{"clipIds": []string{id["二"], id["三"], id["字"]}}).ClipIDs[0]
	p := get()
	tr, i, c := p.FindClip(cid)
	if !tr.Main || i != 1 || c.StartUs != 5*Second || c.DurationUs != 7*Second || c.Name != "复合片段 1" || c.Transition == nil || c.Transition.Kind != "dissolve" {
		t.Fatalf("合成后应在主轨第二段、带着原来的转场：%+v", c)
	}
	in := p.inside(c)
	if m := in.MainTrack(); m == nil || len(m.Clips) != 2 || m.Free || m.Clips[0].StartUs != 0 || m.Clips[0].Transition != nil || m.Clips[1].StartUs != 3*Second {
		t.Fatalf("里面的主轨不对：%+v", m)
	}
	if x := in.Tracks[0]; x.Kind != TrackText || x.Clips[0].StartUs != Second || x.Clips[0].ID != id["字"] {
		t.Errorf("字幕要跟进去，时间从复合片段开头算：%+v", x)
	}
	if _, _, err := e.Undo(pid, Actor{Kind: "ui"}); err != nil || layoutOf(get()) != before {
		t.Error("撤销一步要完全回到合成之前")
	}
	if _, _, err := e.Redo(pid, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	must("dissolve_compound", map[string]any{"clipId": cid})
	after := get()
	_, _, two := after.FindClip(id["二"])
	_, _, word := after.FindClip(id["字"])
	if two == nil || two.StartUs != 5*Second || two.Transition == nil || word == nil || word.StartUs != 6*Second || len(after.MainTrack().Clips) != 3 {
		t.Errorf("解除后要回到原来的位置：\n%s\n原来\n%s", layoutOf(after), before)
	}
	// 没碰主轨：放在画中画轨，别的都不动
	r := must("create_compound", map[string]any{"clipIds": []string{id["小"], id["乐"]}, "name": "小窗组"})
	tr, _, c = get().FindClip(r.ClipIDs[0])
	if tr.Main || tr.Kind != TrackVideo || tr.Name != "小窗" || c.Name != "小窗组" || c.StartUs != 0 || c.DurationUs != 4*Second {
		t.Errorf("画中画和音乐合成后放在画中画轨：%+v %+v", tr, c)
	}
	// 只有声音：放在声音轨
	must("dissolve_compound", map[string]any{"clipId": c.ID})
	r = must("create_compound", map[string]any{"clipIds": []string{id["乐"]}})
	if tr, _, _ = get().FindClip(r.ClipIDs[0]); tr.Kind != TrackAudio {
		t.Errorf("纯声音的复合片段放在声音轨：%+v", tr)
	}
	for what, args := range map[string]map[string]any{"没选": {"clipIds": []string{}}, "不存在": {"clipIds": []string{"x"}}, "已经是复合片段": {"clipIds": []string{r.ClipIDs[0]}}} {
		if _, err := run("create_compound", args); err == nil {
			t.Errorf("%s：应报错", what)
		}
	}
	if _, err := run("dissolve_compound", map[string]any{"clipId": id["一"]}); err == nil {
		t.Error("普通片段不能解除")
	}
}

func TestCompoundEditInside(t *testing.T) {
	e, pid, id := compoundFixture(t)
	get := func() *Project { p, _ := e.GetProject(pid); return p }
	do := func(typ string, args map[string]any) (*OpResult, error) {
		_, r, err := e.Do(pid, Actor{Kind: "ui"}, "", []Op{op(typ, args)})
		if err != nil {
			return nil, err
		}
		return r[0], nil
	}
	must := func(typ string, args map[string]any) *OpResult {
		t.Helper()
		r, err := do(typ, args)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		return r
	}
	outer := must("create_compound", map[string]any{"clipIds": []string{id["一"], id["二"], id["小"]}}).ClipIDs[0]
	inner := must("create_compound", map[string]any{"clipIds": []string{id["二"]}, "compoundId": outer}).ClipIDs[0]
	clipOf := func(cid string) *Clip {
		p := get()
		if path := compoundPath(p.Tracks, cid); path != nil {
			return path[len(path)-1].clip
		}
		return nil
	}
	if c := clipOf(inner); c == nil || len(compoundPath(get().Tracks, inner)) != 2 {
		t.Fatal("可以嵌套")
	}
	// 最里层加长，一层层往外跟着变长，主轨后面的片段顺延
	must("add_clip", map[string]any{"mediaId": "mc", "compoundId": inner})
	_, _, three := get().FindClip(id["三"])
	if clipOf(inner).DurationUs != 7*Second || clipOf(outer).DurationUs != 12*Second || three.StartUs != 12*Second {
		t.Errorf("长度没有跟着变：%d %d %d", clipOf(inner).DurationUs, clipOf(outer).DurationUs, three.StartUs)
	}
	if _, _, err := e.Undo(pid, Actor{Kind: "ui"}); err != nil || clipOf(outer).DurationUs != 8*Second {
		t.Error("在里面改一步，撤销一步")
	}
	// 裁掉尾巴以后，里面变长不影响外面
	must("trim_clip", map[string]any{"clipId": outer, "side": "right", "toUs": 4 * Second})
	must("add_clip", map[string]any{"mediaId": "mc", "compoundId": outer})
	if clipOf(outer).DurationUs != 4*Second {
		t.Errorf("裁过尾巴的不该变长：%d", clipOf(outer).DurationUs)
	}
	must("trim_clip", map[string]any{"clipId": outer, "side": "right", "toUs": 90 * Second})
	if clipOf(outer).DurationUs != 12*Second {
		t.Errorf("最多拉到内容结尾：%d", clipOf(outer).DurationUs)
	}
	// 变速、曲线、倒放、改名和普通视频一样；内容不能从外面整个换掉
	must("set_clip", map[string]any{"clipId": outer, "patch": map[string]any{"speed": 2, "name": "开场", "kind": "video", "compound": nil}})
	if c := clipOf(outer); c == nil || c.DurationUs != 6*Second || c.Name != "开场" || c.Compound == nil {
		t.Errorf("变速或改名不对：%+v", c)
	}
	must("set_clip", map[string]any{"clipId": outer, "patch": map[string]any{"speed": 1}})
	// 复制、分割后各改各的，编号不重复
	dup := must("duplicate_clip", map[string]any{"clipId": outer}).ClipIDs[0]
	parts := must("split_clip", map[string]any{"clipId": outer, "atUs": 3 * Second}).ClipIDs
	seen := map[string]bool{}
	get().eachClip(func(_ *Track, c *Clip) {
		if seen[c.ID] {
			t.Errorf("编号重复 %s", c.ID)
		}
		seen[c.ID] = true
	})
	must("delete_clips", map[string]any{"clipIds": []string{id["一"]}, "compoundId": outer})
	if n := len(clipOf(dup).Compound.Tracks[1].Clips); n != 3 {
		t.Errorf("改一份影响了另一份：剩 %d 段", n)
	}
	if c := clipOf(parts[1]); c.InUs != 3*Second || c.Compound.endUs() != 12*Second {
		t.Errorf("分割后右半：%+v", c)
	}
	// 不能删空，也不能在里面改画幅、打标记
	all := []string{}
	for _, tr := range clipOf(inner).Compound.Tracks {
		for _, c := range tr.Clips {
			all = append(all, c.ID)
		}
	}
	for typ, args := range map[string]map[string]any{"delete_clips": {"clipIds": all, "compoundId": inner}, "set_project": {"ratio": "1:1", "compoundId": outer}, "add_marker": {"atUs": 0, "compoundId": outer}, "add_text": {"text": "x", "compoundId": "没有"}} {
		if _, err := do(typ, args); err == nil {
			t.Errorf("%s 应报错", typ)
		}
	}
	// 套太多层
	deep := inner
	var err error
	for range compoundDepth + 2 {
		var r *OpResult
		if r, err = do("create_compound", map[string]any{"clipIds": append([]string{}, id["二"]), "compoundId": deep}); err != nil {
			break
		}
		deep = r.ClipIDs[0]
	}
	if err == nil || !strings.Contains(err.Error(), "层") {
		t.Errorf("套太多层要拒绝：%v", err)
	}
	// 删素材：里面用到的也算，也一起删
	if _, err := do("delete_media", map[string]any{"mediaIds": []string{"ma"}}); err == nil || !strings.Contains(err.Error(), "在用") {
		t.Errorf("素材在复合片段里用着，不能直接删：%v", err)
	}
	must("delete_media", map[string]any{"mediaIds": []string{"ma"}, "removeClips": true})
	get().eachClip(func(_ *Track, c *Clip) {
		if c.MediaID == "ma" {
			t.Error("复合片段里还留着删掉的素材")
		}
	})
	// 保存、重开后还在
	b := snapshot(get())
	if string(snapshot(restore(b))) != string(b) {
		t.Error("存盘再读出来不一样")
	}
}

func TestCompoundDissolveTrimmed(t *testing.T) {
	e, pid, id := compoundFixture(t)
	do := func(typ string, args map[string]any) *OpResult {
		t.Helper()
		_, r, err := e.Do(pid, Actor{Kind: "ui"}, "", []Op{op(typ, args)})
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		return r[0]
	}
	cid := do("create_compound", map[string]any{"clipIds": []string{id["小"], id["字"]}}).ClipIDs[0]
	do("trim_clip", map[string]any{"clipId": cid, "side": "left", "toUs": 2 * Second})
	do("set_clip", map[string]any{"clipId": cid, "patch": map[string]any{"speed": 2, "volume": 0.5, "transform": map[string]any{"scale": 0.5}}})
	r := do("dissolve_compound", map[string]any{"clipId": cid})
	p, _ := e.GetProject(pid)
	_, _, a := p.FindClip(id["小"])
	_, _, b := p.FindClip(id["字"])
	if a.StartUs != 2*Second || a.InUs != Second || a.DurationUs != Second/2 || a.Speed != 2 || a.Volume != 0.5 {
		t.Errorf("裁剪、变速、音量要算进每一段：%+v", a)
	}
	if b.StartUs != 4*Second || b.DurationUs != Second || !strings.Contains(r.Info, "画面调整") {
		t.Errorf("字幕 %d %d，说明「%s」", b.StartUs, b.DurationUs, r.Info)
	}
}

func compareExports(t *testing.T, e *Engine, what string, a, b *Project, most float64) {
	t.Helper()
	video := ExportOptions{Format: "mp4", Resolution: "source", FPS: 30, Quality: "max"}
	x, y := grayFrames(t, e, exportSnap(t, e, a, video).Output), grayFrames(t, e, exportSnap(t, e, b, video).Output)
	if len(x) != len(y) {
		t.Errorf("%s：%d 帧和 %d 帧", what, len(x), len(y))
	}
	worst, at := 0.0, 0
	for i := range min(len(x), len(y)) {
		if d := frameDiff(x[i], y[i]); d > worst {
			worst, at = d, i
		}
	}
	u, v := wavSamples(t, exportSnap(t, e, a, ExportOptions{Format: "wav", FPS: 30}).Output), wavSamples(t, exportSnap(t, e, b, ExportOptions{Format: "wav", FPS: 30}).Output)
	loud, sum := 0.0, 0.0
	for i := range min(len(u), len(v)) {
		loud, sum = math.Max(loud, math.Abs(float64(u[i]))), sum+math.Abs(float64(u[i])-float64(v[i]))
	}
	avg := sum / float64(max(1, len(u)))
	t.Logf("%s：画面最多差 %.2f（第 %d 帧），声音平均差 %.1f / 峰值 %.0f，长度差 %d", what, worst, at, avg, loud, len(u)-len(v))
	if worst > most || avg > loud*0.01 || len(u) != len(v) {
		t.Errorf("%s 和不合成时不一样", what)
	}
}

func compoundFilm(t *testing.T) (*Engine, *Project, func(p *Project, ids ...string) (*Project, *Clip)) {
	t.Helper()
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p := regionFixture(t, e)
	// 上面叠一个旋转的小窗，半透明，验证透明度
	pip := &Clip{ID: "pip", MediaID: "v", Kind: "video", StartUs: 2 * Second, InUs: 3 * Second, DurationUs: 3 * Second, Speed: 1, Volume: 0, Transform: Transform{X: 0.4, Y: 0.3, Scale: 0.4, Rotation: 20, Opacity: 0.6}}
	p.Tracks = append([]*Track{p.Tracks[0], {ID: "pipt", Name: "小窗", Kind: TrackVideo, Clips: []*Clip{pip}}}, p.Tracks[1:]...)
	return e, p, func(p *Project, ids ...string) (*Project, *Clip) {
		t.Helper()
		q := cloneProject(p)
		r, err := Apply(q, op("create_compound", map[string]any{"clipIds": ids}))
		if err != nil {
			t.Fatal(err)
		}
		_, _, c := q.FindClip(r.ClipIDs[0])
		return q, c
	}
}

var bakeKeys = []Keyframe{{AtUs: 0, Property: "opacity", Value: 1}} // 看起来没变，但逼着走中间视频

// 合成前后的成片要一样：外面没改动的直接摊平。
func TestCompoundExportPlain(t *testing.T) {
	e, p, make := compoundFilm(t)
	q, _ := make(p, "a", "b", "c", "d", "m")
	compareExports(t, e, "摊平", p, q, 0.6)
}

// 先渲染成中间视频的：半透明、变速、曲线、倒放、转场都在里面。
func TestCompoundExportBaked(t *testing.T) {
	e, p, make := compoundFilm(t)
	q, c := make(p, "a", "b", "c", "d", "m", "pip")
	c.Keyframes = bakeKeys
	// 外面盖着光晕，会把中间视频取整的误差放大：实测 1.72，没有光晕时 1.33
	compareExports(t, e, "中间视频", p, q, 1.9)
}

// 特效轨也合进去：画面铺满时和不合成一样。
func TestCompoundExportEffect(t *testing.T) {
	e, p, make := compoundFilm(t)
	p.MainTrack().Clips[0].Keyframes = nil
	q, c := make(p, "a", "b", "c", "d", "pip", "e")
	c.Keyframes = bakeKeys
	compareExports(t, e, "带特效", p, q, 1.5)
}

func TestCompoundExportNested(t *testing.T) {
	e, p, make := compoundFilm(t)
	q, c := make(p, "a", "b", "c", "d")
	c.Keyframes = bakeKeys
	q, c = make(q, c.ID, "pip", "m")
	c.Keyframes = bakeKeys
	compareExports(t, e, "嵌套两层", p, q, 2)
}

// 外面的变速、倒放、裁剪、缩放、调色、蒙版，和把里面先导出成视频、再做同样的事一样。
func compoundOuter(t *testing.T, what string, set func(c *Clip)) {
	e, p, make := compoundFilm(t)
	p.Tracks = p.Tracks[2:] // 不带特效和小窗
	film := exportSnap(t, e, p, ExportOptions{Format: "mp4", Resolution: "source", FPS: 30, Quality: "max"}).Output
	q, c := make(p, "a", "b", "c", "d", "m")
	flat := cloneProject(p)
	flat.Media = append(flat.Media, &Media{ID: "film", Name: "film", Kind: "video", Path: film, HasAudio: true, DurationUs: p.DurationUs(), Width: 640, Height: 360})
	k := *c
	k.Compound, k.Kind, k.MediaID = nil, "video", "film"
	flat.Tracks = []*Track{{ID: "main", Name: "主轨", Kind: TrackVideo, Main: true, Clips: []*Clip{&k}}}
	set(c)
	set(&k)
	video := ExportOptions{Format: "mp4", Resolution: "source", FPS: 30, Quality: "max"}
	a, b := grayFrames(t, e, exportSnap(t, e, q, video).Output), grayFrames(t, e, exportSnap(t, e, flat, video).Output)
	worst := 0.0
	for i := range min(len(a), len(b)) {
		worst = math.Max(worst, frameDiff(a[i], b[i]))
	}
	t.Logf("%s：%d 帧 / %d 帧，最多差 %.2f", what, len(a), len(b), worst)
	if len(a) != len(b) || worst > 3 {
		t.Errorf("%s 不一致", what)
	}
}

func TestCompoundOuterSpeed(t *testing.T) {
	compoundOuter(t, "裁剪加两倍速", func(c *Clip) { c.InUs, c.DurationUs, c.Speed, c.Volume, c.FadeInUs = Second, 3*Second, 2, 0.5, Second })
}

func TestCompoundOuterLook(t *testing.T) {
	compoundOuter(t, "缩放旋转调色蒙版", func(c *Clip) {
		c.InUs, c.DurationUs = 4*Second, 4*Second
		c.Transform = Transform{X: 0.2, Scale: 0.7, Rotation: 15, Opacity: 0.8}
		c.Grade = &Grade{Look: "film", Intensity: 1}
		c.Mask = &Mask{Shape: "circle", H: 0.8}
	})
}

func TestCompoundOuterReverse(t *testing.T) {
	compoundOuter(t, "倒放", func(c *Clip) { c.InUs, c.DurationUs, c.Reversed = 4*Second, 4*Second, true })
}

// 定格、取一帧画面、选定区域。
func TestCompoundFreeze(t *testing.T) {
	e, p, make := compoundFilm(t)
	q, c := make(p, "a", "b", "c", "d", "m", "pip", "e")
	r, err := Apply(q, op("freeze_frame", map[string]any{"clipId": c.ID, "atUs": 4 * Second}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, f := q.FindClip(r.ClipIDs[0]); f.Kind != "freeze" || f.Compound == nil || f.InUs != 4*Second {
		t.Fatalf("定格 %+v", f)
	}
	j := exportSnap(t, e, q, ExportOptions{Format: "mp4", Resolution: "source", FPS: 30, Quality: "max", StartUs: 3 * Second, EndUs: 7 * Second})
	f := grayFrames(t, e, j.Output)
	// 没合成时第 4 秒的那一帧，就是定格应该停住的画面
	want := grayFrames(t, e, exportSnap(t, e, p, ExportOptions{Format: "mp4", Resolution: "source", FPS: 30, Quality: "max", StartUs: 4 * Second, EndUs: 4*Second + 100_000}).Output)[0]
	if len(j.Warnings) > 0 || len(f) != 120 || frameDiff(f[35], f[100]) > 1 || frameDiff(f[35], want) > 2 {
		t.Errorf("定格画面不对：%v %d 帧，自己前后差 %.2f，和原画面差 %.2f", j.Warnings, len(f), frameDiff(f[35], f[100]), frameDiff(f[35], want))
	}
	if b, _, err := e.renderStill(t.Context(), q, 5*Second); err != nil || len(b) < 1000 {
		t.Errorf("看不到定格画面：%v", err)
	}
	if b, _, err := e.renderStill(t.Context(), q, 2*Second); err != nil || len(b) < 1000 {
		t.Errorf("看不到复合片段的画面：%v", err)
	}
}

// 剪映草稿：没改过的拆成普通轨道，改过画面的合成一段视频；都要说明，总长不变。
func TestCompoundJianying(t *testing.T) {
	e, p, make := compoundFilm(t)
	q, c := make(p, "pip", "m")
	c.InUs, c.StartUs, c.DurationUs = Second, c.StartUs+Second, c.DurationUs-Second // 裁过头也能拆
	q, _ = make(q, "a")
	j := exportSnap(t, e, q, ExportOptions{Format: "jianying"})
	var got struct {
		Duration int64 `json:"duration"`
		Tracks   []struct {
			Name, Type string
			Segments   []struct {
				MaterialID string                          `json:"material_id"`
				Target     struct{ Start, Duration int64 } `json:"target_timerange"`
			} `json:"segments"`
		} `json:"tracks"`
		Materials struct {
			Videos []struct{ ID, Path, Type string } `json:"videos"`
		} `json:"materials"`
	}
	loadJSON(t, filepath.Join(j.Output, "draft_content.json"), &got)
	if got.Duration != q.DurationUs() {
		t.Errorf("总长 %d，应为 %d", got.Duration, q.DurationUs())
	}
	names, baked := "", ""
	for _, x := range got.Tracks {
		names += x.Name + "/" + x.Type + " "
	}
	for _, v := range got.Materials.Videos {
		if strings.Contains(v.Path, "/Resources/huahua/compound_") {
			baked = v.Path
		}
	}
	notes := strings.Join(j.Warnings, "；")
	if !strings.Contains(names, c.Name+"/video") || !strings.Contains(names, "配乐/audio") || !strings.Contains(notes, "拆成了 2 条普通轨道") || !strings.Contains(notes, "合成了一段视频") {
		t.Errorf("轨道 %s；说明 %s", names, notes)
	}
	info, err := e.probeSrc(t.Context(), baked)
	if err != nil || !strings.HasSuffix(baked, ".mov") || !info.Alpha || info.W != 640 || info.H != 360 {
		t.Errorf("没铺满的画面要存成带透明度的视频：%s %+v %v", baked, info, err)
	}
}

func TestCompoundMCP(t *testing.T) {
	e, pid, id := compoundFixture(t)
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(args)
		for _, x := range mcpTools() {
			if x.Name == name {
				v, err := x.run(t.Context(), e, "测试", b)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				j, _ := json.Marshal(v)
				var out map[string]any
				_ = json.Unmarshal(j, &out)
				return out
			}
		}
		t.Fatalf("没有工具 %s", name)
		return nil
	}
	r := call("create_compound", map[string]any{"clipIds": []string{id["二"], id["字"]}, "name": "高潮"})
	cid := r["result"].(map[string]any)["clipIds"].([]any)[0].(string)
	call("set_clip", map[string]any{"clipId": id["字"], "compoundId": cid, "patch": map[string]any{"text": "改过"}})
	call("batch_edit", map[string]any{"ops": []any{map[string]any{"type": "add_text", "args": map[string]any{"text": "新加", "startUs": 0, "compoundId": cid}}, map[string]any{"type": "set_clip", "args": map[string]any{"clipId": cid, "patch": map[string]any{"volume": 0.5}}}}})
	b, _ := json.Marshal(call("get_project", nil))
	if s := string(b); !strings.Contains(s, "改过") || !strings.Contains(s, "新加") || !strings.Contains(s, `"kind":"compound"`) {
		t.Error("读不出里面的内容")
	}
	p, _ := e.GetProject(pid)
	b, _ = json.Marshal(agentTimeline(p, "", nil, nil))
	if s := string(b); !strings.Contains(s, "新加") || !strings.Contains(s, "高潮") {
		t.Errorf("Agent 看不到里面：%s", s)
	}
	_, out := p.hostOf(id["字"])
	if at := crewTarget(p, &OpResult{ClipIDs: []string{id["字"]}}); at == nil || at.ClipID != cid || at.StartUs != out.StartUs {
		t.Errorf("在里面改时，光标落在外面那一段上：%+v", at)
	}
	call("dissolve_compound", map[string]any{"clipId": cid})
	p, _ = e.GetProject(pid)
	if hasCompound(p.Tracks) {
		t.Error("没有解除")
	}
}

// 旧版改过草稿、内容从 project.json 里丢了以后，新版打开能找回来。
func TestCompoundRecover(t *testing.T) {
	e, pid, id := compoundFixture(t)
	_, r, err := e.Do(pid, Actor{Kind: "ui"}, "", []Op{op("create_compound", map[string]any{"clipIds": []string{id["二"], id["字"]}})})
	if err != nil {
		t.Fatal(err)
	}
	cid := r[0].ClipIDs[0]
	p, _ := e.GetProject(pid)
	_, _, c := p.FindClip(cid)
	want, _ := json.Marshal(c.Compound)
	c.Compound = nil // 旧版存盘后的样子
	if err := os.WriteFile(e.projectPath(pid), snapshot(p), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := NewEngine(e.DataDir, "test")
	if err != nil {
		t.Fatal(err)
	}
	p, _ = n.GetProject(pid)
	_, _, c = p.FindClip(cid)
	if got, _ := json.Marshal(c.Compound); string(got) != string(want) {
		t.Fatalf("没有找回：%s", got)
	}
	if _, _, err := n.Do(pid, Actor{Kind: "ui"}, "", []Op{op("dissolve_compound", map[string]any{"clipId": cid})}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(n.compoundsPath(pid)); !os.IsNotExist(err) {
		t.Error("没有复合片段了，不留文件")
	}
}
