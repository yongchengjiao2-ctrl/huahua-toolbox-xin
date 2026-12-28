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
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// 分镜表：剧本拆成镜头段落 → 每段匹配素材（口播按台词对齐人声，空镜按画面描述）→ 用户逐行修改 →
// 生成粗剪计划，多光标同步落到时间线（整组一次撤销）。

type SBPick struct {
	MediaID string  `json:"mediaId"`
	InUs    int64   `json:"inUs"`
	OutUs   int64   `json:"outUs"`
	Score   float64 `json:"score,omitempty"`
	Why     string  `json:"why,omitempty"` // 台词对齐 / 画面匹配 / 按顺序 / 手动
}

type SBRow struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`             // 台词 / 旁白
	Visual  string   `json:"visual,omitempty"` // 画面要求
	DurUs   int64    `json:"durUs"`
	Kind    string   `json:"kind"` // talk：素材自带人声；broll：空镜（配旁白）
	Pick    *SBPick  `json:"pick,omitempty"`
	Alts    []SBPick `json:"alts,omitempty"`
	Locked  bool     `json:"locked,omitempty"` // 手动选过镜头，重新匹配时保留
	VoiceID string   `json:"voiceMediaId,omitempty"`
	VoiceOf string   `json:"voiceText,omitempty"` // 配音对应的台词，台词改了就重配
	VoiceUs int64    `json:"voiceUs,omitempty"`
}

type Storyboard struct {
	EditSkillID string `json:"editSkillId,omitempty"`
	EditPrompt  string `json:"editPrompt,omitempty"`
	SoundMode   string `json:"soundMode,omitempty"`

	ProjectID string    `json:"projectId"`
	Template  string    `json:"template"`
	Script    string    `json:"script"`
	Rows      []*SBRow  `json:"rows"`
	Voice     bool      `json:"voice"` // 空镜段落用 AI 配音读旁白
	VoiceName string    `json:"voiceName,omitempty"`
	Captions  bool      `json:"captions"`        // 生成字幕
	Music     string    `json:"music,omitempty"` // 配乐素材 ID（空 = 自动挑一首没有人声的音频）
	Status    string    `json:"status"`          // draft | generating | done
	PlanID    string    `json:"planId,omitempty"`
	Cost      float64   `json:"cost"`
	Notes     []string  `json:"notes,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

var sbMu sync.Mutex

func (e *Engine) sbPath(pid string) string {
	return filepath.Join(e.ProjectDir(pid), "storyboard.json")
}

func (e *Engine) GetStoryboard(pid string) (*Storyboard, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	sbMu.Lock()
	defer sbMu.Unlock()
	return e.loadSB(p), nil
}

func (e *Engine) loadSB(p *Project) *Storyboard {
	sb := &Storyboard{ProjectID: p.ID, Template: p.Template, Script: p.Script, Status: "draft", Captions: true, Voice: false}
	if b, err := os.ReadFile(e.sbPath(p.ID)); err == nil {
		_ = json.Unmarshal(b, sb)
	}
	if sb.Rows == nil {
		sb.Rows = []*SBRow{}
	}
	return sb
}

func (e *Engine) saveSB(sb *Storyboard) error {
	sb.UpdatedAt = time.Now()
	b, err := json.MarshalIndent(sb, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.ProjectDir(sb.ProjectID), 0o755); err != nil {
		return err
	}
	tmp := e.sbPath(sb.ProjectID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, e.sbPath(sb.ProjectID)); err != nil {
		return err
	}
	e.Hub.Publish(Event{Type: "storyboard", ProjectID: sb.ProjectID, Data: sb})
	return nil
}

// SaveStoryboard 保存界面上的修改（行的增删改、选镜头、开关）。
func (e *Engine) SaveStoryboard(pid string, in *Storyboard) (*Storyboard, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	sbMu.Lock()
	defer sbMu.Unlock()
	cur := e.loadSB(p)
	if cur.Status == "generating" {
		return nil, errors.New("正在生成粗剪，稍后再改")
	}
	if in.EditSkillID == "" && in.EditPrompt == "" {
		in.EditSkillID, in.EditPrompt = cur.EditSkillID, cur.EditPrompt
	}
	if in.SoundMode == "" {
		in.SoundMode = cur.SoundMode
	}
	in.ProjectID, in.Cost, in.PlanID, in.Status = p.ID, cur.Cost, cur.PlanID, "draft"
	if _, ok := Templates[in.Template]; !ok {
		in.Template = cur.Template
	}
	for _, r := range in.Rows {
		normRow(p, r)
	}
	if in.Rows == nil {
		in.Rows = []*SBRow{}
	}
	return in, e.saveSB(in)
}

func normRow(p *Project, r *SBRow) {
	if r.ID == "" {
		r.ID = newID("row")
	}
	r.Text, r.Visual = strings.TrimSpace(r.Text), strings.TrimSpace(r.Visual)
	if r.Kind != "talk" {
		r.Kind = "broll"
	}
	if r.Pick != nil {
		m := p.FindMedia(r.Pick.MediaID)
		if m == nil {
			r.Pick = nil
		} else {
			fitPick(m, r.Pick, 0)
		}
	}
	if r.DurUs <= 0 {
		if r.Pick != nil {
			r.DurUs = r.Pick.OutUs - r.Pick.InUs
		} else {
			r.DurUs = estDur(r.Text)
		}
	}
	r.DurUs = max(300_000, min(60*Second, r.DurUs))
}

// fitPick 把入出点收进素材范围；dur>0 时按时长调整出点（不够就往前挪入点）。
func fitPick(m *Media, pk *SBPick, dur int64) {
	if m.Kind == "image" {
		if dur > 0 {
			pk.InUs, pk.OutUs = 0, dur
		} else if pk.OutUs <= pk.InUs {
			pk.InUs, pk.OutUs = 0, defaultImageDur.Load()
		}
		return
	}
	if dur > 0 {
		pk.OutUs = pk.InUs + dur
	}
	if pk.OutUs > m.DurationUs {
		pk.InUs -= pk.OutUs - m.DurationUs
		pk.OutUs = m.DurationUs
	}
	pk.InUs = max(0, pk.InUs)
	if pk.OutUs <= pk.InUs {
		pk.OutUs = min(m.DurationUs, pk.InUs+Second)
	}
}

// estDur：旁白按每秒 4.5 个字估时长，1.5–8 秒。
func estDur(text string) int64 {
	n := len([]rune(normText(text)))
	if n == 0 {
		return 2500 * 1000
	}
	d := float64(n)/4.5 + 0.4
	return int64(math.Max(1.5, math.Min(8, d)) * 1e6)
}

// ---------- 剧本分段 ----------

var reVisualHint = regexp.MustCompile(`[【\[]([^】\]]*)[】\]]`)
var reSentenceEnd = regexp.MustCompile(`([。！？!?；;…]+)`)

// SplitScript 本机分段：一行一个镜头；一行太长（> 40 字）再按句号拆。【】里是画面提示。
func SplitScript(script string) []*SBRow {
	var rows []*SBRow
	for _, line := range strings.Split(strings.ReplaceAll(script, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var visual []string
		for _, m := range reVisualHint.FindAllStringSubmatch(line, -1) {
			if v := strings.TrimSpace(m[1]); v != "" {
				visual = append(visual, v)
			}
		}
		text := strings.TrimSpace(reVisualHint.ReplaceAllString(line, ""))
		parts := []string{text}
		if len([]rune(text)) > 40 {
			parts = splitSentences(text, 28)
		}
		for i, t := range parts {
			r := &SBRow{ID: newID("row"), Text: t, Kind: "broll"}
			if i == 0 {
				r.Visual = strings.Join(visual, "；")
			}
			r.DurUs = estDur(t)
			rows = append(rows, r)
		}
	}
	return rows
}

// Apply rhythm only to estimated shots. Speech-matched rows inherit real audio boundaries later.
func splitForTrial(script, skill string) []*SBRow {
	rows := SplitScript(script)
	if skill == "" {
		return rows
	}
	var out []*SBRow
	for _, r := range rows {
		parts := []string{r.Text}
		switch skill {
		case "talk-clear", "talk-interview", "shop-problem", "drama-dialogue", "drama-comic", "mix-beat", "free-highlight":
			if strings.TrimSpace(r.Text) != "" {
				parts = splitSentences(r.Text, 1)
			}
		}
		for _, part := range parts {
			v := *r
			v.ID = newID("row")
			v.Text = part
			v.DurUs = estDur(part)
			switch skill {
			case "talk-interview", "talk-tutorial", "shop-detail", "drama-dialogue", "vlog-travel":
				v.DurUs += 350000
			case "vlog-calm", "mix-memory", "drama-suspense":
				v.DurUs += 800000
			case "mix-beat", "free-highlight":
				if part == "" {
					v.DurUs = 1250000
				}
			}
			out = append(out, &v)
		}
	}
	return out
}

// splitSentences 按句末标点切，再把短句拼到接近 target 字。
func splitSentences(s string, target int) []string {
	marked := reSentenceEnd.ReplaceAllString(s, "$1\x00")
	var out []string
	cur := ""
	for _, seg := range strings.Split(marked, "\x00") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		if cur != "" && len([]rune(cur))+len([]rune(seg)) > target {
			out = append(out, cur)
			cur = ""
		}
		cur += seg
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

const segmentSystem = "你是短视频分镜师。把剧本拆成镜头段落：每段一句完整的旁白或台词（10–30 字），写出这段需要的画面（景别、主体、场景，15 字以内），估一个时长（秒）。" +
	"不改写台词原文，不遗漏，不新增。" + `只输出 JSON 数组，例如 [{"text":"今天带你逛遍老城区","visual":"老城区街景全景","sec":3}]`

func (e *Engine) aiSplitScript(ctx context.Context, script, template, direction string, cost *float64) ([]*SBRow, error) {
	brief := templateBrief[template]
	text, err := e.AI.cloudChat(ctx, "", segmentSystem+"成片类型："+brief, direction+script, cost)
	if err != nil {
		return nil, err
	}
	var items []struct {
		Text   string  `json:"text"`
		Visual string  `json:"visual"`
		Sec    float64 `json:"sec"`
	}
	if err := json.Unmarshal([]byte(jsonSlice(text, '[', ']')), &items); err != nil || len(items) == 0 {
		return nil, fmt.Errorf("分段结果格式不对：%s", clip(text, 80))
	}
	var rows []*SBRow
	for _, it := range items {
		if strings.TrimSpace(it.Text) == "" && strings.TrimSpace(it.Visual) == "" {
			continue
		}
		r := &SBRow{ID: newID("row"), Text: strings.TrimSpace(it.Text), Visual: strings.TrimSpace(it.Visual), Kind: "broll"}
		r.DurUs = estDur(r.Text)
		if it.Sec > 0.5 && it.Sec < 20 {
			r.DurUs = int64(math.Max(float64(r.DurUs), it.Sec*1e6))
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// ---------- 匹配 ----------

type BuildOptions struct {
	EditSkillID string `json:"editSkillId,omitempty"`
	EditPrompt  string `json:"editPrompt,omitempty"`
	SoundMode   string `json:"soundMode,omitempty"`

	Script   string `json:"script,omitempty"`   // 空 = 用草稿里的剧本
	Template string `json:"template,omitempty"` // 空 = 用草稿的成片类型
	UseAI    bool   `json:"useAI"`              // 用云端模型分段、匹配（扣积分）；false 只用本机规则
}

// BuildStoryboard：分段 + 匹配，覆盖原分镜表。
func (e *Engine) BuildStoryboard(ctx context.Context, pid string, o BuildOptions) (*Storyboard, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	if o.UseAI {
		if err := e.AI.verifyCloudEdit(); err != nil {
			return nil, err
		}
	}
	script := strings.TrimSpace(o.Script)
	if script == "" {
		script = p.Script
	}
	if script == "" {
		return nil, errors.New("还没有剧本：在新建向导或分镜表里写一份")
	}
	tpl := o.Template
	if _, ok := Templates[tpl]; !ok {
		tpl = p.Template
	}
	if script != p.Script || tpl != p.Template {
		if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "更新剧本", []Op{mustOp("set_project", map[string]any{"script": script, "template": tpl})}); err != nil {
			return nil, err
		}
		p, _ = e.GetProject(pid)
	}
	sbMu.Lock()
	prev := e.loadSB(p)
	sbMu.Unlock()
	if prev.Status == "generating" {
		return nil, errors.New("正在生成粗剪，稍后再试")
	}
	useAI := o.UseAI
	sb := &Storyboard{EditSkillID: strings.TrimSpace(o.EditSkillID), EditPrompt: strings.TrimSpace(o.EditPrompt), SoundMode: o.SoundMode, ProjectID: p.ID, Template: tpl, Script: script, Status: "draft", Voice: useAI && prev.Voice, VoiceName: prev.VoiceName, Captions: prev.Captions, Music: prev.Music, Cost: prev.Cost}
	var rows []*SBRow
	if useAI {
		rows, err = e.aiSplitScript(ctx, script, tpl, sb.direction(), &sb.Cost)
		if err != nil {
			return nil, fmt.Errorf("云端分段失败：%w", err)
		}
	}
	if len(rows) == 0 {
		if useAI {
			return nil, errors.New("云端没有返回有效分镜，未应用")
		}
		rows = splitForTrial(script, sb.EditSkillID)
	}
	if len(rows) == 0 {
		return nil, errors.New("剧本里没有内容")
	}
	sb.Rows = compactDialogue(rows)
	if len(rows) != len(sb.Rows) {
		sb.Notes = append(sb.Notes, fmt.Sprintf("合并了 %d 处相邻重复台词", len(rows)-len(sb.Rows)))
	}
	notes, err := e.matchRows(ctx, p, sb, nil, useAI)
	if err != nil {
		return nil, err
	}
	sb.Notes = append(sb.Notes, notes...)
	sbMu.Lock()
	defer sbMu.Unlock()
	return sb, e.saveSB(sb)
}

func (sb *Storyboard) direction() string {
	if sb.EditSkillID == "" && sb.EditPrompt == "" {
		return ""
	}
	return fmt.Sprintf("【剪辑方法 %s】%s\n应用以上选镜、节奏要求，遵守原剧本对白顺序，同一台词只匹配一次，不改输出格式。\n", clip(sb.EditSkillID, 128), clip(sb.EditPrompt, 8000))
}

// Only collapse accidental neighbouring copies. A changed stage direction or an
// intervening beat can signal intentional repetition.
func compactDialogue(rows []*SBRow) []*SBRow {
	out := make([]*SBRow, 0, len(rows))
	for _, row := range rows {
		if len(out) > 0 {
			prev := out[len(out)-1]
			text := normText(row.Text)
			if text != "" && text == normText(prev.Text) && row.Visual == prev.Visual && !row.Locked && !prev.Locked {
				continue
			}
		}
		out = append(out, row)
	}
	return out
}

func (e *Engine) RematchStoryboard(ctx context.Context, pid string, rowIDs []string, useAI bool) (*Storyboard, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	sbMu.Lock()
	sb := e.loadSB(p)
	sbMu.Unlock()
	if len(sb.Rows) == 0 {
		return nil, errors.New("分镜表是空的，先拆分剧本")
	}
	sb.Notes = nil
	if useAI {
		if err := e.AI.verifyCloudEdit(); err != nil {
			return nil, err
		}
	}
	notes, err := e.matchRows(ctx, p, sb, rowIDs, useAI)
	if err != nil {
		return nil, err
	}
	sb.Notes = notes
	sbMu.Lock()
	defer sbMu.Unlock()
	return sb, e.saveSB(sb)
}

type shotRef struct {
	key   string // S1、S2…（给模型看的编号）
	m     *Media
	order int
	shot  Shot
}

type speechRef struct {
	m    *Media
	segs []SpeechSeg
}

func normText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// lcsRatio：b 里能按顺序找到 a 的字数占比（台词对齐人声用，容忍识别错字和口误）。
func lcsRatio(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			if ra[i-1] == rb[j-1] {
				cur[j] = prev[j-1] + 1
			} else {
				cur[j] = max(prev[j], cur[j-1])
			}
		}
		prev, cur = cur, prev
	}
	l := float64(prev[len(rb)])
	// 同时惩罚 b 比 a 长太多（窗口里多出的话不属于这句）
	return l / float64(len(ra)) * math.Min(1, float64(len(ra)+2)/float64(len(rb)))
}

func bigrams(s string) map[string]bool {
	r := []rune(normText(s))
	out := map[string]bool{}
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])] = true
	}
	if len(r) == 1 {
		out[string(r)] = true
	}
	return out
}

func kwScore(query string, sr shotRef) float64 {
	q := bigrams(query)
	if len(q) == 0 {
		return 0
	}
	name := strings.TrimSuffix(sr.m.Name, filepath.Ext(sr.m.Name))
	doc := bigrams(sr.shot.Desc + " " + strings.Join(sr.shot.Tags, " ") + " " + name)
	hit := 0
	for g := range q {
		if doc[g] {
			hit++
		}
	}
	s := float64(hit) / float64(len(q))
	nq := normText(query)
	for _, t := range sr.shot.Tags {
		if nt := normText(t); len([]rune(nt)) >= 2 && strings.Contains(nq, nt) {
			s += 0.25
		}
	}
	return s
}

func (e *Engine) matchRows(ctx context.Context, p *Project, sb *Storyboard, only []string, useAI bool) ([]string, error) {
	var notes []string
	var shots []shotRef
	var speech []speechRef
	described := 0
	for oi, m := range p.Media {
		an := e.analysisOf(p.ID, m.ID)
		switch m.Kind {
		case "video", "image":
			list := []Shot{{InUs: 0, OutUs: m.DurationUs}}
			if m.Kind == "image" {
				list[0].OutUs = defaultImageDur.Load()
			}
			if an != nil && len(an.Shots) > 0 {
				list = an.Shots
			}
			for _, s := range list {
				if m.Kind == "video" {
					s.InUs = max(0, s.InUs)
					s.OutUs = min(s.OutUs, m.DurationUs)
					if s.InUs >= s.OutUs {
						continue
					}
				}
				if s.Desc != "" {
					described++
				}
				shots = append(shots, shotRef{key: fmt.Sprintf("S%d", len(shots)+1), m: m, order: oi, shot: s})
			}
		}
		if an != nil && len(an.Speech) > 0 && m.Kind == "video" {
			speech = append(speech, speechRef{m: m, segs: an.Speech})
		}
	}
	if len(shots) == 0 {
		return nil, errors.New("还没有可用的视频或图片素材")
	}
	if described == 0 {
		notes = append(notes, "素材还没有画面描述，空镜按文件名和导入顺序匹配；登录后做「素材分析」能匹配得更准")
	}
	want := func(r *SBRow) bool { return !r.Locked && (len(only) == 0 || containsStr(only, r.ID)) }

	// 被锁定 / 不重配的行占用的镜头，尽量不重复用
	occupied := map[string][]SBPick{}
	reserve := func(pk *SBPick) { occupied[pk.MediaID] = append(occupied[pk.MediaID], *pk) }
	overlaps := func(pk SBPick) bool {
		for _, v := range occupied[pk.MediaID] {
			if pk.InUs < v.OutUs && pk.OutUs > v.InUs {
				return true
			}
		}
		return false
	}

	for _, r := range sb.Rows {
		if !want(r) && r.Pick != nil {
			reserve(r.Pick)
		}
	}

	// 1. 口播：台词对齐人声
	usedSeg := map[string]bool{}
	for _, r := range sb.Rows {
		if !want(r) {
			continue
		}
		r.Pick, r.Alts, r.Kind = nil, nil, "broll"
		nt := normText(r.Text)
		if nt == "" || len(speech) == 0 {
			continue
		}
		type cand struct {
			pk     SBPick
			mid    string
			lo, hi int // 用到的人声分段
		}
		var cands []cand
		for _, sp := range speech {
			for i := range sp.segs {
				joined, end := "", sp.segs[i].EndUs
				for k := i; k < len(sp.segs) && k < i+3; k++ {
					joined += normText(sp.segs[k].Text)
					end = sp.segs[k].EndUs
					sc := lcsRatio(nt, joined)
					if len([]rune(nt)) < 4 && nt != joined {
						continue
					}
					if sc >= 0.6 {
						a, b := max(0, sp.segs[i].StartUs-150_000), min(sp.m.DurationUs, end+200_000)
						// Keep breath handles from repeating a neighbouring utterance.
						if i > 0 {
							a = max(a, (sp.segs[i-1].EndUs+sp.segs[i].StartUs)/2)
						}
						if k+1 < len(sp.segs) {
							b = min(b, (end+sp.segs[k+1].StartUs)/2)
						}
						if b <= a {
							continue
						}
						if r.Visual != "" {
							best := 0.
							for _, sr := range shots {
								if sr.m.ID == sp.m.ID && sr.shot.OutUs > a && sr.shot.InUs < b {
									best = max(best, kwScore(r.Visual, sr))
								}
							}
							sc = .8*sc + .2*min(1., best)
						}
						cands = append(cands, cand{SBPick{MediaID: sp.m.ID, InUs: a, OutUs: b, Score: sc, Why: "台词对齐"}, sp.m.ID, i, k})
					}
				}
			}
		}
		// 分数高的优先，同分取用到分段少的（更贴合这一句）
		sort.SliceStable(cands, func(a, b int) bool {
			if math.Abs(cands[a].pk.Score-cands[b].pk.Score) > 1e-9 {
				return cands[a].pk.Score > cands[b].pk.Score
			}
			return cands[a].hi-cands[a].lo < cands[b].hi-cands[b].lo
		})
		taken := func(c cand) bool {
			for k := c.lo; k <= c.hi; k++ {
				if usedSeg[fmt.Sprintf("%s#%d", c.mid, k)] {
					return true
				}
			}
			return false
		}
		for _, c := range cands {
			if taken(c) || overlaps(c.pk) {
				continue // 一段人声只给一句台词
			}
			pk := c.pk
			reserve(&pk)
			r.Pick, r.Kind, r.DurUs = &pk, "talk", pk.OutUs-pk.InUs
			for k := c.lo; k <= c.hi; k++ {
				usedSeg[fmt.Sprintf("%s#%d", c.mid, k)] = true
			}
			break
		}
		for _, c := range cands {
			if r.Pick != nil && c.pk != *r.Pick && len(r.Alts) < 3 {
				r.Alts = append(r.Alts, c.pk)
			}
		}
	}

	// 2. 空镜：画面匹配
	var broll []*SBRow
	for _, r := range sb.Rows {
		if want(r) && r.Kind == "broll" {
			broll = append(broll, r)
		}
	}
	if len(broll) == 0 {
		return notes, nil
	}
	// 口播段用掉的素材区间不再当空镜
	inTalk := func(sr shotRef) bool {
		for _, r := range sb.Rows {
			if r.Kind == "talk" && r.Pick != nil && r.Pick.MediaID == sr.m.ID && sr.shot.InUs < r.Pick.OutUs && sr.shot.OutUs > r.Pick.InUs {
				return true
			}
		}
		return false
	}
	var pool []shotRef
	for _, sr := range shots {
		if !inTalk(sr) {
			pool = append(pool, sr)
		}
	}
	if len(pool) == 0 {
		pool = shots
	}

	aiBest := map[*SBRow][]string{}
	if useAI && described == 0 {
		return nil, errors.New("没有可用的画面描述，请先完成云端视觉分析")
	}
	if useAI && described > 0 {
		if err := e.AI.verifyCloudEdit(); err != nil {
			return nil, err
		}
		var cost float64
		res, err := e.aiMatch(ctx, broll, pool, sb.direction(), &cost)
		sb.Cost += cost
		if err != nil {
			return nil, fmt.Errorf("云端选镜失败：%w", err)
		} else {
			aiBest = res
		}
	}
	byKey := map[string]shotRef{}
	for _, sr := range pool {
		byKey[sr.key] = sr
	}
	seq := 0 // 按顺序兜底：下一个没用过的镜头
	nextUnused := func() (shotRef, bool) {
		for n := 0; n < len(pool); n++ {
			sr := pool[(seq+n)%len(pool)]
			if len(occupied[sr.m.ID]) == 0 {
				seq = (seq + n + 1) % len(pool)
				return sr, true
			}
		}
		for n := 0; n < len(pool); n++ {
			sr := pool[(seq+n)%len(pool)]
			if !overlaps(SBPick{MediaID: sr.m.ID, InUs: sr.shot.InUs, OutUs: sr.shot.OutUs}) {
				seq = (seq + n + 1) % len(pool)
				return sr, true
			}
		}
		sr := pool[seq%len(pool)]
		seq++
		return sr, false
	}
	toPick := func(sr shotRef, dur int64, score float64, why string) SBPick {
		pk := SBPick{MediaID: sr.m.ID, InUs: sr.shot.InUs, Score: math.Round(score*100) / 100, Why: why}
		if l := sr.shot.OutUs - sr.shot.InUs; l > dur {
			pk.InUs += (l - dur) / 2 // 取镜头中段
		}
		if sr.m.Kind == "video" {
			dur = min(dur, sr.shot.OutUs-sr.shot.InUs)
		}
		fitPick(sr.m, &pk, dur)
		return pk
	}
	styleScore := map[string]float64{}
	if sb.EditPrompt != "" {
		for _, sr := range pool {
			styleScore[sr.key] = .15 * min(1., kwScore(sb.EditPrompt, sr))
		}
	}
	for _, r := range broll {
		query := r.Visual + " " + r.Text
		type scored struct {
			sr shotRef
			s  float64
		}
		var ranked []scored
		if keys := aiBest[r]; len(keys) > 0 {
			for i, k := range keys {
				if sr, ok := byKey[k]; ok {
					ranked = append(ranked, scored{sr, 1 - 0.1*float64(i)})
				}
			}
		}
		why := "画面匹配"
		if len(ranked) == 0 {
			for _, sr := range pool {
				// 画面要求是最直接的线索，单独算一次；台词只作补充
				s := kwScore(query, sr)
				if strings.TrimSpace(r.Visual) != "" {
					s = math.Max(kwScore(r.Visual, sr), 0.6*s)
				}
				s += styleScore[sr.key]
				if s > 0 {
					ranked = append(ranked, scored{sr, s})
				}
			}

			why = "关键词匹配"
		}
		for i, c := range ranked {
			if overlaps(toPick(c.sr, r.DurUs, 0, "")) {
				ranked[i].s -= 2
			} else if len(occupied[c.sr.m.ID]) > 0 {
				ranked[i].s -= .05
			}
		}
		sort.SliceStable(ranked, func(a, b int) bool { return ranked[a].s > ranked[b].s })
		if len(ranked) == 0 || ranked[0].s < 0.15 {
			sr, _ := nextUnused()
			ranked = append([]scored{{sr, 0}}, ranked...)
			why = "按顺序"
		}
		best := toPick(ranked[0].sr, r.DurUs, ranked[0].s, why)
		if overlaps(best) {
			// Select a gap at the head, between previous picks or at the tail.
			for n := 0; n < len(pool); n++ {
				sr := pool[(seq+n)%len(pool)]
				if sr.m.Kind != "video" {
					continue
				}
				spans := occupied[sr.m.ID]
				sort.Slice(spans, func(i, j int) bool { return spans[i].InUs < spans[j].InUs })
				a, b := sr.shot.InUs, sr.shot.OutUs
				for _, pk := range spans {
					if pk.OutUs <= a {
						continue
					}
					if pk.InUs >= b {
						break
					}
					if pk.InUs-a >= r.DurUs {
						b = pk.InUs
						break
					}
					a = max(a, pk.OutUs)
				}
				if b-a >= r.DurUs {
					sr.shot.InUs, sr.shot.OutUs = a, b
					best = toPick(sr, r.DurUs, 0, "续用未剪画面")
					break
				}
			}
		}
		if overlaps(best) {
			notes = append(notes, fmt.Sprintf("镜头 %s 的可用片段不足，请检查重复画面。", clip(firstNonEmpty(r.Visual, r.Text), 16)))
		}
		r.Pick = &best
		r.DurUs = best.OutUs - best.InUs
		reserve(r.Pick)
		// 备选：先按分数，不够再按顺序补；同一个镜头只出现一次
		r.Alts = nil
		seen := map[string]bool{fmt.Sprintf("%s@%d", ranked[0].sr.m.ID, ranked[0].sr.shot.InUs): true}
		addAlt := func(sr shotRef, sc float64) {
			pk := toPick(sr, r.DurUs, sc, "备选")
			if pk.MediaID == best.MediaID && pk.InUs == best.InUs {
				return
			}
			k := fmt.Sprintf("%s@%d", sr.m.ID, sr.shot.InUs)
			if len(r.Alts) < 3 && !seen[k] {
				seen[k] = true
				r.Alts = append(r.Alts, pk)
			}
		}
		for _, c := range ranked[1:] {
			addAlt(c.sr, c.s)
		}
		for n := 0; n < len(pool) && len(r.Alts) < 3; n++ {
			addAlt(pool[(seq+n)%len(pool)], 0)
		}
	}
	return notes, nil
}

const matchSystem = "你是视频剪辑师。下面是分镜段落（每段的台词和画面要求）和素材镜头库（编号 + 画面描述）。为每个段落挑最合适的镜头：1 个首选、2 个备选，" +
	"尽量不重复使用同一镜头，画面要服务台词。" + `只输出 JSON 数组，例如 [{"row":1,"best":"S3","alts":["S7","S12"]}]`

func (e *Engine) aiMatch(ctx context.Context, rows []*SBRow, pool []shotRef, direction string, cost *float64) (map[*SBRow][]string, error) {
	var sb strings.Builder
	sb.WriteString("【分镜段落】\n")
	for i, r := range rows {
		fmt.Fprintf(&sb, "%d. 台词：%s；画面：%s；时长 %.1f 秒\n", i+1, r.Text, r.Visual, float64(r.DurUs)/1e6)
	}
	sb.WriteString("【镜头库】\n")
	for i, sr := range pool {
		if i >= 300 {
			break
		}
		d := sr.shot.Desc
		if d == "" {
			d = "（无描述，文件 " + sr.m.Name + "）"
		}
		fmt.Fprintf(&sb, "%s. %s [%s] %.1f 秒\n", sr.key, d, strings.Join(sr.shot.Tags, "、"), float64(sr.shot.OutUs-sr.shot.InUs)/1e6)
	}
	text, err := e.AI.cloudChat(ctx, "", matchSystem, direction+sb.String(), cost)
	if err != nil {
		return nil, err
	}
	var items []struct {
		Row  int      `json:"row"`
		Best string   `json:"best"`
		Alts []string `json:"alts"`
	}
	if err := json.Unmarshal([]byte(jsonSlice(text, '[', ']')), &items); err != nil {
		return nil, fmt.Errorf("匹配结果格式不对：%s", clip(text, 80))
	}
	valid := map[string]bool{}
	for _, sr := range pool[:min(300, len(pool))] {
		valid[sr.key] = true
	}
	out := map[*SBRow][]string{}
	for _, it := range items {
		if it.Row >= 1 && it.Row <= len(rows) && valid[strings.TrimSpace(it.Best)] {
			out[rows[it.Row-1]] = append([]string{strings.TrimSpace(it.Best)}, it.Alts...)
		}
	}
	if len(out) != len(rows) {
		return nil, fmt.Errorf("有效镜头匹配仅 %d/%d 段，未替换原方案", len(out), len(rows))
	}
	return out, nil
}

// ---------- 生成粗剪 ----------

type GenerateOptions struct {
	Cursors int `json:"cursors,omitempty"`
}

// GenerateRoughCut：（需要时）先合成空镜旁白配音，再把分镜表变成剪辑计划并立即执行（多光标）。
func (e *Engine) GenerateRoughCut(ctx context.Context, pid string, o GenerateOptions) (*EditPlan, *Storyboard, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, nil, err
	}
	sbMu.Lock()
	sb := e.loadSB(p)
	if sb.Status == "generating" {
		sbMu.Unlock()
		return nil, nil, errors.New("正在生成中")
	}
	if len(sb.Rows) == 0 {
		sbMu.Unlock()
		return nil, nil, errors.New("分镜表是空的，先拆分剧本")
	}
	if e.cloudLocked() && (sb.Voice || sb.SoundMode == "cloud") {
		sbMu.Unlock()
		return nil, nil, errMCPOnly
	}
	sb.Status, sb.Notes = "generating", nil
	_ = e.saveSB(sb)
	sbMu.Unlock()

	fail := func(err error) (*EditPlan, *Storyboard, error) {
		sbMu.Lock()
		sb.Status = "draft"
		sb.Notes = append(sb.Notes, "生成失败："+err.Error())
		_ = e.saveSB(sb)
		sbMu.Unlock()
		return nil, sb, err
	}

	// 1. 空镜旁白配音（台词没变就复用上次的配音）
	if sb.Voice && e.AI.loggedIn() && e.AI.Catalog(false).BillingLocked {
		sb.Voice = false
		sb.Notes = append(sb.Notes, "站长还没有开放收费功能，未生成配音")
	}
	if sb.Voice {
		svc := e.AI.cloudService("tts")
		switch {
		case !e.AI.loggedIn():
			sb.Notes = append(sb.Notes, "未登录，跳过 AI 配音")
		case svc == nil:
			sb.Notes = append(sb.Notes, "云端未开通配音，跳过 AI 配音")
		default:
			for i, r := range sb.Rows {
				if r.Kind != "broll" || strings.TrimSpace(r.Text) == "" {
					continue
				}
				if r.VoiceID != "" && r.VoiceOf == r.Text && p.FindMedia(r.VoiceID) != nil {
					continue
				}
				if err := ctx.Err(); err != nil {
					return fail(err)
				}
				e.Hub.Publish(Event{Type: "storyboard.progress", ProjectID: p.ID, Data: map[string]any{"stage": fmt.Sprintf("配音 %d/%d", i+1, len(sb.Rows))}})
				m, cost, err := e.synthVoice(ctx, p.ID, svc.ID, sb.VoiceName, r.Text)
				sb.Cost += cost
				if err != nil {
					return fail(err)
				}
				r.VoiceID, r.VoiceOf, r.VoiceUs = m.ID, r.Text, m.DurationUs
			}
			p, _ = e.GetProject(pid)
		}
	}

	// 2. 时长：有配音的空镜以配音为准；口播以台词区间为准
	for _, r := range sb.Rows {
		if r.Kind == "broll" && r.VoiceID != "" && p.FindMedia(r.VoiceID) != nil && sb.Voice {
			r.DurUs = r.VoiceUs + 300_000
		}
		if r.Pick != nil {
			if m := p.FindMedia(r.Pick.MediaID); m != nil {
				if r.Kind == "talk" {
					r.DurUs = r.Pick.OutUs - r.Pick.InUs
				}
				fitPick(m, r.Pick, r.DurUs)
				r.DurUs = r.Pick.OutUs - r.Pick.InUs
			} else {
				r.Pick = nil
			}
		}
	}

	// 3. 配乐：混剪 / Vlog 自动挑一首没人声的音频，混剪按节拍对齐镜头
	var music *Media
	var musicAn *MediaAnalysis
	if sb.SoundMode == "local" || sb.SoundMode == "cloud" || sb.SoundMode == "lx" {
		sb.Notes = append(sb.Notes, "已选择分段声音设计，跳过整片配乐")
	} else if sb.Music != "" {
		music = p.FindMedia(sb.Music)
	} else if sb.Template == "mix" || sb.Template == "vlog" || sb.Template == "sell" {
		for _, m := range p.Media {
			if m.Kind == "audio" && m.Source != "ai" {
				an := e.analysisOf(p.ID, m.ID)
				if an == nil || len(an.Speech) == 0 {
					music = m
					break
				}
			}
		}
	}
	if music != nil {
		musicAn = e.analysisOf(p.ID, music.ID)
	}
	if music != nil && sb.Template == "mix" && musicAn != nil && len(musicAn.Beats) > 2 {
		snapToBeats(sb.Rows, musicAn.Beats, p)
		sb.Notes = append(sb.Notes, fmt.Sprintf("镜头已按配乐节拍对齐（%.0f BPM）", musicAn.BPM))
	}

	// 4. 计划
	base := int64(0)
	if mt := p.MainTrack(); mt != nil {
		base = trackEnd(mt)
	}
	var steps []*PlanStep
	prevMain := -1
	at := base
	hasVoice := false
	var cues []CaptionCue
	voiceTrackStep := -1
	for i, r := range sb.Rows {
		if r.Pick == nil {
			sb.Notes = append(sb.Notes, fmt.Sprintf("第 %d 段没有选镜头，已跳过", i+1))
			continue
		}
		ref := fmt.Sprintf("sbv%03d", i)
		st := &PlanStep{Label: fmt.Sprintf("镜头 %d · %s", i+1, clip(firstNonEmpty(r.Visual, r.Text), 12)), Group: "镜头", Ref: ref,
			Op: mustOp("add_clip", map[string]any{"mediaId": r.Pick.MediaID, "inUs": r.Pick.InUs, "durationUs": r.DurUs})}
		if prevMain >= 0 {
			st.DependsOn = []int{prevMain} // 主轨磁吸：按顺序放，保证段落次序
		}
		steps = append(steps, st)
		prevMain = len(steps) - 1
		voiced := sb.Voice && r.Kind == "broll" && r.VoiceID != "" && p.FindMedia(r.VoiceID) != nil
		muteSpeech := false
		if r.Kind == "broll" {
			if an := e.analysisOf(p.ID, r.Pick.MediaID); an != nil {
				for _, seg := range an.Speech {
					if seg.EndUs > r.Pick.InUs && seg.StartUs < r.Pick.OutUs {
						muteSpeech = true
						break
					}
				}
			}
		}
		if r.Kind == "broll" && (voiced || music != nil || muteSpeech) {
			steps = append(steps, &PlanStep{Label: fmt.Sprintf("镜头 %d 静音原声", i+1), Group: "音频", Op: mustOp("set_clip", map[string]any{"clipId": "$" + ref, "patch": map[string]any{"volume": 0}})})
		}
		if voiced {
			if voiceTrackStep < 0 {
				steps = append(steps, &PlanStep{Label: "新建配音轨", Group: "配音", Ref: "sbvo", Op: mustOp("add_track", map[string]any{"kind": TrackAudio, "name": "AI 配音"})})
				voiceTrackStep = len(steps) - 1
			}
			steps = append(steps, &PlanStep{Label: fmt.Sprintf("配音 %d", i+1), Group: "配音",
				Op: mustOp("add_clip", map[string]any{"mediaId": r.VoiceID, "trackId": "$sbvo.track", "startUs": at + 100_000, "asAudio": true})})
			hasVoice = true
		}
		if sb.Captions && strings.TrimSpace(r.Text) != "" {
			cues = append(cues, captionChunks(r.Text, at, r.DurUs)...)
		}
		at += r.DurUs
	}
	if prevMain < 0 {
		return fail(errors.New("没有一段选了镜头"))
	}
	total := at - base
	if music != nil {
		args := map[string]any{"mediaId": music.ID, "trackId": "$sbbgm.track", "startUs": base, "asAudio": true}
		if music.DurationUs > total {
			args["durationUs"] = total
		}
		var after []int
		if voiceTrackStep >= 0 {
			after = []int{voiceTrackStep} // 轨道顺序固定：先配音轨，再配乐轨（多光标并行时也不乱）
		}
		steps = append(steps, &PlanStep{Label: "新建配乐轨", Group: "配乐", Ref: "sbbgm", DependsOn: after, Op: mustOp("add_track", map[string]any{"kind": TrackAudio, "name": "配乐"})})
		steps = append(steps, &PlanStep{Label: "配乐 · " + music.Name, Group: "配乐", Ref: "sbmus", Op: mustOp("add_clip", args)})
		vol := 0.8
		if hasVoice || hasTalk(sb.Rows) {
			vol = 0.25
		}
		steps = append(steps, &PlanStep{Label: "配乐音量与淡出", Group: "配乐", Op: mustOp("set_clip", map[string]any{"clipId": "$sbmus", "patch": map[string]any{"volume": vol, "fadeOutUs": min(2*Second, total/4)}})})
	}
	if len(cues) > 0 {
		steps = append(steps, &PlanStep{Label: fmt.Sprintf("字幕 %d 条", len(cues)), Group: "字幕", Op: mustOp("set_captions", map[string]any{"cues": cues})})
	}
	title := fmt.Sprintf("粗剪：%d 段 · %.0f 秒", len(sb.Rows), float64(total)/1e6)
	summary := Templates[sb.Template]
	if sb.EditSkillID != "" {
		title = fmt.Sprintf("剧本剪辑 · %d 个镜头 · %.1f 秒", len(sb.Rows), float64(total)/1e6)
	}
	plan, err := e.SubmitPlan(p.ID, "花花 粗剪", title, summary, steps)
	if err != nil {
		return fail(err)
	}
	if plan.Status == "pending" {
		if err := e.ApprovePlan(plan.ID, o.Cursors, 0); err != nil {
			return fail(err)
		}
	}
	sbMu.Lock()
	sb.Status, sb.PlanID = "done", plan.ID
	_ = e.saveSB(sb)
	sbMu.Unlock()
	plan, _ = e.GetPlan(plan.ID)
	return plan, sb, nil
}

func hasTalk(rows []*SBRow) bool {
	for _, r := range rows {
		if r.Kind == "talk" && r.Pick != nil {
			return true
		}
	}
	return false
}

// captionChunks 把一段台词按标点拆成不超过 16 字的字幕，按字数分配时间。
func captionChunks(text string, start, dur int64) []CaptionCue {
	var parts []string
	for _, seg := range regexp.MustCompile(`[，,。！？!?；;、…\s]+`).Split(text, -1) {
		r := []rune(strings.TrimSpace(seg))
		for len(r) > 16 {
			cut := 16
			if len(r) < 24 {
				cut = len(r) / 2
			}
			parts = append(parts, string(r[:cut]))
			r = r[cut:]
		}
		if len(r) > 0 {
			parts = append(parts, string(r))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	total := 0
	for _, p := range parts {
		total += len([]rune(p))
	}
	var cues []CaptionCue
	at := start
	for i, p := range parts {
		d := dur * int64(len([]rune(p))) / int64(total)
		if i == len(parts)-1 {
			d = start + dur - at
		}
		cues = append(cues, CaptionCue{StartUs: at, DurationUs: d, Text: p})
		at += d
	}
	return cues
}

// snapToBeats 把每段的结束点吸到最近的节拍（差 0.4 秒以内），镜头切换落在鼓点上。
func snapToBeats(rows []*SBRow, beats []int64, p *Project) {
	at := int64(0)
	for _, r := range rows {
		if r.Pick == nil {
			continue
		}
		end := at + r.DurUs
		best, bd := end, int64(400_000)
		for _, b := range beats {
			if d := absI(b - end); d < bd && b-at >= 800_000 {
				best, bd = b, d
			}
		}
		if best != end && (r.Kind != "talk") {
			if m := p.FindMedia(r.Pick.MediaID); m != nil {
				fitPick(m, r.Pick, best-at)
				r.DurUs = r.Pick.OutUs - r.Pick.InUs
			}
		}
		at += r.DurUs
	}
}

func absI(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// synthVoice 合成一段旁白并导入草稿。
func (e *Engine) synthVoice(ctx context.Context, pid, svcID, voice, text string) (*Media, float64, error) {
	body := map[string]any{"model": svcID, "input": text, "response_format": "mp3"}
	if voice != "" {
		body["voice"] = voice
	}
	res, err := e.AI.cloudCall(ctx, http.MethodPost, gwPrefix+"/v1/audio/speech", "application/json", mustJSON(body))
	if err != nil {
		return nil, 0, err
	}
	dir := filepath.Join(e.ProjectDir(pid), "ai")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, res.Charged, err
	}
	path := filepath.Join(dir, fmt.Sprintf("旁白-%s-%s%s", fileSafe(text, 10), time.Now().Format("150405.000"), audioExt(res.Type, res.Body)))
	if err := os.WriteFile(path, res.Body, 0o644); err != nil {
		return nil, res.Charged, err
	}
	_, added, _, err := e.ImportPaths(ctx, pid, Actor{Kind: "agent", Name: "花花 粗剪"}, []string{path})
	if err != nil {
		return nil, res.Charged, err
	}
	return added[0], res.Charged, nil
}
