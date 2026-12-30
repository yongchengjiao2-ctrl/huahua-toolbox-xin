package cut

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- 导出队列 ----------

type ExportOptions struct {
	Name       string `json:"name"`                // 文件名（不含扩展名），默认草稿名
	Dir        string `json:"dir"`                 // 输出目录，默认「视频/花花剪辑」
	Resolution string `json:"resolution"`          // source | 480 | 720 | 1080 | 1440 | 2160（短边）
	FPS        int    `json:"fps"`                 // 0 = 跟随草稿
	Quality    string `json:"quality"`             // low | standard | high | max
	Format     string `json:"format"`              // mp4 | mov | mp3 | wav | jianying（剪映草稿）
	Codec      string `json:"codec"`               // h264 | hevc
	HW         bool   `json:"hw"`                  // 优先硬件编码
	CopyMedia  bool   `json:"copyMedia,omitempty"` // 剪映草稿：把素材复制进草稿目录
	DraftRoot  string `json:"draftRoot,omitempty"` // 剪映草稿、复制素材时：草稿要拷去的那台电脑的剪映草稿目录
	StartUs    int64  `json:"startUs,omitempty"`   // 选定区域的入点；和 endUs 都不填 = 整条
	EndUs      int64  `json:"endUs,omitempty"`     // 选定区域的出点（这一刻之前为止），不填 = 到片尾
	Ratio      string `json:"ratio,omitempty"`     // 画面比例 16:9 | 9:16 | 1:1 | 4:3 | 3:4 | 21:9，不填 = 跟随工程。只影响这次导出
	Fit        string `json:"fit,omitempty"`       // 比例和工程不同时：crop 裁切填满（默认）| contain 完整显示
	Fill       string `json:"fill,omitempty"`      // 完整显示时的空白处：black（默认）| blur 模糊背景
}

type ExportJob struct {
	ID          string        `json:"id"`
	ProjectID   string        `json:"projectId"`
	ProjectName string        `json:"projectName"`
	Cover       string        `json:"cover,omitempty"`
	Options     ExportOptions `json:"options"`
	Output      string        `json:"output"`
	Width       int           `json:"width"`
	Height      int           `json:"height"`
	FPS         int           `json:"fps"`
	Ratio       string        `json:"ratio,omitempty"` // 实际的画面比例，声音没有
	DurationUs  int64         `json:"durationUs"`
	Status      string        `json:"status"` // queued | running | done | failed | canceled
	Stage       string        `json:"stage,omitempty"`
	Progress    float64       `json:"progress"`
	Speed       float64       `json:"speed,omitempty"` // 渲染速度（倍实时）
	ETASec      float64       `json:"etaSec,omitempty"`
	Encoder     string        `json:"encoder,omitempty"`
	SizeBytes   int64         `json:"sizeBytes,omitempty"`
	Error       string        `json:"error,omitempty"`
	Warnings    []string      `json:"warnings,omitempty"`
	By          string        `json:"by,omitempty"` // ui | MCP 客户端名
	CreatedAt   time.Time     `json:"createdAt"`
	StartedAt   *time.Time    `json:"startedAt,omitempty"`
	FinishedAt  *time.Time    `json:"finishedAt,omitempty"`

	// 声音设计借用这套流程渲染无声画面：不进导出列表、不发事件、不混声音
	silent bool
	quiet  func(float64)
}

func (j *ExportJob) finished() bool {
	return j.Status == "done" || j.Status == "failed" || j.Status == "canceled"
}

type Exporter struct {
	e       *Engine
	mu      sync.Mutex
	jobs    []*ExportJob // 新的在前
	wake    chan struct{}
	cancels map[string]context.CancelFunc
	sprites map[string]*spriteWait
	lastPub map[string]time.Time
}

func newExporter(e *Engine) *Exporter {
	x := &Exporter{e: e, wake: make(chan struct{}, 1), cancels: map[string]context.CancelFunc{}, sprites: map[string]*spriteWait{}, lastPub: map[string]time.Time{}}
	x.load()
	go x.loop()
	return x
}

func (x *Exporter) listPath() string { return filepath.Join(x.e.DataDir, "exports.json") }
func (x *Exporter) jobDir(id string) string {
	return filepath.Join(x.e.DataDir, "exports", id)
}

func (x *Exporter) load() {
	b, err := os.ReadFile(x.listPath())
	if err != nil {
		return
	}
	var jobs []*ExportJob
	if json.Unmarshal(b, &jobs) != nil {
		return
	}
	for _, j := range jobs {
		if !j.finished() { // 上次退出时没跑完
			j.Status, j.Error, j.Stage = "failed", "软件关闭，导出中断", ""
		}
	}
	x.jobs = jobs
}

func (x *Exporter) saveLocked() {
	if len(x.jobs) > 200 {
		for _, j := range x.jobs[200:] {
			_ = os.RemoveAll(x.jobDir(j.ID))
		}
		x.jobs = x.jobs[:200]
	}
	b, _ := json.MarshalIndent(x.jobs, "", "  ")
	tmp := x.listPath() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, x.listPath())
	}
}

func (x *Exporter) publish(j *ExportJob, force bool) {
	if j.quiet != nil {
		j.quiet(j.Progress)
		return
	}
	x.mu.Lock()
	if !force && time.Since(x.lastPub[j.ID]) < 250*time.Millisecond {
		x.mu.Unlock()
		return
	}
	x.lastPub[j.ID] = time.Now()
	cp := *j
	x.mu.Unlock()
	x.e.Hub.Publish(Event{Type: "export", ProjectID: j.ProjectID, Data: &cp})
}

func (x *Exporter) List() []*ExportJob {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := make([]*ExportJob, len(x.jobs))
	for i, j := range x.jobs {
		cp := *j
		out[i] = &cp
	}
	return out
}

func (x *Exporter) Get(id string) (*ExportJob, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, j := range x.jobs {
		if j.ID == id {
			cp := *j
			return &cp, nil
		}
	}
	return nil, errors.New("导出任务不存在")
}

func (x *Exporter) find(id string) *ExportJob {
	for _, j := range x.jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func DefaultExportDir() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		if up := os.Getenv("USERPROFILE"); up != "" {
			home = up
		}
	}
	return filepath.Join(home, "Videos", "花花剪辑")
}

func (e *Engine) exportDir() string {
	if d := strings.TrimSpace(e.GetSettings().ExportDir); d != "" {
		return d
	}
	return DefaultExportDir()
}

var badName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

func safeName(s string) string {
	s = strings.TrimSpace(badName.ReplaceAllString(s, "_"))
	s = strings.Trim(s, ". ")
	if s == "" {
		s = "花花剪辑"
	}
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	return s
}

func uniquePath(dir, name, ext string, taken func(string) bool) string {
	p := filepath.Join(dir, name+ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(p); err != nil && !taken(p) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", name, i, ext))
	}
}

// outputDims：按短边换算输出尺寸，保持草稿画幅。
func outputDims(p *Project, res string) (int, int) {
	w, h := p.Width, p.Height
	short := 0
	switch res {
	case "480", "720", "1080", "1440", "2160":
		short, _ = strconv.Atoi(res)
	}
	if short <= 0 {
		return w, h
	}
	if w <= h {
		return even(float64(short)), even(float64(short) * float64(h) / float64(w))
	}
	return even(float64(short) * float64(w) / float64(h)), even(float64(short))
}

func normalizeOptions(o *ExportOptions, p *Project) {
	switch o.Format {
	case "mp4", "mov", "mp3", "wav", "jianying":
	default:
		o.Format = "mp4"
	}
	switch o.Quality {
	case "low", "standard", "high", "max":
	default:
		o.Quality = "high"
	}
	if o.Codec != "hevc" {
		o.Codec = "h264"
	}
	switch o.Resolution {
	case "source", "480", "720", "1080", "1440", "2160":
	default:
		o.Resolution = "source"
	}
	switch o.FPS {
	case 24, 25, 30, 50, 60:
	default:
		o.FPS = p.FPS
		if o.FPS <= 0 {
			o.FPS = 30
		}
	}
	o.Name = safeName(firstNonEmpty(o.Name, p.Name))
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// Enqueue 以当前时间线的快照创建导出任务（之后继续剪辑不影响这次导出）。
func (x *Exporter) Enqueue(projectID, by string, o ExportOptions) (*ExportJob, error) {
	if !x.e.FFmpeg.Available {
		return nil, errors.New("未找到 FFmpeg，无法导出")
	}
	x.e.mu.Lock()
	err := x.e.planBusyLocked(x.e.resolveID(projectID)) // 执行到一半的时间线不能拿去导出
	p := x.e.projects[x.e.resolveID(projectID)]
	if err == nil && p == nil {
		err = errors.New("草稿不存在")
	}
	if err == nil {
		p = cloneProject(p)
	}
	x.e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return x.enqueueSnapshot(p, by, o)
}

func (x *Exporter) enqueueSnapshot(p *Project, by string, o ExportOptions) (*ExportJob, error) {
	if p.DurationUs() <= 0 {
		return nil, errors.New("时间线是空的")
	}
	normalizeOptions(&o, p)
	if err := normalizeFrame(&o, p); err != nil {
		return nil, err
	}
	if o.Format != "jianying" || !o.CopyMedia {
		o.DraftRoot = ""
	}
	root, err := cleanDraftRoot(o.DraftRoot)
	if err != nil {
		return nil, err
	}
	o.DraftRoot = root
	if o.StartUs, o.EndUs, err = exportRegion(p, o.StartUs, o.EndUs, o.FPS); err != nil {
		return nil, err
	}
	length := p.DurationUs()
	if o.EndUs > 0 {
		length = o.EndUs - o.StartUs
	}
	dir := strings.TrimSpace(o.Dir)
	if dir == "" {
		dir = x.e.exportDir()
		if o.Format == "jianying" {
			dir = x.e.JianyingRoot()
		}
	}
	if !filepath.IsAbs(dir) {
		return nil, errors.New("输出目录需要是绝对路径")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建输出目录：%w", err)
	}
	o.Dir = dir
	j := &ExportJob{ID: newID("x"), ProjectID: p.ID, ProjectName: p.Name, Cover: p.Cover, Options: o,
		FPS: o.FPS, DurationUs: length, Status: "queued", By: by, CreatedAt: time.Now()}
	if o.Format == "mp3" || o.Format == "wav" {
		j.Width, j.Height = 0, 0
	} else {
		size := o
		if o.Format == "jianying" { // 草稿没有分辨率这一项，按工程的大小
			size.Resolution = "source"
		}
		j.Width, j.Height = exportDims(p, size)
		j.Ratio = firstNonEmpty(o.Ratio, p.Ratio)
	}
	if err := os.MkdirAll(x.jobDir(j.ID), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(x.jobDir(j.ID), "project.json"), snapshot(p), 0o644); err != nil {
		return nil, err
	}
	x.mu.Lock()
	ext := "." + o.Format
	if o.Format == "jianying" {
		ext = "" // 剪映草稿是一个文件夹
	}
	j.Output = uniquePath(dir, o.Name, ext, x.takenLocked)
	x.jobs = append([]*ExportJob{j}, x.jobs...)
	x.saveLocked()
	cp := *j // 解锁后导出线程随时会改它
	x.mu.Unlock()
	x.publish(j, true)
	select {
	case x.wake <- struct{}{}:
	default:
	}
	return &cp, nil
}

func (x *Exporter) takenLocked(p string) bool {
	for _, j := range x.jobs {
		if !j.finished() && strings.EqualFold(j.Output, p) {
			return true
		}
	}
	return false
}

func (x *Exporter) Cancel(id string) error {
	x.mu.Lock()
	j := x.find(id)
	if j == nil {
		x.mu.Unlock()
		return errors.New("导出任务不存在")
	}
	if j.finished() {
		x.mu.Unlock()
		return nil
	}
	if c := x.cancels[id]; c != nil {
		c()
	}
	if j.Status == "queued" {
		now := time.Now()
		j.Status, j.FinishedAt, j.Stage = "canceled", &now, ""
		x.saveLocked()
	}
	x.mu.Unlock()
	x.publish(j, true)
	return nil
}

func (x *Exporter) Retry(id string) (*ExportJob, error) {
	j, err := x.Get(id)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(x.jobDir(id), "project.json"))
	if err != nil {
		return nil, errors.New("找不到这次导出的时间线快照")
	}
	o := j.Options
	if o.Format == "jianying" { // 以前的草稿不管这里填多少都用工程的帧率，照当时实际的来
		o.FPS = j.FPS
	}
	o.Name = strings.TrimSuffix(filepath.Base(j.Output), filepath.Ext(j.Output))
	o.Name = regexp.MustCompile(` \(\d+\)$`).ReplaceAllString(o.Name, "")
	return x.enqueueSnapshot(restore(b), j.By, o)
}

func (x *Exporter) Remove(id string) error {
	_ = x.Cancel(id)
	x.mu.Lock()
	defer x.mu.Unlock()
	for i, j := range x.jobs {
		if j.ID == id {
			if !j.finished() && j.Status != "queued" {
				return errors.New("正在导出，先取消")
			}
			x.jobs = append(x.jobs[:i], x.jobs[i+1:]...)
			_ = os.RemoveAll(x.jobDir(id))
			x.saveLocked()
			x.e.Hub.Publish(Event{Type: "export.removed", Data: map[string]string{"id": id}})
			return nil
		}
	}
	return errors.New("导出任务不存在")
}

// ClearFinished 清空已结束的记录（不删除导出的文件）。
func (x *Exporter) ClearFinished() {
	x.mu.Lock()
	kept := x.jobs[:0]
	for _, j := range x.jobs {
		if j.finished() {
			_ = os.RemoveAll(x.jobDir(j.ID))
			continue
		}
		kept = append(kept, j)
	}
	x.jobs = kept
	x.saveLocked()
	x.mu.Unlock()
	x.e.Hub.Publish(Event{Type: "export.removed", Data: map[string]string{"id": "*"}})
}

// loop：单工位依次导出（FFmpeg 本身已多线程）。
func (x *Exporter) loop() {
	for {
		var next *ExportJob
		x.mu.Lock()
		for i := len(x.jobs) - 1; i >= 0; i-- { // 最早排队的先做
			if x.jobs[i].Status == "queued" {
				next = x.jobs[i]
				break
			}
		}
		x.mu.Unlock()
		if next == nil {
			<-x.wake
			continue
		}
		x.run(next)
	}
}

func (x *Exporter) update(j *ExportJob, force bool, fn func(*ExportJob)) {
	unlock := holdLock(&x.mu)
	defer unlock()
	fn(j)
	unlock()
	x.publish(j, force)
}

func (x *Exporter) run(j *ExportJob) {
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	x.mu.Lock()
	x.cancels[j.ID] = cancel
	j.Status, j.StartedAt, j.Stage, j.Progress = "running", &now, "准备素材", 0
	x.mu.Unlock()
	x.publish(j, true)

	err := x.render(ctx, j)

	fin := time.Now()
	x.mu.Lock()
	delete(x.cancels, j.ID)
	delete(x.sprites, j.ID)
	j.FinishedAt, j.Stage, j.Speed, j.ETASec = &fin, "", 0, 0
	switch {
	case ctx.Err() != nil:
		j.Status = "canceled"
	case err != nil:
		j.Status, j.Error = "failed", err.Error()
	default:
		j.Status, j.Progress = "done", 1
		if st, e2 := os.Stat(j.Output); e2 == nil && !st.IsDir() {
			j.SizeBytes = st.Size()
		}
	}
	x.saveLocked()
	x.mu.Unlock()
	cancel()
	_ = os.RemoveAll(filepath.Join(x.jobDir(j.ID), "work"))
	x.publish(j, true)
}

// ---------- 渲染管线 ----------

func (x *Exporter) render(ctx context.Context, j *ExportJob) error {
	e := x.e
	b, err := os.ReadFile(filepath.Join(x.jobDir(j.ID), "project.json"))
	if err != nil {
		return errors.New("时间线快照丢失")
	}
	p := restore(b)
	o := j.Options
	if o.Format == "jianying" {
		return x.renderJianying(ctx, j, p)
	}
	audioOnly := o.Format == "mp3" || o.Format == "wav"
	caps := e.renderCaps(ctx, o.HW && !audioOnly, o.Codec)
	work := filepath.Join(x.jobDir(j.ID), "work")
	_ = os.RemoveAll(work)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	fromUs, toUs := o.StartUs, o.EndUs
	if toUs <= 0 {
		fromUs, toUs = 0, p.DurationUs()
	}
	total := toUs - fromUs
	totalSec := float64(total) / 1e6
	spec := &RenderSpec{Project: p, W: j.Width, H: j.Height, FPS: o.FPS, WorkDir: work, FromUs: fromUs, ToUs: toUs}

	if f := newReframe(p, o, j.Width, j.Height); f != nil && !audioOnly {
		spec.Frame, spec.W, spec.H = f, f.SW, f.SH
		if f.crop && bakedText(p) {
			x.update(j, true, func(j *ExportJob) { j.Warnings = append(j.Warnings, bakedTextNote) })
		}
	}
	if hasCompound(p.Tracks) {
		err := e.flatten(ctx, spec, func(stage string, _ float64) {
			x.update(j, false, func(j *ExportJob) { j.Stage = stage })
		}, func(s string) {
			x.update(j, true, func(j *ExportJob) {
				if !slices.Contains(j.Warnings, s) {
					j.Warnings = append(j.Warnings, s)
				}
			})
		})
		if err != nil {
			return err
		}
		p = spec.Project
	}
	if spec.Frame != nil {
		var long int
		p, long = reframeText(p, j.Width, j.Height)
		spec.Project = p
		if long > 0 {
			x.update(j, true, func(j *ExportJob) { j.Warnings = append(j.Warnings, longTextNote(long)) })
		}
	}

	// 阶段权重：准备 4%，字幕 6%，画面 78%，声音 8%，封装 4%
	const wPrep, wText, wVideo, wAudio = 0.04, 0.06, 0.78, 0.08
	prep, err := e.prepareRender(ctx, spec, func(stage string, f float64) {
		x.update(j, false, func(j *ExportJob) { j.Stage, j.Progress = stage, wPrep*f })
	})
	if err != nil {
		return err
	}
	warn := func(s string) {
		x.update(j, true, func(j *ExportJob) { j.Warnings = append(j.Warnings, s) })
	}
	for _, w := range prep.warns {
		warn(w)
	}

	audioPath := filepath.Join(work, "audio.wav")
	renderAudio := func(base, weight float64) error {
		x.update(j, true, func(j *ExportJob) { j.Stage, j.Progress = "混合声音", base })
		script := filepath.Join(work, "audio.graph")
		if err := os.WriteFile(script, []byte(audioRange(prep.auds, float64(fromUs)/1e6, float64(toUs)/1e6)), 0o644); err != nil {
			return err
		}
		args := []string{"-hide_banner", "-loglevel", "error", "-y", "-progress", "pipe:1", "-nostats"}
		args = append(args, scriptArgs(caps, script)...)
		args = append(args, "-map", "[aout]", "-c:a", "pcm_s16le", "-ar", "48000", audioPath)
		return x.ffmpegProgress(ctx, j, args, func(us int64, _ int64) {
			f := math.Min(1, float64(us)/float64(total))
			x.update(j, false, func(j *ExportJob) { j.Progress = base + weight*f })
		})
	}

	if audioOnly {
		if err := renderAudio(wPrep, 0.9-wPrep); err != nil {
			return err
		}
		x.update(j, true, func(j *ExportJob) { j.Stage, j.Progress = "编码", 0.92 })
		tmp := partPath(j.Output)
		args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", audioPath}
		if o.Format == "mp3" {
			if !caps.Encoders["libmp3lame"] {
				return errors.New("当前 FFmpeg 不支持 MP3 编码")
			}
			args = append(args, "-c:a", "libmp3lame", "-q:a", map[string]string{"low": "6", "standard": "4", "high": "2", "max": "0"}[o.Quality], "-f", "mp3", tmp)
		} else {
			args = append(args, "-c:a", "pcm_s16le", "-f", "wav", tmp)
		}
		if out, err := ffOut(ctx, e, args...); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("编码失败：%s", lastLine(out))
		}
		return finalize(tmp, j)
	}

	// 音轨独立于字幕和画面。先算好音频图，交给另一个进程混音并编码。
	// 短片、低核数和超大混音工程继续串行处理，避免额外进程占用资源。
	var mix *earlyMix
	if !j.silent && total >= 10*Second && runtime.GOMAXPROCS(0) >= 6 && len(prep.auds) <= 96 {
		graph := audioRange(prep.auds, float64(fromUs)/1e6, float64(toUs)/1e6)
		mix = e.startEarlyMix(ctx, caps, work, graph, totalSec)
		defer mix.stop()
	}

	// 文字与贴纸：请界面按预览同一套代码画成 PNG
	keys, groups := textGroupsIn(p, fromUs, toUs)
	if len(keys) > 0 {
		x.update(j, true, func(j *ExportJob) { j.Stage, j.Progress = "生成文字画面", wPrep })
		sp, w := x.requestSprites(ctx, j, p, keys, groups, work, func(f float64) {
			x.update(j, false, func(j *ExportJob) { j.Progress = wPrep + wText*f })
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if w != "" {
			warn(w)
		}
		spec.TextSprites = sp
	}

	layers := buildLayers(p, prep.vis, spec.TextSprites)
	allFrames := max(1, int64(math.Ceil(float64(p.DurationUs())/1e6*float64(o.FPS)-1e-6)))
	fromFrame, toFrame := frameOf(fromUs, o.FPS), allFrames
	if toUs < p.DurationUs() {
		toFrame = frameOf(toUs, o.FPS)
	}
	totalFrames := toFrame - fromFrame
	segs, skip := planRange(layers, fromFrame, toFrame, allFrames, o.FPS)
	segs[0].skip = skip
	e.measureCuts(ctx, layers, segs, o.FPS)

	enc := pickEncoder(caps, o)
	x.update(j, true, func(j *ExportJob) { j.Encoder = enc })
	vBase := wPrep + wText
	var segFiles []string
	started := time.Now()
	for si, sg := range segs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		aUs := int64(math.Round(float64(sg.a) * 1e6 / float64(o.FPS)))
		bUs := int64(math.Round(float64(sg.b) * 1e6 / float64(o.FPS)))
		lists := map[string]string{}
		for k, st := range spec.TextSprites {
			if pth, err := writeSpriteList(st, aUs, bUs, fmt.Sprintf("seg%03d.ffconcat", si)); err == nil && pth != "" {
				lists[k] = pth
			}
		}
		script := filepath.Join(work, fmt.Sprintf("seg%03d.graph", si))
		if err := os.WriteFile(script, []byte(segmentGraph(spec, caps, layers, sg, lists)), 0o644); err != nil {
			return err
		}
		out := filepath.Join(work, fmt.Sprintf("seg%03d.mp4", si))
		stage := "渲染画面"
		if len(segs) > 1 {
			stage = fmt.Sprintf("渲染画面 %d/%d", si+1, len(segs))
		}
		x.update(j, true, func(j *ExportJob) { j.Stage = stage })
		runSeg := func(enc string) error {
			args := []string{"-hide_banner", "-loglevel", "error", "-y", "-progress", "pipe:1", "-nostats"}
			args = append(args, scriptArgs(caps, script)...)
			args = append(args, "-map", "[vout]", "-an", "-frames:v", strconv.FormatInt(min(sg.b, toFrame)-sg.a-sg.skip, 10), "-r", strconv.Itoa(o.FPS))
			args = append(args, vencArgs(enc, o.Quality, o.FPS)...)
			args = append(args, "-video_track_timescale", "90000", out)
			return x.ffmpegProgress(ctx, j, args, func(_ int64, frame int64) {
				done := float64(sg.a + sg.skip - fromFrame + frame)
				f := math.Min(1, done/float64(totalFrames))
				el := time.Since(started).Seconds()
				x.update(j, false, func(j *ExportJob) {
					j.Progress = vBase + wVideo*f
					if el > 1 && done > 0 {
						j.Speed = (done / float64(o.FPS)) / el
						j.ETASec = el/f*(1-f) + totalSec*0.03
					}
				})
			})
		}
		err := runSeg(enc)
		if err != nil && ctx.Err() == nil && enc != softEncoder(o.Codec) {
			warn("硬件编码失败，已改用软件编码")
			enc = softEncoder(o.Codec)
			x.update(j, true, func(j *ExportJob) { j.Encoder = enc })
			err = runSeg(enc)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("渲染失败：%w", err)
		}
		segFiles = append(segFiles, out)
	}

	audioReady := false
	if mix != nil {
		x.update(j, true, func(j *ExportJob) { j.Stage, j.Progress = "核对混音", vBase+wVideo })
		mix.wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if mix.err == nil {
			audioReady = true
			audioPath = mix.path
		}
	}
	if !j.silent && !audioReady {
		if err := renderAudio(vBase+wVideo, wAudio); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("混音失败：%w", err)
		}
	}

	x.update(j, true, func(j *ExportJob) { j.Stage, j.Progress = "封装", vBase+wVideo+wAudio })
	list := filepath.Join(work, "segments.txt")
	var lb strings.Builder
	for _, f := range segFiles {
		fmt.Fprintf(&lb, "file %s\n", fq2concat(f))
	}
	if err := os.WriteFile(list, []byte(lb.String()), 0o644); err != nil {
		return err
	}
	tmp := partPath(j.Output)
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", list}
	if j.silent {
		args = append(args, "-map", "0:v:0", "-c:v", "copy", "-an")
	} else {
		args = append(args, "-i", audioPath, "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy")
		if audioReady {
			args = append(args, "-c:a", "copy")
		} else {
			args = append(args, "-c:a", "aac", "-b:a", "192k")
		}
	}
	args = append(args, "-t", ff(totalSec))
	if strings.HasPrefix(enc, "hevc") || enc == "libx265" {
		args = append(args, "-tag:v", "hvc1")
	}
	args = append(args, "-movflags", "+faststart", "-f", map[string]string{"mp4": "mp4", "mov": "mov"}[o.Format], tmp)
	if out, err := ffOut(ctx, e, args...); err != nil {
		_ = os.Remove(tmp)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("封装失败：%s", lastLine(out))
	}
	return finalize(tmp, j)
}

func partPath(out string) string {
	dir, base := filepath.Split(out)
	return filepath.Join(dir, "."+base+".part")
}

func finalize(tmp string, j *ExportJob) error {
	if _, err := os.Stat(j.Output); err == nil { // 排队期间同名文件出现了
		ext := filepath.Ext(j.Output)
		j.Output = uniquePath(filepath.Dir(j.Output), strings.TrimSuffix(filepath.Base(j.Output), ext), ext, func(string) bool { return false })
	}
	if err := os.Rename(tmp, j.Output); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("无法写入输出文件：%w", err)
	}
	return nil
}

func scriptArgs(c *ffCaps, script string) []string {
	if c.Major > 0 && c.Major < 7 {
		return []string{"-filter_complex_script", script}
	}
	return []string{"-/filter_complex", script}
}

func softEncoder(codec string) string {
	if codec == "hevc" {
		return "libx265"
	}
	return "libx264"
}

func pickEncoder(c *ffCaps, o ExportOptions) string {
	if o.HW {
		for _, enc := range c.HWEncoders {
			if strings.HasPrefix(enc, map[string]string{"h264": "h264_", "hevc": "hevc_"}[o.Codec]) {
				return enc
			}
		}
	}
	if o.Codec == "hevc" && !c.Encoders["libx265"] {
		return "libx264"
	}
	return softEncoder(o.Codec)
}

func vencArgs(enc, quality string, fps int) []string {
	qi := map[string]int{"low": 0, "standard": 1, "high": 2, "max": 3}[quality]
	pick := func(v ...string) string { return v[qi] }
	color := []string{"-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-color_range", "tv"}
	g := strconv.Itoa(fps * 4)
	var a []string
	switch enc {
	case "libx264":
		a = []string{"-c:v", "libx264", "-preset", pick("veryfast", "fast", "medium", "slow"), "-crf", pick("28", "23", "19", "16"), "-profile:v", "high", "-pix_fmt", "yuv420p", "-g", g}
	case "libx265":
		a = []string{"-c:v", "libx265", "-preset", pick("veryfast", "medium", "medium", "slow"), "-crf", pick("30", "26", "22", "19"), "-pix_fmt", "yuv420p", "-g", g, "-x265-params", "log-level=error"}
	case "h264_nvenc", "hevc_nvenc":
		a = []string{"-c:v", enc, "-preset", "p5", "-rc", "vbr", "-cq", pick("30", "25", "21", "18"), "-b:v", "0", "-pix_fmt", "yuv420p", "-g", g}
	case "h264_qsv", "hevc_qsv":
		a = []string{"-c:v", enc, "-preset", "medium", "-global_quality", pick("30", "25", "21", "18"), "-pix_fmt", "nv12", "-g", g}
	case "h264_amf", "hevc_amf":
		q := pick("30", "25", "21", "18")
		a = []string{"-c:v", enc, "-quality", "balanced", "-rc", "cqp", "-qp_i", q, "-qp_p", q, "-pix_fmt", "yuv420p", "-g", g}
	default:
		a = []string{"-c:v", "libx264", "-crf", "20", "-pix_fmt", "yuv420p"}
	}
	return append(a, color...)
}

// ffmpegProgress 运行 FFmpeg 并解析 -progress 输出（out_time_us / frame）。
func (x *Exporter) ffmpegProgress(ctx context.Context, j *ExportJob, args []string, on func(outUs int64, frame int64)) error {
	cmd := exec.CommandContext(ctx, x.e.FFmpeg.FFmpegPath, args...)
	hideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr tailBuf
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	var outUs, frame int64
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		switch k {
		case "out_time_us", "out_time_ms": // 两者单位其实都是微秒
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
				outUs = n
			}
		case "frame":
			frame, _ = strconv.ParseInt(v, 10, 64)
		case "progress":
			on(outUs, frame)
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(lastLine(msg))
	}
	return nil
}

type tailBuf struct {
	mu sync.Mutex
	b  []byte
}

func (t *tailBuf) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 8192 {
		t.b = t.b[len(t.b)-8192:]
	}
	return len(p), nil
}

func (t *tailBuf) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.b) }

// ---------- 文字画面（界面渲染 → 上传） ----------

type spriteWait struct {
	dir    string
	want   map[string]bool
	tracks map[string]*SpriteTrack
	frames int // 已上传的 PNG 数
	total  int // 界面报告的预计帧数
	last   time.Time
	done   chan struct{}
}

// SpriteRequest 通过 SSE 发给界面：按预览代码把这些文本片段画成透明 PNG 时间表。
type SpriteRequest struct {
	JobID      string             `json:"jobId"`
	Width      int                `json:"width"`
	Height     int                `json:"height"`
	FPS        int                `json:"fps"`
	StartUs    int64              `json:"startUs,omitempty"` // 选定区域导出时，这之前的画面不用画
	DurationUs int64              `json:"durationUs"`        // 画到时间线的哪一刻
	Groups     []SpriteGroupClips `json:"groups"`
}

type SpriteGroupClips struct {
	Key   string  `json:"key"`
	Clips []*Clip `json:"clips"` // 按绘制顺序（下面的轨道在前）
}

func (x *Exporter) requestSprites(ctx context.Context, j *ExportJob, p *Project, keys []string, groups map[string][]*Track, work string, progress func(float64)) (map[string]*SpriteTrack, string) {
	if x.e.Hub.Count() == 0 {
		return nil, "界面未打开，本次导出不含文字与贴纸"
	}
	dir := filepath.Join(work, "sprites")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "无法生成文字画面"
	}
	if err := writeBlank(filepath.Join(dir, "blank.png"), j.Width, j.Height); err != nil {
		return nil, "无法生成文字画面"
	}
	w := &spriteWait{dir: dir, want: map[string]bool{}, tracks: map[string]*SpriteTrack{}, last: time.Now(), done: make(chan struct{})}
	from, to := j.Options.StartUs, j.Options.EndUs
	if to <= 0 {
		from, to = 0, j.DurationUs
	}
	req := SpriteRequest{JobID: j.ID, Width: j.Width, Height: j.Height, FPS: j.FPS, StartUs: from, DurationUs: to}
	for _, k := range keys {
		w.want[k] = true
		g := SpriteGroupClips{Key: k}
		for i := len(groups[k]) - 1; i >= 0; i-- { // 自下而上
			for _, c := range groups[k][i].Clips {
				if c.StartUs < to && c.EndUs() > from {
					g.Clips = append(g.Clips, c)
				}
			}
		}
		req.Groups = append(req.Groups, g)
	}
	x.mu.Lock()
	x.sprites[j.ID] = w
	x.mu.Unlock()
	x.e.Hub.Publish(Event{Type: "export.sprites", ProjectID: p.ID, Data: req})

	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ""
		case <-w.done:
			x.mu.Lock()
			out := w.tracks
			x.mu.Unlock()
			for _, st := range out {
				st.Dir = dir
			}
			progress(1)
			return out, ""
		case <-tick.C:
			x.mu.Lock()
			idle := time.Since(w.last)
			f := 0.0
			if w.total > 0 {
				f = math.Min(0.99, float64(w.frames)/float64(w.total))
			}
			x.mu.Unlock()
			progress(f)
			if idle > 25*time.Second {
				x.mu.Lock()
				delete(x.sprites, j.ID)
				x.mu.Unlock()
				return nil, "文字画面生成超时，本次导出不含文字与贴纸"
			}
		}
	}
}

func (x *Exporter) dropSprites(id string) {
	x.mu.Lock()
	delete(x.sprites, id)
	x.mu.Unlock()
}

var spriteFileRe = regexp.MustCompile(`^[a-z0-9_]{1,40}\.png$`)
var spriteKeyRe = regexp.MustCompile(`^g[a-z0-9_]{1,40}$`)

// PutSprite 保存一张文字画面。
func (x *Exporter) PutSprite(jobID, key, file string, data []byte, totalHint int) error {
	if !spriteKeyRe.MatchString(key) || !spriteFileRe.MatchString(file) {
		return errors.New("文件名无效")
	}
	x.mu.Lock()
	w := x.sprites[jobID]
	if w == nil || !w.want[key] {
		x.mu.Unlock()
		return errors.New("没有等待中的文字画面请求")
	}
	dir := w.dir
	x.mu.Unlock()
	if err := os.MkdirAll(filepath.Join(dir, key), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, key, file), data, 0o644); err != nil {
		return err
	}
	x.mu.Lock()
	w.frames++
	if totalHint > w.total {
		w.total = totalHint
	}
	w.last = time.Now()
	x.mu.Unlock()
	return nil
}

// FinishSprites 收到一组的时间表；全部到齐后继续导出。
func (x *Exporter) FinishSprites(jobID, key string, frames []SpriteFrame) error {
	if !spriteKeyRe.MatchString(key) {
		return errors.New("分组无效")
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	w := x.sprites[jobID]
	if w == nil || !w.want[key] {
		return errors.New("没有等待中的文字画面请求")
	}
	if _, ok := w.tracks[key]; ok {
		return nil // 另一个窗口已经交过
	}
	sub := filepath.Join(w.dir, key)
	st := &SpriteTrack{}
	for _, f := range frames {
		if f.DurUs <= 0 {
			continue
		}
		if f.File != "" {
			if !spriteFileRe.MatchString(f.File) {
				return errors.New("文件名无效")
			}
			if _, err := os.Stat(filepath.Join(sub, f.File)); err != nil {
				return fmt.Errorf("缺少 %s", f.File)
			}
			f.File = key + "/" + f.File
		}
		st.Frames = append(st.Frames, f)
	}
	w.tracks[key] = st
	w.last = time.Now()
	if len(w.tracks) == len(w.want) {
		close(w.done)
	}
	return nil
}

func writeBlank(path string, w, h int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, image.NewNRGBA(image.Rect(0, 0, w, h)))
}

// ---------- 提取声音（给 Skill：识别字幕 / 文稿匹配） ----------

// ExtractAudio 把素材或整条时间线（范围内）的声音导成单声道 WAV，返回文件路径。
func (e *Engine) ExtractAudio(ctx context.Context, projectID, mediaID string, startUs, endUs int64, rate int) (string, int64, error) {
	if !e.FFmpeg.Available {
		return "", 0, errors.New("未找到 FFmpeg")
	}
	p, err := e.GetProject(projectID)
	if err != nil {
		return "", 0, err
	}
	if rate <= 0 {
		rate = 16000
	}
	dir := filepath.Join(e.DataDir, "cache", "extract")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, err
	}
	var src []string
	var total int64
	if mediaID != "" {
		m := p.FindMedia(mediaID)
		if m == nil {
			return "", 0, errors.New("素材不存在")
		}
		total = m.DurationUs
		if endUs <= 0 || endUs > total {
			endUs = total
		}
		src = []string{"-ss", ff(float64(startUs) / 1e6), "-t", ff(float64(endUs-startUs) / 1e6), "-i", m.Path}
	} else {
		total = p.DurationUs()
		if total <= 0 {
			return "", 0, errors.New("时间线是空的")
		}
		if endUs <= 0 || endUs > total {
			endUs = total
		}
		work, err := os.MkdirTemp(dir, "tl")
		if err != nil {
			return "", 0, err
		}
		defer os.RemoveAll(work)
		spec := &RenderSpec{Project: p, W: 2, H: 2, FPS: 30, WorkDir: work}
		if err := e.flatten(ctx, spec, func(string, float64) {}, func(string) {}); err != nil {
			return "", 0, err
		}
		prep, err := e.prepareRender(ctx, spec, func(string, float64) {})
		if err != nil {
			return "", 0, err
		}
		script := filepath.Join(work, "audio.graph")
		if err := os.WriteFile(script, []byte(audioGraph(prep.auds, float64(total)/1e6)), 0o644); err != nil {
			return "", 0, err
		}
		full := filepath.Join(work, "full.wav")
		args := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, scriptArgs(e.caps(ctx, false), script)...)
		args = append(args, "-map", "[aout]", "-c:a", "pcm_s16le", full)
		if out, err := ffOut(ctx, e, args...); err != nil {
			return "", 0, fmt.Errorf("混音失败：%s", lastLine(out))
		}
		src = []string{"-ss", ff(float64(startUs) / 1e6), "-t", ff(float64(endUs-startUs) / 1e6), "-i", full}
	}
	if endUs <= startUs {
		return "", 0, errors.New("范围无效")
	}
	out := filepath.Join(dir, fmt.Sprintf("%s-%s-%d-%d-%d.wav", p.ID, firstNonEmpty(mediaID, "timeline"), startUs, endUs, time.Now().UnixNano()%1e6))
	args := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, src...)
	args = append(args, "-vn", "-ac", "1", "-ar", strconv.Itoa(rate), "-c:a", "pcm_s16le", out)
	if o, err := ffOut(ctx, e, args...); err != nil {
		return "", 0, fmt.Errorf("提取失败：%s", lastLine(o))
	}
	return out, endUs - startUs, nil
}

// renderJianying：导出剪映草稿（不渲染，只转换时间线；倒放 / 定格 / 色块会生成少量素材文件）。
func (x *Exporter) renderJianying(ctx context.Context, j *ExportJob, p *Project) error {
	x.update(j, true, func(j *ExportJob) { j.Stage = "生成剪映草稿" })
	res, err := x.e.writeJianying(ctx, p, j.Options.StartUs, j.Options.EndUs, j.Output, filepath.Join(x.jobDir(j.ID), "work"), j.Options.CopyMedia, j.Options.DraftRoot, jyShape{fps: j.FPS, frame: newReframe(p, j.Options, j.Width, j.Height)}, func(stage string, f float64) {
		x.update(j, false, func(j *ExportJob) { j.Stage, j.Progress = stage, f })
	})
	if err != nil {
		return err
	}
	x.update(j, true, func(j *ExportJob) { j.Warnings = append(j.Warnings, res.Warnings...) })
	return nil
}
