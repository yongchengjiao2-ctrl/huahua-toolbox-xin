package cut

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// cloudInput 是一键生成的参数；界面上任务卡里可以改这些参数再「重新生成」。
type cloudInput struct {
	Prompt  string   `json:"prompt,omitempty"` // 文案 / 标题 / 图片的要求
	Text    string   `json:"text,omitempty"`   // 配音文本
	Voice   string   `json:"voice,omitempty"`
	Speed   float64  `json:"speed,omitempty"`
	Lang    string   `json:"lang,omitempty"` // 翻译目标语言 / 识别语言
	AtUs    *int64   `json:"atUs,omitempty"` // 放到时间线的位置（默认播放头）
	ClipIDs []string `json:"clipIds,omitempty"`
	Insert  bool     `json:"insert,omitempty"` // 文案：直接加到画面
}

func registerCloudRunners(h *AIHub) {
	h.cloudRun["copywrite"] = runCopywrite
	h.cloudRun["title"] = runTitle
	h.cloudRun["tts"] = runTTS
	h.cloudRun["asr"] = runASR
	h.cloudRun["translate"] = runTranslate
	h.cloudRun["cover"] = runImage
	h.cloudRun["vision"] = runVisionTask
}

func (r *cloudRun) project() (*Project, error) { return r.h.e.GetProject(r.task.ProjectID) }

func (r *cloudRun) at(p *Project) int64 {
	if r.in.AtUs != nil && *r.in.AtUs >= 0 {
		return *r.in.AtUs
	}
	return 0
}

// apply 把生成结果放进时间线：同一次操作里先删掉上次生成的片段（重新生成 = 替换），整组可一次撤销。
func (r *cloudRun) apply(label string, ops []Op) ([]string, error) {
	if r.ctx.Err() != nil {
		return nil, r.ctx.Err()
	}
	p, err := r.project()
	if err != nil {
		return nil, err
	}
	var old []string
	for _, id := range r.task.Applied {
		if _, _, c := p.FindClip(id); c != nil {
			old = append(old, id)
		}
	}
	skip := 0
	if len(old) > 0 {
		ops = append([]Op{mustOp("delete_clips", map[string]any{"clipIds": old})}, ops...)
		skip = 1
	}
	_, res, err := r.h.e.Do(p.ID, Actor{Kind: "agent", Name: r.task.Service}, label, ops)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, x := range res[skip:] {
		if x != nil {
			ids = append(ids, x.ClipIDs...)
		}
	}
	return ids, nil
}

// ensureTrack 找到同名轨道，没有就新建（新建单独记一步历史）。
func (r *cloudRun) ensureTrack(kind TrackKind, name string) (string, error) {
	p, err := r.project()
	if err != nil {
		return "", err
	}
	for _, t := range p.Tracks {
		if t.Kind == kind && t.Name == name && !t.Locked {
			return t.ID, nil
		}
	}
	_, res, err := r.h.e.Do(p.ID, Actor{Kind: "agent", Name: r.task.Service}, "新建轨道", []Op{mustOp("add_track", map[string]any{"kind": kind, "name": name})})
	if err != nil {
		return "", err
	}
	return res[0].TrackID, nil
}

// aiFile 是生成文件的保存位置（在草稿目录里，随草稿走），文件名取内容开头，时间线上一眼能认出。
func (r *cloudRun) aiFile(kind, hint, ext string) (string, error) {
	dir := filepath.Join(r.h.e.ProjectDir(r.task.ProjectID), "ai")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := kind
	if h := fileSafe(hint, 10); h != "" {
		name += "-" + h
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%s%s", name, time.Now().Format("150405.000"), ext)), nil
}

func fileSafe(s string, n int) string {
	var out []rune
	for _, c := range s {
		if len(out) >= n {
			break
		}
		if strings.ContainsRune(`\/:*?"<>|.，。！？、；：,!?;'"“”‘’（）() `+"\n\t\r", c) {
			continue
		}
		out = append(out, c)
	}
	return string(out)
}

func (r *cloudRun) importFile(path string) (*Media, error) {
	_, added, _, err := r.h.e.ImportPaths(r.ctx, r.task.ProjectID, Actor{Kind: "agent", Name: r.task.Service}, []string{path})
	if err != nil {
		return nil, err
	}
	return added[0], nil
}

// ---------- 文案 / 标题 ----------

const copySystem = "你是短视频爆款文案写手。根据要求写一段适合口播的中文文案：开头三秒抓人，句子短，口语化，分段换行，不要标题、不要表情符号、不要解释，只输出文案正文。"
const titleSystem = "你是短视频标题专家。根据内容生成 1 个吸引点击的中文标题，不超过 18 个字，不要引号和标点结尾，只输出标题。"

func runCopywrite(r *cloudRun) (any, []string, error) {
	if strings.TrimSpace(r.in.Prompt) == "" {
		return nil, nil, errors.New("先写一句要求，比如「三十秒介绍新品口红」")
	}
	r.stage("生成文案", 0.2)
	text, err := r.h.cloudChat(r.ctx, r.task.ServiceID, copySystem, r.in.Prompt, &r.charged)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"text": text}
	if !r.in.Insert {
		return out, nil, nil
	}
	p, err := r.project()
	if err != nil {
		return nil, nil, err
	}
	ids, err := r.apply("AI 文案", []Op{mustOp("add_text", map[string]any{"text": text, "startUs": r.at(p), "durationUs": 5 * Second})})
	return out, ids, err
}

func runTitle(r *cloudRun) (any, []string, error) {
	prompt := strings.TrimSpace(r.in.Prompt)
	if prompt == "" {
		p, err := r.project()
		if err != nil {
			return nil, nil, err
		}
		prompt = projectText(p, 1500)
		if prompt == "" {
			return nil, nil, errors.New("写一句视频内容，或先给视频加上字幕")
		}
	}
	r.stage("生成标题", 0.2)
	text, err := r.h.cloudChat(r.ctx, r.task.ServiceID, titleSystem, prompt, &r.charged)
	if err != nil {
		return nil, nil, err
	}
	text = strings.Trim(strings.SplitN(text, "\n", 2)[0], "「」\"“”《》 ")
	p, err := r.project()
	if err != nil {
		return nil, nil, err
	}
	style := defaultTextStyle()
	style.Size, style.Color = 0.085, "#FFE14D"
	ids, err := r.apply("AI 标题", []Op{mustOp("add_text", map[string]any{"text": text, "startUs": r.at(p), "durationUs": 3 * Second, "style": style, "y": 0.55})})
	return map[string]any{"text": text}, ids, err
}

// projectText 取草稿里的字幕 / 文字，作为生成标题的依据。
func projectText(p *Project, max int) string {
	var parts []string
	n := 0
	for _, c := range textClips(p, nil) {
		parts = append(parts, c.Text)
		n += len([]rune(c.Text))
		if n > max {
			break
		}
	}
	return strings.Join(parts, "\n")
}

// ---------- 配音 ----------

func runTTS(r *cloudRun) (any, []string, error) {
	text := strings.TrimSpace(r.in.Text)
	if text == "" {
		return nil, nil, errors.New("先输入要配音的文字")
	}
	r.stage("合成配音", 0.2)
	body := map[string]any{"model": r.task.ServiceID, "input": text, "response_format": "mp3"}
	if r.in.Voice != "" {
		body["voice"] = r.in.Voice
	}
	if r.in.Speed > 0 {
		body["speed"] = r.in.Speed
	}
	res, err := r.h.cloudCall(r.ctx, http.MethodPost, gwPrefix+"/v1/audio/speech", "application/json", mustJSON(body))
	if err != nil {
		return nil, nil, err
	}
	r.charged += res.Charged
	r.stage("放入时间线", 0.8)
	path, err := r.aiFile("配音", text, audioExt(res.Type, res.Body))
	if err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(path, res.Body, 0o644); err != nil {
		return nil, nil, err
	}
	m, err := r.importFile(path)
	if err != nil {
		return nil, nil, err
	}
	p, err := r.project()
	if err != nil {
		return nil, nil, err
	}
	ids, err := r.apply("AI 配音", []Op{mustOp("add_clip", map[string]any{"mediaId": m.ID, "startUs": r.at(p), "asAudio": true, "trackId": audioTrackID(p)})})
	return map[string]any{"mediaId": m.ID, "durationUs": m.DurationUs}, ids, err
}

func audioTrackID(p *Project) string {
	for _, t := range p.Tracks {
		if t.Kind == TrackAudio && !t.Locked {
			return t.ID
		}
	}
	return ""
}

func audioExt(ctype string, b []byte) string {
	switch {
	case strings.Contains(ctype, "wav") || (len(b) > 4 && string(b[:4]) == "RIFF"):
		return ".wav"
	case strings.Contains(ctype, "ogg") || strings.Contains(ctype, "opus"):
		return ".ogg"
	case strings.Contains(ctype, "aac"):
		return ".aac"
	case strings.Contains(ctype, "flac"):
		return ".flac"
	}
	return ".mp3"
}

// ---------- 识别字幕 ----------

func runASR(r *cloudRun) (any, []string, error) {
	p, err := r.project()
	if err != nil {
		return nil, nil, err
	}
	clips := targetClips(p, r.in.ClipIDs)
	var withAudio []*Clip
	for _, c := range clips {
		if m := p.FindMedia(c.MediaID); m != nil && (m.HasAudio || m.Kind == "audio") {
			withAudio = append(withAudio, c)
		}
	}
	if len(withAudio) == 0 {
		return nil, nil, errors.New("没有带声音的片段：选中片段，或在主轨放入视频")
	}
	sort.Slice(withAudio, func(i, j int) bool { return withAudio[i].StartUs < withAudio[j].StartUs })
	var cues []CaptionCue
	for i, c := range withAudio {
		base := float64(i) / float64(len(withAudio))
		r.stage(fmt.Sprintf("提取声音 %d/%d", i+1, len(withAudio)), base+0.05/float64(len(withAudio)))
		m := p.FindMedia(c.MediaID)
		lo, hi := clipSourceRange(c)
		wav, err := r.aiFile("识别", "", ".wav")
		if err != nil {
			return nil, nil, err
		}
		_, err = ffmpegStderr(r.ctx, r.h.e, "-hide_banner", "-y", "-ss", secStr(lo), "-t", secStr(hi-lo), "-i", m.Path, "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav)
		if err != nil {
			return nil, nil, err
		}
		r.stage(fmt.Sprintf("识别字幕 %d/%d", i+1, len(withAudio)), base+0.3/float64(len(withAudio)))
		tr, err := r.h.cloudTranscribe(r.ctx, r.task.ServiceID, wav, (hi-lo)/1e6, r.in.Lang, &r.charged)
		_ = os.Remove(wav)
		if err != nil {
			return nil, nil, err
		}
		segs := tr.Segments
		if len(segs) == 0 && strings.TrimSpace(tr.Text) != "" {
			segs = append(segs, struct {
				Start float64 `json:"start"`
				End   float64 `json:"end"`
				Text  string  `json:"text"`
			}{0, (hi - lo) / 1e6, tr.Text})
		}
		for _, s := range segs {
			a := sourceToTimeline(c, lo+s.Start*1e6)
			b := sourceToTimeline(c, lo+s.End*1e6)
			if a > b {
				a, b = b, a
			}
			a, b = max(a, c.StartUs), min(b, c.EndUs())
			if b-a < 100_000 || strings.TrimSpace(s.Text) == "" {
				continue
			}
			cues = append(cues, CaptionCue{StartUs: a, DurationUs: b - a, Text: strings.TrimSpace(s.Text), LinkedTo: c.ID})
		}
	}
	if len(cues) == 0 {
		return nil, nil, errors.New("没有识别到人声")
	}
	ids, err := r.apply("AI 识别字幕", []Op{mustOp("set_captions", map[string]any{"cues": cues})})
	return map[string]any{"count": len(cues)}, ids, err
}

// clipSourceRange：片段用到的素材区间（微秒）。
func clipSourceRange(c *Clip) (float64, float64) {
	a, b := srcAt(c, 0), srcAt(c, float64(c.DurationUs))
	if a > b {
		a, b = b, a
	}
	return a, b
}

// sourceToTimeline：素材时间 → 时间线时间（变速 / 曲线 / 倒放都适用，二分反解 srcAt）。
func sourceToTimeline(c *Clip, src float64) int64 {
	lo, hi := 0.0, float64(c.DurationUs)
	inc := srcAt(c, hi) >= srcAt(c, lo)
	for i := 0; i < 40; i++ {
		mid := (lo + hi) / 2
		if (srcAt(c, mid) < src) == inc {
			lo = mid
		} else {
			hi = mid
		}
	}
	return c.StartUs + int64(math.Round((lo+hi)/2))
}

func secStr(us float64) string { return strconv.FormatFloat(math.Max(0, us)/1e6, 'f', 3, 64) }

// ---------- 字幕翻译 ----------

var reNumbered = regexp.MustCompile(`^\s*(\d+)\s*[.、:：)）]\s*(.*)$`)

// textClips 返回要翻译的文字：指定的，或全部字幕（没有字幕时用全部文字），按时间排序。
func textClips(p *Project, ids []string) []*Clip {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var caps, texts []*Clip
	for _, t := range p.Tracks {
		if t.Kind != TrackText {
			continue
		}
		for _, c := range t.Clips {
			if strings.TrimSpace(c.Text) == "" || (len(want) > 0 && !want[c.ID]) {
				continue
			}
			if c.Kind == "caption" {
				caps = append(caps, c)
			} else {
				texts = append(texts, c)
			}
		}
	}
	out := caps
	if len(out) == 0 || len(want) > 0 {
		out = append(caps, texts...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartUs < out[j].StartUs })
	return out
}

func runTranslate(r *cloudRun) (any, []string, error) {
	lang := strings.TrimSpace(r.in.Lang)
	if lang == "" {
		lang = "英语"
	}
	p, err := r.project()
	if err != nil {
		return nil, nil, err
	}
	src := textClips(p, r.in.ClipIDs)
	if len(src) == 0 {
		return nil, nil, errors.New("没有可翻译的字幕：先识别字幕或添加文字")
	}
	var sb strings.Builder
	for i, c := range src {
		fmt.Fprintf(&sb, "%d. %s\n", i+1, strings.ReplaceAll(c.Text, "\n", " "))
	}
	r.stage("翻译中", 0.2)
	sys := fmt.Sprintf("你是专业字幕翻译。把每一行翻译成%s，口语自然、简短。保持编号和行数完全一致，每行格式「编号. 译文」，不要输出其他内容。", lang)
	out, err := r.h.cloudChat(r.ctx, r.task.ServiceID, sys, sb.String(), &r.charged)
	if err != nil {
		return nil, nil, err
	}
	got := map[int]string{}
	for _, line := range strings.Split(out, "\n") {
		if m := reNumbered.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			if s := strings.TrimSpace(m[2]); s != "" && n >= 1 && n <= len(src) {
				got[n-1] = s
			}
		}
	}
	if len(got) == 0 {
		return nil, nil, errors.New("翻译结果无法对齐到字幕，请重试")
	}
	track, err := r.ensureTrack(TrackText, "字幕 · "+lang)
	if err != nil {
		return nil, nil, err
	}
	var ops []Op
	for i, c := range src {
		s, ok := got[i]
		if !ok {
			continue
		}
		st := defaultTextStyle()
		if c.Style != nil {
			cp := *c.Style
			st = &cp
		}
		st.Size *= 0.8
		y := c.Transform.Y - 0.08
		ops = append(ops, mustOp("add_text", map[string]any{"text": s, "trackId": track, "startUs": c.StartUs, "durationUs": c.DurationUs, "style": st, "y": y}))
	}
	ids, err := r.apply("AI 字幕翻译", ops)
	return map[string]any{"count": len(ops), "missing": len(src) - len(got), "lang": lang}, ids, err
}

// ---------- AI 图片 ----------

func runImage(r *cloudRun) (any, []string, error) {
	prompt := strings.TrimSpace(r.in.Prompt)
	if prompt == "" {
		return nil, nil, errors.New("先描述想要的画面")
	}
	p, err := r.project()
	if err != nil {
		return nil, nil, err
	}
	size := "1024x1024"
	if p.Width > 0 && p.Height > 0 {
		if p.Height > p.Width {
			size = "1024x1792"
		} else if p.Width > p.Height {
			size = "1792x1024"
		}
	}
	r.stage("生成图片", 0.2)
	var out struct {
		Data []struct {
			URL     string `json:"url"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := r.h.cloudJSON(r.ctx, http.MethodPost, gwPrefix+"/v1/images/generations",
		map[string]any{"model": r.task.ServiceID, "prompt": prompt, "n": 1, "size": size, "response_format": "b64_json"}, &out, &r.charged); err != nil {
		return nil, nil, err
	}
	if len(out.Data) == 0 {
		return nil, nil, errors.New("没有生成图片")
	}
	r.stage("下载图片", 0.7)
	var img []byte
	if out.Data[0].B64JSON != "" {
		img, err = base64.StdEncoding.DecodeString(out.Data[0].B64JSON)
	} else {
		img, err = download(r.ctx, out.Data[0].URL)
	}
	if err != nil || len(img) == 0 {
		return nil, nil, fmt.Errorf("图片下载失败：%v", err)
	}
	path, err := r.aiFile("AI图片", prompt, imageExt(img))
	if err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(path, img, 0o644); err != nil {
		return nil, nil, err
	}
	m, err := r.importFile(path)
	if err != nil {
		return nil, nil, err
	}
	p, _ = r.project()
	args := map[string]any{"mediaId": m.ID, "durationUs": 3 * Second}
	if main := p.MainTrack(); main != nil && len(main.Clips) > 0 {
		track, err := r.ensureTrack(TrackVideo, "AI 图片")
		if err != nil {
			return nil, nil, err
		}
		args["trackId"], args["startUs"] = track, r.at(p)
	}
	ids, err := r.apply("AI 图片", []Op{mustOp("add_clip", args)})
	return map[string]any{"mediaId": m.ID}, ids, err
}

func download(ctx context.Context, u string) ([]byte, error) {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, errors.New("图片地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func imageExt(b []byte) string {
	switch {
	case len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8:
		return ".jpg"
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return ".webp"
	}
	return ".png"
}

func mustJSON(v any) []byte { return mustOp("", v).Args }
