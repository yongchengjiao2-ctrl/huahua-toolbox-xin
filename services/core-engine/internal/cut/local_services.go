package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	if err != nil && len(out) == 0 {
		return "", err
	}
	return string(out), nil
}

var (
	reSilStart = regexp.MustCompile(`silence_start:\s*(-?[\d.]+)`)
	reSilEnd   = regexp.MustCompile(`silence_end:\s*([\d.]+)`)
	reShowPTS  = regexp.MustCompile(`pts_time:([\d.]+)`)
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
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		srcSpan := sourceSpan(c)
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
	in, _ := decode[clipInput](t.Input)
	if in.Threshold <= 0 {
		in.Threshold = 0.35
	}
	p, err := e.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	clips := targetClips(p, in.ClipIDs)
	mainID := ""
	if mt := p.MainTrack(); mt != nil {
		mainID = mt.ID
	}
	var steps []*PlanStep
	for ci, c := range clips {
		m := p.FindMedia(c.MediaID)
		if m == nil || m.Kind != "video" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		log, err := ffmpegStderr(ctx, e, "-hide_banner", "-nostats", "-ss", fmt.Sprintf("%.3f", float64(c.InUs)/1e6), "-t", fmt.Sprintf("%.3f", float64(sourceSpan(c))/1e6),
			"-i", m.Path, "-an", "-vf", fmt.Sprintf("scale=320:-2,select='gt(scene,%.2f)',showinfo", in.Threshold), "-f", "null", "-")
		cancel()
		if err != nil {
			return nil, err
		}
		for _, mt := range reShowPTS.FindAllStringSubmatch(log, -1) {
			at := toTimeline(c, c.InUs+secUs(mt[1]))
			if at-c.StartUs < 300_000 || c.EndUs()-at < 300_000 {
				continue
			}
			// 切点互不影响位置，可多光标并行
			steps = append(steps, &PlanStep{Label: "镜头切点 " + fmtTC(at), Group: "镜头", Op: mustOp("split_clip", map[string]any{"atUs": at, "trackId": mainID})})
		}
		progress(float64(ci+1) / float64(len(clips)))
	}
	if len(steps) == 0 {
		return json.Marshal(map[string]any{"message": "没有检测到镜头切换"})
	}
	plan, err := e.SubmitPlan(t.ProjectID, "花花镜头分割", fmt.Sprintf("按镜头切成 %d 段", len(steps)+1), "", steps)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"planId": plan.ID, "cuts": len(steps)})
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
