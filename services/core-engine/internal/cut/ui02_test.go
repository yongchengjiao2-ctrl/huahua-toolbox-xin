package cut

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 外接工具只挪了部分字幕：照做，返回里说明有几条不在中间；改回来就不再提醒。
func TestCaptionNotice(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 30)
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
	notice := func(v map[string]any) string { s, _ := v["notice"].(string); return s }
	var cues []map[string]any
	for i := range 4 {
		cues = append(cues, map[string]any{"startUs": int64(i) * 2 * Second, "durationUs": Second, "en": fmt.Sprintf("Line %d", i), "zh": fmt.Sprintf("第 %d 句", i)})
	}
	if got := notice(call("batch_edit", map[string]any{"ops": []any{map[string]any{"type": "set_bilingual_captions", "args": map[string]any{"cues": cues, "exact": true}}}})); got != "" {
		t.Fatalf("刚写入的字幕都在中间，不该提醒：%s", got)
	}
	now, _ := e.GetProject(p.ID)
	en, zh := now.Tracks[0].Clips, now.Tracks[1].Clips
	move := func(id string, x float64) map[string]any {
		return map[string]any{"clipId": id, "patch": map[string]any{"transform": map[string]any{"x": x}}}
	}
	if got := notice(call("set_clip", move(en[1].ID, 0.4))); !strings.Contains(got, "有 1 条字幕不在中间") {
		t.Fatalf("单步：%q", got)
	}
	if got := notice(call("set_clip", map[string]any{"clipId": en[0].ID, "patch": map[string]any{"text": "Hi"}})); got != "" {
		t.Fatalf("改的是中间那句的文字，不用提醒：%q", got)
	}
	batch := call("batch_edit", map[string]any{"ops": []any{map[string]any{"type": "set_clip", "args": move(zh[1].ID, 0.4)}, map[string]any{"type": "set_clip", "args": move(zh[2].ID, -0.2)}}})
	if got := notice(batch); !strings.Contains(got, "有 3 条") {
		t.Fatalf("批量：%q", got)
	}
	pasted := call("paste_clips", map[string]any{"clipIds": []string{en[1].ID}, "atUs": 20 * Second})
	if got := notice(pasted); !strings.Contains(got, "有 4 条") {
		t.Fatalf("复制粘贴已经偏的一句：%q", got)
	}
	call("undo", map[string]any{})
	// 位置关键帧是有意让它动
	if got := notice(call("add_keyframe", map[string]any{"clipId": en[3].ID, "property": "x", "atUs": 0, "value": 0.5})); got != "" {
		t.Fatalf("关键帧：%q", got)
	}
	// 计划：做完后在进度里看得到
	e.UpdateSettings(Settings{Cursors: 1, Pace: 4})
	plan := call("submit_edit_plan", map[string]any{"title": "挪", "steps": []any{map[string]any{"label": "挪", "op": map[string]any{"type": "set_clip", "args": move(en[2].ID, 0.3)}}}})
	id := plan["planId"].(string)
	if plan["status"] == "pending" {
		if err := e.ApprovePlan(id, 1, 4); err != nil {
			t.Fatal(err)
		}
	}
	if st := call("get_edit_plan_status", map[string]any{"planId": id, "waitMs": 20000}); st["status"] == "done" && !strings.Contains(notice(st), "有 4 条") {
		t.Fatalf("计划：%v %q", st["status"], notice(st))
	} else if st["status"] != "done" {
		if st = call("get_edit_plan_status", map[string]any{"planId": id, "waitMs": 20000}); st["status"] != "done" || !strings.Contains(notice(st), "有 4 条") {
			t.Fatalf("计划：%v %q", st["status"], notice(st))
		}
	}
	var fix []any
	for _, c := range []*Clip{en[1], en[2], zh[1], zh[2]} {
		fix = append(fix, map[string]any{"type": "set_clip", "args": move(c.ID, 0)})
	}
	if got := notice(call("batch_edit", map[string]any{"ops": fix})); got != "" {
		t.Fatalf("都改回中间了：%q", got)
	}
}

func TestSubtitlesIn(t *testing.T) {
	c := func(kind string, x float64) *Clip {
		return &Clip{ID: newID("c"), Kind: kind, Transform: Transform{X: x}}
	}
	for _, v := range []struct {
		t    Track
		want int
	}{
		{Track{Kind: TrackText, Name: "文本", Clips: []*Clip{c("text", 0.5)}}, 0},                    // 花字
		{Track{Kind: TrackText, Name: "字幕", Clips: []*Clip{c("caption", 0.5), c("text", 0.5)}}, 1}, // 字幕轨里混着标题
		{Track{Kind: TrackText, Name: "英文字幕", Clips: []*Clip{c("text", 0.5), c("text", 0)}}, 2},    // 用 add_text 写的字幕
		{Track{Kind: TrackSticker, Name: "字幕", Clips: []*Clip{c("text", 0.5)}}, 0},                 // 贴纸
	} {
		if got := len(subtitlesIn(&v.t)); got != v.want {
			t.Errorf("%s：%d 条，应为 %d", v.t.Name, got, v.want)
		}
	}
	all := &Project{Tracks: []*Track{{Kind: TrackText, Name: "字幕", Clips: []*Clip{c("caption", 0.4), c("caption", 0.4)}}}}
	if got := captionNotice(all, []string{all.Tracks[0].Clips[0].ID}); got != "" {
		t.Errorf("全部统一挪到一处是有意的：%s", got)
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
