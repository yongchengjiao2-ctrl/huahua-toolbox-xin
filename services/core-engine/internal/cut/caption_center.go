package cut

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// 字幕水平居中。除了用户自己在界面上挪，别的入口写入和修改字幕时左右位置都不生效，见 centred。
// 哪些算字幕，和界面 lib/captions.ts 是同一套规则。

// captionOff：离中线超过这么多（相对半个画面宽）才算不在中间，取整误差不算。
const captionOff = 0.003

var captionTrackName = regexp.MustCompile(`(?i)字幕|caption|subtitle|英文|中文|english|chinese|^(en|eng|zh|cn|中|英)$`)

// subtitlesIn 一条轨道上的字幕。外接工具用 add_text 一句句写成的字幕也算：轨道名字看得出是字幕，
// 或者一条轨道上有好些句、多数排在画面下方。混在字幕轨里的标题、贴纸不算。
func subtitlesIn(t *Track) []*Clip {
	if t.Kind != TrackText {
		return nil
	}
	var own, words []*Clip
	low := 0
	for _, c := range t.Clips {
		switch {
		case c.Kind == "caption":
			own = append(own, c)
		case c.Kind == "text" && c.Name != "贴纸":
			words = append(words, c)
			if c.Transform.Y < -0.3 {
				low++
			}
		}
	}
	if len(own) > 0 {
		return own
	}
	if captionTrackName.MatchString(strings.TrimSpace(t.Name)) || len(words) >= 8 && low*5 >= len(words)*4 {
		return words
	}
	return nil
}

// keptText 改字幕左右位置没有生效时的说明。
const keptText = "字幕保持居中，左右位置没有改"

// fadedText 左右滑动的动画换掉以后的说明。
const fadedText = "字幕从中间出现，左右滑动的动画换成了淡入淡出"

// captionSide 一句字幕和左右位置有关的内容。
type captionSide struct {
	x     float64
	align string
	keys  []Keyframe // 只有 x 的
	anim  ClipAnim
}

func sideOf(c *Clip) captionSide {
	v := captionSide{x: c.Transform.X}
	if c.Style != nil {
		v.align = c.Style.Align
	}
	if c.Anim != nil {
		v.anim = *c.Anim
	}
	for _, k := range c.Keyframes {
		if k.Property == "x" {
			v.keys = append(v.keys, k)
		}
	}
	return v
}

func (v captionSide) put(c *Clip) {
	c.Transform.X = v.x
	if c.Style != nil {
		c.Style.Align = v.align
	}
	keys := slices.DeleteFunc(slices.Clone(c.Keyframes), func(k Keyframe) bool { return k.Property == "x" })
	if keys = append(keys, v.keys...); len(keys) > 0 {
		c.Keyframes = cleanKeys(keys)
	} else {
		c.Keyframes = nil
	}
}

// noSlide 这次新加的左右滑入、滑出换成淡入、淡出，镜头左移、右移换成两头淡入淡出；原来就有的不动。返回换了没有。
func noSlide(c *Clip, was ClipAnim) bool {
	a := c.Anim
	if a == nil {
		return false
	}
	slide := func(kind, old string) bool { return kind != old && (kind == "slide_left" || kind == "slide_right") }
	done := false
	if a.Combo != was.Combo && (a.Combo == "pan_left" || a.Combo == "pan_right") {
		d := min(Second/2, c.DurationUs/3)
		*a, done = ClipAnim{In: "fade_in", InUs: d, Out: "fade_out", OutUs: d}, true
	}
	if slide(a.In, was.In) {
		a.In, done = "fade_in", true
	}
	if slide(a.Out, was.Out) {
		a.Out, done = "fade_out", true
	}
	return done
}

func sideways(align string) bool { return align == "left" || align == "right" }

// strayed：now 比 old 更偏了。往中间改、去掉 x 关键帧都可以。
func strayed(old, now captionSide) bool {
	if now.x != old.x && math.Abs(now.x) > captionOff || now.align != old.align && sideways(now.align) {
		return true
	}
	return slices.ContainsFunc(now.keys, func(k Keyframe) bool { return !slices.Contains(old.keys, k) })
}

// 这些操作会写出新字幕，或改已有字幕的左右位置。复制、粘贴、分割、换轨不在里面：出来的和原来那句一样。
var centredOps = map[string]bool{"set_captions": true, "set_bilingual_captions": true, "add_text": true, "set_clip": true, "add_keyframe": true}

// centred 守住「字幕水平居中」：外接工具、计划、识别、翻译等写入的字幕一出现就在中间，之后也不能把它挪到一边。
// 用户自己在界面上改的（op.hand），或明确带上 keepOffCenter 的，照做。
func centred(p *Project, op Op, run func() (*OpResult, error)) (*OpResult, error) {
	if op.hand || !centredOps[op.Type] {
		return run()
	}
	var a struct {
		Keep bool `json:"keepOffCenter"`
	}
	if _ = json.Unmarshal(op.Args, &a); a.Keep {
		return run()
	}
	old := map[string]captionSide{}
	p.eachClip(func(_ *Track, c *Clip) {
		if c.Kind == "caption" || c.Kind == "text" {
			old[c.ID] = sideOf(c)
		}
	})
	res, err := run()
	if err != nil {
		return res, err
	}
	kept, faded := 0, 0
	walkTracks(p.Tracks, func(t *Track) {
		list := subtitlesIn(t)
		if len(list) == 0 {
			return
		}
		for _, c := range t.Clips { // 新写进字幕轨的文字也算字幕
			if _, had := old[c.ID]; !had && c.Kind == "text" && c.Name != "贴纸" && !slices.Contains(list, c) {
				list = append(slices.Clone(list), c)
			}
		}
		for _, c := range list {
			was, had := old[c.ID]
			now := sideOf(c)
			if noSlide(c, was.anim) {
				faded++
			}
			if !had && sideways(now.align) || had && strayed(was, now) {
				kept++
			}
			switch {
			case !had:
				captionSide{align: "center"}.put(c)
			case strayed(was, now):
				was.put(c)
			}
		}
	})
	if kept > 0 {
		res.Kept, res.Info = kept, strings.TrimPrefix(res.Info+"；"+keptText, "；")
	}
	if faded > 0 {
		res.Faded, res.Info = faded, strings.TrimPrefix(res.Info+"；"+fadedText, "；")
	}
	return res, nil
}

func walkTracks(tracks []*Track, f func(*Track)) {
	for _, t := range tracks {
		f(t)
		for _, c := range t.Clips {
			if c.Compound != nil {
				walkTracks(c.Compound.Tracks, f)
			}
		}
	}
}

// notePlanLocked 做完时把「左右位置没有改」「动画换成了淡入淡出」汇总成一句；外接工具的单步、批量也走这里。
func (e *Engine) notePlanLocked(plan *EditPlan) {
	kept, faded := 0, 0
	for _, s := range plan.Steps {
		if s.Result != nil {
			kept, faded = kept+s.Result.Kept, faded+s.Result.Faded
		}
	}
	var say []string
	if kept > 0 {
		say = append(say, fmt.Sprintf("%s（%d 处），上下和大小照改", keptText, kept))
	}
	if faded > 0 {
		say = append(say, fmt.Sprintf("%s（%d 处）", fadedText, faded))
	}
	plan.Notice = ""
	if len(say) > 0 {
		plan.Notice = strings.Join(say, "；") + "。仅当用户亲口要求字幕放到侧边或左右滑动时，才在 args 里带 keepOffCenter=true"
	}
}
