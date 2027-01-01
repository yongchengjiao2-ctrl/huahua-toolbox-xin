package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
	"huahua-toolbox/core-engine/internal/speech"
)

const historyLimit = 300

// Actor 标识是谁在改时间线：界面上的人、外部编程工具（MCP）、或剪辑 Agent 的某个光标。
type Actor struct {
	Kind   string `json:"kind"` // ui | mcp | agent
	Name   string `json:"name,omitempty"`
	Cursor int    `json:"cursor,omitempty"`
	Color  string `json:"color,omitempty"`
}

type history struct {
	undo   [][]byte
	redo   [][]byte
	labels []string
	redoL  []string
	// 与 labels / redoL 一一对应：这一步来自哪个计划（不是计划则为空），用于「撤销这一轮」
	ids   []string
	redoI []string
	// 导入不进撤销栈，撤销到导入之前的版本时靠它补回素材
	imports []importMark
	// 内容换过的素材：撤销恢复旧草稿时，时长、尺寸仍以磁盘上的新文件为准
	files map[string]Media
}

func popStr(s []string) (string, []string) {
	if len(s) == 0 {
		return "", s
	}
	return s[len(s)-1], s[:len(s)-1]
}

// pushUndo 记一个撤销步骤；planID 非空表示整组来自该计划。
func (h *history) pushUndo(before []byte, label, planID string) {
	for len(h.ids) < len(h.labels) {
		h.ids = append(h.ids, "")
	}
	h.undo = append(h.undo, before)
	h.labels = append(h.labels, label)
	h.ids = append(h.ids, planID)
	if len(h.undo) > historyLimit {
		h.undo, h.labels, h.ids = h.undo[1:], h.labels[1:], h.ids[1:]
	}
	h.redo, h.redoL, h.redoI = nil, nil, nil
}

// Engine 持有所有草稿、撤销栈、事件总线与剪辑计划。
type Engine struct {
	captionResume    captionResume
	film             filmCache // 一键成片的素材检查结果，见 film_scan.go
	cloudFixture     bool       // 见 cloudLocked：正式构建里恒为 false
	settingsFile     sync.Mutex // 保存 settings.json 时排队
	DataDir          string
	Version          string
	FFmpeg           editing.FFmpegToolchain
	probed           atomic.Bool // 本次启动后成功识别过素材
	Hub              *Hub
	AI               *AIHub
	Sound            *SoundStudio // 声音设计，有自己的登录和联网通道
	Music            *MusicLib    // 音乐音效库 + 洛雪音乐（接工具箱）
	mu               sync.Mutex
	projects         map[string]*Project
	hist             map[string]*history
	uploadHeld       map[string]time.Time // 刚读入、还没导入的批次
	plans            map[string]*EditPlan
	planRun          map[string]chan struct{} // 每个草稿同一时间只执行一个计划，后来的排队
	planBusy         map[string]string        // 草稿 → 正在执行的计划 ID
	planFrom         map[string]string        // 草稿 → 这一串计划开始前的时间线指纹
	waveJobs         sync.Map                 // 波形缓存文件 → *waveJob
	rev              revJobs                  // 倒放片段的预览文件
	play             playJobs                 // 播放器读的预览文件
	peakLocks        sync.Map                 // 波形缓存文件 → *sync.Mutex，同一份素材只生成一次
	planHold         map[string]bool          // 草稿正在分步执行：不落盘，磁盘保留执行前的版本
	active           string
	fixedTimeline    bool
	Settings         Settings
	mcpFlow          // 外接工具连续剪辑的状态，见 mcp_stream.go
	methodPromptSent bool
	Export           *Exporter
	Skills           *Skills
	times            *mediaTimes
	capsMu           sync.Mutex
	ffcaps           *ffCaps
	// AutoAnalyze：导入素材后自动跑本机分析（镜头、节拍）。桌面版开启，测试里默认关闭。
	AutoAnalyze bool
	agents      agentBook
	anOnce      sync.Once
	analysis    *analyzer
	// Speech 在本机识别人声
	Speech     *speech.Manager
	speechRuns speechJobs
}

type Settings struct {
	SoundMode           string  `json:"soundMode,omitempty"`
	ConfirmMethod       bool    `json:"confirmMethod,omitempty"` // 一次性确认，不写入偏好文件
	EditingSkill        string  `json:"editingSkill,omitempty"`
	PreviewSurround     string  `json:"previewSurround,omitempty"` // 播放器外侧底色，不参与画布和导出
	DialogAutoApply     bool    `json:"dialogAutoApply"`           // 对话改片默认预览，独立于 MCP
	RequirePlanApproval bool    `json:"requirePlanApproval"`       // MCP 提交的剪辑计划需要在界面上点「执行」
	Cursors             int     `json:"cursors"`                   // 1-16
	Pace                float64 `json:"pace"`                      // 1 | 1.5 | 2 | 5
	CursorStyle         string  `json:"cursorStyle"`               // 光标样式 arrow | compact | crosshair
	FollowOff           bool    `json:"followOff,omitempty"`       // 执行时时间线不自动跟随
	ExportDir           string  `json:"exportDir,omitempty"`       // 导出目录，空 = 视频/花花剪辑
	JianyingDir         string  `json:"jianyingDir,omitempty"`     // 剪映草稿目录，空 = 自动发现
	ImageDurUs          int64   `json:"imageDurUs"`                // 图片放进时间线的默认时长
	TransitionDurUs     int64   `json:"transitionDurUs"`           // 默认转场时长
	SnapOff             bool    `json:"snapOff,omitempty"`         // 关闭时间线吸附
	PreviewFiles        string  `json:"previewFiles,omitempty"`    // 预览文件：空 = 读不动的素材才做 | all 全部视频 | off 不做
	PreviewLimitGB      int     `json:"previewLimitGB,omitempty"`  // 预览文件最多占多少 GB，默认 10
	SplashOff           bool    `json:"splashOff,omitempty"`       // 关闭开机动画（宿主也读这个）
	ConfirmCost         float64 `json:"confirmCost"`               // 单次生成超过这么多积分先确认，0 = 不确认
	// MediaCopy：导入时把素材复制一份到 MediaDir\草稿名（默认关 = 直接用原位置的文件，不复制、不移动）
	MediaCopy bool      `json:"mediaCopy,omitempty"`
	MediaDir  string    `json:"mediaDir,omitempty"`  // 复制到哪，空 = 视频\花花剪辑\素材
	Shortcuts Shortcuts `json:"shortcuts,omitempty"` // 改过的快捷键，默认键在界面的 lib/keys.ts
}

func NewEngine(dataDir, version string) (*Engine, error) {
	return newEngine(dataDir, version, false)
}

func newEngine(dataDir, version string, cloudFixture bool) (*Engine, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "projects"), 0o755); err != nil {
		return nil, err
	}
	e := &Engine{
		cloudFixture: cloudFixture,
		DataDir:      dataDir, Version: version,
		FFmpeg:   editing.DiscoverFFmpeg(dataDir),
		Hub:      NewHub(),
		projects: map[string]*Project{},
		hist:     map[string]*history{},
		plans:    map[string]*EditPlan{},
		planRun:  map[string]chan struct{}{},
		planBusy: map[string]string{},
		planFrom: map[string]string{},
		planHold: map[string]bool{},
		Settings: Settings{RequirePlanApproval: true, Cursors: 6, Pace: 2, ConfirmCost: 5},
	}
	e.Sound = newSoundStudio(e)
	e.AI = NewAIHub(e)
	e.initSpeech()
	e.Music = newMusicLib(e)
	e.Skills, e.times = newSkills(dataDir), newMediaTimes()
	e.loadSettings()
	if err := e.loadAll(); err != nil {
		return nil, err
	}
	e.Export = newExporter(e)
	e.loadAgents()
	e.Sound.resume()
	return e, nil
}

func (e *Engine) projectPath(id string) string {
	return filepath.Join(e.DataDir, "projects", id, "project.json")
}

func (e *Engine) ProjectDir(id string) string { return filepath.Join(e.DataDir, "projects", id) }

func (e *Engine) loadAll() error {
	entries, err := os.ReadDir(filepath.Join(e.DataDir, "projects"))
	if err != nil {
		return err
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		b, err := os.ReadFile(e.projectPath(ent.Name()))
		if err != nil {
			continue
		}
		var p Project
		if json.Unmarshal(b, &p) == nil && p.ID != "" {
			e.recoverCompounds(&p)
			e.projects[p.ID] = &p
		}
	}
	return nil
}

func (e *Engine) loadSettings() {
	b, err := os.ReadFile(filepath.Join(e.DataDir, "settings.json"))
	if err == nil {
		if json.Valid(b) {
			// 新默认（6 个光标、2 倍速、超过 5 积分先确认）只给新用户：保存过设置但缺这几项的，仍按当时的默认
			e.Settings.Cursors, e.Settings.Pace, e.Settings.ConfirmCost = 4, 1, 0
			_ = json.Unmarshal(b, &e.Settings)
		} else {
			// 文件坏了（断电、写了一半）：用默认设置照常打开，坏文件留一份
			_ = os.WriteFile(filepath.Join(e.DataDir, "settings.broken.json"), b, 0o644)
		}
	}
	e.normalizeSettings()
}

func (e *Engine) normalizeSettings() {
	switch e.Settings.PreviewSurround {
	case "night", "black", "slate", "pine", "plum", "gray":
	default:
		e.Settings.PreviewSurround = ""
	}
	if v := e.Settings.PreviewFiles; v != "all" && v != "off" {
		e.Settings.PreviewFiles = ""
	}
	if v := e.Settings.PreviewLimitGB; v < 1 || v > 500 {
		e.Settings.PreviewLimitGB = 10
	}
	e.Settings.ConfirmMethod = false
	switch e.Settings.SoundMode {
	case "local", "lx":
	default:
		e.Settings.SoundMode = ""
	}
	if e.Settings.Cursors < 1 {
		e.Settings.Cursors = 1
	}
	if e.Settings.Cursors > 16 {
		e.Settings.Cursors = 16
	}
	switch e.Settings.Pace {
	case 1, 1.5, 2, 5:
	default:
		e.Settings.Pace = 1
	}
	switch e.Settings.CursorStyle {
	case "arrow", "compact", "crosshair":
	default:
		e.Settings.CursorStyle = "arrow"
	}
	if e.Settings.ImageDurUs < Second/2 || e.Settings.ImageDurUs > 60*Second {
		e.Settings.ImageDurUs = 3 * Second
	}
	if e.Settings.TransitionDurUs < Second/10 || e.Settings.TransitionDurUs > 3*Second {
		e.Settings.TransitionDurUs = Second / 2
	}
	defaultImageDur.Store(e.Settings.ImageDurUs)
	defaultTransitionDur.Store(e.Settings.TransitionDurUs)
	if e.Settings.ConfirmCost < 0 {
		e.Settings.ConfirmCost = 0
	}
}

// 剪辑偏好里的默认时长（操作是纯函数，拿不到 Engine，用包级变量传进去）
var defaultImageDur, defaultTransitionDur atomic.Int64

func init() {
	defaultImageDur.Store(3 * Second)
	defaultTransitionDur.Store(Second / 2)
}

func validFPS(f int) bool { return f == 24 || f == 25 || f == 30 || f == 50 || f == 60 }

func (e *Engine) UpdateSettings(s Settings) Settings {
	e.mu.Lock()
	e.Settings = s
	e.normalizeSettings()
	if s.ConfirmMethod && e.Settings.SoundMode != "" && e.Settings.EditingSkill != "" {
		e.methodPromptSent = false
	}
	out := e.Settings
	e.mu.Unlock()
	b, _ := json.MarshalIndent(out, "", "  ")
	// 先写临时文件再换名，写到一半断电也不会弄坏设置；同时保存时按顺序来
	e.settingsFile.Lock()
	path := filepath.Join(e.DataDir, "settings.json")
	if os.WriteFile(path+".tmp", b, 0o644) != nil || os.Rename(path+".tmp", path) != nil {
		_ = os.WriteFile(path, b, 0o644)
	}
	e.settingsFile.Unlock()
	e.Hub.Publish(Event{Type: "settings", Data: out})
	return out
}

func (e *Engine) GetSettings() Settings {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.Settings
}

// DisableLinkage defaults desktop drafts to free placement, preserving a
// per-track explicit opt-in across saves, undo, and compound timelines.
func (e *Engine) DisableLinkage() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fixedTimeline = true
	for _, p := range e.projects {
		fixTrackPositions(p.Tracks)
	}
}
func fixTrackPositions(tracks []*Track) {
	for _, t := range tracks {
		if t.Main {
			t.Free, t.FreeOnly = !t.AutoJoin, !t.AutoJoin
		}
		for _, c := range t.Clips {
			if c.Compound != nil {
				fixTrackPositions(c.Compound.Tracks)
			}
		}
	}
}
func (e *Engine) saveLocked(p *Project) error {
	if e.fixedTimeline {
		fixTrackPositions(p.Tracks)
	}
	if e.planHold[p.ID] {
		return nil // 计划执行到一半：崩溃或断电后重新打开，看到的仍是执行前的草稿
	}
	dir := e.ProjectDir(p.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := e.projectPath(p.ID) + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync() // 先确保内容写到磁盘再改名，断电也不会留下空文件
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	e.keepCompounds(p)
	return os.Rename(tmp, e.projectPath(p.ID))
}

func snapshot(p *Project) []byte {
	b, _ := json.Marshal(p)
	return b
}

func restore(b []byte) *Project {
	var p Project
	_ = json.Unmarshal(b, &p)
	return &p
}

// ---------- 草稿 ----------

func (e *Engine) ListProjects() []ProjectSummary {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]ProjectSummary, 0, len(e.projects))
	for _, p := range e.projects {
		out = append(out, p.Summary())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

func (e *Engine) CreateProject(name, ratio string) (*Project, error) {
	return e.CreateProjectWith(ProjectOptions{Name: name, Ratio: ratio})
}

// ProjectOptions 是新建向导收集的信息。
type ProjectOptions struct {
	Name      string `json:"name"`
	Ratio     string `json:"ratio"`
	ShortSide int    `json:"shortSide,omitempty"` // 720 | 1080 | 1440 | 2160
	FPS       int    `json:"fps,omitempty"`
	Script    string `json:"script,omitempty"`
	Template  string `json:"template,omitempty"`
}

func (e *Engine) CreateProjectWith(o ProjectOptions) (*Project, error) {
	p := NewProject(strings.TrimSpace(o.Name), o.Ratio)
	if o.ShortSide > 0 && p.Ratio != RatioOriginal {
		p.Ratio, p.Width, p.Height = dimsForRatioShort(p.Ratio, o.ShortSide)
	}
	if validFPS(o.FPS) {
		p.FPS = o.FPS
	}
	p.Script = strings.TrimSpace(o.Script)
	if _, ok := Templates[o.Template]; ok {
		p.Template = o.Template
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.projects[p.ID] = p
	if err := e.saveLocked(p); err != nil {
		return nil, err
	}
	e.Hub.Publish(Event{Type: "projects.changed"})
	return cloneProject(p), nil
}

// CopyProject snapshots a complete timeline. Media remain references to the
// same source files; histories, tasks and chat belong to the new ID.
func (e *Engine) CopyProject(id string) (*Project, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	source := e.projects[id]
	if source == nil {
		return nil, errors.New("草稿不存在")
	}
	if err := e.planBusyLocked(id); err != nil {
		return nil, err
	}
	p := cloneProject(source)
	p.Name = source.Name + " · 副本"
	p.ID, p.Rev, p.AppliedTasks = newID("p"), 0, nil
	p.CreatedAt = time.Now()
	p.UpdatedAt = p.CreatedAt
	if err := e.saveLocked(p); err != nil {
		return nil, err
	}
	e.projects[p.ID] = p
	e.Hub.Publish(Event{Type: "projects.changed"})
	return cloneProject(p), nil
}

func cloneProject(p *Project) *Project { return restore(snapshot(p)) }

// GetProject 返回副本；id 为空时返回当前活动草稿。
func (e *Engine) GetProject(id string) (*Project, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if id == "" {
		id = e.active
	}
	p, ok := e.projects[id]
	if !ok {
		return nil, errors.New("草稿不存在（先在花花剪辑中打开一个草稿，或传 projectId）")
	}
	return cloneProject(p), nil
}

func (e *Engine) DeleteProject(id string) error {
	if e.Active() == id {
		e.StopPlayJobs("")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.projects[id]; !ok {
		return errors.New("草稿不存在")
	}
	if err := e.planBusyLocked(id); err != nil {
		return err
	}
	go e.dropAgents(id)  // 还没执行的任务退回积分
	go e.Sound.wakeAll() // 正在生成的声音改存本机库
	delete(e.projects, id)
	e.dropStreamsLocked(id)
	delete(e.hist, id)
	if e.active == id {
		e.active = ""
	}
	// 只移入回收目录，不删除用户原始素材
	trash := filepath.Join(e.DataDir, "trash", fmt.Sprintf("%s-%d", id, time.Now().Unix()))
	_ = os.MkdirAll(filepath.Dir(trash), 0o755)
	_ = os.Rename(e.ProjectDir(id), trash)
	e.Hub.Publish(Event{Type: "projects.changed"})
	return nil
}

func (e *Engine) SetActive(id string) error {
	if id != "" {
		go e.StopPlayJobs(id) // 换了草稿，上一份的预览文件不接着做
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if id != "" {
		if _, ok := e.projects[id]; !ok {
			return errors.New("草稿不存在")
		}
	}
	e.active = id
	e.Hub.Publish(Event{Type: "active", ProjectID: id})
	return nil
}

func (e *Engine) Active() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.active
}

func (e *Engine) resolveID(id string) string {
	if id == "" {
		return e.active
	}
	return id
}

// ---------- 编辑 ----------

// Do 原子地执行一组操作：任何一步失败则整组回滚。成功后作为一个撤销步骤入栈并广播。
func (e *Engine) Do(projectID string, actor Actor, label string, ops []Op) (*Project, []*OpResult, error) {
	return e.DoExpected(projectID, actor, label, ops, nil)
}

type RevisionConflict struct{ Rev int64 }

func (c *RevisionConflict) Error() string {
	return fmt.Sprintf("工程已更新，当前版本 %d", c.Rev)
}

// DoExpected 在同一把锁内检查版本并提交，nil 保留旧调用行为。
func (e *Engine) DoExpected(projectID string, actor Actor, label string, ops []Op, expectedRev *int64) (*Project, []*OpResult, error) {
	e.hearFirst(context.Background(), projectID, ops, hearWait)
	ops, err := e.measureAll(context.Background(), projectID, ops)
	if err != nil {
		return nil, nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if expectedRev == nil {
		projectID = e.resolveID(projectID) // 等待期间当前草稿可能切换
	}
	if err := e.guardEditLocked(projectID, actor); err != nil {
		return nil, nil, err
	}
	if expectedRev != nil {
		if projectID == "" {
			return nil, nil, errors.New("版本校验需要明确的工程 ID")
		}
		if p := e.projects[projectID]; p != nil && p.Rev != *expectedRev {
			return nil, nil, &RevisionConflict{Rev: p.Rev}
		}
	}
	return e.doLocked(projectID, actor, label, ops, true)
}

func (e *Engine) doLocked(projectID string, actor Actor, label string, ops []Op, pushHistory bool) (*Project, []*OpResult, error) {
	projectID = e.resolveID(projectID)
	p, ok := e.projects[projectID]
	if !ok {
		return nil, nil, errors.New("草稿不存在（先在花花剪辑中打开一个草稿，或传 projectId）")
	}
	if len(ops) == 0 {
		return cloneProject(p), nil, nil
	}
	before := snapshot(p)
	work := restore(before)
	results, err := applyOperations(work, ops, nil)
	if err != nil {
		return nil, nil, err
	}
	return e.commitOperations(p, work, before, actor, label, ops, results, pushHistory)
}

func applyOperations(work *Project, ops []Op, progress func(int, Op, *OpResult) error) ([]*OpResult, error) {
	results := make([]*OpResult, 0, len(ops))
	seen := make(map[string]bool)
	for i, op := range ops {
		r, err := Apply(work, op)
		if err != nil {
			return nil, fmt.Errorf("第 %d 步 %s 失败: %w", i+1, op.Type, err)
		}
		if op.Type == "place_sfx" {
			_, _, c := work.scoped(op.Args).FindClip(r.ClipIDs[0])
			id := c.SFXMeta.EventID
			if id != "" && seen[id] {
				return nil, fmt.Errorf("第 %d 步音效事件重复: %s", i+1, id)
			}
			seen[id] = true
		}
		results = append(results, r)
		if progress != nil {
			if err := progress(i, op, r); err != nil {
				return nil, err
			}
		}
	}
	return results, nil
}

func (e *Engine) awaitBatch(ctx context.Context, plan *EditPlan) error {
	for {
		e.mu.Lock()
		stopped, paused, wake := plan.stopped, plan.paused, plan.wake
		e.mu.Unlock()
		if stopped {
			return context.Canceled
		}
		if !paused {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}

func (e *Engine) streamEdits(ctx context.Context, p *Project, actor Actor, label string, ops []Op, task, digest string) (*Project, []*OpResult, error) {
	e.hearFirst(ctx, p.ID, ops, hearWait)
	ops, err := e.measureAll(ctx, p.ID, ops)
	if err != nil {
		return nil, nil, err
	}
	e.mu.Lock()
	err = e.planBusyLocked(p.ID)
	e.mu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	before := snapshot(p)
	work := restore(before)
	if task != "" {
		if work.AppliedTasks == nil {
			work.AppliedTasks = map[string]string{}
		}
		work.AppliedTasks[task] = digest
	}
	settings := e.GetSettings()
	delay := max(120*time.Millisecond, time.Duration(float64(180*time.Millisecond)/max(1, settings.Pace)))
	visible := e.Hub.Count() > 0
	batch := newID("batch")
	var control *EditPlan
	if visible {
		control = &EditPlan{hurry: newHurry(), ID: batch, ProjectID: p.ID, Title: label, Source: actor.Name, Status: "running", CreatedAt: time.Now(), Cursors: settings.Cursors, Pace: settings.Pace}
		if control.Title == "" {
			control.Title = "批量剪辑"
		}
		for _, op := range ops {
			control.Steps = append(control.Steps, &PlanStep{Op: op, Label: op.Type, Status: "waiting"})
		}
		nameCrew(p, control.Steps)
		e.mu.Lock()
		e.plans[batch] = control
		e.mu.Unlock()
	}
	// A successful commit sends project.changed. Every other exit must
	// explicitly withdraw the tentative overlay, including revision conflicts.
	committed := false
	defer func() {
		if visible {
			e.mu.Lock()
			now := time.Now()
			control.DoneAt = &now
			if committed {
				control.Status = "done"
			} else {
				control.Status = "stopped"
				control.Error = "未写入，已撤回临时预览"
				if control.stopped {
					control.Error = planStopped
				}
			}
			e.mu.Unlock()
		}
		if visible && !committed {
			e.Hub.Publish(Event{Type: "mcp.cancel", ProjectID: p.ID, Data: batch})
		}
		if visible {
			e.publishPlan(batch, p.ID)
		}
	}()
	shown := restore(before)
	results, err := applyOperations(work, ops, func(i int, op Op, r *OpResult) error {
		if !visible || ctx.Err() != nil {
			return ctx.Err()
		}
		e.mu.Lock()
		current := e.projects[p.ID]
		if current == nil {
			e.mu.Unlock()
			return errors.New("草稿已删除")
		}
		rev := current.Rev
		e.mu.Unlock()
		if rev != p.Rev {
			return &RevisionConflict{Rev: rev}
		}
		actor.Cursor = i % max(1, settings.Cursors)
		if err := e.awaitBatch(ctx, control); err != nil {
			return err
		}
		e.setStep(batch, i, func(s *PlanStep) { s.Status = "done"; s.Cursor = actor.Cursor })

		e.Hub.Publish(Event{
			Type: "mcp.step", ProjectID: p.ID, Actor: &actor,
			Data:  map[string]any{"batch": batch, "patch": trackDelta(p, work), "index": i + 1, "total": len(ops), "crew": crewFor(shown, work, op, r)},
			Label: fmt.Sprintf("%s · %d/%d", op.Type, i+1, len(ops)), Ops: []Op{op}, Results: []*OpResult{r},
		})
		shown = restore(snapshot(work))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-control.hurry.ch: // 用户点了「立即完成」：不再演示
			return e.awaitBatch(ctx, control)
		case <-time.After(delay):
			return e.awaitBatch(ctx, control)
		}
	})
	if err != nil {
		return nil, nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	current := e.projects[p.ID]
	if current == nil {
		return nil, nil, errors.New("草稿已删除")
	}
	if current.Rev != p.Rev {
		return nil, nil, &RevisionConflict{Rev: current.Rev}
	}
	if visible && (control.stopped || control.paused) {
		return nil, nil, context.Canceled
	}
	if err := e.planBusyLocked(p.ID); err != nil {
		return nil, nil, err
	}
	saved, results, err := e.commitOperations(current, work, before, actor, label, ops, results, true)
	if visible && err == nil {
		h := e.histFor(p.ID)
		h.ids[len(h.ids)-1] = batch
	}
	committed = err == nil
	return saved, results, err
}

func (e *Engine) commitOperations(p, work *Project, before []byte, actor Actor, label string, ops []Op, results []*OpResult, pushHistory bool) (*Project, []*OpResult, error) {
	projectID := p.ID
	if pushHistory {
		for _, op := range ops {
			if voiceEdit(op) {
				cutVoice(work, p, nil)
				break
			}
		}
	}
	work.Rev = p.Rev + 1
	work.UpdatedAt = time.Now()
	if err := e.saveLocked(work); err != nil {
		return nil, nil, err
	}
	e.projects[projectID] = work
	e.mediaMoved(p, work)
	if pushHistory {
		if label == "" {
			label = ops[0].Type
		}
		e.histFor(projectID).pushUndo(before, label, "")
	}
	e.Hub.Publish(Event{Type: "project.changed", ProjectID: projectID, Rev: work.Rev, Actor: &actor, Label: label, Ops: ops, Results: results})
	return cloneProject(work), results, nil
}

func (e *Engine) histFor(id string) *history {
	h, ok := e.hist[id]
	if !ok {
		h = &history{}
		e.hist[id] = h
	}
	return h
}

func (e *Engine) Undo(projectID string, actor Actor) (*Project, string, error) {
	return e.stepHistory(projectID, actor, true)
}

func (e *Engine) Redo(projectID string, actor Actor) (*Project, string, error) {
	return e.stepHistory(projectID, actor, false)
}

func (e *Engine) stepHistory(projectID string, actor Actor, undo bool, expected ...int64) (*Project, string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	projectID = e.resolveID(projectID)
	p, ok := e.projects[projectID]
	if !ok {
		return nil, "", errors.New("草稿不存在")
	}
	if busy := e.planBusy[projectID]; busy != "" {
		title := ""
		if bp := e.plans[busy]; bp != nil {
			title = "「" + bp.Title + "」"
		}
		return nil, "", fmt.Errorf("AI 正在执行%s，先暂停或停止它再撤销 / 重做", title)
	}
	if len(expected) > 0 && p.Rev != expected[0] {
		return nil, "", &RevisionConflict{Rev: p.Rev}
	}
	h := e.histFor(projectID)
	var target []byte
	var label string
	if undo {
		if len(h.undo) == 0 {
			return nil, "", errors.New("没有可撤销的操作")
		}
		for len(h.ids) < len(h.labels) {
			h.ids = append(h.ids, "")
		}
		var id string
		target, h.undo = h.undo[len(h.undo)-1], h.undo[:len(h.undo)-1]
		label, h.labels = h.labels[len(h.labels)-1], h.labels[:len(h.labels)-1]
		id, h.ids = popStr(h.ids)
		h.redo = append(h.redo, snapshot(p))
		h.redoL = append(h.redoL, label)
		h.redoI = append(h.redoI, id)
		e.markPlanUndone(id, true)
	} else {
		if len(h.redo) == 0 {
			return nil, "", errors.New("没有可重做的操作")
		}
		for len(h.redoI) < len(h.redoL) {
			h.redoI = append(h.redoI, "")
		}
		var id string
		target, h.redo = h.redo[len(h.redo)-1], h.redo[:len(h.redo)-1]
		label, h.redoL = h.redoL[len(h.redoL)-1], h.redoL[:len(h.redoL)-1]
		id, h.redoI = popStr(h.redoI)
		h.undo = append(h.undo, snapshot(p))
		h.labels = append(h.labels, label)
		for len(h.ids) < len(h.labels)-1 {
			h.ids = append(h.ids, "")
		}
		h.ids = append(h.ids, id)
		e.markPlanUndone(id, false)
	}
	np := restore(target)
	h.keepImports(np)
	np.Rev = p.Rev + 1
	np.UpdatedAt = time.Now()
	e.projects[projectID] = np
	if err := e.saveLocked(np); err != nil {
		return nil, "", err
	}
	e.mediaMoved(p, np)
	kind := "redo"
	if undo {
		kind = "undo"
	}
	e.Hub.Publish(Event{Type: "project.changed", ProjectID: projectID, Rev: np.Rev, Actor: &actor, Label: kind + ":" + label})
	return cloneProject(np), label, nil
}

func (e *Engine) HistoryInfo(projectID string) map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	h := e.histFor(e.resolveID(projectID))
	last := func(s []string) string {
		if len(s) == 0 {
			return ""
		}
		return s[len(s)-1]
	}
	// undoPlanId：撤销栈顶是哪个计划（整轮撤销只能撤它）
	return map[string]any{"canUndo": len(h.undo) > 0, "canRedo": len(h.redo) > 0, "undoLabel": last(h.labels), "redoLabel": last(h.redoL), "undoPlanId": last(h.ids)}
}

// AddMedia 把已探测好的素材登记到草稿（不进时间线）。
func (e *Engine) AddMedia(projectID string, actor Actor, items []*Media, folders ...string) (*Project, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	projectID = e.resolveID(projectID)
	e.awaitPlanLocked(projectID) // 素材已经准备好了，等计划结束再登记，恢复时才不会丢
	return e.addMediaLocked(projectID, actor, items, folders)
}

func (e *Engine) addMediaLocked(projectID string, actor Actor, items []*Media, folders []string) (*Project, error) {
	p, ok := e.projects[projectID]
	if !ok {
		return nil, errors.New("草稿不存在")
	}
	for _, m := range items {
		if err := e.persistMusicCache(projectID, m); err != nil {
			return nil, fmt.Errorf("保存音乐库素材失败: %w", err)
		}
	}
	mark := importMark{rev: p.Rev + 1, folders: folders}
	for _, m := range items {
		dup := false
		for _, ex := range p.Media {
			if ex.Path == m.Path {
				dup = true
				m.ID, m.known = ex.ID, true
				if m.renewed = m.replaces(ex); m.renewed {
					ex.takeFile(m)
					ex.Edition++
					if h := e.histFor(projectID); h.files == nil {
						h.files = map[string]Media{ex.ID: *ex}
					} else {
						h.files[ex.ID] = *ex
					}
				}
				if m.Stamp != "" {
					ex.Stamp = m.Stamp
				}
				if m.MadeAt > 0 && (m.renewed || ex.MadeAt == 0) {
					ex.MadeAt, ex.MadeByMod = m.MadeAt, m.MadeByMod
				}
				// 旧草稿里竖拍素材的宽高可能记反了：重新导入时改正素材，画布不动
				if m.Width > 0 && m.Height > 0 {
					ex.Width, ex.Height = m.Width, m.Height
				}
				// 早先单独导入过的文件，随文件夹再导一次就归到文件夹里；已经分好组的不动，也不建空文件夹
				if ex.Folder == "" {
					ex.Folder = m.Folder
				}
				m.Folder = ex.Folder
				break
			}
		}
		if !dup {
			if m.AddedAt == 0 {
				m.AddedAt = time.Now().UnixMilli()
			}
			p.Media = append(p.Media, m)
			cp := *m
			mark.media = append(mark.media, &cp)
		}
		if m.Folder != "" {
			ensureFolder(p, m.Folder)
		}
		adoptCanvas(p, m)
	}
	for _, f := range folders {
		ensureFolder(p, f)
	}
	p.Rev++
	p.UpdatedAt = time.Now()
	if err := e.saveLocked(p); err != nil {
		return nil, err
	}
	if h := e.histFor(projectID); len(h.undo)+len(h.redo) > 0 {
		h.imports = append(h.imports, mark)
	}
	e.Hub.Publish(Event{Type: "project.changed", ProjectID: projectID, Rev: p.Rev, Actor: &actor, Label: "import_media"})
	if e.Hub.Count() > 0 { // 边剪边导入时，界面不用整份重读就能接上后面的几段
		patch := trackDelta(p, p)
		patch.Base, patch.Bin = p.Rev-1, &binPatch{Media: p.Media, Folders: p.Folders, Width: p.Width, Height: p.Height}
		e.Hub.Publish(Event{Type: "plan.patch", ProjectID: projectID, Rev: p.Rev, Data: patch})
	}
	return cloneProject(p), nil
}

func (e *Engine) SetCover(projectID, cover string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p, ok := e.projects[projectID]; ok && p.Cover == "" {
		p.Cover = cover
		_ = e.saveLocked(p)
	}
}
