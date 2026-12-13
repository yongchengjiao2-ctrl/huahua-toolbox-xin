package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	if _, ok := os.LookupEnv("HUAHUA_CUT_CLOUD_URL"); !ok {
		t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9") // 测试不连官方云端
	}
	e, err := NewEngine(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func withMedia(t *testing.T, e *Engine, durSec ...int64) *Project {
	t.Helper()
	p, err := e.CreateProject("测试", "9:16")
	if err != nil {
		t.Fatal(err)
	}
	var ms []*Media
	for i, d := range durSec {
		ms = append(ms, &Media{ID: "m" + string(rune('a'+i)), Name: "v", Path: "/x/" + string(rune('a'+i)) + ".mp4", Kind: "video", DurationUs: d * Second, HasAudio: true})
	}
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, ms); err != nil {
		t.Fatal(err)
	}
	_ = e.SetActive(p.ID)
	return p
}

func op(typ string, args any) Op { return mustOp(typ, args) }

func TestMainTrackMagnetic(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 5, 3, 4)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		op("add_clip", map[string]any{"mediaId": "ma"}),
		op("add_clip", map[string]any{"mediaId": "mb"}),
		op("add_clip", map[string]any{"mediaId": "mc"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	main := p.MainTrack()
	if len(main.Clips) != 3 || main.Clips[1].StartUs != 5*Second || main.Clips[2].StartUs != 8*Second {
		t.Fatalf("主轨应首尾相接: %+v", main.Clips)
	}
	// 删除中间，后面补位
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("delete_clips", map[string]any{"clipIds": []string{main.Clips[1].ID}})})
	if err != nil {
		t.Fatal(err)
	}
	if c := p.MainTrack().Clips[1]; c.StartUs != 5*Second || c.MediaID != "mc" {
		t.Fatalf("删除后应补位: %+v", c)
	}
	// 把最后一个拖到最前
	last := p.MainTrack().Clips[1]
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("move_clip", map[string]any{"clipId": last.ID, "startUs": 0})})
	if err != nil {
		t.Fatal(err)
	}
	if p.MainTrack().Clips[0].MediaID != "mc" || p.MainTrack().Clips[1].StartUs != 4*Second {
		t.Fatalf("移动后顺序错误: %+v", p.MainTrack().Clips)
	}
}

func TestSplitTrimSpeedUndo(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	id := res[0].ClipIDs[0]
	p, res, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("split_clip", map[string]any{"atUs": 4 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	right := res[0].ClipIDs[1]
	_, _, r := p.FindClip(right)
	if r.InUs != 4*Second || r.DurationUs != 6*Second {
		t.Fatalf("分割右半错误: %+v", r)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_clip", map[string]any{"clipId": right, "patch": map[string]any{"speed": 2}})})
	if err != nil {
		t.Fatal(err)
	}
	_, _, r = p.FindClip(right)
	if r.DurationUs != 3*Second {
		t.Fatalf("2 倍速时长应减半: %d", r.DurationUs)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("trim_clip", map[string]any{"clipId": id, "side": "left", "toUs": 1 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	_, _, l := p.FindClip(id)
	if l.InUs != 1*Second || l.StartUs != 0 || l.DurationUs != 3*Second {
		t.Fatalf("主轨左裁后应补位: %+v", l)
	}
	if p.DurationUs() != 6*Second {
		t.Fatalf("总时长 %d", p.DurationUs())
	}
	for i := 0; i < 3; i++ {
		if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
			t.Fatal(err)
		}
	}
	p, _ = e.GetProject(p.ID)
	if len(p.MainTrack().Clips) != 1 || p.DurationUs() != 10*Second {
		t.Fatalf("撤销失败: %+v", p.MainTrack().Clips)
	}
	p, _, _ = e.Redo(p.ID, Actor{Kind: "ui"})
	if len(p.MainTrack().Clips) != 2 {
		t.Fatal("重做失败")
	}
}

func TestOverlapCreatesTrackAndAtomicRollback(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 5)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		op("add_text", map[string]any{"text": "A", "startUs": 0}),
		op("add_text", map[string]any{"text": "B", "startUs": Second}),
	})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, tr := range p.Tracks {
		if tr.Kind == TrackText && len(tr.Clips) > 0 {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("重叠文本应分到两条轨: %d", n)
	}
	rev := p.Rev
	_, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_text", map[string]any{"text": "C"}), op("delete_clips", map[string]any{"clipIds": []string{"nope"}})})
	if err == nil {
		t.Fatal("应失败")
	}
	p, _ = e.GetProject(p.ID)
	if p.Rev != rev {
		t.Fatal("失败的批量操作必须整体回滚")
	}
}

func TestEditPlanRefsAndSingleUndo(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10, 6)
	e.UpdateSettings(Settings{RequirePlanApproval: true, Cursors: 3, Pace: 5})
	steps := []*PlanStep{
		{Label: "放入镜头1", Ref: "a", Op: op("add_clip", map[string]any{"mediaId": "ma"})},
		{Label: "放入镜头2", Ref: "b", Op: op("add_clip", map[string]any{"mediaId": "mb"}), DependsOn: []int{0}},
		{Label: "标题", Op: op("add_text", map[string]any{"text": "第一集", "durationUs": 2 * Second})},
		{Label: "镜头1 加速", Op: op("set_clip", map[string]any{"clipId": "$a", "patch": map[string]any{"speed": 2}})},
		{Label: "镜头2 叠化", Op: op("set_clip", map[string]any{"clipId": "$b", "patch": map[string]any{"transitionIn": map[string]any{"kind": "dissolve"}}})},
	}
	plan, err := e.SubmitPlan("", "test", "测试计划", "", steps)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != "pending" || !containsInt(plan.Steps[3].DependsOn, 0) {
		t.Fatalf("应等待确认并自动加依赖: %+v", plan.Steps[3])
	}
	if err := e.ApprovePlan(plan.ID, 0, 0); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		pl, _ := e.GetPlan(plan.ID)
		if pl.Status == "done" || pl.Status == "failed" {
			if pl.Status != "done" {
				b, _ := json.Marshal(pl)
				t.Fatalf("计划失败: %s", b)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("计划超时")
		}
		time.Sleep(50 * time.Millisecond)
	}
	p, _ = e.GetProject(p.ID)
	main := p.MainTrack()
	if len(main.Clips) != 2 || main.Clips[0].Speed != 2 || main.Clips[1].StartUs != 5*Second || main.Clips[1].Transition == nil {
		b, _ := json.Marshal(main)
		t.Fatalf("计划结果错误: %s", b)
	}
	if _, label, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil || !strings.Contains(label, "测试计划") {
		t.Fatalf("整组撤销失败: %v %s", err, label)
	}
	p, _ = e.GetProject(p.ID)
	if p.DurationUs() != 0 {
		t.Fatal("整组撤销后时间线应为空")
	}
}

func rpc(t *testing.T, srv http.Handler, token string, body string, sid string) (map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code == http.StatusAccepted {
		return nil, w.Header().Get("Mcp-Session-Id")
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	return out, w.Header().Get("Mcp-Session-Id")
}

func TestMCPProtocol(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 8)
	h := NewServer(e, "tok", "").Handler()

	// 未授权
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("应拒绝无 token: %d", w.Code)
	}

	init, sid := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"claude-code"}}}`, "")
	if init["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Fatalf("协议协商错误: %v", init)
	}
	if r, _ := rpc(t, h, "tok", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, sid); r != nil {
		t.Fatal("通知不应有响应")
	}
	list, _ := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, sid)
	tools := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) < 20 {
		t.Fatalf("工具太少: %d", len(tools))
	}
	ch, cancel := e.Hub.Subscribe()
	defer cancel()
	call, _ := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"add_clip","arguments":{"mediaId":"ma"}}}`, sid)
	res := call["result"].(map[string]any)
	if res["isError"] == true {
		t.Fatalf("调用失败: %v", res)
	}
	// 事件里带上 MCP 客户端名，界面据此显示是谁在剪
	found := false
	for i := 0; i < 10 && !found; i++ {
		select {
		case b := <-ch:
			var ev Event
			_ = json.Unmarshal(b, &ev)
			if ev.Type == "project.changed" && ev.Actor != nil && ev.Actor.Kind == "mcp" && ev.Actor.Name == "claude-code" {
				found = true
			}
		case <-time.After(time.Second):
			i = 10
		}
	}
	if !found {
		t.Fatal("没有收到带客户端名的修改事件")
	}
	bad, _ := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"split_clip","arguments":{"atUs":99000000}}}`, sid)
	if bad["result"].(map[string]any)["isError"] != true {
		t.Fatal("越界分割应返回 isError")
	}
	got, _ := e.GetProject(p.ID)
	if len(got.MainTrack().Clips) != 1 {
		t.Fatal("MCP 修改未生效")
	}
	unk, _ := rpc(t, h, "tok", `{"jsonrpc":"2.0","id":5,"method":"nope"}`, sid)
	if unk["error"] == nil {
		t.Fatal("未知方法应报错")
	}
	breq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`[{"jsonrpc":"2.0","id":6,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"}]`))
	breq.Header.Set("Authorization", "Bearer tok")
	bw := httptest.NewRecorder()
	h.ServeHTTP(bw, breq)
	var arr []map[string]any
	if err := json.Unmarshal(bw.Body.Bytes(), &arr); err != nil || len(arr) != 1 {
		t.Fatalf("批量请求应只回 1 条: %s", bw.Body.String())
	}
}

func TestCrossOriginRejected(t *testing.T) {
	e := testEngine(t)
	h := NewServer(e, "tok", "").Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/cut/projects?token=tok", nil)
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("跨站请求应被拒绝: %d", w.Code)
	}
}

// 需要 ffmpeg：生成带静音的测试视频，验证导入、抽帧、波形与「剪口播」生成计划并执行。
func TestAutocutWithFFmpeg(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "talk.mp4")
	// 0-2s 有声，2-4s 静音，4-6s 有声
	cmd := exec.Command(e.FFmpeg.FFmpegPath, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x568:rate=30:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6",
		"-filter_complex", "[1:a]volume=enable='between(t,2,4)':volume=0[a]", "-map", "0:v", "-map", "[a]",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest", "-y", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot synth: %v %s", err, out)
	}
	p, _ := e.CreateProject("口播", "9:16")
	_ = e.SetActive(p.ID)
	e.RegisterLocalServices()
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{dir})
	if err != nil || len(added) != 1 {
		t.Fatalf("导入失败: %v", err)
	}
	if _, err := e.Thumbnail(context.Background(), p.ID, added[0].ID, Second, 120); err != nil {
		t.Fatal(err)
	}
	peaks, err := e.Waveform(context.Background(), p.ID, added[0].ID, 20)
	if err != nil || len(peaks) < 100 {
		t.Fatalf("波形: %v %d", err, len(peaks))
	}
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": added[0].ID})}); err != nil {
		t.Fatal(err)
	}
	e.UpdateSettings(Settings{RequirePlanApproval: false, Cursors: 2, Pace: 5})
	task, err := e.AI.StartTask(p.ID, "autocut", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		tk, _ := e.AI.Task(task.ID)
		if tk.Status == "failed" {
			t.Fatal(tk.Error)
		}
		if tk.Status == "done" {
			var r struct{ PlanID string }
			_ = json.Unmarshal(tk.Result, &r)
			if r.PlanID == "" {
				t.Fatalf("没有生成计划: %s", tk.Result)
			}
			for {
				pl, _ := e.GetPlan(r.PlanID)
				if pl.Status == "done" {
					break
				}
				if pl.Status == "failed" || time.Now().After(deadline) {
					b, _ := json.Marshal(pl)
					t.Fatalf("计划失败: %s", b)
				}
				time.Sleep(50 * time.Millisecond)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("超时")
		}
		time.Sleep(100 * time.Millisecond)
	}
	p, _ = e.GetProject(p.ID)
	d := float64(p.DurationUs()) / 1e6
	if d > 4.6 || d < 3.9 || len(p.MainTrack().Clips) != 2 {
		b, _ := json.Marshal(p.MainTrack())
		t.Fatalf("去停顿后应约 4.2 秒两段，实际 %.2f: %s", d, bytes.TrimSpace(b))
	}
}

// 播放中的播放头是小数：分割、Q/W 裁剪、定格都应能用（以前报「参数格式错误」）。
func TestFractionalTimesAccepted(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	ui := Actor{Kind: "ui"}
	p, _, err := e.Do(p.ID, ui, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	id := p.MainTrack().Clips[0].ID
	raw := func(typ, args string) Op { return Op{Type: typ, Args: json.RawMessage(args)} }
	if _, _, err := e.Do(p.ID, ui, "", []Op{raw("split_clip", `{"clipId":"`+id+`","atUs":4000000.6}`)}); err != nil {
		t.Fatalf("分割: %v", err)
	}
	p, _ = e.GetProject(p.ID)
	main := p.MainTrack()
	if len(main.Clips) != 2 || main.Clips[0].DurationUs != 4000001 {
		t.Fatalf("分割结果: %d %d", len(main.Clips), main.Clips[0].DurationUs)
	}
	if _, _, err := e.Do(p.ID, ui, "", []Op{raw("trim_clip", `{"clipId":"`+main.Clips[1].ID+`","side":"right","toUs":8000000.4}`)}); err != nil {
		t.Fatalf("裁剪: %v", err)
	}
	if _, _, err := e.Do(p.ID, ui, "", []Op{raw("set_clip", `{"clipId":"`+main.Clips[0].ID+`","patch":{"speed":1.5}}`)}); err != nil {
		t.Fatalf("非时间字段的小数应保持原样: %v", err)
	}
	p, _ = e.GetProject(p.ID)
	if c := p.MainTrack().Clips[0]; c.Speed != 1.5 {
		t.Fatalf("speed 被改了: %v", c.Speed)
	}
}
