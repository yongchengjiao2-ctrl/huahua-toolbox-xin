package cut

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type localEditInput struct {
	LibraryOnly bool     `json:"libraryOnly,omitempty"`
	Count       *int     `json:"count"`
	Query       string   `json:"query"`
	Kind        string   `json:"kind"`
	Revision    *int64   `json:"revision"`
	ClipIDs     []string `json:"clipIds"`
	Text        string   `json:"text"`
	At          int64    `json:"atUs"`
	Duration    int64    `json:"durationUs"`
}

// Only deterministic local operations are accepted here. The client may resolve
// audio to a matching video, but an invalid selection must never widen the scope.
func (s *Server) localEdit(w http.ResponseWriter, r *http.Request) {
	var in localEditInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		writeJSON(w, 400, map[string]string{"code": "audio_invalid", "error": "本机操作参数无效"})
		return
	}
	p, err := s.E.GetProject(r.PathValue("id"))
	if err != nil {
		fail(w, 400, err)
		return
	}
	if in.Revision == nil || p.Rev != *in.Revision {
		fail(w, 409, &RevisionConflict{Rev: p.Rev})
		return
	}
	var out any
	switch in.Kind {
	case "music", "sfx":
		s.previewDialogAudio(w, r, p, in)
		return
	case "scenes":
		if len(in.ClipIDs) > 4096 || len(in.ClipIDs) > 0 && len(editableVideos(p, in.ClipIDs)) != len(in.ClipIDs) {
			fail(w, 400, errors.New("请选中可分割的视频并解锁对应轨道"))
			return
		}
		out, err = scenePlan(r.Context(), s.E, p, clipInput{ClipIDs: in.ClipIDs}, func(float64) {}, true)
	case "caption":
		if strings.TrimSpace(in.Text) == "" || utf8.RuneCountInString(in.Text) > 4000 {
			fail(w, 400, errors.New("请输入 1 至 4000 字字幕内容"))
			return
		}
		if in.Duration == 0 {
			in.Duration = 3 * Second
		}
		if in.At < 0 || in.Duration < 0 || in.Duration > 24*3600*Second || in.At > 24*3600*Second-in.Duration {
			fail(w, 400, errors.New("请检查字幕起点和持续时长"))
			return
		}
		step := &PlanStep{Label: "添加字幕", Op: mustOp("add_text", map[string]any{"text": in.Text, "startUs": in.At, "durationUs": in.Duration})}
		var plan *EditPlan
		plan, err = s.E.submitPlanAt(p.ID, "本机对话", "添加字幕", in.Text, []*PlanStep{step}, true, &p.Rev)
		if err == nil {
			out = map[string]string{"message": "已生成字幕预览，请确认后应用", "planId": plan.ID}
		}
	default:
		err = errors.New("不支持此本机操作")
	}
	var conflict *RevisionConflict
	if errors.As(err, &conflict) {
		fail(w, 409, err)
		return
	}
	reply(w, out, err)
}

// FFmpeg reports the mean luma of the absolute RGB difference in studio
// range (black=16). Keep timestamps on the source clock. A seven-frame
// median rejects short flashes, with padding to compensate its three-frame delay.
var frameDelta = regexp.MustCompile(`pts_time:([0-9.]+)\s+lavfi\.signalstats\.YAVG=([0-9.]+)`)

func dialogueCuts(ctx context.Context, e *Engine, args []string) ([]int64, error) {
	if !e.FFmpeg.Available {
		return nil, errors.New("未找到 FFmpeg，请检查剪辑组件")
	}
	const filter = "scale=160:-2,format=gbrp,tpad=start=3:start_mode=clone:stop=3:stop_mode=clone,tmedian=radius=3," +
		"tblend=all_mode=difference,format=yuv444p,signalstats," +
		"metadata=mode=select:key=lavfi.signalstats.YAVG:value=22:function=greater,metadata=mode=print:key=lavfi.signalstats.YAVG:file=-"
	log, err := ffmpegStderr(ctx, e, append(args, "-loglevel", "error", "-vf", filter, "-f", "null", "-")...)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("镜头分析失败，请检查本机视频能否正常读取")
	}
	// A fade has sustained differences. Require an isolated peak at least
	// twice as strong as neighbouring changes within 100 ms.
	type sample struct {
		at    int64
		delta float64
	}
	var changes []sample
	for _, row := range frameDelta.FindAllStringSubmatch(log, -1) {
		d, _ := strconv.ParseFloat(row[2], 64)
		changes = append(changes, sample{secUs(row[1]), d - 16})
	}
	var cuts []int64
	for i, c := range changes {
		if c.delta < 12 {
			continue
		}
		if i > 0 && c.at-changes[i-1].at <= 100000 && c.delta < 2*changes[i-1].delta {
			continue
		}
		if i+1 < len(changes) && changes[i+1].at-c.at <= 100000 && c.delta < 2*changes[i+1].delta {
			continue
		}
		cuts = append(cuts, c.at)
	}
	return cuts, nil
}
