package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 会看画面的多轮 Agent。模型在云端，工具在本机执行；改动只排进草案，用户点「执行」才写时间线。
// 一次任务的每个阶段都落盘：重新打开软件能接着排，也能把没完成的积分退回去。
// 不限制轮数、看图张数和总时长；用户随时可以停。

const (
	agentPlanning    = "planning"    // 正在规划
	agentInterrupted = "interrupted" // 规划中断：可继续或放弃
	agentWaiting     = "waiting"     // 等待确认
	agentRunning     = "running"     // 正在执行
	agentDone        = "done"        // 剪辑已完成
	agentStopped     = "stopped"     // 剪辑已停止，时间线已恢复
	agentAnswered    = "answered"    // 只回答了问题，没有计划
	agentFailed      = "failed"      // 规划没有完成
	agentCancelled   = "cancelled"   // 用户放弃
)

// AgentActivity 是对话里的一行过程。Look 大于 0 时带缩略图。
type AgentActivity struct {
	At    int64   `json:"at"`
	Kind  string  `json:"kind"` // text 回复 | look 看画面 | read 读内容 | edit 排改动 | plan 提交
	Tool  string  `json:"tool,omitempty"`
	Text  string  `json:"text"`
	Look  int     `json:"look,omitempty"` // GET /api/cut/agent/runs/{id}/looks/{look}
	Media string  `json:"mediaId,omitempty"`
	AtUs  *int64  `json:"atUs,omitempty"`
	Error bool    `json:"error,omitempty"`
	Times []int64 `json:"timesUs,omitempty"`
}

// AgentRun 是界面看到的一次任务。
type AgentRun struct {
	ID          string          `json:"id"` // 任务编号
	ProjectID   string          `json:"projectId"`
	Skill       string          `json:"skill"`
	Instruction string          `json:"instruction"`
	Selection   []string        `json:"selection,omitempty"` // 发送时选中的片段
	Status      string          `json:"status"`
	Doing       string          `json:"doing,omitempty"` // 此刻在做什么
	Typing      string          `json:"typing,omitempty"`
	Reply       string          `json:"reply,omitempty"`
	Error       string          `json:"error,omitempty"`
	Notice      string          `json:"notice,omitempty"`
	Turn        int             `json:"turn"`
	Looks       int             `json:"looks"`
	Staged      int             `json:"stagedSteps"`
	Retries     int             `json:"retries,omitempty"` // 同一步连续重试了几次
	PlanID      string          `json:"planId,omitempty"`
	Activity    []AgentActivity `json:"activity"`
	// Billing：held 冻结中 | charged 已结算 | returned 已退回 | returning、charging 正在和云端核对
	Billing   string    `json:"billing"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type agentShot struct {
	N     int    `json:"n"`
	MIME  string `json:"mime"`
	Media string `json:"mediaId,omitempty"`
}
type agentReply struct {
	Call  string      `json:"callId"`
	Text  string      `json:"text"`
	Shots []agentShot `json:"shots,omitempty"`
}
type agentRound struct {
	Text    string             `json:"text,omitempty"`
	Calls   []cutjob.AgentCall `json:"calls,omitempty"`
	Results []agentReply       `json:"results,omitempty"`
	Note    string             `json:"note,omitempty"`
}
type agentSettle struct {
	Action string `json:"action"` // apply | cancel
	Reason string `json:"reason,omitempty"`
	Rev    int64  `json:"revision,omitempty"`
}

// agentSession 是落盘的完整记录。mu 保护全部字段；持有 mu 时不能再取 e.mu。
type agentSession struct {
	AgentRun
	Owner    string            `json:"owner"`
	Input    cutjob.Input      `json:"input"`
	Base     string            `json:"base"` // 开始规划时时间线的指纹
	Seq      int               `json:"seq"`  // 正在进行的轮次
	Overview *agentReply       `json:"overview,omitempty"`
	Earlier  string            `json:"earlier,omitempty"`
	Rounds   []agentRound      `json:"rounds,omitempty"`
	Draft    json.RawMessage   `json:"draft,omitempty"` // 排过改动的副本
	IDs      map[string]string `json:"ids,omitempty"`   // 草案编号 → 计划里的引用
	Steps    []*PlanStep       `json:"steps,omitempty"`
	Plan     *EditPlan         `json:"plan,omitempty"`
	Digest   string            `json:"digest,omitempty"`
	Settle   *agentSettle      `json:"settle,omitempty"`
	Nudged   bool              `json:"nudged,omitempty"`
	Failed   string            `json:"failed,omitempty"` // 最近一次失败的工具、参数和错误
	KeepText int               `json:"keepText,omitempty"`
	KeepPics int               `json:"keepPics,omitempty"`
	// Squeeze：模型嫌图片太多或太大时逐级收紧，见 squeezePictures
	Squeeze int `json:"squeeze,omitempty"`

	mu       sync.Mutex
	cancel   context.CancelFunc
	work     *Project
	settling bool
	lastPush time.Time
	takes    map[string]map[string]any // 检查过的重拍，只在这次打开期间有效
}

type agentBook struct {
	mu       sync.Mutex
	runs     map[string]*agentSession
	starting map[string]string // 草稿 → 正在开始的任务；两个窗口同时发送时只让一个开始
}

func (e *Engine) agentDir(pid string) string { return filepath.Join(e.ProjectDir(pid), "agent") }
func (e *Engine) lookFile(pid, task string, n int) string {
	return filepath.Join(e.agentDir(pid), fmt.Sprintf("%s-%d.img", task, n))
}

func (e *Engine) agentSession(id string) *agentSession {
	e.agents.mu.Lock()
	defer e.agents.mu.Unlock()
	return e.agents.runs[id]
}

func (e *Engine) agentSessions(pid string) []*agentSession {
	e.agents.mu.Lock()
	defer e.agents.mu.Unlock()
	var out []*agentSession
	for _, s := range e.agents.runs {
		if s.ProjectID == pid {
			out = append(out, s)
		}
	}
	return out
}

func (s *agentSession) viewLocked() *AgentRun {
	v := s.AgentRun
	v.Activity = slices.Clone(s.Activity)
	if v.Activity == nil {
		v.Activity = []AgentActivity{}
	}
	v.Staged = len(s.Steps)
	switch {
	case s.Settle == nil:
		if v.Billing == "" {
			v.Billing = "held"
		}
	case v.Billing == "charged" || v.Billing == "returned":
	case s.Settle.Action == "apply":
		v.Billing = "charging"
	default:
		v.Billing = "returning"
	}
	return &v
}

func (e *Engine) pushAgent(s *agentSession) {
	s.mu.Lock()
	v := s.viewLocked()
	s.lastPush = time.Now()
	s.mu.Unlock()
	e.Hub.Publish(Event{Type: "agent", ProjectID: v.ProjectID, Data: v})
}

// saveAgentLocked 先写临时文件再改名，断电也不会留下半份记录。
func (e *Engine) saveAgentLocked(s *agentSession) error {
	s.UpdatedAt = time.Now()
	if s.work != nil {
		s.Draft = snapshot(s.work)
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err := os.Stat(e.ProjectDir(s.ProjectID)); err != nil {
		return err // 草稿已删除，不要把目录建回来
	}
	dir := e.agentDir(s.ProjectID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, s.ID+".json")
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	// Windows may deny replacement for an instant while the UI or an
	// antivirus scanner has the prior state open. Preserve atomic replacement
	// and the existing file even if every attempt fails.
	for retry := 0; ; retry++ {
		err := os.Rename(path+".tmp", path)
		if err == nil || runtime.GOOS != "windows" || retry == 6 || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(time.Millisecond * (4 << retry))
	}
}

func (e *Engine) updateAgent(s *agentSession, fn func()) {
	unlock := holdLock(&s.mu)
	defer unlock()
	fn()
	_ = e.saveAgentLocked(s)
	unlock()
	e.pushAgent(s)
}

func (s *agentSession) active() bool {
	return s.Status == agentPlanning || s.Status == agentInterrupted || s.Status == agentWaiting || s.Status == agentRunning
}

// ---------- 开始 ----------

var errAgentGone = errors.New("任务不存在")
var errAgentBusy = errors.New("这个项目已有任务在进行，请等它完成或先停止")

// StartAgent 用一个已经确认并冻结积分的任务开始规划。重复调用返回同一个任务，不会开始两次。
func (e *Engine) StartAgent(ctx context.Context, task string, turn agentTurn) (*AgentRun, error) {
	if task == "" || !agentTaskID(task) {
		return nil, errors.New("任务编号无效")
	}
	if s := e.agentSession(task); s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.viewLocked(), nil
	}
	turn.Multi = true
	var s *agentSession
	release, err := e.claimAgent(turn.Project, task)
	if err == nil {
		defer release() // 等任务登记成「正在规划」再放开
		s, err = e.newAgent(ctx, task, turn)
	}
	if err != nil {
		// 积分已经冻结，但这里开始不了：立刻退回
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_ = e.AI.agentPost(ctx, turn.Owner, "/task-cancel", map[string]string{"taskId": task, "reason": "failed"}, nil, nil)
			e.AI.invalidateBalance()
		}()
		return nil, err
	}
	e.agents.mu.Lock()
	if old := e.agents.runs[task]; old != nil {
		e.agents.mu.Unlock()
		old.mu.Lock()
		defer old.mu.Unlock()
		return old.viewLocked(), nil
	}
	if e.agents.runs == nil {
		e.agents.runs = map[string]*agentSession{}
	}
	e.agents.runs[task] = s
	e.agents.mu.Unlock()
	e.resumeAgent(s)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewLocked(), nil
}

func (e *Engine) claimAgent(pid, task string) (func(), error) {
	e.agents.mu.Lock()
	defer e.agents.mu.Unlock()
	if by := e.agents.starting[pid]; by != "" && by != task {
		return nil, errAgentBusy
	}
	if e.agents.starting == nil {
		e.agents.starting = map[string]string{}
	}
	e.agents.starting[pid] = task
	return func() {
		e.agents.mu.Lock()
		defer e.agents.mu.Unlock()
		if e.agents.starting[pid] == task {
			delete(e.agents.starting, pid)
		}
	}, nil
}

func agentTaskID(id string) bool {
	return len(id) <= 128 && !strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	})
}

func (e *Engine) newAgent(ctx context.Context, task string, turn agentTurn) (*agentSession, error) {
	plan, err := e.AI.turnPlan(&turn)
	if err != nil {
		return nil, err
	}
	if plan.FeatureID != "cut.agent" {
		return nil, errors.New("请选择剪辑 Agent")
	}
	p, err := e.GetProject(turn.Project)
	if err != nil {
		return nil, err
	}
	for _, old := range e.agentSessions(p.ID) {
		old.mu.Lock()
		status := old.Status
		old.mu.Unlock()
		if status == agentPlanning || status == agentRunning {
			return nil, errAgentBusy
		}
	}
	e.mu.Lock()
	err = e.planBusyLocked(p.ID)
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var features []string
	for _, rate := range plan.Rates {
		features = append(features, rate.FeatureID)
	}
	in, err := e.turnInput(ctx, p, features, &turn)
	if err != nil {
		return nil, err
	}
	// 之前没执行的计划作废并退回，免得误点
	for _, old := range e.agentSessions(p.ID) {
		old.mu.Lock()
		open := old.active()
		old.mu.Unlock()
		if open {
			_ = e.StopAgent(old.ID)
		}
	}
	now := time.Now()
	s := &agentSession{AgentRun: AgentRun{ID: task, ProjectID: p.ID, Skill: firstNonEmpty(plan.PlanName, plan.Name), Instruction: turn.Instruction, Selection: turn.Selected, Status: agentInterrupted, CreatedAt: now, UpdatedAt: now},
		Owner: turn.Owner, Input: in, Base: timelineHash(p), Seq: 1, IDs: map[string]string{}, work: p}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := e.saveAgentLocked(s); err != nil {
		return nil, errors.New("任务记录保存失败，请检查磁盘空间")
	}
	return s, nil
}

func (e *Engine) resumeAgent(s *agentSession) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.Status != agentInterrupted {
		s.mu.Unlock()
		cancel()
		return
	}
	s.Status, s.Error, s.cancel, s.Doing = agentPlanning, "", cancel, "正在看草稿"
	if s.work == nil && len(s.Draft) > 0 {
		s.work = restore(s.Draft)
	}
	_ = e.saveAgentLocked(s)
	s.mu.Unlock()
	e.pushAgent(s)
	go func() {
		defer cancel()
		e.runAgent(ctx, s)
	}()
}

// ContinueAgent 接着中断的地方排。同一轮已经有回答时，云端直接给出存下的结果，不会再调用模型。
func (e *Engine) ContinueAgent(id string) error {
	s := e.agentSession(id)
	if s == nil {
		return errAgentGone
	}
	s.mu.Lock()
	ok := s.Status == agentInterrupted
	s.mu.Unlock()
	if !ok {
		return errors.New("这个任务没有中断")
	}
	e.resumeAgent(s)
	return nil
}

// StopAgent 在任何阶段停下：规划中直接结束，等待确认时放弃计划，执行中停止并恢复时间线。都会退回积分。
func (e *Engine) StopAgent(id string) error {
	s := e.agentSession(id)
	if s == nil {
		return errAgentGone
	}
	s.mu.Lock()
	status, plan, cancel := s.Status, s.PlanID, s.cancel
	switch status {
	case agentPlanning, agentInterrupted:
		s.endLocked(agentCancelled, "已停止规划，草稿没有改动")
		s.Settle = &agentSettle{Action: "cancel"}
		_ = e.saveAgentLocked(s)
	}
	s.mu.Unlock()
	switch status {
	case agentPlanning, agentInterrupted:
		if cancel != nil {
			cancel()
		}
		e.pushAgent(s)
		e.settleAgent(s)
		return nil
	case agentWaiting:
		return e.DiscardPlan(plan)
	case agentRunning:
		return e.StopPlan(plan)
	}
	return errors.New("任务已经结束")
}

func (s *agentSession) endLocked(status, msg string) {
	s.Status, s.Error, s.Doing, s.Typing, s.cancel = status, msg, "", "", nil
}

// failAgent 结束规划。reason 为空表示云端已经结束了任务，不需要再取消。
func (e *Engine) failAgent(s *agentSession, status, reason, msg string) {
	settle := false
	e.updateAgent(s, func() {
		if s.Status != agentPlanning {
			return
		}
		s.endLocked(status, msg)
		if s.Settle == nil {
			s.Settle, settle = &agentSettle{Action: "cancel", Reason: reason}, true
		}
	})
	if settle {
		e.settleAgent(s)
	}
}

const agentHeldNote = "积分还冻结着，可以继续，也可以放弃并退回。"

// interruptText 说清楚为什么停下，以及用户要做什么。
func interruptText(err error) string {
	const same = "草稿没有改动。"
	var g *gatewayError
	errors.As(err, &g)
	switch {
	case errors.Is(err, ErrNeedLogin):
		return "登录过期了，" + same + "请重新登录后继续。"
	case errors.Is(err, errCloudOffline):
		return "连不上服务器，" + same + "请检查网络。"
	case errors.Is(err, errCloudBroken):
		return "和服务器的连接断了，" + same
	case errors.Is(err, errAgentTooLong):
		return "素材和过程太长，超出这个模型能读的长度，" + same + "可以放弃后换一个 Skill，或者把要求拆成几次。"
	case g != nil:
		switch g.Code {
		case "agent_invalid_stream":
			return "模型回答到一半断了，" + same
		case "agent_empty_body":
			return "模型这次没有回答，" + same
		case "agent_invalid_tool", "agent_invalid_response":
			return "模型这次的回答不完整，" + same
		case "agent_turn_running":
			return "上一次请求还没有结束，" + same + "请过几分钟再继续。"
		case "agent_other_account":
			return "当前登录的不是发起这个任务的账号，" + same + "请切换回去再继续。"
		}
		if g.Status >= 500 {
			return "模型服务暂时用不了，" + same + "请稍后再继续。"
		}
	}
	return strings.TrimRight(err.Error(), "。") + "。" + same
}

func (e *Engine) interruptAgent(s *agentSession, msg string) {
	e.updateAgent(s, func() {
		if s.Status == agentPlanning {
			s.endLocked(agentInterrupted, msg+agentHeldNote)
		}
	})
}

// ---------- 循环 ----------

var agentAbilities = cutjob.AgentToolNames()

// agentTools 只报云端认识的工具：旧云端看到成片 Skill 的工具会拒绝整个请求。
func (h *AIHub) agentTools() []string {
	h.mu.Lock()
	known := h.catalog != nil && h.catalog.AgentToolset >= cutjob.AgentToolset
	h.mu.Unlock()
	if known {
		return agentAbilities
	}
	return slices.DeleteFunc(slices.Clone(agentAbilities), func(name string) bool {
		t, _ := cutjob.FindTool(name)
		return t.Film
	})
}

func (e *Engine) runAgent(ctx context.Context, s *agentSession) {
	if msg := e.agentStale(s); msg != "" {
		e.failAgent(s, agentStopped, "stale", msg)
		return
	}
	if s.Seq == 1 && s.Overview == nil {
		e.prepareOverview(ctx, s)
	}
	for {
		// 上一轮的工具还没做完（例如中途关了软件），先补完
		if done := e.runTools(ctx, s); done || ctx.Err() != nil {
			return
		}
		if msg := e.agentStale(s); msg != "" {
			e.failAgent(s, agentStopped, "stale", msg)
			return
		}
		turn, err := e.askAgent(ctx, s)
		if ctx.Err() != nil {
			return // 已经由停止操作收尾
		}
		if err != nil {
			e.agentTurnFailed(s, err)
			return
		}
		finished := false
		e.updateAgent(s, func() {
			if s.Status != agentPlanning {
				finished = true
				return
			}
			s.Typing, s.Turn = "", turn.Seq
			round := agentRound{Text: turn.Text, Calls: turn.Calls}
			if turn.Text != "" {
				s.Reply = turn.Text
				s.noteLocked(AgentActivity{Kind: "text", Text: turn.Text})
			}
			if len(turn.Calls) == 0 {
				if len(s.Steps) > 0 && !s.Nudged {
					s.Nudged, round.Note = true, cutjob.NoteUnsubmitted
				} else {
					finished = true
				}
			}
			s.Rounds = append(s.Rounds, round)
			s.Seq++
		})
		if finished {
			e.failAgent(s, agentAnswered, "no_plan", "")
			return
		}
	}
}

func (s *agentSession) noteLocked(a AgentActivity) {
	a.At = time.Now().UnixMilli()
	s.Activity = append(s.Activity, a)
}

// agentStale：规划期间时间线变了，草案就对不上了。
func (e *Engine) agentStale(s *agentSession) string {
	p, err := e.GetProject(s.ProjectID)
	if err != nil {
		return "草稿已删除"
	}
	if timelineHash(p) != s.Base {
		return "规划期间时间线有改动，这次的草案已作废，积分会退回。请重新发起。"
	}
	return ""
}

func (e *Engine) prepareOverview(ctx context.Context, s *agentSession) {
	p, err := e.GetProject(s.ProjectID)
	if err != nil {
		return
	}
	look, err := e.materialOverview(ctx, p)
	if ctx.Err() != nil {
		return
	}
	reply := &agentReply{Call: "overview"}
	e.updateAgent(s, func() {
		if err == nil && look != nil {
			if n := e.keepShotLocked(s, look.JPEG); n > 0 {
				reply.Text = look.Text
				reply.Shots = []agentShot{{N: n, MIME: "image/jpeg"}}
				s.noteLocked(AgentActivity{Kind: "look", Tool: "look_at_media", Text: "看了一遍全部素材", Look: n})
			}
		}
		s.Overview = reply
	})
}

// keepShotLocked 把图存到草稿目录：界面显示缩略图、重新打开后接着排，都用它。
func (e *Engine) keepShotLocked(s *agentSession, data []byte) int {
	n := s.Looks + 1
	if os.MkdirAll(e.agentDir(s.ProjectID), 0o700) != nil || os.WriteFile(e.lookFile(s.ProjectID, s.ID, n), data, 0o600) != nil {
		return 0
	}
	s.Looks = n
	return n
}

func (e *Engine) agentTurnFailed(s *agentSession, err error) {
	code := gatewayCode(err)
	switch code {
	case "agent_no_vision", "agent_no_tools", "agent_model_refused", "agent_task_ended", "agent_stopped":
		msg := err.Error()
		if code == "agent_task_ended" {
			msg = "云端已经结束了这个任务，积分会退回。请重新发起。"
		}
		e.failAgent(s, agentFailed, "failed", msg)
	case "agent_pictures":
		e.failAgent(s, agentFailed, "failed", "这个 Skill 用的模型连一张小图都不收，没有画面剪不了。请换一个 Skill，或请站长换一个能看图的模型。")
	case "agent_update_required", "agent_unavailable":
		e.failAgent(s, agentFailed, "failed", err.Error())
	default:
		e.interruptAgent(s, interruptText(err))
	}
}

// askAgent 发一轮。同一个序号可以放心重发：有结果时云端只会返回存下的那份。
func (e *Engine) askAgent(ctx context.Context, s *agentSession) (cutjob.AgentTurn, error) {
	var out cutjob.AgentTurn
	tries, waits := 0, 0
	for {
		s.mu.Lock()
		e.shrinkAgentLocked(s)
		req := e.agentRequestLocked(s)
		s.Doing, s.Typing = "正在思考", ""
		s.mu.Unlock()
		e.pushAgent(s)
		out = cutjob.AgentTurn{}
		err := e.AI.agentPost(ctx, s.Owner, "/agent-turn", req, &out, func(d cutjob.AgentDelta) {
			s.mu.Lock()
			s.Typing += d.Text
			if d.Tool != "" {
				if t, ok := cutjob.FindTool(d.Tool); ok {
					s.Doing = "准备" + t.Label
				}
			}
			due := time.Since(s.lastPush) > 120*time.Millisecond
			s.mu.Unlock()
			if due {
				e.pushAgent(s)
			}
		})
		if err == nil && (out.Task != s.ID || out.Seq != req.Seq) {
			err = errors.New("云端返回的内容和这个任务对不上")
		}
		if err == nil || ctx.Err() != nil {
			return out, err
		}
		pause := time.Duration(0)
		switch code := gatewayCode(err); {
		case code == "agent_turn_running": // 上次断线时发出的那一轮还没回来
			if waits++; waits > 400 {
				return out, err
			}
			pause = 3 * time.Second
		case code == "agent_context_long":
			if !s.tighten() {
				return out, errAgentTooLong
			}
		case code == "agent_pictures": // 图片太多或太大：拼起来、缩小了再发，不用用户管
			if !s.squeeze() && !s.tighten() {
				return out, err
			}
		case code != "" || errors.Is(err, ErrNeedLogin):
			return out, err
		default:
			if tries++; tries > 2 {
				return out, err
			}
			pause = time.Duration(tries*tries) * agentRetryUnit()
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(pause):
		}
	}
}

var agentRetry atomic.Int64 // 重试间隔的单位，测试里调短

func agentRetryUnit() time.Duration {
	if v := agentRetry.Load(); v > 0 {
		return time.Duration(v)
	}
	return 2 * time.Second
}

// ---------- 上下文整理 ----------

const (
	agentKeepText = 160_000 // 带给模型的历史文字，约按字节算
	agentKeepPics = 8       // 同时带着的图；更早的换成笔记
)

func (s *agentSession) tighten() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	text, pics := s.KeepText, s.KeepPics
	if text == 0 {
		text = agentKeepText
	}
	if pics == 0 {
		pics = agentKeepPics
	}
	if text <= 8000 && pics <= 1 {
		return false
	}
	s.KeepText, s.KeepPics = max(8000, text/2), max(1, pics/2)
	return true
}

func (r agentRound) size() (n int) {
	n = len(r.Text)
	for _, c := range r.Calls {
		n += len(c.Name) + len(c.Args) + 40
	}
	for _, v := range r.Results {
		n += len(v.Text) + 20
	}
	return n
}

// shrinkAgentLocked 从最早的内容开始收：先把图换成笔记，再压缩工具结果，最后把整轮并成一行摘要。
// 只影响带给模型的内容，已经排好的草案不受影响，任务也不会因此中断。
func (e *Engine) shrinkAgentLocked(s *agentSession) {
	keepText, keepPics := s.KeepText, s.KeepPics
	if keepText == 0 {
		keepText = agentKeepText
	}
	if keepPics == 0 {
		keepPics = agentKeepPics
	}
	last := len(s.Rounds) - 1
	pics := 0
	for _, r := range s.Rounds {
		for _, v := range r.Results {
			pics += len(v.Shots)
		}
	}
	if s.Overview != nil {
		pics += len(s.Overview.Shots)
		if pics > keepPics && last >= 0 {
			pics -= len(s.Overview.Shots)
			s.Overview.Shots = nil
		}
	}
	for i := 0; i < last && pics > keepPics; i++ {
		for j := range s.Rounds[i].Results {
			v := &s.Rounds[i].Results[j]
			if len(v.Shots) == 0 || pics <= keepPics {
				continue
			}
			pics -= len(v.Shots)
			note := ""
			for _, shot := range v.Shots {
				if m := s.work.FindMedia(shot.Media); m != nil {
					note = m.SceneNote()
				}
			}
			if note != "" {
				v.Text = "（画面已收起，笔记：" + note + "）"
			} else {
				v.Text += "（画面已收起，没有笔记；需要时再看一次）"
			}
			v.Shots = nil
		}
	}
	total := len(s.Earlier)
	for _, r := range s.Rounds {
		total += r.size()
	}
	for i := 0; i < last && total > keepText; i++ {
		before := s.Rounds[i].size()
		for j := range s.Rounds[i].Results {
			if v := &s.Rounds[i].Results[j]; len(v.Text) > 600 {
				v.Text = clip(v.Text, 120) + "（内容已压缩，需要时再读一次）"
			}
		}
		for j := range s.Rounds[i].Calls {
			if c := &s.Rounds[i].Calls[j]; len(c.Args) > 600 {
				c.Args = json.RawMessage(`{"omitted":"参数已压缩"}`)
			}
		}
		total += s.Rounds[i].size() - before
	}
	for len(s.Rounds) > 1 && total > keepText {
		r := s.Rounds[0]
		line := ""
		for i, c := range r.Calls {
			label := c.Name
			if t, ok := cutjob.FindTool(c.Name); ok {
				label = t.Label
			}
			if i < len(r.Results) {
				line += "- " + label + "：" + clip(strings.Join(strings.Fields(r.Results[i].Text), " "), 60) + "\n"
			}
		}
		if line == "" {
			line = "- 说过：" + clip(r.Text, 80) + "\n"
		}
		s.Rounds = s.Rounds[1:]
		s.Earlier += line
		for len(s.Earlier) > keepText/4 {
			_, rest, ok := strings.Cut(s.Earlier, "\n")
			if !ok || rest == "" {
				break
			}
			s.Earlier = rest
		}
		total = len(s.Earlier)
		for _, r := range s.Rounds {
			total += r.size()
		}
	}
}

func (e *Engine) agentRequestLocked(s *agentSession) cutjob.AgentRequest {
	load := func(v agentReply) cutjob.AgentResult {
		out := cutjob.AgentResult{Call: v.Call, Text: v.Text}
		for _, shot := range v.Shots {
			b, err := os.ReadFile(e.lookFile(s.ProjectID, s.ID, shot.N))
			if err != nil {
				out.Text += "（图片已丢失，需要时再看一次）"
				continue
			}
			out.Images = append(out.Images, cutjob.AgentImage{MIME: shot.MIME, Data: b})
		}
		return out
	}
	req := cutjob.AgentRequest{Task: s.ID, Seq: s.Seq, Input: s.Input, Tools: e.AI.agentTools(), Earlier: s.Earlier}
	if v := s.Overview; v != nil && (v.Text != "" || len(v.Shots) > 0) {
		look := load(*v)
		req.Overview = &look
	}
	for _, r := range s.Rounds {
		round := cutjob.AgentRound{Text: r.Text, Calls: r.Calls, Note: r.Note}
		for _, v := range r.Results {
			round.Results = append(round.Results, load(v))
		}
		req.Rounds = append(req.Rounds, round)
	}
	squeezePictures(&req, s.Squeeze)
	return req
}

// ---------- 交给用户确认 ----------

func (e *Engine) submitAgentPlan(ctx context.Context, s *agentSession, title, summary string, notes []PlanNote) error {
	s.mu.Lock()
	steps, seq := slices.Clone(s.Steps), s.Seq-1
	s.mu.Unlock()
	if len(steps) == 0 {
		return errors.New("草案里还没有改动")
	}
	// 导出总是最后一步；其余顺序不变，所以引用仍然成立
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].Op.Type != opExport && steps[j].Op.Type == opExport })
	p, err := e.GetProject(s.ProjectID)
	if err != nil {
		return err
	}
	if timelineHash(p) != s.Base {
		return errPlanStale
	}
	// 在最新的草稿上从头预演一遍，保证用户点执行时每一步都做得到
	work := cloneProject(p)
	if _, err := dryRun(work, steps); err != nil {
		return err
	}
	notes, summary = planNotes(work, notes), clip(namedMedia(work, summary), 400)
	offer := builtFromScratch(p, work, steps)
	digest := planDigest(steps)
	if err := e.AI.agentPost(ctx, s.Owner, "/agent-plan", cutjob.AgentPlan{Task: s.ID, Seq: seq, Digest: digest}, nil, nil); err != nil {
		return &agentSubmitError{err}
	}
	s.mu.Lock()
	if s.Status != agentPlanning {
		s.mu.Unlock()
		return context.Canceled
	}
	s.Digest, s.Steps = digest, steps
	_ = e.saveAgentLocked(s)
	s.mu.Unlock()
	// 计划执行时会改每一步的状态，所以交出去的是另一份
	plan, err := e.submitPlanAt(s.ProjectID, "花花 Agent", title, summary, copySteps(steps), true, nil, func(v *EditPlan) {
		v.TaskID, v.digest, v.base, v.Notes, v.OfferExport = s.ID, digest, s.Base, notes, offer
	})
	if err != nil {
		return err
	}
	e.updateAgent(s, func() {
		s.PlanID, s.Plan = plan.ID, plan
	})
	return nil
}

func copySteps(steps []*PlanStep) []*PlanStep {
	out := make([]*PlanStep, len(steps))
	for i, s := range steps {
		cp := *s
		cp.DependsOn = slices.Clone(s.DependsOn)
		out[i] = &cp
	}
	return out
}

// agentSubmitError：计划本身没问题，是云端没有接受。模型改不了，直接中断。
type agentSubmitError struct{ error }

func (e *agentSubmitError) Unwrap() error { return e.error }

// agentMayRun 在用户点「执行」时调用：先确认云端任务还有效，免得执行完了却结不了算。
func (e *Engine) agentMayRun(planID string) error {
	e.mu.Lock()
	p := e.plans[planID]
	task := ""
	if p != nil && p.Status == "pending" {
		task = p.TaskID
	}
	e.mu.Unlock()
	if task == "" {
		return nil
	}
	s := e.agentSession(task)
	if s == nil {
		return errAgentGone
	}
	s.mu.Lock()
	in, owner := cutjob.AgentPlan{Task: s.ID, Seq: s.Turn, Digest: s.Digest}, s.Owner
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := e.AI.agentPost(ctx, owner, "/agent-plan", in, nil, nil)
	if code := gatewayCode(err); code == "agent_task_ended" || code == "agent_stopped" {
		_ = e.DiscardPlan(planID)
		return errors.New("这份计划已过期或被站长中止，积分已退回，请重新发起")
	}
	return err
}

// agentPlanChanged 跟着计划状态走。只有 done 表示已完整写入并保存，这时才结算。
func (e *Engine) agentPlanChanged(p *EditPlan) {
	s := e.agentSession(p.TaskID)
	if s == nil {
		return
	}
	var rev int64
	if p.Status == "done" {
		if q, err := e.GetProject(p.ProjectID); err == nil {
			rev = q.Rev
		}
	}
	settle := false
	e.updateAgent(s, func() {
		if s.Settle != nil {
			return
		}
		s.PlanID, s.Plan, s.Doing = p.ID, p, ""
		end := func(status, reason, msg string) {
			s.endLocked(status, msg)
			s.Settle, settle = &agentSettle{Action: "cancel", Reason: reason}, true
		}
		switch p.Status {
		case "pending":
			if s.Status == agentPlanning {
				s.Status, s.Error, s.cancel = agentWaiting, "", nil
			}
		case "queued", "running", "paused":
			s.Status = agentRunning
		case "done":
			s.endLocked(agentDone, "")
			s.Settle, settle = &agentSettle{Action: "apply", Rev: rev}, true
		case "stopped":
			end(agentStopped, "stopped", p.Error)
		case "failed":
			end(agentStopped, "failed", p.Error)
		case "discarded":
			if p.Error != "" {
				end(agentStopped, "stale", p.Error)
			} else {
				end(agentCancelled, "discarded", "计划没有执行，草稿没有改动")
			}
		}
	})
	if settle {
		e.settleAgent(s)
	}
}

// agentPlanUndone 把撤销 / 重做记进任务，重新打开软件后计划卡仍然如实显示。
func (e *Engine) agentPlanUndone(task, planID string) {
	if s := e.agentSession(task); s != nil {
		e.updateAgent(s, func() {
			if p, err := e.GetPlan(planID); err == nil && s.Plan != nil {
				s.Plan = p
			}
		})
	}
}

func (e *Engine) agentNotice(task, msg string) {
	if s := e.agentSession(task); s != nil {
		e.updateAgent(s, func() { s.Notice = msg })
	}
}

// ---------- 结算 ----------

// settleAgent 把结果告诉云端，直到成功为止。连不上时留在盘里，下次打开软件接着补。
func (e *Engine) settleAgent(s *agentSession) {
	s.mu.Lock()
	if s.Settle == nil || s.settling || s.Billing == "charged" || s.Billing == "returned" {
		s.mu.Unlock()
		return
	}
	s.settling = true
	s.mu.Unlock()
	go func() {
		wait := agentRetryUnit()
		for !e.settleOnce(s) {
			time.Sleep(wait)
			wait = min(2*wait, 5*time.Minute)
		}
		s.mu.Lock()
		s.settling = false
		s.mu.Unlock()
		e.AI.invalidateBalance()
	}()
}

func (e *Engine) settleOnce(s *agentSession) bool {
	s.mu.Lock()
	job, digest, id, project, owner := *s.Settle, s.Digest, s.ID, s.ProjectID, s.Owner
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	billing := "returned"
	var err error
	if job.Action == "apply" {
		billing = "charged"
		err = e.AI.agentPost(ctx, owner, "/task-applied", cutjob.Ack{Task: id, Project: project, Rev: job.Rev, Digest: digest}, nil, nil)
	} else {
		err = e.AI.agentPost(ctx, owner, "/task-cancel", map[string]string{"taskId": id, "reason": job.Reason}, nil, nil)
	}
	if err != nil {
		var g *gatewayError
		if !errors.As(err, &g) || g.Status != 409 {
			return false
		}
		// 云端说不能再改：以它记录的最终状态为准
		state, err := e.AI.agentOutcome(ctx, project, id)
		if err != nil {
			return false
		}
		if billing = "returned"; state == "applied" {
			billing = "charged"
		}
	}
	s.mu.Lock()
	s.Billing = billing
	// 结束后只留过程记录，草案和对话内容不再需要
	s.Rounds, s.Steps, s.Draft, s.work, s.IDs, s.Overview, s.Earlier, s.Input = nil, nil, nil, nil, nil, nil, "", cutjob.Input{}
	_ = e.saveAgentLocked(s)
	s.mu.Unlock()
	e.pushAgent(s)
	return true
}

// ---------- 重新打开 ----------

const agentHistory = 30 // 每个草稿保留多少条过程记录

func (e *Engine) loadAgents() {
	e.agents.mu.Lock()
	e.agents.runs = map[string]*agentSession{}
	e.agents.mu.Unlock()
	for pid, p := range e.projects {
		files, _ := filepath.Glob(filepath.Join(e.agentDir(pid), "*.json"))
		var list []*agentSession
		for _, f := range files {
			b, err := os.ReadFile(f)
			s := &agentSession{}
			if err != nil || json.Unmarshal(b, s) != nil || s.ID == "" || s.ProjectID != pid {
				continue
			}
			if s.IDs == nil { // 还没排过步骤时，空表不写进文件
				s.IDs = map[string]string{}
			}
			list = append(list, s)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
		for i, s := range list {
			settled := s.Billing == "charged" || s.Billing == "returned"
			if i >= agentHistory && settled {
				old, _ := filepath.Glob(filepath.Join(e.agentDir(pid), s.ID+"*"))
				for _, f := range old {
					_ = os.Remove(f)
				}
				continue
			}
			e.agents.mu.Lock()
			e.agents.runs[s.ID] = s
			e.agents.mu.Unlock()
			if !settled {
				e.reopenAgent(s, p)
			}
			// 结束的计划也放回来，计划卡才有步骤可看。撤销记录不跨重启，所以不能再从卡上撤销
			if s.Plan != nil && (s.Status == agentDone || s.Status == agentStopped) {
				plan := *s.Plan
				plan.NeedsApproval = false
				plan.hurry = newHurry()
				if s.Status == agentStopped && plan.Status != "failed" {
					plan.Status, plan.Error = "stopped", s.Error
				}
				e.plans[plan.ID] = &plan
			}
		}
	}
}

// reopenAgent 接上一次退出时的状态。执行到一半的，磁盘上仍是执行前的草稿，按没完成处理。
func (e *Engine) reopenAgent(s *agentSession, p *Project) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Typing, s.Doing = "", ""
	if s.Settle == nil {
		switch s.Status {
		case agentPlanning:
			s.Status, s.Error = agentInterrupted, "软件关闭时计划还没排完，草稿没有改动。"+agentHeldNote
		case agentRunning:
			if s.Digest != "" && p.AppliedTasks[s.ID] == s.Digest {
				s.endLocked(agentDone, "")
				s.Settle = &agentSettle{Action: "apply", Rev: p.Rev}
			} else {
				s.endLocked(agentStopped, "执行时软件关闭了，时间线保持执行前的样子")
				s.Settle = &agentSettle{Action: "cancel", Reason: "failed"}
			}
		case agentWaiting:
			if s.Plan == nil {
				s.Status, s.Error = agentInterrupted, "软件关闭时计划没有存完，草稿没有改动。"+agentHeldNote
				break
			}
			plan := *s.Plan
			plan.Status, plan.NeedsApproval, plan.digest, plan.base = "pending", true, s.Digest, s.Base
			plan.hurry = newHurry() // 不写进文件，重新打开要补上，否则一点执行就崩溃
			e.plans[plan.ID] = &plan
		}
		_ = e.saveAgentLocked(s)
	}
	if s.Settle != nil {
		go e.settleAgent(s)
	}
}

// dropAgents 草稿删除后，没执行的任务都结束并退回。
func (e *Engine) dropAgents(pid string) {
	for _, s := range e.agentSessions(pid) {
		s.mu.Lock()
		open, plan := s.active() && s.Settle == nil, s.PlanID
		if open {
			if s.cancel != nil {
				s.cancel()
			}
			s.endLocked(agentCancelled, "草稿已删除")
			s.Settle = &agentSettle{Action: "cancel", Reason: "discarded"}
		}
		s.mu.Unlock()
		if open {
			if plan != "" {
				_ = e.DiscardPlan(plan)
			}
			e.settleAgent(s)
		}
	}
}

// ListAgents 新的在前。
func (e *Engine) ListAgents(pid string) []*AgentRun {
	out := []*AgentRun{}
	for _, s := range e.agentSessions(pid) {
		s.mu.Lock()
		out = append(out, s.viewLocked())
		s.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// SetAgentRetry 供测试缩短重试间隔。
func SetAgentRetry(d time.Duration) { agentRetry.Store(int64(d)) }
