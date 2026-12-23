package cut

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func waitChatIdle(t *testing.T, e *Engine, pid string) *ChatState {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		st, err := e.GetChat(pid)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Busy {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("对话超时")
	return nil
}

func TestReplaceClipOp(t *testing.T) {
	p := NewProject("换素材", "9:16")
	p.Media = []*Media{
		{ID: "a", Name: "a.mp4", Kind: "video", DurationUs: 10 * Second},
		{ID: "b", Name: "b.mp4", Kind: "video", DurationUs: 2 * Second},
		{ID: "img", Name: "c.png", Kind: "image"},
		{ID: "mus", Name: "m.wav", Kind: "audio", DurationUs: 30 * Second},
	}
	must := func(op string, args any) *OpResult {
		t.Helper()
		r, err := Apply(p, mustOp(op, args))
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		return r
	}
	c1 := must("add_clip", map[string]any{"mediaId": "a", "inUs": 1 * Second, "durationUs": 3 * Second}).ClipIDs[0]
	c2 := must("add_clip", map[string]any{"mediaId": "a", "inUs": 5 * Second, "durationUs": 4 * Second}).ClipIDs[0]
	must("set_clip", map[string]any{"clipId": c1, "patch": map[string]any{"volume": 0.5, "grade": map[string]any{"look": "warm", "intensity": 1}}})

	// 换成更短的素材：入点自动前移，再不够就缩短，主轨补位
	must("replace_clip", map[string]any{"clipId": c1, "mediaId": "b", "inUs": 1 * Second})
	_, _, c := p.FindClip(c1)
	if c.MediaID != "b" || c.InUs != 0 || c.DurationUs != 2*Second || c.Volume != 0.5 || c.Grade == nil || c.Grade.Look != "warm" {
		t.Fatalf("换素材后: %+v", c)
	}
	if _, _, n := p.FindClip(c2); n.StartUs != 2*Second {
		t.Fatalf("主轨没有补位: %d", n.StartUs)
	}
	// 换成图片
	must("replace_clip", map[string]any{"clipId": c2, "mediaId": "img"})
	if _, _, n := p.FindClip(c2); n.Kind != "image" || n.DurationUs != 4*Second {
		t.Fatalf("换成图片: %+v", n)
	}
	// 画面不能换成纯音频
	if _, err := Apply(p, mustOp("replace_clip", map[string]any{"clipId": c1, "mediaId": "mus"})); err == nil {
		t.Fatal("画面片段换成音频应当报错")
	}
}

func TestPlanPauseStopUndo(t *testing.T) {
	e := testEngine(t)
	e.Settings.Pace = 20
	e.Settings.RequirePlanApproval = false
	p, _ := e.CreateProject("暂停", "9:16")
	var steps []*PlanStep
	for i := 0; i < 6; i++ {
		steps = append(steps, &PlanStep{Label: "字", Op: mustOp("add_text", map[string]any{"text": "x", "startUs": int64(i) * Second})})
	}
	// manual：即使设置为自动执行也要等「应用」
	pl, err := e.submitPlan(p.ID, "test", "六个字", "", steps, true)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Status != "pending" || len(pl.Marks) != 6 || pl.Marks[0].Kind != "add" {
		t.Fatalf("手动计划: %s marks=%+v", pl.Status, pl.Marks)
	}
	watchPlans(t, e) // 没有界面连接时不等待，这里要看中途状态
	if err := e.ApprovePlan(pl.ID, 1, 1); err != nil {
		t.Fatal(err)
	}
	// Wait for a real commit so the test is independent of the animation delay.
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		current, _ := e.GetPlan(pl.ID)
		if current.Steps[0].Status == "done" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := e.PausePlan(pl.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	got, _ := e.GetPlan(pl.ID)
	n1 := 0
	for _, s := range got.Steps {
		if s.Status == "done" {
			n1++
		}
	}
	time.Sleep(200 * time.Millisecond)
	got, _ = e.GetPlan(pl.ID)
	n2 := 0
	for _, s := range got.Steps {
		if s.Status == "done" {
			n2++
		}
	}
	if got.Status != "paused" || n2 != n1 || n2 >= 6 {
		t.Fatalf("暂停后还在执行: %s %d→%d", got.Status, n1, n2)
	}
	if err := e.ResumePlan(pl.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if err := e.StopPlan(pl.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, _ = e.GetPlan(pl.ID)
		if got.Status == "stopped" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.Status != "stopped" {
		t.Fatalf("停止: %s", got.Status)
	}
	cur, _ := e.GetProject(p.ID)
	texts := 0
	for _, tr := range cur.Tracks {
		texts += len(tr.Clips)
	}
	if texts != 0 || got.Error != planStopped || e.HistoryInfo(p.ID)["canUndo"] == true {
		t.Fatalf("停止后应恢复到执行前且不留撤销记录: 剩 %d 段 %s", texts, got.Error)
	}
	// 重新提交并完整执行，再看整组撤销
	for _, s := range steps {
		s.Error, s.Result = "", nil
	}
	if pl, err = e.submitPlan(p.ID, "test", "六个字", "", steps, true); err != nil {
		t.Fatal(err)
	}
	if err := e.ApprovePlan(pl.ID, 1, 50); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, pl.ID)
	// 后面又有别的修改时不能单独撤销这一轮
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "标记", []Op{mustOp("add_marker", map[string]any{"atUs": 0})}); err != nil {
		t.Fatal(err)
	}
	if err := e.UndoPlan(pl.ID, Actor{Kind: "ui"}); err == nil {
		t.Fatal("之后有修改时应当拒绝")
	}
	_, _, _ = e.Undo(p.ID, Actor{Kind: "ui"})
	if err := e.UndoPlan(pl.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	got, _ = e.GetPlan(pl.ID)
	cur, _ = e.GetProject(p.ID)
	left := 0
	for _, tr := range cur.Tracks {
		left += len(tr.Clips)
	}
	if !got.Undone || left != 0 {
		t.Fatalf("整组撤销: undone=%v 剩 %d", got.Undone, left)
	}
	_, _, _ = e.Redo(p.ID, Actor{Kind: "ui"})
	if got, _ = e.GetPlan(pl.ID); got.Undone {
		t.Fatal("重做后应恢复")
	}
}

func TestChatEditCloud(t *testing.T) {
	ce := newCloudEnv(t)
	e, pid := ce.e, ce.p.ID
	e.Settings.Pace = 50
	e.Settings.RequirePlanApproval = false // 对话计划不受影响，仍要手动应用
	ms := []*Media{
		{ID: "city", Name: "老城区.mp4", Path: "/x/city.mp4", Kind: "video", DurationUs: 10 * Second},
		{ID: "sea", Name: "IMG_002.mp4", Path: "/x/sea.mp4", Kind: "video", DurationUs: 8 * Second},
	}
	if _, err := e.AddMedia(pid, Actor{Kind: "ui"}, ms); err != nil {
		t.Fatal(err)
	}
	e.updateAnalysis(pid, "sea", func(a *MediaAnalysis) {
		a.Shots = []Shot{{0, 8 * Second, "海边日落，海浪拍岸", []string{"海边", "日落"}}}
		a.mark("shots")
	})
	var ids []string
	for _, in := range []int64{0, 4 * Second} {
		_, res, err := e.Do(pid, Actor{Kind: "ui"}, "放入", []Op{mustOp("add_clip", map[string]any{"mediaId": "city", "inUs": in, "durationUs": 3 * Second})})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, res[0].ClipIDs[0])
	}

	st, err := e.GetChat(pid)
	if err != nil || st.Service == nil || !st.LoggedIn {
		t.Fatalf("对话服务: %+v %v", st, err)
	}
	b0 := ce.balance()
	if _, err := e.SendChat(pid, "第一段换成海边的镜头，第二段快一点，开头加个标题", ChatContext{Selection: []string{ids[0]}, PlayheadUs: 500_000}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendChat(pid, "再来", ChatContext{}); err == nil {
		t.Fatal("处理中应当拒绝新消息")
	}
	st = waitChatIdle(t, e, pid)
	if len(st.Messages) != 2 {
		t.Fatalf("消息数 %d", len(st.Messages))
	}
	rep := st.Messages[1]
	if rep.Error != "" || rep.PlanID == "" || !strings.Contains(rep.Text, "应用") {
		t.Fatalf("回复: %+v", rep)
	}
	if !strings.Contains(strings.Join(rep.Looked, ","), "海边") {
		t.Fatalf("应记录找了海边镜头: %v", rep.Looked)
	}
	// 一轮调用了 4 次模型（找镜头、错误计划、改正、回复），只扣 1 次
	if math.Abs(rep.Cost-1) > 1e-6 || math.Abs(b0-ce.balance()-1) > 1e-6 {
		t.Fatalf("按轮扣费: cost=%v 余额变化=%v", rep.Cost, b0-ce.balance())
	}
	pl, _ := e.GetPlan(rep.PlanID)
	if pl.Status != "pending" || !pl.Manual || pl.Source != "花花 Agent" || len(pl.Steps) != 3 {
		t.Fatalf("计划: %+v", pl)
	}
	kinds := map[string]int{}
	for _, m := range pl.Marks {
		kinds[m.Kind]++
	}
	if kinds["change"] != 2 || kinds["add"] != 1 {
		t.Fatalf("预演高亮: %+v", pl.Marks)
	}
	// 时间线在应用前没有变化
	cur, _ := e.GetProject(pid)
	if _, _, c := cur.FindClip(ids[0]); c.MediaID != "city" {
		t.Fatal("应用前不应改动时间线")
	}
	if err := e.ApprovePlan(pl.ID, 2, 50); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, pl.ID)
	cur, _ = e.GetProject(pid)
	_, _, c1 := cur.FindClip(ids[0])
	_, _, c2 := cur.FindClip(ids[1])
	if c1.MediaID != "sea" || c2.Speed != 2 || c2.DurationUs != 1500*1000 {
		t.Fatalf("应用结果: %+v / %+v", c1, c2)
	}
	if err := e.UndoPlan(pl.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	cur, _ = e.GetProject(pid)
	if _, _, c := cur.FindClip(ids[0]); c.MediaID != "city" {
		t.Fatal("撤销这一轮没有还原")
	}

	// 第二轮：闲聊不出计划；历史里带上一轮的计划状态
	if _, err := e.SendChat(pid, "你好", ChatContext{}); err != nil {
		t.Fatal(err)
	}
	st = waitChatIdle(t, e, pid)
	last := st.Messages[len(st.Messages)-1]
	if last.PlanID != "" || !strings.Contains(last.Text, "换镜头") || math.Abs(st.Cost-2) > 1e-6 {
		t.Fatalf("闲聊: %+v cost=%v", last, st.Cost)
	}
	hist := e.chatHistory(st.Messages[:2])
	hb, _ := json.Marshal(hist)
	if !strings.Contains(string(hb), "已被用户撤销") {
		t.Fatalf("历史应带计划状态: %s", hb)
	}

	// 持久化：重新加载后记录还在
	chatMu.Lock()
	delete(chats, pid)
	chatMu.Unlock()
	st, _ = e.GetChat(pid)
	if len(st.Messages) != 4 || st.Busy {
		t.Fatalf("重新加载: %d busy=%v", len(st.Messages), st.Busy)
	}
	if _, err := e.ResetChat(pid); err != nil {
		t.Fatal(err)
	}
	if st, _ = e.GetChat(pid); len(st.Messages) != 0 {
		t.Fatal("新对话应清空")
	}

	// 未登录
	e.AI.mu.Lock()
	e.AI.CloudTok = ""
	e.AI.mu.Unlock()
	if _, err := e.SendChat(pid, "换镜头", ChatContext{}); err != ErrNeedLogin {
		t.Fatalf("未登录: %v", err)
	}
}

func TestProjectBriefAndOpReference(t *testing.T) {
	ref := opReference()
	for _, want := range []string{"replace_clip", "set_clip", "add_text", "clipId*"} {
		if !strings.Contains(ref, want) {
			t.Fatalf("操作表缺少 %s", want)
		}
	}
	e := testEngine(t)
	p, _ := e.CreateProject("概览", "9:16")
	_, _ = e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "v", Name: "街景.mp4", Path: "/x/v.mp4", Kind: "video", DurationUs: 6 * Second}})
	_, res, _ := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		mustOp("add_clip", map[string]any{"mediaId": "v", "durationUs": 2 * Second}),
		mustOp("add_text", map[string]any{"text": "标题文字", "startUs": 0}),
	})
	_, _, _ = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{mustOp("set_clip", map[string]any{"clipId": res[0].ClipIDs[0], "patch": map[string]any{"speed": 1.5, "volume": 0}})})
	cur, _ := e.GetProject(p.ID)
	brief := e.projectBrief(cur, ChatContext{Selection: []string{res[0].ClipIDs[0]}, PlayheadUs: Second / 2})
	for _, want := range []string{"街景.mp4", "1.5 倍速", "静音", "标题文字", "主轨（磁吸）", "选中的片段：" + res[0].ClipIDs[0], "（在主轨第 1 段", "未分析画面"} {
		if !strings.Contains(brief, want) {
			t.Fatalf("概览缺少「%s」:\n%s", want, brief)
		}
	}
}

// 同一草稿的两轮计划依次执行：后一轮排队，各自的撤销快照互不覆盖；执行中不能手动撤销。
func TestPlansQueuePerProject(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("排队", "9:16")
	mk := func(text string, n int) *EditPlan {
		var steps []*PlanStep
		for i := 0; i < n; i++ {
			steps = append(steps, &PlanStep{Label: text, Op: mustOp("add_text", map[string]any{"text": text, "startUs": int64(i) * Second})})
		}
		pl, err := e.submitPlan(p.ID, "test", text, "", steps, true)
		if err != nil {
			t.Fatal(err)
		}
		return pl
	}
	watchPlans(t, e)
	slow, fast := mk("慢", 6), mk("快", 1)
	if err := e.ApprovePlan(slow.ID, 1, 3); err != nil { // 每步约 0.3 秒
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := e.ApprovePlan(fast.ID, 1, 20); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.GetPlan(fast.ID); got.Status != "queued" {
		t.Fatalf("后一轮应排队，实际 %s", got.Status)
	}
	if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err == nil || !strings.Contains(err.Error(), "正在执行") {
		t.Fatalf("执行中撤销应被拒绝: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		a, _ := e.GetPlan(slow.ID)
		b, _ := e.GetPlan(fast.ID)
		if a.Status == "done" && b.Status == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("超时: %s %s", a.Status, b.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	count := func(text string) int {
		cur, _ := e.GetProject(p.ID)
		n := 0
		for _, tr := range cur.Tracks {
			for _, c := range tr.Clips {
				if c.Text == text {
					n++
				}
			}
		}
		return n
	}
	if count("慢") != 6 || count("快") != 1 {
		t.Fatalf("两轮都应生效: 慢 %d 快 %d", count("慢"), count("快"))
	}
	// 快的一轮在后面完成，在栈顶；撤销它只去掉「快」，「慢」保留
	if info := e.HistoryInfo(p.ID); info["undoPlanId"] != fast.ID {
		t.Fatalf("栈顶应是后一轮: %v", info)
	}
	if err := e.UndoPlan(fast.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	if count("慢") != 6 || count("快") != 0 {
		t.Fatalf("撤销后一轮: 慢 %d 快 %d", count("慢"), count("快"))
	}
	// 排队中的计划可以取消
	q1, q2 := mk("甲", 4), mk("乙", 2)
	_ = e.ApprovePlan(q1.ID, 1, 3)
	time.Sleep(30 * time.Millisecond)
	_ = e.ApprovePlan(q2.ID, 1, 20)
	if err := e.StopPlan(q2.ID); err != nil {
		t.Fatalf("取消排队: %v", err)
	}
	for i := 0; i < 300; i++ {
		if b, _ := e.GetPlan(q2.ID); b.Status == "stopped" {
			if count("乙") != 0 {
				t.Fatal("取消的计划不该执行")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("取消的排队计划没有结束")
}
