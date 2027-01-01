package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// Reuse the toolbox's one-shot login, not the old editor gateway settings.
// The dialog login is in memory only. Clear on logout or account switch.
func (h *AIHub) currentDialogLogin() (soundSession, error) {
	h.toolboxIdentity()
	h.mu.Lock()
	defer h.mu.Unlock()
	login := h.dialogSession
	if login.Token == "" || login.Base == "" || soundBase(login.Base) != login.Base {
		return soundSession{}, errSoundLogin
	}
	claims := tokenClaims(login.Token)
	if firstNonEmpty(claims.UserID, claims.Sub, login.User) == "" {
		return soundSession{}, errSoundLogin
	}
	if exp := claims.Exp; exp > 0 && time.Now().Unix() >= exp {
		return soundSession{}, errSoundExpired
	}
	return login, nil
}

type dialogAvailability struct {
	Fees    *cutjob.DialogFees `json:"fees,omitempty"`
	Film    *filmSettings      `json:"film,omitempty"` // 站长给一键成片开了哪些步骤
	Ready   bool               `json:"ready"`
	Model   string             `json:"model,omitempty"`
	Message string             `json:"message,omitempty"`
}

var errDialogQuota = errors.New("模型渠道请求过于频繁或额度不足，请稍后重试或联系站长检查渠道")

func (h *AIHub) dialogRequest(ctx context.Context, login soundSession, turn *cutjob.DialogTurn, out any) error {
	var body io.Reader
	method := http.MethodGet
	if turn != nil {
		data, err := json.Marshal(turn)
		if err != nil || len(data) > 1<<20 {
			return errors.New("时间线过长，请分段处理")
		}
		body = bytes.NewReader(data)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, login.Base+"/api/v1/cut/dialog", body)
	if err != nil {
		return errSoundLogin
	}
	req.Header.Set("Content-Type", "application/json")
	if turn != nil && turn.EditVersion == cutjob.DialogV2 {
		req.Header.Set("Accept", "text/event-stream")
	}
	req.Header.Set("Authorization", "Bearer "+login.Token)
	client := http.Client{Timeout: 95 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("无法连接对话改片服务，请检查网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK && turn != nil && turn.EditVersion == cutjob.DialogV2 {
		result, ok := out.(*cutjob.DialogResult)
		if !ok {
			return errDialogCutOff
		}
		return h.readDialogEvents(ctx, resp, login, turn, result)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if err != nil || len(data) >= 128<<10 || bytes.Contains(data, []byte(login.Token)) {
		return errors.New("改片响应异常，请重新发送")
	}
	if active, err := h.currentDialogLogin(); err != nil || login != active {
		return errors.New("工具箱账号已切换，请重新发送")
	}
	if resp.StatusCode != http.StatusOK {
		switch resp.StatusCode {
		case 401:
			return errSoundExpired
		case 403:
			return errors.New("当前账号没有花花剪辑权限")
		case 404:
			return errors.New("服务器还未升级到支持对话改片的版本")
		case 429:
			return errDialogQuota
		case 409, 422, 502, 503:
			var msg struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(data, &msg) == nil && len(msg.Error) > 0 && len(msg.Error) <= 400 && safeSoundText(msg.Error) {
				return errors.New(msg.Error)
			}
		}
		return errors.New("对话改片暂不可用，请稍后重试")
	}
	if json.Unmarshal(data, out) != nil {
		return errors.New("未收到完整改片方案，请重新发送")
	}
	return nil
}

func (s *Server) dialogStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	login, err := s.E.AI.currentDialogLogin()
	var status dialogAvailability
	if err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
		defer cancel()
		err = s.E.AI.dialogRequest(ctx, login, nil, &status)
	}
	if err != nil {
		status = dialogAvailability{Message: err.Error()}
	} else if !status.Ready && status.Message == "" {
		status.Message = "对话改片未开启或模型未就绪，请联系站长"
	}
	writeJSON(w, 200, status)
}

func (s *Server) sendDialog(w http.ResponseWriter, r *http.Request) {
	var a struct {
		Text string `json:"text"`
		Rev  *int64 `json:"rev"`
		ChatContext
	}
	if !readJSON(w, r, &a) {
		return
	}
	if a.Rev == nil {
		writeJSON(w, 400, map[string]string{"error": "请先刷新当前草稿"})
		return
	}
	st, err := s.E.SendDialog(r.PathValue("id"), *a.Rev, a.Text, a.ChatContext)
	reply(w, st, err)
}

func (e *Engine) SendDialog(pid string, rev int64, text string, cc ChatContext) (*ChatState, error) {
	login, err := e.AI.currentDialogLogin()
	if err != nil {
		return nil, err
	}
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	if p.Rev != rev {
		return nil, errors.New("草稿刚刚发生变化，请核对时间线后重新发送")
	}
	script := p.Script // 一键成片只在本机用剧本，不受下面的长度限制
	// p is a detached snapshot. Keep unrelated scripts off the wire.
	if !strings.Contains(text, "剧本") && !strings.Contains(text, "脚本") {
		p.Script = ""
	} else if _, film := filmRequest(text); film {
		p.Script = ""
	} else if len(p.Script) > 60000 {
		return nil, errors.New("本次引用的剧本过长，请分段处理")
	}
	in, err := e.roughInput(context.Background(), p, []string{"cut.agent"}, nil)
	if err != nil {
		return nil, err
	}
	direct := e.GetSettings().DialogAutoApply
	if _, film := filmRequest(text); film {
		cc.Selection = nil // 一键成片用全部素材，和时间线上选中了什么无关
	}
	turn := cutjob.DialogTurn{EditVersion: cutjob.DialogV2, Rates: map[string]float64{}, Translate: cc.Translate, Instruction: strings.TrimSpace(text), PlayheadUs: cc.PlayheadUs, Selected: cc.Selection, Clips: in.Clips}
	cmd := p.studioSelection(&turn)
	if cc.FilmQuote != nil && (cmd == nil || !cmd.filmPreset) {
		return nil, errors.New("请检查成片信息，从指令示例中重新选择 Skill")
	}
	if cmd != nil && cmd.comic {
		cmd.film = &filmAsk{script: script, keepMain: cmd.keepMain}
	}
	turn.Script = in.Script
	turn.Volumes = make(map[string]float64)
	for _, track := range p.Tracks {
		for _, clip := range track.Clips {
			if clip.Kind == "audio" || clip.Kind == "video" {
				turn.Volumes[clip.ID] = clip.Volume
				if clip.Speed > 0 {
					turn.Rates[clip.ID] = clip.Speed
				}
			}
			if track.Main {
				turn.Main = append(turn.Main, clip.ID)
			}
		}
	}
	turn.Tighten = turn.TightenScope() != "" && cutjob.WantsTighten(turn.Instruction)
	for _, m := range in.Sources {
		if len(in.Clips) == 0 && m.Kind == "video" && m.Duration > 0 {
			turn.Bin = append(turn.Bin, m)
		}
		if m.Kind == "audio" && m.Duration > 0 {
			turn.Sources = append(turn.Sources, m)
		}
	}
	if len(turn.Clips) == 0 && len(turn.Bin) == 0 {
		return nil, errors.New("请先导入视频或添加时间线片段")
	}
	if cmd != nil && cmd.comic {
		turn.Bin = turn.Bin[:min(len(turn.Bin), 256)] // 一键成片直接读素材库，不受排片条数限制
	}
	if len(turn.Bin) > 256 {
		return nil, errors.New("一次最多排 256 份素材，请分批导入")
	}
	if !turn.Valid() {
		return nil, errors.New("请检查所选片段和时间线，单次指令最多 4000 字")
	}
	cc.local = cmd != nil
	return e.startChat(p, turn.Instruction, cc, login.owner(), func(ctx context.Context, history []*ChatMsg, user *ChatMsg, stage func(string)) *ChatMsg {
		msg := &ChatMsg{ID: newID("msg"), Role: "assistant", At: time.Now()}
		for i := max(0, len(history)-4); i < len(history); i++ {
			m := history[i]
			// Never send library filenames, subtitle edits, or other local
			// instructions in a subsequent model turn.
			if m.Local || m.Error != "" {
				continue
			}
			content := m.Text
			if m.PlanID != "" {
				if plan, err := e.GetPlan(m.PlanID); err == nil && plan.Status != "failed" {
					content = plan.Summary + "（" + planStatusText(plan) + "）"
				}
			}
			if content == "" {
				continue
			}
			prev := []rune(m.Role + " " + content)
			turn.Context = append(turn.Context, string(prev[:min(len(prev), 500)]))
		}
		var steps []*PlanStep
		var notice string
		var audio *dialogAudioPlan
		var err error
		if cmd != nil {
			msg.Local = true
			stage("正在核对对话改片权限")
			var access dialogAvailability
			if access, err = e.readDialogAccess(ctx, login); err == nil {
				cmd.fees = access.Fees
				if cmd.film != nil && access.Film != nil {
					cmd.film.set = access.Film.Comic
				}
				if err = cmd.checkFilmQuote(cc.FilmQuote, p, turn); err == nil {
					steps, notice, audio, err = e.planStudio(ctx, login, p, turn, cmd, history, msg, stage)
				}
			}
		} else {
			var result cutjob.DialogResult
			stage("正在分析时间线")
			err := e.AI.dialogRequest(ctx, login, &turn, &result)
			if ctx.Err() != nil {
				msg.Error = "已停止，本轮没有改动草稿"
				return msg
			}
			if err != nil {
				msg.Error = err.Error()
				return msg
			}
			if result.Reply != "" && len(result.Actions) == 0 {
				msg.Text = result.Reply
				return msg
			}
			if result.Reply != "" || turn.ValidateActions(result.Actions) != cutjob.ActionOK {
				msg.Error = "方案和当前时间线不符，请调整指令"
				return msg
			}
			steps, notice, err = e.planDialog(ctx, login, p, turn, result.Actions, stage)
		}
		if err != nil {
			msg.Error = err.Error()
			if ctx.Err() != nil {
				msg.Error = "本轮已停止或超时，没有改动草稿"
			}
			return msg
		}
		if len(steps) == 0 {
			msg.Text = firstNonEmpty(notice, "没有可以应用的新改动")
			return msg
		}
		if current, err := e.AI.currentDialogLogin(); err != nil || current != login {
			msg.Error = "工具箱账号已切换，请重新发送"
			return msg
		}
		stage("正在预演改片步骤")
		if ctx.Err() != nil {
			msg.Error = "已停止，本轮没有改动草稿"
			return msg
		}
		plan, err := e.submitPlanAt(p.ID, "对话改片", "改片方案", dialogSummary(steps), steps, true, &rev, func(plan *EditPlan) {
			plan.Notice = notice
			plan.audio = audio
			if cmd != nil && cmd.report != nil {
				plan.Film, plan.film = cmd.report, cmd.film
				plan.Title, plan.Summary = "一键成片预览", filmTitle(cmd.report)
			}
			plan.dialogOwner = login.owner()
			plan.DialogExport = steps[len(steps)-1].Op.Type == opExport
			plan.DialogDirect = direct && (cmd == nil || !cmd.manualOnly) && e.Settings.DialogAutoApply && (!plan.DialogExport || len(steps) > 1) && !wantPreview.MatchString(turn.Instruction)
			if plan.DialogDirect {
				plan.directContext = ctx
			}
			if plan.DialogExport {
				plan.Title = "确认导出成片"
				if len(steps) > 1 {
					plan.Title = "改片方案 · 可选导出"
				}
			}
		})
		if err != nil {
			msg.Error = "时间线已变更或片段无法按要求编辑，请核对后重试"
			return msg
		}
		if ctx.Err() != nil && plan.Status != "done" {
			if plan.Status == "pending" {
				_ = e.DiscardPlan(plan.ID)
			} else if plan.DialogDirect {
				_ = e.StopPlan(plan.ID)
			}
			msg.Error = "已停止，本轮没有改动草稿"
			return msg
		}
		msg.PlanID = plan.ID
		return msg
	})
}

// Derive the preview from validated actions, never from model prose.
func dialogStep(p *Project, a cutjob.Action) string {
	var target string
	if a.ClipID != "" {
		if _, _, c := p.FindClip(a.ClipID); c != nil {
			target = secs(c.StartUs) + " 处的片段"
		}
	}
	quote := func(s string) string {
		t := []rune(strings.Join(strings.Fields(s), " "))
		if len(t) > 26 {
			t = append(t[:26], '…')
		}
		return "「" + string(t) + "」"
	}
	switch a.Kind {
	case "volume":
		return target + "音量调至 " + strconv.FormatFloat(math.Round(*a.Volume*10000)/100, 'f', -1, 64) + "%"
	case "trim":
		return "将" + target + "裁至 " + secs(a.At)
	case "split":
		return "在 " + secs(a.At) + " 分割" + target
	case "move":
		return "将" + target + "移到 " + secs(a.At)
	case "delete":
		return "删除" + target + "，保留空隙"
	case "subtitle":
		return "将" + target + "文字改为" + quote(a.Text)
	case "caption":
		return "在 " + secs(a.At) + " 添加 " + secs(a.Duration) + " 字幕" + quote(a.Text)
	case "music", "sfx":
		kind := "音效"
		if a.Kind == "music" {
			kind = "音乐"
		}
		return "在 " + secs(a.At) + " 添加 " + secs(a.Duration) + " " + kind
	case "transition":
		name := map[string]string{"dissolve": "叠化", "fade_black": "黑场", "wipe_left": "左擦除", "wipe_right": "右擦除", "zoom": "缩放", "flash": "闪白", "glitch": "故障"}[a.Transition]
		return "为" + target + "添加 " + secs(a.Duration) + " " + name + "转场"
	}
	return "调整片段"
}

func dialogSummary(steps []*PlanStep) string {
	var labels []string
	for _, s := range steps[:min(3, len(steps))] {
		labels = append(labels, s.Label)
	}
	summary := strings.Join(labels, "，")
	if len(steps) > len(labels) {
		summary += fmt.Sprintf("等共 %d 步", len(steps))
	}
	return summary
}
