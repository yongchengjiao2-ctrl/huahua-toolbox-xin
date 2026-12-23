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
	"slices"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/speech"
)

// 本机识别人声：声音不离开电脑，不扣积分。同一份素材识别一次，结果存进素材分析，Agent、字幕、粗剪共用。

const (
	localASR = "asr.local"
	// SpeechBy 的取值：speech.EngineStandard、speech.EngineEnglish 或云端
	speechCloud = "cloud"
)

type speechJob struct {
	done   chan struct{}
	cancel context.CancelFunc
	users  int
	err    error
	watch  []func(string, float64)
	text   string
	value  float64
}

type speechJobs struct {
	mu   sync.Mutex
	jobs map[string]*speechJob // 草稿/素材
}

func (e *Engine) initSpeech() {
	e.Speech = speech.New(filepath.Join(e.DataDir, "speech"))
	e.Speech.Mirror = func() string {
		if v := os.Getenv("HUAHUA_SPEECH_MIRROR"); v != "" {
			return v
		}
		return e.AI.speechMirror()
	}
	ready := e.Speech.Ready()
	var mu sync.Mutex
	e.Speech.Changed = func(s speech.Status) {
		e.Hub.Publish(Event{Type: "speech", Data: s})
		mu.Lock()
		changed := ready != (s.State == speech.StateReady)
		ready = s.State == speech.StateReady
		mu.Unlock()
		if changed { // 「识别字幕」卡片跟着变成可用或不可用
			e.Hub.Publish(Event{Type: "ai.catalog"})
		}
	}
}

func (h *AIHub) speechMirror() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.catalog == nil {
		return ""
	}
	return h.catalog.SpeechMirror
}

// speechReason 说明现在为什么不能在本机识别。
func speechReason(s speech.Status) string {
	switch s.State {
	case speech.StateReady:
		return ""
	case speech.StateDownloading:
		return "正在下载本机语音识别"
	case speech.StateInstalling:
		return "正在安装本机语音识别"
	case speech.StatePartial:
		return "本机语音识别还没有下载完"
	case speech.StateBroken:
		return "本机语音识别的文件坏了，需要重新安装"
	case speech.StateUnsupported:
		return "这个系统暂时不能在本机识别"
	}
	return "需要先下载本机语音识别"
}

func (e *Engine) speechPart(pid, mid string) string {
	return filepath.Join(e.cacheDir(pid), "speech", mid+".json")
}

// localSpeech 识别一份素材并存进素材分析。同一份素材正在识别时一起等结果；最后一个等的人走了才停。
func (e *Engine) localSpeech(ctx context.Context, pid string, m *Media, watch func(string, float64)) ([]SpeechSeg, error) {
	if !e.Speech.Ready() {
		return nil, speech.ErrNotInstalled
	}
	if m.Kind != "audio" && !m.HasAudio {
		return nil, errors.New("这份素材没有声音")
	}
	key := pid + "/" + m.ID
	b := &e.speechRuns
	b.mu.Lock()
	j := b.jobs[key]
	if j == nil {
		run, cancel := context.WithCancel(context.Background())
		j = &speechJob{done: make(chan struct{}), cancel: cancel, text: "正在听声音"}
		if b.jobs == nil {
			b.jobs = map[string]*speechJob{}
		}
		b.jobs[key] = j
		go func() {
			err := e.recognizeMedia(run, pid, m, func(text string, v float64) {
				b.mu.Lock()
				j.text, j.value = text, v
				list := slices.Clone(j.watch)
				b.mu.Unlock()
				e.Hub.Publish(Event{Type: "speech.run", ProjectID: pid, Data: map[string]any{"mediaId": m.ID, "name": m.Name, "text": text, "progress": v}})
				for _, f := range list {
					f(text, v)
				}
			})
			cancel()
			b.mu.Lock()
			j.err = err
			if b.jobs[key] == j {
				delete(b.jobs, key)
			}
			b.mu.Unlock()
			close(j.done)
		}()
	}
	j.users++
	if watch != nil {
		j.watch = append(j.watch, watch)
	}
	b.mu.Unlock()
	select {
	case <-j.done:
		if j.err != nil {
			return nil, j.err
		}
		if a := e.analysisOf(pid, m.ID); a != nil {
			return a.Speech, nil
		}
		return nil, errors.New("识别结果没有保存下来")
	case <-ctx.Done():
		b.mu.Lock()
		if j.users--; j.users == 0 {
			j.cancel()
			if b.jobs[key] == j { // 之后再要就重新开始，不等这一个
				delete(b.jobs, key)
			}
		}
		b.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (e *Engine) recognizeMedia(ctx context.Context, pid string, m *Media, report func(string, float64)) error {
	if !e.FFmpeg.Available {
		return errors.New("未找到 FFmpeg")
	}
	if _, err := os.Stat(m.Path); err != nil {
		return errors.New("素材文件丢失")
	}
	part := e.speechPart(pid, m.ID)
	in := speech.Input{FFmpeg: e.FFmpeg.FFmpegPath, Path: m.Path, DurationUs: m.DurationUs}
	if b, err := os.ReadFile(part); err == nil { // 上次识别到一半
		var p speech.Partial
		if json.Unmarshal(b, &p) == nil && p.AtUs > 0 {
			in.Resume = &p
		}
	}
	last := time.Time{}
	in.Progress = func(v float64) {
		if time.Since(last) > 300*time.Millisecond {
			last = time.Now()
			report("正在听声音", v)
		}
	}
	in.Waiting = func() { report("排队等待识别", 0) }
	in.Save = func(p speech.Partial) {
		b, err := json.Marshal(p)
		if err != nil {
			return
		}
		if _, err := os.Stat(e.ProjectDir(pid)); err != nil || os.MkdirAll(filepath.Dir(part), 0o755) != nil {
			return // 草稿已经删了
		}
		if os.WriteFile(part+".tmp", b, 0o600) == nil {
			_ = os.Rename(part+".tmp", part)
		}
	}
	got, err := e.Speech.Recognize(ctx, in)
	if err != nil {
		return err
	}
	if _, err := e.GetProject(pid); err != nil {
		return err
	}
	segs := make([]SpeechSeg, 0, len(got.Lines))
	for _, l := range got.Lines {
		segs = append(segs, SpeechSeg{StartUs: l.S, EndUs: l.E, Text: l.Text(), Words: l.Words})
	}
	e.updateAnalysis(pid, m.ID, func(a *MediaAnalysis) { a.Speech, a.SpeechBy = segs, got.Engine; a.mark("speech") })
	_ = os.Remove(part)
	return nil
}

// forgetSpeech 丢掉已有的识别结果，下次重新识别。
func (e *Engine) forgetSpeech(pid, mid string) {
	_ = os.Remove(e.speechPart(pid, mid))
	e.updateAnalysis(pid, mid, func(a *MediaAnalysis) {
		a.Speech, a.SpeechBy = nil, ""
		a.Done = removeStr(a.Done, "speech")
	})
}

// ---------- 对剧本 ----------

// speechLines 把存下来的分句换成带词的句子。云端结果没有逐词时间，在句内按字数估，句首句尾仍是真的。
func speechLines(segs []SpeechSeg) []speech.Line {
	out := make([]speech.Line, 0, len(segs))
	for _, s := range segs {
		l := speech.Line{S: s.StartUs, E: s.EndUs, Words: s.Words}
		if len(l.Words) == 0 {
			l.Words = speech.Spread(s.Text, s.StartUs, s.EndUs)
		}
		if len(l.Words) > 0 {
			out = append(out, l)
		}
	}
	return out
}

// heardOf 一份素材说了什么。有剧本时已经和剧本对过，matched 说明每句对得怎么样。
func heardOf(p *Project, segs []SpeechSeg) (lines []speech.Line, matched []speech.Matched) {
	lines = speechLines(segs)
	script := speech.ParseScript(p.Script)
	if len(script) == 0 {
		return lines, nil
	}
	matched = speech.Match(script, lines)
	if !slices.ContainsFunc(matched, func(m speech.Matched) bool { return m.Line >= 0 }) {
		return lines, nil // 一句都对不上，剧本多半不是这条片子的
	}
	return speech.Subtitles(matched), matched
}

// cueSegs 换成写字幕用的分段。
func cueSegs(mid string, lines []speech.Line) []timedSeg {
	out := make([]timedSeg, 0, len(lines))
	for _, l := range lines {
		out = append(out, timedSeg{cutjob.Segment{MediaID: mid, Start: l.S, End: l.E, Text: l.Text()}, l.Words})
	}
	return out
}

// ---------- 识别字幕（文字面板） ----------

// runLocalASR 用本机识别给选中的片段或主轨写字幕。
func runLocalASR(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	ctx := t.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	var in struct {
		ClipIDs []string `json:"clipIds"`
		Redo    bool     `json:"redo"`
	}
	_ = json.Unmarshal(t.Input, &in)
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	var list []*Media
	add := func(m *Media) {
		if m != nil && (m.HasAudio || m.Kind == "audio") && !slices.Contains(list, m) {
			list = append(list, m)
		}
	}
	for _, c := range targetClips(p, in.ClipIDs) {
		if t, _, _ := p.FindClip(c.ID); clipAudible(p, t, c) || voiceElsewhere(p, c) {
			want[c.ID] = true
			add(p.FindMedia(c.MediaID))
		}
	}
	if len(in.ClipIDs) == 0 && p.DurationUs() == 0 && len(p.Media) == 1 {
		return nil, errors.New("请先把素材放到时间线再识别")
	}
	if len(list) == 0 {
		return nil, errors.New("没有带声音的片段：选中片段，或在主轨放入视频")
	}
	var segs []timedSeg
	total, done := int64(1), int64(0)
	for _, m := range list {
		total += m.DurationUs
	}
	checked := false
	for _, m := range list {
		a := e.analysisOf(p.ID, m.ID)
		if in.Redo && a != nil && a.has("speech") {
			e.forgetSpeech(p.ID, m.ID)
			a = nil
		}
		var got []SpeechSeg
		if a != nil && a.has("speech") {
			got = a.Speech
		} else if got, err = e.localSpeech(ctx, p.ID, m, func(_ string, v float64) {
			progress((float64(done) + v*float64(m.DurationUs)) / float64(total))
		}); err != nil {
			return nil, err
		}
		done += m.DurationUs
		progress(float64(done) / float64(total))
		lines, matched := heardOf(p, got)
		checked = checked || matched != nil
		segs = append(segs, cueSegs(m.ID, lines)...)
	}
	if p, err = e.GetProject(p.ID); err != nil { // 识别期间时间线可能动过
		return nil, err
	}
	cues := timedCues(onlyClips(p, want), segs, max(p.DurationUs(), 1))
	if len(cues) == 0 {
		return nil, errors.New("没有听到人声，没有写字幕")
	}
	r := &cloudRun{h: e.AI, ctx: ctx, task: t}
	if t.Applied, err = r.apply("识别字幕（本机）", captionOps(p, cues)); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"count": len(cues), "local": true, "script": checked})
}

// onlyClips 只留下指定的片段。原声分离出去以后画面本身没有声音了，台词还是它的。
func onlyClips(p *Project, want map[string]bool) *Project {
	only := cloneProject(p)
	for _, t := range only.Tracks {
		t.Clips = slices.DeleteFunc(t.Clips, func(c *Clip) bool { return !want[c.ID] })
		for _, c := range t.Clips {
			if c.Kind == "video" && !clipAudible(p, t, c) && voiceElsewhere(p, c) {
				c.Volume = 1
			}
		}
	}
	return only
}

// timedSeg 是带逐词时间的分段。Words 为空时按字数估。
type timedSeg struct {
	cutjob.Segment
	Words []speech.Word
}

// crop 只留下片段用到的那几个词；一半以上在外面的词不算。
func (s timedSeg) crop(lo, hi float64) (timedSeg, bool) {
	if len(s.Words) == 0 {
		return s, true
	}
	var keep []speech.Word
	for _, w := range s.Words {
		if mid := float64(w.S+w.E) / 2; mid >= lo && mid <= hi {
			keep = append(keep, w)
		}
	}
	if len(keep) == 0 {
		return s, false
	}
	if len(keep) < len(s.Words) {
		s.Words, s.Text = keep, speech.Join(keep)
		s.Start, s.End = keep[0].S, keep[len(keep)-1].E
	}
	return s, true
}

// ---------- 接口 ----------

func (s *Server) speechAPI(api func(string, http.HandlerFunc)) {
	m := s.E.Speech
	status := func(w http.ResponseWriter, err error) {
		if err != nil {
			fail(w, 409, err)
			return
		}
		writeJSON(w, 200, m.Status())
	}
	api("GET /api/cut/speech", func(w http.ResponseWriter, r *http.Request) { status(w, nil) })
	api("POST /api/cut/speech/install", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			English bool `json:"english"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		status(w, m.Install(a.English))
	})
	api("POST /api/cut/speech/cancel", func(w http.ResponseWriter, r *http.Request) { m.Cancel(); status(w, nil) })
	api("POST /api/cut/speech/use", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Engine string `json:"engine"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		status(w, m.Use(a.Engine))
	})
	api("POST /api/cut/speech/remove", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			English bool `json:"english"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		only := ""
		if a.English {
			only = speech.EngineEnglish
		}
		status(w, m.Remove(only))
	})
	api("POST /api/cut/speech/move", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Dir string `json:"dir"`
		}
		if !readJSON(w, r, &a) {
			return
		}
		status(w, m.Move(strings.TrimSpace(a.Dir)))
	})
	// 离线包直接当请求体传，边收边写盘
	api("POST /api/cut/speech/import", func(w http.ResponseWriter, r *http.Request) { status(w, m.Import(r.Body)) })
	// 识别草稿里还没听过的视频，全部听完才返回；关掉请求就停
	api("POST /api/cut/projects/{id}/speech", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			MediaID string `json:"mediaId"` // 给了就重新识别这一份
		}
		if !readJSON(w, r, &a) {
			return
		}
		p, err := s.E.GetProject(r.PathValue("id"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		if !m.Ready() {
			fail(w, 409, errors.New(speechReason(m.Status())))
			return
		}
		list := s.E.unheard(p)
		if a.MediaID != "" {
			one := p.FindMedia(a.MediaID)
			if one == nil {
				fail(w, 404, errors.New("没有这份素材"))
				return
			}
			s.E.forgetSpeech(p.ID, one.ID)
			list = []*Media{one}
		}
		for _, v := range list {
			if _, err := s.E.localSpeech(r.Context(), p.ID, v, nil); err != nil {
				fail(w, 409, fmt.Errorf("「%s」没有识别成功：%w", clip(v.Name, 24), err))
				return
			}
		}
		writeJSON(w, 200, map[string]int{"count": len(list)})
	})
	api("GET /api/cut/speech/licenses", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]string{}
		for _, n := range speech.LicenseNames() {
			out = append(out, map[string]string{"name": n, "text": speech.License(n)})
		}
		writeJSON(w, 200, out)
	})
}

// unheard 列出草稿里还没识别过的有声视频。
func (e *Engine) unheard(p *Project) (list []*Media) {
	for _, m := range p.Media {
		if m.HasAudio && m.Kind == "video" {
			if a := e.analysisOf(p.ID, m.ID); a == nil || !a.has("speech") && len(a.Speech) == 0 {
				list = append(list, m)
			}
		}
	}
	return list
}

// transcriptFor 给粗剪规划用的台词，时间是素材内的秒。没有就返回空。
// 只取视频，和 hearAll 识别的范围一致，报价和执行时内容才相同。
func (e *Engine) transcriptFor(p *Project, limit int) string {
	var b strings.Builder
	for _, m := range p.Media {
		a := e.analysisOf(p.ID, m.ID)
		if a == nil || len(a.Speech) == 0 || m.Kind != "video" {
			continue
		}
		fmt.Fprintf(&b, "素材 %s：\n", m.ID)
		for _, s := range a.Speech {
			fmt.Fprintf(&b, "%.2f-%.2f %s\n", sec(s.StartUs), sec(s.EndUs), s.Text)
			if b.Len() > limit {
				return b.String()
			}
		}
	}
	return b.String()
}

func roundSec(us int64) float64 { return math.Round(float64(us)/1e3) / 1e3 }
