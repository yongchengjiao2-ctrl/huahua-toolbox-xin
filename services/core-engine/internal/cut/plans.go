package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

// EditPlan：Agent / 编程工具先提交计划，界面上显示计划卡；用户点「执行」后，
// 多个光标按依赖关系并行在时间线上完成操作，整组作为一个撤销步骤。
type EditPlan struct {
	ID        string      `json:"id"`
	ProjectID string      `json:"projectId"`
	Title     string      `json:"title"`
	Summary   string      `json:"summary,omitempty"`
	Source    string      `json:"source"` // 提交者，如 Claude Code / Codex / 花花 Agent
	Status    string      `json:"status"` // pending | queued | running | paused | done | failed | stopped | discarded
	Steps     []*PlanStep `json:"steps"`
	// Manual：必须用户点「应用」才执行（对话改片的计划），不受「自动执行」设置影响
	Manual bool `json:"manual,omitempty"`
	// NeedsApproval distinguishes a real pending decision from auto-start notifications.
	NeedsApproval bool `json:"needsApproval,omitempty"`
	// Undone：已整组撤销（撤销 / 重做时更新）
	Undone bool `json:"undone,omitempty"`
	// Marks：预演得出的受影响位置，界面在时间线上高亮
	Marks     []PlanMark `json:"marks,omitempty"`
	Cursors   int        `json:"cursors"`
	Pace      float64    `json:"pace"`
	Error     string     `json:"error,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	DoneAt    *time.Time `json:"doneAt,omitempty"`

	audio           *dialogAudioPlan
	expectedRev     *int64 // Local previews are valid only for this project revision.
	paused, stopped bool
	wake            chan struct{}
}

// PlanMark 计划会改动的地方：change 修改、delete 删除的现有片段；add 新增片段（落在现有轨道上时给出位置）。
type PlanMark struct {
	Kind    string `json:"kind"` // change | delete | add | shift（只因主轨补位挪了位置）
	ClipID  string `json:"clipId,omitempty"`
	TrackID string `json:"trackId,omitempty"`
	StartUs int64  `json:"startUs"`
	EndUs   int64  `json:"endUs"`
	Label   string `json:"label,omitempty"`
}

type PlanStep struct {
	Label     string    `json:"label"`
	Group     string    `json:"group,omitempty"` // 镜头 / 字幕 / 音频 / 调色 / 导出…，用于计划卡分组与光标配色
	Ref       string    `json:"ref,omitempty"`   // 给后续步骤引用：args 里写 "$ref" 取首个片段 ID，"$ref#1" 取第二个，"$ref.track" 取轨道 ID
	Op        Op        `json:"op"`
	DependsOn []int     `json:"dependsOn,omitempty"`
	Status    string    `json:"status"` // waiting | running | done | failed | skipped
	Cursor    int       `json:"cursor"`
	Result    *OpResult `json:"result,omitempty"`
	Error     string    `json:"error,omitempty"`
}

var cursorColors = []string{"#FF5FA2", "#7C5CFF", "#22D3EE", "#FFB020", "#34D399", "#F472B6", "#60A5FA", "#F97316",
	"#A78BFA", "#2DD4BF", "#FACC15", "#FB7185", "#38BDF8", "#4ADE80", "#E879F9", "#FDBA74"}

func CursorColor(i int) string {
	return cursorColors[((i%len(cursorColors))+len(cursorColors))%len(cursorColors)]
}

func (e *Engine) SubmitPlan(projectID, source, title, summary string, steps []*PlanStep) (*EditPlan, error) {
	return e.submitPlan(projectID, source, title, summary, steps, false)
}

func (e *Engine) submitPlan(projectID, source, title, summary string, steps []*PlanStep, manual bool) (*EditPlan, error) {
	return e.submitPlanAt(projectID, source, title, summary, steps, manual, nil)
}

func (e *Engine) submitPlanAt(projectID, source, title, summary string, steps []*PlanStep, manual bool, expected *int64) (*EditPlan, error) {
	e.mu.Lock()
	projectID = e.resolveID(projectID)
	if _, ok := e.projects[projectID]; !ok {
		e.mu.Unlock()
		return nil, errors.New("草稿不存在（先在花花剪辑中打开一个草稿）")
	}
	if len(steps) == 0 {
		e.mu.Unlock()
		return nil, errors.New("计划没有步骤")
	}
	refs := map[string]int{}
	for i, s := range steps {
		if s == nil {
			e.mu.Unlock()
			return nil, fmt.Errorf("第 %d 步为空", i+1)
		}
		s.Status = "waiting"
		if s.Op.Type == "" {
			e.mu.Unlock()
			return nil, fmt.Errorf("第 %d 步缺少 op.type", i+1)
		}
		known := false
		for _, t := range OpTypes {
			if t == s.Op.Type {
				known = true
			}
		}
		if !known {
			e.mu.Unlock()
			return nil, fmt.Errorf("第 %d 步: %v %s", i+1, ErrUnknownOp, s.Op.Type)
		}
		for _, d := range s.DependsOn {
			if d < 0 || d >= i {
				e.mu.Unlock()
				return nil, fmt.Errorf("第 %d 步 dependsOn 只能指向之前的步骤（从 0 开始计数）", i+1)
			}
		}
		// 引用了前面步骤的 $ref，自动加依赖
		for name, idx := range refs {
			if (bytes.Contains(s.Op.Args, []byte(`"$`+name+`"`)) ||
				bytes.Contains(s.Op.Args, []byte(`"$`+name+`#`)) ||
				bytes.Contains(s.Op.Args, []byte(`"$`+name+`.track"`))) && !containsInt(s.DependsOn, idx) {
				s.DependsOn = append(s.DependsOn, idx)
			}
		}
		if s.Ref != "" {
			refs[s.Ref] = i
		}
		if s.Label == "" {
			s.Label = s.Op.Type
		}
	}
	if title == "" {
		title = "剪辑计划"
	}
	plan := &EditPlan{ID: newID("plan"), ProjectID: projectID, Title: title, Summary: summary, Source: source, Status: "pending", Steps: steps, Cursors: e.Settings.Cursors, Pace: e.Settings.Pace, CreatedAt: time.Now(), Manual: manual}
	if expected != nil {
		current := e.projects[projectID]
		if current.Rev != *expected {
			rev := current.Rev
			e.mu.Unlock()
			return nil, &RevisionConflict{Rev: rev}
		}
		work := restore(snapshot(current))
		if _, err := dryRun(work, steps); err != nil {
			e.mu.Unlock()
			return nil, err
		}
		plan.Marks = diffMarks(current, work)
		rev := *expected
		plan.expectedRev = &rev
	} else if manual {
		plan.Marks = dryRunMarks(e.projects[projectID], steps)
	}
	e.plans[plan.ID] = plan
	auto := !e.Settings.RequirePlanApproval && !manual
	plan.NeedsApproval = !auto
	e.mu.Unlock()
	e.publishPlan(plan.ID, projectID)
	if auto {
		_ = e.ApprovePlan(plan.ID, 0, 0)
	}
	return e.GetPlan(plan.ID)
}

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func (e *Engine) GetPlan(id string) (*EditPlan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.plans[id]
	if !ok {
		return nil, errors.New("计划不存在")
	}
	b, _ := json.Marshal(p)
	var cp EditPlan
	_ = json.Unmarshal(b, &cp)
	return &cp, nil
}

func (e *Engine) ListPlans(projectID string) []*EditPlan {
	e.mu.Lock()
	ids := []string{}
	for id, p := range e.plans {
		if projectID == "" || p.ProjectID == projectID {
			ids = append(ids, id)
		}
	}
	e.mu.Unlock()
	out := []*EditPlan{}
	for _, id := range ids {
		if p, err := e.GetPlan(id); err == nil {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (e *Engine) DiscardPlan(id string) error {
	e.mu.Lock()
	p, ok := e.plans[id]
	if !ok {
		e.mu.Unlock()
		return errors.New("计划不存在")
	}
	if p.Status != "pending" {
		e.mu.Unlock()
		return errors.New("只有待执行的计划可以放弃")
	}
	p.NeedsApproval = false
	p.Status = "discarded"
	pid := p.ProjectID
	e.mu.Unlock()
	e.publishPlan(id, pid)
	return nil
}

func (e *Engine) publishPlan(id, projectID string) {
	if p, err := e.GetPlan(id); err == nil {
		e.Hub.Publish(Event{Type: "plan", ProjectID: projectID, Data: p})
	}
}

// ApprovePlan 开始执行。cursors / pace 为 0 时用设置里的默认值。
func (e *Engine) ApprovePlan(id string, cursors int, pace float64) error {
	e.mu.Lock()
	p, ok := e.plans[id]
	if !ok {
		e.mu.Unlock()
		return errors.New("计划不存在")
	}
	if p.Status != "pending" {
		e.mu.Unlock()
		return errors.New("计划已处理")
	}
	if proj := e.projects[p.ProjectID]; p.expectedRev != nil && proj != nil && *p.expectedRev != proj.Rev {
		rev := proj.Rev
		e.mu.Unlock()
		return &RevisionConflict{Rev: rev}
	}
	if cursors <= 0 {
		cursors = e.Settings.Cursors
	}
	if cursors > 16 {
		cursors = 16
	}
	if pace <= 0 {
		pace = e.Settings.Pace
	}
	p.NeedsApproval = false
	p.Status, p.Cursors, p.Pace = "running", cursors, pace
	if _, ok := e.projects[p.ProjectID]; !ok {
		p.Status, p.Error = "failed", "草稿已删除"
		e.mu.Unlock()
		e.publishPlan(id, p.ProjectID)
		return errors.New(p.Error)
	}
	previous := e.planRun[p.ProjectID]
	if previous != nil {
		p.Status = "queued"
	} else {
		e.planBusy[p.ProjectID] = id
	}
	finished := make(chan struct{})
	e.planRun[p.ProjectID] = finished
	e.mu.Unlock()
	e.publishPlan(id, p.ProjectID)
	go func() {
		if previous != nil {
			<-previous
		}
		defer close(finished)
		e.mu.Lock()
		proj, ok := e.projects[p.ProjectID]
		if !ok {
			p.Status, p.Error = "failed", "草稿已删除"
			e.releasePlanLocked(p, finished)
			e.mu.Unlock()
			e.publishPlan(id, p.ProjectID)
			return
		}
		if p.expectedRev != nil && *p.expectedRev != proj.Rev {
			p.Status, p.Error = "failed", "工程已更新，请重新生成计划"
			e.releasePlanLocked(p, finished)
			e.mu.Unlock()
			e.publishPlan(id, p.ProjectID)
			return
		}
		if p.Status == "queued" {
			p.Status = "running"
		}
		e.planBusy[p.ProjectID] = id
		before := snapshot(proj)
		e.mu.Unlock()
		e.publishPlan(id, p.ProjectID)
		if p.audio != nil {
			e.runDialogAudio(p, before, finished)
			return
		}
		e.runPlan(id, before, finished)
	}()
	return nil
}

func (e *Engine) releasePlanLocked(p *EditPlan, finished chan struct{}) {
	if e.planRun[p.ProjectID] == finished {
		delete(e.planRun, p.ProjectID)
		delete(e.planBusy, p.ProjectID)
	}
}

// A patch is valid only against its exact predecessor. New/deleted/reordered tracks
// and linked edits are covered even when OpResult names just one clip.
type planPatch struct {
	Base      int64             `json:"base"`
	Order     []string          `json:"order"`
	Tracks    map[string]*Track `json:"tracks"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

func trackPatch(prev, next *Project) *planPatch {
	// Metadata or bin edits require the normal full project refresh.
	a, b := *prev, *next
	a.Tracks, b.Tracks = nil, nil
	a.Rev, a.UpdatedAt, a.CreatedAt = b.Rev, b.UpdatedAt, b.CreatedAt
	if !reflect.DeepEqual(a, b) {
		return nil
	}
	return trackDelta(prev, next)
}

// A preview may contain metadata edits too, but only draws timeline tracks.
func trackDelta(prev, next *Project) *planPatch {
	old := make(map[string]*Track, len(prev.Tracks))
	for _, t := range prev.Tracks {
		old[t.ID] = t
	}
	patch := &planPatch{Base: prev.Rev, Order: make([]string, 0, len(next.Tracks)), Tracks: map[string]*Track{}, UpdatedAt: next.UpdatedAt}
	for _, t := range next.Tracks {
		patch.Order = append(patch.Order, t.ID)
		if !reflect.DeepEqual(old[t.ID], t) {
			patch.Tracks[t.ID] = t
		}
	}
	return patch
}

func (e *Engine) runPlan(id string, before []byte, finished chan struct{}) {
	e.mu.Lock()
	plan := e.plans[id]
	steps := plan.Steps
	cursors, pace, projectID := plan.Cursors, plan.Pace, plan.ProjectID
	e.mu.Unlock()

	// Stagger cursor starts so even long plans display each operation before its commit.
	cursors = max(1, cursors)
	stepDelay := time.Duration(float64(180*time.Millisecond) / max(1, pace))
	refIDs := map[string]*OpResult{}

	done := make([]bool, len(steps))
	failed := make([]bool, len(steps))
	applied := 0
	nextCursor := 0

	for {
		// 选出依赖都完成的下一波
		wave := []int{}
		for i, s := range steps {
			if done[i] || failed[i] {
				continue
			}
			ready, blocked := true, false
			for _, d := range s.DependsOn {
				if failed[d] {
					blocked = true
				}
				if !done[d] {
					ready = false
				}
			}
			if blocked {
				failed[i] = true
				e.setStep(id, i, func(st *PlanStep) { st.Status = "skipped"; st.Error = "依赖步骤失败" })
				continue
			}
			if ready {
				wave = append(wave, i)
			}
		}
		if len(wave) == 0 {
			break
		}
		for start := 0; start < len(wave); start += cursors {
			batch := wave[start:min(start+cursors, len(wave))]
			if !e.planGate(id) {
				for _, idx := range wave[start:] {
					failed[idx] = true
					e.setStep(id, idx, func(st *PlanStep) { st.Status = "skipped"; st.Error = "已停止" })
				}
				break
			}
			for _, idx := range batch {
				cursor := nextCursor % cursors
				nextCursor++
				currentOp := resolveRefs(steps[idx].Op, refIDs)
				if !e.planGate(id) {
					failed[idx] = true
					e.setStep(id, idx, func(st *PlanStep) { st.Status = "skipped"; st.Error = "已停止" })
					continue
				}
				e.setStep(id, idx, func(st *PlanStep) { st.Status = "running"; st.Cursor = cursor })
				e.Hub.Publish(Event{Type: "plan.step", ProjectID: projectID, Data: map[string]any{"planId": id, "index": idx, "status": "running", "cursor": cursor, "color": CursorColor(cursor), "op": currentOp, "label": steps[idx].Label}})
				if e.Hub.Count() > 0 || len(steps) <= 12 {
					time.Sleep(stepDelay)
				}
				if !e.planGate(id) {
					failed[idx] = true
					e.setStep(id, idx, func(st *PlanStep) { st.Status = "skipped"; st.Error = "已停止" })
					continue
				}
				actor := Actor{Kind: "agent", Name: steps[idx].Label, Cursor: cursor, Color: CursorColor(cursor)}
				e.mu.Lock()
				prev := e.projects[projectID]
				_, res, err := e.doLocked(projectID, actor, steps[idx].Label, []Op{currentOp}, false)
				if err == nil && e.Hub.Count() > 0 {
					current := e.projects[projectID]
					if patch := trackPatch(prev, current); patch != nil {
						e.Hub.Publish(Event{Type: "plan.patch", ProjectID: projectID, Rev: current.Rev, Data: patch, Results: res})
					}
				}
				e.mu.Unlock()
				status := "done"
				if err != nil {
					status = "failed"
					failed[idx] = true
					e.setStep(id, idx, func(st *PlanStep) { st.Status = "failed"; st.Error = err.Error() })
				} else {
					if steps[idx].Ref != "" && len(res) > 0 {
						refIDs[steps[idx].Ref] = res[0]
					}
					applied++
					done[idx] = true
					e.setStep(id, idx, func(st *PlanStep) {
						st.Status = "done"
						if len(res) > 0 {
							st.Result = res[0]
						}
					})
				}
				e.Hub.Publish(Event{Type: "plan.step", ProjectID: projectID, Data: map[string]any{"planId": id, "index": idx, "status": status, "cursor": cursor, "color": CursorColor(cursor)}})
			}
		}
	}

	e.mu.Lock()
	if applied > 0 {
		e.syncPlanVoiceLocked(projectID, before, steps, done)
		e.histFor(projectID).pushUndo(before, "计划："+plan.Title, plan.ID)
	}
	now := time.Now()
	plan.DoneAt = &now
	plan.Status = "done"
	plan.paused = false
	nFail := 0
	for i := range steps {
		if failed[i] {
			nFail++
		}
	}
	if plan.stopped {
		plan.Status = "stopped"
		plan.Error = fmt.Sprintf("已停止：完成 %d / %d 步", applied, len(steps))
	} else if nFail > 0 {
		plan.Status = "failed"
		plan.Error = fmt.Sprintf("%d 步未完成", nFail)
	}
	e.releasePlanLocked(plan, finished)
	e.mu.Unlock()
	e.publishPlan(id, projectID)
}

func (e *Engine) setStep(planID string, idx int, fn func(*PlanStep)) {
	e.mu.Lock()
	if p, ok := e.plans[planID]; ok && idx < len(p.Steps) {
		fn(p.Steps[idx])
	}
	e.mu.Unlock()
}

// resolveRefs 把 args 中的 "$ref" / "$ref#1" / "$ref.track" 替换成真实 ID。
func resolveRefs(op Op, refs map[string]*OpResult) Op {
	if len(refs) == 0 || !bytes.Contains(op.Args, []byte(`"$`)) {
		return op
	}
	s := string(op.Args)
	for name, r := range refs {
		if r == nil {
			continue
		}
		if r.TrackID != "" {
			s = strings.ReplaceAll(s, `"$`+name+`.track"`, `"`+r.TrackID+`"`)
		}
		for i, id := range r.ClipIDs {
			s = strings.ReplaceAll(s, fmt.Sprintf(`"$%s#%d"`, name, i), `"`+id+`"`)
		}
		if len(r.ClipIDs) > 0 {
			s = strings.ReplaceAll(s, `"$`+name+`"`, `"`+r.ClipIDs[0]+`"`)
		}
	}
	return Op{Type: op.Type, Args: json.RawMessage(s)}
}

// planGate 在每一步开始前调用：暂停时等待继续；已停止返回 false。
func (e *Engine) planGate(id string) bool {
	for {
		e.mu.Lock()
		p, ok := e.plans[id]
		if !ok || p.stopped {
			e.mu.Unlock()
			return false
		}
		if !p.paused {
			e.mu.Unlock()
			return true
		}
		ch := p.wake
		e.mu.Unlock()
		<-ch
	}
}

// PausePlan / ResumePlan / StopPlan：执行中暂停、继续、停止。停止后已完成的步骤保留，整组仍可一次撤销。
func (e *Engine) PausePlan(id string) error {
	return e.planCtl(id, func(p *EditPlan) error {
		if p.Status != "running" {
			return errors.New("计划不在执行中")
		}
		p.paused, p.Status, p.wake = true, "paused", make(chan struct{})
		return nil
	})
}

func (e *Engine) ResumePlan(id string) error {
	return e.planCtl(id, func(p *EditPlan) error {
		if p.Status != "paused" {
			return errors.New("计划没有暂停")
		}
		p.paused, p.Status = false, "running"
		close(p.wake)
		return nil
	})
}

func (e *Engine) StopPlan(id string) error {
	return e.planCtl(id, func(p *EditPlan) error {
		if p.Status != "running" && p.Status != "paused" && p.Status != "queued" {
			return errors.New("计划不在执行中")
		}
		p.stopped = true
		if p.paused {
			p.paused = false
			close(p.wake)
		}
		return nil
	})
}

func (e *Engine) planCtl(id string, fn func(*EditPlan) error) error {
	e.mu.Lock()
	p, ok := e.plans[id]
	if !ok {
		e.mu.Unlock()
		return errors.New("计划不存在")
	}
	err := fn(p)
	pid := p.ProjectID
	e.mu.Unlock()
	if err == nil {
		e.publishPlan(id, pid)
	}
	return err
}

// UndoPlan 撤销这一轮计划：只有它是最近一步修改时才可以（之后还有别的修改要先撤销它们）。
func (e *Engine) UndoPlan(id string, actor Actor) error {
	e.mu.Lock()
	p, ok := e.plans[id]
	if !ok {
		e.mu.Unlock()
		return errors.New("计划不存在")
	}
	pid := p.ProjectID
	h := e.histFor(pid)
	top := ""
	if len(h.ids) == len(h.labels) && len(h.ids) > 0 {
		top = h.ids[len(h.ids)-1]
	}
	undone := p.Undone
	current := e.projects[pid]
	if current == nil {
		e.mu.Unlock()
		return errors.New("草稿不存在")
	}
	rev := current.Rev
	e.mu.Unlock()
	if top != id {
		if undone {
			return errors.New("这一轮已经撤销了")
		}
		return errors.New("这一轮之后还有别的修改，请先撤销它们")
	}
	_, _, err := e.stepHistory(pid, actor, true, rev)
	return err
}

// markPlanUndone 由撤销 / 重做调用（持有 e.mu）。
func (e *Engine) markPlanUndone(id string, undone bool) {
	if id == "" {
		return
	}
	if p, ok := e.plans[id]; ok {
		p.Undone = undone
		b, _ := json.Marshal(p)
		var cp EditPlan
		_ = json.Unmarshal(b, &cp)
		e.Hub.Publish(Event{Type: "plan", ProjectID: p.ProjectID, Data: &cp})
	}
}

// dryRunMarks 在工程副本上预演计划，对比前后找出会被改动的片段。预演失败的步骤直接跳过（预演只用于高亮）。
func dryRunMarks(p *Project, steps []*PlanStep) []PlanMark {
	if p == nil {
		return nil
	}
	work := restore(snapshot(p))
	if _, err := dryRun(work, steps); err != nil {
		_ = err
	}
	return diffMarks(p, work)
}

// dryRun 依次执行全部步骤（解析 $ref）；返回第一处错误（带步骤序号），work 停在出错前。
func dryRun(work *Project, steps []*PlanStep) ([]*OpResult, error) {
	refs := map[string]*OpResult{}
	out := make([]*OpResult, len(steps))
	for i, s := range steps {
		op := resolveRefs(s.Op, refs)
		if bytes.Contains(op.Args, []byte(`"$`)) {
			for _, m := range refPattern.FindAllString(string(op.Args), -1) {
				name := strings.Trim(m, `"$`)
				if j := strings.IndexAny(name, "#."); j >= 0 {
					name = name[:j]
				}
				if _, ok := refs[name]; !ok {
					return out, fmt.Errorf("第 %d 步（%s）引用了不存在的 %s：ref 要写在前面的步骤上", i+1, s.Label, m)
				}
			}
		}
		r, err := Apply(work, op)
		if err != nil {
			return out, fmt.Errorf("第 %d 步（%s）%s 失败：%v", i+1, s.Label, s.Op.Type, err)
		}
		out[i] = r
		if s.Ref != "" {
			refs[s.Ref] = r
		}
	}
	return out, nil
}

var refPattern = regexp.MustCompile(`"\$[A-Za-z0-9_]+(?:#\d+|\.track)?"`)

func diffMarks(before, after *Project) []PlanMark {
	marks := []PlanMark{}
	key := func(t *Track, c *Clip) []byte {
		cp := *c
		cp.StartUs = 0
		b, _ := json.Marshal(&cp)
		return append([]byte(t.ID+"|"), b...)
	}
	old := map[string][]byte{}
	oldStart := map[string]int64{}
	tracks := map[string]bool{}
	for _, t := range before.Tracks {
		tracks[t.ID] = true
		for _, c := range t.Clips {
			old[c.ID] = key(t, c)
			oldStart[c.ID] = c.StartUs
		}
	}
	seen := map[string]bool{}
	for _, t := range after.Tracks {
		for _, c := range t.Clips {
			seen[c.ID] = true
			label := firstNonEmpty(c.Text, c.Name)
			if prev, ok := old[c.ID]; ok {
				switch {
				case !bytes.Equal(prev, key(t, c)):
					marks = append(marks, PlanMark{Kind: "change", ClipID: c.ID, TrackID: t.ID, StartUs: c.StartUs, EndUs: c.EndUs(), Label: label})
				case oldStart[c.ID] != c.StartUs:
					marks = append(marks, PlanMark{Kind: "shift", ClipID: c.ID, TrackID: t.ID, StartUs: c.StartUs, EndUs: c.EndUs(), Label: label})
				}
			} else {
				m := PlanMark{Kind: "add", ClipID: c.ID, StartUs: c.StartUs, EndUs: c.EndUs(), Label: label}
				if tracks[t.ID] {
					m.TrackID = t.ID
				}
				marks = append(marks, m)
			}
		}
	}
	for _, t := range before.Tracks {
		for _, c := range t.Clips {
			if !seen[c.ID] {
				marks = append(marks, PlanMark{Kind: "delete", ClipID: c.ID, TrackID: t.ID, StartUs: c.StartUs, EndUs: c.EndUs(), Label: firstNonEmpty(c.Text, c.Name)})
			}
		}
	}
	return marks
}
