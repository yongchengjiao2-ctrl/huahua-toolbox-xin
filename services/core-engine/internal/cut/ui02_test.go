package cut

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 除了用户自己在界面上改，字幕的左右位置都不生效；上下和大小照改；返回里说明。
func TestCaptionsStayCentred(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 60)
	h := NewServer(e, "tok", "").Handler()
	_, sid := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"Codex"}}}`, "")
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		args["projectId"] = p.ID
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		v, _ := rpc(t, h, "tok", string(b), sid)
		r := v["result"].(map[string]any)
		if r["isError"] == true {
			t.Fatalf("%s: %v", tool, r["content"])
		}
		return r["structuredContent"].(map[string]any)
	}
	clip := func(id string) *Clip { now, _ := e.GetProject(p.ID); _, _, c := now.FindClip(id); return c }
	told := func(v map[string]any) bool { b, _ := json.Marshal(v); return strings.Contains(string(b), keptText) }
	var cues []map[string]any
	for i := range 4 {
		cues = append(cues, map[string]any{"startUs": int64(i) * 2 * Second, "durationUs": Second, "en": fmt.Sprintf("Line %d", i), "zh": fmt.Sprintf("第 %d 句", i)})
	}
	if told(call("batch_edit", map[string]any{"ops": []any{map[string]any{"type": "set_bilingual_captions", "args": map[string]any{"cues": cues, "exact": true}}}})) {
		t.Fatal("本来就写在中间，不用说明")
	}
	now, _ := e.GetProject(p.ID)
	en, zh := now.Tracks[0].Clips, now.Tracks[1].Clips
	if now.Tracks[0].Name != trackEnglish || en[0].Transform.Y <= zh[0].Transform.Y {
		t.Fatal("英文要在中文上面")
	}
	side := map[string]any{"transform": map[string]any{"x": 0.4, "y": -0.5, "scale": 1.2}, "style": map[string]any{"align": "right"}, "keyframes": []any{map[string]any{"atUs": 0, "property": "x", "value": 0.3}, map[string]any{"atUs": 0, "property": "opacity", "value": 0.5}}}
	ok := func(id, how string) {
		t.Helper()
		c := clip(id)
		if c.Transform.X != 0 || sideways(c.Style.Align) || hasKeys(c, "x") {
			t.Fatalf("%s：%+v %q %v", how, c.Transform, c.Style.Align, c.Keyframes)
		}
	}
	if v := call("set_clip", map[string]any{"clipId": en[1].ID, "patch": side}); !told(v) {
		t.Fatalf("单步没有说明：%v", v)
	}
	ok(en[1].ID, "单步")
	if c := clip(en[1].ID); c.Transform.Y != -0.5 || c.Transform.Scale != 1.2 || !hasKeys(c, "opacity") {
		t.Fatalf("上下、大小和别的关键帧要照改：%+v %v", c.Transform, c.Keyframes)
	}
	if !told(call("add_keyframe", map[string]any{"clipId": en[2].ID, "property": "x", "atUs": 0, "value": 0.5})) {
		t.Fatal("关键帧没有说明")
	}
	ok(en[2].ID, "关键帧")
	if v := call("batch_edit", map[string]any{"ops": []any{map[string]any{"type": "set_clip", "args": map[string]any{"clipId": zh[2].ID, "patch": side}}}}); !told(v) || v["notice"] == nil {
		t.Fatalf("批量：%v", v)
	}
	ok(zh[2].ID, "批量")
	plan := call("submit_edit_plan", map[string]any{"title": "挪", "steps": []any{map[string]any{"label": "挪", "op": map[string]any{"type": "set_clip", "args": map[string]any{"clipId": zh[3].ID, "patch": side}}}}})
	id := plan["planId"].(string)
	if plan["status"] == "pending" {
		if err := e.ApprovePlan(id, 1, 4); err != nil {
			t.Fatal(err)
		}
	}
	var st map[string]any
	for range 5 {
		if st = call("get_edit_plan_status", map[string]any{"planId": id, "waitMs": 5000}); st["status"] == "done" {
			break
		}
	}
	if st["status"] != "done" || st["notice"] == nil {
		t.Fatalf("计划：%v %v", st["status"], st["notice"])
	}
	ok(zh[3].ID, "计划")
	// 用 add_text 写进字幕轨的，对齐也按居中
	track := call("add_track", map[string]any{"kind": "text", "name": "英文字幕"})["result"].(map[string]any)["trackId"]
	text := call("add_text", map[string]any{"text": "a\nbcd", "trackId": track, "startUs": 30 * Second, "style": map[string]any{"size": 0.05, "color": "#fff", "align": "left"}})["result"].(map[string]any)["clipIds"].([]any)[0].(string)
	ok(text, "add_text")
	// 用户亲口要求时放行；放行以后别的改动不会把它拉回来，复制出来的和它一样，往中间改可以
	if told(call("set_clip", map[string]any{"clipId": en[3].ID, "keepOffCenter": true, "patch": map[string]any{"transform": map[string]any{"x": 0.4}}})) || clip(en[3].ID).Transform.X != 0.4 {
		t.Fatal("keepOffCenter 要放行")
	}
	call("set_clip", map[string]any{"clipId": en[3].ID, "patch": map[string]any{"text": "Hi"}})
	copyID := call("paste_clips", map[string]any{"clipIds": []string{en[3].ID}, "atUs": 40 * Second})["result"].(map[string]any)["clipIds"].([]any)[0].(string)
	if clip(en[3].ID).Transform.X != 0.4 || clip(copyID).Transform.X != 0.4 {
		t.Fatal("改文字、复制都不动左右位置")
	}
	if told(call("set_clip", map[string]any{"clipId": copyID, "patch": map[string]any{"transform": map[string]any{"x": 0}}})) || clip(copyID).Transform.X != 0 {
		t.Fatal("往中间改可以")
	}
	// 标题、花字不受影响
	title := call("add_text", map[string]any{"text": "片名", "trackId": call("add_track", map[string]any{"kind": "text", "name": "标题"})["result"].(map[string]any)["trackId"]})["result"].(map[string]any)["clipIds"].([]any)[0].(string)
	if told(call("set_clip", map[string]any{"clipId": title, "patch": side})) || clip(title).Transform.X != 0.4 {
		t.Fatal("标题照改")
	}
	// 用户自己在界面上挪
	req := httptest.NewRequest("POST", "/api/cut/projects/"+p.ID+"/ops", strings.NewReader(`{"label":"移动位置","ops":[{"type":"set_clip","args":{"clipId":"`+en[0].ID+`","patch":{"transform":{"x":0.3}}}}]}`))
	req.Header.Set("X-Cut-Token", "tok")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || clip(en[0].ID).Transform.X != 0.3 {
		t.Fatalf("界面上的照改：%d %s", w.Code, w.Body)
	}
}

// 外接入口给字幕加左右滑动的动画：换成淡入淡出并说明，第一眼就在中间；上下的、用户自己加的、放行的照做。
func TestCaptionSlidesFade(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 30)
	cues := []CaptionCue{{StartUs: 0, DurationUs: 3 * Second, Text: "你好"}}
	_, res, err := e.Do(p.ID, Actor{Kind: "mcp"}, "字幕", []Op{mustOp("set_captions", map[string]any{"cues": cues, "exact": true})})
	if err != nil {
		t.Fatal(err)
	}
	id := res[0].ClipIDs[0]
	const half = Second / 2
	set := func(anim any, more map[string]any, hand bool) (*Clip, *OpResult) {
		t.Helper()
		args := map[string]any{"clipId": id, "patch": map[string]any{"anim": anim}}
		for k, v := range more {
			args[k] = v
		}
		op := mustOp("set_clip", args)
		op.hand = hand
		now, r, err := e.Do(p.ID, Actor{Kind: "mcp"}, "动画", []Op{op})
		if err != nil {
			t.Fatal(err)
		}
		_, _, c := now.FindClip(id)
		return c, r[0]
	}
	clear := func() { set(nil, nil, true) }
	still := func(c *Clip) bool {
		for at := int64(0); at <= c.DurationUs; at += 20_000 {
			if AnimValue(withAnim(c), "x", at) != 0 {
				return false
			}
		}
		return true
	}
	for _, v := range []struct{ give, want ClipAnim }{
		{ClipAnim{In: "slide_left", InUs: half}, ClipAnim{In: "fade_in", InUs: half}},
		{ClipAnim{In: "slide_right", InUs: half, Out: "slide_left", OutUs: half}, ClipAnim{In: "fade_in", InUs: half, Out: "fade_out", OutUs: half}},
		{ClipAnim{In: "slide_up", InUs: half, Out: "slide_right", OutUs: half}, ClipAnim{In: "slide_up", InUs: half, Out: "fade_out", OutUs: half}},
		{ClipAnim{Combo: "pan_left"}, ClipAnim{In: "fade_in", InUs: half, Out: "fade_out", OutUs: half}},
		{ClipAnim{Combo: "pan_right"}, ClipAnim{In: "fade_in", InUs: half, Out: "fade_out", OutUs: half}},
	} {
		clear()
		c, r := set(v.give, nil, false)
		if c.Anim == nil || *c.Anim != v.want || r.Faded != 1 || !strings.Contains(r.Info, fadedText) || !still(c) {
			t.Fatalf("%+v：%+v %+v", v.give, c.Anim, r)
		}
	}
	for _, a := range []ClipAnim{{In: "slide_up", InUs: half, Out: "slide_down", OutUs: half}, {In: "zoom_in", InUs: half}, {Combo: "float"}} {
		clear()
		if c, r := set(a, nil, false); *c.Anim != a || r.Faded != 0 {
			t.Fatalf("%+v 不该动：%+v", a, c.Anim)
		}
	}
	slide := ClipAnim{In: "slide_left", InUs: half}
	clear()
	if c, r := set(slide, map[string]any{"keepOffCenter": true}, false); *c.Anim != slide || r.Faded != 0 {
		t.Fatalf("放行：%+v", c.Anim)
	}
	clear()
	if c, _ := set(slide, nil, true); *c.Anim != slide {
		t.Fatalf("用户自己加的：%+v", c.Anim)
	}
	// 用户自己加过滑入，外接工具再改出场，不碰用户的入场
	if c, r := set(map[string]any{"out": "slide_left", "outUs": half}, nil, false); c.Anim.In != "slide_left" || c.Anim.Out != "fade_out" || r.Faded != 1 {
		t.Fatalf("只换这次新加的：%+v", c.Anim)
	}
	// 标题不受影响
	_, res, err = e.Do(p.ID, Actor{Kind: "mcp"}, "标题", []Op{mustOp("add_track", map[string]any{"kind": "text", "name": "标题"})})
	if err != nil {
		t.Fatal(err)
	}
	_, res, _ = e.Do(p.ID, Actor{Kind: "mcp"}, "标题", []Op{mustOp("add_text", map[string]any{"text": "片名", "trackId": res[0].TrackID})})
	id = res[0].ClipIDs[0]
	if c, r := set(slide, nil, false); *c.Anim != slide || r.Faded != 0 {
		t.Fatalf("标题：%+v", c.Anim)
	}
}

// 识别字幕、翻译、文稿匹配写字幕用的就是这几个函数：源字幕偏着、写着右对齐，写出来的也在中间。
func TestRecognisedCaptionsCentred(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 30)
	centre := func(how string, ids []string) {
		t.Helper()
		now, _ := e.GetProject(p.ID)
		if len(ids) == 0 {
			t.Fatalf("%s 没有写出字幕", how)
		}
		for _, id := range ids {
			if _, _, c := now.FindClip(id); c == nil || c.Transform.X != 0 || sideways(c.Style.Align) || hasKeys(c, "x") {
				t.Fatalf("%s：%+v", how, c)
			}
		}
	}
	cues := []CaptionCue{{StartUs: 0, DurationUs: 2 * Second, Text: "短句"}, {StartUs: 3 * Second, DurationUs: 2 * Second, Text: "这是一句长一些的\n两行字幕"}}
	run := &cloudRun{ctx: context.Background(), h: e.AI, task: &AITask{ProjectID: p.ID, Service: "测试"}}
	ids, err := run.apply("识别字幕", captionOps(p, cues))
	if err != nil {
		t.Fatal(err)
	}
	centre("识别字幕", ids)
	// 用户自己把源字幕挪到了右边、右对齐，再翻译
	for _, id := range ids {
		op := mustOp("set_clip", map[string]any{"clipId": id, "patch": map[string]any{"transform": map[string]any{"x": 0.4}, "style": map[string]any{"align": "right"}}})
		op.hand = true
		if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "挪", []Op{op}); err != nil {
			t.Fatal(err)
		}
	}
	now, _ := e.GetProject(p.ID)
	had := map[string]bool{}
	now.eachClip(func(_ *Track, c *Clip) { had[c.ID] = true })
	now, err = applyResult(t, e, now, cutjob.Result{Feature: "cut.translate", Text: "Short\nA longer line"})
	if err != nil {
		t.Fatal(err)
	}
	ids = nil
	now.eachClip(func(_ *Track, c *Clip) {
		if !had[c.ID] {
			ids = append(ids, c.ID)
		}
	})
	centre("翻译", ids)
	// 云端翻译逐句 add_text，样式照抄源字幕
	track, err := run.ensureTrack(TrackText, "字幕 · 英语")
	if err != nil {
		t.Fatal(err)
	}
	ids, err = run.apply("AI 字幕翻译", []Op{mustOp("add_text", map[string]any{"text": "Hi\nthere", "trackId": track, "startUs": 0, "durationUs": Second, "style": map[string]any{"size": 0.05, "color": "#FFFFFF", "align": "right"}, "y": -0.7})})
	if err != nil {
		t.Fatal(err)
	}
	centre("云端翻译", ids[len(ids)-1:])
}

func TestSubtitlesIn(t *testing.T) {
	c := func(kind string, x float64) *Clip {
		return &Clip{ID: newID("c"), Kind: kind, Transform: Transform{X: x, Y: -0.45}}
	}
	var many []*Clip
	for range 9 {
		many = append(many, c("text", 0))
	}
	for _, v := range []struct {
		t    Track
		want int
	}{
		{Track{Kind: TrackText, Name: "文本", Clips: []*Clip{c("text", 0.5)}}, 0},                    // 花字
		{Track{Kind: TrackText, Name: "字幕", Clips: []*Clip{c("caption", 0.5), c("text", 0.5)}}, 1}, // 字幕轨里混着标题
		{Track{Kind: TrackText, Name: "英文字幕", Clips: []*Clip{c("text", 0.5), c("text", 0)}}, 2},    // 用 add_text 写的字幕
		{Track{Kind: TrackText, Name: "文本 2", Clips: many}, 9},                                     // 名字看不出，但一句接一句排在下方
		{Track{Kind: TrackSticker, Name: "字幕", Clips: []*Clip{c("text", 0.5)}}, 0},                 // 贴纸
	} {
		if got := len(subtitlesIn(&v.t)); got != v.want {
			t.Errorf("%s：%d 条，应为 %d", v.t.Name, got, v.want)
		}
	}
}

// 网络盘不动时，取创建时间不能拖住界面；之后也不会一个一个去等。
func TestMediaTimesNeverBlock(t *testing.T) {
	e := testEngine(t)
	dir := t.TempDir()
	p, _ := e.CreateProject("时间", "16:9")
	var items []*Media
	for i := range 40 {
		items = append(items, &Media{ID: fmt.Sprintf("n%d", i), Path: fmt.Sprintf("/share/%d.mp4", i), Kind: "video", DurationUs: Second, Stamp: fmt.Sprintf("9:%d", 1700000000000+i)})
	}
	good := filepath.Join(dir, "a.mp4")
	_ = os.WriteFile(good, []byte("x"), 0o600)
	when := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	_ = os.Chtimes(good, when, when)
	items = append(items, &Media{ID: "ok", Path: good, Kind: "video", DurationUs: Second})
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, items); err != nil {
		t.Fatal(err)
	}
	hold := make(chan struct{})
	defer close(hold)
	var tried atomic.Int32
	e.times.stat = func(path string) (os.FileInfo, error) {
		if strings.HasPrefix(path, "/share/") {
			tried.Add(1)
			<-hold
		}
		return os.Stat(path)
	}
	began := time.Now()
	_, pending, err := e.MediaTimes(p.ID)
	if err != nil || pending == 0 || time.Since(began) > time.Second {
		t.Fatalf("第一次应该很快返回并说明还有没读完的：%v %d %v", err, pending, time.Since(began))
	}
	var got map[string]FileTime
	for end := time.Now().Add(3 * timeLimit); pending > 0 && time.Now().Before(end); {
		time.Sleep(200 * time.Millisecond)
		got, pending, _ = e.MediaTimes(p.ID)
	}
	if pending != 0 || tried.Load() > 8 {
		t.Fatalf("同一个位置读不动，不该一个个去等：还剩 %d，试了 %d 次", pending, tried.Load())
	}
	if v := got["n7"]; v.At != 1700000000007 || !v.ByMod {
		t.Errorf("打不开时用导入时记下的修改时间：%+v", v)
	}
	if v := got["ok"]; v.At == 0 || v.ByMod && v.At != when.UnixMilli() {
		t.Errorf("本机文件：%+v", v)
	}
	now, _ := e.GetProject(p.ID)
	if now.Media[0].MadeAt != 0 || now.Media[0].AddedAt == 0 {
		t.Errorf("补读的时间不写进草稿，导入时间要有：%+v", now.Media[0])
	}
}
