package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// 外接工具（MCP）的修改：剪辑计划、批量操作、单个操作、声音设计都交给同一套多光标执行。
// 同一个草稿上的修改按到达的先后排成一队（Engine.planRun），前一个做完才轮到下一个。

const (
	streamIdle  = 10 * time.Minute        // 停下这么久以后，再来的修改算新的一次剪辑
	pinIdle     = 3 * time.Minute         // 工具新建或打开的草稿，这么久没动静就不再盯着
	gatherFor   = 30 * time.Millisecond   // 同时发来的几个单步等一下，凑在一起做
	openFor     = 1500 * time.Millisecond // 等界面切到刚打开的草稿
	mcpAnswerIn = 45 * time.Second        // 多数编程工具 60 秒就算超时，到点先返回编号
	failHold    = BoxMs * time.Millisecond
	// BoxMs 与界面落点高亮的时长一致
	BoxMs = 320
)

const laterBatch = "前一批没有完成，这一批没有执行"

var (
	errUserStopped = errors.New("用户在花花剪辑里停止了这次剪辑，没做完的已经撤回。先问用户要怎么改，再继续")
	errGone        = errors.New("草稿不存在（先在花花剪辑中打开一个草稿，或传 projectId）")
)

// hurry：「不演示了，直接做完」的开关，只能打开一次。
type hurry struct {
	once sync.Once
	ch   chan struct{}
}

func newHurry() *hurry { return &hurry{ch: make(chan struct{})} }
func (h *hurry) now()  { h.once.Do(func() { close(h.ch) }) }
func (h *hurry) on() bool {
	select {
	case <-h.ch:
		return true
	default:
		return false
	}
}

// editStream 是一次连续的剪辑：同一个工具在同一份草稿上接连提交的计划、批量和单步。字段由 e.mu 保护。
type editStream struct {
	lastCreated time.Time
	id          string
	last        time.Time
	client      string
	pace        float64 // 用户在计划卡上调过的速度，后面几批沿用
	paused      bool
	halted      bool // 已停止或中途失败，再来的算新的一次
	untold      bool // 用户停止了，工具还不知道
	refs        map[string]*OpResult
}

// Windows 时钟可能连续返回相同时间。审批和撤销按创建时间排序，
// 在引擎锁内让同一剪辑的批次严格递增，保留时间线变化检查。
func (s *editStream) createdLocked(now time.Time) time.Time {
	if !now.After(s.lastCreated) {
		now = s.lastCreated.Add(time.Nanosecond)
	}
	s.lastCreated = now
	return now
}

func (s *editStream) learn(steps []*PlanStep) {
	for _, st := range steps {
		if st.Ref != "" && st.Result != nil {
			s.refs[st.Ref] = st.Result
		}
	}
}

type mcpPin struct {
	project string
	at      time.Time
}

// mcpFlow 嵌在 Engine 里，由 e.mu 保护。
type mcpFlow struct {
	streams map[string]*editStream  // 草稿 + 工具 → 这一次剪辑
	rounds  map[string]*singleRound // 草稿 → 还没开始、可以继续加入的一轮单步
	pins    map[string]mcpPin       // 工具 → 它新建或打开的草稿
	opening map[string]time.Time    // 刚请界面打开的草稿
	asked   *Event                  // 最近一次请界面打开草稿，界面还没回应
	uiBy    time.Time               // 界面应该在这之前连上（刚启动）
}

// ExpectUI：桌面程序刚启动，界面马上会连上来。
func (e *Engine) ExpectUI(d time.Duration) {
	e.mu.Lock()
	e.uiBy = time.Now().Add(d)
	e.mu.Unlock()
}

// askFor：界面多久没回应，就不再补发打开草稿的通知。
const askFor = 30 * time.Second

// openForUI 工具新建或打开草稿：请界面切过去，之后这个工具不指明草稿的修改都落在它上面。
func (e *Engine) openForUI(client, id string) error {
	if err := e.SetActive(id); err != nil {
		return err
	}
	e.mu.Lock()
	if e.pins == nil {
		e.pins, e.opening = map[string]mcpPin{}, map[string]time.Time{}
	}
	e.pins[client] = mcpPin{id, time.Now()}
	e.opening[id] = time.Now()
	ev := Event{Type: "open", ProjectID: id, Data: map[string]string{"name": e.projects[id].Name, "client": client}, At: time.Now().UnixMilli()}
	e.asked = &ev
	e.mu.Unlock()
	e.Hub.Publish(ev)
	return nil
}

// uiOpened 界面已经定下来看哪份草稿（可能没有切过去），不必再等。
func (e *Engine) uiOpened() {
	e.mu.Lock()
	clear(e.opening)
	if e.Hub.Count() > 0 { // 事件流还没连上时，界面打开的是它自己记得的那份，不算回应
		e.asked = nil
	}
	e.mu.Unlock()
}

// askAgain：界面刚连上事件流时补发的通知。界面启动要先问现在是哪份草稿、再连事件流，
// 工具恰好在这中间（或断线期间）新建、打开草稿，通知就错过了，会一直停在首页或原来那份。
func (e *Engine) askAgain() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.asked == nil || e.projects[e.asked.ProjectID] == nil || time.Since(time.UnixMilli(e.asked.At)) > askFor {
		return nil
	}
	return []Event{*e.asked}
}

// pinnedProject 工具没有指明草稿时用哪份：优先它自己刚打开的，用户切去看别的草稿也不会改错地方。
func (e *Engine) pinnedProject(client string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	pin, ok := e.pins[client]
	if !ok || time.Since(pin.at) > pinIdle || e.projects[pin.project] == nil {
		delete(e.pins, client)
		return ""
	}
	pin.at = time.Now()
	e.pins[client] = pin
	return pin.project
}

// awaitUI 界面正在启动、正在切到这份草稿时等一小会儿，不然开头几步没人看得到。
func (e *Engine) awaitUI(ctx context.Context, pid string) {
	for ctx.Err() == nil {
		seen := e.Hub.Count() > 0
		e.mu.Lock()
		asked, ok := e.opening[pid]
		wait := !seen && time.Now().Before(e.uiBy) || seen && ok && time.Since(asked) < openFor
		if !wait {
			delete(e.opening, pid)
		}
		e.mu.Unlock()
		if !wait {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (e *Engine) paceLocked(s *editStream) float64 {
	if s != nil && s.pace > 0 {
		return s.pace
	}
	return e.Settings.Pace
}

func (e *Engine) holdIfPausedLocked(p *EditPlan) {
	if p.stream != nil && p.stream.paused && !p.paused && !p.stopped {
		p.paused, p.Status, p.wake = true, "paused", make(chan struct{})
	}
}

// ownRunLocked 正在执行的计划是不是这个工具自己提交的。
func (e *Engine) ownRunLocked(pid, client string) bool {
	p := e.plans[e.planBusy[pid]]
	return p != nil && p.stream != nil && p.stream.client == client
}

// briefRunLocked 队里排着的都是这个工具自己提交的，或者都是单个操作：导入排在后面等一会儿，不用拒绝。
func (e *Engine) briefRunLocked(pid string, actor Actor) bool {
	if e.planRun[pid] == nil {
		return false
	}
	some := false
	for _, p := range e.plans {
		if p.ProjectID != pid || !p.live() {
			continue
		}
		some = true
		if p.Kind != "single" && !(actor.Kind == "mcp" && p.stream != nil && p.stream.client == actor.Name) {
			return false
		}
	}
	return some || e.planBusy[pid] == "" // 都写完了，只是光标还在停留
}

// awaitTurnLocked 等前面的步骤做完。计划可能被用户暂停着，所以不会一直等：到点说明原因，工具稍后再导入。
func (e *Engine) awaitTurnLocked(ctx context.Context, pid string, actor Actor) error {
	limit := time.After(mcpAnswerIn)
	for {
		running := e.planRun[pid]
		if running == nil {
			return nil
		}
		if err := e.importBusyLocked(pid, actor); err != nil {
			return err
		}
		late := false
		e.mu.Unlock()
		select {
		case <-running:
		case <-limit:
			late = true
		case <-ctx.Done():
		}
		e.mu.Lock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if late {
			return errors.New("前面提交的步骤还没有做完（可能被用户暂停了），素材没有登记。用 get_edit_plan_status 等它做完，再重新导入")
		}
	}
}

func streamKey(pid, client string) string { return pid + "\x00" + client }

// joinStreamLocked 这次修改算在哪一次剪辑里。用户刚停止过的，先告诉工具一声，不能装作没停；
// asked 表示这次修改还要用户点「执行」，用户自己会把关，不用拦。
func (e *Engine) joinStreamLocked(pid, client string, asked bool) (*editStream, error) {
	key := streamKey(pid, client)
	s := e.streams[key]
	if s != nil && s.halted {
		delete(e.streams, key)
		if s.untold && !asked {
			s.untold = false
			return nil, errUserStopped
		}
		s = nil
	}
	if s == nil || time.Since(s.last) > streamIdle {
		if e.streams == nil {
			e.streams = map[string]*editStream{}
		}
		s = &editStream{id: newID("cut"), client: client, refs: map[string]*OpResult{}}
		e.streams[key] = s
	}
	s.last = time.Now()
	return s, nil
}

// haltStreamLocked 这次剪辑到此为止：排在 from 后面、还没做的几批都不做了。why 为空表示用户停止。
func (e *Engine) haltStreamLocked(s *editStream, from *EditPlan, why string) {
	if s.paused = false; why == "" {
		s.halted = true
	}
	for _, p := range e.plans {
		if p == from || p.stream != s {
			continue
		}
		switch {
		case p.live():
			p.stopWhy = why
			p.stopLocked()
		case p.Status == "pending":
			now := time.Now()
			p.NeedsApproval, p.Status, p.Error, p.DoneAt = false, "discarded", firstNonEmpty(why, "这次剪辑已停止"), &now
			go e.publishPlan(p.ID, p.ProjectID)
		}
	}
}

// followsStreamLocked：时间线变了，但变化只来自同一次剪辑里排在前面的那几批。
func (e *Engine) followsStreamLocked(p *EditPlan, now string) bool {
	for _, q := range e.plans {
		if p.stream != nil && q.stream == p.stream && q.endHash == now && !q.Undone && q.CreatedAt.Before(p.CreatedAt) {
			return true
		}
	}
	return false
}

func (e *Engine) dropStreamsLocked(pid string) {
	for k := range e.streams {
		if strings.HasPrefix(k, pid+"\x00") {
			delete(e.streams, k)
		}
	}
}

// StreamOptions 点按钮时带的参数，与单份计划的「执行」相同。
type StreamOptions struct {
	Cursors int     `json:"cursors"`
	Pace    float64 `json:"pace"`
	Still   bool    `json:"still"` // 系统开启了减少动态效果：不演示移动
}

// ControlStream 计划卡上的按钮，作用于整次剪辑：pause resume stop finish pace approve undo。
func (e *Engine) ControlStream(id, action string, o StreamOptions) error {
	cursors, pace := o.Cursors, o.Pace
	unlock := holdLock(&e.mu)
	defer unlock()
	var s *editStream
	var plans []*EditPlan
	for _, p := range e.plans {
		if p.stream != nil && p.StreamID == id {
			s = p.stream
			plans = append(plans, p)
		}
	}
	if s == nil {
		unlock()
		return errors.New("这次剪辑不存在")
	}
	slices.SortFunc(plans, func(a, b *EditPlan) int { return a.CreatedAt.Compare(b.CreatedAt) })
	var changed []*EditPlan
	var err error
	switch action {
	case "pause":
		s.paused = true
		for _, p := range plans {
			if p.Status == "running" {
				e.holdIfPausedLocked(p)
				changed = append(changed, p)
			}
		}
	case "resume":
		s.paused = false
		for _, p := range plans {
			if p.paused {
				p.paused, p.Status = false, "running"
				close(p.wake)
				changed = append(changed, p)
			}
		}
	case "stop":
		s.untold = true
		e.haltStreamLocked(s, nil, "")
	case "finish":
		s.paused = false
		for _, p := range plans {
			if p.live() {
				p.hurry.now()
				if p.paused {
					p.paused, p.Status = false, "running"
					close(p.wake)
				}
				changed = append(changed, p)
			}
		}
	case "pace":
		if !validPace(pace) {
			err = errPace
			break
		}
		s.pace = pace
		for _, p := range plans {
			if p.live() {
				p.Pace = pace
				changed = append(changed, p)
			}
		}
	case "approve", "undo":
	default:
		err = errors.New("不认识的操作")
	}
	unlock()
	for _, p := range changed {
		e.publishPlan(p.ID, p.ProjectID)
	}
	if err != nil {
		return err
	}
	switch action {
	case "approve":
		if pace > 0 {
			e.mu.Lock()
			s.pace = pace
			e.mu.Unlock()
		}
		some := false
		for _, p := range plans {
			if now, _ := e.GetPlan(p.ID); now == nil || now.Status != "pending" {
				continue
			}
			some = true
			if err := e.approvePlan(p.ID, cursors, pace, o.Still); err != nil {
				return err
			}
		}
		if !some {
			return errors.New("没有等待执行的步骤")
		}
	case "undo":
		return e.undoStream(plans)
	}
	return nil
}

// undoStream 把这次剪辑整组撤销：只撤撤销记录最上面、连续属于它的那些。
func (e *Engine) undoStream(plans []*EditPlan) error {
	mine := map[string]bool{}
	for _, p := range plans {
		mine[p.ID] = true
	}
	pid := plans[0].ProjectID
	n := 0
	for ; ; n++ {
		top, _ := e.HistoryInfo(pid)["undoPlanId"].(string)
		if !mine[top] {
			break
		}
		if err := e.UndoPlan(top, Actor{Kind: "ui"}); err != nil {
			return err
		}
	}
	if n == 0 {
		return errors.New("这次剪辑之后还有别的修改，请先撤销它们")
	}
	return nil
}

// enqueueLocked 排到这份草稿的队尾。前一个做完（previous 关闭）才能开始。
func (e *Engine) enqueueLocked(pid string) (previous, finished chan struct{}) {
	previous, finished = e.planRun[pid], make(chan struct{})
	if previous == nil {
		e.planFrom[pid] = timelineHash(e.projects[pid])
	}
	e.planRun[pid] = finished
	return
}

// ---------- 提交 ----------

// SubmitMCPPlan 外接工具提交的计划。follow 是上一批的编号，接着它做；不传时同一个工具接连提交的自动算一次剪辑。
func (e *Engine) SubmitMCPPlan(projectID, client, title, summary, follow string, steps []*PlanStep) (*EditPlan, error) {
	for i, s := range steps {
		if s != nil && (s.Op.Type == opAddMedia || s.Op.Type == opExport) {
			return nil, fmt.Errorf("第 %d 步: %v %s", i+1, ErrUnknownOp, s.Op.Type)
		}
	}
	unlock := holdLock(&e.mu)
	defer unlock()
	if last := e.plans[follow]; follow != "" {
		switch {
		case last == nil || last.stream == nil:
			unlock()
			return nil, errors.New("continueFrom 指向的计划不存在")
		case projectID != "" && projectID != last.ProjectID:
			unlock()
			return nil, errors.New("continueFrom 指向的计划属于另一份草稿")
		case last.Status == "stopped" || last.Status == "failed" || last.Status == "discarded":
			last.stream.untold = false
			why := last.Error
			unlock()
			return nil, fmt.Errorf("上一批没有完成（%s）。先 get_project 看现在的时间线，再重新安排", why)
		}
		projectID = last.ProjectID
	}
	projectID = e.resolveID(projectID)
	if e.projects[projectID] == nil {
		unlock()
		return nil, errGone
	}
	stream, err := e.joinStreamLocked(projectID, client, e.Settings.RequirePlanApproval)
	unlock()
	if err != nil {
		return nil, err
	}
	return e.submitPlanAt(projectID, client, title, summary, steps, false, nil, func(p *EditPlan) {
		p.CreatedAt = stream.createdLocked(p.CreatedAt)
		p.stream, p.StreamID, p.Pace = stream, stream.id, e.paceLocked(stream)
	})
}

// labelSteps 没写步骤名的，用「动作 + 内容」当名字。
func labelSteps(p *Project, steps []*PlanStep) {
	for _, s := range steps {
		if s.Label != "" {
			continue
		}
		var a struct {
			MediaID string `json:"mediaId"`
			Text    string `json:"text"`
			Label   string `json:"label"`
			Cues    []any  `json:"cues"`
		}
		_ = json.Unmarshal(s.Op.Args, &a)
		s.Label = s.Verb
		name := firstNonEmpty(a.Text, a.Label)
		if m := p.FindMedia(a.MediaID); m != nil {
			name = m.Name
		}
		if r := []rune(strings.TrimSpace(name)); len(r) > 0 {
			if len(r) > 16 {
				r = append(r[:16], '…')
			}
			s.Label += "「" + string(r) + "」"
		} else if len(a.Cues) > 1 {
			s.Label += fmt.Sprintf(" %d 条", len(a.Cues))
		}
		if s.Label == "" {
			s.Label = "修改时间线"
		}
	}
}

// mcpJob 一次批量或单个操作。done 关闭后 project / results / err 才有意义。
type mcpJob struct {
	plan    *EditPlan
	actor   Actor
	label   string
	ops     []Op
	done    chan struct{}
	project *Project
	results []*OpResult
	err     error

	// 声音设计事先算好了结果，执行时只是一段一段放上去，最后写入的就是它
	ready  *Project
	placed []*OpResult
}

func (j *mcpJob) finish(p *Project, r []*OpResult, err error) {
	j.project, j.results, j.err = p, r, err
	close(j.done)
}

// startMCP 排队并立即返回。
func (e *Engine) startMCP(pid string, actor Actor, label string, ops []Op, ready *Project, placed []*OpResult) (*mcpJob, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	pid = e.resolveID(pid)
	if e.projects[pid] == nil {
		return nil, errGone
	}
	if err := e.planBusyLocked(pid); err != nil && !e.ownRunLocked(pid, actor.Name) {
		return nil, err
	}
	stream, err := e.joinStreamLocked(pid, actor.Name, false)
	if err != nil {
		return nil, err
	}
	j := &mcpJob{actor: actor, label: label, ops: ops, ready: ready, placed: placed, done: make(chan struct{})}
	p := &EditPlan{hurry: newHurry(), ID: newID("batch"), ProjectID: pid, Title: firstNonEmpty(label, "批量剪辑"), Source: actor.Name, Kind: "batch",
		Status: "queued", CreatedAt: stream.createdLocked(time.Now()), Cursors: e.Settings.Cursors, Pace: e.paceLocked(stream), stream: stream, StreamID: stream.id}
	j.plan = p
	for _, op := range ops {
		p.Steps = append(p.Steps, &PlanStep{Op: op, Status: "waiting"})
	}
	nameCrew(e.projects[pid], p.Steps)
	labelSteps(e.projects[pid], p.Steps)
	e.trimPlansLocked(pid)
	e.plans[p.ID] = p
	if ready != nil {
		p.Kind = "sound"
	} else if len(ops) == 1 && !manyPieces(ops[0]) {
		p.Kind = "single"
		e.joinRoundLocked(pid, j)
		return j, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	previous, finished := e.enqueueLocked(pid)
	go func() {
		defer close(finished)
		defer cancel()
		if previous != nil {
			<-previous
		}
		project, results, err := e.runBatch(ctx, j)
		e.mu.Lock()
		e.releasePlanLocked(p, finished)
		e.mu.Unlock()
		j.finish(project, results, err)
	}()
	return j, nil
}

// trimPlansLocked 单步和批量的记录只留最近的，免得长时间剪辑越积越多。还能撤销的计划不受影响：撤销记录另存。
func (e *Engine) trimPlansLocked(pid string) {
	const keep = 300
	var old []*EditPlan
	for _, p := range e.plans {
		if p.ProjectID == pid && p.Kind != "" && p.DoneAt != nil {
			old = append(old, p)
		}
	}
	if len(old) <= keep {
		return
	}
	slices.SortFunc(old, func(a, b *EditPlan) int { return a.CreatedAt.Compare(b.CreatedAt) })
	for _, p := range old[:len(old)-keep] {
		delete(e.plans, p.ID)
	}
}

// wait 等结果；调用方断开就停下来撤回，不能留下没人认领的修改。
func (e *Engine) waitMCP(ctx context.Context, j *mcpJob, limit <-chan time.Time) (done bool, err error) {
	select {
	case <-j.done:
		return true, j.err
	case <-limit:
		return false, nil
	case <-ctx.Done():
		e.mu.Lock()
		if j.plan.live() {
			j.plan.stopWhy = "连接断开，已撤回"
			j.plan.stopLocked()
		}
		e.mu.Unlock()
		<-j.done
		if j.err != nil {
			return true, ctx.Err()
		}
		return true, nil // 断开之前已经写完
	}
}

// doMCPBatch 提交并等到做完。
func (e *Engine) doMCPBatch(ctx context.Context, pid string, actor Actor, label string, ops []Op) (*Project, []*OpResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(ops) == 0 {
		return e.Do(pid, actor, label, ops)
	}
	j, err := e.startMCP(pid, actor, label, ops, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	if _, err := e.waitMCP(ctx, j, nil); err != nil {
		return nil, nil, err
	}
	return j.project, j.results, nil
}

type admittedKey struct{}

// answerMCP 工具的返回：做完了给结果；提前返回时给编号，剩下的在后台继续做。
func (e *Engine) answerMCP(ctx context.Context, pid string, actor Actor, label string, ops []Op, async bool, result func(*mcpJob) map[string]any) (any, error) {
	if len(ops) == 0 {
		return nil, errors.New("ops 为空")
	}
	j, err := e.startMCP(pid, actor, label, ops, nil, nil)
	if err != nil {
		return nil, err
	}
	return e.answerJob(ctx, j, async, result)
}

func (e *Engine) answerJob(ctx context.Context, j *mcpJob, async bool, result func(*mcpJob) map[string]any) (any, error) {
	admitted(ctx)
	limit := time.After(mcpAnswerIn)
	if async {
		now := make(chan time.Time, 1)
		now <- time.Now()
		limit = now
	}
	done, err := e.waitMCP(ctx, j, limit)
	if err != nil {
		return nil, err
	}
	if !done {
		return map[string]any{"ok": true, "status": "running", "planId": j.plan.ID,
			"hint": "正在界面上逐步执行，还没有写入。不用重发：用 get_edit_plan_status 查这个 planId，done 才算写入，每一步的结果在 steps[].result；也可以先提交下一批，会接着做"}, nil
	}
	out := result(j)
	e.mu.Lock()
	defer e.mu.Unlock()
	if j.plan.Notice != "" {
		out["notice"] = j.plan.Notice
	}
	return out, nil
}

// admitted 告诉 stdio 桥接：这个修改已经排进队里，可以接着送下一个。
func admitted(ctx context.Context) {
	if f, ok := ctx.Value(admittedKey{}).(func()); ok {
		f()
	}
}

// ---------- 批量：全部做完才一次写入 ----------

func (e *Engine) runBatch(ctx context.Context, j *mcpJob) (_ *Project, _ []*OpResult, err error) {
	plan, pid := j.plan, j.plan.ProjectID
	e.awaitUI(ctx, pid)
	e.mu.Lock()
	delete(e.planBusy, pid) // 批量不锁时间线：用户这时动手改，就撤回批量
	base := e.projects[pid]
	if base == nil {
		plan.Status, plan.Error = "failed", errGone.Error()
		e.mu.Unlock()
		return nil, nil, errGone
	}
	if !plan.stopped {
		plan.Status = "running"
		e.holdIfPausedLocked(plan)
	}
	before, rev := snapshot(base), base.Rev
	base = restore(before)
	e.mu.Unlock()
	e.publishPlan(plan.ID, pid)

	committed, landed := false, 0
	defer func() {
		e.mu.Lock()
		now := time.Now()
		plan.DoneAt, plan.paused = &now, false
		switch {
		case committed:
			plan.Status, plan.endHash = "done", timelineHash(e.projects[pid])
			e.notePlanLocked(plan)
		case plan.stopped:
			plan.Status, plan.Error = "stopped", firstNonEmpty(plan.stopWhy, planStopped)
			if plan.stopWhy == "" {
				plan.stream.untold = false // 下面这条错误就会告诉工具
				err = errUserStopped
			}
		default:
			plan.Status, plan.Error = "failed", err.Error()+"。没有写入，时间线没有变"
		}
		if !committed {
			for _, s := range plan.Steps {
				if s.Status != "failed" {
					s.Status, s.Result = "skipped", nil
				}
			}
			if plan.stopWhy != laterBatch {
				e.haltStreamLocked(plan.stream, plan, laterBatch)
			}
		}
		e.mu.Unlock()
		if !committed && landed > 0 {
			e.Hub.Publish(Event{Type: "mcp.cancel", ProjectID: pid, Data: plan.ID})
		}
		e.publishPlan(plan.ID, pid)
	}()

	ops := j.ops
	if j.ready == nil {
		e.hearFirst(ctx, pid, ops, 0) // 边剪边算，写到字幕那一步才等
		if ops, err = e.measureAll(ctx, pid, ops); err != nil {
			return nil, nil, err
		}
	}
	e.mu.Lock()
	for i, s := range plan.Steps {
		s.Op = ops[i]
	}
	e.mu.Unlock()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	work := restore(before)
	run := &crewRun{e: e, ctx: runCtx, plan: plan, steps: plan.Steps, project: pid, cursors: max(1, plan.Cursors), refs: map[string]*OpResult{}, ids: map[string]string{}, perform: applyStep}
	run.current = func() *Project { return work }
	shown := map[int]bool{}
	run.save = func(i, cursor int, prev, next *Project, op Op, r *OpResult) error {
		live := e.projects[pid]
		if live == nil {
			return errGone
		}
		if live.Rev != rev {
			return &RevisionConflict{Rev: live.Rev}
		}
		work = next
		if !shown[i] {
			shown[i] = true
			landed++
		}
		if e.Hub.Count() > 0 {
			actor := j.actor
			actor.Cursor = cursor
			e.Hub.Publish(Event{Type: "mcp.step", ProjectID: pid, Actor: &actor, Label: fmt.Sprintf("%s · %d/%d", run.steps[i].Label, landed, len(ops)),
				Data: map[string]any{"batch": plan.ID, "patch": trackDelta(base, work), "index": landed, "total": len(ops)}, Results: []*OpResult{r}})
		}
		return nil
	}
	if j.ready != nil {
		run.layout = readyLayout(base, j)
		run.perform = func(i int, w *Project, _ Op) (*OpResult, error) {
			showClips(w, j.ready, j.placed[i].ClipIDs)
			return j.placed[i], nil
		}
	} else {
		layout, at, bad := layoutPlan(restore(before), plan.Steps, nil)
		if bad != nil {
			// 有一步做不了，整组都不写入。前面几步直接亮出来，看得到停在哪里，再撤回
			cause := stepCause(bad, plan.Steps, at)
			e.setStep(plan.ID, at, func(s *PlanStep) { s.Status, s.Error = "failed", cause.Error() })
			e.mu.Lock()
			for i := 0; i < at && err == nil; i++ {
				var r *OpResult
				next := cloneProject(work)
				if r, err = Apply(next, ops[i]); err == nil {
					err = run.save(i, 0, work, next, ops[i], r)
				}
			}
			e.mu.Unlock()
			if at > 0 && run.visible() {
				run.wait(failHold)
			}
			return nil, nil, fmt.Errorf("第 %d 步「%s」没有完成：%w", at+1, plan.Steps[at].Label, cause)
		}
		run.layout = layout
	}
	if _, _, cause := run.run(cancel); cause != nil {
		return nil, nil, cause
	}
	if !e.planGate(ctx, plan.ID) {
		return nil, nil, firstErr(ctx.Err(), context.Canceled)
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if plan.stopped || ctx.Err() != nil {
		return nil, nil, context.Canceled
	}
	current := e.projects[pid]
	if current == nil {
		return nil, nil, errGone
	}
	if current.Rev != rev {
		return nil, nil, &RevisionConflict{Rev: current.Rev}
	}
	results := make([]*OpResult, len(plan.Steps))
	for i, s := range plan.Steps {
		if results[i] = s.Result; s.Result == nil {
			return nil, nil, fmt.Errorf("第 %d 步「%s」没有完成", i+1, s.Label)
		}
	}
	if j.ready != nil {
		work = j.ready
	}
	label := j.label
	if label == "" {
		label = plan.Title
	}
	// 声音设计的结果已经是最终的样子，不再跟着画面补切原声
	saved, results, err := e.commitOperations(current, work, before, j.actor, label, ops, results, j.ready == nil)
	if err != nil {
		return nil, nil, err
	}
	h := e.histFor(pid)
	if j.ready != nil {
		h.pushUndo(before, label, plan.ID)
	}
	h.ids[len(h.ids)-1] = plan.ID
	committed = true
	return saved, results, nil
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// readyLayout 结果已经算好：每一段互不相干，可以同时放。
func readyLayout(before *Project, j *mcpJob) *stepLayout {
	n := len(j.ops)
	out := &stepLayout{deps: make([][]int, n), soft: make([][]int, n), cues: make([][]cueSpot, n), crew: make([]CrewStep, n), preds: make([]*OpResult, n)}
	for i, op := range j.ops {
		out.crew[i] = crewAction(j.ready, op)
		out.crew[i].Target = crewTarget(j.ready, j.placed[i])
	}
	return out
}

// ---------- 单个操作：做一步写一步，各有自己的撤销 ----------

// singleRound 把同时发来的单步凑成一轮，互不影响的由几个光标一起做；有先后关系的仍按到达的先后。
type singleRound struct {
	client   string
	jobs     []*mcpJob
	finished chan struct{}
}

func (e *Engine) joinRoundLocked(pid string, j *mcpJob) {
	if r := e.rounds[pid]; r != nil && r.client == j.actor.Name && e.planRun[pid] == r.finished {
		r.jobs = append(r.jobs, j)
		return
	}
	if e.rounds == nil {
		e.rounds = map[string]*singleRound{}
	}
	previous, finished := e.enqueueLocked(pid)
	r := &singleRound{client: j.actor.Name, jobs: []*mcpJob{j}, finished: finished}
	e.rounds[pid] = r
	go func() {
		defer close(finished)
		if previous != nil {
			<-previous
		}
		e.awaitUI(context.Background(), pid)
		if e.Hub.Count() > 0 {
			time.Sleep(gatherFor)
		}
		e.runRound(pid, r)
		e.mu.Lock()
		e.releasePlanLocked(j.plan, finished)
		e.mu.Unlock()
	}()
}

func (e *Engine) runRound(pid string, round *singleRound) {
	e.mu.Lock()
	if e.rounds[pid] == round {
		delete(e.rounds, pid)
	}
	delete(e.planBusy, pid)
	jobs := round.jobs // 从这里起不再有人加入
	e.mu.Unlock()

	settle := func(j *mcpJob, project *Project, r *OpResult, err error) {
		e.mu.Lock()
		p := j.plan
		if p.DoneAt != nil {
			e.mu.Unlock()
			return
		}
		now := time.Now()
		p.DoneAt, p.paused = &now, false
		switch {
		case err == nil:
			p.Status, p.endHash = "done", timelineHash(e.projects[pid])
			e.notePlanLocked(p)
		case p.stopped:
			p.Status, p.Error, p.Steps[0].Status = "stopped", firstNonEmpty(p.stopWhy, "已停止，这一步没有做"), "skipped"
			if p.stopWhy == "" {
				p.stream.untold = false
				err = errUserStopped
			}
		default:
			p.Status, p.Error, p.Steps[0].Status, p.Steps[0].Error = "failed", err.Error(), "failed", err.Error()
		}
		e.mu.Unlock()
		e.publishPlan(p.ID, pid)
		if err != nil {
			j.finish(nil, nil, err)
			return
		}
		j.finish(project, []*OpResult{r}, nil)
	}

	// 先按到达的先后在副本上过一遍：做不了的马上报错，不影响别的
	e.mu.Lock()
	base := e.projects[pid]
	if base == nil {
		e.mu.Unlock()
		for _, j := range jobs {
			settle(j, nil, nil, errGone)
		}
		return
	}
	work := cloneProject(base)
	e.mu.Unlock()
	start := cloneProject(work)
	var todo []*mcpJob
	var steps []*PlanStep
	var plans []*EditPlan
	for _, j := range jobs {
		e.hearFirst(context.Background(), pid, j.ops, 0)
		ops, err := e.measureAll(context.Background(), pid, j.ops)
		if err == nil {
			next := cloneProject(work)
			if _, err = Apply(next, ops[0]); err == nil {
				work = next
			}
		}
		if err != nil {
			settle(j, nil, nil, err)
			continue
		}
		j.plan.Steps[0].Op = ops[0]
		todo, steps, plans = append(todo, j), append(steps, j.plan.Steps[0]), append(plans, j.plan)
	}
	if len(todo) == 0 {
		return
	}
	layout, _, err := layoutPlan(start, steps, nil)
	if err != nil { // 上面刚过了一遍，走不到这里
		for _, j := range todo {
			settle(j, nil, nil, err)
		}
		return
	}
	lead := &EditPlan{ID: newID("round"), ProjectID: pid, hurry: newHurry()}
	e.mu.Lock()
	for _, p := range plans {
		if p.hurry.on() {
			lead.hurry.now()
		}
		p.hurry = lead.hurry // 「立即完成」对整轮有效
		if !p.stopped {
			p.Status = "running"
			e.holdIfPausedLocked(p)
		}
	}
	cursors := max(1, plans[0].Cursors)
	e.mu.Unlock()
	for _, p := range plans {
		e.publishPlan(p.ID, pid)
	}
	saved := make([]*Project, len(todo))
	run := &crewRun{e: e, ctx: context.Background(), plan: lead, each: plans, steps: steps, project: pid, cursors: cursors,
		layout: layout, refs: map[string]*OpResult{}, ids: map[string]string{}, perform: applyStep}
	run.current = func() *Project { return e.projects[pid] }
	run.save = func(i, cursor int, prev, next *Project, op Op, r *OpResult) error {
		actor := todo[i].actor
		actor.Cursor = cursor
		results := []*OpResult{r}
		p, _, err := e.commitOperations(prev, next, snapshot(prev), actor, todo[i].label, []Op{op}, results, true)
		if err != nil {
			return err
		}
		h := e.histFor(pid)
		h.ids[len(h.ids)-1] = plans[i].ID
		saved[i] = p
		e.publishPatchLocked(prev, results, &actor, todo[i].label)
		return nil
	}
	run.settled = func(i int, r *OpResult, err error) { settle(todo[i], saved[i], r, err) }
	run.run(func() {})
	for _, j := range todo {
		settle(j, nil, nil, context.Canceled) // 被停止、没有轮到的；已经有结果的不受影响
	}
}

// pinArguments 工具没写 projectId 时，补上它自己刚新建或打开的那份草稿。
func (e *Engine) pinArguments(t *mcpTool, client string, args json.RawMessage) json.RawMessage {
	props, _ := t.InputSchema["properties"].(map[string]any)
	if _, ok := props["projectId"]; !ok || t.Name == "open_project" {
		return args
	}
	var a map[string]json.RawMessage
	if json.Unmarshal(args, &a) != nil || a == nil {
		return args
	}
	if id := strings.Trim(string(a["projectId"]), `"`); id != "" && id != "null" {
		return args
	}
	if t.Name == "submit_edit_plan" && len(a["continueFrom"]) > 2 {
		return args // 跟着上一批走
	}
	pid := e.pinnedProject(client)
	if pid == "" {
		return args
	}
	a["projectId"], _ = json.Marshal(pid)
	out, _ := json.Marshal(a)
	return out
}

// toldStopped 工具已经从进度里看到停止了。
func (e *Engine) toldStopped(id string) {
	e.mu.Lock()
	if p := e.plans[id]; p != nil && p.Status == "stopped" && p.stream != nil {
		p.stream.untold = false
	}
	e.mu.Unlock()
}

// ---------- stdio 桥接 ----------

// bridgeHeader 由 cut-engine mcp-stdio 带上：修改排进队里就先返回响应头。
const bridgeHeader = "X-Huahua-Bridge"

// BridgeHeader 供桥接程序使用。
const BridgeHeader = bridgeHeader

// MCPConcurrent 这些工具不用等前面的修改返回就可以发出去：引擎会按到达的先后排队。
func MCPConcurrent(tool string) bool {
	return tool == "batch_edit" || tool == "submit_edit_plan" || tool == "get_edit_plan_status" || slices.Contains(OpTypes, tool)
}
