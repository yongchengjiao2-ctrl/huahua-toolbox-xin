package cut

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const planStopped = "已停止，时间线已恢复"

// planBusyError：执行期间不接受别的修改，否则停止时恢复会把它们一起冲掉。
type planBusyError struct{ title string }

func (b *planBusyError) Error() string {
	return fmt.Sprintf("AI 正在执行「%s」，先停止它或等它完成，再修改时间线", b.title)
}

func (e *Engine) planBusyLocked(projectID string) error {
	id := e.planBusy[projectID]
	if id == "" {
		return nil
	}
	title := "剪辑计划"
	if p := e.plans[id]; p != nil && p.Title != "" {
		title = p.Title
	}
	return &planBusyError{title}
}

// importBusyLocked：有计划在执行、暂停或排队，这时不登记素材。
// 例外：工具自己正在剪的（边剪边导入），以及别人一步就写完的单个操作，稍等一下就好，见 awaitTurnLocked。
func (e *Engine) importBusyLocked(projectID string, actor Actor) error {
	if e.briefRunLocked(projectID, actor) {
		return nil
	}
	if err := e.planBusyLocked(projectID); err != nil {
		return err
	}
	if e.planRun[projectID] != nil {
		return &planBusyError{"剪辑计划"}
	}
	return nil
}

// awaitPlanLocked 等草稿上的计划全部结束（持有 e.mu 进入和返回，等待时放开）。
// 只给后台结果用：花了积分的生成内容不能因为正好撞上执行就丢掉。
func (e *Engine) awaitPlanLocked(projectID string) {
	for {
		running := e.planRun[projectID]
		if running == nil {
			return
		}
		e.mu.Unlock()
		<-running
		e.mu.Lock()
	}
}

// guardEditLocked：人和外部工具的修改直接拒绝，后台结果排在计划后面。
func (e *Engine) guardEditLocked(projectID string, actor Actor) error {
	if actor.Kind == "agent" || actor.Kind == "ai" {
		e.awaitPlanLocked(projectID)
		return nil
	}
	if actor.Kind == "mcp" && e.ownRunLocked(projectID, actor.Name) {
		e.awaitPlanLocked(projectID) // 自己排的步骤还没做完：接在后面
		return nil
	}
	return e.planBusyLocked(projectID)
}

// crewRun 是一组步骤的执行现场。steps 的定义在执行期间不变；状态字段由 e.mu 保护。
// 剪辑计划、批量操作、单个操作、声音设计都走这里，差别只在每一步写到哪里（save）。
type crewRun struct {
	e       *Engine
	ctx     context.Context
	plan    *EditPlan
	each    []*EditPlan // 单个操作：每一步各是一份计划，互不影响
	steps   []*PlanStep
	project string
	cursors int
	layout  *stepLayout
	refs    map[string]*OpResult // e.mu
	ids     map[string]string    // e.mu：预演编号 → 真实编号

	current func() *Project                                                    // e.mu：这一刻的时间线
	perform func(i int, work *Project, op Op) (*OpResult, error)               // 在副本上做一步
	save    func(i, cursor int, prev, work *Project, op Op, r *OpResult) error // e.mu：写入并通知界面
	settled func(i int, r *OpResult, err error)                                // 单个操作：写入后马上告诉调用方

	marks []stepMark
	clock sync.Mutex
	next  time.Time // 下一个光标最早什么时候出发

	landing sync.Mutex // 一次只有一步在落下，先于 e.mu
	fell    time.Time  // landing：最近一次写完是什么时候
}

// stepMark 记录一步什么时候出发、什么时候写完，后面同一条轨道上的步骤据此错开。
type stepMark struct {
	left, landed     chan struct{}
	leftAt, landedAt time.Time
}

// crewTrail：连着往同一处放东西时，最多几个光标同时在路上；相邻两次写入隔单步时长的三分之一。
const crewTrail = 3

type stepOutcome struct {
	index   int
	cursors []int
	err     error
	applied bool
}

func (r *crewRun) planAt(i int) *EditPlan {
	if r.each != nil {
		return r.each[i]
	}
	return r.plan
}

func (r *crewRun) at(i int) (string, int) {
	if r.each != nil {
		return r.each[i].ID, 0
	}
	return r.plan.ID, i
}

func (r *crewRun) visible() bool { return !r.plan.hurry.on() && r.e.Hub.Watched() }

func (r *crewRun) wait(d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-r.plan.hurry.ch:
	case <-r.ctx.Done():
	}
}

// realTarget 把预演落点换成真实编号；还没建出来的轨道留空，只给类型。
func (r *crewRun) realTargetLocked(t *CrewTarget) *CrewTarget {
	if t == nil {
		return nil
	}
	out := *t
	if id := r.ids[out.TrackID]; id != "" {
		out.TrackID = id
	}
	if id := r.ids[out.ClipID]; id != "" {
		out.ClipID = id
	}
	p := r.current()
	if p == nil || p.FindTrack(out.TrackID) == nil {
		out.TrackID = ""
	}
	if p != nil {
		if _, c := p.locate(out.ClipID); c == nil {
			out.ClipID = "" // 还没放上去
		}
	}
	return &out
}

func (r *crewRun) publish(i, cursor int, status, phase string, target *CrewTarget, total time.Duration, op *Op) {
	c := r.layout.crew[i]
	id, index := r.at(i)
	data := map[string]any{
		"planId": id, "index": index, "status": status, "cursor": cursor, "color": CursorColor(cursor), "label": r.steps[i].Label,
		"role": c.Role, "roleName": c.RoleName, "verb": c.Verb, "phase": phase, "durationMs": total.Milliseconds(),
	}
	if c.From != "" {
		data["from"] = c.From
	}
	if target != nil {
		data["target"] = target
	}
	if op != nil {
		data["op"] = *op
	}
	r.e.Hub.Publish(Event{Type: "plan.step", ProjectID: r.project, Data: data})
}

// depart 错开出发：几个光标不会同一刻出发、同一刻落下。暂停后继续时也一样。
func (r *crewRun) depart(i int, total time.Duration) {
	if total > 0 {
		at := time.Now()
		for _, j := range r.layout.soft[i] {
			select {
			case <-r.marks[j].left:
			case <-r.ctx.Done():
				return
			}
			if t := r.marks[j].leftAt.Add(total / crewTrail); t.After(at) {
				at = t
			}
		}
		r.clock.Lock()
		if r.next.After(at) {
			at = r.next
		}
		r.next = at.Add(total / time.Duration(r.cursors))
		r.clock.Unlock()
		r.wait(time.Until(at))
	}
	r.marks[i].leftAt = time.Now()
	close(r.marks[i].left)
}

// follow 等排在前面的步骤写完，再隔一小会儿，画面上才是逐个出现。
func (r *crewRun) follow(i int, total time.Duration) {
	for _, j := range r.layout.soft[i] {
		select {
		case <-r.marks[j].landed:
			r.wait(total/crewTrail - time.Since(r.marks[j].landedAt))
		case <-r.ctx.Done():
			return
		}
	}
}

// crewApart：任何两次写入至少隔这么久。各步时长不同，错开出发以后仍可能撞在一起落下，画面上就是两段同时冒出来。
const crewApart = 60 * time.Millisecond

// turn 等到可以写入、又离上一次写完够久，返回时握着轮次，写完必须调用 wrote。已停止返回 false，不握轮次。
// 间隔从实际写完算起：只排时刻的话，前一次写晚了，后一次照原定时刻写，还是会挤在一起。
func (r *crewRun) turn(i int, total time.Duration) bool {
	for {
		if !r.gate(i) {
			return false
		}
		r.landing.Lock()
		if total > 0 && r.visible() {
			r.wait(time.Until(r.fell.Add(min(crewApart, total/6))))
		}
		id, _ := r.at(i)
		r.e.mu.Lock()
		p := r.e.plans[id]
		paused := p != nil && p.paused
		r.e.mu.Unlock()
		if !paused {
			return true
		}
		r.landing.Unlock() // 等的时候按了暂停：先让别的步骤走，继续以后重新排
	}
}

func (r *crewRun) wrote() {
	r.fell = time.Now()
	r.landing.Unlock()
}

// gate 没有被停止才返回 true；暂停时在这里等。
func (r *crewRun) gate(i int) bool {
	id, _ := r.at(i)
	return r.e.planGate(r.ctx, id)
}

func (r *crewRun) stoppedLocked(i int) bool { return r.planAt(i).stopped || r.ctx.Err() != nil }

// step 完成一步：移动 → 写入 → 停留。写入前一刻再确认没有暂停或停止。
func (r *crewRun) step(i int, cursors []int) (out stepOutcome) {
	e, cursor := r.e, cursors[0]
	out = stepOutcome{index: i, cursors: cursors}
	mark := &r.marks[i]
	landed := sync.OnceFunc(func() { mark.landedAt = time.Now(); close(mark.landed) })
	defer func() { // 没做成也要放行后面的，它们自己会发现已经停止
		if mark.leftAt.IsZero() {
			close(mark.left)
		}
		landed()
	}()
	if !r.gate(i) {
		return
	}
	e.mu.Lock()
	op := resolveRefs(r.steps[i].Op, r.refs)
	pace := r.planAt(i).Pace
	e.mu.Unlock()
	var total time.Duration
	if r.visible() {
		total = crewDuration(r.layout.crew[i], op, pace)
	}
	r.depart(i, total)

	spots := r.layout.cues[i]
	if total == 0 {
		spots = nil
	}
	e.mu.Lock()
	target := r.realTargetLocked(r.layout.crew[i].Target)
	if len(spots) > 0 {
		target = r.realTargetLocked(spots[0].target)
	}
	st := r.steps[i]
	st.Status, st.Cursor = "running", cursor
	e.mu.Unlock()

	travel := time.Duration(float64(total) * crewLand)
	started := time.Now()
	r.publish(i, cursor, "running", crewTravelling, target, total, &op)
	op, err := e.measureLoudness(r.ctx, r.project, op) // 要跑 ffmpeg，放在移动过程中、锁外面
	if len(spots) > 0 && err == nil {
		out.applied, out.err = r.writeCues(i, cursors, op, spots, total, started)
		return
	}
	r.wait(travel - time.Since(started))
	r.follow(i, total)
	if !r.turn(i, total) {
		return
	}

	e.mu.Lock()
	// 停止标记也在这把锁里设置：停止之后不会再有任何写入。
	if r.stoppedLocked(i) {
		e.mu.Unlock()
		r.wrote()
		return
	}
	var res *OpResult
	if err == nil {
		res, _, err = r.writeLocked(i, cursor, op, nil)
	}
	if err != nil {
		e.mu.Unlock()
		r.wrote()
		r.fail(i, cursor, target, total, err)
		out.err = err
		return
	}
	target = r.doneLocked(i, res)
	e.mu.Unlock()
	r.wrote()
	out.applied = true
	r.publish(i, cursor, "done", crewLanded, target, total, nil)
	if r.settled != nil {
		r.settled(i, res, nil)
	}
	landed() // 写完就放行同一处的下一个，自己再停留一会儿
	r.wait(total - travel)
	return
}

// writeLocked 在副本上做一步再写入。hide 里的片段先不放上去，返回完整结果供后面逐条补上。
func (r *crewRun) writeLocked(i, cursor int, op Op, hide func(*OpResult) []string) (*OpResult, *Project, error) {
	prev := r.current()
	if prev == nil {
		return nil, nil, errors.New("草稿已删除")
	}
	full := cloneProject(prev)
	res, err := r.perform(i, full, op)
	if err != nil {
		return nil, nil, err
	}
	work := full
	if hide != nil {
		work = cloneProject(full)
		removeClips(work, hide(res))
	}
	return res, full, r.save(i, cursor, prev, work, op, res)
}

func (r *crewRun) doneLocked(i int, res *OpResult) *CrewTarget {
	st := r.steps[i]
	if st.Ref != "" {
		r.refs[st.Ref] = res
	}
	r.learnLocked(r.layout.preds[i], res)
	st.Status, st.Result = "done", res
	return crewTarget(r.current(), res)
}

func (r *crewRun) fail(i, cursor int, target *CrewTarget, total time.Duration, err error) {
	r.e.mu.Lock()
	r.steps[i].Status, r.steps[i].Error = "failed", err.Error()
	r.e.mu.Unlock()
	r.publish(i, cursor, "failed", crewLanded, target, total, nil)
	if r.settled != nil {
		r.settled(i, nil, err)
	}
}

// writeCues 一步里有很多段（字幕、分离的原声）：几个光标接力，一段一段放上去。整步的结果和一次写入相同。
func (r *crewRun) writeCues(i int, cursors []int, op Op, spots []cueSpot, total time.Duration, base time.Time) (bool, error) {
	e := r.e
	gap, travel := total/crewTrail, time.Duration(float64(total)*crewLand)
	var res *OpResult
	var full *Project
	ids := func(from, to int) []string {
		var out []string
		for _, s := range spots[from:to] {
			for _, k := range s.clips {
				if k < len(res.ClipIDs) {
					out = append(out, res.ClipIDs[k])
				}
			}
		}
		return out
	}
	sent := 1 // 第一个光标已经出发
	for landed := 0; landed < len(spots); {
		landAt := base.Add(time.Duration(landed)*gap + travel)
		if at := base.Add(time.Duration(sent) * gap); sent < len(spots) && at.Before(landAt) && r.visible() {
			r.wait(time.Until(at))
			e.mu.Lock()
			t := r.realTargetLocked(spots[sent].target)
			e.mu.Unlock()
			r.publish(i, cursors[sent%len(cursors)], "running", crewTravelling, t, total, nil)
			sent++
			continue
		}
		r.wait(time.Until(landAt))
		if landed == 0 {
			r.follow(i, total)
		}
		if !r.turn(i, total) {
			return false, nil
		}
		if late := time.Since(landAt); late > 0 { // 暂停过，或前面的写得慢：后面的顺延，不会一起冒出来
			base = base.Add(late)
		}
		upto := landed + 1
		if !r.visible() {
			upto = len(spots) // 不演示了，剩下的一次写完
		}
		cursor := cursors[landed%len(cursors)]
		e.mu.Lock()
		if r.stoppedLocked(i) {
			e.mu.Unlock()
			r.wrote()
			return false, nil
		}
		var err error
		if landed == 0 {
			res, full, err = r.writeLocked(i, cursor, op, func(got *OpResult) []string { res = got; return ids(upto, len(spots)) })
		} else {
			prev := r.current()
			work := cloneProject(prev)
			showClips(work, full, ids(landed, upto))
			err = r.save(i, cursor, prev, work, op, res)
		}
		if err != nil {
			e.mu.Unlock()
			r.wrote()
			r.fail(i, cursor, nil, total, err)
			return false, err
		}
		landed = upto
		target, status := crewTarget(r.current(), &OpResult{ClipIDs: ids(landed-1, landed)[:1]}), "running"
		if landed == len(spots) {
			r.doneLocked(i, res)
			status = "done"
		}
		e.mu.Unlock()
		r.wrote()
		r.publish(i, cursor, status, crewLanded, target, total, nil)
	}
	if r.settled != nil {
		r.settled(i, res, nil)
	}
	return true, nil
}

func removeClips(p *Project, ids []string) {
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	for _, t := range p.Tracks {
		keep := t.Clips[:0]
		for _, c := range t.Clips {
			if !gone[c.ID] {
				keep = append(keep, c)
			}
		}
		t.Clips = keep
	}
}

// showClips 把 full 里的这些片段放进 p 的同一位置；p 里还没有那条轨道就一起建出来。
func showClips(p, full *Project, ids []string) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	known := map[string]bool{}
	var tracks []*Track
	for _, t := range full.Tracks {
		known[t.ID] = true
		have := p.FindTrack(t.ID)
		had := map[string]*Clip{}
		if have != nil {
			for _, c := range have.Clips {
				had[c.ID] = c
			}
		}
		hit := false
		clips := []*Clip{}
		for _, c := range t.Clips {
			if old := had[c.ID]; old != nil {
				clips = append(clips, old)
			} else if want[c.ID] {
				clips, hit = append(clips, c), true
			}
		}
		if !hit {
			if have != nil {
				tracks = append(tracks, have)
			}
			continue
		}
		if have == nil {
			copied := *t
			have = &copied
		}
		have.Clips = clips
		tracks = append(tracks, have)
	}
	for i, t := range p.Tracks { // 别的步骤刚建出来的轨道
		if !known[t.ID] {
			at := min(i, len(tracks))
			tracks = append(tracks[:at], append([]*Track{t}, tracks[at:]...)...)
		}
	}
	p.Tracks = tracks
	*p = *cloneProject(p) // 不与 full 共用片段
}

func (r *crewRun) learnLocked(pred, real *OpResult) {
	if pred == nil || real == nil {
		return
	}
	if pred.TrackID != "" {
		r.ids[pred.TrackID] = real.TrackID
	}
	for i, id := range pred.ClipIDs {
		if i < len(real.ClipIDs) {
			r.ids[id] = real.ClipIDs[i]
		}
	}
}

// run 派活：前置步骤都完成的先做，光标不够就排队。返回每一步是否写入，以及第一个出错的步骤。
func (r *crewRun) run(cancel context.CancelFunc) (applied []bool, failed int, cause error) {
	n := len(r.steps)
	applied, failed = make([]bool, n), -1
	left := make([]int, n) // 还差几个前置步骤
	next := make([][]int, n)
	r.marks = make([]stepMark, n)
	for i, deps := range r.layout.deps {
		r.marks[i] = stepMark{left: make(chan struct{}), landed: make(chan struct{})}
		left[i] = len(deps)
		for _, d := range deps {
			next[d] = append(next[d], i)
		}
	}
	started, over := make([]bool, n), make([]bool, n)
	busy := make([]bool, r.cursors)
	results := make(chan stepOutcome, r.cursors)
	free, turn, first := r.cursors, 0, 0
	// trail：同一处还有几个没做完，含自己
	var trail func(i int) int
	trail = func(i int) int {
		most := 0
		for _, j := range r.layout.soft[i] {
			if !over[j] {
				most = max(most, trail(j))
			}
		}
		return most + 1
	}
	ready := func(i int, shown bool) bool {
		if started[i] || left[i] > 0 {
			return false
		}
		for _, j := range r.layout.soft[i] {
			if !started[j] || !shown && !over[j] {
				return false
			}
		}
		return trail(i) <= crewTrail
	}
	for {
		for free > 0 && r.ctx.Err() == nil {
			for first < n && started[first] {
				first++
			}
			shown := r.visible()
			i, hands := first, 1
			for ; i < n; i++ {
				if !ready(i, shown) {
					continue
				}
				if hands = 1; shown && len(r.layout.cues[i]) > 1 {
					hands = min(crewTrail, r.cursors, len(r.layout.cues[i]))
				}
				if hands <= free {
					break
				}
			}
			if i >= n {
				break
			}
			var mine []int
			for len(mine) < hands {
				cursor := turn % r.cursors // 轮流用，前一个还没空出来就用下一个
				for busy[cursor] {
					cursor = (cursor + 1) % r.cursors
				}
				turn = cursor + 1
				busy[cursor] = true
				mine = append(mine, cursor)
			}
			started[i] = true
			free -= hands
			go func() { results <- r.step(i, mine) }()
		}
		if free == r.cursors {
			return
		}
		out := <-results
		free += len(out.cursors)
		for _, c := range out.cursors {
			busy[c] = false
		}
		over[out.index] = true
		if out.err != nil && failed < 0 && r.each == nil {
			failed, cause = out.index, out.err
			cancel() // 整组要恢复，其他光标不必再做完
		}
		applied[out.index] = out.applied
		if out.applied || r.each != nil { // 单个操作互不牵连，前一个没成后一个照样试
			for _, i := range next[out.index] {
				left[i]--
			}
		}
	}
}

func (e *Engine) runPlan(parent context.Context, plan *EditPlan, before []byte, finished chan struct{}) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	e.mu.Lock()
	refs := map[string]*OpResult{}
	if plan.stream != nil {
		for k, v := range plan.stream.refs {
			refs[k] = v
		}
	}
	run := &crewRun{e: e, ctx: ctx, plan: plan, steps: plan.Steps, project: plan.ProjectID, cursors: max(1, plan.Cursors),
		refs: refs, ids: map[string]string{}, perform: applyStep}
	e.mu.Unlock()
	run.current = func() *Project { return e.projects[plan.ProjectID] }
	run.save = func(i, cursor int, prev, work *Project, op Op, r *OpResult) error {
		label := run.steps[i].Label
		actor := Actor{Kind: "agent", Name: label, Cursor: cursor, Color: CursorColor(cursor)}
		results := []*OpResult{r}
		if _, _, err := e.commitOperations(prev, work, nil, actor, label, []Op{op}, results, false); err != nil {
			return err
		}
		e.publishPatchLocked(prev, results, nil, "")
		return nil
	}

	applied := make([]bool, len(run.steps))
	layout, failed, cause := layoutPlan(restore(before), run.steps, refs)
	if cause == nil {
		run.layout = layout
		applied, failed, cause = run.run(cancel)
	} else {
		cause = stepCause(cause, run.steps, failed)
		e.setStep(plan.ID, failed, func(s *PlanStep) { s.Status, s.Error = "failed", cause.Error() })
	}
	e.finishPlan(plan, before, applied, failed, cause, finished)
}

func applyStep(_ int, work *Project, op Op) (*OpResult, error) { return Apply(work, op) }

// stepCause 去掉「第 N 步（…）操作名 失败：」的前缀，计划里另有步骤序号，操作名用户看不懂。
func stepCause(err error, steps []*PlanStep, at int) error {
	why := strings.TrimPrefix(err.Error(), fmt.Sprintf("第 %d 步（%s）", at+1, steps[at].Label))
	return errors.New(strings.TrimPrefix(why, steps[at].Op.Type+" 失败："))
}

// publishPatchLocked 只改了轨道时把改动直接发给界面，不用等它整份重读。
func (e *Engine) publishPatchLocked(prev *Project, results []*OpResult, actor *Actor, label string) {
	if e.Hub.Count() == 0 {
		return
	}
	now := e.projects[prev.ID]
	if patch := trackPatch(prev, now); patch != nil {
		e.Hub.Publish(Event{Type: "plan.patch", ProjectID: now.ID, Rev: now.Rev, Data: patch, Actor: actor, Label: label, Results: results})
	}
}

// finishPlan 收尾：全部成功才落盘并记一个撤销步骤；停止、出错、存不进去都恢复到执行前。
func (e *Engine) finishPlan(plan *EditPlan, before []byte, applied []bool, failed int, cause error, finished chan struct{}) {
	e.mu.Lock()
	pid := plan.ProjectID
	var exports []ExportOptions
	var dialogSnapshot *Project
	undo := func(status, why string) {
		e.restorePlanLocked(plan, before)
		plan.Status, plan.Error = status, why
		for _, s := range plan.Steps {
			if s.Status != "failed" {
				s.Status, s.Error, s.Result = "skipped", planStopped, nil
				if status == "failed" {
					s.Error = "未应用，时间线已恢复"
				}
			}
		}
	}
	switch {
	case plan.stopped:
		undo("stopped", firstNonEmpty(plan.stopWhy, planStopped))
	case cause != nil:
		undo("failed", fmt.Sprintf("第 %d 步「%s」没有完成：%v。时间线已恢复", failed+1, plan.Steps[failed].Label, cause))
	default:
		e.syncPlanVoiceLocked(pid, before, plan.Steps, applied)
		delete(e.planHold, pid)
		if plan.TaskID != "" { // 完成标记和改动在同一次写盘里，崩溃后也分得清
			if e.projects[pid].AppliedTasks == nil {
				e.projects[pid].AppliedTasks = map[string]string{}
			}
			e.projects[pid].AppliedTasks[plan.TaskID] = plan.digest
		}
		if err := e.saveLocked(e.projects[pid]); err != nil {
			undo("failed", "草稿保存失败，时间线已恢复，请检查磁盘空间")
			break
		}
		e.histFor(pid).pushUndo(before, "计划："+plan.Title, plan.ID)
		plan.Status = "done"
		note := plan.Notice
		e.notePlanLocked(plan)
		if note != "" {
			plan.Notice = note + plan.Notice
		}
		if plan.deferred != nil {
			plan.deferredRev = e.projects[pid].Rev
			plan.ExportLater = dialogResolution(plan.deferred.Resolution)
		}
		if plan.DialogExport {
			// Pin the committed revision before allowing another queued edit.
			dialogSnapshot = cloneProject(e.projects[pid])
		} else {
			exports = planExports(plan)
		}
		if plan.stream != nil {
			plan.endHash = timelineHash(e.projects[pid])
			plan.stream.learn(plan.Steps)
		}
	}
	if plan.Status != "done" && plan.stream != nil && plan.stopWhy != laterBatch && !plan.stream.halted {
		e.haltStreamLocked(plan.stream, plan, laterBatch)
	}
	now := time.Now()
	plan.DoneAt, plan.paused = &now, false
	e.releasePlanLocked(plan, finished)
	e.mu.Unlock()
	if dialogSnapshot != nil {
		e.enqueueDialogExport(plan, dialogSnapshot)
		return
	}
	e.publishPlan(plan.ID, pid)
	for _, o := range exports {
		if _, err := e.Export.Enqueue(pid, plan.Source, o); err != nil {
			e.agentNotice(plan.TaskID, "剪辑已完成，但导出没有开始："+err.Error())
		}
	}
}

// restorePlanLocked 把草稿恢复到执行前。版本号继续往上走，界面才知道要刷新；内容与执行前一致。
func (e *Engine) restorePlanLocked(plan *EditPlan, before []byte) {
	pid := plan.ProjectID
	delete(e.planHold, pid)
	current := e.projects[pid]
	if current == nil {
		return
	}
	back := restore(before)
	if back.Cover == "" {
		back.Cover = current.Cover // 封面是后台补的，不属于这次执行
	}
	if current.Rev == back.Rev {
		return // 一步都没写入
	}
	old := back.Rev
	back.Rev = current.Rev + 1
	e.projects[pid] = back
	_ = e.saveLocked(back) // 磁盘上本来就是执行前的内容，这里只更新版本号，失败也不影响草稿
	// 时间线没有变，等待确认的其他计划仍然有效
	for _, other := range e.plans {
		if other.ProjectID == pid && other.Status == "pending" && other.expectedRev != nil && *other.expectedRev == old {
			rev := back.Rev
			other.expectedRev = &rev
		}
	}
	if patch := trackPatch(current, back); patch != nil && e.Hub.Count() > 0 {
		e.Hub.Publish(Event{Type: "plan.patch", ProjectID: pid, Rev: back.Rev, Data: patch})
	}
	e.Hub.Publish(Event{Type: "project.changed", ProjectID: pid, Rev: back.Rev, Actor: &Actor{Kind: "agent", Name: plan.Source}, Label: "时间线已恢复到执行前"})
}
