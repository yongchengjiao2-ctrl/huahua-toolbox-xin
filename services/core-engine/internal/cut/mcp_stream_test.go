package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

var codex = Actor{Kind: "mcp", Name: "Codex"}

// quick 让演示快到测试等得起，但仍然是一步一步做。
func quick(e *Engine, pace float64) {
	e.mu.Lock()
	e.Settings.Pace, e.Settings.RequirePlanApproval = pace, false
	e.mu.Unlock()
}

// draft 带素材的草稿，返回的是登记完素材以后的样子。
func draft(t *testing.T, e *Engine, sec int64) *Project {
	t.Helper()
	p, err := e.GetProject(withMedia(t, e, sec).ID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func manyLines(n int, from int64) Op {
	cues := make([]CaptionCue, n)
	for i := range cues {
		cues[i] = CaptionCue{StartUs: from + int64(i)*2*Second, DurationUs: Second, Text: fmt.Sprint("第", i, "句")}
	}
	return op("set_captions", map[string]any{"cues": cues})
}

func twoLanguages(n int) Op {
	var cues []map[string]any
	for i := 0; i < n; i++ {
		cues = append(cues, map[string]any{"startUs": int64(i) * 3 * Second, "durationUs": 2 * Second, "en": fmt.Sprint("Line ", i), "zh": fmt.Sprint("第", i, "句")})
	}
	return op("set_bilingual_captions", map[string]any{"cues": cues})
}

// 批量：有界面演示时的最终时间线，与不演示、按顺序逐步执行的逐字段一致；只多一个版本、一次撤销。
func TestMCPBatchMatchesSerial(t *testing.T) {
	overlapped := 0
	for seed := 0; seed < 40; seed++ {
		r := rand.New(rand.NewSource(int64(7000 + seed)))
		e := testEngine(t)
		p := crewProject(t, e, r)
		serial := cloneProject(p)
		var ops []Op
		try := func(o Op) {
			next := cloneProject(serial)
			if _, err := Apply(next, o); err == nil && !bytes.Contains(o.Args, []byte(`"$`)) {
				serial, ops = next, append(ops, o)
			}
		}
		for i, s := range randomPlan(p, r, 24) {
			switch i {
			case 5:
				try(manyLines(2+r.Intn(12), int64(r.Intn(9))*Second))
			case 11:
				if seed%2 == 0 {
					try(twoLanguages(2 + r.Intn(6)))
				}
			}
			try(s.Op)
		}
		keep := map[string]bool{}
		for _, tr := range p.Tracks {
			keep[tr.ID] = true
			for _, c := range tr.Clips {
				keep[c.ID] = true
			}
		}
		for _, o := range ops {
			if voiceEdit(o) {
				cutVoice(serial, p, nil)
				break
			}
		}
		quick(e, 60+float64(r.Intn(100)))
		e.Settings.Cursors = 1 + r.Intn(10)
		events := watchPlans(t, e)
		saved, results, err := e.doMCPBatch(t.Context(), p.ID, codex, "随机", ops)
		if err != nil {
			t.Fatal(seed, err)
		}
		if a, b := canonical(saved, keep), canonical(serial, keep); a != b {
			t.Fatalf("seed %d 与逐步执行不一致\n演示 %s\n逐步 %s", seed, a, b)
		}
		if len(results) != len(ops) || saved.Rev != p.Rev+1 || !sameContent(saved, onDisk(t, e, p.ID)) {
			t.Fatal(seed, "应只写入一次", saved.Rev, p.Rev)
		}
		overlapped = max(overlapped, maxOverlap(events()))
		if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
			t.Fatal(err)
		}
		if back, _ := e.GetProject(p.ID); !sameContent(back, p) {
			t.Fatal(seed, "撤销一次没有回到原样")
		}
	}
	if overlapped < 3 {
		t.Fatal("没有几个光标同时在动", overlapped)
	}
}

// 连着放镜头、一次写很多条字幕：都一段一段出现，同时有三个光标在路上。
func TestMCPShowsOneByOne(t *testing.T) {
	for name, ops := range map[string][]Op{
		"镜头": slicesRepeat(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": Second}), 9),
		"字幕": {manyLines(9, 0)},
		"双语": {twoLanguages(9)},
	} {
		t.Run(name, func(t *testing.T) {
			e := testEngine(t)
			p := draft(t, e, 30)
			quick(e, 5)
			events := watchPlans(t, e)
			if _, _, err := e.doMCPBatch(t.Context(), p.ID, codex, "", ops); err != nil {
				t.Fatal(err)
			}
			time.Sleep(20 * time.Millisecond)
			seen, last, steps, step := 0, int64(0), 0, 1
			if name == "双语" {
				step = 2 // 中英是一组
			}
			for _, ev := range events() {
				if ev.Type != "mcp.step" {
					continue
				}
				var patch planPatch
				raw, _ := json.Marshal(ev.Data.(map[string]any)["patch"])
				_ = json.Unmarshal(raw, &patch)
				n := 0
				for _, tr := range patch.Tracks {
					n += len(tr.Clips)
				}
				if n != seen+step {
					t.Fatalf("一次冒出 %d 段", n-seen)
				}
				if last > 0 && ev.At-last < 30 {
					t.Fatalf("两段只隔 %d 毫秒", ev.At-last)
				}
				seen, last, steps = n, ev.At, steps+1
			}
			if steps != 9 {
				t.Fatal("出现次数", steps)
			}
			if n := maxOverlap(events()); n < 3 {
				t.Fatal("同时在路上的光标", n)
			}
		})
	}
}

func slicesRepeat(o Op, n int) []Op {
	out := make([]Op, n)
	for i := range out {
		out[i] = o
	}
	return out
}

// 同时发来的单步：不丢、不乱序；其中一个做不了，不影响别的；每个各有一次撤销。
func TestMCPSinglesQueue(t *testing.T) {
	for _, seen := range []bool{false, true} {
		e := testEngine(t)
		p := draft(t, e, 30)
		quick(e, 5)
		if seen {
			watchPlans(t, e)
		}
		var jobs []*mcpJob
		for i := 0; i < 12; i++ {
			o := op("add_clip", map[string]any{"mediaId": "ma", "inUs": int64(i) * Second, "durationUs": Second})
			if i == 5 {
				o = op("add_clip", map[string]any{"mediaId": "没有"})
			}
			if i == 8 {
				o = op("add_text", map[string]any{"text": "字", "startUs": 0})
			}
			j, err := e.startMCP(p.ID, codex, "单步", []Op{o}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			jobs = append(jobs, j)
		}
		for i, j := range jobs {
			_, err := e.waitMCP(t.Context(), j, nil)
			if (err != nil) != (i == 5) {
				t.Fatal(i, err)
			}
		}
		now, _ := e.GetProject(p.ID)
		var got []int64
		for _, c := range now.MainTrack().Clips {
			got = append(got, c.InUs/Second)
		}
		if fmt.Sprint(got) != "[0 1 2 3 4 6 7 9 10 11]" {
			t.Fatal("顺序", got)
		}
		for i := 0; i < 11; i++ {
			if _, _, err := e.Undo(p.ID, codex); err != nil {
				t.Fatal(i, err)
			}
		}
		if back, _ := e.GetProject(p.ID); !sameContent(back, p) {
			t.Fatal("撤销没有回到原样")
		}
	}
}

// 单步演示的过程中用户也能改；批量碰上用户动手改，撤回批量，保留用户的修改。
func TestMCPWithManualEdits(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 1)
	watchPlans(t, e)
	text := func(s string) []Op { return []Op{op("add_text", map[string]any{"text": s, "startUs": 0})} }
	j, err := e.startMCP(p.ID, codex, "", text("工具"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", text("用户")); err != nil {
		t.Fatal("单步不该锁住时间线", err)
	}
	if _, err := e.waitMCP(t.Context(), j, nil); err != nil {
		t.Fatal(err)
	}
	batch, _ := e.startMCP(p.ID, codex, "", append(text("一"), text("二")...), nil, nil)
	time.Sleep(500 * time.Millisecond) // 批量已经开始，第一段还在路上
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", text("用户又改")); err != nil {
		t.Fatal(err)
	}
	var conflict *RevisionConflict
	if _, err := e.waitMCP(t.Context(), batch, nil); !errors.As(err, &conflict) {
		t.Fatal(err)
	}
	now, _ := e.GetProject(p.ID)
	if s := string(snapshot(now)); !strings.Contains(s, "用户又改") || !strings.Contains(s, "工具") || strings.Contains(s, `"一"`) {
		t.Fatal("撤回得不对", s)
	}
}

func callTool(t *testing.T, s *MCPServer, name string, args any) (map[string]any, error) {
	t.Helper()
	raw, _ := json.Marshal(args)
	params, _ := json.Marshal(map[string]any{"name": name, "arguments": json.RawMessage(raw)})
	r := s.Handle(t.Context(), "Codex", rpcReq{ID: json.RawMessage("1"), Method: "tools/call", Params: params})
	b, _ := json.Marshal(r.Result)
	var out struct {
		Content []struct{ Text string }
		IsError bool
	}
	_ = json.Unmarshal(b, &out)
	if out.IsError {
		return nil, errors.New(out.Content[0].Text)
	}
	var v map[string]any
	_ = json.Unmarshal([]byte(out.Content[0].Text), &v)
	return v, nil
}

func mustTool(t *testing.T) func(map[string]any, error) map[string]any {
	return func(v map[string]any, err error) map[string]any {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func planStep(ref, typ string, args map[string]any) map[string]any {
	return map[string]any{"ref": ref, "op": map[string]any{"type": typ, "args": args}}
}

// 长批量马上返回编号，轮询拿到每一步的结果。
func TestMCPBatchAsync(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 5)
	watchPlans(t, e)
	s := NewMCPServer(e)
	start := time.Now()
	r := mustTool(t)(callTool(t, s, "batch_edit", map[string]any{"async": true, "ops": slicesRepeat(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": Second}), 10)}))
	if d := time.Since(start); d > 150*time.Millisecond || r["status"] != "running" {
		t.Fatal("没有马上返回", d, r)
	}
	if now, _ := e.GetProject(p.ID); now.Rev != p.Rev {
		t.Fatal("还没做完就写入了")
	}
	got := waitPlanDone(t, e, r["planId"].(string))
	if got.Kind != "batch" || len(got.Steps) != 10 || len(got.Steps[9].Result.ClipIDs) != 1 || strings.Contains(got.Steps[0].Label, "_") {
		t.Fatalf("%+v", got.Steps[0])
	}
}

// 边想边提交：后一批不用等，能引用前一批新建的片段；整次剪辑可以一次撤销。
func TestMCPStreamBatches(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 5)
	watchPlans(t, e)
	s := NewMCPServer(e)
	call := func(name string, args map[string]any) map[string]any { return mustTool(t)(callTool(t, s, name, args)) }
	a := call("submit_edit_plan", map[string]any{"title": "镜头", "steps": []any{planStep("shot", "add_clip", map[string]any{"mediaId": "ma", "durationUs": 5 * Second})}})
	b := call("submit_edit_plan", map[string]any{"title": "字幕", "continueFrom": a["planId"], "steps": []any{planStep("", "trim_clip", map[string]any{"clipId": "$shot", "side": "right", "toUs": 2 * Second})}})
	c := call("add_text", map[string]any{"text": "自己的计划还在做，单步排在后面", "startUs": 0})
	if c["ok"] != true {
		t.Fatal(c)
	}
	first, second := waitPlanDone(t, e, a["planId"].(string)), waitPlanDone(t, e, b["planId"].(string))
	now, _ := e.GetProject(p.ID)
	if first.StreamID == "" || first.StreamID != second.StreamID || now.MainTrack().Clips[0].DurationUs != 2*Second {
		t.Fatal("没有接上", first.StreamID, second.StreamID)
	}
	if err := e.ControlStream(first.StreamID, "undo", StreamOptions{}); err != nil {
		t.Fatal(err)
	}
	if back, _ := e.GetProject(p.ID); !sameContent(back, p) {
		t.Fatal("整次撤销没有回到原样")
	}
	if err := e.ControlStream(first.StreamID, "undo", StreamOptions{}); err == nil {
		t.Fatal("没有可撤销的了")
	}
}

// 需要确认时：几批都先等着，一次点「执行」按先后做完；不点就不会动时间线；别人改过时间线的作废。
func TestMCPStreamSameTick(t *testing.T) {
	var s editStream
	now := time.Now()
	a := s.createdLocked(now)
	b := s.createdLocked(now)
	c := s.createdLocked(now)
	if !a.Equal(now) || !a.Before(b) || !b.Before(c) {
		t.Fatal("同刻提交的批次未保持提交顺序")
	}
	if later := now.Add(time.Second); !s.createdLocked(later).Equal(later) {
		t.Fatal("不应改变后续正常的创建时间")
	}
}

func TestMCPStreamApproval(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	watchPlans(t, e)
	s := NewMCPServer(e)
	submit := func(title string) *EditPlan {
		r := mustTool(t)(callTool(t, s, "submit_edit_plan", map[string]any{"title": title, "steps": []any{planStep("", "add_clip", map[string]any{"mediaId": "ma", "durationUs": Second})}}))
		if r["status"] != "pending" {
			t.Fatal("绕过了确认", r)
		}
		got, _ := e.GetPlan(r["planId"].(string))
		return got
	}
	a, b := submit("一"), submit("二")
	time.Sleep(50 * time.Millisecond)
	if now, _ := e.GetProject(p.ID); now.Rev != p.Rev {
		t.Fatal("没有确认就动了时间线")
	}
	if err := e.ApprovePlan(a.ID, 0, 5); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, a.ID) // 第一批做完以后，早就排好的第二批仍然能执行
	c := submit("三")
	if err := e.ControlStream(a.StreamID, "approve", StreamOptions{Cursors: 6, Pace: 5}); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, b.ID)
	waitPlanDone(t, e, c.ID)
	if now, _ := e.GetProject(p.ID); len(now.MainTrack().Clips) != 3 {
		t.Fatal(len(now.MainTrack().Clips))
	}
	d := submit("四")
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_text", map[string]any{"text": "用户改了"})}); err != nil {
		t.Fatal(err)
	}
	if err := e.ApprovePlan(d.ID, 0, 5); err == nil {
		t.Fatal("时间线变了，应作废")
	}
}

// 停止：正在做的撤回，排着的不再做；工具下一次动手时先被告知一次。
func TestMCPStreamStop(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 1)
	watchPlans(t, e)
	s := NewMCPServer(e)
	shots := func(n int) map[string]any {
		steps := []any{}
		for i := 0; i < n; i++ {
			steps = append(steps, planStep("", "add_clip", map[string]any{"mediaId": "ma", "durationUs": Second}))
		}
		return map[string]any{"title": "镜头", "steps": steps}
	}
	a := mustTool(t)(callTool(t, s, "submit_edit_plan", shots(6)))["planId"].(string)
	b := mustTool(t)(callTool(t, s, "submit_edit_plan", shots(6)))["planId"].(string)
	time.Sleep(1200 * time.Millisecond)
	if now, _ := e.GetProject(p.ID); now.Rev == p.Rev {
		t.Fatal("应已放上一部分")
	}
	if err := e.StopPlan(a); err != nil {
		t.Fatal(err)
	}
	if x, y := planEnded(t, e, a), planEnded(t, e, b); x.Status != "stopped" || y.Status != "stopped" {
		t.Fatal(x.Status, y.Status)
	}
	if now, _ := e.GetProject(p.ID); !sameContent(now, p) || !sameContent(onDisk(t, e, p.ID), p) {
		t.Fatal("停止后没有恢复")
	}
	if _, err := callTool(t, s, "submit_edit_plan", shots(1)); err == nil || !strings.Contains(err.Error(), "停止") {
		t.Fatal("工具不知道用户停止了", err)
	}
	c := mustTool(t)(callTool(t, s, "submit_edit_plan", shots(1)))["planId"].(string)
	waitPlanDone(t, e, c)

	// 批量：正在等的调用直接收到停止
	p, _ = e.GetProject(p.ID)
	j, _ := e.startMCP(p.ID, codex, "", slicesRepeat(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": Second}), 6), nil, nil)
	time.Sleep(100 * time.Millisecond)
	if err := e.StopPlan(j.plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.waitMCP(t.Context(), j, nil); err != errUserStopped {
		t.Fatal(err)
	}
	if now, _ := e.GetProject(p.ID); now.Rev != p.Rev {
		t.Fatal("留下了半成品")
	}
	mustTool(t)(callTool(t, s, "add_text", map[string]any{"text": "已经告诉过，可以继续"}))
}

// 前一批没做成，后面排着的不会落在不完整的时间线上。
func TestMCPStreamFailure(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 5)
	watchPlans(t, e)
	s := NewMCPServer(e)
	bad := mustTool(t)(callTool(t, s, "submit_edit_plan", map[string]any{"title": "坏", "steps": []any{planStep("", "add_clip", map[string]any{"mediaId": "ma"}), planStep("", "add_clip", map[string]any{"mediaId": "没有"})}}))["planId"].(string)
	next, err := callTool(t, s, "submit_edit_plan", map[string]any{"title": "后", "continueFrom": bad, "steps": []any{planStep("", "add_text", map[string]any{"text": "字"})}})
	planEnded(t, e, bad)
	if err == nil {
		if got := planEnded(t, e, next["planId"].(string)); got.Status == "done" || got.Error != laterBatch {
			t.Fatal(got.Status, got.Error)
		}
	}
	if _, err := callTool(t, s, "submit_edit_plan", map[string]any{"title": "再后", "continueFrom": bad, "steps": []any{planStep("", "add_text", map[string]any{"text": "字"})}}); err == nil {
		t.Fatal("接在没做成的后面应报错")
	}
	if now, _ := e.GetProject(p.ID); !sameContent(now, p) {
		t.Fatal("时间线变了")
	}
	ok := mustTool(t)(callTool(t, s, "submit_edit_plan", map[string]any{"title": "重来", "steps": []any{planStep("", "add_text", map[string]any{"text": "字"})}}))
	waitPlanDone(t, e, ok["planId"].(string))
}

// 执行中：暂停、调速、立即完成。
func TestMCPStreamControls(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 1)
	watchPlans(t, e)
	j, _ := e.startMCP(p.ID, codex, "", slicesRepeat(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": Second}), 40), nil, nil)
	id := j.plan.StreamID
	time.Sleep(50 * time.Millisecond)
	if err := e.ControlStream(id, "pause", StreamOptions{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(900 * time.Millisecond)
	held, _ := e.GetPlan(j.plan.ID)
	time.Sleep(500 * time.Millisecond)
	still, _ := e.GetPlan(j.plan.ID)
	count := func(p *EditPlan) (n int) {
		for _, s := range p.Steps {
			if s.Status == "done" {
				n++
			}
		}
		return
	}
	if held.Status != "paused" || count(held) != count(still) {
		t.Fatal("暂停后还在走", held.Status, count(held), count(still))
	}
	if err := e.ControlStream(id, "pace", StreamOptions{Cursors: 0, Pace: 3}); err == nil {
		t.Fatal("速度不在可选范围")
	}
	if err := e.ControlStream(id, "pace", StreamOptions{Cursors: 0, Pace: 5}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := e.ControlStream(id, "finish", StreamOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.waitMCP(t.Context(), j, nil); err != nil || time.Since(start) > time.Second {
		t.Fatal("没有立即完成", err, time.Since(start))
	}
	now, _ := e.GetProject(p.ID)
	next, _ := e.startMCP(p.ID, codex, "", []Op{op("add_text", map[string]any{"text": "字"})}, nil, nil)
	if len(now.MainTrack().Clips) != 40 || next.plan.StreamID != id || next.plan.Pace != 5 {
		t.Fatal("后面几批应沿用调过的速度", next.plan.Pace)
	}
	<-next.done
}

// 界面断开一小会儿当作重连，节奏不变；从来没连过就直接写完。
func TestHubReconnectGrace(t *testing.T) {
	h := NewHub()
	if h.Watched() {
		t.Fatal("没有界面")
	}
	_, off := h.Subscribe()
	off()
	if !h.Watched() {
		t.Fatal("刚断开应当作重连")
	}
	h.left = time.Now().Add(-uiGrace)
	if h.Watched() {
		t.Fatal("已经关掉了")
	}
}

// 工具新建草稿后用户切去看别的：不指明草稿的修改仍落在工具自己的草稿上。
func TestMCPKeepsOwnDraft(t *testing.T) {
	e := testEngine(t)
	other := draft(t, e, 5)
	s := NewMCPServer(e)
	mine := mustTool(t)(callTool(t, s, "create_project", map[string]any{"name": "工具的"}))["id"].(string)
	if err := e.SetActive(other.ID); err != nil {
		t.Fatal(err)
	}
	mustTool(t)(callTool(t, s, "add_text", map[string]any{"text": "字"}))
	a, _ := e.GetProject(mine)
	b, _ := e.GetProject(other.ID)
	if a.Rev == 0 || !strings.Contains(string(snapshot(a)), `"字"`) || !sameContent(b, other) {
		t.Fatal("改错了草稿")
	}
}

// 声音设计：一段一段放上去，最后写入的与不演示时完全相同，一次撤销。
func TestMCPSoundOneByOne(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 5)
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "fx", Name: "关门", Path: "/x/fx.wav", Kind: "audio", DurationUs: Second, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	var events []autoSoundEvent
	for i := 0; i < 5; i++ {
		events = append(events, autoSoundEvent{soundEvent: soundEvent{EventID: fmt.Sprint("e", i), TargetUs: int64(i*4+1) * Second}, MediaID: "fx", DurationUs: Second, Volume: .4})
	}
	final := cloneProject(p)
	ops, placed, err := e.stageAutoSounds(t.Context(), final, events)
	if err != nil {
		t.Fatal(err)
	}
	seen := watchPlans(t, e)
	j, err := e.startMCP(p.ID, codex, autoSoundLabel, ops, final, placed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.waitMCP(t.Context(), j, nil); err != nil {
		t.Fatal(err)
	}
	now, _ := e.GetProject(p.ID)
	if !sameContent(now, final) || now.Rev != p.Rev+1 {
		t.Fatal("与不演示时不一致")
	}
	time.Sleep(20 * time.Millisecond)
	n := 0
	for _, ev := range seen() {
		if ev.Type == "mcp.step" {
			n++
		}
	}
	if n != 5 || maxOverlap(seen()) < 3 {
		t.Fatal("没有逐段演示", n)
	}
	if err := e.UndoPlan(j.plan.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	if back, _ := e.GetProject(p.ID); !sameContent(back, p) {
		t.Fatal("撤销没有回到原样")
	}
}

// 边剪边导入：自己提交的几批还在做，导入排在后面，不丢、不报错；别人的计划在做时仍然马上说明。
func TestMCPImportBetweenBatches(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 5)
	watchPlans(t, e)
	s := NewMCPServer(e)
	var last string
	for i := 0; i < 2; i++ {
		last = mustTool(t)(callTool(t, s, "submit_edit_plan", map[string]any{"title": "镜头", "steps": []any{planStep("", "add_clip", map[string]any{"mediaId": "ma", "durationUs": Second}), planStep("", "add_clip", map[string]any{"mediaId": "ma", "durationUs": Second})}}))["planId"].(string)
	}
	fresh := func(id string) []*Media {
		return []*Media{{ID: id, Name: id, Path: "/x/" + id + ".mp4", Kind: "video", DurationUs: Second}}
	}
	if _, err := e.register(t.Context(), p.ID, Actor{Kind: "mcp", Name: "别的工具"}, fresh("other"), true); err == nil {
		t.Fatal("别人的计划在做，应马上说明")
	}
	if _, err := e.register(t.Context(), p.ID, codex, fresh("mine"), true); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.GetPlan(last); got.Status != "done" {
		t.Fatal("没有等自己的步骤做完", got.Status)
	}
	next := mustTool(t)(callTool(t, s, "submit_edit_plan", map[string]any{"title": "接着", "steps": []any{planStep("", "add_clip", map[string]any{"mediaId": "mine"})}}))
	waitPlanDone(t, e, next["planId"].(string))
	now, _ := e.GetProject(p.ID)
	if now.FindMedia("mine") == nil || len(now.MainTrack().Clips) != 5 {
		t.Fatal("素材或片段丢了")
	}
}

// 一次分离好几段原声：逐段出现，每个光标落在自己那一段的位置上；结果与不演示时一致。
func TestMCPDetachMany(t *testing.T) {
	e := testEngine(t)
	p := draft(t, e, 30)
	quick(e, 5)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", slicesRepeat(op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 2 * Second}), 5))
	if err != nil {
		t.Fatal(err)
	}
	keep := map[string]bool{}
	for _, tr := range p.Tracks {
		keep[tr.ID] = true
		for _, c := range tr.Clips {
			keep[c.ID] = true
		}
	}
	o := op("detach_audio", map[string]any{"trackId": p.MainTrack().ID})
	serial := cloneProject(p)
	if _, err := Apply(serial, o); err != nil {
		t.Fatal(err)
	}
	cutVoice(serial, p, nil)
	events := watchPlans(t, e)
	saved, _, err := e.doMCPBatch(t.Context(), p.ID, codex, "", []Op{o})
	if err != nil || canonical(saved, keep) != canonical(serial, keep) {
		t.Fatal("与不演示时不一致", err)
	}
	time.Sleep(20 * time.Millisecond)
	var lands []int64
	steps := 0
	for _, ev := range events() {
		if ev.Type == "mcp.step" {
			steps++
		}
		if d, ok := ev.Data.(map[string]any); ok && ev.Type == "plan.step" && d["phase"] == "land" {
			at := d["target"].(map[string]any)
			if at["trackKind"] != "audio" || at["endUs"].(float64)-at["startUs"].(float64) != 2e6 {
				t.Fatal("落点不对", at)
			}
			lands = append(lands, int64(at["startUs"].(float64))/Second)
		}
	}
	if steps != 5 || fmt.Sprint(lands) != "[0 2 4 6 8]" {
		t.Fatal(steps, lands)
	}
}
