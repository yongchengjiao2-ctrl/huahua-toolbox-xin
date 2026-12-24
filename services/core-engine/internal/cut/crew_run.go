package cut

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
func (e *Engine) importBusyLocked(projectID string) error {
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
	return e.planBusyLocked(projectID)
}

// crewRun 是一份计划的执行现场。steps 的定义在执行期间不变；状态字段由 e.mu 保护。
type crewRun struct {
	e       *Engine
	ctx     context.Context
	plan    *EditPlan
	steps   []*PlanStep
	project string
	cursors int
	layout  *stepLayout
	refs    map[string]*OpResult // e.mu
	ids     map[string]string    // e.mu：预演编号 → 真实编号
}

type stepOutcome struct {
	index, cursor int
	err           error
	applied       bool
}

func (r *crewRun) visible() bool { return !r.plan.still && r.e.Hub.Count() > 0 }

func (r *crewRun) wait(d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-r.ctx.Done():
	}
}

// realTarget 把预演落点换成真实编号；还没建出来的轨道留空，只给类型。
func (r *crewRun) realTargetLocked(i int) *CrewTarget {
	t := r.layout.crew[i].Target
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
	p := r.e.projects[r.project]
	if p == nil || p.FindTrack(out.TrackID) == nil {
		out.TrackID = ""
	}
	if p != nil {
		if _, _, c := p.FindClip(out.ClipID); c == nil {
			out.ClipID = "" // 还没放上去
		}
	}
	return &out
}

func (r *crewRun) publish(i, cursor int, status, phase string, target *CrewTarget, total time.Duration, op *Op) {
	c := r.layout.crew[i]
	data := map[string]any{
		"planId": r.plan.ID, "index": i, "status": status, "cursor": cursor, "color": CursorColor(cursor), "label": r.steps[i].Label,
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

// step 完成一步：移动 → 写入 → 停留。写入前一刻再确认没有暂停或停止。
func (r *crewRun) step(i, cursor int) (out stepOutcome) {
	e := r.e
	out = stepOutcome{index: i, cursor: cursor}
	if !e.planGate(r.ctx, r.plan.ID) {
		return
	}
	e.mu.Lock()
	op := resolveRefs(r.steps[i].Op, r.refs)
	target := r.realTargetLocked(i)
	st := r.steps[i]
	st.Status, st.Cursor = "running", cursor
	e.mu.Unlock()

	var total time.Duration
	if r.visible() {
		total = crewDuration(r.layout.crew[i], op, r.plan.Pace)
	}
	travel := time.Duration(float64(total) * crewLand)
	started := time.Now()
	r.publish(i, cursor, "running", crewTravelling, target, total, &op)
	op, err := e.measureLoudness(r.ctx, r.project, op) // 要跑 ffmpeg，放在移动过程中、锁外面
	r.wait(travel - time.Since(started))
	if !e.planGate(r.ctx, r.plan.ID) {
		return
	}

	e.mu.Lock()
	// 停止标记也在这把锁里设置：停止之后不会再有任何写入。
	if r.plan.stopped || r.ctx.Err() != nil {
		e.mu.Unlock()
		return
	}
	var results []*OpResult
	if err == nil {
		prev := e.projects[r.project]
		actor := Actor{Kind: "agent", Name: st.Label, Cursor: cursor, Color: CursorColor(cursor)}
		_, results, err = e.doLocked(r.project, actor, st.Label, []Op{op}, false)
		if err == nil && e.Hub.Count() > 0 {
			current := e.projects[r.project]
			if patch := trackPatch(prev, current); patch != nil {
				e.Hub.Publish(Event{Type: "plan.patch", ProjectID: r.project, Rev: current.Rev, Data: patch, Results: results})
			}
		}
	}
	if err != nil {
		if inner := errors.Unwrap(err); inner != nil {
			err = inner // 去掉「第 1 步 … 失败」的外层，计划里另有步骤序号
		}
		st.Status, st.Error = "failed", err.Error()
		e.mu.Unlock()
		out.err = err
		r.publish(i, cursor, "failed", crewLanded, target, total, nil)
		return
	}
	res := results[0]
	if st.Ref != "" {
		r.refs[st.Ref] = res
	}
	r.learnLocked(r.layout.preds[i], res)
	st.Status, st.Result = "done", res
	target = crewTarget(e.projects[r.project], res)
	e.mu.Unlock()
	out.applied = true
	r.publish(i, cursor, "done", crewLanded, target, total, nil)
	r.wait(total - travel)
	return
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
	for i, deps := range r.layout.deps {
		left[i] = len(deps)
		for _, d := range deps {
			next[d] = append(next[d], i)
		}
	}
	started := make([]bool, n)
	busy := make([]bool, r.cursors)
	results := make(chan stepOutcome, r.cursors)
	active, turn, first := 0, 0, 0
	for {
		for active < r.cursors && r.ctx.Err() == nil {
			for first < n && started[first] {
				first++
			}
			i := first
			for i < n && (started[i] || left[i] > 0) {
				i++
			}
			if i >= n {
				break
			}
			cursor := turn % r.cursors // 轮流用，前一个还没空出来就用下一个
			for busy[cursor] {
				cursor = (cursor + 1) % r.cursors
			}
			turn = cursor + 1
			started[i], busy[cursor] = true, true
			active++
			go func() { results <- r.step(i, cursor) }()
		}
		if active == 0 {
			return
		}
		out := <-results
		active--
		busy[out.cursor] = false
		if out.err != nil && failed < 0 {
			failed, cause = out.index, out.err
			cancel() // 整组要恢复，其他光标不必再做完
		}
		if out.applied {
			applied[out.index] = true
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
	run := &crewRun{e: e, ctx: ctx, plan: plan, steps: plan.Steps, project: plan.ProjectID, cursors: max(1, plan.Cursors),
		refs: map[string]*OpResult{}, ids: map[string]string{}}
	e.mu.Unlock()

	applied := make([]bool, len(run.steps))
	layout, failed, cause := layoutPlan(restore(before), run.steps)
	if cause == nil {
		run.layout = layout
		applied, failed, cause = run.run(cancel)
	} else {
		cause = fmt.Errorf("%s", strings.TrimPrefix(cause.Error(), fmt.Sprintf("第 %d 步（%s）", failed+1, run.steps[failed].Label)))
		e.setStep(plan.ID, failed, func(s *PlanStep) { s.Status, s.Error = "failed", cause.Error() })
	}
	e.finishPlan(plan, before, applied, failed, cause, finished)
}

// finishPlan 收尾：全部成功才落盘并记一个撤销步骤；停止、出错、存不进去都恢复到执行前。
func (e *Engine) finishPlan(plan *EditPlan, before []byte, applied []bool, failed int, cause error, finished chan struct{}) {
	e.mu.Lock()
	pid := plan.ProjectID
	var exports []ExportOptions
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
		undo("stopped", planStopped)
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
		exports = planExports(plan)
	}
	now := time.Now()
	plan.DoneAt, plan.paused = &now, false
	e.releasePlanLocked(plan, finished)
	e.mu.Unlock()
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
