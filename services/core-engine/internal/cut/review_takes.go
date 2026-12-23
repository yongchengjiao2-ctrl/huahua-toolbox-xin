package cut

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
)

type takeRange struct {
	In  int64 `json:"inUs"`
	Out int64 `json:"outUs"`
}
type takeChoice struct {
	takeRange
	MediaID string      `json:"mediaId"`
	Check   []int64     `json:"frameChecksUs"`
	Held    bool        `json:"heldFrame"`
	Pauses  []takeRange `json:"pauses,omitempty"`
	Caution string      `json:"caution,omitempty"`
}

var takeTimes = regexp.MustCompile(`(black|freeze|silence)_(start|end):\s*(-?[0-9.]+)`)

func takeCandidates(id, log string, dur int64, protect bool) []takeChoice {
	spans := map[string][]takeRange{}
	starts := map[string]int64{}
	for _, match := range takeTimes.FindAllStringSubmatch(log, -1) {
		k := match[1]
		at := max(int64(0), min(dur, secUs(match[3])))
		if match[2] == "start" {
			starts[k] = at
			continue
		}
		if a, ok := starts[k]; ok && at > a {
			spans[k] = append(spans[k], takeRange{a, at})
			delete(starts, k)
		}
	}
	for k, a := range starts {
		spans[k] = append(spans[k], takeRange{a, dur})
	}
	var cuts []int64
	for _, x := range reShowPTS.FindAllStringSubmatch(log, -1) {
		cuts = append(cuts, secUs(x[1]))
	}
	for _, gap := range spans["black"] {
		cuts = append(cuts, gap.In, gap.Out)
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i] < cuts[j] })
	var result []takeChoice
	var start int64
	for _, end := range append(cuts, dur) {
		end = min(dur, end)
		a := start
		start = end
		if end-a < 200000 {
			continue
		}
		c := takeChoice{takeRange: takeRange{a, end}, MediaID: id, Check: []int64{a + 50000, (a + end) / 2, end - 50000}}
		black := false
		for _, r := range spans["black"] {
			if a >= r.In && end <= r.Out {
				black = true
				break
			}
		}
		if black {
			continue
		}
		for _, r := range spans["freeze"] {
			if min(end, r.Out)-max(a, r.In) >= (end-a)/2 {
				c.Held = true
			}
		}
		for _, r := range spans["silence"] {
			x, y := max(a, r.In), min(end, r.Out)
			if y-x >= 450000 {
				c.Pauses = append(c.Pauses, takeRange{x, y})
			}
		}
		if protect || c.Held {
			c.Caution = "保留反应和气口，核对表情及台词后再决定"
		} else if len(c.Pauses) > 0 {
			c.Caution = "仅在无对白、动作与情绪变化时收紧空白"
		}
		result = append(result, c)
	}
	return result
}
func reviewTakesTool() mcpTool {
	return mcpTool{Name: "review_takes", Title: "漫剧多版本选镜", Description: "本机比较同一场戏的候选视频，去除黑场，标注静帧和气口。返回源时间和 get_frame 采样点，不写时间线。结合表演语境复核后再提交剪辑计划。", InputSchema: obj(map[string]any{
		"projectId": projectIDProp, "mediaIds": arr(str("素材 ID"), "同一剧情的 1 至 12 个候选视频"), "context": str("该场戏的情绪、台词与动作")}, "mediaIds"),
		run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
			a, err := decode[struct {
				ProjectID, Context string
				MediaIDs           []string
			}](args)
			if err != nil || len(a.MediaIDs) == 0 || len(a.MediaIDs) > 12 {
				return nil, errors.New("请选择 1 至 12 条同场视频")
			}
			p, err := e.GetProject(firstNonEmpty(a.ProjectID, e.Active()))
			if err != nil {
				return nil, err
			}
			protect := containsSound(strings.ToLower(a.Context), []string{"哽咽", "沉默", "落泪", "迟疑", "犹豫", "震惊", "惊讶", "告白", "哭", "叹气", "反应", "pause", "hesitat", "crying", "shock", "…"})
			var choices []takeChoice
			seen := map[string]bool{}
			for _, id := range a.MediaIDs {
				if seen[id] {
					continue
				}
				seen[id] = true
				m := p.FindMedia(id)
				if m == nil || m.Kind != "video" {
					return nil, errors.New("请传入已导入的视频素材 ID")
				}
				cmd := []string{"-hide_banner", "-nostats", "-i", m.Path, "-vf", "scale=240:-2,blackdetect=d=0.25:pix_th=0.02,freezedetect=n=-55dB:d=0.65,format=rgb24,select='gt(scene,0.30)',showinfo"}
				if m.HasAudio {
					cmd = append(cmd, "-af", "silencedetect=n=-40dB:d=0.45")
				}
				one, cancel := context.WithTimeout(ctx, scanTime(3*time.Minute, m.DurationUs))
				log, err := ffmpegStderr(one, e, append(cmd, "-f", "null", "-")...)
				cancel()
				if err != nil {
					return nil, err
				}
				choices = append(choices, takeCandidates(id, log, m.DurationUs, protect)...)
			}
			sort.SliceStable(choices, func(i, j int) bool {
				a, b := choices[i], choices[j]
				if !protect && a.Held != b.Held {
					return !a.Held
				}
				return a.Out-a.In > b.Out-b.In
			})
			return map[string]any{"candidates": choices, "preserveReaction": protect, "review": "按素材时间从每条候选的 frameChecksUs 取帧检查。排序仅供参考，按口型、连续性和表演选择有效段，原声独立时对照原声复核。"}, nil
		}}
}
