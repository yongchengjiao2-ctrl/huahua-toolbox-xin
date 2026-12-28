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

// leaf 一段真正引用素材的视频或声音，可能在好几层复合片段里面。path 是外面套着的复合片段，自外向内。
// [a,b) 是它在最外层时间线上露出来的范围。
type leaf struct {
	track  *Track
	clip   *Clip
	path   []compoundStep
	a, b   int64
	locked bool // 自己或外面哪一层的轨道锁定了
	silent bool // 哪一层静音、隐藏，或音量是 0
	solo   bool // 被别的轨道的独奏压住了
}

// inner 最外层时间 at 对应到这一段所在那条时间线的时间。
func (l *leaf) inner(at int64) int64 {
	for _, s := range l.path {
		at = int64(math.Round(srcAt(s.clip, float64(at-s.clip.StartUs))))
	}
	return at
}

// local 最外层时间 at 对应到片段内的时间；source 对应到素材里的时间。
func (l *leaf) local(at int64) int64    { return l.inner(at) - l.clip.StartUs }
func (l *leaf) source(at int64) float64 { return srcAt(l.clip, float64(l.local(at))) }
func (l *leaf) outerGain(at int64) float64 {
	g := 1.0
	for _, s := range l.path {
		local := at - s.clip.StartUs
		g *= clampProp("volume", AnimValue(s.clip, "volume", local)) * fadeAt(s.clip, local)
		at = int64(math.Round(srcAt(s.clip, float64(local))))
	}
	return g
}

// backward 最终是不是往回放：每一层倒放翻一次。
func (l *leaf) backward() bool {
	back := l.clip.Reversed
	for _, s := range l.path {
		back = back != s.clip.Reversed
	}
	return back
}

// leaves 草稿里全部视频和声音片段，连同复合片段里面的。
func leaves(p *Project) []*leaf {
	var out []*leaf
	var walk func(tracks []*Track, up leaf)
	walk = func(tracks []*Track, up leaf) {
		solo := slices.ContainsFunc(tracks, func(t *Track) bool { return t.Solo && (t.Kind == TrackAudio || t.Kind == TrackVideo) })
		for _, t := range tracks {
			if t.Kind != TrackVideo && t.Kind != TrackAudio {
				continue
			}
			for _, c := range t.Clips {
				l := leaf{track: t, clip: c, path: up.path, locked: up.locked || t.Locked, solo: up.solo || solo && !t.Solo,
					silent: up.silent || t.Muted || t.Kind == TrackVideo && t.Hidden || !audible(c), a: c.StartUs, b: c.EndUs()}
				if len(up.path) > 0 {
					l.a, l.b = outerSpan(up, c)
				}
				if l.b <= l.a {
					continue
				}
				if c.Kind == "compound" && c.Compound != nil {
					l.path = append(slices.Clone(up.path), compoundStep{t, c})
					walk(c.Compound.Tracks, l)
				} else if c.MediaID != "" && (c.Kind == "video" || c.Kind == "audio") {
					out = append(out, &l)
				}
			}
		}
	}
	walk(p.Tracks, leaf{})
	return out
}

// outerSpan 复合片段里面的 c 在最外层露出来的范围。里外的时间只会单向走，用二分找两头。
func outerSpan(up leaf, c *Clip) (int64, int64) {
	at := func(v int64) int64 { return up.inner(v) }
	back := at(up.b-1) < at(up.a)
	// first 最早的一刻，里面的时间已经走到 v
	first := func(v int64) int64 {
		lo, hi := up.a, up.b
		for lo < hi {
			mid := lo + (hi-lo)/2
			if x := at(mid); !back && x >= v || back && x < v {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		return lo
	}
	if back {
		return first(c.EndUs()), first(c.StartUs)
	}
	return first(c.StartUs), first(c.EndUs())
}

// echoSpan 视频片段 video 在 [a,b)（相对片段起点）和声音片段 audio 重复。
type echoSpan struct {
	video, audio *Clip
	locked       bool
	a, b         int64
}

func (s echoSpan) key() string { return s.video.ID + "|" + s.audio.ID }

// echoes 全部重复的地方，不看独奏（独奏只是暂时听一条）。复合片段里面的、里外之间的都算。
func echoes(p *Project) []echoSpan {
	sounds, videos := map[string][]*leaf{}, []*leaf{}
	for _, l := range leaves(p) {
		if l.silent || l.clip.Voice != "" || slices.ContainsFunc(l.path, func(s compoundStep) bool { return s.clip.Voice != "" }) {
			continue
		}
		if l.clip.Kind == "audio" && l.track.Kind == TrackAudio && l.clip.SFXMeta == nil {
			sounds[l.clip.MediaID] = append(sounds[l.clip.MediaID], l)
		}
		if l.clip.Kind == "video" && l.track.Kind == TrackVideo {
			videos = append(videos, l)
		}
	}
	if len(sounds) == 0 {
		return nil
	}
	for _, list := range sounds {
		slices.SortFunc(list, func(a, b *leaf) int { return cmp.Compare(a.a, b.a) })
	}
	var out []echoSpan
	for _, v := range videos {
		list := sounds[v.clip.MediaID]
		if m := p.FindMedia(v.clip.MediaID); len(list) == 0 || m == nil || !m.HasAudio {
			continue
		}
		for _, s := range list {
			if s.a >= v.b {
				break
			}
			a, b := max(v.a, s.a), min(v.b, s.b)
			if b-a < echoMin || v.backward() != s.backward() || !sameMoment(v, s, a) || !sameMoment(v, s, (a+b)/2) || !sameMoment(v, s, b) {
				continue
			}
			la, lb := v.local(a), v.local(b)
			if la > lb {
				la, lb = lb, la
			}
			la, lb = max(0, la), min(v.clip.DurationUs, lb)
			if soundingUs(v.clip, la, lb) >= echoMin {
				out = append(out, echoSpan{v.clip, s.clip, v.locked, la, lb})
			}
		}
	}
	return out
}

// sameMoment 时间线 at 处，两份播到的是不是素材的同一处。
func sameMoment(a, b *leaf, at int64) bool { return math.Abs(a.source(at)-b.source(at)) <= echoSlack }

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
		if s.locked {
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
	if op.Type == "fix_echoes" { // 里外一起看，在复合片段里面点也一样
		return opFixEchoes(p, op.Args)
	}
	if !placesSound(op) {
		return apply(p, op)
	}
	had := map[string]bool{}
	for _, s := range echoes(p) {
		had[s.key()] = true
	}
	copied, old := op.Type == "paste_clips" || op.Type == "duplicate_clip", map[string]bool{}
	if copied {
		p.eachClip(func(_ *Track, c *Clip) { old[c.ID] = true })
	}
	res, err := apply(p, op)
	if err != nil {
		return res, err
	}
	fresh := slices.DeleteFunc(echoes(p), func(s echoSpan) bool {
		return had[s.key()] || copied && !old[s.video.ID] && !old[s.audio.ID] // 原来就有意叠着的，复制出来还是那样
	})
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
	// SoundOverlaps：声音设计的完整音轨和分轨同时开着，见 sound_place.go
	SoundOverlaps []SoundOverlap `json:"soundOverlaps"`
}

func echoReport(p *Project) EchoReport {
	r := EchoReport{Rev: p.Rev, ClipIDs: []string{}, SoundOverlaps: soundOverlaps(p)}
	for _, s := range echoes(p) {
		if !slices.Contains(r.ClipIDs, s.video.ID) {
			r.ClipIDs = append(r.ClipIDs, s.video.ID)
			if s.locked {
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
	if t, _, c := p.FindClip(done[0].ID); c != nil {
		res.TrackID, res.AtUs = t.ID, c.StartUs
	} else if t, c := p.hostOf(done[0].ID); c != nil {
		res.TrackID, res.AtUs = t.ID, c.StartUs
	}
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
	// f 的 host 是它在最外层的哪一段（自己就在最外层时是它自己）
	each := func(p *Project, f func(host *Track, top, c *Clip)) {
		for _, t := range p.Tracks {
			for _, top := range t.Clips {
				eachClipIn([]*Track{{Clips: []*Clip{top}}}, func(_ *Track, c *Clip) {
					if c.MediaID != "" && (c.Kind == "video" || c.Kind == "audio") {
						f(t, top, c)
					}
				})
			}
		}
	}
	each(p, func(_ *Track, _, c *Clip) { old[c.ID] = sound{c.Volume, len(c.Keyframes), c.Reversed} })
	return func(after *Project, r *OpResult) footprint {
		f := next(after, r)
		mine := map[string]bool{} // 这一步动过的素材
		touched := map[string]bool{}
		for _, id := range r.ClipIDs {
			touched[id] = true
		}
		each(after, func(_ *Track, top, c *Clip) {
			if touched[top.ID] || touched[c.ID] {
				mine[c.MediaID] = true
			}
		})
		each(after, func(t *Track, top, c *Clip) {
			was, known := old[c.ID]
			if known && was != (sound{c.Volume, len(c.Keyframes), c.Reversed}) {
				f.add(accessWrite, clipRes(top.ID), geoRes(t.ID))
			} else if mine[c.MediaID] && !touched[top.ID] {
				f.add(accessRead, clipRes(top.ID), geoRes(t.ID))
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
				c.StartUs >= was.StartUs-echoSlack && c.EndUs() <= was.EndUs()+echoSlack && sameMoment(&leaf{clip: was}, &leaf{clip: c}, c.StartUs) && sameMoment(&leaf{clip: was}, &leaf{clip: c}, c.EndUs()) {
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
