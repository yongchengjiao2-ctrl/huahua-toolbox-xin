package cut

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// EditPlan：Agent / 编程工具先提交计划，界面上显示计划卡；用户点「执行」后，
// 多个光标按依赖关系并行在时间线上完成操作，整组作为一个撤销步骤。
type EditPlan struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Title     string `json:"title"`
	Summary   string `json:"summary,omitempty"`
	// Kind：空 = 剪辑计划；batch = 批量操作；single = 单个操作；sound = 声音设计。
	// StreamID：外接工具连着提交的属于同一次剪辑，界面合成一张卡
	Kind     string `json:"kind,omitempty"`
	StreamID string `json:"streamId,omitempty"`
	// Notes：每场的选条说明、缺的音效等。OfferExport：完成后提示导出成片
	Notes       []PlanNote  `json:"notes,omitempty"`
	OfferExport bool        `json:"offerExport,omitempty"`
	Film        *filmReport `json:"film,omitempty"` // 一键成片：每句选了哪条、为什么、备选
	Source      string      `json:"source"`         // 提交者，如 Claude Code / Codex / 花花 Agent
	Status      string      `json:"status"`         // pending | queued | running | paused | done | failed | stopped | discarded
	Steps       []*PlanStep `json:"steps"`
	// Manual plans never inherit the MCP auto-start setting. A dialog
	// turn has its own explicit setting. Exports still need confirmation.
	Manual        bool   `json:"manual,omitempty"`
	DialogExport  bool   `json:"dialogExport,omitempty"`
	ExportJobID   string `json:"exportJobId,omitempty"`
	ExportError   string `json:"exportError,omitempty"`
	DialogDirect  bool   `json:"dialogDirect,omitempty"`
	ExportLater   string `json:"exportLater,omitempty"`
	deferred      *ExportOptions
	deferredRev   int64
	dialogOwner   string
	directContext context.Context
	// NeedsApproval distinguishes a real pending decision from auto-start notifications.
	NeedsApproval bool `json:"needsApproval,omitempty"`
	// Undone：已整组撤销（撤销 / 重做时更新）
	Undone bool `json:"undone,omitempty"`
	// Marks：预演得出的受影响位置，界面在时间线上高亮
	Marks   []PlanMark `json:"marks,omitempty"`
	Cursors int        `json:"cursors"`
	Pace    float64    `json:"pace"`
	Error   string     `json:"error,omitempty"`
	// Notice：做完了，但有要留意的地方，例如有几条字幕不在中间
	Notice    string     `json:"notice,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	DoneAt    *time.Time `json:"doneAt,omitempty"`
	// TaskID：这份计划属于哪个已冻结积分的 Agent 任务，完整执行后才结算
	TaskID string `json:"taskId,omitempty"`

	digest          string // Agent 计划的指纹，和工程一起落盘，崩溃后据此判断有没有执行完
	audio           *dialogAudioPlan
	film            *filmAsk // 一键成片的输入，换备选时再用
	filmBusy        bool
	expectedRev     *int64 // Local previews are valid only for this project revision.
	base            string // 提交时时间线的指纹；执行前对不上就作废。空 = 提交时前面还有计划在执行
	stream          *editStream
	stopWhy         string // 不是用户停止时，写明原因
	endHash         string // 做完时时间线的指纹：同一次剪辑里早就排好的下一批据此判断还能不能执行
	hurry           *hurry // 不等待动画，直接写入：系统开启了「减少动态效果」，或者用户点了「立即完成」
	paused, stopped bool
	wake            chan struct{}
	cancel          context.CancelFunc // 停止时立刻打断等待和测量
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
	PreviewSound string `json:"previewSound,omitempty"` // local display name, never a file path or authority
	Label        string `json:"label"`
	Group        string `json:"group,omitempty"` // 镜头 / 字幕 / 音频 / 调色 / 导出…，用于计划卡分组与光标配色
	Ref          string `json:"ref,omitempty"`   // 给后续步骤引用：args 里写 "$ref" 取首个片段 ID，"$ref#1" 取第二个，"$ref.track" 取轨道 ID
	Op           Op     `json:"op"`
	DependsOn    []int  `json:"dependsOn,omitempty"`
	// 工种与动作由引擎填，计划卡和时间线光标用同一个 role 取色
	Role     string    `json:"role,omitempty"`
	RoleName string    `json:"roleName,omitempty"`
	Verb     string    `json:"verb,omitempty"`
	Status   string    `json:"status"` // waiting | running | done | failed | skipped
	Cursor   int       `json:"cursor"`
	Result   *OpResult `json:"result,omitempty"`
	Error    string    `json:"error,omitempty"`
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

func (e *Engine) submitPlanAt(projectID, source, title, summary string, steps []*PlanStep, manual bool, expected *int64, bind ...func(*EditPlan)) (*EditPlan, error) {
	unlock := holdLock(&e.mu)
	defer unlock()
	projectID = e.resolveID(projectID)
	if _, ok := e.projects[projectID]; !ok {
		unlock()
		return nil, errors.New("草稿不存在（先在花花剪辑中打开一个草稿）")
	}
	if len(steps) == 0 {
		unlock()
		return nil, errors.New("计划没有步骤")
	}
	refs := map[string]int{}
	for i, s := range steps {
		if s == nil {
			unlock()
			return nil, fmt.Errorf("第 %d 步为空", i+1)
		}
		s.Status = "waiting"
		if s.Op.Type == "" {
			unlock()
			return nil, fmt.Errorf("第 %d 步缺少 op.type", i+1)
		}
		known := false
		for _, t := range OpTypes {
			if t == s.Op.Type {
				known = true
			}
		}
		if !known && !(len(bind) > 0 && (s.Op.Type == opAddMedia || s.Op.Type == opExport || s.Op.Type == opFilm)) {
			unlock()
			return nil, fmt.Errorf("第 %d 步: %v %s", i+1, ErrUnknownOp, s.Op.Type)
		}
		for _, d := range s.DependsOn {
			if d < 0 || d >= i {
				unlock()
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
	}
	if title == "" {
		title = "剪辑计划"
	}
	plan := &EditPlan{hurry: newHurry(), ID: newID("plan"), ProjectID: projectID, Title: title, Summary: summary, Source: source, Status: "pending", Steps: steps, Cursors: e.Settings.Cursors, Pace: e.Settings.Pace, CreatedAt: time.Now(), Manual: manual}
	if e.planRun[projectID] == nil {
		plan.base = timelineHash(e.projects[projectID])
	}
	nameCrew(e.projects[projectID], steps)
	labelSteps(e.projects[projectID], steps)
	for _, fn := range bind {
		fn(plan)
	}
	if expected != nil {
		current := e.projects[projectID]
		if current.Rev != *expected {
			rev := current.Rev
			unlock()
			return nil, &RevisionConflict{Rev: rev}
		}
		// Local audio can only be produced by the engine, on a detached
		// project, with the exact files resolved and hashed during preview.
		// Its generated track/media IDs cannot be replayed as plain ops.
		if plan.audio != nil && plan.audio.preview != nil {
			plan.Marks = diffMarks(current, plan.audio.preview)
			plan.audio.preview = nil
		} else {
			work := restore(snapshot(current))
			if _, err := dryRun(work, steps); err != nil {
				unlock()
				return nil, err
			}
			plan.Marks = diffMarks(current, work)
		}
		rev := *expected
		plan.expectedRev = &rev
	} else if manual {
		plan.Marks = dryRunMarks(e.projects[projectID], steps)
	}
	e.plans[plan.ID] = plan
	auto := !e.Settings.RequirePlanApproval && !manual || plan.DialogDirect
	plan.NeedsApproval = !auto
	unlock()
	e.publishPlan(plan.ID, projectID)
	if auto {
		if err := e.ApprovePlan(plan.ID, 0, 0); err != nil {
			e.mu.Lock()
			if plan.Status == "pending" && plan.DialogDirect {
				plan.directContext = nil
				plan.DialogDirect = false
				plan.NeedsApproval = true
				plan.Notice = "自动应用前未能确认当前权限，请核对后手动应用。" + plan.Notice
			}
			e.mu.Unlock()
			e.publishPlan(plan.ID, projectID)
		}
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
		e.mu.Lock()
		name := ""
		if proj := e.projects[projectID]; proj != nil {
			name = proj.Name // 界面正在看别的草稿时，提示要写得出是哪一份
		}
		e.mu.Unlock()
		e.Hub.Publish(Event{Type: "plan", ProjectID: projectID, Label: name, Data: p})
		if p.TaskID != "" {
			e.agentPlanChanged(p)
		}
	}
}

// ApprovePlan 开始执行。cursors / pace 为 0 时用设置里的默认值。
func (e *Engine) ApprovePlan(id string, cursors int, pace float64) error {
	return e.approvePlan(id, cursors, pace, false)
}

// timelineHash 时间线内容的指纹：只看轨道和画布，导入素材、改名不算时间线变化。
func timelineHash(p *Project) string {
	if p == nil {
		return ""
	}
	b, _ := json.Marshal([]any{p.Tracks, p.Width, p.Height, p.FPS})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

var errPlanStale = errors.New("时间线已变化，这份计划已作废，请重新规划")

// voidPlanLocked 规划之后时间线变了：计划作废，不能再执行。
func (e *Engine) voidPlanLocked(p *EditPlan) {
	now := time.Now()
	p.NeedsApproval, p.Status, p.Error, p.DoneAt = false, "discarded", errPlanStale.Error(), &now
}

func (e *Engine) approvePlan(id string, cursors int, pace float64, still bool, export ...bool) error {
	if err := e.dialogMayRun(id); err != nil {
		return err
	}
	if err := e.agentMayRun(id); err != nil {
		return err
	}
	unlock := holdLock(&e.mu)
	defer unlock()
	p, ok := e.plans[id]
	if !ok {
		unlock()
		return errors.New("计划不存在")
	}
	if p.Status != "pending" {
		unlock()
		return errors.New("计划已处理")
	}
	if proj := e.projects[p.ProjectID]; p.expectedRev != nil && proj != nil && *p.expectedRev != proj.Rev {
		rev := proj.Rev
		e.voidPlanLocked(p)
		unlock()
		e.publishPlan(id, p.ProjectID)
		return &RevisionConflict{Rev: rev}
	}
	// 前面有计划在执行时，和那一串计划开始前的时间线比较：排在后面执行是用户自己点的，不算变化。
	if now := e.projects[p.ProjectID]; now != nil && p.base != "" {
		current := timelineHash(now)
		if e.planRun[p.ProjectID] != nil {
			current = e.planFrom[p.ProjectID]
		}
		if current != p.base && !e.followsStreamLocked(p, current) {
			e.voidPlanLocked(p)
			unlock()
			e.publishPlan(id, p.ProjectID)
			return errPlanStale
		}
	}
	if p.directContext != nil {
		if err := p.directContext.Err(); err != nil {
			return err
		}
		p.directContext = nil
	}
	if p.DialogExport && (len(export) == 0 || !export[0]) {
		if len(p.Steps) == 1 {
			return errors.New("请单独确认导出成片")
		}
		opts := planExports(p)
		if len(opts) != 1 || p.Steps[len(p.Steps)-1].Op.Type != opExport {
			return errors.New("导出方案已失效，请重新发送指令")
		}
		p.deferred = &opts[0]
		p.DialogExport = false
		p.Steps = p.Steps[:len(p.Steps)-1]
		p.Summary = dialogSummary(p.Steps)
		p.Title = "改片方案"
	}
	if cursors <= 0 {
		cursors = e.Settings.Cursors
	}
	if cursors > 16 {
		cursors = 16
	}
	if pace <= 0 {
		pace = e.paceLocked(p.stream)
	}
	p.NeedsApproval = false
	if still {
		p.hurry.now()
	}
	p.Status, p.Cursors, p.Pace = "running", cursors, pace
	if _, ok := e.projects[p.ProjectID]; !ok {
		p.Status, p.Error = "failed", "草稿已删除"
		unlock()
		e.publishPlan(id, p.ProjectID)
		return errors.New(p.Error)
	}
	previous := e.planRun[p.ProjectID]
	if previous != nil {
		p.Status = "queued"
	} else {
		e.planBusy[p.ProjectID] = id
		e.planFrom[p.ProjectID] = timelineHash(e.projects[p.ProjectID])
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	finished := make(chan struct{})
	e.planRun[p.ProjectID] = finished
	unlock()
	e.publishPlan(id, p.ProjectID)
	go func() {
		if previous != nil {
			<-previous
		}
		defer close(finished)
		defer cancel()
		e.awaitUI(ctx, p.ProjectID)
		e.mu.Lock()
		proj, ok := e.projects[p.ProjectID]
		if !ok {
			p.Status, p.Error = "failed", "草稿已删除"
			e.releasePlanLocked(p, finished)
			e.mu.Unlock()
			e.publishPlan(id, p.ProjectID)
			return
		}
		if p.expectedRev != nil && *p.expectedRev != proj.Rev && !p.stopped {
			p.Status, p.Error = "failed", "工程已更新，请重新生成计划"
			e.releasePlanLocked(p, finished)
			e.mu.Unlock()
			e.publishPlan(id, p.ProjectID)
			return
		}
		if p.Status == "queued" {
			p.Status = "running"
		}
		e.holdIfPausedLocked(p)
		e.planBusy[p.ProjectID] = id
		before := snapshot(proj)
		if p.DialogExport && len(p.Steps) == 1 {
			// An export-only command takes a verified snapshot without adding
			// an empty edit, changing the revision or displacing the last undo.
			now := time.Now()
			p.DoneAt = &now
			if p.stopped || ctx.Err() != nil {
				p.Status = "stopped"
				e.releasePlanLocked(p, finished)
				e.mu.Unlock()
				e.publishPlan(id, p.ProjectID)
				return
			}
			p.Steps[0].Status, p.Status = "done", "done"
			e.releasePlanLocked(p, finished)
			e.mu.Unlock()
			e.enqueueDialogExport(p, restore(before))
			return
		}
		if p.audio == nil {
			e.planHold[p.ProjectID] = true // 从这里到整组完成，磁盘上一直是执行前的草稿
		}
		e.mu.Unlock()
		e.publishPlan(id, p.ProjectID)
		if p.audio != nil {
			e.runDialogAudio(ctx, p, before, finished)
			return
		}
		e.runPlan(ctx, p, before, finished)
	}()
	return nil
}

func (e *Engine) releasePlanLocked(p *EditPlan, finished chan struct{}) {
	if e.planRun[p.ProjectID] == finished {
		delete(e.planRun, p.ProjectID)
		delete(e.planBusy, p.ProjectID)
		delete(e.planFrom, p.ProjectID)
	}
}

// A patch is valid only against its exact predecessor. New/deleted/reordered tracks
// and linked edits are covered even when OpResult names just one clip.
type planPatch struct {
	Base      int64             `json:"base"`
	Order     []string          `json:"order"`
	Tracks    map[string]*Track `json:"tracks"`
	UpdatedAt time.Time         `json:"updatedAt"`
	// Markers：标记变了才带。不带的话界面版本会断档，只能整份重读，后面几段就会一次全冒出来
	Markers *[]*Marker `json:"markers,omitempty"`
	// Bin：导入素材时带上素材面板的内容，同样是为了不断档
	Bin *binPatch `json:"bin,omitempty"`
}

// binPatch 导入素材会改到的全部内容，字段名和 Project 一样，界面直接盖上去。
type binPatch struct {
	Media   []*Media `json:"media"`
	Folders []string `json:"folders"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
}

func trackPatch(prev, next *Project) *planPatch {
	// Metadata or bin edits require the normal full project refresh.
	a, b := *prev, *next
	a.Tracks, b.Tracks = nil, nil
	a.Markers, b.Markers = nil, nil
	a.Rev, a.UpdatedAt, a.CreatedAt = b.Rev, b.UpdatedAt, b.CreatedAt
	if !reflect.DeepEqual(a, b) {
		return nil
	}
	patch := trackDelta(prev, next)
	if len(prev.Markers)+len(next.Markers) > 0 && !reflect.DeepEqual(prev.Markers, next.Markers) {
		marks := append([]*Marker{}, next.Markers...)
		patch.Markers = &marks
	}
	return patch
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

func (e *Engine) setStep(planID string, idx int, fn func(*PlanStep)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p, ok := e.plans[planID]; ok && idx < len(p.Steps) {
		fn(p.Steps[idx])
	}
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

// planGate 在每一步写入前调用：暂停时等待继续；已停止返回 false。
func (e *Engine) planGate(ctx context.Context, id string) bool {
	for {
		e.mu.Lock()
		p, ok := e.plans[id]
		if !ok || p.stopped || ctx.Err() != nil {
			e.mu.Unlock()
			return false
		}
		if !p.paused {
			e.mu.Unlock()
			return true
		}
		ch := p.wake
		e.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return false
		}
	}
}

// PausePlan / ResumePlan / StopPlan：执行中暂停、继续、停止。停止 = 时间线恢复到执行前，不留撤销记录。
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
		if p.stream != nil {
			p.stream.paused = false
		}
		return nil
	})
}

// StopPlan：属于一次连续剪辑的，后面排着的几批一起停。
func (e *Engine) StopPlan(id string) error {
	return e.planCtl(id, func(p *EditPlan) error {
		if !p.live() {
			return errors.New("计划不在执行中")
		}
		p.stopLocked()
		if p.stream != nil {
			e.haltStreamLocked(p.stream, p, "")
			p.stream.untold = true
		}
		return nil
	})
}

// FinishPlan 立即完成：不再演示，剩下的步骤直接写完。暂停着的也接着做完。
func (e *Engine) FinishPlan(id string) error {
	return e.planCtl(id, func(p *EditPlan) error {
		if !p.live() {
			return errors.New("计划不在执行中")
		}
		p.hurry.now()
		if p.paused {
			p.paused, p.Status = false, "running"
			close(p.wake)
		}
		return nil
	})
}

// SetPlanPace 执行中调速度，从下一步开始生效。
func (e *Engine) SetPlanPace(id string, pace float64) error {
	return e.planCtl(id, func(p *EditPlan) error {
		if !validPace(pace) {
			return errPace
		}
		if !p.live() {
			return errors.New("计划不在执行中")
		}
		p.Pace = pace
		return nil
	})
}

var errPace = errors.New("速度只能是 1、1.5、2、5 倍")

func validPace(v float64) bool { return v == 1 || v == 1.5 || v == 2 || v == 5 }

func (p *EditPlan) live() bool {
	return p.Status == "running" || p.Status == "paused" || p.Status == "queued"
}

func (p *EditPlan) stopLocked() {
	p.stopped = true
	if p.cancel != nil {
		p.cancel()
	}
	if p.paused {
		p.paused = false
		close(p.wake)
	}
}

// holdLock 上锁并返回解锁函数，多调用一次也没关系。配合 defer 用：中途崩溃时锁也会放开，
// 不会让后面的操作一直等着；要提前放开时直接调用。
func holdLock(mu sync.Locker) (unlock func()) {
	mu.Lock()
	return sync.OnceFunc(mu.Unlock)
}

func (e *Engine) planCtl(id string, fn func(*EditPlan) error) error {
	unlock := holdLock(&e.mu)
	defer unlock()
	p, ok := e.plans[id]
	if !ok {
		unlock()
		return errors.New("计划不存在")
	}
	err := fn(p)
	pid := p.ProjectID
	unlock()
	if err == nil {
		e.publishPlan(id, pid)
	}
	return err
}

// UndoPlan 撤销这一轮计划：只有它是最近一步修改时才可以（之后还有别的修改要先撤销它们）。
func (e *Engine) UndoPlan(id string, actor Actor) error {
	unlock := holdLock(&e.mu)
	defer unlock()
	p, ok := e.plans[id]
	if !ok {
		unlock()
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
		unlock()
		return errors.New("草稿不存在")
	}
	rev := current.Rev
	unlock()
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
		if p.TaskID != "" {
			go e.agentPlanUndone(p.TaskID, id) // 这里持有 e.mu，不能等任务的锁
		}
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
	out, _, err := previewPlan(work, steps, nil)
	return out, err
}

// previewPlan 是 dryRun 的完整版：observe 可以在每一步前后观察 work，出错时一并返回步骤序号。
func previewPlan(work *Project, steps []*PlanStep, observe func(int, Op, func() (*OpResult, error)) (*OpResult, error)) ([]*OpResult, int, error) {
	return previewPlanFrom(work, steps, nil, observe)
}

func previewPlanFrom(work *Project, steps []*PlanStep, known map[string]*OpResult, observe func(int, Op, func() (*OpResult, error)) (*OpResult, error)) ([]*OpResult, int, error) {
	refs := map[string]*OpResult{}
	for k, v := range known {
		refs[k] = v
	}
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
					return out, i, fmt.Errorf("第 %d 步（%s）引用了不存在的 %s：ref 要写在前面的步骤上", i+1, s.Label, m)
				}
			}
		}
		apply := func() (*OpResult, error) {
			if ids, waiting := loudnessTargets(work, op); waiting {
				return &OpResult{ClipIDs: ids, Info: "执行时测量响度"}, nil // 预演不跑 ffmpeg
			}
			return Apply(work, op)
		}
		var r *OpResult
		var err error
		if observe != nil {
			r, err = observe(i, op, apply)
		} else {
			r, err = apply()
		}
		if err != nil {
			return out, i, fmt.Errorf("第 %d 步（%s）%s 失败：%v", i+1, s.Label, s.Op.Type, err)
		}
		out[i] = r
		if s.Ref != "" {
			refs[s.Ref] = r
		}
	}
	return out, -1, nil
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
