package cut

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/speech"
)

// 素材分析：AI 粗剪匹配剧本的依据。每个素材依次做
//
//	shots  镜头分割（本机 ffmpeg，免费）
//	beats  节拍（音频素材，本机，免费）
//	speech 语音识别（本机，免费；没装时用云端 ASR，按分钟扣积分）
//	vision 画面描述（云端视觉模型，按张扣积分）
//
// 本机步骤在导入后自动跑；云端步骤要用户在「AI 粗剪」里确认费用后才跑。每步完成就落盘，
// 暂停 = 取消正在跑的步骤，继续时跳过已完成的步骤（画面描述按镜头续跑）。

type Shot struct {
	InUs  int64    `json:"inUs"`
	OutUs int64    `json:"outUs"`
	Desc  string   `json:"desc,omitempty"`
	Tags  []string `json:"tags,omitempty"`
}

type SpeechSeg struct {
	StartUs int64  `json:"startUs"`
	EndUs   int64  `json:"endUs"`
	Text    string `json:"text"`
	// Words 是逐词时间，本机识别才有
	Words []speech.Word `json:"words,omitempty"`
}

type MediaAnalysis struct {
	MediaID   string            `json:"mediaId"`
	Status    string            `json:"status"` // waiting | running | paused | done | failed
	Stage     string            `json:"stage,omitempty"`
	Progress  float64           `json:"progress"`
	Shots     []Shot            `json:"shots,omitempty"`
	Speech    []SpeechSeg       `json:"speech,omitempty"`
	SpeechBy  string            `json:"speechBy,omitempty"` // 谁识别的：standard、english（本机）或 cloud
	Beats     []int64           `json:"beats,omitempty"`
	BPM       float64           `json:"bpm,omitempty"`
	Done      []string          `json:"done,omitempty"`    // 已完成的步骤
	Skipped   map[string]string `json:"skipped,omitempty"` // 步骤 → 跳过原因
	Cost      float64           `json:"cost"`
	Error     string            `json:"error,omitempty"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

func (a *MediaAnalysis) has(step string) bool {
	for _, s := range a.Done {
		if s == step {
			return true
		}
	}
	return false
}

func (a *MediaAnalysis) mark(step string) {
	if !a.has(step) {
		a.Done = append(a.Done, step)
	}
	delete(a.Skipped, step)
}

func (a *MediaAnalysis) skip(step, why string) {
	if a.Skipped == nil {
		a.Skipped = map[string]string{}
	}
	a.Skipped[step] = why
}

// AnalysisState 是一个草稿的分析总览（界面轮询 / 事件推送用）。
type AnalysisState struct {
	ProjectID string           `json:"projectId"`
	Running   bool             `json:"running"`
	Paused    bool             `json:"paused"`
	Cloud     bool             `json:"cloud"` // 本轮包含云端步骤
	Media     []*MediaAnalysis `json:"media"`
	Cost      float64          `json:"cost"`
}

type analyzer struct {
	mu   sync.Mutex
	proj map[string]*projAnalysis
}

type projAnalysis struct {
	items   map[string]*MediaAnalysis
	queue   []string // 待分析的素材
	cloud   bool
	running bool
	paused  bool
	cancel  context.CancelFunc
	loaded  bool
}

func (e *Engine) an() *analyzer {
	e.anOnce.Do(func() { e.analysis = &analyzer{proj: map[string]*projAnalysis{}} })
	return e.analysis
}

func (e *Engine) analysisPath(pid string) string {
	return filepath.Join(e.ProjectDir(pid), "analysis.json")
}

// pa 取草稿的分析状态（调用方持有 an.mu）。
func (e *Engine) paLocked(pid string) *projAnalysis {
	a := e.an()
	pa := a.proj[pid]
	if pa == nil {
		pa = &projAnalysis{items: map[string]*MediaAnalysis{}}
		a.proj[pid] = pa
	}
	if !pa.loaded {
		pa.loaded = true
		if b, err := os.ReadFile(e.analysisPath(pid)); err == nil {
			var m map[string]*MediaAnalysis
			if json.Unmarshal(b, &m) == nil {
				for k, v := range m {
					if v.Status == "running" || v.Status == "waiting" {
						v.Status = "paused"
					}
					pa.items[k] = v
				}
			}
		}
	}
	return pa
}

func (e *Engine) saveAnalysisLocked(pid string, pa *projAnalysis) {
	b, err := json.MarshalIndent(pa.items, "", " ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(e.ProjectDir(pid), 0o755)
	tmp := e.analysisPath(pid) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, e.analysisPath(pid))
	}
}

// Analysis 返回草稿全部素材的分析状态（没分析过的素材也列出来，状态为空）。
func (e *Engine) Analysis(pid string) (*AnalysisState, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	a := e.an()
	a.mu.Lock()
	defer a.mu.Unlock()
	pa := e.paLocked(p.ID)
	st := &AnalysisState{ProjectID: p.ID, Running: pa.running, Paused: pa.paused, Cloud: pa.cloud}
	for _, m := range p.Media {
		it := pa.items[m.ID]
		if it == nil {
			it = &MediaAnalysis{MediaID: m.ID}
		}
		cp := *it
		cp.Speech = slices.Clone(it.Speech) // 逐词时间很长，界面用不到
		for i := range cp.Speech {
			cp.Speech[i].Words = nil
		}
		st.Media = append(st.Media, &cp)
		st.Cost += it.Cost
	}
	return st, nil
}

// analysisOf 取一个素材已有的分析结果（只读副本）。
func (e *Engine) analysisOf(pid, mid string) *MediaAnalysis {
	a := e.an()
	a.mu.Lock()
	defer a.mu.Unlock()
	if it := e.paLocked(pid).items[mid]; it != nil {
		b, _ := json.Marshal(it)
		var cp MediaAnalysis
		_ = json.Unmarshal(b, &cp)
		return &cp
	}
	return nil
}

func (e *Engine) publishAnalysis(pid string) {
	if st, err := e.Analysis(pid); err == nil {
		e.Hub.Publish(Event{Type: "analysis", ProjectID: pid, Data: st})
	}
}

// AnalysisEstimate 是开始云端分析前给用户看的预估费用。
type AnalysisEstimate struct {
	LoggedIn      bool       `json:"loggedIn"`
	Shots         int        `json:"shots"`         // 需要画面描述的镜头数（已描述的不算）
	SpeechMinutes float64    `json:"speechMinutes"` // 需要识别的人声分钟数
	Vision        *AIService `json:"vision,omitempty"`
	ASR           *AIService `json:"asr,omitempty"`
	Cost          float64    `json:"cost"`
	LocalSpeech   bool       `json:"localSpeech,omitempty"` // 人声在本机识别，不计费
	Notes         []string   `json:"notes,omitempty"`
}

// cloudService 找能力下可用的云端服务（优先默认）。
func (h *AIHub) cloudService(capID string) *AIService {
	cat := h.Catalog(false)
	for _, c := range cat.Capabilities {
		if c.ID != capID {
			continue
		}
		var pick *AIService
		for i := range c.Services {
			s := c.Services[i]
			if s.Cloud && s.Available && (pick == nil || s.Default) {
				cp := s
				pick = &cp
			}
		}
		return pick
	}
	return nil
}

func (e *Engine) EstimateAnalysis(pid string, mids []string) (*AnalysisEstimate, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	est := &AnalysisEstimate{LoggedIn: e.AI.loggedIn(), Vision: e.AI.cloudService("vision"), ASR: e.AI.cloudService("asr"), LocalSpeech: e.Speech.Ready()}
	for _, m := range pickMedia(p, mids) {
		an := e.analysisOf(p.ID, m.ID)
		if !est.LocalSpeech && wantsSpeech(p, m) && (an == nil || !an.has("speech")) {
			est.SpeechMinutes += math.Ceil(float64(m.DurationUs)/float64(60*Second)*10) / 10
		}
		switch {
		case m.Kind == "image":
			if an == nil || !an.has("vision") {
				est.Shots++
			}
		case m.Kind == "video":
			if an != nil && an.has("shots") {
				for _, s := range an.Shots {
					if s.Desc == "" {
						est.Shots++
					}
				}
			} else {
				est.Shots += int(math.Max(1, math.Ceil(float64(m.DurationUs)/float64(4*Second)))) // 还没切镜头：按 4 秒一个估
			}
		}
	}
	if !est.LoggedIn {
		est.Notes = []string{"未登录：现在只做本机分析，不扣积分。登录后可理解画面"}
		return est, nil
	}
	if est.Vision != nil {
		est.Cost += float64(est.Shots) * est.Vision.Price
	} else if est.Shots > 0 {
		est.Notes = append(est.Notes, "云端没有开通画面理解：只按文件名和顺序匹配镜头")
	}
	if est.ASR != nil {
		est.Cost += math.Ceil(est.SpeechMinutes) * est.ASR.Price
	} else if est.SpeechMinutes > 0 {
		est.Notes = append(est.Notes, speechReason(e.Speech.Status())+"，云端也没有开通语音识别：口播素材不能按台词对齐")
	}
	est.Cost = math.Round(est.Cost*100) / 100
	return est, nil
}

func pickMedia(p *Project, mids []string) []*Media {
	if len(mids) == 0 {
		return p.Media
	}
	var out []*Media
	for _, id := range mids {
		if m := p.FindMedia(id); m != nil {
			out = append(out, m)
		}
	}
	return out
}

// wantsSpeech：带声音的视频要识别人声；独立音频只在口播 / 带货 / 解说类草稿里识别（多半是旁白），否则当作配乐。
func wantsSpeech(p *Project, m *Media) bool {
	switch m.Kind {
	case "video":
		return m.HasAudio
	case "audio":
		return p.Template == "talk" || p.Template == "sell" || p.Template == "drama"
	}
	return false
}

func (h *AIHub) verifyCloudEdit() error {
	if h.e.cloudLocked() {
		return errMCPOnly
	}
	if !h.loggedIn() {
		return ErrNeedLogin
	}
	if h.Catalog(false).BillingLocked {
		return errors.New("站长还没有开放收费功能，未提交新的云端剪辑请求")
	}
	return nil
}

// StartAnalysis 把素材排进分析队列。cloud=false 只跑本机步骤。
func (e *Engine) StartAnalysis(pid string, mids []string, cloud bool) (*AnalysisState, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	if cloud {
		if err := e.AI.verifyCloudEdit(); err != nil {
			return nil, err
		}
	}
	a := e.an()
	a.mu.Lock()
	pa := e.paLocked(p.ID)
	if pa.cloud != cloud && (pa.running || len(pa.queue) > 0) {
		a.mu.Unlock()
		return nil, errors.New("请先完成或停止当前分析，再切换本机与云端模式")
	}
	pa.paused = false
	pa.cloud = cloud
	for _, m := range pickMedia(p, mids) {
		it := pa.items[m.ID]
		if it == nil {
			it = &MediaAnalysis{MediaID: m.ID}
			pa.items[m.ID] = it
		}
		if it.Status == "running" {
			continue
		}
		it.Status, it.Error, it.Stage = "waiting", "", ""
		if !containsStr(pa.queue, m.ID) {
			pa.queue = append(pa.queue, m.ID)
		}
	}
	start := !pa.running && len(pa.queue) > 0
	if start {
		pa.running = true
	}
	e.saveAnalysisLocked(p.ID, pa)
	a.mu.Unlock()
	if start {
		go e.runAnalysis(p.ID)
	}
	e.publishAnalysis(p.ID)
	return e.Analysis(p.ID)
}

func containsStr(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// PauseAnalysis 取消正在跑的步骤，队列保留；ResumeAnalysis 接着跑。
func (e *Engine) PauseAnalysis(pid string) (*AnalysisState, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	a := e.an()
	a.mu.Lock()
	pa := e.paLocked(p.ID)
	pa.paused = true
	if pa.cancel != nil {
		pa.cancel()
	}
	for _, id := range pa.queue {
		if it := pa.items[id]; it != nil && it.Status == "waiting" {
			it.Status = "paused"
		}
	}
	e.saveAnalysisLocked(p.ID, pa)
	a.mu.Unlock()
	e.publishAnalysis(p.ID)
	return e.Analysis(p.ID)
}

func (e *Engine) ResumeAnalysis(pid string) (*AnalysisState, error) {
	p, err := e.GetProject(pid)
	if err != nil {
		return nil, err
	}
	a := e.an()
	a.mu.Lock()
	pa := e.paLocked(p.ID)
	var ids []string
	for id, it := range pa.items {
		if it.Status == "paused" || it.Status == "waiting" {
			ids = append(ids, id)
		}
	}
	cloud := pa.cloud
	a.mu.Unlock()
	sort.Strings(ids)
	if len(ids) == 0 {
		a.mu.Lock()
		pa.paused = false
		a.mu.Unlock()
		e.publishAnalysis(p.ID)
		return e.Analysis(p.ID)
	}
	return e.StartAnalysis(p.ID, ids, cloud && e.AI.loggedIn())
}

// WaitAnalysis 等分析队列跑完（MCP / 测试用）。
func (e *Engine) WaitAnalysis(ctx context.Context, pid string) (*AnalysisState, error) {
	for {
		st, err := e.Analysis(pid)
		if err != nil {
			return nil, err
		}
		if !st.Running {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return st, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var errMediaGone = errors.New("素材已删除")

func (e *Engine) runAnalysis(pid string) {
	a := e.an()
	for {
		a.mu.Lock()
		pa := e.paLocked(pid)
		if pa.paused || len(pa.queue) == 0 {
			pa.running, pa.cancel = false, nil
			if len(pa.queue) == 0 {
				pa.cloud = false
			}
			a.mu.Unlock()
			e.publishAnalysis(pid)
			return
		}
		mid := pa.queue[0]
		ctx, cancel := context.WithCancel(context.Background())
		pa.cancel = cancel
		cloud := pa.cloud
		it := pa.items[mid]
		it.Status, it.Progress = "running", 0
		a.mu.Unlock()
		e.publishAnalysis(pid)

		err := e.analyzeMedia(ctx, pid, mid, cloud)
		cancel()

		a.mu.Lock()
		pa = e.paLocked(pid)
		it = pa.items[mid]
		switch {
		case errors.Is(err, errMediaGone):
			it.Status, it.Stage = "paused", "" // 撤销删除以后接着分析
			pa.queue = removeStr(pa.queue, mid)
		case errors.Is(err, context.Canceled) || pa.paused:
			it.Status, it.Stage = "paused", ""
			if !pa.paused && containsStr(pa.queue, mid) {
				it.Status = "waiting" // 停下的这一刻又撤销回来了
			}
		case err != nil:
			it.Status, it.Error, it.Stage = "failed", err.Error(), ""
			pa.queue = removeStr(pa.queue, mid)
		default:
			it.Status, it.Progress, it.Stage = "done", 1, ""
			pa.queue = removeStr(pa.queue, mid)
		}
		it.UpdatedAt = time.Now()
		e.saveAnalysisLocked(pid, pa)
		a.mu.Unlock()
		e.publishAnalysis(pid)
	}
}

func removeStr(s []string, v string) []string {
	out := s[:0:0]
	for _, x := range s {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// update 在锁内改分析结果并落盘、推送。
func (e *Engine) updateAnalysis(pid, mid string, fn func(*MediaAnalysis)) {
	a := e.an()
	unlock := holdLock(&a.mu)
	defer unlock()
	pa := e.paLocked(pid)
	it := pa.items[mid]
	if it == nil {
		it = &MediaAnalysis{MediaID: mid}
		pa.items[mid] = it
	}
	fn(it)
	it.UpdatedAt = time.Now()
	e.saveAnalysisLocked(pid, pa)
	unlock()
	e.publishAnalysis(pid)
}

// showAnalysis 只更新界面上的进度，不写盘：识别时一秒会来好几次。
func (e *Engine) showAnalysis(pid, mid, stage string, progress float64) {
	a := e.an()
	a.mu.Lock()
	it := e.paLocked(pid).items[mid]
	due := it != nil && it.Status == "running" && (it.Stage != stage || progress-it.Progress >= 0.01)
	if due {
		it.Stage, it.Progress = stage, progress
	}
	a.mu.Unlock()
	if due {
		e.publishAnalysis(pid)
	}
}

func (e *Engine) analyzeMedia(ctx context.Context, pid, mid string, cloud bool) error {
	p, err := e.GetProject(pid)
	if err != nil {
		return err
	}
	m := p.FindMedia(mid)
	if m == nil {
		return errMediaGone
	}
	if _, err := os.Stat(m.Path); err != nil {
		return errors.New("素材文件丢失")
	}
	cur := e.analysisOf(pid, mid)
	stage := func(s string, prog float64) {
		e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.Stage, a.Progress = s, prog })
	}

	// 1. 镜头
	if (m.Kind == "video" || m.Kind == "image") && (cur == nil || !cur.has("shots")) {
		stage("镜头分割", 0.05)
		var shots []Shot
		if m.Kind == "image" {
			shots = []Shot{{InUs: 0, OutUs: defaultImageDur.Load()}}
		} else {
			cuts, err := e.detectCuts(ctx, m)
			if err != nil {
				return err
			}
			shots = shotsFromCuts(cuts, m.DurationUs)
		}
		e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.Shots = shots; a.mark("shots") })
	}
	// 2. 节拍
	if m.Kind == "audio" && (cur == nil || !cur.has("beats")) {
		stage("节拍检测", 0.1)
		beats, bpm, err := e.detectBeats(ctx, m)
		if err != nil {
			return err
		}
		e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.Beats, a.BPM = beats, bpm; a.mark("beats") })
	}
	// 3. 语音：本机装好了就在本机识别，免费，不需要登录
	if wantsSpeech(p, m) && (cur == nil || !cur.has("speech")) && e.Speech.Ready() {
		stage("识别人声（本机）", 0.2)
		_, err := e.localSpeech(ctx, pid, m, func(text string, v float64) { e.showAnalysis(pid, mid, text, 0.2+0.6*v) })
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if !cloud || e.AI.cloudService("asr") == nil {
				e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.skip("speech", err.Error()) })
			}
		}
		cur = e.analysisOf(pid, mid)
	}
	if !cloud {
		return ctx.Err()
	}
	if err := e.AI.verifyCloudEdit(); err != nil {
		return err
	}
	// 本机不能识别时用云端
	if wantsSpeech(p, m) && (cur == nil || !cur.has("speech")) {
		if svc := e.AI.cloudService("asr"); svc == nil {
			e.updateAnalysis(pid, mid, func(a *MediaAnalysis) {
				a.skip("speech", speechReason(e.Speech.Status())+"，云端也没有开通语音识别")
			})
		} else {
			stage("识别人声", 0.3)
			segs, cost, err := e.transcribeMedia(ctx, pid, m, svc.ID)
			e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.Cost += cost })
			if err != nil {
				return err
			}
			e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.Speech, a.SpeechBy = segs, speechCloud; a.mark("speech") })
		}
	}
	// 4. 画面
	if (m.Kind == "video" || m.Kind == "image") && (cur == nil || !cur.has("vision")) {
		if svc := e.AI.cloudService("vision"); svc == nil {
			e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.skip("vision", "云端未开通画面理解") })
		} else if err := e.describeShots(ctx, pid, m, svc.ID, stage); err != nil {
			return err
		} else {
			e.updateAnalysis(pid, mid, func(a *MediaAnalysis) { a.mark("vision") })
		}
	}
	return ctx.Err()
}

var reSceneScore = regexp.MustCompile(`pts_time:([\d.]+)`)

// detectCuts 用 ffmpeg 的 scene 分数找镜头切换点（素材时间，微秒）。在 RGB 上算差异：亮度相近、颜色不同的切换也能找到。
func (e *Engine) detectCuts(ctx context.Context, m *Media) ([]int64, error) {
	ctx, cancel := context.WithTimeout(ctx, scanTime(20*time.Minute, m.DurationUs))
	defer cancel()
	log, err := ffmpegStderr(ctx, e, "-hide_banner", "-nostats", "-i", m.Path, "-an", "-vf", "scale=160:-2,format=rgb24,select='gt(scene,0.3)',showinfo", "-f", "null", "-")
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	var cuts []int64
	for _, mt := range reSceneScore.FindAllStringSubmatch(log, -1) {
		cuts = append(cuts, secUs(mt[1]))
	}
	return cuts, nil
}

const (
	minShotUs = 600_000    // 短于 0.6 秒的镜头并入前一个
	maxShotUs = 8 * Second // 长镜头切成不超过 8 秒的小段，方便描述和挑选
)

func shotsFromCuts(cuts []int64, dur int64) []Shot {
	sort.Slice(cuts, func(i, j int) bool { return cuts[i] < cuts[j] })
	bounds := []int64{0}
	for _, c := range cuts {
		if c-bounds[len(bounds)-1] >= minShotUs && dur-c >= minShotUs {
			bounds = append(bounds, c)
		}
	}
	bounds = append(bounds, dur)
	var shots []Shot
	for i := 0; i+1 < len(bounds); i++ {
		a, b := bounds[i], bounds[i+1]
		n := int((b - a + maxShotUs - 1) / maxShotUs)
		if n < 1 {
			n = 1
		}
		for k := 0; k < n; k++ {
			shots = append(shots, Shot{InUs: a + (b-a)*int64(k)/int64(n), OutUs: a + (b-a)*int64(k+1)/int64(n)})
		}
	}
	return shots
}

// detectBeats：能量起音包络 → 自相关估速度 → 找与起音对齐最好的节拍网格。
func (e *Engine) detectBeats(ctx context.Context, m *Media) ([]int64, float64, error) {
	const rate = 11025
	ctx, cancel := context.WithTimeout(ctx, scanTime(10*time.Minute, m.DurationUs))
	defer cancel()
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-i", m.Path, "-vn", "-ac", "1", "-ar", fmt.Sprint(rate), "-f", "s16le", "-")
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0, err
	}
	if err := cmd.Start(); err != nil {
		return nil, 0, err
	}
	energy, rerr := beatEnergy(bufio.NewReaderSize(out, 1<<16))
	if rerr != nil {
		_ = cmd.Process.Kill()
	}
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if rerr != nil {
		return nil, 0, rerr
	}
	if werr != nil && len(energy) == 0 {
		return nil, 0, fmt.Errorf("读取音频失败：%v", werr)
	}
	beats, bpm := beatGrid(energy, rate)
	return beats, bpm, nil
}

const beatHop = 256

// beatEnergy 边读边算每一小段的能量，不把整段声音放进内存。
func beatEnergy(r io.Reader) ([]float64, error) {
	buf := make([]byte, beatHop*2)
	var energy []float64
	for {
		if _, err := io.ReadFull(r, buf); err == io.EOF || err == io.ErrUnexpectedEOF {
			return energy, nil
		} else if err != nil {
			return nil, err
		}
		s := 0.0
		for i := 0; i < len(buf); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(buf[i:]))) / 32768
			s += v * v
		}
		energy = append(energy, math.Log1p(1000*s/beatHop))
	}
}

func beatGrid(energy []float64, rate int) ([]int64, float64) {
	frameUs := float64(beatHop) / float64(rate) * 1e6
	n := len(energy)
	if n < 16 {
		return nil, 0
	}
	onset := make([]float64, n)
	for i := 1; i < n; i++ {
		onset[i] = math.Max(0, energy[i]-energy[i-1])
	}
	// 自相关找节拍周期（60–180 BPM），抛物线插值得到小数帧周期，避免长音乐里网格漂移
	minLag := int(60.0 / 180 * 1e6 / frameUs)
	maxLag := int(60.0 / 60 * 1e6 / frameUs)
	ac := make([]float64, maxLag+2)
	bestLag, bestV := 0, 0.0
	for lag := max(1, minLag-1); lag <= maxLag+1 && lag < n/2; lag++ {
		v := 0.0
		for i := lag; i < n; i++ {
			v += onset[i] * onset[i-lag]
		}
		ac[lag] = v / float64(n-lag)
	}
	for lag := minLag; lag <= maxLag && lag < n/2; lag++ {
		if ac[lag] > bestV*1.02 { // 偏向更短的周期（倍频时取快的）
			bestLag, bestV = lag, ac[lag]
		}
	}
	if bestLag == 0 || bestV == 0 {
		return nil, 0
	}
	// 倍频纠正：周期落在两拍上时（整数帧对不齐半拍），一半周期处的相关也很强，取快的那个
	for bestLag/2 >= minLag {
		h := bestLag / 2
		if ac[h+1] > ac[h] {
			h++
		}
		if ac[h] < 0.5*ac[bestLag] {
			break
		}
		bestLag = h
	}
	period := float64(bestLag)
	if a, b, c := ac[bestLag-1], ac[bestLag], ac[bestLag+1]; a+c-2*b < 0 {
		period += 0.5 * (a - c) / (a - 2*b + c)
	}
	// 相位：网格点上的起音能量之和最大
	grid := func(ph float64, fn func(i int)) {
		for x := ph; int(math.Round(x)) < n; x += period {
			fn(int(math.Round(x)))
		}
	}
	bestPh, bestS := 0.0, -1.0
	for ph := 0.0; ph < period; ph += 0.5 {
		s := 0.0
		grid(ph, func(i int) { s += onset[i] })
		if s > bestS {
			bestPh, bestS = ph, s
		}
	}
	var beats []int64
	grid(bestPh, func(i int) {
		// 吸到附近 ±2 帧里最强的起音
		k := i
		for j := max(0, i-2); j <= min(n-1, i+2); j++ {
			if onset[j] > onset[k] {
				k = j
			}
		}
		beats = append(beats, int64(float64(k)*frameUs))
	})
	return beats, math.Round(60e6/(period*frameUs)*10) / 10
}

// transcribeMedia：整段素材提取 16k 单声道，上传识别。
func (e *Engine) transcribeMedia(ctx context.Context, pid string, m *Media, svcID string) ([]SpeechSeg, float64, error) {
	dir := filepath.Join(e.cacheDir(pid), "analysis")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, 0, err
	}
	wav := filepath.Join(dir, m.ID+".wav")
	defer os.Remove(wav)
	if _, err := ffmpegStderr(ctx, e, "-hide_banner", "-y", "-i", m.Path, "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav); err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, err
	}
	var cost float64
	tr, err := e.AI.cloudTranscribe(ctx, svcID, wav, float64(m.DurationUs)/1e6, "", &cost)
	if err != nil {
		return nil, cost, err
	}
	var segs []SpeechSeg
	for _, s := range tr.Segments {
		if t := strings.TrimSpace(s.Text); t != "" && s.End > s.Start {
			segs = append(segs, SpeechSeg{StartUs: int64(s.Start * 1e6), EndUs: int64(s.End * 1e6), Text: t})
		}
	}
	if len(segs) == 0 && strings.TrimSpace(tr.Text) != "" {
		segs = []SpeechSeg{{StartUs: 0, EndUs: m.DurationUs, Text: strings.TrimSpace(tr.Text)}}
	}
	return segs, cost, nil
}

const visionBatch = 6

const visionSystem = "你是视频剪辑助理。按顺序看每张截图，用中文为每张写一句不超过 25 字的画面描述（景别、主体、动作、场景），再给 3 到 6 个关键词。" +
	`只输出 JSON 数组，不要解释，例如 [{"i":1,"desc":"街边面馆门口，招牌特写","tags":["面馆","招牌","特写","街景"]}]`

// describeShots 每次发最多 6 张镜头截图给视觉模型；已有描述的镜头跳过（暂停后续跑）。
func (e *Engine) describeShots(ctx context.Context, pid string, m *Media, svcID string, stage func(string, float64)) error {
	an := e.analysisOf(pid, m.ID)
	if an == nil || len(an.Shots) == 0 {
		return errors.New("素材没有可分析的镜头")
	}
	var todo []int
	for i, s := range an.Shots {
		if s.Desc == "" {
			todo = append(todo, i)
		}
	}
	for b := 0; b < len(todo); b += visionBatch {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := todo[b:min(b+visionBatch, len(todo))]
		if err := e.AI.verifyCloudEdit(); err != nil {
			return err
		}
		stage(fmt.Sprintf("理解画面 %d/%d", b+len(batch), len(todo)), 0.4+0.6*float64(b)/float64(len(todo)))
		parts := []any{map[string]any{"type": "text", "text": fmt.Sprintf("素材「%s」的 %d 张镜头截图，按顺序编号 1..%d。", m.Name, len(batch), len(batch))}}
		for _, i := range batch {
			s := an.Shots[i]
			jpg, err := e.Thumbnail(ctx, pid, m.ID, (s.InUs+s.OutUs)/2, 360)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(jpg)
			if err != nil {
				return err
			}
			if data, err = cutjob.JPEG(data); err != nil { // 有些模型只收 JPEG
				return err
			}
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data), "detail": "low"}})
		}
		var cost float64
		text, err := e.AI.cloudChatParts(ctx, svcID, visionSystem, parts, &cost)
		e.updateAnalysis(pid, m.ID, func(a *MediaAnalysis) { a.Cost += cost })
		if err != nil {
			return err
		}
		var items []struct {
			I    int      `json:"i"`
			Desc string   `json:"desc"`
			Tags []string `json:"tags"`
		}
		if err := json.Unmarshal([]byte(jsonSlice(text, '[', ']')), &items); err != nil || len(items) == 0 {
			return fmt.Errorf("画面描述格式不对：%s", clip(text, 80))
		}
		seen := map[int]bool{}
		for _, it := range items {
			if it.I < 1 || it.I > len(batch) || seen[it.I] || strings.TrimSpace(it.Desc) == "" {
				return errors.New("画面描述缺失、重复或镜头编号无效")
			}
			seen[it.I] = true
		}
		e.updateAnalysis(pid, m.ID, func(a *MediaAnalysis) {
			for _, it := range items {
				idx := batch[it.I-1]
				if idx < len(a.Shots) {
					a.Shots[idx].Desc, a.Shots[idx].Tags = strings.TrimSpace(it.Desc), it.Tags
				}
			}
		})
		if len(items) != len(batch) {
			return fmt.Errorf("云端仅返回 %d/%d 个镜头描述，已保留有效结果", len(items), len(batch))
		}
	}
	return nil
}

// jsonSlice 从模型回复里截出第一个 open…最后一个 close（去掉 ```json 包裹和前后解释）。
func jsonSlice(s string, open, close byte) string {
	i, j := strings.IndexByte(s, open), strings.LastIndexByte(s, close)
	if i < 0 || j < i {
		return s
	}
	return s[i : j+1]
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// cloudChatParts 调对话接口，user 内容是多段（文字 + 图片）。
func (h *AIHub) cloudChatParts(ctx context.Context, model, system string, parts []any, charged *float64) (string, error) {
	msgs := []any{map[string]any{"role": "system", "content": system}, map[string]any{"role": "user", "content": parts}}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := h.cloudJSON(ctx, http.MethodPost, gwPrefix+"/v1/chat/completions", map[string]any{"model": model, "messages": msgs}, &out, charged); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", errors.New("没有生成内容")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// runVisionTask：AI 面板里的「画面理解」卡片 = 对选中片段（或全部素材）做完整分析。
func runVisionTask(r *cloudRun) (any, []string, error) {
	p, err := r.project()
	if err != nil {
		return nil, nil, err
	}
	var mids []string
	for _, c := range targetClips(p, r.in.ClipIDs) {
		if c.MediaID != "" && !containsStr(mids, c.MediaID) {
			mids = append(mids, c.MediaID)
		}
	}
	if len(r.in.ClipIDs) == 0 {
		mids = nil
	}
	r.stage("分析素材", 0.1)
	before, err := r.h.e.StartAnalysis(p.ID, mids, true)
	if err != nil {
		return nil, nil, err
	}
	st, err := r.h.e.WaitAnalysis(r.ctx, p.ID)
	if st != nil {
		r.charged += math.Max(0, st.Cost-before.Cost)
	}
	if err != nil {
		_, _ = r.h.e.PauseAnalysis(p.ID)
		return nil, nil, err
	}
	shots := 0
	if st.Paused {
		return nil, nil, errors.New("素材分析已暂停")
	}
	for _, m := range st.Media {
		if len(mids) > 0 && !containsStr(mids, m.MediaID) {
			continue
		}
		if m.Status == "failed" {
			return nil, nil, fmt.Errorf("素材分析失败：%s", m.Error)
		}
		if why := m.Skipped["vision"]; why != "" {
			return nil, nil, errors.New(why)
		}
		for _, s := range m.Shots {
			if s.Desc != "" {
				shots++
			}
		}
	}
	if shots == 0 {
		return nil, nil, errors.New("没有完成画面描述，请检查素材和云端配置")
	}
	return map[string]any{"described": shots}, nil, nil
}
