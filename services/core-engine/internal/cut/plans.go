package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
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
	Status    string      `json:"status"` // pending | running | done | failed | discarded
	Steps     []*PlanStep `json:"steps"`
	Cursors   int         `json:"cursors"`
	Pace      float64     `json:"pace"`
	Error     string      `json:"error,omitempty"`
	CreatedAt time.Time   `json:"createdAt"`
	DoneAt    *time.Time  `json:"doneAt,omitempty"`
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
			if bytes.Contains(s.Op.Args, []byte(`"$`+name)) && !containsInt(s.DependsOn, idx) {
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
	plan := &EditPlan{ID: newID("plan"), ProjectID: projectID, Title: title, Summary: summary, Source: source, Status: "pending", Steps: steps, Cursors: e.Settings.Cursors, Pace: e.Settings.Pace, CreatedAt: time.Now()}
	e.plans[plan.ID] = plan
	auto := !e.Settings.RequirePlanApproval
	e.mu.Unlock()
	e.Hub.Publish(Event{Type: "plan", ProjectID: projectID, Data: plan})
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
	if cursors <= 0 {
		cursors = e.Settings.Cursors
	}
	if cursors > 16 {
		cursors = 16
	}
	if pace <= 0 {
		pace = e.Settings.Pace
	}
	p.Status, p.Cursors, p.Pace = "running", cursors, pace
	proj, ok := e.projects[p.ProjectID]
	if !ok {
		p.Status, p.Error = "failed", "草稿已删除"
		e.mu.Unlock()
		e.publishPlan(id, p.ProjectID)
		return errors.New(p.Error)
	}
	before := snapshot(proj)
	e.mu.Unlock()
	e.publishPlan(id, p.ProjectID)
	go e.runPlan(id, before)
	return nil
}

func (e *Engine) runPlan(id string, before []byte) {
	e.mu.Lock()
	plan := e.plans[id]
	steps := plan.Steps
	cursors, pace, projectID := plan.Cursors, plan.Pace, plan.ProjectID
	e.mu.Unlock()

	stepDelay := time.Duration(float64(900*time.Millisecond) / pace)
	refIDs := map[string]*OpResult{}
	var refMu sync.Mutex
	done := make([]bool, len(steps))
	failed := make([]bool, len(steps))
	applied := 0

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
		sem := make(chan struct{}, cursors)
		var wg sync.WaitGroup
		for n, idx := range wave {
			wg.Add(1)
			sem <- struct{}{}
			cursor := n % cursors
			go func(idx, cursor int) {
				defer wg.Done()
				defer func() { <-sem }()
				e.setStep(id, idx, func(st *PlanStep) { st.Status = "running"; st.Cursor = cursor })
				e.Hub.Publish(Event{Type: "plan.step", ProjectID: projectID, Data: map[string]any{"planId": id, "index": idx, "status": "running", "cursor": cursor, "color": CursorColor(cursor), "op": steps[idx].Op, "label": steps[idx].Label}})
				time.Sleep(stepDelay) // 光标移动到目标的时间
				refMu.Lock()
				op := resolveRefs(steps[idx].Op, refIDs)
				refMu.Unlock()
				actor := Actor{Kind: "agent", Name: steps[idx].Label, Cursor: cursor, Color: CursorColor(cursor)}
				e.mu.Lock()
				_, res, err := e.doLocked(projectID, actor, steps[idx].Label, []Op{op}, false)
				e.mu.Unlock()
				if err != nil {
					failed[idx] = true
					e.setStep(id, idx, func(st *PlanStep) { st.Status = "failed"; st.Error = err.Error() })
				} else {
					refMu.Lock()
					if steps[idx].Ref != "" && len(res) > 0 {
						refIDs[steps[idx].Ref] = res[0]
					}
					applied++
					refMu.Unlock()
					done[idx] = true
					e.setStep(id, idx, func(st *PlanStep) {
						st.Status = "done"
						if len(res) > 0 {
							st.Result = res[0]
						}
					})
				}
				e.Hub.Publish(Event{Type: "plan.step", ProjectID: projectID, Data: map[string]any{"planId": id, "index": idx, "status": map[bool]string{true: "failed", false: "done"}[err != nil], "cursor": cursor, "color": CursorColor(cursor)}})
			}(idx, cursor)
		}
		wg.Wait()
	}

	e.mu.Lock()
	if applied > 0 {
		h := e.histFor(projectID)
		h.undo = append(h.undo, before)
		h.labels = append(h.labels, "计划："+plan.Title)
		h.redo, h.redoL = nil, nil
	}
	now := time.Now()
	plan.DoneAt = &now
	plan.Status = "done"
	nFail := 0
	for i := range steps {
		if failed[i] {
			nFail++
		}
	}
	if nFail > 0 {
		plan.Status = "failed"
		plan.Error = fmt.Sprintf("%d 步未完成", nFail)
	}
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
