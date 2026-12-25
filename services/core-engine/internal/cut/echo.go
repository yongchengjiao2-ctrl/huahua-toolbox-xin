package cut

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// 原声重复：视频自己带着声音，同一素材的同一段又单独放在声音轨上，两份会同时响，听起来每句话说两遍。
// 放上去的那一刻把视频这一份静音，和「分离原声」的结果一样。只认同一素材、同一时刻播到素材同一处的，
// 有意叠加的别的声音、错开的回声、变了声的都不算。
// 声音轨那份以后删掉或移走，视频仍然保持静音（和「分离原声」以后删掉声音一致），片段上有静音标记，可以随时打开。

const (
	echoSlack = 80_000  // 两份播到的素材位置最多差这么多，仍算同一段（约两帧）
	echoMin   = 100_000 // 同时响得比这短的不管
	echoRest  = 300_000 // 挖掉重复的部分以后，剩下的声音比这短就整段静音
	echoRamp  = 20_000  // 只静音一部分时，两头留一点渐变，避免爆音
)

// echoSpan 视频片段 video 在 [a,b)（相对片段起点）和声音片段 audio 重复。
type echoSpan struct {
	track        *Track
	video, audio *Clip
	a, b         int64
}

func (s echoSpan) key() string { return s.video.ID + "|" + s.audio.ID }

// echoes 全部重复的地方，不看独奏（独奏只是暂时听一条）。
func echoes(p *Project) []echoSpan {
	sounds := map[string][]*Clip{}
	for _, t := range p.Tracks {
		if t.Kind != TrackAudio || t.Muted {
			continue
		}
		for _, c := range t.Clips {
			if c.Kind == "audio" && c.SFXMeta == nil && c.Voice == "" && c.MediaID != "" && audible(c) {
				sounds[c.MediaID] = append(sounds[c.MediaID], c)
			}
		}
	}
	if len(sounds) == 0 {
		return nil
	}
	for _, list := range sounds {
		slices.SortFunc(list, func(a, b *Clip) int { return cmp.Compare(a.StartUs, b.StartUs) })
	}
	var out []echoSpan
	for _, t := range p.Tracks {
		if t.Kind != TrackVideo || t.Muted || t.Hidden {
			continue
		}
		for _, c := range t.Clips {
			if c.Kind != "video" || c.Voice != "" || len(sounds[c.MediaID]) == 0 || !audible(c) {
				continue
			}
			if m := p.FindMedia(c.MediaID); m == nil || !m.HasAudio {
				continue
			}
			for _, s := range sounds[c.MediaID] {
				if s.StartUs >= c.EndUs() {
					break
				}
				a, b := max(c.StartUs, s.StartUs), min(c.EndUs(), s.EndUs())
				if b-a < echoMin || !sameMoment(c, s, a) || !sameMoment(c, s, (a+b)/2) || !sameMoment(c, s, b) {
					continue
				}
				if a, b = a-c.StartUs, b-c.StartUs; soundingUs(c, a, b) >= echoMin {
					out = append(out, echoSpan{t, c, s, a, b})
				}
			}
		}
	}
	return out
}

// sameMoment 时间线 at 处，两份播到的是不是素材的同一处。
func sameMoment(a, b *Clip, at int64) bool {
	return a.Reversed == b.Reversed && math.Abs(srcAt(a, float64(at-a.StartUs))-srcAt(b, float64(at-b.StartUs))) <= echoSlack
}

// soundingUs 片段在 [a,b)（相对片段起点）里音量不为 0 的时长。
func soundingUs(c *Clip, a, b int64) int64 {
	keys := propKeys(c, "volume")
	if len(keys) == 0 {
		if c.Volume > 0 {
			return b - a
		}
		return 0
	}
	pts := keyBreakpoints(keys)
	pts = append([]bp{{math.Inf(-1), pts[0].v}}, append(pts, bp{math.Inf(1), pts[len(pts)-1].v})...)
	lo, hi, sum := float64(a)/1e6, float64(b)/1e6, 0.0
	for i := 0; i+1 < len(pts); i++ {
		if pts[i].v > 0 || pts[i+1].v > 0 {
			sum += math.Max(0, math.Min(hi, pts[i+1].t)-math.Max(lo, pts[i].t))
		}
	}
	return int64(math.Round(sum * 1e6))
}

// silence 整段静音，和分离原声以后的视频一样。
func silence(c *Clip) {
	c.Volume = 0
	c.Keyframes = slices.DeleteFunc(c.Keyframes, func(k Keyframe) bool { return k.Property == "volume" })
}

// silenceSpan 只静音 [a,b)（相对片段起点）：声音轨只盖住一部分时，其余地方的原声要留着。
func silenceSpan(c *Clip, a, b int64) {
	level := func(at int64) float64 { return clampProp("volume", AnimValue(c, "volume", at)) }
	var keys []Keyframe
	add := func(at int64, v float64) {
		if n := len(keys); n > 0 && at <= keys[n-1].AtUs { // 跳变：同一时刻的两个值错开 1 微秒
			at = keys[n-1].AtUs + 1
		}
		keys = append(keys, Keyframe{AtUs: at, Property: "volume", Value: v})
	}
	var own []bp
	if old := propKeys(c, "volume"); len(old) > 0 {
		own = keyBreakpoints(old) // 缓动先展开成折线，从中间断开后形状才不变
	}
	part := func(from, to int64) {
		for _, q := range own {
			if at := int64(math.Round(q.t * 1e6)); at > from && at < to {
				add(at, q.v)
			}
		}
	}
	if a > echoRamp {
		if len(own) == 0 || own[0].t > 0 {
			add(0, level(0))
		}
		part(-1, a-echoRamp)
		add(a-echoRamp, level(a-echoRamp))
	}
	add(max(0, a), 0)
	add(min(b, c.DurationUs), 0)
	if b+echoRamp < c.DurationUs {
		add(b+echoRamp, level(b+echoRamp))
		part(b+echoRamp, c.DurationUs+1)
	}
	silent := func(k Keyframe) bool { return k.Property == "volume" }
	c.Keyframes = cleanKeys(append(slices.DeleteFunc(slices.Clone(c.Keyframes), silent), keys...))
}

// muteEchoes 静音这些重复的部分。锁定的轨道不动，返回处理了几段视频、因锁定跳过几段。
func muteEchoes(list []echoSpan) (done []*Clip, locked int) {
	seen := map[*Clip]bool{}
	for _, s := range list {
		if s.track.Locked {
			if !seen[s.video] {
				locked++
			}
			seen[s.video] = true
			continue
		}
		if soundingUs(s.video, s.a, s.b) > 0 {
			silenceSpan(s.video, s.a, s.b)
		}
		if soundingUs(s.video, 0, s.video.DurationUs) < echoRest {
			silence(s.video)
		}
		if !seen[s.video] {
			done = append(done, s.video)
		}
		seen[s.video] = true
	}
	return done, locked
}

// placesSound：会让一段声音或画面落到新位置的操作。之后要看看有没有新出现的重复。
// 直接改音量不在内：用户把静音的视频重新打开，就按用户的来。
func placesSound(op Op) bool {
	switch op.Type {
	case "add_clip", "add_overlay", "place_music", "paste_clips", "duplicate_clip", "replace_clip", "move_clip", "move_clips", "trim_clip":
		return true
	case "set_clip":
		var a struct {
			Patch map[string]json.RawMessage `json:"patch"`
		}
		if json.Unmarshal(op.Args, &a) != nil {
			return false
		}
		timed := false
		for k := range a.Patch {
			switch strings.ToLower(k) {
			case "volume", "keyframes":
				return false
			case "speed", "ramp", "reversed":
				timed = true
			}
		}
		return timed
	}
	return false
}

// applyPlaced 执行一步并静音它新带来的重复。原来就有的重复不动，由界面提示、用户决定。
func applyPlaced(p *Project, op Op) (*OpResult, error) {
	if !placesSound(op) {
		return apply(p, op)
	}
	had := map[string]bool{}
	for _, s := range echoes(p) {
		had[s.key()] = true
	}
	res, err := apply(p, op)
	if err != nil {
		return res, err
	}
	fresh := slices.DeleteFunc(echoes(p), func(s echoSpan) bool { return had[s.key()] })
	if len(fresh) == 0 {
		return res, nil
	}
	done, locked := muteEchoes(fresh)
	var say []string
	if len(done) > 0 {
		say = append(say, "同一段原声已在声音轨上，视频自带的那份已静音")
	}
	if locked > 0 {
		say = append(say, "视频轨已锁定，原声会响两遍，解锁后可一键修好")
	}
	if res.Info != "" {
		say = append([]string{res.Info}, say...)
	}
	res.Info = strings.Join(say, "；")
	return res, nil
}

// EchoReport 给界面的提示：几段视频的原声重复，其中几段在锁定的轨道上。
type EchoReport struct {
	Rev     int64    `json:"rev"`
	ClipIDs []string `json:"clipIds"`
	Locked  int      `json:"locked"`
}

func echoReport(p *Project) EchoReport {
	r := EchoReport{Rev: p.Rev, ClipIDs: []string{}}
	for _, s := range echoes(p) {
		if !slices.Contains(r.ClipIDs, s.video.ID) {
			r.ClipIDs = append(r.ClipIDs, s.video.ID)
			if s.track.Locked {
				r.Locked++
			}
		}
	}
	return r
}

// opFixEchoes 一键修好已有的重复：保留声音轨那份，视频自带的静音。
func opFixEchoes(p *Project, raw json.RawMessage) (*OpResult, error) {
	a, err := decode[struct {
		ClipIDs []string `json:"clipIds"`
	}](raw)
	if err != nil {
		return nil, err
	}
	list := echoes(p)
	if len(a.ClipIDs) > 0 {
		list = slices.DeleteFunc(list, func(s echoSpan) bool { return !slices.Contains(a.ClipIDs, s.video.ID) })
	}
	if len(list) == 0 {
		return nil, errors.New("没有重复的原声")
	}
	done, locked := muteEchoes(list)
	if len(done) == 0 {
		return nil, errors.New("重复的视频在锁定的轨道上，请先解锁")
	}
	res := &OpResult{Info: fmt.Sprintf("已修好 %d 段重复的原声", len(done))}
	if locked > 0 {
		res.Info += fmt.Sprintf("，%d 段在锁定的轨道上，没有动", locked)
	}
	for _, c := range done {
		res.ClipIDs = append(res.ClipIDs, c.ID)
	}
	t, _, c := p.FindClip(done[0].ID)
	res.TrackID, res.AtUs = t.ID, c.StartUs
	return res, nil
}

// echoFootprint 补上静音原声牵涉到的对象：同一素材的画面和声音互相影响，不能打乱先后。
func echoFootprint(p *Project, op Op, next func(*Project, *OpResult) footprint) func(*Project, *OpResult) footprint {
	if !placesSound(op) {
		return next
	}
	type sound struct {
		vol  float64
		keys int
		back bool
	}
	old := map[string]sound{}
	each := func(p *Project, f func(*Track, *Clip)) {
		for _, t := range p.Tracks {
			for _, c := range t.Clips {
				if c.MediaID != "" && (c.Kind == "video" || c.Kind == "audio") {
					f(t, c)
				}
			}
		}
	}
	each(p, func(_ *Track, c *Clip) { old[c.ID] = sound{c.Volume, len(c.Keyframes), c.Reversed} })
	return func(after *Project, r *OpResult) footprint {
		f := next(after, r)
		mine := map[string]string{} // 这一步动过的素材 → 片段类型
		for _, id := range r.ClipIDs {
			if _, _, c := after.FindClip(id); c != nil && c.MediaID != "" {
				mine[c.MediaID] = c.Kind
			}
		}
		each(after, func(t *Track, c *Clip) {
			was, known := old[c.ID]
			if known && was != (sound{c.Volume, len(c.Keyframes), c.Reversed}) {
				f.add(accessWrite, clipRes(c.ID), geoRes(t.ID))
			} else if kind, same := mine[c.MediaID]; same && kind != c.Kind {
				f.add(accessRead, clipRes(c.ID), geoRes(t.ID))
			}
		})
		return f
	}
}

// turnDetached 视频倒放（或取消倒放）时，已经分离出去的原声跟着一起：每一段在视频范围里前后对调，再倒过来。
// 只动和视频对得上的那几段；声音伸到视频外面、轨道锁定、对调后会压到别的声音时不动，并说明。
func turnDetached(p *Project, was, now *Clip) string {
	if now.Kind != "video" || was.DurationUs != now.DurationUs {
		return ""
	}
	moved, stuck := 0, 0
	for _, t := range p.Tracks {
		if t.Kind != TrackAudio {
			continue
		}
		mine := map[*Clip]bool{}
		for _, c := range t.Clips {
			if c.Kind == "audio" && c.MediaID == was.MediaID && c.Reversed == was.Reversed && c.SFXMeta == nil &&
				c.StartUs >= was.StartUs-echoSlack && c.EndUs() <= was.EndUs()+echoSlack && sameMoment(was, c, c.StartUs) && sameMoment(was, c, c.EndUs()) {
				mine[c] = true
			}
		}
		if len(mine) == 0 {
			continue
		}
		to := map[*Clip]int64{}
		free := !t.Locked
		for c := range mine {
			to[c] = max(0, was.StartUs+was.EndUs()-c.EndUs())
			for _, o := range t.Clips {
				if !mine[o] && to[c] < o.EndUs() && o.StartUs < to[c]+c.DurationUs {
					free = false
				}
			}
		}
		if !free {
			stuck += len(mine)
			continue
		}
		for c, at := range to {
			c.StartUs, c.Reversed = at, now.Reversed
			moved++
		}
		sortClips(t)
	}
	switch {
	case stuck > 0:
		return "分离出去的原声没有跟着倒放：声音轨已锁定，或位置被别的声音占着"
	case moved > 0:
		return "分离出去的原声已跟着一起倒放"
	}
	return ""
}
