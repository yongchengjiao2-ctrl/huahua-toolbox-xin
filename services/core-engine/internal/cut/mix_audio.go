package cut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// 混音：压低音乐（duck）、整轨音量、独奏、统一响度。
// 压低只在片段上记一个分贝数，哪里有人声在预览和导出时现算，之后移动人声也不会错位。
// 界面 editor/mix.ts 是同一套算法，testdata/mix_vectors.json 让两边逐项对照。

const (
	duckDefaultDB = -12.0
	duckMinDB     = -60.0
	loudnessLUFS  = -16.0
	peakCeilingDB = -1.0
	// 人声开始前压到位，结束后慢慢恢复；间隔短于两者之和就不恢复，免得忽大忽小
	duckAttackUs  = 150_000
	duckReleaseUs = 350_000
	trackMinDB    = -60.0
	trackMaxDB    = 12.0
)

var bgmName = regexp.MustCompile(`(?i)音乐|配乐|背景音|伴奏|bgm|music|soundtrack`)

func dbGain(db float64) float64 { return math.Pow(10, db/20) }

func soloing(p *Project) bool {
	for _, t := range p.Tracks {
		if t.Solo && (t.Kind == TrackAudio || t.Kind == TrackVideo) {
			return true
		}
	}
	return false
}

// trackSilent：静音，或者别的轨道在独奏。
func trackSilent(p *Project, t *Track) bool { return t.Muted || soloing(p) && !t.Solo }

func clipAudible(p *Project, t *Track, c *Clip) bool {
	if trackSilent(p, t) || c.Volume <= 0 && !hasKeys(c, "volume") {
		return false
	}
	m := p.FindMedia(c.MediaID)
	if m == nil || !m.HasAudio && m.Kind != "audio" {
		return false
	}
	return t.Kind == TrackAudio && c.Kind == "audio" || t.Kind == TrackVideo && !t.Hidden && c.Kind == "video"
}

func soundName(p *Project, t *Track, c *Clip) string {
	name := t.Name + " " + c.Name
	if m := p.FindMedia(c.MediaID); m != nil {
		name += " " + m.Name
	}
	return name
}

// isVoice：对白轨、名字像人声的音频，以及带原声的视频。标成音乐、音效的不算。
func isVoice(p *Project, t *Track, c *Clip) bool {
	if c.DuckDB != 0 || c.SFXMeta != nil {
		return false
	}
	if t.Kind == TrackVideo {
		return true
	}
	if t.AudioRole != "" {
		return t.AudioRole == "dialogue"
	}
	return !musicName.MatchString(soundName(p, t, c))
}

type timeSpan struct{ a, b int64 }

// voiceSpans 时间线上有人声的区间，已合并。
func voiceSpans(p *Project) []timeSpan {
	var out []timeSpan
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if clipAudible(p, t, c) && isVoice(p, t, c) {
				out = append(out, timeSpan{c.StartUs, c.EndUs()})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].a < out[j].a || out[i].a == out[j].a && out[i].b < out[j].b })
	merged := out[:0]
	for _, s := range out {
		if n := len(merged); n > 0 && s.a-merged[n-1].b <= duckAttackUs+duckReleaseUs {
			merged[n-1].b = max(merged[n-1].b, s.b)
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

// duckKeys 片段的压低曲线（相对片段起点的增益倍数），不需要压低时为空。
func duckKeys(spans []timeSpan, c *Clip) []Keyframe {
	if c.DuckDB >= 0 {
		return nil
	}
	low := dbGain(math.Max(duckMinDB, c.DuckDB))
	var out []Keyframe
	add := func(at int64, v float64) {
		out = append(out, Keyframe{AtUs: at - c.StartUs, Property: "volume", Value: v})
	}
	for _, s := range spans {
		if s.b+duckReleaseUs <= c.StartUs || s.a-duckAttackUs >= c.EndUs() {
			continue
		}
		add(s.a-duckAttackUs, 1)
		add(s.a, low)
		add(s.b, low)
		add(s.b+duckReleaseUs, 1)
	}
	return out
}

// mixedClip 把整轨音量和压低合进片段自身的音量，供只认片段音量的剪映草稿使用。
func mixedClip(p *Project, t *Track, c *Clip, spans []timeSpan) *Clip {
	duck := duckKeys(spans, c)
	gain := dbGain(t.VolumeDB)
	if duck == nil && t.VolumeDB == 0 {
		return c
	}
	cp := *c
	cp.Volume = c.Volume * gain
	cp.Keyframes = nil
	var own []Keyframe
	for _, k := range c.Keyframes {
		if k.Property == "volume" {
			own = append(own, k)
		} else {
			cp.Keyframes = append(cp.Keyframes, k)
		}
	}
	if duck == nil {
		for _, k := range own {
			k.Value *= gain
			cp.Keyframes = append(cp.Keyframes, k)
		}
		return &cp
	}
	at := map[int64]bool{0: true, c.DurationUs: true}
	for _, k := range append(append([]Keyframe(nil), own...), duck...) {
		if k.AtUs >= 0 && k.AtUs <= c.DurationUs {
			at[k.AtUs] = true
		}
	}
	for t := range at {
		v := clampProp("volume", AnimValue(c, "volume", t)) * keysValue(duck, t) * gain
		cp.Keyframes = append(cp.Keyframes, Keyframe{AtUs: t, Property: "volume", Value: v})
	}
	cp.Keyframes = cleanKeys(cp.Keyframes)
	return &cp
}

type mixArgs struct {
	Action   string             `json:"action"` // duck | unduck | normalize
	ClipIDs  []string           `json:"clipIds"`
	AmountDB *float64           `json:"amountDb"`
	TargetDB *float64           `json:"targetDb"`
	Gains    map[string]float64 `json:"gains"` // normalize：引擎测量后填入，单位分贝
}

// mixTargets 要处理的片段。没有指定时：压低找音乐，统一响度找全部有声片段；锁定轨道不动。
func mixTargets(p *Project, a mixArgs) ([]*Clip, error) {
	var out []*Clip
	if len(a.ClipIDs) > 0 {
		for _, id := range a.ClipIDs {
			t, _, c := p.FindClip(id)
			if c == nil {
				return nil, errors.New("片段不存在")
			}
			if t.Locked {
				return nil, errors.New("轨道已锁定")
			}
			m := p.FindMedia(c.MediaID)
			if c.Kind != "audio" && c.Kind != "video" || m == nil || !m.HasAudio && m.Kind != "audio" {
				return nil, errors.New("请选择有声音的片段")
			}
			out = append(out, c)
		}
		return out, nil
	}
	pick := func(want func(*Track, *Clip) bool) {
		for _, t := range p.Tracks {
			for _, c := range t.Clips {
				if !t.Locked && want(t, c) {
					out = append(out, c)
				}
			}
		}
	}
	switch a.Action {
	case "normalize":
		pick(func(t *Track, c *Clip) bool { return clipAudible(p, t, c) })
	case "unduck":
		pick(func(_ *Track, c *Clip) bool { return c.DuckDB != 0 })
	default:
		pick(func(t *Track, c *Clip) bool {
			return t.Kind == TrackAudio && c.Kind == "audio" && c.SFXMeta == nil &&
				(t.AudioRole == "music" || t.AudioRole == "" && bgmName.MatchString(soundName(p, t, c)))
		})
	}
	if len(out) == 0 {
		switch a.Action {
		case "normalize":
			return nil, errors.New("没有可调整的声音片段")
		case "unduck":
			return nil, errors.New("没有压低过的音乐")
		}
		return nil, errors.New("没有找到音乐片段，请指明要压低哪一段")
	}
	return out, nil
}

func decodeMix(raw json.RawMessage) (mixArgs, error) {
	a, err := decode[mixArgs](raw)
	if err != nil {
		return a, err
	}
	switch a.Action {
	case "duck":
		if a.AmountDB != nil && !(*a.AmountDB >= duckMinDB && *a.AmountDB <= 0) {
			return a, errors.New("压低幅度须在 −60 到 0 dB 之间")
		}
	case "normalize":
		if a.TargetDB != nil && !(*a.TargetDB >= -40 && *a.TargetDB <= -5) {
			return a, errors.New("目标响度须在 −40 到 −5 LUFS 之间")
		}
	case "unduck":
	default:
		return a, errors.New("action 只能是 duck、unduck 或 normalize")
	}
	return a, nil
}

func opMixAudio(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decodeMix(raw)
	if err != nil {
		return nil, err
	}
	clips, err := mixTargets(p, a)
	if err != nil {
		return nil, err
	}
	res := &OpResult{}
	amount := duckDefaultDB
	if a.AmountDB != nil {
		amount = *a.AmountDB
	}
	if a.Action == "normalize" && a.Gains == nil {
		return nil, errors.New("还没有测量响度")
	}
	for _, c := range clips {
		switch a.Action {
		case "duck":
			c.DuckDB = amount
		case "unduck":
			c.DuckDB = 0
		case "normalize":
			db, ok := a.Gains[c.ID]
			if !ok {
				continue // 几乎无声，不放大
			}
			setLoudness(c, dbGain(db))
		}
		res.ClipIDs = append(res.ClipIDs, c.ID)
	}
	if len(res.ClipIDs) == 0 {
		return nil, errors.New("这些片段几乎没有声音，没有调整")
	}
	t, _, c := p.FindClip(res.ClipIDs[0])
	res.TrackID, res.AtUs = t.ID, c.StartUs
	res.Info = fmt.Sprintf("%d 段", len(res.ClipIDs))
	return res, nil
}

// setLoudness 设成绝对音量；有音量关键帧时整条曲线等比缩放，最高点对齐。
func setLoudness(c *Clip, vol float64) {
	vol = clampProp("volume", vol)
	top := 0.0
	for _, k := range c.Keyframes {
		if k.Property == "volume" {
			top = math.Max(top, k.Value)
		}
	}
	for i := range c.Keyframes {
		if c.Keyframes[i].Property == "volume" && top > 0 {
			c.Keyframes[i].Value *= vol / top
		}
	}
	c.Volume = vol
}

// loudnessTargets：这一步需要先测响度时返回要测的片段。
func loudnessTargets(p *Project, op Op) ([]string, bool) {
	if op.Type != "mix_audio" {
		return nil, false
	}
	a, err := decodeMix(op.Args)
	if err != nil || a.Action != "normalize" || a.Gains != nil {
		return nil, false
	}
	clips, err := mixTargets(p, a)
	if err != nil {
		return nil, false
	}
	var ids []string
	for _, c := range clips {
		ids = append(ids, c.ID)
	}
	return ids, true
}

var (
	reLUFS = regexp.MustCompile(`(?m)^\s*I:\s*(-?[\d.]+|-inf) LUFS`)
	rePeak = regexp.MustCompile(`(?m)^\s*Peak:\s*(-?[\d.]+|-inf) dBFS`)
)

// measureLoudness 测出每个片段要加减多少分贝，写回参数。其他操作原样返回。不能持有 e.mu。
func (e *Engine) measureLoudness(ctx context.Context, pid string, op Op) (Op, error) {
	if op.Type != "mix_audio" {
		return op, nil
	}
	a, err := decodeMix(op.Args)
	if err != nil {
		return op, err
	}
	if a.Action != "normalize" {
		return op, nil
	}
	p, err := e.GetProject(pid)
	if err != nil {
		return op, err
	}
	if !e.FFmpeg.Available {
		return op, errors.New("未找到 FFmpeg，无法测量响度")
	}
	clips, err := mixTargets(p, a)
	if err != nil {
		return op, err
	}
	target := loudnessLUFS
	if a.TargetDB != nil {
		target = *a.TargetDB
	}
	a.Gains, a.ClipIDs = map[string]float64{}, nil // 外面传来的 gains 不算数，一律以实测为准
	for _, c := range clips {
		a.ClipIDs = append(a.ClipIDs, c.ID)
		lo, hi := clipSourceRange(c)
		one, cancel := context.WithTimeout(ctx, 5*time.Minute)
		log, err := ffmpegStderr(one, e, "-hide_banner", "-nostats", "-ss", secStr(lo), "-t", secStr(hi-lo), "-i", p.FindMedia(c.MediaID).Path, "-vn", "-af", "ebur128=peak=true:framelog=quiet", "-f", "null", "-")
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return op, ctx.Err()
			}
			return op, fmt.Errorf("测量「%s」的响度失败", firstNonEmpty(c.Name, "声音"))
		}
		last := func(re *regexp.Regexp) (float64, bool) {
			m := re.FindAllStringSubmatch(log, -1)
			if len(m) == 0 {
				return 0, false
			}
			v, err := strconv.ParseFloat(m[len(m)-1][1], 64)
			return v, err == nil && !math.IsInf(v, 0)
		}
		loud, ok := last(reLUFS)
		if !ok || loud <= -69 {
			continue
		}
		gain := target - loud
		if peak, ok := last(rePeak); ok {
			gain = math.Min(gain, peakCeilingDB-peak) // 不为了响度把峰值推爆
		}
		a.Gains[c.ID] = gain
	}
	op.Args, err = json.Marshal(a)
	return op, err
}

// measureAll 一组操作里的统一响度都先测好。片段编号来自当前草稿，同组里新放的片段要另起一步。
func (e *Engine) measureAll(ctx context.Context, pid string, ops []Op) ([]Op, error) {
	out := ops
	for i, op := range ops {
		if op.Type != "mix_audio" {
			continue
		}
		done, err := e.measureLoudness(ctx, pid, op)
		if err != nil {
			return nil, err
		}
		if &out[0] == &ops[0] {
			out = append([]Op(nil), ops...)
		}
		out[i] = done
	}
	return out, nil
}

// opCloseGaps 补空位：同一轨道里后面的片段依次往前接。不指定时处理全部未锁定的视频和音频轨；
// 字幕、贴纸、特效的时间是对着画面定的，不会自动补，除非指明轨道。关联到移动片段的字幕一起挪。
func opCloseGaps(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		TrackIDs []string `json:"trackIds"`
	}](raw)
	if err != nil {
		return nil, err
	}
	var tracks []*Track
	for _, id := range a.TrackIDs {
		t := p.FindTrack(id)
		if t == nil {
			return nil, errors.New("轨道不存在")
		}
		if t.Locked {
			return nil, errors.New("轨道已锁定")
		}
		tracks = append(tracks, t)
	}
	if len(a.TrackIDs) == 0 {
		for _, t := range p.Tracks {
			if !t.Locked && (t.Kind == TrackVideo || t.Kind == TrackAudio) {
				tracks = append(tracks, t)
			}
		}
	}
	res := &OpResult{}
	moved := map[string]int64{}
	for _, t := range tracks {
		sortClips(t)
		var end int64
		for i, c := range t.Clips {
			if i == 0 && !t.Main {
				end = c.StartUs // 叠加轨和音频轨的第一段是有意放在那里的
			}
			if c.StartUs > end {
				moved[c.ID] = end - c.StartUs
				c.StartUs = end
				res.ClipIDs = append(res.ClipIDs, c.ID)
				if res.TrackID == "" {
					res.TrackID, res.AtUs = t.ID, end
				}
			}
			end = max(end, c.EndUs())
		}
	}
	for _, t := range p.Tracks {
		if t.Locked || !textLike(t.Kind) {
			continue
		}
		for _, c := range t.Clips {
			if _, own := moved[c.ID]; !own && c.LinkedTo != "" {
				c.StartUs = max(0, c.StartUs+moved[c.LinkedTo])
			}
		}
		sortClips(t)
	}
	res.Info = fmt.Sprintf("补上 %d 处空位", len(res.ClipIDs))
	return res, nil
}
