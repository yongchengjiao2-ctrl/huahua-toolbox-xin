package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// watchPlans 模拟连着一个界面，返回到目前为止收到的全部事件。
func watchPlans(t *testing.T, e *Engine) func() []Event {
	t.Helper()
	ch, cancel := e.Hub.Subscribe()
	var mu sync.Mutex
	var got []Event
	quit := make(chan struct{})
	go func() {
		for {
			select {
			case raw := <-ch:
				var ev Event
				if json.Unmarshal(raw, &ev) == nil {
					mu.Lock()
					got = append(got, ev)
					mu.Unlock()
				}
			case <-quit:
				return
			}
		}
	}()
	t.Cleanup(func() { cancel(); close(quit) })
	return func() []Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]Event(nil), got...)
	}
}

func planEnded(t *testing.T, e *Engine, id string) *EditPlan {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if p, _ := e.GetPlan(id); p.Status == "done" || p.Status == "failed" || p.Status == "stopped" || p.Status == "discarded" {
			return p
		}
	}
	t.Fatal("计划没有结束")
	return nil
}

// sameContent 比较除版本号、时间戳之外的全部内容，包括素材引用和编号。
func sameContent(a, b *Project) bool {
	x, y := cloneProject(a), cloneProject(b)
	x.Rev, y.Rev, x.UpdatedAt, y.UpdatedAt = 0, 0, time.Time{}, time.Time{}
	return bytes.Equal(snapshot(x), snapshot(y))
}

func onDisk(t *testing.T, e *Engine, id string) *Project {
	t.Helper()
	b, err := os.ReadFile(e.projectPath(id))
	if err != nil {
		t.Fatal(err)
	}
	return restore(b)
}

// canonical 把随机编号换成按位置的序号，两次执行才能比较。
func canonical(p *Project, keep map[string]bool) string {
	x := cloneProject(p)
	x.Rev, x.UpdatedAt = 0, time.Time{}
	names := []string{}
	n := 0
	name := func(id string) {
		if id != "" && !keep[id] {
			names = append(names, id, fmt.Sprintf("新%d", n))
			n++
		}
	}
	for _, t := range x.Tracks {
		name(t.ID)
		for _, c := range t.Clips {
			name(c.ID)
			if c.SFXMeta != nil {
				c.SFXMeta.EventID = ""
			}
		}
	}
	for _, m := range x.Markers {
		name(m.ID)
	}
	b, _ := json.Marshal(x)
	return strings.NewReplacer(names...).Replace(string(b))
}

// crewProject 一个有各种轨道和片段的草稿，供随机计划使用。
func crewProject(t *testing.T, e *Engine, r *rand.Rand) *Project {
	t.Helper()
	p := withMedia(t, e, 20, 15, 12)
	music := []*Media{{ID: "mus", Name: "紧张配乐", Path: "/x/m.mp3", Kind: "audio", DurationUs: 60 * Second, HasAudio: true},
		{ID: "vo", Name: "旁白", Path: "/x/v.mp3", Kind: "audio", DurationUs: 30 * Second, HasAudio: true}}
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, music); err != nil {
		t.Fatal(err)
	}
	var ops []Op
	for i := 0; i < 5; i++ {
		ops = append(ops, op("add_clip", map[string]any{"mediaId": []string{"ma", "mb", "mc"}[r.Intn(3)], "inUs": Second, "durationUs": int64(2+r.Intn(4)) * Second}))
	}
	for i := 0; i < 4; i++ {
		ops = append(ops, op("add_text", map[string]any{"text": fmt.Sprint("字", i), "startUs": int64(i*4) * Second, "durationUs": 2 * Second}))
	}
	ops = append(ops, op("add_clip", map[string]any{"mediaId": "mus", "startUs": 0, "durationUs": 20 * Second}),
		op("add_track", map[string]any{"kind": "audio", "name": "旁白", "audioRole": "dialogue"}),
		op("add_track", map[string]any{"kind": "video", "name": "画中画"}))
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range p.Tracks {
		var more []Op
		if tr.AudioRole == "dialogue" {
			for i := 0; i < 3; i++ {
				more = append(more, op("add_clip", map[string]any{"mediaId": "vo", "trackId": tr.ID, "startUs": int64(1+i*6) * Second, "durationUs": 3 * Second}))
			}
		}
		if tr.Name == "画中画" {
			for i := 0; i < 3; i++ {
				more = append(more, op("add_clip", map[string]any{"mediaId": "mb", "trackId": tr.ID, "startUs": int64(1+i*6) * Second, "durationUs": 3 * Second}))
			}
		}
		if len(more) > 0 {
			if p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", more); err != nil {
				t.Fatal(err)
			}
		}
	}
	return p
}

// randomPlan 逐步生成在串行执行下合法的计划，约三成步骤引用前面步骤新建的片段。
func randomPlan(p *Project, r *rand.Rand, n int) []*PlanStep {
	work := cloneProject(p)
	known := map[string]bool{}
	for _, t := range p.Tracks {
		known[t.ID] = true
		for _, c := range t.Clips {
			known[c.ID] = true
		}
	}
	origin := map[string]string{} // 预演编号 → 引用写法
	refs := map[string]*OpResult{}
	var steps []*PlanStep
	for try := 0; len(steps) < n && try < n*30; try++ {
		var clips []*Clip
		var at []*Track
		for _, t := range work.Tracks {
			for _, c := range t.Clips {
				if known[c.ID] || origin[c.ID] != "" {
					clips, at = append(clips, c), append(at, t)
				}
			}
		}
		if len(clips) == 0 {
			break
		}
		k := r.Intn(len(clips))
		c, tr := clips[k], at[k]
		id := func(real string) string {
			if known[real] {
				return real
			}
			return origin[real]
		}
		if id(tr.ID) == "" {
			continue
		}
		cid, tid := id(c.ID), id(tr.ID)
		sec := func(max int) int64 { return int64(r.Intn(max*4)) * Second / 4 }
		var o Op
		switch r.Intn(24) {
		case 0, 1:
			o = op("add_clip", map[string]any{"mediaId": []string{"ma", "mb", "mc", "mus", "vo"}[r.Intn(5)], "durationUs": Second + sec(3)})
		case 2, 3:
			args := map[string]any{"mediaId": []string{"ma", "mb"}[r.Intn(2)], "durationUs": Second + sec(3), "startUs": sec(20)}
			if tr.Kind == TrackVideo {
				args["trackId"] = tid
			}
			o = op("add_clip", args)
		case 4:
			o = op("add_text", map[string]any{"text": fmt.Sprint("新", len(steps)), "startUs": sec(20), "durationUs": Second + sec(2)})
		case 5:
			o = op("set_captions", map[string]any{"cues": []CaptionCue{{StartUs: sec(20), DurationUs: Second, Text: fmt.Sprint("幕", len(steps))}}, "replace": r.Intn(5) == 0})
		case 6, 7:
			o = op("trim_clip", map[string]any{"clipId": cid, "side": []string{"left", "right"}[r.Intn(2)], "toUs": c.StartUs + sec(5)})
		case 8, 9:
			o = op("split_clip", map[string]any{"clipId": cid, "atUs": c.StartUs + c.DurationUs/int64(2+r.Intn(3))})
		case 10, 11:
			args := map[string]any{"clipId": cid, "startUs": sec(25)}
			if r.Intn(4) == 0 {
				args["newTrack"] = true
			}
			o = op("move_clip", args)
		case 12:
			o = op("delete_clips", map[string]any{"clipIds": []string{cid}, "ripple": r.Intn(3) == 0})
		case 13:
			o = op("duplicate_clip", map[string]any{"clipId": cid})
		case 14, 15:
			o = op("set_clip", map[string]any{"clipId": cid, "patch": map[string]any{"volume": float64(r.Intn(8)) / 4, "fadeInUs": sec(1)}})
		case 16:
			o = op("set_clip", map[string]any{"clipId": cid, "patch": map[string]any{[]string{"speed", "Speed"}[r.Intn(2)]: 0.5 + float64(r.Intn(6))/2}})
		case 17:
			o = op("set_track", map[string]any{"trackId": tid, []string{"solo", "muted", "locked"}[r.Intn(3)]: r.Intn(3) == 0})
		case 18:
			o = op("mix_audio", map[string]any{"action": []string{"duck", "unduck"}[r.Intn(2)]})
		case 19:
			o = op("close_gaps", map[string]any{})
		case 20:
			o = op("add_marker", map[string]any{"atUs": sec(20), "label": fmt.Sprint(len(steps))})
		case 21:
			o = op("detach_audio", map[string]any{"clipId": cid})
		case 22:
			o = op([]string{"freeze_frame", "add_keyframe"}[r.Intn(2)], map[string]any{"clipId": cid, "property": "scale", "atUs": c.DurationUs / 2, "value": 1.5})
		case 23:
			vol := .5
			target := sec(20)
			o = op("place_sfx", placeSFXArgs{MediaID: "mus", TargetUs: &target, DurationUs: Second, Volume: &vol, SFXMeta: SFXMeta{EventID: fmt.Sprint("e", len(steps))}})
		}
		s := &PlanStep{Label: o.Type, Op: o, Ref: fmt.Sprintf("s%d", len(steps))}
		probe := cloneProject(work)
		res, err := Apply(probe, resolveRefs(o, refs))
		if err != nil {
			continue
		}
		work = probe
		refs[s.Ref] = res
		for i, x := range res.ClipIDs {
			if !known[x] && origin[x] == "" {
				origin[x] = fmt.Sprintf("$%s#%d", s.Ref, i)
			}
		}
		if res.TrackID != "" && !known[res.TrackID] && origin[res.TrackID] == "" {
			origin[res.TrackID] = "$" + s.Ref + ".track"
		}
		steps = append(steps, s)
	}
	return steps
}

// 随机计划：不管几个光标、每步快慢如何，结果都与按顺序逐步执行相同；整组一次撤销就回到原样。
func TestCrewMatchesSerial(t *testing.T) {
	rounds := 60
	if testing.Short() {
		rounds = 10
	}
	if n, _ := strconv.Atoi(os.Getenv("HUAHUA_CREW_ROUNDS")); n > 0 {
		rounds = n
	}
	overlapped := 0
	for seed := 0; seed < rounds; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		e := testEngine(t)
		p := crewProject(t, e, r)
		steps := randomPlan(p, r, 5+r.Intn(20))
		keep := map[string]bool{}
		for _, tr := range p.Tracks {
			keep[tr.ID] = true
			for _, c := range tr.Clips {
				keep[c.ID] = true
			}
		}
		serial := cloneProject(p)
		if _, err := dryRun(serial, steps); err != nil {
			t.Fatal(seed, err)
		}
		for _, s := range steps { // 与计划收尾时相同：整组完成后补一次原声切点
			if voiceEdit(s.Op) {
				cutVoice(serial, p, nil)
				break
			}
		}
		events := watchPlans(t, e)
		plan, err := e.submitPlan(p.ID, "test", "随机", "", steps, true)
		if err != nil {
			t.Fatal(seed, err)
		}
		if err := e.ApprovePlan(plan.ID, 1+r.Intn(16), 100+float64(r.Intn(200))); err != nil {
			t.Fatal(seed, err)
		}
		if got := planEnded(t, e, plan.ID); got.Status != "done" {
			t.Fatalf("seed %d: %s %s", seed, got.Status, got.Error)
		}
		after, _ := e.GetProject(p.ID)
		if a, b := canonical(after, keep), canonical(serial, keep); a != b {
			for i, s := range steps {
				t.Logf("%d %s %s", i, s.Op.Type, s.Op.Args)
			}
			t.Fatalf("seed %d 与串行不一致\n并行 %s\n串行 %s", seed, a, b)
		}
		if !sameContent(after, onDisk(t, e, p.ID)) {
			t.Fatal(seed, "完成后没有落盘")
		}
		overlapped += maxOverlap(events())
		if err := e.UndoPlan(plan.ID, Actor{Kind: "ui"}); err != nil {
			t.Fatal(seed, err)
		}
		if back, _ := e.GetProject(p.ID); !sameContent(back, p) {
			t.Fatal(seed, "整组撤销没有回到原样")
		}
	}
	if overlapped <= rounds {
		t.Fatalf("随机计划几乎没有并行：%d", overlapped)
	}
}

type stepSpan struct {
	index, cursor int
	start, land   int64
}

// stepSpans 从事件里取出每一步的出发和写入次序。用事件序号而不是毫秒，避免同一毫秒分不清。
func stepSpans(events []Event) map[int]*stepSpan {
	out := map[int]*stepSpan{}
	for n, ev := range events {
		if ev.Type != "plan.step" {
			continue
		}
		d := ev.Data.(map[string]any)
		i := int(d["index"].(float64))
		if d["phase"] == "travel" {
			out[i] = &stepSpan{index: i, cursor: int(d["cursor"].(float64)), start: int64(n)}
		} else if s := out[i]; s != nil {
			s.land = int64(n)
		}
	}
	return out
}

func maxOverlap(events []Event) int {
	active, most := 0, 0
	for _, ev := range events {
		if ev.Type != "plan.step" {
			continue
		}
		if ev.Data.(map[string]any)["phase"] == "travel" {
			active++
			most = max(most, active)
		} else {
			active--
		}
	}
	return most
}

// 同一对象按顺序；结构性步骤前面全部完成才开始，后面的等它完成；其余同时进行。
func TestCrewOrdering(t *testing.T) {
	e := testEngine(t)
	p := crewProject(t, e, rand.New(rand.NewSource(1)))
	var pip, voice, text *Track
	for _, tr := range p.Tracks {
		switch {
		case tr.Name == "画中画":
			pip = tr
		case tr.AudioRole == "dialogue":
			voice = tr
		case tr.Kind == TrackText:
			text = tr
		}
	}
	vol := func(c *Clip, v float64) *PlanStep {
		return &PlanStep{Op: op("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"volume": v}})}
	}
	main := p.MainTrack().Clips
	steps := []*PlanStep{
		vol(main[0], .5), vol(main[1], .5), vol(voice.Clips[0], .5), // 0–2 各不相干
		vol(main[0], .7), // 3 与 0 同一片段
		{Op: op("trim_clip", map[string]any{"clipId": pip.Clips[0].ID, "side": "right", "toUs": pip.Clips[0].StartUs + Second})}, // 4
		{Op: op("move_clip", map[string]any{"clipId": pip.Clips[1].ID, "startUs": 15 * Second})},                                 // 5 与 4 同一轨道
		{Op: op("delete_clips", map[string]any{"clipIds": []string{text.Clips[0].ID}, "ripple": true})},                          // 6 结构性
		vol(main[2], .5), vol(main[3], .5), // 7、8
		{Op: op("close_gaps", map[string]any{})}, // 9 结构性
		vol(main[4], .5),                         // 10
	}
	events := watchPlans(t, e)
	plan, err := e.submitPlan(p.ID, "test", "顺序", "", steps, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ApprovePlan(plan.ID, 6, 20); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	time.Sleep(20 * time.Millisecond)
	s := stepSpans(events())
	before := func(a, b int) {
		t.Helper()
		if s[b].start < s[a].land {
			t.Errorf("第 %d 步应等第 %d 步写入", b, a)
		}
	}
	together := func(a, b int) {
		t.Helper()
		if s[a].start > s[b].land || s[b].start > s[a].land {
			t.Errorf("第 %d、%d 步应同时进行", a, b)
		}
		if s[a].cursor == s[b].cursor {
			t.Errorf("第 %d、%d 步用了同一个光标", a, b)
		}
	}
	before(0, 3)
	before(4, 5)
	for i := 0; i < 6; i++ {
		before(i, 6)
	}
	for _, i := range []int{7, 8} {
		before(6, i)
		before(i, 9)
	}
	before(9, 10)
	together(0, 1)
	together(1, 2)
	together(2, 4)
	together(7, 8)
}

func TestCrewStepEvents(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	events := watchPlans(t, e)
	plan, err := e.submitPlan(p.ID, "test", "事件", "", []*PlanStep{
		{Label: "放镜头", Ref: "a", Op: op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 4 * Second})},
		{Label: "写字幕", Op: op("set_captions", map[string]any{"cues": []CaptionCue{{StartUs: Second, DurationUs: Second, Text: "你好"}}})},
		{Label: "修剪", Op: op("trim_clip", map[string]any{"clipId": "$a", "side": "left", "toUs": Second})},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"media 素材 拖入画面", "caption 字幕 写入字幕", "edit 剪辑 修剪开头"} { // 等待确认时计划卡就要能取色
		if s := plan.Steps[i]; s.Role+" "+s.RoleName+" "+s.Verb != want {
			t.Fatal(i, s.Role, s.RoleName, s.Verb)
		}
	}
	if err := e.ApprovePlan(plan.ID, 6, 5); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	time.Sleep(20 * time.Millisecond)
	type want struct {
		role, name, verb, from string
		ms                     float64
	}
	wants := []want{{"media", "素材", "拖入画面", "ma", 208}, {"caption", "字幕", "写入字幕", "", 170}, {"edit", "剪辑", "修剪开头", "", 180}}
	seen := map[string]int64{}
	for _, ev := range events() {
		if ev.Type != "plan.step" {
			continue
		}
		d := ev.Data.(map[string]any)
		i := int(d["index"].(float64))
		w := wants[i]
		from, _ := d["from"].(string)
		if d["role"] != w.role || d["roleName"] != w.name || d["verb"] != w.verb || from != w.from || d["durationMs"] != w.ms {
			t.Fatalf("第 %d 步 %v", i, d)
		}
		for _, old := range []string{"planId", "status", "cursor", "color"} {
			if _, ok := d[old]; !ok {
				t.Fatal("旧字段丢失", old)
			}
		}
		seen[fmt.Sprint(i, d["phase"])] = ev.At
		target := d["target"].(map[string]any)
		if d["phase"] == "land" && target["trackId"] == nil || i == 0 && target["endUs"] != 4e6 {
			t.Fatalf("落点 %v", target)
		}
		if d["phase"] == "travel" && d["op"] == nil {
			t.Fatal("缺少 op")
		}
	}
	// 78% 时写入：208 毫秒的步骤在约 162 毫秒处落下
	if len(seen) != 6 {
		t.Fatal(seen)
	}
	if d := seen["0land"] - seen["0travel"]; d < 155 || d > 400 {
		t.Fatalf("写入时刻 %d ms", d)
	}
}

// 没有界面连接时不等待。
func TestCrewHeadlessIsInstant(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 30)
	var steps []*PlanStep
	for i := 0; i < 12; i++ {
		steps = append(steps, &PlanStep{Op: op("add_clip", map[string]any{"mediaId": "ma", "durationUs": Second})})
	}
	plan, _ := e.submitPlan(p.ID, "test", "无界面", "", steps, true)
	start := time.Now()
	_ = e.ApprovePlan(plan.ID, 1, 1)
	planEnded(t, e, plan.ID)
	if d := time.Since(start); d > 2*time.Second { // 有界面时要 12 秒多
		t.Fatal("没有界面也在等待", d)
	}
}

// 在随机时刻停止：内存和磁盘都与执行前一致，不留撤销记录，已有的撤销、重做不受影响。
func TestCrewStopRestores(t *testing.T) {
	stopped, partial := 0, 0
	for seed := 0; seed < 40; seed++ {
		r := rand.New(rand.NewSource(int64(1000 + seed)))
		e := testEngine(t)
		p := crewProject(t, e, r)
		if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "可重做", []Op{op("add_marker", map[string]any{"atUs": 1})}); err != nil {
			t.Fatal(err)
		}
		p, _, _ = e.Undo(p.ID, Actor{Kind: "ui"})
		history := fmt.Sprint(e.HistoryInfo(p.ID))
		watchPlans(t, e)
		plan, err := e.submitPlan(p.ID, "test", "停止", "", randomPlan(p, r, 15), true)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.ApprovePlan(plan.ID, 1+r.Intn(8), 60); err != nil {
			t.Fatal(err)
		}
		if seed%4 == 0 {
			_ = e.PausePlan(plan.ID) // 暂停中停止也要恢复
		}
		time.Sleep(time.Duration(r.Intn(90)) * time.Millisecond)
		mid, _ := e.GetProject(p.ID)
		if !sameContent(p, onDisk(t, e, p.ID)) {
			if now, _ := e.GetPlan(plan.ID); now.Status != "done" {
				t.Fatal(seed, "执行期间磁盘上出现了半成品")
			}
		}
		err = e.StopPlan(plan.ID)
		got := planEnded(t, e, plan.ID)
		if err != nil {
			if got.Status != "done" {
				t.Fatal(seed, err)
			}
			continue // 已经全部做完
		}
		stopped++
		if mid.Rev != p.Rev {
			partial++
		}
		now, _ := e.GetProject(p.ID)
		if got.Status != "stopped" || got.Error != "已停止，时间线已恢复" || !sameContent(now, p) || !sameContent(onDisk(t, e, p.ID), p) {
			t.Fatalf("seed %d: 停止后不一致 %s %s", seed, got.Status, got.Error)
		}
		if h := fmt.Sprint(e.HistoryInfo(p.ID)); h != history {
			t.Fatalf("撤销记录变了 %s → %s", history, h)
		}
		time.Sleep(5 * time.Millisecond)
		if later, _ := e.GetProject(p.ID); later.Rev != now.Rev {
			t.Fatal(seed, "停止之后还有写入")
		}
		if _, _, err := e.Redo(p.ID, Actor{Kind: "ui"}); err != nil {
			t.Fatal(seed, "恢复后不能继续编辑", err)
		}
	}
	if stopped < 20 || partial < 10 {
		t.Fatalf("停止时机覆盖不够：停止 %d，其中写了一半 %d", stopped, partial)
	}
}

// 步骤失败：整组恢复，并写明是哪一步。
func TestCrewFailureRestores(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("需要 ffmpeg")
	}
	p := withMedia(t, e, 10)
	p, _, _ = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	watchPlans(t, e)
	run := func(last Op) *EditPlan {
		plan, err := e.submitPlan(p.ID, "test", "失败", "", []*PlanStep{
			{Label: "标题", Op: op("add_text", map[string]any{"text": "a"})},
			{Label: "标记", Op: op("add_marker", map[string]any{"atUs": 0})},
			{Label: "最后一步", Op: last, DependsOn: []int{0, 1}},
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		_ = e.ApprovePlan(plan.ID, 6, 50)
		got := planEnded(t, e, plan.ID)
		now, _ := e.GetProject(p.ID)
		if got.Status != "failed" || !strings.Contains(got.Error, "第 3 步「最后一步」") || !strings.Contains(got.Error, "时间线已恢复") || !sameContent(now, p) || !sameContent(onDisk(t, e, p.ID), p) || e.HistoryInfo(p.ID)["undoPlanId"] == plan.ID {
			t.Fatalf("%s %s", got.Status, got.Error)
		}
		if got.Steps[2].Status != "failed" || got.Steps[0].Status != "skipped" {
			t.Fatal("步骤状态", got.Steps[0].Status, got.Steps[2].Status)
		}
		return got
	}
	run(op("split_clip", map[string]any{"clipId": "没有", "atUs": 1})) // 预演就能发现
	run(op("mix_audio", map[string]any{"action": "normalize"}))      // 前两步写完，测量响度时素材文件不在
	// 存不进去也要恢复
	if err := os.Mkdir(e.projectPath(p.ID)+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	plan, _ := e.submitPlan(p.ID, "test", "磁盘", "", []*PlanStep{{Op: op("add_text", map[string]any{"text": "a"})}}, true)
	_ = e.ApprovePlan(plan.ID, 1, 50)
	got := planEnded(t, e, plan.ID)
	now, _ := e.GetProject(p.ID)
	if got.Status != "failed" || !strings.Contains(got.Error, "保存失败") || !sameContent(now, p) || !sameContent(onDisk(t, e, p.ID), p) {
		t.Fatalf("保存失败未恢复 %s %s", got.Status, got.Error)
	}
}

// 真的杀掉进程：重新打开后草稿与执行前一致。
func TestCrewCrashKeepsDraft(t *testing.T) {
	if dir := os.Getenv("HUAHUA_CREW_CRASH_DIR"); dir != "" {
		e, err := NewEngine(dir, "test")
		if err != nil {
			t.Fatal(err)
		}
		p := e.ListProjects()[0]
		watchPlans(t, e)
		var steps []*PlanStep
		for i := 0; i < 12; i++ {
			steps = append(steps, &PlanStep{Op: op("add_clip", map[string]any{"mediaId": "ma", "durationUs": Second})})
		}
		plan, err := e.submitPlan(p.ID, "test", "崩溃", "", steps, true)
		if err != nil {
			t.Fatal(err)
		}
		_ = e.ApprovePlan(plan.ID, 6, 20)
		for {
			if now, _ := e.GetProject(p.ID); len(now.MainTrack().Clips) >= 5 {
				fmt.Println("写了一半")
				select {}
			}
			time.Sleep(time.Millisecond)
		}
	}
	e := testEngine(t)
	p := withMedia(t, e, 10)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrewCrashKeepsDraft$")
	cmd.Env = append(os.Environ(), "HUAHUA_CREW_CRASH_DIR="+e.DataDir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, _ := out.Read(buf)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !strings.Contains(string(buf[:n]), "写了一半") {
		t.Fatalf("子进程没有执行到一半: %s", buf[:n])
	}
	again, err := NewEngine(e.DataDir, "test")
	if err != nil {
		t.Fatal(err)
	}
	back, err := again.GetProject(p.ID)
	if err != nil || !sameContent(back, p) || back.Rev != p.Rev {
		t.Fatal("重启后草稿不是执行前的样子", err)
	}
}

// 执行期间：人和外部工具的修改被拒绝；后台生成的结果等计划结束再登记，停止也不会丢。
func TestCrewRejectsEdits(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	watchPlans(t, e)
	plan, _ := e.submitPlan(p.ID, "test", "占用", "", []*PlanStep{{Op: op("add_clip", map[string]any{"mediaId": "ma"})}, {Op: op("add_clip", map[string]any{"mediaId": "ma"})}}, true)
	if err := e.ApprovePlan(plan.ID, 1, 1); err != nil {
		t.Fatal(err)
	}
	edit := []Op{op("add_text", map[string]any{"text": "手动"})}
	var busy *planBusyError
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", edit); !errors.As(err, &busy) {
		t.Fatal("界面修改", err)
	}
	for _, ops := range [][]Op{edit, append(edit, edit...)} {
		if _, _, err := e.doMCPBatch(t.Context(), p.ID, Actor{Kind: "mcp"}, "", ops); !errors.As(err, &busy) {
			t.Fatal("外部工具修改", err)
		}
	}
	if _, _, _, err := e.ImportPathsTo(t.Context(), p.ID, Actor{Kind: "ui"}, []string{"/x"}, ""); !errors.As(err, &busy) {
		t.Fatal("导入", err)
	}
	if err := e.DeleteProject(p.ID); !errors.As(err, &busy) {
		t.Fatal("删除草稿", err)
	}
	if e.FFmpeg.Available {
		if _, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{}); !errors.As(err, &busy) {
			t.Fatal("导出", err)
		}
	}
	added := make(chan error, 1)
	go func() {
		_, err := e.AddMedia(p.ID, Actor{Kind: "ai"}, []*Media{{ID: "gen", Name: "配音", Path: "/x/gen.wav", Kind: "audio", DurationUs: Second, HasAudio: true}})
		added <- err
	}()
	time.Sleep(30 * time.Millisecond)
	if err := e.StopPlan(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-added; err != nil {
		t.Fatal(err)
	}
	now, _ := e.GetProject(p.ID)
	if now.FindMedia("gen") == nil || len(now.MainTrack().Clips) != 0 || onDisk(t, e, p.ID).FindMedia("gen") == nil {
		t.Fatal("生成的素材丢失或时间线没有恢复")
	}
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", edit); err != nil {
		t.Fatal("停止后应能编辑", err)
	}
}

// 规划后时间线变了，计划作废；只导入素材不算；停止别的计划也不影响。
func TestCrewStalePlan(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 10)
	mk := func() *EditPlan {
		pl, err := e.submitPlan(p.ID, "test", "计划", "", []*PlanStep{{Op: op("add_text", map[string]any{"text": "a"})}}, true)
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}
	old, kept := mk(), mk()
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "n", Path: "/x/n", Kind: "video", DurationUs: Second}}); err != nil {
		t.Fatal(err)
	}
	other := mk()
	watchPlans(t, e)
	_ = e.ApprovePlan(other.ID, 1, 1)
	_ = e.StopPlan(other.ID)
	planEnded(t, e, other.ID)
	if err := e.ApprovePlan(kept.ID, 1, 50); err != nil {
		t.Fatal("时间线没变却作废", err)
	}
	waitPlanDone(t, e, kept.ID)
	now, _ := e.GetProject(p.ID)
	if err := e.ApprovePlan(old.ID, 1, 50); err == nil {
		t.Fatal("过期计划仍能执行")
	}
	got, _ := e.GetPlan(old.ID)
	after, _ := e.GetProject(p.ID)
	if got.Status != "discarded" || !strings.Contains(got.Error, "作废") || after.Rev != now.Rev {
		t.Fatal(got.Status, got.Error)
	}
}

func TestCrewSettingsDefaults(t *testing.T) {
	e := testEngine(t)
	if s := e.GetSettings(); s.Cursors != 6 || s.Pace != 2 || s.ConfirmCost != 5 || s.CursorStyle != "arrow" || s.FollowOff {
		t.Fatalf("新用户 %+v", s)
	}
	load := func(raw string) Settings {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(dir, "test")
		if err != nil {
			t.Fatal(err)
		}
		return e.GetSettings()
	}
	if s := load(`{"cursors":4,"pace":1,"requirePlanApproval":true}`); s.Cursors != 4 || s.Pace != 1 || s.CursorStyle != "arrow" {
		t.Fatalf("老用户 %+v", s)
	}
	if s := load(`{"cursors":9,"pace":5,"cursorStyle":"crosshair","followOff":true}`); s.Cursors != 9 || s.Pace != 5 || s.CursorStyle != "crosshair" || !s.FollowOff {
		t.Fatalf("保存过的值 %+v", s)
	}
	for raw, want := range map[string]float64{`{"snapOff":true}`: 0, `{"confirmCost":0}`: 0, `{"confirmCost":1}`: 1, `{"confirmCost":50}`: 50} {
		if s := load(raw); s.ConfirmCost != want {
			t.Fatalf("保存过设置的用户，生成前确认不能被新默认改掉：%s → %v", raw, s.ConfirmCost)
		}
	}
	if s := load(`{"snapOff":true}`); s.Cursors != 4 || s.Pace != 1 {
		t.Fatalf("旧文件缺字段 %+v", s)
	}
}
