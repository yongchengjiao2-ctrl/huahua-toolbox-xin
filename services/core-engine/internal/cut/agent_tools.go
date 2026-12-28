package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/speech"
)

// 本机执行模型要的工具。工具名必须在云端返回的白名单里；素材名、字幕、台词都只当数据返回。

type toolOutput struct {
	Value  any    // 返回给模型的内容
	Image  []byte // 可选的一张图
	MIME   string
	Media  string // 图来自哪份素材
	Say    string // 对话里显示的一行
	AtUs   *int64
	Times  []float64
	Submit bool // 计划已交给用户，规划结束
}

func ok(kv ...any) map[string]any {
	out := map[string]any{"ok": true}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func sec(us int64) float64  { return math.Round(float64(us)/1e4) / 100 }
func micro(s float64) int64 { return int64(math.Round(s * 1e6)) }
func strict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("参数不对：%v", err)
	}
	return nil
}

// runTools 做完最后一轮里还没有结果的工具。返回 true 表示规划已经结束。
func (e *Engine) runTools(ctx context.Context, s *agentSession) bool {
	for {
		s.mu.Lock()
		if s.Status != agentPlanning {
			s.mu.Unlock()
			return true
		}
		if len(s.Rounds) == 0 {
			s.mu.Unlock()
			return false
		}
		round := &s.Rounds[len(s.Rounds)-1]
		if len(round.Results) >= len(round.Calls) {
			s.mu.Unlock()
			return false
		}
		call := round.Calls[len(round.Results)]
		s.Doing = agentDoing(s.work, call)
		s.mu.Unlock()
		e.pushAgent(s)

		tool, known := cutjob.FindTool(call.Name)
		var out toolOutput
		var err error
		switch {
		case call.Problem == cutjob.CallDenied || !known || !slices.Contains(agentAbilities, call.Name):
			err = errors.New("这个 Skill 没有开放这个工具，请用已开放的工具完成，做不到就如实说明")
		case call.Problem != "":
			err = errors.New("参数没有写完整，内容可能太长。请拆成几次调用")
		default:
			out, err = e.agentTool(ctx, s, call)
		}
		if ctx.Err() != nil {
			return true
		}
		var refused *agentSubmitError
		if errors.As(err, &refused) {
			e.agentTurnFailed(s, refused.error)
			return true
		}
		if out.Submit && err == nil {
			// 等待确认的状态由计划事件写入
			e.updateAgent(s, func() { s.noteLocked(AgentActivity{Kind: "plan", Tool: call.Name, Text: out.Say}) })
			return true
		}
		e.updateAgent(s, func() {
			if s.Status != agentPlanning {
				return
			}
			line := AgentActivity{Kind: "edit", Tool: call.Name, Text: out.Say, Media: out.Media, AtUs: out.AtUs}
			if known && tool.ReadOnly {
				line.Kind = "read"
			}
			reply := agentReply{Call: call.ID}
			s.countRetryLocked(call, known && tool.ReadOnly, err)
			if err != nil {
				answer := map[string]any{"ok": false, "error": err.Error()}
				if s.Retries > 0 {
					answer["hint"] = fmt.Sprintf("同样的参数已经连续失败 %d 次，再试结果也不会变。请先读取最新状态，换参数或换做法；做不到就如实告诉用户", s.Retries+1)
				}
				reply.Text = agentJSON(answer)
				line.Error, line.Text = true, "没做成："+firstNonEmpty(tool.Label, "未知操作")
			} else {
				reply.Text = agentJSON(out.Value)
				if len(out.Image) > 0 {
					if n := e.keepShotLocked(s, out.Image); n > 0 {
						reply.Shots = []agentShot{{N: n, MIME: out.MIME, Media: out.Media}}
						line.Kind, line.Look = "look", n
						for _, t := range out.Times {
							line.Times = append(line.Times, micro(t))
						}
					}
				}
				if line.Text == "" {
					line.Text = tool.Label
				}
			}
			s.noteLocked(line)
			r := &s.Rounds[len(s.Rounds)-1]
			r.Results = append(r.Results, reply)
		})
	}
}

// countRetryLocked 数同一工具、同样参数、同样错误连续出现了几次。中间只读取信息不算换了做法。
func (s *agentSession) countRetryLocked(call cutjob.AgentCall, readOnly bool, err error) {
	var args any
	_ = json.Unmarshal(call.Args, &args)
	try := call.Name + agentJSON(args)
	switch {
	case err != nil && s.Failed == try+err.Error():
		s.Retries++
	case err != nil:
		s.Failed, s.Retries = try+err.Error(), 0
	case !readOnly || strings.HasPrefix(s.Failed, try):
		s.Failed, s.Retries = "", 0
	}
}

func agentJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return `{"ok":false,"error":"结果无法读取"}`
	}
	return strings.TrimSpace(b.String())
}

func agentDoing(p *Project, call cutjob.AgentCall) string {
	var a struct {
		MediaID string `json:"mediaId"`
	}
	_ = json.Unmarshal(call.Args, &a)
	name := ""
	if p != nil {
		if m := p.FindMedia(a.MediaID); m != nil {
			name = "「" + clip(m.Name, 20) + "」"
		}
	}
	t, _ := cutjob.FindTool(call.Name)
	if call.Name == "look_at_media" {
		return "正在看" + firstNonEmpty(name, "素材")
	}
	return "正在" + firstNonEmpty(t.Label, "处理") + name
}

// agentTool 执行一个工具。读的工具看草案副本，改的工具只动草案副本。
func (e *Engine) agentTool(ctx context.Context, s *agentSession, call cutjob.AgentCall) (out toolOutput, err error) {
	e.syncAgentMedia(s)
	s.mu.Lock()
	work, pid := s.work, s.ProjectID
	s.mu.Unlock()
	if work == nil {
		return out, errors.New("草案已丢失")
	}
	raw := call.Args
	media := func(id string) (*Media, error) {
		if m := work.FindMedia(id); m != nil {
			return m, nil
		}
		return nil, errors.New("没有这份素材，用 list_media 查看编号")
	}
	switch call.Name {
	case "get_project":
		var a struct {
			TrackID  string `json:"trackId"`
			From, To *float64
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		out.Value, out.Say = agentTimeline(work, a.TrackID, a.From, a.To), "读了时间线"
	case "list_media":
		out.Value, out.Say = e.agentMedia(work), fmt.Sprintf("读了素材列表，共 %d 份", len(work.Media))
	case "look_at_media":
		var a lookArgs
		if err = strict(raw, &a); err != nil {
			return
		}
		m, err := media(a.MediaID)
		if err != nil {
			return out, err
		}
		v, err := e.lookAtMedia(ctx, m, a.Frames, a.Times)
		if err != nil {
			return out, err
		}
		value := ok("mediaId", m.ID, "picture", v.Text)
		if note := m.SceneNote(); note != "" {
			value["savedNote"] = note
		}
		return toolOutput{Value: value, Image: v.JPEG, MIME: "image/jpeg", Media: m.ID, Times: v.Times, Say: "看了「" + clip(m.Name, 24) + "」"}, nil
	case "note_media":
		var a struct {
			MediaID string `json:"mediaId"`
			Text    string `json:"text"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		m, err := media(a.MediaID)
		if err != nil {
			return out, err
		}
		if err = e.saveMediaNote(pid, m.ID, a.Text); err != nil {
			return out, err
		}
		e.syncAgentMedia(s)
		return toolOutput{Value: ok(), Media: m.ID, Say: "记下「" + clip(m.Name, 24) + "」的画面"}, nil
	case "get_frame":
		var a struct {
			At float64 `json:"at"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		at := micro(a.At)
		b, note, err := e.renderStill(ctx, work, at)
		if err != nil {
			return out, err
		}
		if b, err = cutjob.JPEG(b); err != nil {
			return out, errors.New("画面转换失败")
		}
		value := ok("at", a.At, "picture", fmt.Sprintf("成片 %.2f 秒的画面", a.At))
		if note != "" {
			value["note"] = note
		}
		return toolOutput{Value: value, Image: b, MIME: "image/jpeg", AtUs: &at, Say: fmt.Sprintf("看了成片 %.1f 秒", a.At)}, nil
	case "get_transcript":
		return e.agentTranscript(ctx, s, work, raw)
	case "search_media":
		var a struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if strings.TrimSpace(a.Query) == "" {
			return out, errors.New("请写要找什么")
		}
		out.Value, out.Say = ok("hits", e.agentSearch(work, a.Query, a.Limit)), "找了「"+clip(a.Query, 16)+"」"
	case "analyze_media":
		var a struct {
			MediaID string `json:"mediaId"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		m, err := media(a.MediaID)
		if err != nil {
			return out, err
		}
		v, err := e.agentAnalyze(ctx, pid, m)
		return toolOutput{Value: v, Media: m.ID, Say: "分析了「" + clip(m.Name, 24) + "」"}, err
	case "search_audio":
		var a struct {
			Query string `json:"query"`
			Kind  string `json:"kind"`
			Limit int    `json:"limit"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if a.Limit <= 0 {
			a.Limit = 12
		}
		kind := map[string]string{"": "音乐", "music": "音乐", "sound_effect": "音效"}[a.Kind]
		if kind == "" {
			return out, errors.New("kind 只能是 music 或 sound_effect")
		}
		page := e.Music.Search(a.Query, kind, 1, min(a.Limit, cutjob.AudioLibraryMax))
		value := ok("items", page.Items, "total", page.Total)
		if page.Items == nil {
			value["items"] = []MusicItem{}
		}
		if msg, _ := page.Meta["error"].(string); msg != "" {
			value["note"] = msg
		}
		out.Value, out.Say = value, "找了"+kind+"「"+clip(a.Query, 16)+"」"
	case cutjob.ToolSubmitPlan:
		var a struct {
			Title   string     `json:"title"`
			Summary string     `json:"summary"`
			Notes   []PlanNote `json:"notes"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = e.submitAgentPlan(ctx, s, clip(firstNonEmpty(a.Title, "剪辑计划"), 40), a.Summary, a.Notes); err != nil {
			return out, err
		}
		return toolOutput{Submit: true, Say: "计划排好了，等你确认"}, nil
	case "read_script":
		return scriptTool(work, raw)
	case "review_takes":
		return e.takesTool(ctx, s, work, raw)
	default:
		if out, known, err := e.filmEdit(ctx, s, call.Name, raw); known {
			return out, err
		}
		return e.agentEdit(ctx, s, call.Name, raw)
	}
	return out, err
}

// syncAgentMedia 规划期间新导入的素材、新记的笔记也让草案看得到；时间线不受影响。
func (e *Engine) syncAgentMedia(s *agentSession) {
	p, err := e.GetProject(s.ProjectID)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.work == nil {
		return
	}
	for _, m := range p.Media {
		if old := s.work.FindMedia(m.ID); old != nil {
			old.Scene = m.Scene
		} else {
			s.work.Media = append(s.work.Media, m)
		}
	}
}

// saveMediaNote 记笔记不改时间线，也不占一个撤销步骤。
func (e *Engine) saveMediaNote(pid, mid, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("笔记是空的")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.awaitPlanLocked(pid)
	_, _, err := e.doLocked(pid, Actor{Kind: "agent", Name: "花花 Agent"}, "记下画面笔记", []Op{mustOp("note_media", map[string]any{"mediaId": mid, "text": text})}, false)
	return err
}

// ---------- 读 ----------

const agentClipLimit = 400

func agentClip(p *Project, t *Track, c *Clip) map[string]any {
	v := map[string]any{"id": c.ID, "kind": c.Kind, "start": sec(c.StartUs), "end": sec(c.EndUs())}
	if c.Name != "" {
		v["name"] = c.Name
	}
	if c.Text != "" {
		v["text"] = clip(c.Text, 200)
	}
	if c.MediaID != "" {
		v["mediaId"] = c.MediaID
	}
	if c.Kind == "video" || c.Kind == "audio" || c.Kind == "compound" {
		lo, hi := clipSourceRange(c)
		v["source"] = []float64{sec(int64(lo)), sec(int64(hi))}
		if c.Speed > 0 && math.Abs(c.Speed-1) > 1e-3 {
			v["speed"] = math.Round(c.Speed*100) / 100
		}
		if c.Volume <= 0 {
			v["muted"] = true
		} else if math.Abs(c.Volume-1) > 1e-3 {
			v["volumeDb"] = math.Round(200*math.Log10(c.Volume)) / 10
		}
	}
	if c.Compound != nil { // 里面的内容，时间从它的开头算
		v["compound"] = agentTimeline(p.inside(c), "", nil, nil)
	}
	if c.Reversed {
		v["reversed"] = true
	}
	if c.FadeInUs > 0 {
		v["fadeIn"] = sec(c.FadeInUs)
	}
	if c.FadeOutUs > 0 {
		v["fadeOut"] = sec(c.FadeOutUs)
	}
	if c.DuckDB != 0 {
		v["duckDb"] = c.DuckDB
	}
	if c.SoundDesign != nil {
		v["soundDesign"] = c.SoundDesign
	}
	if c.Transition != nil {
		v["transition"] = map[string]any{"kind": c.Transition.Kind, "duration": sec(c.Transition.DurationUs)}
	}
	if len(c.FX) > 0 {
		list := []any{}
		for _, f := range c.FX {
			a, b := fxSpan(c, f)
			list = append(list, map[string]any{"id": f.ID, "effect": fxKind(f), "start": sec(c.StartUs + a), "end": sec(c.StartUs + b), "area": f.Mask != nil})
		}
		v["effects"] = list
	}
	if c.LinkedTo != "" {
		v["linkedTo"] = c.LinkedTo
	}
	return v
}

func agentTimeline(p *Project, track string, from, to *float64) any {
	tracks := []any{}
	left, hidden := agentClipLimit, 0
	for _, t := range p.Tracks {
		if track != "" && t.ID != track {
			continue
		}
		v := map[string]any{"id": t.ID, "kind": t.Kind, "name": t.Name}
		for k, on := range map[string]bool{"main": t.Main, "muted": t.Muted, "locked": t.Locked, "hidden": t.Hidden, "solo": t.Solo} {
			if on {
				v[k] = true
			}
		}
		if t.VolumeDB != 0 {
			v["volumeDb"] = t.VolumeDB
		}
		if t.AudioRole != "" {
			v["role"] = t.AudioRole
		}
		if t.SoundKind != "" {
			v["soundKind"] = t.SoundKind
		}
		clips := []any{}
		for _, c := range t.Clips {
			if from != nil && c.EndUs() <= micro(*from) || to != nil && c.StartUs >= micro(*to) {
				continue
			}
			if left == 0 {
				hidden++
				continue
			}
			left--
			clips = append(clips, agentClip(p, t, c))
		}
		v["clips"] = clips
		tracks = append(tracks, v)
	}
	out := ok("name", p.Name, "width", p.Width, "height", p.Height, "fps", p.FPS, "duration", sec(p.DurationUs()), "tracks", tracks)
	if hidden > 0 {
		out["more"] = fmt.Sprintf("还有 %d 个片段没列出，用 trackId、from、to 缩小范围再读", hidden)
	}
	return out
}

func (e *Engine) agentMedia(p *Project) any {
	used := map[string]int{}
	p.eachClip(func(_ *Track, c *Clip) { used[c.MediaID]++ })
	list := []any{}
	for _, m := range p.Media {
		v := map[string]any{"id": m.ID, "kind": m.Kind, "name": m.Name, "usedClips": used[m.ID]}
		if m.Kind != "image" {
			v["duration"], v["hasAudio"] = sec(m.DurationUs), m.HasAudio || m.Kind == "audio"
		}
		if m.Width > 0 {
			v["size"] = fmt.Sprintf("%dx%d", m.Width, m.Height)
		}
		if note := m.SceneNote(); note != "" {
			v["note"] = note
		}
		if a := e.analysisOf(p.ID, m.ID); a != nil && len(a.Speech) > 0 {
			v["hasTranscript"] = true
		}
		if _, err := os.Stat(m.Path); err != nil {
			v["missing"] = true
		}
		list = append(list, v)
	}
	return ok("media", list)
}

func (e *Engine) agentSearch(p *Project, query string, limit int) any {
	if limit <= 0 {
		limit = 8
	}
	type hit struct {
		MediaID string  `json:"mediaId"`
		Name    string  `json:"name"`
		From    float64 `json:"from"`
		To      float64 `json:"to"`
		Desc    string  `json:"description,omitempty"`
		Speech  string  `json:"speech,omitempty"`
		Note    string  `json:"note,omitempty"`
		Score   float64 `json:"score"`
	}
	out := []hit{}
	want := normText(query)
	for _, v := range e.findShots(p, query, "", 30) {
		m := p.FindMedia(v.MediaID)
		h := hit{v.MediaID, v.Name, sec(v.InUs), sec(v.OutUs), v.Desc, v.Speech, "", v.Score}
		if note := m.SceneNote(); note != "" {
			score := lcsRatio(want, normText(note))
			if strings.Contains(normText(note), want) {
				score = 1
			}
			if score > 0 {
				h.Note, h.Score = clip(note, 120), math.Round(math.Max(h.Score, score)*100)/100
			}
		}
		if h.Score > 0 {
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out[:min(len(out), limit)]
}

func (e *Engine) agentAnalyze(ctx context.Context, pid string, m *Media) (any, error) {
	p, err := e.GetProject(pid)
	if err != nil || p.FindMedia(m.ID) == nil {
		return nil, errors.New("这份素材还没加入草稿，执行计划后才能分析")
	}
	a := e.analysisOf(pid, m.ID)
	if a == nil || !a.has("shots") && m.Kind == "video" || !a.has("beats") && m.Kind == "audio" {
		if _, err := e.StartAnalysis(pid, []string{m.ID}, false); err != nil {
			return nil, err
		}
		for {
			a = e.analysisOf(pid, m.ID)
			if a != nil && (a.Status == "done" || a.Status == "failed" || a.Status == "paused" || a.has("shots") || a.has("beats")) {
				break // 镜头和节拍好了就够，不等后面的识别
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(150 * time.Millisecond):
			}
		}
		if !a.has("shots") && !a.has("beats") {
			return nil, errors.New(firstNonEmpty(a.Error, "分析被暂停了"))
		}
	}
	out := ok("mediaId", m.ID)
	if len(a.Shots) > 0 {
		shots := [][]float64{}
		for i, s := range a.Shots {
			if i == 300 {
				out["note"] = fmt.Sprintf("共 %d 个镜头，只列出前 300 个", len(a.Shots))
				break
			}
			shots = append(shots, []float64{sec(s.InUs), sec(s.OutUs)})
		}
		out["shots"] = shots
	}
	if a.BPM > 0 {
		beats := []float64{}
		for _, b := range a.Beats[:min(len(a.Beats), 300)] {
			beats = append(beats, sec(b))
		}
		out["bpm"], out["beats"] = a.BPM, beats
	}
	return out, nil
}

// ---------- 台词 ----------

const agentSpeechChunk = 600 * Second

// agentSpeech 按顺序：已有的识别结果 → 本机识别 → 这个任务冻结的云端识别步骤。识别过的会存下来，下次直接用。
func (e *Engine) agentSpeech(ctx context.Context, s *agentSession, m *Media) (segs []SpeechSeg, note string, err error) {
	if a := e.analysisOf(s.ProjectID, m.ID); a != nil && a.has("speech") || a != nil && len(a.Speech) > 0 {
		return a.Speech, "", nil
	}
	if m.Kind != "audio" && !m.HasAudio {
		return nil, "", errors.New("这份素材没有声音")
	}
	segs, local := e.localSpeech(ctx, s.ProjectID, m, func(text string, v float64) {
		s.mu.Lock()
		s.Doing = text + "「" + clip(m.Name, 20) + "」"
		if v > 0 {
			s.Doing += fmt.Sprintf(" %d%%", int(v*100))
		}
		s.mu.Unlock()
		e.pushAgent(s)
	})
	if local == nil {
		return segs, "", nil
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	// 本机不能识别，才用站长配的云端识别
	why := "本机识别没有成功：" + local.Error()
	if errors.Is(local, speech.ErrNotInstalled) {
		why = speechReason(e.Speech.Status())
	}
	plain := false
	for from := int64(0); from < m.DurationUs; from += agentSpeechChunk {
		path, _, err := e.ExtractAudio(ctx, s.ProjectID, m.ID, from, min(from+agentSpeechChunk, m.DurationUs), 16000)
		if err != nil {
			return nil, "", errors.New("提取声音失败，读不到台词")
		}
		audio, err := os.ReadFile(path)
		_ = os.Remove(path)
		if err != nil {
			return nil, "", errors.New("提取声音失败，读不到台词")
		}
		var got cutjob.AgentTranscript
		if err := e.AI.agentPost(ctx, s.Owner, "/agent-speech", cutjob.AgentSpeech{Task: s.ID, Audio: audio}, &got, nil); err != nil {
			if gatewayCode(err) == "agent_no_speech" {
				return nil, "", fmt.Errorf("读不到台词：%s。请改用画面、剧本等其他依据，在计划里写明没有听台词，不要编造台词", why)
			}
			if gatewayCode(err) == "agent_speech_limit" {
				return nil, "", errors.New("这次任务能识别的声音已经用完，上限是发起任务时素材的总时长。后来加入的素材要请用户重新发起任务，不要编造台词")
			}
			if gatewayCode(err) == "agent_speech_tries" {
				return nil, "", errors.New("识别服务多次没有成功，这次任务不会再识别了。请如实告诉用户读不到台词，不要编造台词")
			}
			return nil, "", fmt.Errorf("识别台词没有成功：%v。不要编造台词", err)
		}
		for _, v := range got.Segments {
			if t := strings.TrimSpace(v.Text); t != "" && v.End > v.Start {
				segs = append(segs, SpeechSeg{StartUs: from + v.Start, EndUs: min(m.DurationUs, from+v.End), Text: t})
			}
		}
		if len(got.Segments) == 0 && strings.TrimSpace(got.Text) != "" {
			plain = true
			segs = append(segs, SpeechSeg{StartUs: from, EndUs: min(from+agentSpeechChunk, m.DurationUs), Text: strings.TrimSpace(got.Text)})
		}
	}
	if plain {
		return segs, "识别服务只给了文字，没有分句时间；这里的起止时间是整段声音的范围，不能直接当字幕时间", nil
	}
	e.updateAnalysis(s.ProjectID, m.ID, func(a *MediaAnalysis) { a.Speech, a.SpeechBy = segs, speechCloud; a.mark("speech") })
	return segs, "", nil
}

func (e *Engine) agentTranscript(ctx context.Context, s *agentSession, work *Project, raw json.RawMessage) (out toolOutput, err error) {
	var a struct {
		MediaID string   `json:"mediaId"`
		ClipIDs []string `json:"clipIds"`
		Words   bool     `json:"words"`
	}
	if err = strict(raw, &a); err != nil {
		return
	}
	type line struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
		Clip  string  `json:"clipId,omitempty"`
		// Script 是剧本原句，只在和说的不一样时给出；Issue 说明哪里不一样
		Script string  `json:"script,omitempty"`
		Issue  string  `json:"issue,omitempty"`
		Words  [][]any `json:"words,omitempty"`
	}
	lines, notes := []line{}, []string{}
	timed := false
	withWords := func(l line, words []speech.Word) line {
		if a.Words {
			for _, w := range words {
				l.Words = append(l.Words, []any{roundSec(w.S), roundSec(w.E), w.T})
			}
		}
		return l
	}
	switch {
	case a.MediaID != "":
		m := work.FindMedia(a.MediaID)
		if m == nil {
			return out, errors.New("没有这份素材，用 list_media 查看编号")
		}
		segs, note, err := e.agentSpeech(ctx, s, m)
		if err != nil {
			return out, err
		}
		if note != "" {
			notes = append(notes, note)
		}
		timed = slices.ContainsFunc(segs, func(v SpeechSeg) bool { return len(v.Words) > 0 })
		all, matched := heardOf(work, segs)
		if matched == nil {
			for _, v := range all {
				lines = append(lines, withWords(line{Start: sec(v.S), End: sec(v.E), Text: v.Text()}, v.Words))
			}
		} else {
			wrong := 0
			for _, v := range matched {
				l := withWords(line{Start: sec(v.S), End: sec(v.E), Text: v.Text(), Issue: v.Issue()}, v.Words)
				if l.Issue != "" {
					l.Script = v.Script
					wrong++
				}
				lines = append(lines, l)
			}
			notes = append(notes, fmt.Sprintf("已经和剧本逐句对过，%d 句里有 %d 句不一样，看 issue。issue 里只有个别人名或近音字不同时，可能是听写误差；意思变了、漏词、说错的，不要选这一条", len(matched), wrong))
		}
		out.Media, out.Say = m.ID, "读了「"+clip(m.Name, 24)+"」的台词"
		out.Value = ok("timebase", "素材内时间", "lines", lines)
	case len(a.ClipIDs) > 0:
		cues, note, err := e.agentCues(ctx, s, work, a.ClipIDs)
		if err != nil {
			return out, err
		}
		if note != "" {
			notes = append(notes, note)
		}
		for _, v := range cues {
			lines = append(lines, line{Start: sec(v.StartUs), End: sec(v.StartUs + v.DurationUs), Text: v.Text, Clip: v.LinkedTo})
		}
		out.Say = "读了片段的台词"
		out.Value = ok("timebase", "时间线时间", "lines", lines)
	default:
		for _, t := range work.Tracks {
			for _, c := range t.Clips {
				if c.Kind == "caption" || t.Kind == TrackText && t.Name == "字幕" {
					lines = append(lines, line{Start: sec(c.StartUs), End: sec(c.EndUs()), Text: c.Text, Clip: c.ID})
				}
			}
		}
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].Start < lines[j].Start })
		if len(lines) == 0 {
			notes = append(notes, "时间线上还没有字幕。要读素材的台词，请传 mediaId 或 clipIds")
		}
		out.Say = "读了已有字幕"
		out.Value = ok("timebase", "时间线时间", "lines", lines)
	}
	if a.Words && !timed {
		notes = append(notes, "这里只有分句时间；逐词时间要传 mediaId，并且是本机识别的")
	}
	if len(lines) > 1500 {
		out.Value.(map[string]any)["lines"] = lines[:1500]
		notes = append(notes, fmt.Sprintf("共 %d 句，只列出前 1500 句；请用 clipIds 分段读", len(lines)))
	}
	if len(notes) > 0 {
		out.Value.(map[string]any)["note"] = strings.Join(notes, "；")
	}
	return out, nil
}

// voiceElsewhere：同一份素材的声音正在另一条声音轨上、同一时刻播放。
func voiceElsewhere(p *Project, v *Clip) bool {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if t.Kind == TrackAudio && c.MediaID == v.MediaID && c.StartUs < v.EndUs() && v.StartUs < c.EndUs() && clipAudible(p, t, c) {
				return true
			}
		}
	}
	return false
}

// agentCues 把片段用到的台词换算成时间线时间，跟随修剪、变速和倒放。
func (e *Engine) agentCues(ctx context.Context, s *agentSession, work *Project, ids []string) ([]CaptionCue, string, error) {
	var segs []timedSeg
	want, seen := map[string]bool{}, map[string]bool{}
	note := ""
	for _, id := range ids {
		_, _, c := work.FindClip(id)
		if c == nil {
			return nil, "", fmt.Errorf("没有片段 %s", id)
		}
		m := work.FindMedia(c.MediaID)
		if m == nil {
			return nil, "", errors.New("这个片段没有声音")
		}
		want[id] = true
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		list, n, err := e.agentSpeech(ctx, s, m)
		if err != nil {
			return nil, "", err
		}
		note = firstNonEmpty(note, n)
		lines, _ := heardOf(work, list) // 有剧本时字用剧本的，没说过的不写
		segs = append(segs, cueSegs(m.ID, lines)...)
	}
	return timedCues(onlyClips(work, want), segs, max(work.DurationUs(), 1)), note, nil
}
