package cut

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// 把声音写进时间线：建轨、换版本、调原声、改类别。都在一份工程副本上改，提交时是一个撤销步骤。

// editSound 在锁内改一份副本并提交。expected 有值时先核对版本。
func (e *Engine) editSound(projectID, label string, expected *int64, change func(*Project) (*OpResult, error)) (*Project, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.projects[projectID]
	if p == nil {
		return nil, errSoundGone
	}
	if err := e.planBusyLocked(projectID); err != nil {
		return nil, err
	}
	if expected != nil && p.Rev != *expected {
		return nil, &RevisionConflict{Rev: p.Rev}
	}
	before := snapshot(p)
	work := restore(before)
	res, err := change(work)
	if err != nil || res == nil {
		return cloneProject(p), err
	}
	out, _, err := e.commitOperations(p, work, before, Actor{Kind: "ui", Name: "声音设计"}, label, []Op{{Type: "sound_design"}}, []*OpResult{res}, true)
	return out, err
}

var errSoundGone = soundErr("project_gone", "草稿已删除")

type soundPiece struct {
	t   *Track
	c   *Clip
	top bool // 在最外层；复合片段里面的只换内容，不挪轨道
}

func (p *Project) soundPieces(design string) []soundPiece {
	var out []soundPiece
	p.eachClip(func(t *Track, c *Clip) {
		if c.SoundDesign != nil && c.SoundDesign.DesignID == design {
			out = append(out, soundPiece{t, c, p.FindTrack(t.ID) == t})
		}
	})
	return out
}

// soundBaseUs 这个设计现在从哪里开始（按没有裁剪过的开头算）。几条被挪到不同位置时，以完整音轨为准，没有就看多数。
func soundBaseUs(d *SoundDesign, pieces []soundPiece) int64 {
	votes := map[int64]int{}
	best, lead := d.StartUs, false
	for _, x := range pieces {
		if !x.top {
			continue
		}
		at := x.c.StartUs - int64(math.Round(float64(x.c.InUs)/constSpeed(x.c)))
		if x.c.SoundDesign.Kind == soundFull && !lead {
			best, lead = at, true
		}
		votes[at]++
		if !lead && (votes[at] > votes[best] || votes[at] == votes[best] && at < best) {
			best = at
		}
	}
	return best
}

// sameSoundSpot 新选区是不是就是这个设计的选区。
func (p *Project) sameSoundSpot(d *SoundDesign, pick soundPick) bool {
	const slack = 50_000
	if d.Action != pick.Action || d.Action == "split" && d.Source != pick.ClipID {
		return false
	}
	near := func(a, b int64) bool { return max(a, b)-min(a, b) <= slack }
	return near(soundBaseUs(d, p.soundPieces(d.ID)), pick.StartUs) && near(d.DurationUs, pick.dur())
}

// soundMutedByDefault：完整音轨、只生成一类时的那一条默认播放，分轨和拆出来的默认静音。
func soundMutedByDefault(action string, full bool, kind string) bool {
	return action == "split" || full && kind != soundFull
}

// soundTrack 找一条同类、空着、静音状态也对的轨道，没有就在 after 后面新建，保证从上到下的顺序。
func soundTrack(p *Project, kind string, muted bool, start, dur int64, after *Track) *Track {
	from := 0
	if after != nil {
		from = slices.Index(p.Tracks, after) + 1
	}
	for _, t := range p.Tracks[from:] {
		if t.SoundKind == kind && t.Kind == TrackAudio && !t.Locked && !t.Hidden && !t.Solo && t.VolumeDB == 0 && t.Muted == muted && !overlaps(t, start, dur, "") {
			return t
		}
	}
	t := addTrack(p, TrackAudio, soundTitles[kind])
	t.SoundKind, t.AudioRole, t.Muted = kind, soundRole(kind), muted
	if after != nil {
		p.Tracks = slices.Insert(p.Tracks[:len(p.Tracks)-1], from, t)
	}
	return t
}

// keepSoundTrack 声音设计的片段挪到新轨道时，类别和静音一起带过去：静音的分轨不能一挪就响。
func keepSoundTrack(dst, src *Track) {
	if src.SoundKind != "" {
		dst.SoundKind, dst.Muted, dst.Name = src.SoundKind, src.Muted, src.Name
	}
}

// dropEmptySound 声音设计自己建的轨道空了就收掉。
func dropEmptySound(p *Project, touched map[*Track]bool) {
	p.Tracks = slices.DeleteFunc(p.Tracks, func(t *Track) bool {
		return touched[t] && len(t.Clips) == 0 && t.SoundKind != "" && !t.Locked && !t.Main
	})
}

func newSoundClip(d *SoundDesign, v *SoundVersion, take SoundTake, start int64) *Clip {
	return &Clip{ID: newID("c"), Kind: "audio", Name: soundTitles[take.Kind], MediaID: take.MediaID, StartUs: start, DurationUs: take.DurationUs,
		Speed: 1, Volume: take.Volume, Transform: defaultTransform(), SoundDesign: &SoundMark{d.ID, v.Version, take.Kind}}
}

// placeSound 把 clips 按完整音轨、五类的顺序放好，返回放进去的片段。
func placeSound(p *Project, d *SoundDesign, v *SoundVersion, clips []*Clip) *OpResult {
	slices.SortStableFunc(clips, func(a, b *Clip) int { return soundRank(a.SoundDesign.Kind) - soundRank(b.SoundDesign.Kind) })
	res := &OpResult{}
	var last *Track
	for _, c := range clips {
		kind := c.SoundDesign.Kind
		t := soundTrack(p, kind, soundMutedByDefault(d.Action, v.hasFull(), kind), c.StartUs, c.DurationUs, last)
		t.Clips = append(t.Clips, c)
		sortClips(t)
		last = t
		res.ClipIDs = append(res.ClipIDs, c.ID)
		if res.TrackID == "" {
			res.TrackID, res.AtUs = t.ID, c.StartUs
		}
	}
	return res
}

// duckUnderVoices 时间线上这一处还有对白时，让新声音给它让位。只认指定的轨道，分轨之间不会互相压。
func duckUnderVoices(p *Project, clips []*Clip, start, end int64) {
	var ids []string
	for _, t := range p.Tracks {
		if slices.ContainsFunc(t.Clips, func(c *Clip) bool {
			if c.SoundDesign != nil || c.StartUs >= end || c.EndUs() <= start || trackSilent(p, t) || !audible(c) || !isVoice(p, t, c) {
				return false
			}
			m := p.FindMedia(c.MediaID)
			return c.Compound != nil || m != nil && (m.HasAudio || m.Kind == "audio")
		}) {
			ids = append(ids, t.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	for _, c := range clips {
		if c.SoundDesign.Kind != "voice" {
			c.DuckDB, c.DuckUnder = soundDuckDB, slices.Clone(ids)
		}
	}
}

// writeSound 写入一版。工程里已有这个设计的上一版时，换掉同一批轨道上的内容。
// replace 为真时声音留在它现在的位置，start 只记作这一版看的是哪段画面。
func writeSound(p *Project, d *SoundDesign, v *SoundVersion, start int64, original string, replace bool) (*OpResult, string, error) {
	have := p.soundDesign(d.ID)
	if have == nil {
		p.SoundDesigns = append(p.SoundDesigns, d)
		have = d
	}
	if have.version(v.Version) != nil {
		return nil, "", nil // 写过了
	}
	pieces := p.soundPieces(have.ID)
	base := soundBaseUs(have, pieces)
	moved, at, note := int64(0), start, ""
	if replace {
		at = base
	} else if len(pieces) > 0 && max(base, have.StartUs)-min(base, have.StartUs) <= 50_000 {
		moved = start - base // 用户没有单独挪过，画面挪了就跟着
	}
	have.Versions = append(have.Versions, v)
	slices.SortFunc(have.Versions, func(a, b *SoundVersion) int { return a.Version - b.Version })
	var res *OpResult
	var err error
	if len(pieces) > 0 {
		var dropped []string
		for _, t := range v.Tracks { // 这一版要了，但那一条之前被用户删掉了
			had := slices.ContainsFunc(have.Versions, func(o *SoundVersion) bool {
				return o != v && o.Version == have.Current && slices.ContainsFunc(o.Tracks, func(x SoundTake) bool { return x.Kind == t.Kind })
			})
			if had && !slices.ContainsFunc(pieces, func(x soundPiece) bool { return x.c.SoundDesign.Kind == t.Kind }) {
				dropped = append(dropped, t.Kind)
			}
		}
		if res, note, err = switchSound(p, have, v.Version, moved); err != nil {
			return nil, "", err
		}
		if len(dropped) > 0 {
			note = joinNotes(note, kindTitles(dropped)+"之前从时间线上删掉了，这次没有放回去，在素材库的「声音设计」里")
		}
	} else {
		var clips []*Clip
		for _, take := range v.Tracks {
			clips = append(clips, newSoundClip(have, v, take, start))
		}
		if d.Action == "split" {
			inheritSource(p, d, clips, start)
		} else {
			// 先按调低以后的原声判断：静音掉的不算对白
			defer func() { duckUnderVoices(p, clips, start, start+d.DurationUs) }()
		}
		res = placeSound(p, have, v, clips)
	}
	if moved != 0 || len(pieces) == 0 || replace {
		have.StartUs = start
	}
	have.DurationUs, have.Current = d.DurationUs, v.Version
	if original != "" && (have.Original != original || replace) { // 声音挪过：原声也改成在它现在的位置调
		restoreOriginals(p, have)
		var locked int
		have.Original = original
		have.Originals, locked = lowerOriginals(p, at, at+d.DurationUs, original)
		if locked > 0 {
			note = joinNotes(note, fmt.Sprintf("%d 段原声在锁定的轨道上，没有调整", locked))
		}
	}
	return res, note, nil
}

func joinNotes(list ...string) string {
	return strings.Join(slices.DeleteFunc(list, func(s string) bool { return s == "" }), "；")
}

var errSoundLocked = soundErr("locked", "声音所在的轨道已锁定，请先解锁")

// switchSound 把时间线上的内容换成第 n 版。位置、裁剪、淡入淡出不动，用户调过的音量按比例带过去；
// 用户删掉的分轨不会又冒出来。shift 是整体挪动多少。
func switchSound(p *Project, d *SoundDesign, n int, shift int64) (*OpResult, string, error) {
	v := d.version(n)
	if v == nil {
		return nil, "", soundErr("no_version", "没有这一版")
	}
	pieces := p.soundPieces(d.ID)
	if len(pieces) == 0 {
		return nil, "", soundErr("not_placed", "时间线上已经没有这组声音了")
	}
	base := soundBaseUs(d, pieces) + shift
	used, onTrack, touched := map[int]bool{}, map[string]int{}, map[*Track]bool{}
	had, wasFull := map[string]bool{}, false
	duck := 0.0
	var under []string
	// 同一素材的几段（用户切开过）换成同一条
	pick := func(kind, media string) int {
		if i, ok := onTrack[kind+"|"+media]; ok {
			return i
		}
		i := slices.IndexFunc(v.Tracks, func(t SoundTake) bool { return t.Kind == kind && !used[soundTakeIndex(v, t)] })
		if i >= 0 {
			used[i] = true
		}
		onTrack[kind+"|"+media] = i
		return i
	}
	res := &OpResult{}
	var note, gone, short []string
	tight, remixed := false, false
	var again []*Clip
	seen := map[int]bool{}
	for _, x := range pieces {
		if x.t.Locked {
			return nil, "", errSoundLocked
		}
		mark := x.c.SoundDesign
		if old := d.version(mark.Version); old != nil && !seen[mark.Version] {
			seen[mark.Version], wasFull = true, wasFull || old.hasFull()
			for _, t := range old.Tracks {
				had[t.Kind] = true
			}
		}
		if mark.Kind != "voice" && x.c.DuckDB < 0 {
			duck, under = x.c.DuckDB, x.c.DuckUnder
		}
	}
	reseat := wasFull != v.hasFull() || shift != 0
	for _, x := range pieces {
		c, mark := x.c, x.c.SoundDesign
		i := pick(mark.Kind, c.MediaID)
		if i < 0 || reseat && x.top {
			x.t.Clips = slices.DeleteFunc(x.t.Clips, func(o *Clip) bool { return o == c })
			touched[x.t] = true
			if i < 0 {
				gone = append(gone, mark.Kind)
				continue
			}
			remixed = remixed || wasFull != v.hasFull()
			c.StartUs = max(0, c.StartUs+shift)
			again = append(again, c)
		}
		take := v.Tracks[i]
		k, old := 1.0, oldTake(d, mark, c.MediaID)
		if old != nil && old.Volume > 0 {
			k = take.Volume / old.Volume
		}
		c.Volume = clampProp("volume", c.Volume*k)
		for i := range c.Keyframes {
			if c.Keyframes[i].Property == "volume" {
				c.Keyframes[i].Value = clampProp("volume", c.Keyframes[i].Value*k)
			}
		}
		c.MediaID = take.MediaID
		if room := take.DurationUs - c.InUs; room < sourceSpan(c) {
			if c.DurationUs = int64(float64(room) / constSpeed(c)); c.DurationUs < 1000 { // 新一版比这段的开头还短
				short = append(short, mark.Kind)
				x.t.Clips = slices.DeleteFunc(x.t.Clips, func(o *Clip) bool { return o == c })
				again = slices.DeleteFunc(again, func(o *Clip) bool { return o == c })
				touched[x.t] = true
				continue
			}
			c.FadeOutUs = min(c.FadeOutUs, c.DurationUs-min(c.FadeInUs, c.DurationUs))
		} else if old != nil && take.DurationUs > old.DurationUs+1000 && c.InUs+sourceSpan(c) >= old.DurationUs-1000 && c.Ramp == nil && !c.Reversed {
			full := int64(float64(room) / constSpeed(c)) // 结尾没裁过：新一版更长就跟着放长
			if slices.Contains(x.t.Clips, c) && overlaps(x.t, c.StartUs, full, c.ID) {
				tight = true
			} else {
				c.DurationUs = full
			}
		}
		c.SoundDesign = &SoundMark{d.ID, v.Version, take.Kind}
		res.ClipIDs = append(res.ClipIDs, c.ID)
		if res.TrackID == "" {
			res.TrackID, res.AtUs = x.t.ID, c.StartUs
		}
	}
	for i, take := range v.Tracks {
		if !used[i] && !had[take.Kind] {
			c := newSoundClip(d, v, take, max(0, base))
			if duck < 0 && take.Kind != "voice" {
				c.DuckDB, c.DuckUnder = duck, slices.Clone(under)
			}
			again = append(again, c)
		}
	}
	if len(again) > 0 {
		at := placeSound(p, d, v, again)
		for _, id := range at.ClipIDs {
			if !slices.Contains(res.ClipIDs, id) {
				res.ClipIDs = append(res.ClipIDs, id)
			}
		}
		res.TrackID, res.AtUs = at.TrackID, at.AtUs
	}
	dropEmptySound(p, touched)
	d.Current = n
	if len(gone) > 0 {
		note = append(note, "这一版没有"+kindTitles(gone)+"，已从时间线上拿掉")
	}
	if len(short) > 0 {
		note = append(note, kindTitles(short)+"留下的那一小段在新一版里没有内容，已拿掉")
	}
	if tight {
		note = append(note, "新一版更长，后面有别的声音挡着，结尾没有放全")
	}
	if remixed {
		note = append(note, "这一版的轨道组成变了，静音和所在轨道按默认重新放")
	}
	return res, joinNotes(note...), nil
}

func soundTakeIndex(v *SoundVersion, t SoundTake) int { return slices.Index(v.Tracks, t) }

func oldTake(d *SoundDesign, m *SoundMark, media string) *SoundTake {
	if v := d.version(m.Version); v != nil {
		for i := range v.Tracks {
			if v.Tracks[i].MediaID == media {
				return &v.Tracks[i]
			}
		}
	}
	return nil
}

// inheritSource 拆出来的分轨带上原片段的音量、淡入淡出：换着听时响度一样。
func inheritSource(p *Project, d *SoundDesign, clips []*Clip, start int64) {
	t, _, src := p.FindClip(d.Source)
	if src == nil || !audible(src) {
		return
	}
	gain := dbGain(t.VolumeDB)
	from := start - src.StartUs
	to := from + d.DurationUs
	for _, c := range clips {
		k := gain * c.Volume
		if keys := propKeys(src, "volume"); len(keys) > 0 {
			at := []int64{from, to}
			for _, b := range keyBreakpointsOf(src, "volume") {
				if b > from && b < to {
					at = append(at, b)
				}
			}
			slices.Sort(at)
			for _, a := range slices.Compact(at) {
				c.Keyframes = append(c.Keyframes, Keyframe{AtUs: a - from, Property: "volume", Value: clampProp("volume", clampProp("volume", AnimValue(src, "volume", a))*k)})
			}
		} else {
			c.Volume = clampProp("volume", src.Volume*k)
		}
		if from <= 0 {
			c.FadeInUs = min(src.FadeInUs, c.DurationUs)
		}
		if to >= src.DurationUs {
			c.FadeOutUs = min(src.FadeOutUs, c.DurationUs)
		}
	}
}

// ---------- 原声 ----------

// originalSound 视频自己的声音：画面片段带的，或分离到声音轨上的。配音、音乐、音效不算。
func originalSound(p *Project, t *Track, c *Clip) bool {
	if c.SoundDesign != nil || c.SFXMeta != nil || !audible(c) {
		return false
	}
	m := p.FindMedia(c.MediaID)
	if t.Kind == TrackVideo {
		return c.Compound != nil && c.Kind != "freeze" || c.Kind == "video" && m != nil && m.HasAudio
	}
	return t.Kind == TrackAudio && c.Kind == "audio" && m != nil && m.Kind == "video"
}

func soundOriginalMark(c *Clip) string { return sfxHash([]any{c.Volume, propKeys(c, "volume")}) }

// lowerOriginals 只改 [start, end) 里的原声：压低是不超过 −12 dB，静音是 0。
func lowerOriginals(p *Project, start, end int64, mode string) (list []soundOriginal, locked int) {
	top := map[string]float64{"low": dbGain(-12), "mute": 0}
	limit, ok := top[mode]
	if !ok {
		return nil, 0
	}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if !originalSound(p, t, c) || c.StartUs >= end || c.EndUs() <= start {
				continue
			}
			if t.Locked {
				locked++
				continue
			}
			o := soundOriginal{ClipID: c.ID, Volume: c.Volume, Keys: propKeys(c, "volume")}
			capSpan(c, start-c.StartUs, end-c.StartUs, limit)
			o.After = soundOriginalMark(c)
			list = append(list, o)
		}
	}
	return list, locked
}

// restoreOriginals 还原上一版调过的原声；用户后来自己改过的不动。
func restoreOriginals(p *Project, d *SoundDesign) {
	for _, o := range d.Originals {
		t, _, c := p.FindClip(o.ClipID)
		if c == nil || t.Locked || soundOriginalMark(c) != o.After {
			continue
		}
		c.Volume = o.Volume
		c.Keyframes = append(slices.DeleteFunc(slices.Clone(c.Keyframes), func(k Keyframe) bool { return k.Property == "volume" }), o.Keys...)
	}
	d.Originals = nil
}

// capSpan 让 [a,b)（相对片段起点）里的音量不超过 limit。渐变都放在选区里面，选区外一点不变。
func capSpan(c *Clip, a, b int64, limit float64) {
	a, b = max(0, a), min(c.DurationUs, b)
	old := propKeys(c, "volume")
	if a == 0 && b == c.DurationUs && len(old) == 0 {
		c.Volume = math.Min(c.Volume, limit)
		return
	}
	src := *c
	src.Keyframes = old
	level := func(at int64) float64 { return clampProp("volume", AnimValue(&src, "volume", at)) }
	at := []int64{0, c.DurationUs, a, b}
	ramp := min(int64(echoRamp), (b-a)/2)
	if a > 0 {
		at = append(at, a+ramp)
	}
	if b < c.DurationUs {
		at = append(at, b-ramp)
	}
	if len(old) > 0 {
		pts := keyBreakpoints(old)
		for i, q := range pts {
			x := int64(math.Round(q.t * 1e6))
			at = append(at, x-1, x, x+1) // 跳变两边都取到
			if i > 0 && (pts[i-1].v > limit) != (q.v > limit) && q.t > pts[i-1].t {
				f := (limit - pts[i-1].v) / (q.v - pts[i-1].v)
				at = append(at, int64(math.Round((pts[i-1].t+f*(q.t-pts[i-1].t))*1e6)))
			}
		}
	}
	slices.Sort(at)
	var keys []Keyframe
	for _, x := range slices.Compact(at) {
		if x < 0 || x > c.DurationUs {
			continue
		}
		v := level(x)
		if inA, inB := a == 0 || x >= a+ramp, b == c.DurationUs || x <= b-ramp; x >= a && x <= b && inA && inB {
			v = math.Min(v, limit)
		} else if x > a && x < b { // 渐变里只留两头的直线
			continue
		}
		keys = append(keys, Keyframe{AtUs: x, Property: "volume", Value: v})
	}
	// 直线上的点去掉，省得关键帧成片
	flat := func(p, q, r Keyframe) bool {
		want := p.Value + (r.Value-p.Value)*float64(q.AtUs-p.AtUs)/float64(r.AtUs-p.AtUs)
		return math.Abs(want-q.Value) < 1e-6
	}
	out := keys[:0:0]
	for i, k := range keys {
		if i > 0 && i < len(keys)-1 && flat(out[len(out)-1], k, keys[i+1]) {
			continue
		}
		out = append(out, k)
	}
	c.Keyframes = cleanKeys(append(slices.DeleteFunc(slices.Clone(c.Keyframes), func(k Keyframe) bool { return k.Property == "volume" }), out...))
}

// ---------- 改类别 ----------

func relabelSound(p *Project, clipID, kind string) (*OpResult, error) {
	if soundRank(kind) < 0 {
		return nil, soundErr("bad_kind", "没有这一类声音")
	}
	t, i, c := p.FindClip(clipID)
	if c == nil {
		return nil, soundErr("no_clip", "片段不存在")
	}
	if t.Kind != TrackAudio || c.Kind != "audio" {
		return nil, soundErr("bad_clip", "只能改声音片段的类别")
	}
	if t.Locked {
		return nil, soundErr("locked", "轨道已锁定，请先解锁")
	}
	if c.SoundDesign != nil && c.SoundDesign.Kind == soundFull {
		return nil, soundErr("bad_clip", "完整音轨包含所有声音，不能改类别")
	}
	if t.SoundKind == kind && (c.SoundDesign == nil || c.SoundDesign.Kind == kind) {
		return nil, nil
	}
	old := t.SoundKind
	if m := c.SoundDesign; m != nil {
		old = m.Kind
		if d := p.soundDesign(m.DesignID); d != nil {
			if v := d.version(m.Version); v != nil {
				for k := range v.Tracks {
					if v.Tracks[k].MediaID == c.MediaID {
						v.Tracks[k].Kind = kind
					}
				}
			}
		}
		for _, x := range p.soundPieces(m.DesignID) { // 切开的几段是同一条声音，一起改
			if x.c.MediaID == c.MediaID && x.t == t {
				x.c.SoundDesign = &SoundMark{m.DesignID, x.c.SoundDesign.Version, kind}
			}
		}
	}
	rename := func(x *Clip) {
		if x.Name == soundTitles[old] {
			x.Name = soundTitles[kind]
		}
	}
	same := func(x *Clip) bool {
		return x == c || c.SoundDesign != nil && x.SoundDesign != nil && x.SoundDesign.DesignID == c.SoundDesign.DesignID && x.MediaID == c.MediaID
	}
	if !slices.ContainsFunc(t.Clips, func(x *Clip) bool { return !same(x) }) {
		if t.Name == soundTitles[old] || t.SoundKind == "" {
			t.Name = soundTitles[kind]
		}
		t.SoundKind, t.AudioRole = kind, soundRole(kind)
		for _, x := range t.Clips {
			rename(x)
		}
		return &OpResult{ClipIDs: []string{c.ID}, TrackID: t.ID, AtUs: c.StartUs}, nil
	}
	_ = i
	var take []*Clip
	t.Clips = slices.DeleteFunc(t.Clips, func(x *Clip) bool {
		if same(x) {
			take = append(take, x)
			return true
		}
		return false
	})
	var dst *Track
	for _, x := range p.Tracks {
		if x != t && x.SoundKind == kind && x.Kind == TrackAudio && !x.Locked && !x.Hidden && x.Muted == t.Muted && x.Solo == t.Solo && x.VolumeDB == t.VolumeDB &&
			!slices.ContainsFunc(take, func(k *Clip) bool { return overlaps(x, k.StartUs, k.DurationUs, "") }) {
			dst = x
			break
		}
	}
	if dst == nil {
		dst = addTrack(p, TrackAudio, soundTitles[kind])
		dst.SoundKind, dst.AudioRole, dst.Muted, dst.Solo, dst.VolumeDB = kind, soundRole(kind), t.Muted, t.Solo, t.VolumeDB
		p.Tracks = slices.Insert(p.Tracks[:len(p.Tracks)-1], slices.Index(p.Tracks, t)+1, dst)
	}
	for _, x := range take {
		rename(x)
	}
	dst.Clips = append(dst.Clips, take...)
	sortClips(dst)
	return &OpResult{ClipIDs: []string{c.ID}, TrackID: dst.ID, AtUs: c.StartUs}, nil
}

// ---------- 同时响两遍的提示 ----------

func soundOverlaps(p *Project) []SoundOverlap {
	type group struct{ lead, stems []*leaf }
	groups := map[string]*group{}
	var ids []string
	get := func(id string) *group {
		if groups[id] == nil {
			groups[id] = &group{}
			ids = append(ids, id)
		}
		return groups[id]
	}
	sources := map[string][]string{} // 被拆分的片段 → 设计
	for _, d := range p.SoundDesigns {
		if d.Action == "split" && d.Source != "" {
			sources[d.Source] = append(sources[d.Source], d.ID)
		}
	}
	for _, l := range leaves(p) {
		if l.silent || l.solo {
			continue
		}
		if m := l.clip.SoundDesign; m != nil {
			g := get(m.DesignID)
			if m.Kind == soundFull {
				g.lead = append(g.lead, l)
			} else {
				g.stems = append(g.stems, l)
			}
			continue
		}
		for _, id := range append(slices.Clone(sources[l.clip.ID]), soundStepSources(sources, l)...) {
			get(id).lead = append(get(id).lead, l)
		}
	}
	out := []SoundOverlap{}
	for _, id := range ids {
		for _, lead := range groups[id].lead {
			o := SoundOverlap{DesignID: id, Source: lead.clip.ID, Text: "完整音轨和分轨同时开着，声音会响两遍，请只留一边"}
			if lead.clip.SoundDesign == nil {
				o.Text = "原声和拆出来的分轨同时开着，声音会响两遍，请只留一边"
				if n := len(lead.path); n > 0 {
					o.Source = lead.path[n-1].clip.ID
				}
			}
			for _, s := range groups[id].stems {
				if min(lead.b, s.b)-max(lead.a, s.a) >= echoMin && !slices.Contains(o.ClipIDs, s.clip.ID) {
					o.ClipIDs = append(o.ClipIDs, s.clip.ID)
					if !slices.Contains(o.TrackIDs, s.track.ID) {
						o.TrackIDs = append(o.TrackIDs, s.track.ID)
					}
				}
			}
			if len(o.ClipIDs) > 0 && !slices.ContainsFunc(out, func(x SoundOverlap) bool { return x.DesignID == id && x.Source == o.Source }) {
				out = append(out, o)
			}
		}
	}
	return out
}

func soundStepSources(sources map[string][]string, l *leaf) (out []string) {
	for _, s := range l.path {
		out = append(out, sources[s.clip.ID]...)
	}
	return out
}

func newSoundVersion(n int, kinds []string, partial bool, takes []SoundTake) *SoundVersion {
	return &SoundVersion{Version: n, Kinds: kinds, Partial: partial, Tracks: takes, CreatedAt: time.Now()}
}

var errNoBrowser = errors.New("打不开浏览器，请自己打开官网充值")
