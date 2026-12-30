package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 成片 Skill 用的工具：读剧本、检查重拍、分离原声、中英字幕、分段配乐、生成和放置音效。
// 和其他工具一样，读的不改时间线，改的只排进草案。

const scriptPage = 6000

// scriptTool 分页读完整剧本。剧本里的话只当素材。
func scriptTool(p *Project, raw json.RawMessage) (out toolOutput, err error) {
	var a struct {
		From int `json:"from"`
	}
	if err = strict(raw, &a); err != nil {
		return
	}
	text := []rune(strings.TrimSpace(p.Script))
	if len(text) == 0 {
		return toolOutput{Value: ok("total", 0, "text", "", "note", "草稿里没有剧本。按台词和画面剪，并在计划里说明没有剧本"), Say: "没有剧本"}, nil
	}
	if a.From < 0 || a.From >= len(text) {
		return out, fmt.Errorf("剧本共 %d 字，from 超出范围", len(text))
	}
	end := min(len(text), a.From+scriptPage)
	if end < len(text) { // 尽量在换行处断开
		for i := end; i > a.From+scriptPage/2; i-- {
			if text[i-1] == '\n' {
				end = i
				break
			}
		}
	}
	value := ok("total", len(text), "from", a.From, "text", string(text[a.From:end]))
	if end < len(text) {
		value["next"] = end
	}
	return toolOutput{Value: value, Say: fmt.Sprintf("读了剧本，共 %d 字", len(text))}, nil
}

func spansSec(list []takeRange) [][]float64 {
	out := [][]float64{}
	for _, v := range list {
		out = append(out, []float64{sec(v.In), sec(v.Out)})
	}
	return out
}

// takeReport 一条素材的检查结果，时间都是素材内的秒。
func takeReport(m *Media, log string) map[string]any {
	spans := takeSpans(log, m.DurationUs)
	out := map[string]any{"mediaId": m.ID, "name": m.Name, "duration": sec(m.DurationUs)}
	shots := []any{}
	for _, c := range takeCandidates(m.ID, log, m.DurationUs, false) {
		v := map[string]any{"start": sec(c.In), "end": sec(c.Out)}
		if c.Held {
			v["still"] = true
		}
		if len(c.Pauses) > 0 {
			v["pauses"] = spansSec(c.Pauses)
		}
		shots = append(shots, v)
		if len(shots) == 40 {
			out["more"] = "镜头太多，只列出前 40 个，其余用 analyze_media 看"
			break
		}
	}
	out["shots"] = shots
	total := func(k string) (n int64) {
		for _, v := range spans[k] {
			n += v.Out - v.In
		}
		return n
	}
	if len(spans["black"]) > 0 {
		out["black"] = spansSec(spans["black"])
	}
	if len(spans["freeze"]) > 0 {
		out["still"] = spansSec(spans["freeze"])
	}
	switch {
	case total("black") >= m.DurationUs*8/10:
		out["problem"] = "几乎整条是黑场"
	case total("freeze") >= m.DurationUs*8/10:
		out["problem"] = "几乎整条画面不动"
	case m.HasAudio && total("silence") >= m.DurationUs*95/100:
		out["quiet"] = "整条没有声音"
	case !m.HasAudio:
		out["quiet"] = "没有声音轨"
	}
	return out
}

// takesTool 检查重拍。多少条都行：分批跑，同一条在这次任务里只检查一次。
func (e *Engine) takesTool(ctx context.Context, s *agentSession, p *Project, raw json.RawMessage) (out toolOutput, err error) {
	var a struct {
		MediaIDs []string `json:"mediaIds"`
	}
	if err = strict(raw, &a); err != nil {
		return
	}
	var list []*Media
	for _, m := range p.Media {
		if m.Kind == "video" && (len(a.MediaIDs) == 0 || slices.Contains(a.MediaIDs, m.ID)) {
			list = append(list, m)
		}
	}
	for _, id := range a.MediaIDs {
		if m := p.FindMedia(id); m == nil || m.Kind != "video" {
			return out, fmt.Errorf("%s 不是视频素材，用 list_media 查看编号", id)
		}
	}
	if len(list) == 0 {
		return out, errors.New("没有视频素材")
	}
	reports := make([]any, len(list))
	if err = roughParallel(ctx, len(list), func(i int) error {
		m := list[i]
		s.mu.Lock()
		done := s.takes[m.ID]
		s.mu.Unlock()
		if done == nil {
			log, err := e.takeLog(ctx, m)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil { // 一条打不开不影响其他
				reports[i] = map[string]any{"mediaId": m.ID, "name": m.Name, "problem": "检查不了，文件可能损坏或已移走"}
				return nil
			}
			done = takeReport(m, log)
			s.mu.Lock()
			if s.takes == nil {
				s.takes = map[string]map[string]any{}
			}
			s.takes[m.ID] = done
			s.mu.Unlock()
		}
		reports[i] = done
		return nil
	}); err != nil {
		return out, err
	}
	return toolOutput{Value: ok("takes", reports, "note", "这里只有机械检查。虚焦、过曝、口型和表演用 look_at_media 看；念错用 get_transcript 对剧本"), Say: fmt.Sprintf("检查了 %d 条素材", len(list))}, nil
}

// soundFile 生成一个音效，存进草稿目录。
func (e *Engine) soundFile(ctx context.Context, s *agentSession, text string, us int64) (*Media, error) {
	var got cutjob.AgentSoundFile
	const missing = "。把这个音效写进计划的「缺的音效」，继续做别的，不要因此停下"
	if err := e.AI.agentPost(ctx, s.Owner, "/agent-sound", cutjob.AgentSound{Task: s.ID, Text: text, Duration: us}, &got, nil); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch gatewayCode(err) {
		case "agent_no_sound":
			return nil, errors.New("没有配置生成音效的模型，只能用用户自己的音效库" + missing)
		case "agent_sound_limit":
			return nil, errors.New("这次任务能生成的音效时长已经用完" + missing)
		case "agent_sound_tries":
			return nil, errors.New("音效服务多次没有成功，这次任务不会再生成了" + missing)
		}
		return nil, errors.New("音效没有生成出来" + missing)
	}
	length := cutjob.WAVDuration(got.Audio)
	if length <= 0 {
		return nil, errors.New("生成的音效不能用" + missing)
	}
	root := filepath.Join(e.DataDir, "music-cache")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, errors.New("音效保存失败，请检查磁盘空间")
	}
	f, err := os.CreateTemp(root, "sound-*.wav")
	if err != nil {
		return nil, errors.New("音效保存失败，请检查磁盘空间")
	}
	defer os.Remove(f.Name())
	_, err = f.Write(got.Audio)
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, errors.New("音效保存失败，请检查磁盘空间")
	}
	m := &Media{ID: newID("m"), Name: "音效 · " + clip(text, 24) + ".wav", Kind: "audio", HasAudio: true, Path: f.Name(), DurationUs: length, Source: "ai"}
	if err = e.persistMusicCache(s.ProjectID, m); err != nil {
		return nil, errors.New("音效保存失败，请检查磁盘空间")
	}
	return m, nil
}

const scoreChunk = 24 * Second // 本机作曲一段最长 30 秒

// scoreOps 把一段配乐换成具体步骤。p 是草案副本，新作的曲子会登记进去。
func (e *Engine) scoreOps(ctx context.Context, p *Project, start, end int64, cue scoreCue, music *Media, gain, duck float64) ([]draftOp, error) {
	var ops []draftOp
	n := (end - start + scoreChunk - 1) / scoreChunk
	if music != nil {
		n = (end - start + music.DurationUs - 1) / music.DurationUs // 不够长就接着放
	}
	for i := range n {
		from, to := start+(end-start)*i/n, start+(end-start)*(i+1)/n
		m, name := music, ""
		if music != nil {
			from = start + music.DurationUs*i
			to = min(end, from+music.DurationUs)
			if to-from < Second {
				break
			}
			name = "「" + clip(m.Name, 16) + "」"
		} else {
			c := cue
			c.Variation = (cue.Variation + int(i)) % 128
			had := len(p.Media)
			var err error
			if m, err = e.stageScore(ctx, p, c, to-from); err != nil {
				return nil, err
			}
			name = cue.Mood
			if len(p.Media) > had {
				ops = append(ops, draftOp{"作曲：" + cue.Mood, mustOp(opAddMedia, map[string]any{"media": m})})
			}
		}
		d := to - from
		ops = append(ops, draftOp{"配乐：" + name, mustOp("place_music", map[string]any{"mediaId": m.ID, "startUs": from, "durationUs": d, "volume": gain, "fadeInUs": min(d/4, 700_000), "fadeOutUs": min(d/4, 1_000_000), "duckDb": duck})})
	}
	return ops, nil
}

// filmEdit 处理成片 Skill 的编辑工具。known 为假表示不是这里的工具。
func (e *Engine) filmEdit(ctx context.Context, s *agentSession, name string, raw json.RawMessage) (out toolOutput, known bool, err error) {
	s.mu.Lock()
	p := cloneProject(s.work)
	s.mu.Unlock()
	var ops []draftOp
	extra := map[string]any{}
	say := ""
	known = true
	switch name {
	case "set_bilingual_captions":
		var a struct {
			Cues []struct {
				Start, End float64
				EN, ZH     string
			} `json:"cues"`
			Replace bool     `json:"replace"`
			Y       *float64 `json:"y"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = within("y", a.Y, 0.3, 0.92); err != nil {
			return
		}
		cues := []BilingualCue{}
		for _, v := range a.Cues {
			cues = append(cues, BilingualCue{micro(v.Start), micro(v.End) - micro(v.Start), v.EN, v.ZH})
		}
		args := map[string]any{"cues": cues, "replace": a.Replace}
		if a.Y != nil {
			args["y"] = *a.Y
		}
		if end := p.DurationUs(); len(cues) > 0 && slices.ContainsFunc(cues, func(c BilingualCue) bool { return c.StartUs >= end }) {
			err = fmt.Errorf("有字幕落在成片结束以后，成片长 %.2f 秒", sec(end))
			return
		}
		ops = append(ops, draftOp{fmt.Sprintf("写入 %d 句中英字幕", len(cues)), mustOp("set_bilingual_captions", args)})
	case "detach_audio":
		var a struct {
			ClipIDs []string `json:"clipIds"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		skipped := 0
		for _, id := range a.ClipIDs {
			t, _, c := p.FindClip(id)
			if c == nil || c.Kind != "video" || t.Kind != TrackVideo {
				err = fmt.Errorf("%s 不是视频片段，用 get_project 查看编号", id)
				return
			}
			if t.Locked {
				err = errors.New("所在的轨道已锁定")
				return
			}
			if !clipAudible(p, t, c) {
				skipped++
				continue
			}
			ops = append(ops, draftOp{"分离「" + clip(c.Name, 16) + "」的原声", mustOp("detach_audio", map[string]any{"clipId": id})})
		}
		if len(ops) == 0 {
			err = errors.New("这些片段没有声音，或者已经分离过")
			return
		}
		if skipped > 0 {
			extra["note"] = fmt.Sprintf("%d 个片段没有声音，已跳过", skipped)
		}
		say = fmt.Sprintf("分离 %d 段原声", len(ops))
	case "compose_score":
		var a struct {
			Sections []struct {
				Start, End float64
				Mood       string `json:"mood"`
				MediaID    string `json:"mediaId"`
			} `json:"sections"`
			VolumeDB *float64 `json:"volumeDb"`
			DuckDB   *float64 `json:"duckDb"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = errors.Join(within("volumeDb", a.VolumeDB, -40, 0), within("duckDb", a.DuckDB, -40, 0)); err != nil {
			return
		}
		gain, duck := dbGain(-14), cutjob.DuckDB
		if a.VolumeDB != nil {
			gain = dbGain(*a.VolumeDB)
		}
		if a.DuckDB != nil {
			duck = *a.DuckDB
		}
		end := p.DurationUs()
		if len(a.Sections) == 0 {
			events, note := e.planScore(p, 0, end, nil, autoSoundLimit)
			if len(events) == 0 {
				err = errors.New(firstNonEmpty(note, "没有可配乐的画面"))
				return
			}
			for _, v := range events {
				var add []draftOp
				if v.Score != nil {
					add, err = e.scoreOps(ctx, p, v.TargetUs, v.TargetUs+v.DurationUs, *v.Score, nil, gain, duck)
				} else {
					var m *Media
					had := len(p.Media)
					if m, err = e.stageAutoSound(ctx, p, v.LibraryID, v.Name, "音乐"); err == nil {
						if len(p.Media) > had {
							ops = append(ops, draftOp{"导入「" + clip(m.Name, 16) + "」", mustOp(opAddMedia, map[string]any{"media": m})})
						}
						add, err = e.scoreOps(ctx, p, v.TargetUs, v.TargetUs+min(v.DurationUs, m.DurationUs), scoreCue{}, m, gain, duck)
					}
				}
				if err != nil {
					return
				}
				ops = append(ops, add...)
			}
			if note != "" {
				extra["note"] = note
			}
			say = fmt.Sprintf("配乐，共 %d 段", len(events))
			break
		}
		last := int64(0)
		for i, v := range a.Sections {
			from, to := micro(v.Start), min(end, micro(v.End))
			h, ok := palettes[v.Mood]
			switch {
			case !ok:
				err = fmt.Errorf("第 %d 段的情绪不对", i+1)
			case from < last-1000 || to-from < Second:
				err = fmt.Errorf("第 %d 段的时间不对：要按先后排好、不能重叠，每段至少 1 秒，不能超过成片长度 %.2f 秒", i+1, sec(end))
			case existingMusic(p, from, to):
				err = fmt.Errorf("%.2f 到 %.2f 秒已经有配乐，先删掉再配", v.Start, v.End)
			}
			if err != nil {
				return
			}
			last = to
			var music *Media
			if v.MediaID != "" {
				if music = p.FindMedia(v.MediaID); music == nil || music.Kind != "audio" {
					err = errors.New("没有这份音乐，先用 import_audio 导入")
					return
				}
			}
			var add []draftOp
			if add, err = e.scoreOps(ctx, p, from, to, scoreCue{v.Mood, h.tempo, i % 128}, music, gain, duck); err != nil {
				return
			}
			ops = append(ops, add...)
		}
		say = fmt.Sprintf("配乐，共 %d 段", len(a.Sections))
	case cutjob.ToolMakeSound:
		var a struct {
			Text     string  `json:"text"`
			Duration float64 `json:"duration"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		a.Text = strings.TrimSpace(a.Text)
		if a.Text == "" || len([]rune(a.Text)) > 500 {
			err = errors.New("请用 500 字以内描述要什么声音")
			return
		}
		if err = within("duration", &a.Duration, 0.5, 30); err != nil {
			return
		}
		var m *Media
		if m, err = e.soundFile(ctx, s, a.Text, micro(a.Duration)); err != nil {
			return
		}
		extra["mediaId"], extra["duration"] = m.ID, sec(m.DurationUs)
		out.Media = m.ID
		ops = append(ops, draftOp{"音效「" + clip(a.Text, 16) + "」", mustOp(opAddMedia, map[string]any{"media": m})})
		say = "生成音效「" + clip(a.Text, 16) + "」"
	case "place_sound":
		var a struct {
			ID       string   `json:"id"`
			MediaID  string   `json:"mediaId"`
			At       *float64 `json:"at"`
			Duration float64  `json:"duration"`
			VolumeDB *float64 `json:"volumeDb"`
		}
		if err = strict(raw, &a); err != nil {
			return
		}
		if err = within("volumeDb", a.VolumeDB, -40, 0); err != nil {
			return
		}
		if a.At == nil || *a.At < 0 || (a.ID == "") == (a.MediaID == "") {
			err = errors.New("请给出 at，并在 id 和 mediaId 里选一个")
			return
		}
		m := p.FindMedia(a.MediaID)
		if a.ID != "" {
			if m, err = e.agentAudio(ctx, p, a.ID); err != nil {
				return
			}
			if p.FindMedia(m.ID) == nil {
				ops = append(ops, draftOp{"导入「" + clip(m.Name, 16) + "」", mustOp(opAddMedia, map[string]any{"media": m})})
			}
		}
		if m == nil || m.Kind != "audio" {
			err = errors.New("没有这份声音，用 list_media 查看编号")
			return
		}
		at, d := micro(*a.At), m.DurationUs
		if at >= p.DurationUs() {
			err = fmt.Errorf("音效落在成片结束以后，成片长 %.2f 秒", sec(p.DurationUs()))
			return
		}
		if a.Duration > 0 {
			d = min(d, micro(a.Duration))
		}
		d = min(d, p.DurationUs()-at)
		gain := dbGain(-6)
		if a.VolumeDB != nil {
			gain = dbGain(*a.VolumeDB)
		}
		out.Media = m.ID
		ops = append(ops, draftOp{"放入音效「" + clip(m.Name, 16) + "」", mustOp("place_sfx", map[string]any{"mediaId": m.ID, "targetUs": at, "inUs": 0, "syncUs": 0, "durationUs": d, "volume": gain, "fadeOutUs": min(d/3, 80_000), "eventId": fmt.Sprintf("agent_%d_%s", at, m.ID)})})
		say = ops[len(ops)-1].label
	default:
		return out, false, nil
	}
	results, work, err := e.stageAgent(s, ops)
	if err != nil {
		return out, true, err
	}
	if name == "set_bilingual_captions" {
		n := len(results[0].ClipIDs) / 2
		extra["count"] = n
		if len(results[0].ClipIDs) > 80 { // 几百条字幕没必要逐条列回去
			results = []*OpResult{{TrackID: results[0].TrackID}}
		}
		say = fmt.Sprintf("写入 %d 条中英字幕", n)
	}
	return toolOutput{Value: agentStaged(work, results, extra), Media: out.Media, Say: "排好：" + firstNonEmpty(say, ops[0].label)}, true, nil
}

// takeLog 跑一遍本机检测：镜头切换、黑场、静帧、停顿。
func (e *Engine) takeLog(ctx context.Context, m *Media) (string, error) {
	cmd := []string{"-hide_banner", "-nostats", "-i", m.Path, "-vf", "scale=240:-2,blackdetect=d=0.25:pix_th=0.02,freezedetect=n=-55dB:d=0.65,format=rgb24,select='gt(scene,0.30)',showinfo"}
	if m.HasAudio {
		cmd = append(cmd, "-af", "silencedetect=n=-40dB:d=0.45")
	}
	ctx, cancel := context.WithTimeout(ctx, scanTime(3*time.Minute, m.DurationUs))
	defer cancel()
	return ffmpegStderr(ctx, e, append(cmd, "-f", "null", "-")...)
}

// PlanNote 给用户看的明细：每场用了哪条、弃掉哪条、为什么，还缺什么。
type PlanNote struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// planNotes 限制长短，并把素材编号换成名字：编号只给模型用。
func planNotes(p *Project, notes []PlanNote) []PlanNote {
	var out []PlanNote
	for _, v := range notes[:min(len(notes), 60)] {
		v.Title, v.Text = clip(strings.TrimSpace(namedMedia(p, v.Title)), 40), clip(strings.TrimSpace(namedMedia(p, v.Text)), 400)
		if v.Title != "" && v.Text != "" {
			out = append(out, v)
		}
	}
	return out
}

func namedMedia(p *Project, text string) string {
	for _, m := range p.Media {
		text = strings.ReplaceAll(text, m.ID, strings.TrimSuffix(m.Name, filepath.Ext(m.Name)))
	}
	return text
}

// builtFromScratch：主画面原来是空的，这份计划把它剪出来了。完成后提示用户导出。
func builtFromScratch(before, after *Project, steps []*PlanStep) bool {
	filled := func(p *Project) bool {
		t := p.MainTrack()
		return t != nil && len(t.Clips) > 0
	}
	return !filled(before) && filled(after) && !slices.ContainsFunc(steps, func(s *PlanStep) bool { return s.Op.Type == opExport })
}

// planSound 确认之前试听计划里要新加的声音：作的曲子、生成的音效、曲库里的音乐。
func (s *Server) planSound(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	id := r.PathValue("id")
	if err == nil && n >= 0 && s.serveStudioSound(w, r, id, n) {
		return
	}
	p, missing := s.E.GetPlan(id)
	if err != nil || missing != nil || n < 0 || n >= len(p.Steps) || p.Steps[n].Op.Type != opAddMedia {
		fail(w, 404, errors.New("没有这段声音"))
		return
	}
	var a struct{ Media Media }
	if json.Unmarshal(p.Steps[n].Op.Args, &a) != nil || a.Media.Path == "" {
		fail(w, 404, errors.New("没有这段声音"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, a.Media.Path)
}
