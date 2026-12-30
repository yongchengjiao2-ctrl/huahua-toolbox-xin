package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// 本机 AI 服务：分析结果不直接改时间线，而是生成剪辑计划，
// 在界面里以计划卡 + 多光标执行的方式落地，可整组撤销。

func (e *Engine) RegisterLocalServices() {
	e.AI.RegisterLocal("autocut.local", runAutocut)
	e.AI.RegisterLocal("scenes.local", runScenes)
	e.AI.RegisterLocal("beat.local", runBeat)
	e.AI.RegisterLocal("denoise.local", runDenoise)
	e.AI.RegisterLocal("zoom.local", runZoom)
	e.AI.RegisterLocal("grade.local", runGrade)
	e.AI.RegisterLocal("loudness.local", runLoudness)
	e.AI.RegisterLocal(localASR, runLocalASR)
	e.registerSkillRunners()
}

type span struct{ a, b int64 } // 素材时间（微秒）

func ffmpegStderr(ctx context.Context, e *Engine, args ...string) (string, error) {
	if !e.FFmpeg.Available {
		return "", errors.New("未找到 FFmpeg")
	}
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, args...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		if len(out) > 0 {
			return "", fmt.Errorf("FFmpeg 分析失败 %w · %.280s", err, out)
		}
		return "", err
	}
	return string(out), nil
}

var (
	reSilStart = regexp.MustCompile(`silence_start:\s*(-?[\d.]+)`)
	reSilEnd   = regexp.MustCompile(`silence_end:\s*([\d.]+)`)
	reShowPTS  = regexp.MustCompile(`pts_time:\s*([\d.]+)`)
)

func secUs(s string) int64 {
	f, _ := strconv.ParseFloat(s, 64)
	return int64(f * 1e6)
}

type clipInput struct {
	ClipIDs   []string `json:"clipIds"`
	MinSilSec float64  `json:"minSilenceSec"`
	NoiseDB   float64  `json:"noiseDb"`
	Threshold float64  `json:"threshold"`
	Look      string   `json:"look"`      // 调色：内置滤镜名
	Intensity float64  `json:"intensity"` // 调色强度 0..1
	TargetDB  float64  `json:"targetDb"`  // 响度统一：目标平均音量（dB）
	NoMarkers bool     `json:"noMarkers"` // 卡点：不打节拍标记
	NoSnap    bool     `json:"noSnap"`    // 卡点：不对齐主轨切点
}

// targetClips 返回要分析的片段：指定的，或主轨全部视频片段。按时间倒序，便于从后往前改不影响前面的位置。
func targetClips(p *Project, ids []string) []*Clip {
	var out []*Clip
	if len(ids) > 0 {
		for _, id := range ids {
			if _, _, c := p.FindClip(id); c != nil && c.MediaID != "" {
				out = append(out, c)
			}
		}
	} else if m := p.MainTrack(); m != nil {
		for _, c := range m.Clips {
			if c.MediaID != "" && (c.Kind == "video" || c.Kind == "audio") {
				out = append(out, c)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartUs > out[j].StartUs })
	return out
}

func toTimeline(c *Clip, srcUs int64) int64 {
	sp := c.Speed
	if sp <= 0 {
		sp = 1
	}
	return c.StartUs + int64(float64(srcUs-c.InUs)/sp)
}

func runAutocut(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	if in.MinSilSec <= 0 {
		in.MinSilSec = 0.6
	}
	if in.NoiseDB == 0 {
		in.NoiseDB = -35
	}
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	clips := targetClips(p, in.ClipIDs)
	if len(clips) == 0 {
		return nil, errors.New("主轨没有可分析的片段")
	}
	var steps []*PlanStep
	n := 0
	prevChainEnd := -1
	for ci, c := range clips {
		m := p.FindMedia(c.MediaID)
		if m == nil || (!m.HasAudio && m.Kind != "audio") {
			continue
		}
		srcSpan := sourceSpan(c)
		ctx, cancel := context.WithTimeout(context.Background(), scanTime(10*time.Minute, srcSpan))
		log, err := ffmpegStderr(ctx, e, "-hide_banner", "-nostats", "-ss", fmt.Sprintf("%.3f", float64(c.InUs)/1e6), "-t", fmt.Sprintf("%.3f", float64(srcSpan)/1e6),
			"-i", m.Path, "-vn", "-af", fmt.Sprintf("silencedetect=noise=%.0fdB:d=%.2f", in.NoiseDB, in.MinSilSec), "-f", "null", "-")
		cancel()
		if err != nil {
			return nil, err
		}
		starts := reSilStart.FindAllStringSubmatch(log, -1)
		ends := reSilEnd.FindAllStringSubmatch(log, -1)
		var sils []span
		for i := range starts {
			a := c.InUs + secUs(starts[i][1])
			b := c.InUs + srcSpan
			if i < len(ends) {
				b = c.InUs + secUs(ends[i][1])
			}
			// 两端各留 0.12 秒呼吸
			a += 120_000
			b -= 120_000
			if b-a > 200_000 {
				sils = append(sils, span{a, b})
			}
		}
		// 倒序处理每段静音：在静音起点切、在终点切、删中间
		for i := len(sils) - 1; i >= 0; i-- {
			s := sils[i]
			ta, tb := toTimeline(c, s.a), toTimeline(c, s.b)
			if ta <= c.StartUs || tb >= c.EndUs() {
				continue
			}
			ra, rb := fmt.Sprintf("s%d", n), fmt.Sprintf("m%d", n)
			var deps []int
			if prevChainEnd >= 0 {
				deps = []int{prevChainEnd}
			}
			steps = append(steps,
				&PlanStep{Label: "切开 " + fmtTC(ta), Group: "镜头", Ref: ra, Op: mustOp("split_clip", map[string]any{"clipId": c.ID, "atUs": ta}), DependsOn: deps},
				&PlanStep{Label: "切开 " + fmtTC(tb), Group: "镜头", Ref: rb, Op: mustOp("split_clip", map[string]any{"clipId": "$" + ra + "#1", "atUs": tb})},
				&PlanStep{Label: fmt.Sprintf("删除停顿 %.1fs", float64(s.b-s.a)/1e6), Group: "镜头", Op: mustOp("delete_clips", map[string]any{"clipIds": []string{"$" + rb}})},
			)
			prevChainEnd = len(steps) - 1
			n++
		}
		progress(float64(ci+1) / float64(len(clips)))
	}
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "没有发现明显停顿"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "花花剪口播", fmt.Sprintf("去掉 %d 处停顿", n), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "removed": n})
}

func runScenes(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, err := decode[clipInput](t.Input)
	if err != nil && len(t.Input) > 0 {
		return nil, err
	}
	if in.Threshold <= 0 {
		in.Threshold = 0.25
	}
	if in.Threshold > 1 {
		return nil, errors.New("镜头变化阈值不能大于 1")
	}
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	return scenePlan(context.Background(), e, p, in, progress, false)
}

func scenePlan(ctx context.Context, e *Engine, p *Project, in clipInput, progress func(float64), manual bool) (json.RawMessage, error) {
	clips := editableVideos(p, in.ClipIDs)
	if len(clips) == 0 {
		return nil, errors.New("没有可分割的视频，请选中视频并解锁对应轨道")
	}
	steps, err := e.sceneSteps(ctx, p, clips, in, progress, manual)
	if err != nil {
		return nil, err
	}
	if manual && len(steps) == 0 {
		return json.Marshal(map[string]string{"message": "未发现新镜头切点，未改动时间线"})
	}
	return finishSceneCuts(e, p, clips, steps, "花花镜头分割", manual)
}

// Share real local detection, including source offsets and speed mapping, with
// a dialog plan without applying or publishing an intermediate plan.
func (e *Engine) sceneSteps(ctx context.Context, p *Project, clips []*Clip, in clipInput, progress func(float64), manual bool) ([]*PlanStep, error) {
	var steps []*PlanStep
	for ci, c := range clips {
		m := p.FindMedia(c.MediaID)
		scanCtx, cancel := context.WithTimeout(ctx, scanTime(10*time.Minute, sourceSpan(c)))
		args := []string{"-hide_banner", "-nostats", "-ss", fmt.Sprintf("%.6f", float64(c.InUs)/1e6), "-t", fmt.Sprintf("%.6f", float64(sourceSpan(c))/1e6), "-i", m.Path, "-an"}
		var offsets []int64
		var err error
		if manual {
			offsets, err = dialogueCuts(scanCtx, e, args)
		} else {
			var log string
			log, err = ffmpegStderr(scanCtx, e, append(args, "-vf", fmt.Sprintf("scale=320:-2,format=rgb24,select='gt(scene,%.4f)',showinfo", in.Threshold), "-f", "null", "-")...)
			for _, mt := range reShowPTS.FindAllStringSubmatch(log, -1) {
				offsets = append(offsets, secUs(mt[1]))
			}
		}
		cancel()
		if err != nil {
			if manual {
				return nil, err
			}
			return nil, fmt.Errorf("分析 %s 失败: %w", m.Name, err)
		}
		var cuts []int64
		for _, offset := range offsets {
			at := scenePosition(c, offset)
			if at-c.StartUs >= 200_000 && c.EndUs()-at >= 200_000 {
				cuts = append(cuts, at)
			}
		}
		sort.Slice(cuts, func(i, j int) bool { return cuts[i] > cuts[j] })
		prev := -1
		last := c.EndUs()
		for _, at := range cuts {
			if last-at < 200_000 {
				continue
			}
			st := &PlanStep{Label: "镜头切点 " + fmtTC(at), Group: "镜头", Op: mustOp("split_clip", map[string]any{"clipId": c.ID, "atUs": at})}
			if prev >= 0 {
				st.DependsOn = []int{prev}
			}
			steps = append(steps, st)
			prev = len(steps) - 1
			last = at
		}
		progress(float64(ci+1) / float64(len(clips)))
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return steps, nil
}

func mustOp(typ string, args any) Op {
	b, _ := json.Marshal(args)
	return Op{Type: typ, Args: b}
}

func fmtTC(us int64) string {
	s := us / Second
	f := (us % Second) * 30 / Second
	return fmt.Sprintf("%02d:%02d:%02d", s/60, s%60, f)
}

// ---- 音乐卡点：在配乐的节拍上打标记，并把主轨切点收到最近的节拍上 ----

// musicClip 找配乐：指定的音频片段；否则在非主轨的音频里挑——分析出过节拍的优先，再按片段长短。
// （配音轨和配乐轨都是音频轨，不能只看轨道顺序）
func musicClip(e *Engine, p *Project, ids []string) (*Clip, *Media) {
	for _, id := range ids {
		if _, _, c := p.FindClip(id); c != nil {
			if m := p.FindMedia(c.MediaID); m != nil && (m.Kind == "audio" || c.Kind == "audio") {
				return c, m
			}
		}
	}
	var best *Clip
	var bestM *Media
	bestScore := int64(-1)
	for _, t := range p.Tracks {
		if t.Main || t.Muted {
			continue
		}
		for _, c := range t.Clips {
			m := p.FindMedia(c.MediaID)
			if m == nil || m.Kind != "audio" {
				continue
			}
			score := c.DurationUs
			if a := e.analysisOf(p.ID, m.ID); a != nil && a.BPM > 0 {
				score += 1 << 50
			}
			if score > bestScore {
				best, bestM, bestScore = c, m, score
			}
		}
	}
	return best, bestM
}

func runBeat(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	mc, m := musicClip(e, p, in.ClipIDs)
	if mc == nil {
		return nil, errors.New("没有找到配乐：先在音频轨放一段音乐")
	}
	var beats []int64
	if a := e.analysisOf(p.ID, m.ID); a != nil && len(a.Beats) > 0 {
		beats = a.Beats
	} else {
		if !e.FFmpeg.Available {
			return nil, errors.New("未找到 FFmpeg")
		}
		beats, _, err = e.detectBeats(context.Background(), m)
		if err != nil {
			return nil, err
		}
	}
	progress(0.6)
	// 素材内的节拍 → 时间线上落在配乐片段范围内的节拍
	var tl []int64
	for _, b := range beats {
		if b < mc.InUs || b > mc.InUs+sourceSpan(mc) {
			continue
		}
		if at := toTimeline(mc, b); at >= mc.StartUs && at <= mc.EndUs() {
			tl = append(tl, at)
		}
	}
	sort.Slice(tl, func(i, j int) bool { return tl[i] < tl[j] })
	if len(tl) < 2 {
		return json.Marshal(map[string]any{"message": "这段配乐没有检测到清晰的节拍"})
	}
	steps := beatSteps(p, tl, in)
	progress(1)
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "切点已经都在节拍上了"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "花花卡点", fmt.Sprintf("按 %d 个节拍卡点", len(tl)), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "beats": len(tl)})
}

const maxBeatMarkers = 120

// beatSteps：节拍标记（互不影响，可并行）+ 主轨切点对齐（只收短不拉长，前后串行，
// 因为主轨是磁性的，前一段变短后面整体前移）。
func beatSteps(p *Project, tl []int64, in clipInput) []*PlanStep {
	var steps []*PlanStep
	if !in.NoMarkers {
		every := 1
		for len(tl)/every > maxBeatMarkers {
			every *= 2
		}
		for i := 0; i < len(tl); i += every {
			steps = append(steps, &PlanStep{Label: "节拍 " + fmtTC(tl[i]), Group: "节拍",
				Op: mustOp("add_marker", map[string]any{"atUs": tl[i], "label": "♪", "color": "#FFB020"})})
		}
	}
	mt := p.MainTrack()
	if in.NoSnap || mt == nil || len(mt.Clips) < 2 {
		return steps
	}
	prev := -1
	at := mt.Clips[0].StartUs
	for i, c := range mt.Clips {
		start := at
		end := start + c.DurationUs
		if i == len(mt.Clips)-1 {
			break
		}
		best := int64(-1)
		for _, b := range tl {
			// 只往前收（不超过 0.6 秒），且每段至少留 0.8 秒
			if b <= end && end-b <= 600_000 && b-start >= 800_000 {
				best = b
			}
		}
		if best >= 0 && end-best > 20_000 {
			var deps []int
			if prev >= 0 {
				deps = []int{prev}
			}
			steps = append(steps, &PlanStep{Label: "切点对齐节拍 " + fmtTC(best), Group: "镜头", DependsOn: deps,
				Op: mustOp("trim_clip", map[string]any{"clipId": c.ID, "side": "right", "toUs": best})})
			prev = len(steps) - 1
			end = best
		}
		at = end
	}
	return steps
}

// ---- 人声降噪：给有声音的片段打开降噪 + 人声增强 ----

func audibleClips(p *Project, ids []string) []*Clip {
	var out []*Clip
	ok := func(c *Clip) bool {
		if c.MediaID == "" || c.Kind == "image" || c.Kind == "freeze" {
			return false
		}
		m := p.FindMedia(c.MediaID)
		return m != nil && (m.HasAudio || m.Kind == "audio")
	}
	if len(ids) > 0 {
		for _, id := range ids {
			if _, _, c := p.FindClip(id); c != nil && ok(c) {
				out = append(out, c)
			}
		}
		return out
	}
	for _, t := range p.Tracks {
		if t.Muted || t.Locked {
			continue
		}
		for _, c := range t.Clips {
			if ok(c) {
				out = append(out, c)
			}
		}
	}
	return out
}

func runDenoise(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	var steps []*PlanStep
	for _, c := range audibleClips(p, in.ClipIDs) {
		if c.Denoise && c.Enhance {
			continue
		}
		steps = append(steps, &PlanStep{Label: "降噪 " + fmtTC(c.StartUs), Group: "音频",
			Op: mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"denoise": true, "enhance": true}})})
	}
	progress(1)
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "没有需要降噪的片段"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "花花降噪", fmt.Sprintf("给 %d 段声音降噪并增强人声", len(steps)), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "clips": len(steps)})
}

// ---- 智能运镜：主轨画面交替缓慢推近 / 拉远 ----

func visualClips(p *Project, ids []string) []*Clip {
	var out []*Clip
	ok := func(c *Clip) bool { return c.Kind == "video" || c.Kind == "image" }
	if len(ids) > 0 {
		for _, id := range ids {
			if _, _, c := p.FindClip(id); c != nil && ok(c) {
				out = append(out, c)
			}
		}
		return out
	}
	if mt := p.MainTrack(); mt != nil {
		for _, c := range mt.Clips {
			if ok(c) {
				out = append(out, c)
			}
		}
	}
	return out
}

func runZoom(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	var steps []*PlanStep
	n := 0
	for _, c := range visualClips(p, in.ClipIDs) {
		// 已经有动画或运动关键帧的不动
		if c.Anim != nil && (c.Anim.In != "" || c.Anim.Out != "" || c.Anim.Combo != "") {
			continue
		}
		if hasKeys(c, "scale") || hasKeys(c, "x") || hasKeys(c, "y") {
			continue
		}
		combo, name := "zoom_slow", "缓慢推近"
		if n%2 == 1 {
			combo, name = "zoom_slow_out", "缓慢拉远"
		}
		n++
		steps = append(steps, &PlanStep{Label: name + " " + fmtTC(c.StartUs), Group: "运镜",
			Op: mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"anim": map[string]any{"combo": combo}}})})
	}
	progress(1)
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "没有可加运镜的画面（已有动画的片段会跳过）"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "花花运镜", fmt.Sprintf("给 %d 段画面加推拉运镜", len(steps)), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "clips": len(steps)})
}

// ---- 调色：给画面套内置滤镜 ----

var lookNames = map[string]string{"clear": "清透", "film": "胶片", "cyber": "赛博", "warm": "暖阳", "cool": "冷蓝",
	"mono": "黑白", "retro": "复古", "sakura": "樱花", "noir": "暗调"}

func runGrade(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	if in.Look == "" {
		in.Look = "clear"
	}
	if _, ok := lookOps[in.Look]; !ok {
		return nil, fmt.Errorf("没有这个滤镜：%s", in.Look)
	}
	if in.Intensity <= 0 || in.Intensity > 1 {
		in.Intensity = 0.8
	}
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	var steps []*PlanStep
	for _, c := range visualClips(p, in.ClipIDs) {
		steps = append(steps, &PlanStep{Label: lookNames[in.Look] + " " + fmtTC(c.StartUs), Group: "调色",
			Op: mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"grade": map[string]any{"look": in.Look, "intensity": in.Intensity}}})})
	}
	progress(1)
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "没有可调色的画面"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "花花调色", fmt.Sprintf("给 %d 段画面套「%s」", len(steps), lookNames[in.Look]), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "clips": len(steps)})
}

// ---- 响度统一：量每段的平均音量，调到同一水平 ----

var reMeanVol = regexp.MustCompile(`mean_volume:\s*(-?[\d.]+) dB`)

func runLoudness(e *Engine, t *AITask, progress func(float64)) (json.RawMessage, error) {
	in, _ := decode[clipInput](t.Input)
	if in.TargetDB == 0 {
		in.TargetDB = -20
	}
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	clips := audibleClips(p, in.ClipIDs)
	var steps []*PlanStep
	for i, c := range clips {
		m := p.FindMedia(c.MediaID)
		ctx, cancel := context.WithTimeout(context.Background(), scanTime(5*time.Minute, sourceSpan(c)))
		log, err := ffmpegStderr(ctx, e, "-hide_banner", "-nostats", "-ss", fmt.Sprintf("%.3f", float64(c.InUs)/1e6), "-t", fmt.Sprintf("%.3f", float64(sourceSpan(c))/1e6),
			"-i", m.Path, "-vn", "-af", "volumedetect", "-f", "null", "-")
		cancel()
		if err != nil {
			return nil, err
		}
		progress(float64(i+1) / float64(len(clips)))
		mv := reMeanVol.FindStringSubmatch(log)
		if mv == nil {
			continue
		}
		mean, _ := strconv.ParseFloat(mv[1], 64)
		if mean < -70 { // 基本无声
			continue
		}
		vol := loudnessGain(mean, in.TargetDB)
		cur := c.Volume
		if cur <= 0 {
			cur = 1
		}
		if math.Abs(20*math.Log10(vol/cur)) < 1 {
			continue
		}
		steps = append(steps, &PlanStep{Label: fmt.Sprintf("音量 %.0f%% %s", vol*100, fmtTC(c.StartUs)), Group: "音频",
			Op: mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"volume": vol}})})
	}
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "各段音量已经差不多了"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "花花响度统一", fmt.Sprintf("把 %d 段声音调到同一响度", len(steps)), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "clips": len(steps)})
}

// loudnessGain：原素材平均音量 mean（dB）调到 target 需要的音量倍数，限制在 0.1–4 倍。
func loudnessGain(mean, target float64) float64 {
	g := math.Pow(10, (target-mean)/20)
	g = math.Max(0.1, math.Min(4, g))
	return math.Round(g*100) / 100
}
