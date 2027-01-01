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
// 压低只在片段上记一个分贝数，哪里有人声现算，之后移动人声也不会错位。
// 人声区间只由引擎算（voice_peaks.go）；界面 editor/mix.ts 拿到区间后算增益，testdata/mix_vectors.json 让两边逐项对照。

const (
	duckDefaultDB = -12.0
	duckMinDB     = -60.0
	loudnessLUFS  = -16.0
	peakCeilingDB = -1.0
	// 人声开始前压到位，结束后慢慢恢复；数值见附录 2，人声区间见 voice_peaks.go
	duckAttackUs  = 150_000
	duckReleaseUs = 500_000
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

// duckKeys 片段的压低曲线（相对片段起点的增益倍数），不需要压低时为空。
// 停顿短于「压低 + 恢复」时两段渐变会重叠，取更低的那个：音乐回升到交点就转头往下。
func duckKeys(spans []timeSpan, c *Clip) []Keyframe {
	if c.DuckDB >= 0 {
		return nil
	}
	low := dbGain(math.Max(duckMinDB, c.DuckDB))
	var out []Keyframe
	add := func(at int64, v float64) {
		out = append(out, Keyframe{AtUs: at - c.StartUs, Property: "volume", Value: v})
	}
	const ramps = duckAttackUs + duckReleaseUs
	prev := int64(math.MinInt64 / 2)
	for _, s := range spans {
		if s.b+duckReleaseUs <= c.StartUs || s.a-duckAttackUs >= c.EndUs() {
			continue
		}
		if gap := s.a - prev; gap < ramps {
			out = out[:len(out)-1] // 上一段来不及完全恢复
			f := float64(gap) / ramps
			add(prev+int64(math.Round(duckReleaseUs*f)), low+(1-low)*f)
		} else {
			add(s.a-duckAttackUs, 1)
		}
		add(s.a, low)
		add(s.b, low)
		add(s.b+duckReleaseUs, 1)
		prev = s.b
	}
	return out
}

// duckExpr 压低曲线的 ffmpeg 表达式：按时间二分，每次只算附近几段。
// 整条写成一个和式的话，长片里几千段人声会让导出慢到按段数平方增长。
func duckExpr(keys []Keyframe) string {
	if len(keys) <= 9 {
		return "(" + pwlExpr(keys, "t", 1, 0) + ")"
	}
	mid := len(keys) / 2 // 分界点两边都带上，曲线才连得上
	return fmt.Sprintf("if(lt(t,%s),%s,%s)", ff(float64(keys[mid].AtUs)/1e6), duckExpr(keys[:mid+1]), duckExpr(keys[mid:]))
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
	// 不走 cleanKeys：它最多留 600 个，长片里人声段多，会把后面的压低截掉
	sort.SliceStable(cp.Keyframes, func(i, j int) bool { return cp.Keyframes[i].AtUs < cp.Keyframes[j].AtUs })
	return &cp
}

type mixArgs struct {
	Action   string             `json:"action"` // duck | unduck | normalize
	ClipIDs  []string           `json:"clipIds"`
	AmountDB *float64           `json:"amountDb"`
	TargetDB *float64           `json:"targetDb"`
	Under    []string           `json:"under,omitempty"` // duck：只在这些轨道有声时压低，空 = 自动判断人声
	Gains    map[string]float64 `json:"gains,omitempty"` // normalize：引擎测量后填入，单位分贝
	Note     string             `json:"note,omitempty"`  // duck：引擎填入，哪些素材没有波形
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
	if len(a.Under) > 0 {
		if a.Action != "duck" {
			return nil, errors.New("under 只用于压低音乐")
		}
		for _, id := range a.Under {
			t := p.FindTrack(id)
			if t == nil {
				return nil, errors.New("指定的人声轨道不存在")
			}
			if t.Kind != TrackAudio && t.Kind != TrackVideo {
				return nil, errors.New("指定的人声轨道没有声音")
			}
		}
	}
	for _, c := range clips {
		switch a.Action {
		case "duck":
			c.DuckDB, c.DuckUnder = amount, a.Under
		case "unduck":
			c.DuckDB, c.DuckUnder = 0, nil
		case "normalize":
			db, ok := a.Gains[c.ID]
			if !ok || !audible(c) {
				continue // 几乎无声的不放大；已经静音的（例如分离过原声的视频）不能因此又响起来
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
	if a.Action == "duck" && a.Note != "" {
		res.Info += "；" + a.Note
	}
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

// measureLoudness 混音操作写入前的测量：统一响度测出每段要加减多少分贝，压低音乐准备人声波形。
// 结果写回参数，其他操作原样返回。不能持有 e.mu。
func (e *Engine) measureLoudness(ctx context.Context, pid string, op Op) (Op, error) {
	if op.Type != "mix_audio" {
		e.hearFirst(ctx, pid, []Op{op}, hearWait)
		return op, nil
	}
	a, err := decodeMix(op.Args)
	if err != nil {
		return op, err
	}
	if a.Action == "unduck" {
		return op, nil
	}
	p, err := e.GetProject(pid)
	if err != nil {
		return op, err
	}
	return e.measureLoudnessIn(ctx, p, op, a)
}

// measureLoudnessIn 在给定的工程上测量，可以是还没写入的草案。
func (e *Engine) measureLoudnessIn(ctx context.Context, p *Project, op Op, a mixArgs) (Op, error) {
	var err error
	scope := scopeOf(op.Args)
	p = p.scoped(op.Args)
	keep := func(b json.RawMessage) json.RawMessage { return withScope(b, scope) }
	if a.Action == "duck" {
		// 先把人声的波形准备好，之后预览和导出直接用；取不到的写进结果
		work := cloneProject(p)
		a.Note = ""
		clean, err := json.Marshal(a)
		if err != nil {
			return op, err
		}
		op.Args = keep(clean)
		if _, err := opMixAudio(work, clean); err != nil {
			return op, nil // 参数或目标的问题留给写入时报
		}
		_, rough, err := e.duckSpans(ctx, work, true)
		if err != nil {
			return op, err
		}
		a.Note = roughNote(rough)
		op.Args, err = json.Marshal(a)
		op.Args = keep(op.Args)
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
		asPlayed := "" // 单声道放出来是左右各一份，比单独量一路响 3 分贝：量之前先变成放出来的样子
		if info, err := e.probeSrc(ctx, p.FindMedia(c.MediaID).Path); err == nil && info.Channels == 1 {
			asPlayed = "pan=stereo|c0=c0|c1=c0,"
		}
		one, cancel := context.WithTimeout(ctx, scanTime(5*time.Minute, int64((hi-lo)*1e6)))
		log, err := ffmpegStderr(one, e, "-hide_banner", "-nostats", "-ss", secStr(lo), "-t", secStr(hi-lo), "-i", p.FindMedia(c.MediaID).Path, "-vn", "-af", asPlayed+"ebur128=peak=true:framelog=quiet", "-f", "null", "-")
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
	op.Args = keep(op.Args)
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
