package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 内置 AI 对话改片：在剪辑台右侧用一句话改片。
//
// 模型走云端网关的「对话改片」服务（capability=agent，同一轮只扣一次），
// 通过工具读时间线细节、按画面描述查镜头、提交修改计划。修改不会直接落到时间线：
// 计划先在界面上预演并高亮会被改动的片段，用户点「应用」才多光标执行；执行中可暂停 / 停止，
// 每一轮都可以整组撤销。

type ChatMsg struct {
	Local     bool      `json:"local,omitempty"`
	Choices   []string  `json:"choices,omitempty"`
	ChoiceRev int64     `json:"choiceRev,omitempty"`
	ID        string    `json:"id"`
	Owner     string    `json:"owner,omitempty"` // 本地隔离不同工具箱账号的对话，不发给模型。
	Role      string    `json:"role"`            // user | assistant
	Text      string    `json:"text"`
	PlanID    string    `json:"planId,omitempty"`
	Looked    []string  `json:"looked,omitempty"` // 这一轮模型查看了什么（「看了 2 个片段的参数」）
	Selection []string  `json:"selection,omitempty"`
	Cost      float64   `json:"cost,omitempty"`
	Error     string    `json:"error,omitempty"`
	At        time.Time `json:"at"`
}

type ChatState struct {
	ProjectID string      `json:"projectId"`
	Messages  []*ChatMsg  `json:"messages"`
	Busy      bool        `json:"busy"`
	Stage     string      `json:"stage,omitempty"`
	Live      *DialogLive `json:"live,omitempty"`
	Cost      float64     `json:"cost"`
	// 以下由 GetChat 现算，不存盘
	Service  *AIService `json:"service,omitempty"`
	LoggedIn bool       `json:"loggedIn"`
}

// ChatContext 是用户发消息时界面上的状态：选中的片段、播放头。
// This local receipt only guards the price the user saw. It is never
// sent to the model or taken as authority for the rate or duration.
type filmQuote struct {
	Skill           string  `json:"skill"`
	DurationUs      int64   `json:"durationUs"`
	PointsPerMinute float64 `json:"pointsPerMinute"`
}

type ChatContext struct {
	FilmQuote  *filmQuote `json:"filmQuote,omitempty"`
	local      bool
	Translate  bool     `json:"translate,omitempty"`
	Selection  []string `json:"selection"`
	PlayheadUs int64    `json:"playheadUs"`
}

type chatSession struct {
	st     ChatState
	cancel context.CancelFunc
}

var (
	chatMu   sync.Mutex
	chats    = map[string]*chatSession{}
	errBusy  = errors.New("上一句还在处理，稍等或点「停止」")
	errNoSvc = errors.New("云端还没开通「对话改片」服务：请管理员在后台添加 agent 能力的对话模型")
)

const (
	chatMaxRounds  = 6   // 一轮里最多调用几次模型
	chatKeepTurns  = 8   // 带给模型的历史轮数
	chatMaxClips   = 160 // 时间线概览里最多列出的片段
	chatMaxCaption = 40
)

func (e *Engine) chatPath(pid string) string { return filepath.Join(e.ProjectDir(pid), "chat.json") }

// chatLocked 取会话（持有 chatMu）。
func (e *Engine) chatLocked(pid string) *chatSession {
	if s, ok := chats[pid]; ok {
		return s
	}
	s := &chatSession{st: ChatState{ProjectID: pid, Messages: []*ChatMsg{}}}
	if b, err := os.ReadFile(e.chatPath(pid)); err == nil {
		_ = json.Unmarshal(b, &s.st)
		s.st.ProjectID, s.st.Busy, s.st.Stage, s.st.Live = pid, false, "", nil
		if s.st.Messages == nil {
			s.st.Messages = []*ChatMsg{}
		}
	}
	chats[pid] = s
	return s
}

func (e *Engine) saveChatLocked(s *chatSession) {
	cp := s.st
	cp.Busy, cp.Stage, cp.Service, cp.Live = false, "", nil, nil
	if len(cp.Messages) > 200 {
		cp.Messages = cp.Messages[len(cp.Messages)-200:]
	}
	b, _ := json.MarshalIndent(cp, "", " ")
	_ = os.MkdirAll(e.ProjectDir(s.st.ProjectID), 0o755)
	_ = os.WriteFile(e.chatPath(s.st.ProjectID), b, 0o644)
}

func (e *Engine) chatView(s *chatSession) *ChatState {
	chatMu.Lock()
	b, _ := json.Marshal(s.st)
	chatMu.Unlock()
	var cp ChatState
	_ = json.Unmarshal(b, &cp)
	if e.cloudLocked() {
		login, err := e.AI.currentDialogLogin()
		cp.LoggedIn = err == nil
		if cp.Live != nil && (err != nil || len(cp.Messages) == 0 || cp.Messages[len(cp.Messages)-1].Owner != login.owner()) {
			cp.Live = nil
			cp.Stage = ""
		}
		own := cp.Messages[:0]
		for _, m := range cp.Messages {
			if m != nil && (m.Owner == "" || err == nil && m.Owner == login.owner()) {
				m.Owner = ""
				own = append(own, m)
			}
		}
		cp.Messages = own
		return &cp
	}
	cp.LoggedIn = e.AI.loggedIn()
	cp.Service = e.AI.cloudService("agent")
	return &cp
}

func (e *Engine) publishChat(s *chatSession) {
	e.Hub.Publish(Event{Type: "chat", ProjectID: s.st.ProjectID, Data: e.chatView(s)})
}

func (e *Engine) GetChat(pid string) (*ChatState, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	chatMu.Lock()
	s := e.chatLocked(p.ID)
	chatMu.Unlock()
	return e.chatView(s), nil
}

// ResetChat 开始新对话（清空记录；已提交的计划不受影响）。
func (e *Engine) ResetChat(pid string) (*ChatState, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	chatMu.Lock()
	s := e.chatLocked(p.ID)
	if s.st.Busy {
		chatMu.Unlock()
		return nil, errBusy
	}
	s.st.Messages = []*ChatMsg{}
	e.saveChatLocked(s)
	chatMu.Unlock()
	e.publishChat(s)
	return e.chatView(s), nil
}

// StopChat 打断正在进行的这一轮（已扣的积分不退：模型已经调用过了）。
func (e *Engine) StopChat(pid string) error {
	chatMu.Lock()
	defer chatMu.Unlock()
	s, ok := chats[e.resolveIDSafe(pid)]
	if !ok || !s.st.Busy || s.cancel == nil {
		return errors.New("现在没有在处理的对话")
	}
	s.cancel()
	return nil
}

// SendChat 发一句话。立即返回；模型的回复和计划通过 chat 事件推送。
func (e *Engine) SendChat(pid, text string, cc ChatContext) (*ChatState, error) {
	if e.cloudLocked() {
		return nil, errMCPOnly
	}
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("说点什么吧")
	}
	if utf8.RuneCountInString(text) > 2000 {
		return nil, errors.New("一句话太长了（最多 2000 字）")
	}
	if !e.AI.loggedIn() {
		return nil, ErrNeedLogin
	}
	svc := e.AI.cloudService("agent")
	if svc == nil {
		return nil, errNoSvc
	}
	return e.startChat(p, text, cc, "", func(ctx context.Context, history []*ChatMsg, user *ChatMsg, stage func(string)) *ChatMsg {
		return e.runChatTurn(ctx, p.ID, svc.ID, history, user, cc, stage)
	})
}

func (e *Engine) startChat(p *Project, text string, cc ChatContext, owner string, run func(context.Context, []*ChatMsg, *ChatMsg, func(string)) *ChatMsg) (*ChatState, error) {
	chatMu.Lock()
	s := e.chatLocked(p.ID)
	if s.st.Busy {
		chatMu.Unlock()
		return nil, errBusy
	}
	history := make([]*ChatMsg, 0, len(s.st.Messages))
	for _, m := range s.st.Messages {
		if m != nil && m.Owner == owner {
			history = append(history, m)
		}
	}
	user := &ChatMsg{Owner: owner, Local: cc.local, ChoiceRev: p.Rev, ID: newID("msg"), Role: "user", Text: text, Selection: cc.Selection, At: time.Now()}
	s.st.Messages = append(s.st.Messages, user)
	s.st.Busy, s.st.Stage = true, "思考中"
	timeout := 4 * time.Minute
	if owner != "" {
		timeout = 45 * time.Minute
	} // 本机转写与镜头分析可由用户随时停止
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	s.cancel = cancel
	if owner != "" {
		s.st.Live = &DialogLive{}
		ctx = e.withDialogLive(ctx, s)
	}
	e.saveChatLocked(s)
	chatMu.Unlock()
	e.publishChat(s)

	// A follow-up question or failed request must not drop a pending preview.
	discardOlderPlans := func() {
		for _, m := range history {
			if m.PlanID != "" {
				if pl, err := e.GetPlan(m.PlanID); err == nil && pl.Status == "pending" {
					_ = e.DiscardPlan(m.PlanID)
				}
			}
		}
	}
	if owner == "" {
		discardOlderPlans()
	}
	go func() {
		defer cancel()
		reply := run(ctx, history, user, func(stage string) {
			chatMu.Lock()
			s.st.Stage = stage
			chatMu.Unlock()
			e.publishChat(s)
		})
		reply.Owner = owner
		if owner != "" && reply.PlanID != "" {
			discardOlderPlans()
		}
		chatMu.Lock()
		if reply.PlanID != "" && reply.Text == "" && s.st.Live != nil && reply.Error == "" {
			reply.Text = strings.TrimSpace(s.st.Live.Text)
		}
		s.st.Messages = append(s.st.Messages, reply)
		s.st.Cost += reply.Cost
		s.st.Busy, s.st.Stage, s.cancel, s.st.Live = false, "", nil, nil
		e.saveChatLocked(s)
		chatMu.Unlock()
		e.publishChat(s)
	}()
	return e.chatView(s), nil
}

// ---------- 一轮对话 ----------

type llmToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type llmReply struct {
	Choices []struct {
		Message json.RawMessage `json:"message"`
	} `json:"choices"`
}

type turnState struct {
	planID string
	looked []string
}

func (e *Engine) runChatTurn(ctx context.Context, pid, model string, history []*ChatMsg, user *ChatMsg, cc ChatContext, stage func(string)) *ChatMsg {
	out := &ChatMsg{ID: newID("msg"), Role: "assistant", At: time.Now()}
	p, err := e.GetProject(pid)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	msgs := []any{map[string]any{"role": "system", "content": chatSystem + "\n\n" + opReference() + "\n\n" + e.projectBrief(p, cc)}}
	msgs = append(msgs, e.chatHistory(history)...)
	msgs = append(msgs, map[string]any{"role": "user", "content": user.Text})
	turn := newID("turn")
	ts := &turnState{}
	var text string
	for round := 0; round < chatMaxRounds; round++ {
		if round > 0 {
			stage("继续思考")
		}
		var cost float64
		raw, err := e.AI.chatTools(ctx, model, turn, msgs, chatTools, &cost)
		out.Cost += cost
		if err != nil {
			if ctx.Err() == context.Canceled {
				out.Error = "已停止"
			} else if ctx.Err() == context.DeadlineExceeded {
				out.Error = "处理超时，请换个说法或拆成几句"
			} else {
				out.Error = err.Error()
			}
			break
		}
		var msg struct {
			Content   *string       `json:"content"`
			ToolCalls []llmToolCall `json:"tool_calls"`
		}
		_ = json.Unmarshal(raw, &msg)
		if msg.Content != nil {
			text = strings.TrimSpace(*msg.Content)
		}
		if len(msg.ToolCalls) == 0 {
			break
		}
		msgs = append(msgs, json.RawMessage(raw))
		for _, tc := range msg.ToolCalls {
			res := e.chatTool(pid, tc.Function.Name, json.RawMessage(tc.Function.Arguments), ts, stage)
			b, _ := json.Marshal(res)
			msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": tc.ID, "content": string(b)})
		}
		if round == chatMaxRounds-1 && text == "" {
			text = "这一句有点复杂，我先做到这里。"
		}
	}
	out.PlanID, out.Looked = ts.planID, ts.looked
	if text == "" && out.Error == "" {
		if ts.planID != "" {
			text = "修改计划准备好了，确认后点「应用」。"
		} else {
			text = "没太明白，可以说得具体一点吗？比如「第三段换成海边的镜头」。"
		}
	}
	out.Text = text
	return out
}

// chatHistory 把之前几轮压成「用户说了什么 / 助手回了什么 + 计划结果」，不带工具调用细节，省 token。
func (e *Engine) chatHistory(history []*ChatMsg) []any {
	var turns [][]*ChatMsg
	for _, m := range history {
		if m.Role == "user" || len(turns) == 0 {
			turns = append(turns, nil)
		}
		turns[len(turns)-1] = append(turns[len(turns)-1], m)
	}
	if len(turns) > chatKeepTurns {
		turns = turns[len(turns)-chatKeepTurns:]
	}
	var out []any
	for _, t := range turns {
		for _, m := range t {
			if m.Role == "user" {
				out = append(out, map[string]any{"role": "user", "content": m.Text})
				continue
			}
			txt := m.Text
			if m.Error != "" {
				txt = strings.TrimSpace(txt + "（出错：" + m.Error + "）")
			}
			if m.PlanID != "" {
				if pl, err := e.GetPlan(m.PlanID); err == nil {
					txt += fmt.Sprintf("\n[计划「%s」%s]", pl.Title, planStatusText(pl))
				}
			}
			if txt == "" {
				txt = "（无回复）"
			}
			out = append(out, map[string]any{"role": "assistant", "content": txt})
		}
	}
	return out
}

func planStatusText(p *EditPlan) string {
	switch {
	case p.Undone:
		return "已被用户撤销"
	case p.Status == "pending":
		return "还没应用"
	case p.Status == "discarded":
		return "用户没有采用"
	case p.Status == "done":
		return "已应用"
	case p.Status == "stopped":
		return "执行到一半被用户停止"
	case p.Status == "failed":
		return "部分步骤失败：" + p.Error
	}
	return p.Status
}

// chatTools 发一次带工具的对话请求，返回 choices[0].message 原文。
func (h *AIHub) chatTools(ctx context.Context, model, turn string, msgs []any, tools []map[string]any, charged *float64) (json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{"model": model, "messages": msgs, "tools": tools, "tool_choice": "auto", "temperature": 0.3})
	r, err := h.cloudCallH(ctx, http.MethodPost, gwPrefix+"/v1/chat/completions", "application/json", body, map[string]string{"X-Huahua-Turn": turn})
	if err != nil {
		return nil, err
	}
	if charged != nil {
		*charged += r.Charged
	}
	var out llmReply
	if err := json.Unmarshal(r.Body, &out); err != nil || len(out.Choices) == 0 {
		return nil, errors.New("云端返回格式不对")
	}
	return out.Choices[0].Message, nil
}

// ---------- 工具 ----------

var chatTools = []map[string]any{
	fnTool("get_clip_details", "读取片段的全部参数（变速、调色、动画、文字样式、关键帧……）。概览里没有的细节用它查。",
		obj(map[string]any{"clipIds": arr(str("片段 ID"), "最多 20 个")}, "clipIds")),
	fnTool("find_shots", "按画面描述 / 关键词 / 台词在素材里找镜头，返回素材 ID、镜头入出点和描述，换镜头前用它挑。不给 query 则列出全部镜头。",
		obj(map[string]any{"query": str("要找的画面，如「海边」「人物特写」或一句台词"), "mediaId": str("只在这个素材里找"), "limit": intg("最多返回几个，默认 8")})),
	fnTool("search_music", "在花花工具箱的音乐音效库和洛雪音乐下载里搜配乐 / 音效，返回 id、名称、时长、BPM。",
		obj(map[string]any{"query": str("关键词：名字、风格、情绪，如「轻快」「鼓点」「嗖」"), "kind": str("音乐 | 音效 | lx（洛雪音乐下载），默认音乐")})),
	fnTool("import_music", "把 search_music 找到的一项导入草稿素材库，返回 mediaId；再在计划里用 add_clip（trackId 用音频轨）放进时间线。",
		obj(map[string]any{"id": str("search_music 返回的 id")}, "id")),
	fnTool("propose_plan", "提交修改计划。计划不会立即执行：界面上会高亮受影响的片段，用户点「应用」后多光标执行，整组可一次撤销。"+
		"每轮只提交一份完整计划；返回 ok=false 时按 error 修正后重新提交。"+
		"步骤可设 ref，后续步骤 args 里用 \"$ref\" 引用它新建的第一个片段 ID，\"$ref#1\" 第二个，\"$ref.track\" 轨道 ID。",
		obj(map[string]any{
			"title":   str("计划标题，10 字以内，如「第三段换成海边」"),
			"summary": str("一句话说明改了什么"),
			"steps": arr(obj(map[string]any{
				"label": str("步骤名，显示在光标旁，如「换镜头 3」"),
				"group": str("镜头 | 字幕 | 音频 | 调色 | 包装"),
				"ref":   str("引用名（可选）"),
				"op":    obj(map[string]any{"type": str("操作名，见系统说明的操作表"), "args": anyObj("操作参数")}, "type", "args"),
			}, "label", "op"), "步骤"),
		}, "title", "steps")),
}

func fnTool(name, desc string, params map[string]any) map[string]any {
	return map[string]any{"type": "function", "function": map[string]any{"name": name, "description": desc, "parameters": params}}
}

func (e *Engine) chatTool(pid, name string, args json.RawMessage, ts *turnState, stage func(string)) any {
	fail := func(err error) any { return map[string]any{"ok": false, "error": err.Error()} }
	p, err := e.GetProject(pid)
	if err != nil {
		return fail(err)
	}
	switch name {
	case "get_clip_details":
		stage("查看片段参数")
		a, _ := decode[struct {
			ClipIDs []string `json:"clipIds"`
		}](args)
		var clips []any
		for i, id := range a.ClipIDs {
			if i >= 20 {
				break
			}
			if t, _, c := p.FindClip(id); c != nil {
				clips = append(clips, map[string]any{"trackId": t.ID, "track": t.Name, "clip": c})
			}
		}
		ts.looked = appendOnce(ts.looked, fmt.Sprintf("看了 %d 个片段的参数", len(clips)))
		return map[string]any{"ok": true, "clips": clips}
	case "find_shots":
		a, _ := decode[struct {
			Query   string `json:"query"`
			MediaID string `json:"mediaId"`
			Limit   int    `json:"limit"`
		}](args)
		stage("找镜头")
		if a.Query != "" {
			ts.looked = appendOnce(ts.looked, "找了「"+clip(a.Query, 16)+"」的镜头")
		} else {
			ts.looked = appendOnce(ts.looked, "看了素材镜头")
		}
		return map[string]any{"ok": true, "shots": e.findShots(p, a.Query, a.MediaID, a.Limit)}
	case "search_music":
		a, _ := decode[struct{ Query, Kind string }](args)
		if a.Kind == "" {
			a.Kind = "音乐"
		}
		stage("找" + a.Kind)
		ts.looked = appendOnce(ts.looked, "在音乐音效库里找了「"+clip(a.Query, 16)+"」")
		r := e.Music.Search(a.Query, a.Kind, 1, 12)
		return map[string]any{"ok": true, "items": r.Items, "total": r.Total}
	case "import_music":
		a, _ := decode[struct{ ID string }](args)
		stage("导入音乐")
		m, err := e.Music.Import(context.Background(), pid, Actor{Kind: "agent", Name: "AI 对话"}, a.ID)
		if err != nil {
			return fail(err)
		}
		ts.looked = appendOnce(ts.looked, "导入了「"+clip(m.Name, 16)+"」")
		return map[string]any{"ok": true, "mediaId": m.ID, "name": m.Name, "durationUs": m.DurationUs}
	case "propose_plan":
		stage("检查修改计划")
		a, err := decode[struct {
			Title   string      `json:"title"`
			Summary string      `json:"summary"`
			Steps   []*PlanStep `json:"steps"`
		}](args)
		if err != nil {
			return fail(fmt.Errorf("参数格式不对：%v", err))
		}
		if len(a.Steps) == 0 {
			return fail(errors.New("计划没有步骤"))
		}
		if len(a.Steps) > 300 {
			return fail(errors.New("步骤太多（最多 300 步），请合并或缩小范围"))
		}
		for i, s := range a.Steps {
			if s == nil || s.Op.Type == "" {
				return fail(fmt.Errorf("第 %d 步缺少 op.type", i+1))
			}
			if len(s.Op.Args) == 0 {
				s.Op.Args = json.RawMessage("{}")
			}
		}
		// 先在副本上预演：有错直接告诉模型改，不让用户看到会失败的计划
		if _, err := dryRun(restore(snapshot(p)), a.Steps); err != nil {
			return fail(err)
		}
		if ts.planID != "" { // 同一轮重新提交：替换上一份
			_ = e.DiscardPlan(ts.planID)
		}
		plan, err := e.submitPlan(pid, "花花 Agent", firstNonEmpty(a.Title, "对话改片"), a.Summary, a.Steps, true)
		if err != nil {
			return fail(err)
		}
		ts.planID = plan.ID
		n := map[string]int{}
		for _, m := range plan.Marks {
			n[m.Kind]++
		}
		return map[string]any{"ok": true, "planId": plan.ID, "steps": len(plan.Steps), "changed": n["change"], "added": n["add"], "deleted": n["delete"],
			"note": "计划已交给用户确认，回复里简短说明改了什么，并提醒点「应用」"}
	}
	return fail(fmt.Errorf("没有这个工具：%s", name))
}

func appendOnce(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

type shotHit struct {
	MediaID string  `json:"mediaId"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	InUs    int64   `json:"inUs"`
	OutUs   int64   `json:"outUs"`
	Desc    string  `json:"desc,omitempty"`
	Speech  string  `json:"speech,omitempty"`
	Score   float64 `json:"score,omitempty"`
	Used    int     `json:"usedOnTimeline,omitempty"`
}

func (e *Engine) findShots(p *Project, query, mediaID string, limit int) []shotHit {
	if limit <= 0 || limit > 30 {
		limit = 8
	}
	used := map[string]int{}
	p.eachClip(func(_ *Track, c *Clip) {
		if c.MediaID != "" {
			used[c.MediaID]++
		}
	})
	var hits []shotHit
	for oi, m := range p.Media {
		if m.Kind == "audio" || (mediaID != "" && m.ID != mediaID) {
			continue
		}
		an := e.analysisOf(p.ID, m.ID)
		list := []Shot{{InUs: 0, OutUs: m.DurationUs}}
		if m.Kind == "image" {
			list[0].OutUs = defaultImageDur.Load()
		}
		if an != nil && len(an.Shots) > 0 {
			list = an.Shots
		}
		for _, sh := range list {
			h := shotHit{MediaID: m.ID, Name: m.Name, Kind: m.Kind, InUs: sh.InUs, OutUs: sh.OutUs, Desc: sh.Desc, Used: used[m.ID]}
			if an != nil {
				var sp []string
				for _, sg := range an.Speech {
					if sg.EndUs > sh.InUs && sg.StartUs < sh.OutUs {
						sp = append(sp, sg.Text)
					}
				}
				h.Speech = clip(strings.Join(sp, " "), 60)
			}
			if query != "" {
				h.Score = kwScore(query, shotRef{m: m, order: oi, shot: sh})
				if h.Speech != "" {
					h.Score = math.Max(h.Score, lcsRatio(normText(query), normText(h.Speech)))
				}
				h.Score = math.Round(h.Score*100) / 100
			}
			hits = append(hits, h)
		}
	}
	if query != "" {
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// ---------- 提示词 ----------

const chatSystem = `你是「花花剪辑」里的 AI 剪辑助手，用户在剪辑台右侧用一句话让你改片。

做事方式：
1. 先看下面的「当前草稿」概览弄清楚用户指的是哪些片段。用户说「这段 / 这个 / 它」指选中的片段；没有选中时指播放头所在的主轨片段。「第三段」指主轨第 3 段。
2. 要改时间线：调用 propose_plan 提交一份完整的修改计划。计划不会立即执行，用户确认后点「应用」才执行，可以整组撤销。
   回复里不要说「已经改好了」，而是用一两句话说明计划改了什么，提醒用户点「应用」。
3. 只是提问、闲聊，或者做不到（比如素材里没有对应的画面）：直接用文字回答，说明原因并给出建议，不要提交计划。
4. 回复用中文，简短（三句以内），不要输出 JSON，不要提片段 ID。

常见需求的做法：
- 换镜头：先 find_shots 按画面描述找，再用 replace_clip 换（位置、时长、调色都保留）。没有画面描述时按素材文件名判断。
- 配乐 / 音效：先 search_music 找（kind=音乐 或 音效），挑一个 import_music 导入拿到 mediaId，再在计划里 add_clip 放到音频轨（配乐一般从 0 开始铺满，音效放在对应镜头处）。
- 改字幕样式：对「字幕」轨的每条字幕 set_clip，patch 里只写要改的 style 字段（如 {"style":{"color":"#FFD400","stroke":"#000000","strokeWidth":0.15}}），其它样式会保留。
- 节奏快一点：空镜 / B-roll 提速到 1.2–1.5 倍或剪短，口播片段不要超过 1.2 倍；节奏慢一点则相反。
- 开头加标题：add_text，startUs 0，durationUs 2500000 左右，style {"size":0.085,"bold":true}，y 0.55。
- 调色、动画、转场、音量、淡入淡出：set_clip 的 patch。
- 删除片段：delete_clips（主轨会自动补位）。调整主轨顺序：move_clip。
- 时间参数单位是微秒（1 秒 = 1000000）。主轨是磁吸的：主轨片段的 startUs 表示插入位置。
- 一个计划里步骤之间互不影响时可以并行执行；后一步依赖前一步新建的片段时用 ref 引用。`

var (
	opRefOnce sync.Once
	opRefText string
)

// opReference 从 MCP 工具定义生成操作表，和外部编程工具看到的是同一份说明。
func opReference() string {
	opRefOnce.Do(func() {
		var sb strings.Builder
		sb.WriteString("propose_plan 的 op.type 可用的操作（args 为参数）：\n")
		ops := map[string]bool{}
		for _, t := range OpTypes {
			ops[t] = true
		}
		for _, t := range mcpTools() {
			if !ops[t.Name] {
				continue
			}
			fmt.Fprintf(&sb, "- %s：%s", t.Name, t.Description)
			props, _ := t.InputSchema["properties"].(map[string]any)
			req := map[string]bool{}
			if r, ok := t.InputSchema["required"].([]string); ok {
				for _, k := range r {
					req[k] = true
				}
			}
			keys := make([]string, 0, len(props))
			for k := range props {
				if k != "projectId" {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			var parts []string
			for _, k := range keys {
				d, _ := props[k].(map[string]any)
				desc, _ := d["description"].(string)
				mark := ""
				if req[k] {
					mark = "*"
				}
				parts = append(parts, fmt.Sprintf("%s%s（%s）", k, mark, clip(desc, 60)))
			}
			if len(parts) > 0 {
				sb.WriteString(" 参数：" + strings.Join(parts, "，"))
			}
			sb.WriteString("\n")
		}
		sb.WriteString("（* 为必填）")
		opRefText = sb.String()
	})
	return opRefText
}

func secs(us int64) string { return fmt.Sprintf("%.2fs", float64(us)/float64(Second)) }

// projectBrief 给模型看的时间线概览：文字版，片段按轨道列出，只写非默认的参数。
func (e *Engine) projectBrief(p *Project, cc ChatContext) string {
	var sb strings.Builder
	tpl := map[string]string{"talk": "口播", "sell": "带货", "vlog": "Vlog", "mix": "混剪", "drama": "短剧 / 影视解说", "free": "自由剪辑"}[p.Template]
	fmt.Fprintf(&sb, "## 当前草稿\n「%s」画幅 %s（%d×%d，%d fps），总长 %s", p.Name, p.Ratio, p.Width, p.Height, p.FPS, secs(p.DurationUs()))
	if tpl != "" {
		sb.WriteString("，成片类型：" + tpl)
	}
	sb.WriteString("\n")
	if strings.TrimSpace(p.Script) != "" {
		sb.WriteString("剧本 / 文案：" + clip(strings.ReplaceAll(strings.TrimSpace(p.Script), "\n", " / "), 500) + "\n")
	}

	sb.WriteString("\n### 素材\n")
	if len(p.Media) == 0 {
		sb.WriteString("（素材库是空的）\n")
	}
	for _, m := range p.Media {
		kind := map[string]string{"video": "视频", "audio": "音频", "image": "图片"}[m.Kind]
		fmt.Fprintf(&sb, "- %s「%s」%s", m.ID, m.Name, kind)
		if m.Kind != "image" {
			sb.WriteString(" " + secs(m.DurationUs))
		}
		if m.Source == "ai" {
			sb.WriteString(" AI 生成")
		}
		an := e.analysisOf(p.ID, m.ID)
		if an != nil {
			if an.BPM > 0 {
				fmt.Fprintf(&sb, " 节拍 %.0f BPM", an.BPM)
			}
			if len(an.Speech) > 0 {
				var sp []string
				for _, s := range an.Speech {
					sp = append(sp, s.Text)
				}
				sb.WriteString(" 人声：「" + clip(strings.Join(sp, " "), 60) + "」")
			}
			if m.Kind != "audio" && len(an.Shots) > 0 {
				var shots []string
				for i, sh := range an.Shots {
					if i >= 8 {
						shots = append(shots, fmt.Sprintf("…共 %d 个镜头", len(an.Shots)))
						break
					}
					d := sh.Desc
					if d == "" {
						d = "未描述"
					}
					shots = append(shots, fmt.Sprintf("[%s–%s %s]", secs(sh.InUs), secs(sh.OutUs), clip(d, 24)))
				}
				sb.WriteString(" 镜头：" + strings.Join(shots, " "))
			}
		} else if m.Kind == "video" {
			sb.WriteString("（未分析画面）")
		}
		sb.WriteString("\n")
	}

	sb.WriteString("\n### 时间线（从上到下）\n")
	listed := 0
	where := map[string]string{}
	for _, t := range p.Tracks {
		kind := map[TrackKind]string{TrackVideo: "画面", TrackAudio: "音频", TrackText: "文字", TrackSticker: "贴纸", TrackEffect: "特效"}[t.Kind]
		flags := ""
		if t.Main {
			flags += " 主轨（磁吸）"
		}
		if t.Muted {
			flags += " 静音"
		}
		if t.Locked {
			flags += " 锁定"
		}
		if t.Hidden {
			flags += " 隐藏"
		}
		fmt.Fprintf(&sb, "[轨道 %s「%s」%s%s，%d 个片段]\n", t.ID, t.Name, kind, flags, len(t.Clips))
		isCap := t.Name == "字幕"
		for i, c := range t.Clips {
			where[c.ID] = fmt.Sprintf("「%s」第 %d 段", t.Name, i+1)
			if listed >= chatMaxClips || (isCap && i >= chatMaxCaption) {
				fmt.Fprintf(&sb, "  …还有 %d 个片段（用 get_clip_details 按 ID 查）\n", len(t.Clips)-i)
				break
			}
			listed++
			fmt.Fprintf(&sb, "  %d. %s %s–%s %s\n", i+1, c.ID, secs(c.StartUs), secs(c.EndUs()), clipBrief(p, c))
		}
	}
	if len(p.Tracks) == 0 {
		sb.WriteString("（时间线是空的）\n")
	}
	if len(p.Markers) > 0 {
		var ms []string
		for _, m := range p.Markers {
			ms = append(ms, secs(m.AtUs)+" "+m.Label)
		}
		sb.WriteString("标记点：" + strings.Join(ms, "，") + "\n")
	}

	sb.WriteString("\n### 用户现在的状态\n")
	fmt.Fprintf(&sb, "播放头：%s", secs(cc.PlayheadUs))
	if mt := p.MainTrack(); mt != nil {
		for i, c := range mt.Clips {
			if cc.PlayheadUs >= c.StartUs && cc.PlayheadUs < c.EndUs() {
				fmt.Fprintf(&sb, "（在主轨第 %d 段 %s 上）", i+1, c.ID)
			}
		}
	}
	sb.WriteString("\n")
	var sel []string
	for _, id := range cc.Selection {
		if w, ok := where[id]; ok {
			sel = append(sel, id+" "+w)
		}
	}
	if len(sel) > 0 {
		sb.WriteString("选中的片段：" + strings.Join(sel, "；") + "\n")
	} else {
		sb.WriteString("没有选中片段\n")
	}
	return sb.String()
}

func clipBrief(p *Project, c *Clip) string {
	var parts []string
	switch c.Kind {
	case "text", "caption":
		parts = append(parts, "文字「"+clip(c.Text, 30)+"」")
		if c.Style != nil && c.Style.Color != "" && !strings.EqualFold(c.Style.Color, "#FFFFFF") {
			parts = append(parts, "颜色 "+c.Style.Color)
		}
	case "solid":
		parts = append(parts, "色块 "+c.Color)
	default:
		name := c.Name
		if m := p.FindMedia(c.MediaID); m != nil {
			name = m.Name
		}
		kind := map[string]string{"video": "视频", "image": "图片", "audio": "音频"}[c.Kind]
		parts = append(parts, fmt.Sprintf("%s「%s」", kind, name))
		if c.Kind != "image" {
			parts = append(parts, "入点 "+secs(c.InUs))
		}
	}
	if c.Ramp != nil {
		parts = append(parts, "曲线变速 "+firstNonEmpty(c.Ramp.Preset, "自定义"))
	} else if c.Speed > 0 && math.Abs(c.Speed-1) > 1e-3 {
		parts = append(parts, fmt.Sprintf("%.2g 倍速", c.Speed))
	}
	if c.Reversed {
		parts = append(parts, "倒放")
	}
	if c.Kind == "video" || c.Kind == "audio" {
		if c.Volume == 0 {
			parts = append(parts, "静音")
		} else if math.Abs(c.Volume-1) > 1e-3 {
			parts = append(parts, fmt.Sprintf("音量 %.0f%%", c.Volume*100))
		}
	}
	if c.Grade != nil && c.Grade.Look != "" {
		parts = append(parts, "滤镜 "+c.Grade.Look)
	}
	if c.Anim != nil {
		for _, a := range []string{c.Anim.In, c.Anim.Out, c.Anim.Combo} {
			if a != "" {
				parts = append(parts, "动画 "+a)
			}
		}
	}
	if c.Transition != nil {
		parts = append(parts, "转场 "+c.Transition.Kind)
	}
	if len(c.Keyframes) > 0 {
		parts = append(parts, fmt.Sprintf("%d 个关键帧", len(c.Keyframes)))
	}
	if len(c.Effects) > 0 {
		parts = append(parts, "特效 "+strings.Join(c.Effects, "、"))
	}
	if c.Kind == "effect" && c.Mask != nil {
		parts = append(parts, "只作用于指定区域")
	}
	for _, f := range c.FX {
		name := f.Effects[0]
		if f.Mask != nil {
			name += "（指定区域）"
		}
		parts = append(parts, "附带特效 "+name+" "+f.ID)
	}
	return strings.Join(parts, "，")
}
