package cut

// 导出渲染：把草稿快照翻译成 FFmpeg 滤镜图。
//
// 思路（与预览 Player.tsx 的绘制语义保持一致）：
//   - 时间线按帧切成若干「段」，每段只打开与它相交的片段，长工程也不会同时解码几百个文件；
//     段与段用 -c copy 无损拼接（段边界不落在任何转场窗口里）。
//   - 画面：黑底 → 自下而上逐层 overlay（主轨在下，文本在上），每个片段独立做
//     变速 / 倒放 / 缩放 / 旋转 / 透明度 / 调色 / 特效；入场转场用 xfade 在合成画面上完成。
//   - 文字与贴纸：由界面用与预览同一份 drawText 代码逐帧画成 PNG（字体、Emoji、动画完全一致），
//     这里按时间表（ffconcat）叠加。界面不在时跳过文字并给出提示。
//   - 声音：单独一遍 amix，最后与画面封装。
//   - 整张滤镜图写入脚本文件，不受 Windows 命令行长度限制；素材通过 movie / amovie 读取。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/editing"
)

// ---------- FFmpeg 能力探测 ----------

type ffCaps struct {
	Major      int             // 0 = 未知（按新版处理）
	Filters    map[string]bool // xfade / rgbashift / zoompan …
	Encoders   map[string]bool
	HWEncoders []string // 实测可用的硬件编码器
	hwProbed   bool
}

var ffVersionRe = regexp.MustCompile(`ffmpeg version n?(\d+)\.`)

func (e *Engine) caps(ctx context.Context, withHW bool) *ffCaps {
	e.capsMu.Lock()
	defer e.capsMu.Unlock()
	if e.ffcaps == nil {
		c := &ffCaps{Filters: map[string]bool{}, Encoders: map[string]bool{}}
		if out, err := ffOut(ctx, e, "-hide_banner", "-version"); err == nil {
			if m := ffVersionRe.FindStringSubmatch(out); m != nil {
				c.Major, _ = strconv.Atoi(m[1])
			}
		}
		if out, err := ffOut(ctx, e, "-hide_banner", "-filters"); err == nil {
			for _, ln := range strings.Split(out, "\n") {
				f := strings.Fields(ln)
				if len(f) >= 2 {
					c.Filters[f[1]] = true
				}
			}
		}
		if out, err := ffOut(ctx, e, "-hide_banner", "-encoders"); err == nil {
			for _, ln := range strings.Split(out, "\n") {
				f := strings.Fields(ln)
				if len(f) >= 2 && len(f[0]) == 6 {
					c.Encoders[f[1]] = true
				}
			}
		}
		e.ffcaps = c
	}
	c := e.ffcaps
	if withHW && !c.hwProbed {
		c.hwProbed = true
		for _, enc := range []string{"h264_nvenc", "hevc_nvenc", "h264_qsv", "hevc_qsv", "h264_amf", "hevc_amf"} {
			if !c.Encoders[enc] {
				continue
			}
			if _, err := ffOut(ctx, e, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=320x240:r=30:d=0.2",
				"-frames:v", "2", "-c:v", enc, "-f", "null", "-"); err == nil {
				c.HWEncoders = append(c.HWEncoders, enc)
			}
		}
	}
	return c
}

func ffOut(ctx context.Context, e *Engine, args ...string) (string, error) {
	if !e.FFmpeg.Available {
		return "", errors.New("未找到 FFmpeg")
	}
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, args...)
	hideWindow(cmd)
	b, err := cmd.CombinedOutput()
	return string(b), err
}

// ---------- 素材探测（显示方向、起始时间） ----------

type srcInfo struct {
	W, H     int     // 显示尺寸（已考虑旋转）
	Rotate   int     // 需要顺时针旋转的角度 0/90/180/270
	Start    float64 // 容器起始时间（秒），trim 需要加上
	HasVideo bool
	Alpha    bool // 画面自带透明度
	HasAudio bool
	Dur      float64
}

func (e *Engine) probeSrc(ctx context.Context, path string) (*srcInfo, error) {
	fp := e.FFmpeg.FFprobePath
	if fp == "" {
		return nil, errors.New("未找到 ffprobe")
	}
	cmd := exec.CommandContext(ctx, fp, "-v", "error", "-print_format", "json", "-show_streams", "-show_format", path)
	hideWindow(cmd)
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("无法读取素材 %s", filepath.Base(path))
	}
	var r struct {
		Streams []struct {
			CodecType   string         `json:"codec_type"`
			PixFmt      string         `json:"pix_fmt"`
			Width       int            `json:"width"`
			Height      int            `json:"height"`
			Disposition map[string]int `json:"disposition"`
			editing.StreamTurn
		} `json:"streams"`
		Format struct {
			StartTime string `json:"start_time"`
			Duration  string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	info := &srcInfo{}
	info.Start, _ = strconv.ParseFloat(r.Format.StartTime, 64)
	info.Dur, _ = strconv.ParseFloat(r.Format.Duration, 64)
	for _, s := range r.Streams {
		switch s.CodecType {
		case "video":
			if info.HasVideo || s.Disposition["attached_pic"] == 1 {
				continue
			}
			info.HasVideo, info.Alpha = true, alphaFmt(s.PixFmt)
			info.Rotate = s.Turn()
			info.W, info.H = editing.DisplaySize(s.Width, s.Height, info.Rotate)
		case "audio":
			info.HasAudio = true
		}
	}
	return info, nil
}

// firstFrameAt 入点后第一帧的时间戳（秒，按文件里的时间）。片段从头画时以它为零点，从中间画也要用同一个零点。
func (e *Engine) firstFrameAt(ctx context.Context, path string, inSec float64) float64 {
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFprobePath, "-v", "error", "-select_streams", "v:0", "-read_intervals", fmt.Sprintf("%s%%%s", ff(math.Max(0, inSec-0.5)), ff(inSec+2)),
		"-show_entries", "packet=pts_time", "-of", "csv=p=0", path)
	hideWindow(cmd)
	b, err := cmd.Output()
	best := inSec
	if err != nil {
		return best
	}
	found := false
	for _, ln := range strings.Fields(string(b)) {
		if v, err := strconv.ParseFloat(strings.Trim(ln, ","), 64); err == nil && v >= inSec-5e-5 && (!found || v < best) {
			best, found = v, true
		}
	}
	return best
}

// ---------- 滤镜图转义 ----------

// fq 把任意字符串（路径）转义成滤镜图里的选项值：先按选项层加单引号，再按图层转义。
func fq(v string) string {
	l1 := "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
	var b strings.Builder
	for _, r := range l1 {
		if strings.ContainsRune(`\'[],;`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// fe 转义表达式里的逗号（图层），表达式本身不含引号与冒号。
func fe(expr string) string { return strings.ReplaceAll(expr, ",", `\,`) }

func ff(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }

func even(v float64) int {
	n := int(math.Round(v/2)) * 2
	if n < 2 {
		n = 2
	}
	return n
}

// ---------- 调色：与界面 gradeCss 逐项对应的 CSS 滤镜函数 ----------

type cssOp struct {
	fn string // brightness | contrast | saturate | sepia | grayscale | hue | tone（三段调色，见 tone.go）
	v  float64
}

var lookOps = map[string][]cssOp{
	"clear":  {{"brightness", 1.06}, {"contrast", 1.05}, {"saturate", 1.15}},
	"film":   {{"sepia", 0.25}, {"contrast", 1.1}, {"saturate", 0.9}},
	"cyber":  {{"hue", -25}, {"saturate", 1.5}, {"contrast", 1.15}},
	"warm":   {{"sepia", 0.18}, {"saturate", 1.25}, {"brightness", 1.04}},
	"cool":   {{"hue", 15}, {"saturate", 0.95}, {"brightness", 1.02}},
	"mono":   {{"grayscale", 1}, {"contrast", 1.15}},
	"retro":  {{"sepia", 0.45}, {"hue", -12}, {"contrast", 0.95}},
	"sakura": {{"hue", -12}, {"saturate", 1.2}, {"brightness", 1.06}},
	"noir":   {{"brightness", 0.85}, {"contrast", 1.35}, {"saturate", 0.7}},
}

func gradeOps(g *Grade) []cssOp {
	if g == nil {
		return nil
	}
	var ops []cssOp
	if l, ok := lookOps[g.Look]; ok && g.Intensity > 0 {
		ops = append(ops, l...)
	}
	if g.Exposure != 0 {
		ops = append(ops, cssOp{"brightness", 1 + g.Exposure*0.6})
	}
	if _, ok := toneOf(g); ok { // 顺序同参考源码：曝光之后、对比之前
		ops = append(ops, cssOp{fn: "tone"})
	}
	if g.Contrast != 0 {
		ops = append(ops, cssOp{"contrast", 1 + g.Contrast*0.6})
	}
	if g.Saturation != 0 {
		ops = append(ops, cssOp{"saturate", 1 + g.Saturation})
	}
	if g.Temperature != 0 {
		ops = append(ops, cssOp{"sepia", math.Max(0, g.Temperature) * 0.35}, cssOp{"hue", -g.Temperature * 12})
	}
	if g.Tint != 0 {
		ops = append(ops, cssOp{"hue", g.Tint * 25})
	}
	return ops
}

type mat3 [9]float64

func ident() mat3 { return mat3{1, 0, 0, 0, 1, 0, 0, 0, 1} }

func (a mat3) mul(b mat3) mat3 { // a·b
	var r mat3
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			r[i*3+j] = a[i*3]*b[j] + a[i*3+1]*b[3+j] + a[i*3+2]*b[6+j]
		}
	}
	return r
}

// cssMatrix：W3C Filter Effects 规范里的矩阵。
func cssMatrix(op cssOp) mat3 {
	switch op.fn {
	case "saturate":
		s := op.v
		return mat3{0.213 + 0.787*s, 0.715 - 0.715*s, 0.072 - 0.072*s, 0.213 - 0.213*s, 0.715 + 0.285*s, 0.072 - 0.072*s, 0.213 - 0.213*s, 0.715 - 0.715*s, 0.072 + 0.928*s}
	case "sepia":
		a := 1 - math.Min(1, op.v)
		return mat3{0.393 + 0.607*a, 0.769 - 0.769*a, 0.189 - 0.189*a, 0.349 - 0.349*a, 0.686 + 0.314*a, 0.168 - 0.168*a, 0.272 - 0.272*a, 0.534 - 0.534*a, 0.131 + 0.869*a}
	case "grayscale":
		a := 1 - math.Min(1, op.v)
		return mat3{0.2126 + 0.7874*a, 0.7152 - 0.7152*a, 0.0722 - 0.0722*a, 0.2126 - 0.2126*a, 0.7152 + 0.2848*a, 0.0722 - 0.0722*a, 0.2126 - 0.2126*a, 0.7152 - 0.7152*a, 0.0722 + 0.9278*a}
	case "hue":
		r := op.v * math.Pi / 180
		c, s := math.Cos(r), math.Sin(r)
		return mat3{0.213 + c*0.787 - s*0.213, 0.715 - c*0.715 - s*0.715, 0.072 - c*0.072 + s*0.928,
			0.213 - c*0.213 + s*0.143, 0.715 + c*0.285 + s*0.140, 0.072 - c*0.072 - s*0.283,
			0.213 - c*0.213 - s*0.787, 0.715 - c*0.715 + s*0.715, 0.072 + c*0.928 + s*0.072}
	}
	return ident()
}

// gradeFilters 按 CSS 的执行顺序生成滤镜：亮度 / 对比度用 lutrgb（每步截断，与 CSS 一致），
// 色彩矩阵合并成一个 colorchannelmixer。
// 三段调色用查找表，文件写在 dir。
func gradeFilters(g *Grade, dir string) []string {
	var out []string
	var lut string // 当前累积的逐通道表达式（以 val 为输入）
	m := ident()
	hasM := false
	flushM := func() {
		if !hasM {
			return
		}
		out = append(out, fmt.Sprintf("colorchannelmixer=rr=%s:rg=%s:rb=%s:gr=%s:gg=%s:gb=%s:br=%s:bg=%s:bb=%s",
			ff(m[0]), ff(m[1]), ff(m[2]), ff(m[3]), ff(m[4]), ff(m[5]), ff(m[6]), ff(m[7]), ff(m[8])))
		m, hasM = ident(), false
	}
	flushL := func() {
		if lut == "" {
			return
		}
		ex := fe(lut)
		out = append(out, fmt.Sprintf("lutrgb=r=%s:g=%s:b=%s", ex, ex, ex))
		lut = ""
	}
	for _, op := range gradeOps(g) {
		switch op.fn {
		case "brightness", "contrast":
			flushM()
			in := "val"
			if lut != "" {
				in = lut
			}
			if op.fn == "brightness" {
				lut = fmt.Sprintf("clip((%s)*%s,0,255)", in, ff(op.v))
			} else {
				lut = fmt.Sprintf("clip(((%s)-127.5)*%s+127.5,0,255)", in, ff(op.v))
			}
		case "tone":
			flushM()
			flushL()
			if f := toneFilter(g, dir); f != "" {
				out = append(out, f)
			}
		default:
			flushL()
			m = cssMatrix(op).mul(m)
			hasM = true
		}
	}
	flushM()
	flushL()
	return out
}

// ---------- 渲染计划 ----------

// RenderSpec 是一次导出的输入。
type RenderSpec struct {
	Project *Project
	W, H    int
	FPS     int
	WorkDir string
	// FromUs、ToUs：只导出这一段时，用不到的片段不去读素材、不做倒放。ToUs = 0 表示整条
	FromUs, ToUs int64
	// TextSprites：文本轨分组 key → 时间表（覆盖整条时间线）。由界面渲染上传。
	TextSprites map[string]*SpriteTrack
	clear       bool            // 底是透明的，输出带透明度：渲染复合片段里面时用
	single      bool            // 只要一帧图片，图片自己带透明度
	voices      *voiceMap       // 摊平复合片段之前算好的人声区间
	ctx         context.Context // prepareRender 填上，取消导出时不再画蒙版
}

// SpriteTrack 是一组文本轨的逐帧画面表：Frames 依次首尾相接覆盖 [0, 总时长)。
type SpriteTrack struct {
	Dir    string        `json:"-"`
	Frames []SpriteFrame `json:"frames"`
}

type SpriteFrame struct {
	File  string `json:"file"` // 目录内文件名；空 = 透明
	DurUs int64  `json:"durUs"`
}

type visClip struct {
	clip     *Clip
	media    *Media
	info     *srcInfo
	path     string // 实际读取的文件（倒放片段为预处理后的文件）
	inUs     int64
	rev      bool
	z        int     // 绘制顺序（越大越靠上）
	tail     int64   // 下一段带转场时，出点之后还要继续播多久
	first    float64 // 入点后第一帧在文件里的时间戳（秒），从片段中间开始画时用
	measured bool    // first 量过了（它可以是 0）
}

type layer struct {
	vis      *visClip // 画面片段
	textKey  string   // 文本组
	z        int
	startUs  int64
	endUs    int64
	transIn  *Transition
	joined   bool // 入场转场要和紧挨着的上一段叠在一起
	textOnly bool
	fx       *Clip // 特效轨上的特效：作用于下面已经叠好的整幅画面
}

// TextGroups 返回需要界面渲染的文本组：key → 组内轨道（自上而下）。连续的文本轨合成一组。
func TextGroups(p *Project) (keys []string, groups map[string][]*Track) {
	groups = map[string][]*Track{}
	for i := len(p.Tracks) - 1; i >= 0; i-- {
		t := p.Tracks[i]
		if !textLike(t.Kind) || t.Hidden {
			continue
		}
		// 找到这一串连续文本轨的最上面一条作为 key
		j := i
		for j-1 >= 0 && textLike(p.Tracks[j-1].Kind) {
			j--
		}
		key := "g" + p.Tracks[j].ID
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append([]*Track{t}, groups[key]...)
	}
	for _, k := range keys {
		n := 0
		for _, t := range groups[k] {
			n += len(t.Clips)
		}
		if n == 0 {
			delete(groups, k)
		}
	}
	out := keys[:0]
	for _, k := range keys {
		if _, ok := groups[k]; ok {
			out = append(out, k)
		}
	}
	return out, groups
}

func textGroupKey(p *Project, idx int) string {
	j := idx
	for j-1 >= 0 && textLike(p.Tracks[j-1].Kind) {
		j--
	}
	return "g" + p.Tracks[j].ID
}

// joinSlack：上一段的出点和这一段的入点差这么多以内算紧挨着。
const joinSlack = 1000

// joined：next 带入场转场，并且紧挨在 c 后面。预览 joins.ts 用同一条规则。
func joined(c, next *Clip) bool {
	d := next.StartUs - c.EndUs()
	return c != next && next.Transition != nil && next.Transition.DurationUs > 0 && d >= -joinSlack && d <= joinSlack
}

// tailUs：c 的出点之后还要继续播多久，给下一段的转场垫底。片段的起止、总长和声音都不变。
func tailUs(t *Track, c *Clip) int64 {
	for _, n := range t.Clips {
		if joined(c, n) {
			return n.StartUs + min(n.Transition.DurationUs, n.DurationUs) - c.EndUs()
		}
	}
	return 0
}

// buildLayers：自下而上（主轨先画，文本最后），与预览一致。
func buildLayers(p *Project, vis map[string]*visClip, sprites map[string]*SpriteTrack) []*layer {
	var out []*layer
	z := 0
	seenText := map[string]bool{}
	for i := len(p.Tracks) - 1; i >= 0; i-- {
		t := p.Tracks[i]
		if t.Hidden {
			continue
		}
		if t.Kind == TrackEffect {
			for _, c := range t.Clips {
				if c.Kind == "effect" && len(c.Effects) > 0 && c.DurationUs > 0 {
					z++
					out = append(out, &layer{fx: c, z: z, startUs: c.StartUs, endUs: c.EndUs()})
				}
			}
			continue
		}
		if textLike(t.Kind) {
			k := textGroupKey(p, i)
			if seenText[k] || sprites[k] == nil {
				continue
			}
			seenText[k] = true
			z++
			out = append(out, &layer{textKey: k, z: z, startUs: 0, endUs: p.DurationUs(), textOnly: true})
			continue
		}
		if t.Kind != TrackVideo {
			continue
		}
		for _, c := range t.Clips {
			v := vis[c.ID]
			if v == nil {
				continue
			}
			z++
			v.z, v.tail = z, tailUs(t, c)
			out = append(out, &layer{vis: v, z: z, startUs: c.StartUs, endUs: c.EndUs() + v.tail, transIn: c.Transition, joined: slices.ContainsFunc(t.Clips, func(p *Clip) bool { return joined(p, c) })})
		}
	}
	return out
}

type segment struct {
	a, b int64 // 帧序号 [a,b)
	skip int64 // 开头多画、要丢掉的帧数
}

var maxClipsPerSegment = 12 // 测试中可调小，以覆盖片段被分段切开的情况

// planSegments 在片段边界处切段，每段相交的画面片段不超过上限；段边界不落在转场窗口内。
func planSegments(layers []*layer, totalFrames int64, fps int) []segment {
	segs, _ := planRange(layers, 0, totalFrames, totalFrames, fps)
	return segs
}

// planRange 只画 [from, to) 这几帧。边界落在转场里时往外扩到转场外面，多画的开头 skip 帧由调用方丢掉，
// 结尾多画的靠帧数截掉，这样切口处的转场进度和整条导出一样。
func planRange(layers []*layer, from, to, totalFrames int64, fps int) (segs []segment, skip int64) {
	toF := func(us int64) int64 { return frameOf(us, fps) }
	type win struct {
		a, b   int64
		joined bool
	}
	var wins []win
	for _, l := range layers {
		if l.transIn != nil && l.transIn.DurationUs > 0 {
			wins = append(wins, win{toF(l.startUs), toF(l.startUs + l.transIn.DurationUs), l.joined})
		}
	}
	start := from
	for moved := true; moved; {
		moved = false
		for _, w := range wins {
			if start > w.a && start < w.b || w.joined && start == w.a && start > 0 {
				if start = w.a; w.joined && start > 0 {
					start-- // 上一段要先有一帧，才停得住最后一帧
				}
				moved = true
			}
			if to > w.a && to < w.b && to < totalFrames {
				to, moved = min(w.b, totalFrames), true
			}
		}
	}
	from, skip = start, from-start
	cands := map[int64]bool{to: true}
	for _, l := range layers {
		if l.textOnly || l.fx != nil {
			continue
		}
		for _, f := range []int64{toF(l.startUs), toF(l.endUs)} {
			if f > from && f < to {
				cands[f] = true
			}
		}
	}
	var cs []int64
	for f := range cands {
		ok := true
		for _, w := range wins {
			// 和上一段叠着的，转场起点也不切：新的一段里上一段可能已经没有素材，停不住最后一帧
			if f > w.a && f < w.b || w.joined && f == w.a {
				ok = false
				break
			}
		}
		if ok {
			cs = append(cs, f)
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i] < cs[j] })
	count := func(a, b int64) int {
		n := 0
		for _, l := range layers {
			if !l.textOnly && l.fx == nil && toF(l.startUs) < b && toF(l.endUs) > a {
				n++
			}
		}
		return n
	}
	a := from
	for a < to {
		best := int64(-1)
		for _, c := range cs {
			if c <= a {
				continue
			}
			if best < 0 || count(a, c) <= maxClipsPerSegment {
				best = c
				continue
			}
			break
		}
		if best < 0 {
			best = to
		}
		segs = append(segs, segment{a: a, b: best})
		a = best
	}
	return segs, skip
}

// ---------- 单段画面滤镜图 ----------

type graph struct {
	lines []string
	n     int
}

func (g *graph) lbl(p string) string { g.n++; return fmt.Sprintf("%s%d", p, g.n) }
func (g *graph) add(s string)        { g.lines = append(g.lines, s) }
func (g *graph) String() string      { return strings.Join(g.lines, ";\n") + "\n" }

var xfadeKind = map[string]string{
	"dissolve": "fade", "fade_black": "fadeblack", "flash": "fadewhite",
	"wipe_left": "wiperight", "wipe_right": "wipeleft", "zoom": "zoomin", "glitch": "pixelize",
}

// segmentGraph 生成一段画面的滤镜图，输出标签 [vout]。
func segmentGraph(spec *RenderSpec, caps *ffCaps, layers []*layer, seg segment, spriteLists map[string]string) string {
	W, H, fps := spec.W, spec.H, spec.FPS
	fpsF := float64(fps)
	aSec := float64(seg.a) / fpsF
	lenSec := float64(seg.b-seg.a) / fpsF
	g := &graph{}
	cur := g.lbl("base")
	floor := "black"
	if spec.clear {
		floor = "black@0"
	}
	g.add(fmt.Sprintf("color=c=%s:s=%dx%d:r=%d:d=%s,format=rgba[%s]", floor, W, H, fps, ff(lenSec+1), cur))
	for _, l := range layers {
		if l.textOnly {
			list := spriteLists[l.textKey]
			if list == "" {
				continue
			}
			t := g.lbl("t")
			g.add(fmt.Sprintf("movie=filename=%s:f=concat,setpts=PTS-STARTPTS,fps=%d,scale=%d:%d,format=rgba[%s]", fq(list), fps, W, H, t))
			nx := g.lbl("c")
			g.add(fmt.Sprintf("[%s][%s]overlay=0:0:format=rgb:eof_action=pass[%s]", cur, t, nx))
			cur = nx
			continue
		}
		if l.fx != nil {
			// 整幅画面特效：复制一份当前画面加特效，只在特效时间内盖回去
			fa, fb := max(frameOf(l.startUs, fps), seg.a)-seg.a, min(frameOf(l.endUs, fps), seg.b)-seg.a
			if fb <= fa {
				continue
			}
			a, b := (float64(fa)-0.5)/fpsF, (float64(fb)-0.5)/fpsF // 取两帧中间，从哪一帧开始画都不会多一帧少一帧
			chain := frameEffectChain(l.fx.Effects, caps, W, H, fps, aSec)
			if len(chain) == 0 {
				continue
			}
			s1, s2, e, nx := g.lbl("fa"), g.lbl("fb"), g.lbl("fe"), g.lbl("c")
			g.add(fmt.Sprintf("[%s]split[%s][%s]", cur, s1, s2))
			if spec.clear && keepsAlpha(l.fx.Effects) {
				colorOnly(g, s2, chain, e)
			} else {
				g.add(fmt.Sprintf("[%s]%s,format=rgba[%s]", s2, strings.Join(chain, ","), e))
			}
			if spec.clear { // 半透明的地方要换掉，不能叠上去
				s0 := g.lbl("f0")
				g.add(fmt.Sprintf("[%s]colorchannelmixer=aa=0:enable='between(t,%s,%s)'[%s]", s1, ff(a), ff(b), s0))
				s1 = s0
			}
			g.add(fmt.Sprintf("[%s][%s]overlay=0:0:format=rgb:enable='between(t,%s,%s)'[%s]", s1, e, ff(a), ff(b), nx))
			cur = nx
			continue
		}
		v := l.vis
		c := v.clip
		// 起止都落在帧上，同一帧不管从哪一段开始画，内容都一样
		f0, f1 := frameOf(c.StartUs, fps), frameOf(c.EndUs()+v.tail, fps)
		fa, fb := max(f0, seg.a), min(f1, seg.b)
		if fb <= fa {
			continue
		}
		from := float64(fa) / fpsF               // 全局时间
		localFrom := float64(fa-f0) / fpsF       // 片段内时间
		span := float64(fb-fa) / fpsF            // 画多久
		off := float64(fa-seg.a) / fpsF          // 在段内的起点
		shift := strconv.FormatInt(fa-seg.a, 10) // 同上，单位是帧（各路画面的时间基都是一帧）
		speed := c.Speed
		if speed <= 0 {
			speed = 1
		}
		src := g.lbl("v")
		var chain []string
		var srcW, srcH int
		switch {
		case c.Kind == "solid":
			col := strings.TrimPrefix(strings.TrimSpace(c.Color), "#")
			if len(col) != 6 {
				col = "000000"
			}
			chain = append(chain, fmt.Sprintf("color=c=0x%s:s=%dx%d:r=%d", col, W, H, fps), fmt.Sprintf("trim=end_frame=%d", fb-fa))
			srcW, srcH = W, H
		case c.Kind == "image" || c.Kind == "freeze":
			srcW, srcH = v.info.W, v.info.H
			first := fmt.Sprintf("movie=filename=%s", fq(v.path))
			if c.Kind == "freeze" {
				at := float64(v.inUs)/1e6 + v.info.Start
				first += fmt.Sprintf(":sp=%s,trim=start=%s,trim=end_frame=1", ff(math.Max(0, at-1)), ff(at))
			} else {
				first += ",trim=end_frame=1"
			}
			// 单帧流：先 tpad 复制再 fps（fps 在前会把唯一一帧丢掉）
			chain = append(chain, first, "setpts=PTS-STARTPTS", fmt.Sprintf("tpad=stop_mode=clone:stop_duration=%s", ff(span+1)),
				fmt.Sprintf("fps=%d", fps), fmt.Sprintf("trim=end_frame=%d", fb-fa))
			chain = append(chain, rotateFilters(v.info.Rotate)...)
		default: // video
			srcW, srcH = v.info.W, v.info.H
			// 素材区间：倒放片段读的是预处理后的倒放文件（入点 0），映射公式相同
			cutIn := fa > f0 && v.measured
			o0 := srcOffset(c, localFrom*1e6) / 1e6
			o1 := srcOffset(c, (localFrom+span)*1e6) / 1e6
			clipIn := float64(v.inUs)/1e6 + v.info.Start
			inSec, srcSpan := clipIn+o0, o1-o0
			if cutIn {
				// 从片段中间开始画：时间仍按片段第一帧算，多取前后一点再按帧截，和从头画到这里的画面一样
				end := math.Min(clipIn+o1+0.2, clipIn+srcOffset(c, float64(c.DurationUs+v.tail))/1e6)
				inSec = math.Max(clipIn, inSec-1)
				srcSpan, o0 = end-inSec, 0
			}
			seek := ""
			if inSec > 1.5 {
				seek = ":sp=" + ff(inSec-1)
			}
			chain = append(chain, fmt.Sprintf("movie=filename=%s%s", fq(v.path), seek),
				fmt.Sprintf("trim=start=%s:duration=%s", ff(inSec), ff(srcSpan)))
			lead := localFrom
			if cutIn {
				chain = append(chain, fmt.Sprintf("setpts=PTS-round(%s/TB)", strconv.FormatFloat(v.first, 'f', 9, 64)))
				lead = 0
			} else {
				chain = append(chain, "setpts=PTS-STARTPTS")
			}
			if pts := clipRamp(c); pts != nil {
				// 曲线变速：素材时间 → 时间线时间（逐帧精确反解）
				inv := rampInverseExpr(pts, float64(c.DurationUs)/1e6, fmt.Sprintf("(T+%s)", ff(o0)))
				chain = append(chain, fmt.Sprintf("setpts=%s", fe(fmt.Sprintf("(%s-%s)/TB", inv, ff(lead)))))
			} else if math.Abs(speed-1) > 1e-6 {
				chain = append(chain, fmt.Sprintf("setpts=PTS/%s", ff(speed)))
			}
			// fps 在流结束时会丢掉最后一两帧（慢速/曲线末段尤甚），补帧后再按片段长度截齐
			chain = append(chain, fmt.Sprintf("fps=%d", fps), "tpad=stop_mode=clone:stop_duration="+ff(0.5+float64(v.tail)/1e6))
			if cutIn {
				chain = append(chain, fmt.Sprintf("trim=start_pts=%d:end_pts=%d", fa-f0, fb-f0), "setpts=PTS-STARTPTS")
			} else {
				chain = append(chain, fmt.Sprintf("trim=end_pts=%d", fb-fa))
			}
			chain = append(chain, rotateFilters(v.info.Rotate)...)
			if v.media != nil && v.media.packed {
				chain, srcH = unpack(g, chain), srcH/2
			}
		}
		if srcW <= 0 || srcH <= 0 {
			srcW, srcH = W, H
		}
		// 裁剪：按素材比例裁四边（预览用同样的源矩形）
		if cr := c.Crop; cr != nil && c.Kind != "solid" {
			cw0 := even(float64(srcW) * (1 - cr.L - cr.R))
			ch0 := even(float64(srcH) * (1 - cr.T - cr.B))
			chain = append(chain, fmt.Sprintf("crop=%d:%d:%d:%d", cw0, ch0, int(math.Round(float64(srcW)*cr.L)), int(math.Round(float64(srcH)*cr.T))))
			srcW, srcH = cw0, ch0
		}
		tin := c.Transition
		useXfade := tin != nil && tin.DurationUs > 0 && caps.Filters["xfade"] && localFrom < 1e-6
		// 转场是「没有这一段」和「有这一段」两幅画面之间的过渡：分出一份，这一段只画在 under 上
		before := ""
		branch := func() {
			if useXfade && before == "" {
				p1, p2 := g.lbl("p"), g.lbl("q")
				g.add(fmt.Sprintf("[%s]split[%s][%s]", cur, p1, p2))
				before, cur = p1, p2
			}
		}
		finish := func() {
			if before == "" {
				return
			}
			d := math.Min(float64(tin.DurationUs)/1e6, span)
			pp, cc, nx := g.lbl("pp"), g.lbl("cc"), g.lbl("c")
			g.add(fmt.Sprintf("[%s]trim=end=%s[%s]", before, ff(off+d), pp))
			g.add(fmt.Sprintf("[%s]trim=start=%s,setpts=PTS-STARTPTS[%s]", cur, ff(off), cc))
			kind := xfadeKind[tin.Kind]
			if kind == "" {
				kind = "fade"
			}
			if spec.clear { // 底是透明的：先乘上透明度再过渡，边上才不会发黑
				pp, cc = premul(g, pp), premul(g, cc)
				g.add(fmt.Sprintf("[%s][%s]xfade=transition=%s:duration=%s:offset=%s,unpremultiply=inplace=1,format=rgba[%s]", pp, cc, kind, ff(d), ff(off), nx))
			} else {
				g.add(fmt.Sprintf("[%s][%s]xfade=transition=%s:duration=%s:offset=%s[%s]", pp, cc, kind, ff(d), ff(off), nx))
			}
			cur = nx
		}
		if l.joined {
			branch() // 背景填充也跟着转场出现，不能一开始就盖住上一段
		}
		// 背景填充：在片段下面先铺一层（模糊的自身画面 / 纯色），覆盖片段所在的时间
		if bg := c.Background; bg != nil && c.Kind != "solid" {
			bl := g.lbl("bg")
			if bg.Kind == "color" {
				g.add(fmt.Sprintf("color=c=0x%s:s=%dx%d:r=%d:d=%s,trim=end_frame=%d,format=rgba,setpts=PTS+%s[%s]", hexColor(bg.Color), W, H, fps, ff(span+1), fb-fa, shift, bl))
			} else {
				s1, s2 := g.lbl("s"), g.lbl("s")
				g.add(strings.Join(chain, ",") + fmt.Sprintf(",split[%s][%s]", s1, s2))
				g.add(fmt.Sprintf("[%s]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,gblur=sigma=%s,format=rgba,setpts=PTS+%s[%s]",
					s2, W, H, W, H, ff(bg.Blur*float64(H)/20), shift, bl))
				chain = []string{fmt.Sprintf("[%s]null", s1)}
			}
			nx := g.lbl("c")
			g.add(fmt.Sprintf("[%s][%s]overlay=0:0:format=rgb:eof_action=pass[%s]", cur, bl, nx))
			cur = nx
		}
		tr := c.Transform
		geoKF := hasKeys(c, "x", "y", "scale", "rotation")
		opKF := hasKeys(c, "opacity")
		if (!geoKF && tr.Scale <= 0) || (!opKF && tr.Opacity <= 0) { // 预览中同样不可见
			finish()
			continue
		}
		// 适配 + 缩放（与预览 fit * scale 一致）；有几何关键帧时先按适配尺寸，缩放放到后面逐帧做
		var cw, ch int
		if c.Kind == "solid" {
			cw, ch = W, H
			if !geoKF && math.Abs(tr.Scale-1) > 1e-6 {
				k := math.Min(tr.Scale, 4) // 上限和下面一样，只是防止中间画面过大
				cw, ch = even(float64(W)*k), even(float64(H)*k)
				chain = append(chain, fmt.Sprintf("scale=%d:%d", cw, ch))
			}
		} else {
			fit := math.Min(float64(W)/float64(srcW), float64(H)/float64(srcH))
			k := fit * tr.Scale
			if geoKF {
				k = fit
			}
			cw, ch = even(float64(srcW)*k), even(float64(srcH)*k)
			for cw > 4*W || ch > 4*H { // 极端放大时限制中间画面尺寸
				cw, ch = even(float64(cw)/1.5), even(float64(ch)/1.5)
			}
			chain = append(chain, fmt.Sprintf("scale=%d:%d:flags=bicubic", cw, ch))
		}
		chain = append(chain, "format=rgba")
		if tr.FlipX {
			chain = append(chain, "hflip")
		}
		if tr.FlipY {
			chain = append(chain, "vflip")
		}
		chain = append(chain, gradeFilters(c.Grade, spec.WorkDir)...)
		if gr := c.Grade; gr != nil {
			if gr.Sharpen > 0 && caps.Filters["unsharp"] {
				chain = append(chain, fmt.Sprintf("unsharp=5:5:%s", ff(gr.Sharpen*1.5)), "format=rgba")
			}
			if gr.Vignette > 0 && caps.Filters["vignette"] {
				chain = append(chain, fmt.Sprintf("vignette=angle=%s", ff(vignetteAngle(gr.Vignette))), "format=rgba")
			}
		}
		fx := map[string]bool{}
		for _, f := range c.Effects {
			fx[f] = true
		}
		if fx["blur"] {
			chain = append(chain, fmt.Sprintf("gblur=sigma=%s", ff(float64(H)/100)))
		}
		if fx["rgb"] || fx["glitch"] {
			if caps.Filters["rgbashift"] {
				d := int(math.Max(2, float64(H)/240))
				if fx["glitch"] {
					d *= 2
				}
				chain = append(chain, fmt.Sprintf("rgbashift=rh=%d:bh=%d", -d, d))
			}
		}
		if fx["pulse"] && caps.Filters["zoompan"] {
			chain = append(chain, fmt.Sprintf("zoompan=z=%s:x=%s:y=%s:d=1:s=%dx%d:fps=%d",
				fe(fmt.Sprintf("1+0.04*abs(sin(2*PI*(it+%s)))", ff(from))), fe("iw/2-(iw/zoom/2)"), fe("ih/2-(ih/zoom/2)"), cw, ch, fps))
		}
		if fx["grain"] || fx["glitch"] {
			chain = append(chain, "noise=alls=12:allf=t+u")
		}
		if fx["vignette"] {
			chain = append(chain, "vignette=angle=PI/4")
		}
		if c.Mask != nil {
			chain = maskFilters(g, spec, v, chain, cw, ch, fa-f0, fb-fa, fx["glow"])
			fx["glow"] = false
		}
		// 片段内时间（秒）：fps 之后帧号连续，perspective 的 in 从 1 开始
		localT := fmt.Sprintf("((in-1)/%d+%s)", fps, ff(localFrom))
		if geoKF {
			// 放到整幅透明画布中央，再用 perspective 把画布四角按「平移·旋转·缩放」逐帧映射，效果等同预览的 canvas 变换
			// 画布四周留 2px 透明边：perspective 对画外取样会重复边缘像素，内容贴边时会被拉成长条
			const m = 2
			chain = append(chain, fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black@0", W+2*m, H+2*m))
			sx := propExpr(c, "scale", localT, 1, 0)
			th := propExpr(c, "rotation", localT, math.Pi/180, 0)
			txe := propExpr(c, "x", localT, float64(W)/2, float64(W)/2+2)
			tye := propExpr(c, "y", localT, -float64(H)/2, float64(H)/2+2)
			corner := func(dx, dy float64) (string, string) {
				x := fmt.Sprintf("%s+%s*(cos(%s)*%s-sin(%s)*%s)", txe, sx, th, ff(dx), th, ff(dy))
				y := fmt.Sprintf("%s+%s*(sin(%s)*%s+cos(%s)*%s)", tye, sx, th, ff(dx), th, ff(dy))
				return fe(x), fe(y)
			}
			hw, hh := float64(W)/2+m, float64(H)/2+m
			x0, y0 := corner(-hw, -hh)
			x1, y1 := corner(hw, -hh)
			x2, y2 := corner(-hw, hh)
			x3, y3 := corner(hw, hh)
			chain = append(chain, fmt.Sprintf("perspective=x0=%s:y0=%s:x1=%s:y1=%s:x2=%s:y2=%s:x3=%s:y3=%s:sense=destination:eval=frame:interpolation=linear",
				x0, y0, x1, y1, x2, y2, x3, y3), "format=rgba", fmt.Sprintf("crop=%d:%d:%d:%d", W, H, m, m))
			cw, ch = W, H
		} else if math.Abs(tr.Rotation) > 0.01 {
			rad := tr.Rotation * math.Pi / 180
			rw := even(math.Abs(float64(cw)*math.Cos(rad)) + math.Abs(float64(ch)*math.Sin(rad)))
			rh := even(math.Abs(float64(cw)*math.Sin(rad)) + math.Abs(float64(ch)*math.Cos(rad)))
			chain = append(chain, fmt.Sprintf("rotate=a=%s:ow=%d:oh=%d:c=none", ff(rad), rw, rh))
		}
		op := tr.Opacity
		// 无转场能力时，用片段淡入代替入场转场
		if tin != nil && tin.DurationUs > 0 && !useXfade && localFrom < 1e-6 {
			chain = append(chain, fmt.Sprintf("fade=t=in:st=0:d=%s:alpha=1", ff(float64(tin.DurationUs)/1e6)))
		}
		if opKF {
			// 透明度关键帧：逐帧下发 aa 命令（值变化时才写）
			name := fmt.Sprintf("op%d", g.n)
			g.n++
			cmd, first := opacityCommands(c, "colorchannelmixer@"+name, localFrom, span, fps)
			if path := writeAux(spec.WorkDir, fmt.Sprintf("op-%s-%d.cmd", c.ID, seg.a), cmd); path != "" {
				chain = append(chain, fmt.Sprintf("sendcmd=f=%s", fq(path)))
			}
			chain = append(chain, fmt.Sprintf("colorchannelmixer@%s=aa=%s", name, ff(first)))
		} else if op < 0.999 {
			chain = append(chain, fmt.Sprintf("colorchannelmixer=aa=%s", ff(op)))
		}
		if fx["glow"] {
			ga, gb, gc := g.lbl("ga"), g.lbl("gb"), g.lbl("gc")
			g.add(fmt.Sprintf("%s,split[%s][%s]", strings.Join(chain, ","), ga, gb))
			g.add(fmt.Sprintf("[%s]gblur=sigma=%s[%s]", gb, ff(float64(H)/60), gc))
			g.add(fmt.Sprintf("[%s][%s]blend=all_mode=screen:all_opacity=0.55,setpts=PTS+%s[%s]", ga, gc, shift, src))
		} else {
			g.add(fmt.Sprintf("%s,setpts=PTS+%s[%s]", strings.Join(chain, ","), shift, src))
		}
		// 位置（中心偏移，与预览一致：x 向右，y 向上）；几何关键帧已在 perspective 里定位
		dx := tr.X * float64(W) / 2
		dy := -tr.Y * float64(H) / 2
		if geoKF {
			dx, dy = 0, 0
		}
		xExpr := fmt.Sprintf("(W-w)/2+%s", ff(dx))
		yExpr := fmt.Sprintf("(H-h)/2+%s", ff(dy))
		eval := ""
		if fx["shake"] {
			xExpr += fmt.Sprintf("+(random(1)-0.5)*%s", ff(0.012*float64(W)))
			yExpr += fmt.Sprintf("+(random(2)-0.5)*%s", ff(0.012*float64(H)))
			eval = ":eval=frame"
		}
		ovl := fmt.Sprintf("overlay=x=%s:y=%s:format=rgb:eof_action=pass%s", fe(xExpr), fe(yExpr), eval)
		branch()
		cur = composite(g, cur, src, ovl, c.Blend, caps)
		finish()
	}
	if seg.skip > 0 {
		nx := g.lbl("c")
		g.add(fmt.Sprintf("[%s]trim=start_frame=%d,setpts=PTS-STARTPTS[%s]", cur, seg.skip, nx))
		cur = nx
	}
	if spec.clear {
		if spec.single {
			g.add(fmt.Sprintf("[%s]trim=end_frame=1,format=rgba[vout]", cur))
			return g.String()
		}
		nx := g.lbl("c")
		g.add(fmt.Sprintf("[%s]trim=end_frame=%d,format=rgba[%s]", cur, seg.b-seg.a-seg.skip, nx))
		pack(g, nx)
		return g.String()
	}
	g.add(fmt.Sprintf("[%s]trim=end_frame=%d,scale=out_color_matrix=bt709:out_range=tv,format=yuv420p[vout]", cur, seg.b-seg.a-seg.skip))
	return g.String()
}

var blendFFmpeg = map[string]string{"multiply": "multiply", "screen": "screen", "overlay": "overlay", "lighten": "lighten", "darken": "darken", "add": "addition"}

// composite 把片段画面叠到 base 上。普通模式直接 overlay；混合模式先把片段放到整幅透明画布上，
// 与底图 blend，再用片段自身的透明度当遮罩叠回去（与预览 canvas 的 globalCompositeOperation 一致）。
func composite(g *graph, base, src, ovl, blend string, caps *ffCaps) string {
	mode := blendFFmpeg[blend]
	nx := g.lbl("c")
	if mode == "" || !caps.Filters["blend"] || !caps.Filters["alphamerge"] || !caps.Filters["alphaextract"] {
		g.add(fmt.Sprintf("[%s][%s]%s[%s]", base, src, ovl, nx))
		return nx
	}
	b0, b1, b2 := g.lbl("b"), g.lbl("b"), g.lbl("b")
	clr, full, f1, f2, mask, bl, blm := g.lbl("z"), g.lbl("f"), g.lbl("f"), g.lbl("f"), g.lbl("m"), g.lbl("bl"), g.lbl("bm")
	g.add(fmt.Sprintf("[%s]format=rgba,split=3[%s][%s][%s]", base, b0, b1, b2))
	g.add(fmt.Sprintf("[%s]colorchannelmixer=aa=0[%s]", b1, clr))
	g.add(fmt.Sprintf("[%s][%s]%s[%s]", clr, src, ovl, full))
	g.add(fmt.Sprintf("[%s]format=rgba,split[%s][%s]", full, f1, f2))
	g.add(fmt.Sprintf("[%s]alphaextract[%s]", f2, mask))
	g.add(fmt.Sprintf("[%s][%s]blend=all_mode=%s,format=rgba[%s]", b0, f1, mode, bl))
	g.add(fmt.Sprintf("[%s][%s]alphamerge[%s]", bl, mask, blm))
	g.add(fmt.Sprintf("[%s][%s]overlay=0:0:format=rgb[%s]", b2, blm, nx))
	return nx
}

// vignetteAngle 暗角强度 0..1 → FFmpeg vignette 的角度（越大越暗）。预览按同一强度画径向渐变。
func vignetteAngle(v float64) float64 { return 0.2 + v*0.9 }

func hexColor(c string) string {
	col := strings.TrimPrefix(strings.TrimSpace(c), "#")
	if len(col) != 6 {
		return "000000"
	}
	return col
}

func rotateFilters(rot int) []string {
	switch rot {
	case 90:
		return []string{"transpose=clock"}
	case 180:
		return []string{"hflip", "vflip"}
	case 270:
		return []string{"transpose=cclock"}
	}
	return nil
}

// writeSpriteList 为一段写出文本组的 ffconcat 时间表（只含这一段，时长裁剪到段内）。
func writeSpriteList(st *SpriteTrack, aUs, bUs int64, name string) (string, error) {
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	var t int64
	last := ""
	n := 0
	for _, f := range st.Frames {
		fs, fe2 := t, t+f.DurUs
		t = fe2
		if fe2 <= aUs || fs >= bUs {
			continue
		}
		if fs < aUs {
			fs = aUs
		}
		if fe2 > bUs {
			fe2 = bUs
		}
		file := f.File
		if file == "" {
			file = "blank.png"
		}
		fmt.Fprintf(&b, "file %s\nduration %s\n", file, ff(float64(fe2-fs)/1e6))
		last = file
		n++
	}
	if t < bUs { // 时间表短于时间线：补透明
		fs := t
		if fs < aUs {
			fs = aUs
		}
		fmt.Fprintf(&b, "file blank.png\nduration %s\n", ff(float64(bUs-fs)/1e6))
		last = "blank.png"
		n++
	}
	if n == 0 {
		return "", nil
	}
	fmt.Fprintf(&b, "file %s\n", last) // concat 对最后一个文件的时长不计，重复一次
	p := filepath.Join(st.Dir, name)
	return p, os.WriteFile(p, []byte(b.String()), 0o644)
}

// ---------- 声音 ----------

type audClip struct {
	clip   *Clip
	path   string
	inUs   int64
	start  float64 // 容器起始
	speedK float64
	gain   float64    // 整轨音量倍数，0 = 不变
	duck   []Keyframe // 人声处压低的曲线
}

func atempoChain(speed float64) []string {
	var out []string
	for speed > 2.0+1e-9 {
		out = append(out, "atempo=2.0")
		speed /= 2
	}
	for speed < 0.5-1e-9 {
		out = append(out, "atempo=0.5")
		speed /= 0.5
	}
	if math.Abs(speed-1) > 1e-6 {
		out = append(out, "atempo="+ff(speed))
	}
	return out
}

// audioGraph 生成混音滤镜图，输出 [aout]，长度为 total。
func audioGraph(clips []*audClip, totalSec float64) string { return audioRange(clips, 0, totalSec) }

// audioRange 混出整条时间线到 totalSec 为止的声音，再截掉 fromSec 之前的，切口处的音量、淡入淡出、压低都和整条一样。
func audioRange(clips []*audClip, fromSec, totalSec float64) string {
	g := &graph{}
	var ins []string
	base := g.lbl("a")
	g.add(fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=duration=%s[%s]", ff(totalSec), base))
	ins = append(ins, base)
	for _, a := range clips {
		c := a.clip
		speed := c.Speed
		if speed <= 0 {
			speed = 1
		}
		dur := float64(c.DurationUs) / 1e6
		inSec := float64(a.inUs)/1e6 + a.start
		seek := ""
		if inSec > 1.5 {
			seek = ":sp=" + ff(inSec-1)
		}
		srcLen := float64(sourceSpan(c)) / 1e6
		chain := []string{fmt.Sprintf("amovie=filename=%s%s", fq(a.path), seek),
			fmt.Sprintf("atrim=start=%s:duration=%s", ff(inSec), ff(srcLen)), "asetpts=PTS-STARTPTS"}
		if pts := clipRamp(c); pts != nil {
			// 曲线变速：按时间线切成小块，每块用该段平均速度变速后首尾相接
			k := int(math.Ceil(dur / 0.2))
			k = max(4, min(48, k))
			parts := make([]string, k)
			for i := range parts {
				parts[i] = g.lbl("ap")
			}
			head := g.lbl("ah")
			g.add(strings.Join(chain, ",") + fmt.Sprintf(",asplit=%d", k) + func() string {
				var b strings.Builder
				for _, l := range parts {
					b.WriteString("[" + l + "]")
				}
				return b.String()
			}())
			var joined strings.Builder
			for i, l := range parts {
				ta, tb := dur*float64(i)/float64(k), dur*float64(i+1)/float64(k)
				sa, sb := srcOffset(c, ta*1e6)/1e6, srcOffset(c, tb*1e6)/1e6
				pc := []string{fmt.Sprintf("atrim=start=%s:end=%s", ff(sa), ff(sb)), "asetpts=PTS-STARTPTS"}
				pc = append(pc, atempoChain((sb-sa)/(tb-ta))...)
				o := g.lbl("aq")
				g.add(fmt.Sprintf("[%s]%s[%s]", l, strings.Join(pc, ","), o))
				joined.WriteString("[" + o + "]")
			}
			g.add(fmt.Sprintf("%sconcat=n=%d:v=0:a=1[%s]", joined.String(), k, head))
			chain = []string{fmt.Sprintf("[%s]apad", head), fmt.Sprintf("atrim=duration=%s", ff(dur))}
		} else {
			chain = append(chain, atempoChain(speed)...)
		}
		chain = append(chain, "aresample=48000", "aformat=sample_fmts=fltp:channel_layouts=stereo")
		chain = append(chain, voiceFilters(c)...)
		if hasKeys(c, "volume") {
			chain = append(chain, fmt.Sprintf("volume=volume=%s:eval=frame", fe(propExpr(c, "volume", "t", 1, 0))))
		} else {
			vol := c.Volume
			if vol < 0 {
				vol = 0
			}
			if math.Abs(vol-1) > 1e-6 {
				chain = append(chain, "volume="+ff(vol))
			}
		}
		if a.gain > 0 && math.Abs(a.gain-1) > 1e-6 {
			chain = append(chain, "volume="+ff(a.gain))
		}
		if len(a.duck) > 0 {
			// 音量按块更新：先切成 10 毫秒一块，0.15 秒的渐变才不会变成台阶（低采样率素材一块可达 128 毫秒）
			chain = append(chain, "asetnsamples=n=480:p=0")
			chain = append(chain, fmt.Sprintf("volume=volume=%s:eval=frame", fe(duckExpr(a.duck))))
		}
		if c.FadeInUs > 0 {
			chain = append(chain, fmt.Sprintf("afade=t=in:st=0:d=%s", ff(float64(c.FadeInUs)/1e6)))
		}
		if c.FadeOutUs > 0 {
			fo := float64(c.FadeOutUs) / 1e6
			chain = append(chain, fmt.Sprintf("afade=t=out:st=%s:d=%s", ff(math.Max(0, dur-fo)), ff(fo)))
		}
		ms := int64(math.Round(float64(c.StartUs) / 1000))
		if ms > 0 {
			chain = append(chain, fmt.Sprintf("adelay=delays=%d:all=1", ms))
		}
		l := g.lbl("a")
		g.add(strings.Join(chain, ",") + "[" + l + "]")
		ins = append(ins, l)
	}
	var b strings.Builder
	for _, l := range ins {
		b.WriteString("[" + l + "]")
	}
	g.add(fmt.Sprintf("%samix=inputs=%d:duration=first:dropout_transition=0:normalize=0,atrim=start=%s:end=%s,asetpts=PTS-STARTPTS[aout]", b.String(), len(ins), ff(fromSec), ff(totalSec)))
	return g.String()
}

// voiceFilters 降噪、人声增强、变声（输入已是 48k 立体声）。
func voiceFilters(c *Clip) []string {
	var out []string
	if c.Denoise {
		out = append(out, "afftdn=nf=-25")
	}
	if c.Enhance {
		out = append(out, "highpass=f=80", "equalizer=f=3000:t=q:w=1:g=4", "acompressor=threshold=0.125:ratio=3:attack=5:release=80:makeup=1.5")
	}
	pitch := func(k float64) []string {
		return []string{fmt.Sprintf("asetrate=%d", int(math.Round(48000*k))), "aresample=48000", "atempo=" + ff(1/k)}
	}
	switch c.Voice {
	case "chipmunk":
		out = append(out, pitch(1.4)...)
	case "deep":
		out = append(out, pitch(0.75)...)
	case "robot":
		out = append(out, "afftfilt=real='hypot(re,im)*sin(0)':imag='hypot(re,im)*cos(0)':win_size=512:overlap=0.75")
	case "echo":
		out = append(out, "aecho=0.8:0.88:60:0.4")
	}
	return out
}

// ---------- 准备：探测素材、预处理倒放 ----------

type prepared struct {
	vis   map[string]*visClip
	auds  []*audClip
	warns []string
}

func (e *Engine) prepareRender(ctx context.Context, spec *RenderSpec, progress func(string, float64)) (*prepared, error) {
	p := spec.Project
	spec.ctx = ctx
	out := &prepared{vis: map[string]*visClip{}}
	infos := map[string]*srcInfo{}
	get := func(path string) (*srcInfo, error) {
		if i, ok := infos[path]; ok {
			return i, nil
		}
		i, err := e.probeSrc(ctx, path)
		if err != nil {
			return nil, err
		}
		infos[path] = i
		return i, nil
	}
	revDir := filepath.Join(spec.WorkDir, "rev")
	unused := func(t *Track, c *Clip) bool {
		return spec.ToUs > 0 && (c.StartUs >= spec.ToUs || c.EndUs()+tailUs(t, c) <= spec.FromUs)
	}
	nRev := 0
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if !unused(t, c) && c.Reversed && (c.Kind == "video" || c.Kind == "audio") {
				nRev++
			}
		}
	}
	doneRev := 0
	spans, rough, err := e.duckSpans(ctx, p, true)
	if err != nil {
		return nil, err
	}
	if note := roughNote(rough); note != "" && spec.voices == nil {
		out.warns = append(out.warns, note)
	}
	if spec.voices != nil {
		spans = *spec.voices
	}
	for ti := len(p.Tracks) - 1; ti >= 0; ti-- {
		t := p.Tracks[ti]
		for _, c := range t.Clips {
			if unused(t, c) {
				continue
			}
			if c.Kind == "text" || c.Kind == "caption" || c.Kind == "solid" {
				if c.Kind == "solid" && t.Kind == TrackVideo && !t.Hidden {
					out.vis[c.ID] = &visClip{clip: withAnim(c), info: &srcInfo{}}
				}
				continue
			}
			m := p.FindMedia(c.MediaID)
			if m == nil {
				continue
			}
			if _, err := os.Stat(m.Path); err != nil {
				return nil, fmt.Errorf("素材丢失：%s（%s）", m.Name, m.Path)
			}
			info, err := get(m.Path)
			if err != nil {
				return nil, err
			}
			path, inUs := m.Path, c.InUs
			rev := false
			if c.Reversed && (c.Kind == "video" || c.Kind == "audio") {
				progress(fmt.Sprintf("倒放预处理 %d/%d", doneRev+1, nRev), float64(doneRev)/float64(nRev))
				speed := c.Speed
				if speed <= 0 {
					speed = 1
				}
				// 倒放片段的「出点之后」是入点之前的素材，一起倒好
				more := min(c.InUs, int64(math.Ceil(float64(tailUs(t, c))*speedAt(c, float64(c.DurationUs)))))
				rp, err := e.reverseSegment(ctx, m.Path, info, float64(c.InUs-more)/1e6, float64(sourceSpan(c)+more)/1e6, revDir)
				if err != nil {
					return nil, fmt.Errorf("倒放处理失败：%w", err)
				}
				doneRev++
				path, inUs, rev = rp, 0, true
				if info, err = get(rp); err != nil {
					return nil, err
				}
			}
			isVisual := t.Kind == TrackVideo && !t.Hidden && (c.Kind == "video" || c.Kind == "image" || c.Kind == "freeze") && (info.HasVideo || c.Kind == "image")
			if isVisual {
				if m.packed {
					i := *info
					i.Alpha, info = true, &i
				}
				out.vis[c.ID] = &visClip{clip: withAnim(c), media: m, info: info, path: path, inUs: inUs, rev: rev}
			}
			hearable := !trackSilent(p, t) && info.HasAudio && c.Kind != "freeze" && c.Kind != "image" && (c.Volume > 0 || hasKeys(c, "volume")) &&
				(t.Kind == TrackAudio || (t.Kind == TrackVideo && !t.Hidden && c.Kind == "video"))
			if hearable {
				out.auds = append(out.auds, &audClip{clip: c, path: path, inUs: inUs, start: info.Start, gain: dbGain(t.VolumeDB), duck: duckKeys(spans.of(c), c)})
			}
		}
	}
	return out, nil
}

// reverseSegment 把源素材的一段分块倒放成中间文件（内存可控），返回文件路径。
func (e *Engine) reverseSegment(ctx context.Context, src string, info *srcInfo, inSec, spanSec float64, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	key := cacheKey(src, ff(inSec), ff(spanSec))
	out := filepath.Join(dir, key+".mkv")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	const chunk = 4.0
	n := int(math.Ceil(spanSec / chunk))
	if n < 1 {
		n = 1
	}
	var parts []string
	for i := n - 1; i >= 0; i-- { // 从后往前
		st := inSec + float64(i)*chunk
		ln := math.Min(chunk, inSec+spanSec-st)
		if ln <= 0.001 {
			continue
		}
		part := filepath.Join(dir, fmt.Sprintf("%s_%03d.mkv", key, i))
		args := []string{"-hide_banner", "-loglevel", "error", "-y", "-ss", ff(st), "-t", ff(ln), "-i", src}
		if info.HasVideo {
			args = append(args, "-vf", "reverse", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "12", "-pix_fmt", "yuv420p")
		} else {
			args = append(args, "-vn")
		}
		if info.HasAudio {
			args = append(args, "-af", "areverse", "-c:a", "pcm_s16le")
		} else {
			args = append(args, "-an")
		}
		args = append(args, part)
		if _, err := ffOut(ctx, e, args...); err != nil {
			return "", err
		}
		parts = append(parts, part)
	}
	list := filepath.Join(dir, key+".txt")
	var b strings.Builder
	for _, p := range parts {
		fmt.Fprintf(&b, "file %s\n", fq2concat(p))
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	if o, err := ffOut(ctx, e, "-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", list, "-c", "copy", out); err != nil {
		return "", fmt.Errorf("%v %s", err, lastLine(o))
	}
	for _, p := range parts {
		_ = os.Remove(p)
	}
	return out, nil
}

// fq2concat：concat 列表里的文件名（单引号包裹）。
func fq2concat(p string) string {
	return "'" + strings.ReplaceAll(filepath.ToSlash(p), "'", `'\''`) + "'"
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	return s
}

// opacityCommands 生成 sendcmd 内容：片段这一段（自 localFrom 起 span 秒）每帧的不透明度，只在变化时下发。
func opacityCommands(c *Clip, target string, localFrom, span float64, fps int) (string, float64) {
	var b strings.Builder
	n := int(math.Ceil(span*float64(fps))) + 1
	last := -1.0
	first := 1.0
	for i := 0; i <= n; i++ {
		ts := float64(i) / float64(fps)
		v := clampProp("opacity", AnimValue(c, "opacity", int64(math.Round((localFrom+ts)*1e6))))
		if i == 0 {
			first = v
		}
		if math.Abs(v-last) < 0.002 {
			continue
		}
		last = v
		fmt.Fprintf(&b, "%s %s aa %s;\n", ff(ts), target, ff(v))
	}
	return b.String(), first
}

// writeAux 把辅助文件写进工作目录，返回路径（失败返回空）。
func writeAux(dir, name, content string) string {
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return ""
	}
	return path
}

// frameEffectChain：特效轨的整幅画面特效（与预览 Player 的 applyFrameFx 对应）。t 是段内时间，segT 是段起点的全局秒数。
func frameEffectChain(effects []string, caps *ffCaps, W, H, fps int, segT float64) []string {
	var chain []string
	has := func(f string) bool { return caps == nil || caps.Filters[f] }
	gt := fmt.Sprintf("(t+%s)", ff(segT))
	for _, f := range effects {
		switch f {
		case "blur":
			chain = append(chain, fmt.Sprintf("gblur=sigma=%s", ff(float64(H)/60)))
		case "glow":
			chain = append(chain, "eq=brightness=0.07:contrast=1.05:saturation=1.3")
		case "rgb", "glitch":
			if has("rgbashift") {
				d := int(math.Max(3, float64(H)/180))
				if f == "glitch" {
					d *= 2
				}
				chain = append(chain, fmt.Sprintf("rgbashift=rh=%d:bh=%d", -d, d))
			}
			if f == "glitch" {
				chain = append(chain, "noise=alls=18:allf=t+u")
			}
		case "grain":
			chain = append(chain, "noise=alls=20:allf=t+u")
		case "vignette":
			chain = append(chain, "vignette=angle=PI/4")
		case "shake":
			// 抖动：放大 6% 后按时间左右上下晃动
			m := 0.06
			cw, ch := even(float64(W)*(1-m)), even(float64(H)*(1-m))
			x := fmt.Sprintf("(iw-ow)/2+(iw-ow)/2*sin(%s*37)", gt)
			y := fmt.Sprintf("(ih-oh)/2+(ih-oh)/2*cos(%s*29)", gt)
			chain = append(chain, fmt.Sprintf("crop=%d:%d:%s:%s", cw, ch, fe(x), fe(y)), fmt.Sprintf("scale=%d:%d", W, H))
		case "pulse":
			// 心跳：每秒一次轻微放大
			k := fmt.Sprintf("(1+0.05*abs(sin(PI*%s)))", gt)
			chain = append(chain, fmt.Sprintf("scale=w=%s:h=%s:eval=frame", fe(fmt.Sprintf("%d*%s", W, k)), fe(fmt.Sprintf("%d*%s", H, k))),
				fmt.Sprintf("crop=%d:%d", W, H))
		}
	}
	return chain
}
