package cut

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"
	"sync"
	"time"
)

// 字幕不晚于开口。识别给的时间常常比真正开口晚几十到两百毫秒，再按帧对齐还会晚半帧。
// 写入字幕时看一眼人声波形：起点附近刚好是「安静 → 有人说话」，就提前到开口前一点；
// 本来就早的、夹在连续说话中间看不出开口的，不动。

const (
	onsetLeadUs  = 60_000  // 比开口提前这么多出现
	onsetLateUs  = 350_000 // 字幕最多比开口晚这么多，再晚就不当成同一句
	onsetEarlyUs = 150_000 // 字幕比开口早不到这么多时，也核对一下
	onsetQuietUs = 100_000 // 开口之前至少安静这么久
	peakStepUs   = Second / voicePeakRate
	hearWait     = 15 * time.Second
)

// heardPeaks 已经算好的人声波形，写字幕时直接查。没有就不校正。
var heardPeaks sync.Map // peakID → []float32

func peakID(m *Media) string { return m.cacheID() + "|" + m.Stamp }

func peaksOf(m *Media) []float32 {
	v, _ := heardPeaks.Load(peakID(m))
	p, _ := v.([]float32)
	return p
}

func writesCaptions(op Op) bool {
	return op.Type == "set_captions" || op.Type == "set_bilingual_captions"
}

// hearFirst 这一批里要写字幕时，先把用到的声音波形备好。不能持有 e.mu。
// 最多等 wait 这么久；太长的素材不让用户一直等：先不校正，后台算好下次用。
func (e *Engine) hearFirst(ctx context.Context, pid string, ops []Op, wait time.Duration) {
	if !slices.ContainsFunc(ops, writesCaptions) || !e.FFmpeg.Available {
		return
	}
	p, err := e.GetProject(pid)
	if err != nil {
		return
	}
	used := map[string]bool{}
	for _, l := range leaves(p) {
		used[l.clip.MediaID] = used[l.clip.MediaID] || !l.silent
	}
	for _, op := range ops { // 同一批里刚放上去的
		var a struct {
			MediaID string `json:"mediaId"`
		}
		if json.Unmarshal(op.Args, &a) == nil && a.MediaID != "" {
			used[a.MediaID] = true
		}
	}
	var todo []*Media
	for _, m := range p.Media {
		if used[m.ID] && (m.HasAudio || m.Kind == "audio") && peaksOf(m) == nil {
			todo = append(todo, m)
		}
	}
	if len(todo) == 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var all sync.WaitGroup
		n := 3
		if wait <= 0 {
			n = 1 // 后台慢慢算，不和预览抢
		}
		turn := make(chan struct{}, n)
		for _, m := range todo {
			turn <- struct{}{}
			all.Go(func() {
				if v, err := e.voicePeaks(context.Background(), p.ID, m, true); err == nil {
					heardPeaks.Store(peakID(m), v)
				}
				<-turn
			})
		}
		all.Wait()
	}()
	if wait <= 0 {
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(wait):
	}
}

// voiceLevels 时间线 [from, from+n 格) 里人声有多响，每格 5 毫秒。没有波形可看时返回 nil。voices 是 leaves 的结果。
func voiceLevels(p *Project, voices []*leaf, from int64, n int) []float64 {
	var out []float64
	for _, l := range voices {
		if l.b <= from || l.a >= from+int64(n)*peakStepUs || l.silent || l.solo {
			continue
		}
		m := p.FindMedia(l.clip.MediaID)
		if m == nil || !m.HasAudio && m.Kind != "audio" || !isVoice(p, l.track, l.clip) {
			continue
		}
		peaks := peaksOf(m)
		if len(peaks) == 0 {
			return nil // 有一路听不到，不敢断定那里安静
		}
		if out == nil {
			out = make([]float64, n)
		}
		for i := range out {
			at := from + int64(i)*peakStepUs
			if at < l.a || at >= l.b {
				continue
			}
			local := l.local(at)
			if k := int(srcAt(l.clip, float64(local)) / float64(peakStepUs)); k >= 0 && k < len(peaks) {
				out[i] = math.Max(out[i], float64(peaks[k])*clampProp("volume", AnimValue(l.clip, "volume", local))*fadeAt(l.clip, local)*l.outerGain(at))
			}
		}
	}
	return out
}

// onsetNear 离 at 最近的开口时刻。
func onsetNear(p *Project, voices []*leaf, at int64) (int64, bool) {
	const around = 2 * Second
	from := at/peakStepUs*peakStepUs - around
	lv := voiceLevels(p, voices, from, int(2*around/peakStepUs))
	if lv == nil {
		return 0, false
	}
	sorted := slices.Clone(lv)
	sort.Float64s(sorted)
	top, floor := sorted[len(sorted)*95/100], sorted[len(sorted)/10]
	if top < voiceLevel {
		return 0, false
	}
	limit := math.Max(top*0.04, math.Min(floor*2.5, top*0.25)) // 底噪大的录音按底噪抬高
	quiet, loud := int(onsetQuietUs/peakStepUs), 16
	best, found := int64(0), false
	for i := quiet; i+loud < len(lv); i++ {
		t := from + int64(i)*peakStepUs
		if t < at-onsetLateUs || t > at+onsetEarlyUs || lv[i] <= limit {
			continue
		}
		before, after, strong := 0, 0, 0.0
		for k := i - quiet; k < i; k++ {
			if lv[k] > limit {
				before++
			}
		}
		for k := i; k < i+loud; k++ {
			if lv[k] > limit {
				after++
			}
			strong = math.Max(strong, lv[k])
		}
		if before > 0 || after < loud*3/4 || strong < top*0.12 { // 一声轻响、喘气不算
			continue
		}
		if !found || abs64(t-at) < abs64(best-at) {
			best, found = t, true
		}
	}
	return best, found
}

// leadCues 把晚于开口的字幕提前，前一条让出位置；不会压到轨道上原有的字幕 old。each 的下标按时间先后。返回提前了几条。
func leadCues(p *Project, old []*Clip, n int, get func(int) (start, dur int64), set func(i int, start, dur int64)) int {
	moved, voices := 0, leaves(p)
	for i := 0; i < n; i++ {
		start, dur := get(i)
		on, ok := onsetNear(p, voices, start)
		if !ok {
			continue
		}
		fps := max(1, p.FPS)
		to := max(0, frameUs(int64(math.Floor(float64(max(0, on-onsetLeadUs))*float64(fps)/1e6+1e-6)), fps))
		for _, c := range old {
			if c.StartUs < start && c.EndUs() > to {
				to = c.EndUs()
			}
		}
		if to >= start {
			continue
		}
		if i > 0 {
			ps, pd := get(i - 1)
			if ps+pd > to {
				if to-ps < captionMinUs { // 前一条太短，让不出来
					if to = ps + pd; to >= start {
						continue
					}
				} else {
					set(i-1, ps, to-ps)
				}
			}
		}
		set(i, to, dur+start-to)
		moved++
	}
	return moved
}

// ---------- 整体提前 / 延后 ----------

// opShiftCaptions 把字幕整体提前（负数）或延后：选中的几条，或整条轨道。互相之间的间隔不变。
func opShiftCaptions(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipIDs []string `json:"clipIds"`
		TrackID string   `json:"trackId"`
		DeltaUs int64    `json:"deltaUs"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.DeltaUs == 0 {
		return nil, errors.New("请填写要提前或延后多少")
	}
	if len(a.ClipIDs) == 0 && a.TrackID == "" {
		return nil, errors.New("请选择字幕，或指定字幕轨")
	}
	res := &OpResult{}
	left := int64(math.MaxInt64)
	type group struct {
		t     *Track
		clips []*Clip
	}
	var groups []group
	for _, t := range p.Tracks {
		if t.Kind != TrackText {
			continue
		}
		g := group{t: t}
		for _, c := range t.Clips {
			if (c.Kind == "caption" || c.Kind == "text") && (t.ID == a.TrackID && len(a.ClipIDs) == 0 || slices.Contains(a.ClipIDs, c.ID)) {
				g.clips = append(g.clips, c)
				left = min(left, c.StartUs)
			}
		}
		if len(g.clips) == 0 {
			continue
		}
		if t.Locked {
			return nil, errors.New("字幕轨已锁定，请先解锁")
		}
		groups = append(groups, g)
	}
	if len(groups) == 0 {
		return nil, errors.New("没有找到字幕")
	}
	delta := max(a.DeltaUs, -left)
	if delta == 0 {
		return nil, errors.New("第一条已经在开头，不能再提前")
	}
	for _, g := range groups {
		mine := map[*Clip]bool{}
		for _, c := range g.clips {
			mine[c] = true
			c.StartUs += delta
			res.ClipIDs = append(res.ClipIDs, c.ID)
		}
		sortClips(g.t)
		for i := 1; i < len(g.t.Clips); i++ { // 只移一部分时，和没移的那条挤在一起就截短前一条
			x, y := g.t.Clips[i-1], g.t.Clips[i]
			if mine[x] == mine[y] || x.EndUs() <= y.StartUs {
				continue
			}
			if y.StartUs-x.StartUs < captionMinUs {
				return nil, errors.New("会和旁边没选的字幕叠在一起，请少移一点，或把它们一起选上")
			}
			x.DurationUs = y.StartUs - x.StartUs
		}
	}
	res.TrackID, res.AtUs = groups[0].t.ID, groups[0].clips[0].StartUs
	return res, nil
}
