package cut

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
)

// 蒙版：只露出片段画面的一部分。几何和透明度的算法与界面 editor/mask/shape.ts 相同，
// testdata/mask_vectors.json 让两边逐项对照。画进成片的部分见 mask_render.go。

// Mask 贴在片段画面上（裁剪之后、位置缩放旋转之前），所以会跟着画面一起移动、缩放、旋转。
type Mask struct {
	Shape    string  `json:"shape"`              // linear | mirror | circle | rect | heart | star
	X        float64 `json:"x"`                  // 中心，相对画面半宽，向右为正
	Y        float64 `json:"y"`                  // 中心，相对画面半高，向上为正
	W        float64 `json:"w,omitempty"`        // 宽，占画面宽的比例。矩形、镜面用；镜面 0 = 两端不限
	H        float64 `json:"h,omitempty"`        // 高，占画面高的比例；圆形、爱心、星形的大小就是它，宽按形状等比
	Rotation float64 `json:"rotation,omitempty"` // 顺时针，角度
	Feather  float64 `json:"feather,omitempty"`  // 0..1
	Round    float64 `json:"round,omitempty"`    // 矩形圆角 0..1，1 = 短边是半圆
	Invert   bool    `json:"invert,omitempty"`
}

var maskNames = map[string]string{"linear": "线性", "mirror": "镜面", "circle": "圆形", "rect": "矩形", "heart": "爱心", "star": "星形"}

// MaskProps：可以打关键帧的蒙版参数。
var MaskProps = []string{"maskX", "maskY", "maskW", "maskH", "maskRotation", "maskFeather"}

const maxMaskSize = 5.0

func clampMaskProp(prop string, v float64) float64 {
	switch prop {
	case "maskX", "maskY":
		return math.Max(-2, math.Min(2, v))
	case "maskW", "maskH":
		return math.Max(0.01, math.Min(maxMaskSize, v))
	case "maskRotation":
		return math.Max(-3600, math.Min(3600, v))
	case "maskFeather":
		return math.Max(0, math.Min(1, v))
	}
	return v
}

func maskBase(m *Mask, prop string) float64 {
	if m == nil {
		return 0
	}
	switch prop {
	case "maskX":
		return m.X
	case "maskY":
		return m.Y
	case "maskW":
		return m.W
	case "maskH":
		return m.H
	case "maskRotation":
		return m.Rotation
	case "maskFeather":
		return m.Feather
	}
	return 0
}

// maskUses：这种形状有没有这个参数。
func maskUses(shape, prop string) bool {
	switch prop {
	case "maskW":
		return shape == "rect" || shape == "mirror"
	case "maskH":
		return shape != "linear"
	}
	return true
}

func canMask(c *Clip) bool {
	return c.Kind == "video" || c.Kind == "image" || c.Kind == "freeze" || c.Kind == "solid" || c.Kind == "effect"
}

// patchMask 按 patch 改蒙版：null 清除（连同蒙版关键帧），否则只改给出的字段；没有蒙版时要先给 shape。
func patchMask(c *Clip, raw json.RawMessage) error {
	if strings.TrimSpace(string(raw)) == "null" {
		c.Mask = nil
		c.Keyframes = dropMaskKeys(c.Keyframes, func(string) bool { return false })
		return nil
	}
	if !canMask(c) {
		return errors.New("只有视频、图片和纯色片段可以加蒙版")
	}
	var given map[string]json.RawMessage
	if err := json.Unmarshal(raw, &given); err != nil {
		return fmt.Errorf("mask 格式错误: %w", err)
	}
	m := Mask{}
	if c.Mask != nil {
		m = *c.Mask
	}
	old := m.Shape
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("mask 字段错误: %w", err)
	}
	if maskNames[m.Shape] == "" {
		return errors.New("蒙版形状要填 linear（线性）、mirror（镜面）、circle（圆形）、rect（矩形）、heart（爱心）或 star（星形）")
	}
	hasW := false
	for k := range given {
		hasW = hasW || strings.EqualFold(k, "w")
	}
	if m.Shape != old && !hasW {
		m.W = 0 // 换形状：镜面默认两端不限，矩形的宽跟高走
	}
	normalizeMask(&m)
	c.Mask = &m
	c.Keyframes = dropMaskKeys(c.Keyframes, func(prop string) bool { return maskUses(m.Shape, prop) && !(prop == "maskW" && m.W == 0) })
	return nil
}

func dropMaskKeys(keys []Keyframe, keep func(string) bool) []Keyframe {
	var out []Keyframe
	for _, k := range keys {
		if !isMaskProp(k.Property) || keep(k.Property) {
			out = append(out, k)
		}
	}
	return out
}

// normalizeMask 把参数收进合法范围，去掉这种形状用不到的。
func normalizeMask(m *Mask) {
	m.X, m.Y = clampMaskProp("maskX", m.X), clampMaskProp("maskY", m.Y)
	m.Rotation, m.Feather = clampMaskProp("maskRotation", m.Rotation), clampMaskProp("maskFeather", m.Feather)
	m.Round = math.Max(0, math.Min(1, m.Round))
	if m.H <= 0 {
		m.H = 0.5
	}
	m.H = clampMaskProp("maskH", m.H)
	switch {
	case m.Shape == "rect" && m.W <= 0:
		m.W = m.H
	case m.Shape == "mirror" && m.W <= 0:
		m.W = 0
	case !maskUses(m.Shape, "maskW"):
		m.W = 0
	default:
		m.W = clampMaskProp("maskW", m.W)
	}
	if m.Shape != "rect" {
		m.Round = 0
	}
}

func isMaskProp(p string) bool {
	for _, k := range MaskProps {
		if k == p {
			return true
		}
	}
	return false
}

// maskKeyable：这个片段的蒙版能不能给这个参数打关键帧。
func maskKeyable(c *Clip, prop string) error {
	switch {
	case !isMaskProp(prop):
		return nil
	case c.Mask == nil:
		return errors.New("先给片段加上蒙版，再打蒙版关键帧")
	case !maskUses(c.Mask.Shape, prop):
		return fmt.Errorf("%s蒙版没有这个参数", maskNames[c.Mask.Shape])
	case prop == "maskW" && c.Mask.W == 0:
		return errors.New("镜面两端不限时没有宽度，先设置 w")
	}
	return nil
}

// maskAt 是片段内 local 时刻的蒙版：有关键帧的参数按关键帧。
func maskAt(c *Clip, local int64) Mask {
	m := *c.Mask
	v := func(prop string, p *float64) {
		if hasKeys(c, prop) {
			*p = clampMaskProp(prop, AnimValue(c, prop, local))
		}
	}
	v("maskX", &m.X)
	v("maskY", &m.Y)
	v("maskW", &m.W)
	v("maskH", &m.H)
	v("maskRotation", &m.Rotation)
	v("maskFeather", &m.Feather)
	return m
}

// ---------- 几何 ----------

// maskGeo 是蒙版放到 w×h 像素画面上的样子。坐标 x 向右、y 向下。
type maskGeo struct {
	shape    string
	cx, cy   float64
	cos, sin float64
	hw, hh   float64 // 半宽、半高；hw < 0 = 不限
	r        float64 // 圆角半径；星形的外接圆半径；爱心的单位长度
	in, out  float64 // 边缘往里、往外各过渡多少像素
	invert   bool
	star     [10][2]float64
}

const heartH = 0.75 + math.Sqrt2/4 // 爱心由边长 √½ 的斜放正方形和两个半圆拼成，这是它的高

func newMaskGeo(m Mask, w, h float64) *maskGeo {
	a := m.Rotation * math.Pi / 180
	g := &maskGeo{shape: m.Shape, cx: w/2 + m.X*w/2, cy: h/2 - m.Y*h/2, cos: math.Cos(a), sin: math.Sin(a), hw: m.W * w / 2, hh: m.H * h / 2, invert: m.Invert}
	deep := math.Inf(1) // 最里面离边缘多远：羽化再大，形状正中也保持不透明
	switch m.Shape {
	case "mirror":
		deep = g.hh
		if m.W == 0 {
			g.hw = -1
		} else {
			deep = math.Min(g.hw, g.hh)
		}
	case "circle":
		deep = g.hh
	case "rect":
		deep = math.Min(g.hw, g.hh)
		g.r = m.Round * deep
	case "heart":
		g.r = 2 * g.hh / heartH
		deep = g.r * (math.Sqrt2 - 1)
	case "star":
		g.r = 2 * g.hh / (1 + math.Cos(math.Pi/5))
		k := math.Cos(2*math.Pi/5) / math.Cos(math.Pi/5) // 五角星凹角到中心的距离
		deep = g.r * math.Cos(2*math.Pi/5)
		for i := range g.star {
			r := g.r
			if i%2 == 1 {
				r *= k
			}
			t := float64(i) * math.Pi / 5
			g.star[i] = [2]float64{r * math.Sin(t), g.r - g.hh - r*math.Cos(t)}
		}
	}
	f := m.Feather * math.Min(w, h) / 2
	g.in, g.out = math.Max(0.5, math.Min(f, deep)), math.Max(0.5, f)
	return g
}

// segDist2：点到线段距离的平方。
func segDist2(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/l))
	}
	ex, ey := px-ax-t*dx, py-ay-t*dy
	return ex*ex + ey*ey
}

// dist：点到形状边缘的距离，里面为负。
func (g *maskGeo) dist(px, py float64) float64 {
	dx, dy := px-g.cx, py-g.cy
	x, y := dx*g.cos+dy*g.sin, dy*g.cos-dx*g.sin
	switch g.shape {
	case "linear": // 默认露出线的上面
		return y
	case "mirror":
		if g.hw < 0 {
			return math.Abs(y) - g.hh
		}
	case "circle":
		return math.Hypot(x, y) - g.hh
	case "heart":
		u, v := math.Abs(x)/g.r, (g.hh-y)/g.r // 尖角在原点，v 向上
		if u+v > 1 {
			return (math.Hypot(u-0.25, v-0.75) - math.Sqrt2/4) * g.r
		}
		d := math.Sqrt(math.Min(segDist2(u, v, 0, 0, 0.5, 0.5), u*u+(v-1)*(v-1))) * g.r
		if v > u {
			d = -d
		}
		return d
	case "star":
		d, in := math.Inf(1), false
		for i := range g.star {
			a, b := g.star[i], g.star[(i+1)%10]
			d = math.Min(d, segDist2(x, y, a[0], a[1], b[0], b[1]))
			if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
				in = !in
			}
		}
		if d = math.Sqrt(d); in {
			d = -d
		}
		return d
	}
	qx, qy := math.Abs(x)-g.hw+g.r, math.Abs(y)-g.hh+g.r
	return math.Min(math.Max(qx, qy), 0) + math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) - g.r
}

// alpha：离边缘 d 处的不透明度 0..255。边缘正中是一半，往两边平滑过渡。
func (g *maskGeo) alpha(d float64) byte {
	t := 0.5
	if d < 0 {
		t = math.Min(1, 0.5-0.5*d/g.in)
	} else {
		t = math.Max(0, 0.5-0.5*d/g.out)
	}
	v := byte(math.Floor(t*t*(3-2*t)*255 + 0.5))
	if g.invert {
		v = 255 - v
	}
	return v
}

// raster 画出 w×h 的灰度图。先按方块看离边缘多远，整块在里面或外面的直接填满，靠近边缘的切小再看，最后只逐点算边缘。
func (g *maskGeo) raster(buf []byte, w, h int) {
	full, none := g.alpha(math.Inf(-1)), g.alpha(math.Inf(1))
	var fill func(bx, by, n int)
	fill = func(bx, by, n int) {
		x1, y1 := min(bx+n, w), min(by+n, h)
		half := float64(n) / 2
		d := g.dist(float64(bx)+half, float64(by)+half)
		v := none
		if d < 0 {
			v = full
		}
		if reach := half * math.Sqrt2; d > g.out+reach || d < -g.in-reach {
			for y := by; y < y1; y++ {
				row := buf[y*w+bx : y*w+x1]
				for i := range row {
					row[i] = v
				}
			}
			return
		}
		if n > 4 {
			for y := by; y < y1; y += n / 4 {
				for x := bx; x < x1; x += n / 4 {
					fill(x, y, n/4)
				}
			}
			return
		}
		for y := by; y < y1; y++ {
			for x := bx; x < x1; x++ {
				buf[y*w+x] = g.alpha(g.dist(float64(x)+0.5, float64(y)+0.5))
			}
		}
	}
	for by := 0; by < h; by += 64 {
		for bx := 0; bx < w; bx += 64 {
			fill(bx, by, 64)
		}
	}
}

// ---------- 剪映草稿 ----------

// 剪映蒙版的结构、名称和资源 ID 参照开源项目 pyJianYingDraft（Apache-2.0，GuanYixuan/pyJianYingDraft）0.3.1。
var jyMasks = map[string]struct {
	name, resourceType, resourceID string
	aspect                         float64
}{
	"linear": {"线性", "line", "6791652175668843016", 1},
	"mirror": {"镜面", "mirror", "6791699060140020232", 1},
	"circle": {"圆形", "circle", "6791700663249146381", 1},
	"rect":   {"矩形", "rectangle", "6791700809454195207", 1},
	"heart":  {"爱心", "geometric_shape", "6794051276482023949", 1.115},
	"star":   {"星形", "geometric_shape", "6794051169434997255", 1.05},
}

// mask 写入片段的蒙版。剪映 5.9 等旧版读 materials.masks，新版读 materials.common_mask，两处用同一个 ID。
func (w *jyWriter) mask(seg map[string]any, c *Clip, srcW, srcH int) {
	if c.Mask == nil || srcW <= 0 || srcH <= 0 {
		return
	}
	m := maskAt(c, 0)
	if hasKeys(c, MaskProps...) {
		w.note("蒙版关键帧没有写入剪映草稿，蒙版按片段开头的样子写入，可在剪映「蒙版」里重新打关键帧")
	}
	if m.Feather > 0 {
		w.note("蒙版羽化的数值已写入剪映草稿，剪映里过渡的宽窄会有差别")
	}
	pw, ph := float64(srcW), float64(srcH)
	if cr := c.Crop; cr != nil {
		pw, ph = pw*(1-cr.L-cr.R), ph*(1-cr.T-cr.B)
	}
	shape := m.Shape
	if shape == "mirror" && m.W > 0 {
		shape = "rect" // 剪映的镜面两端不限，限了宽度的等于矩形
	}
	meta := jyMasks[shape]
	width := m.W
	if shape != "rect" {
		width = m.H * ph * meta.aspect / pw
	}
	id := jyHexID()
	entry := func() map[string]any {
		return map[string]any{
			"config": map[string]any{"aspectRatio": meta.aspect, "centerX": m.X, "centerY": m.Y, "feather": m.Feather, "height": m.H,
				"invert": m.Invert, "rotation": m.Rotation, "roundCorner": m.Round, "width": width},
			"id": id, "name": meta.name, "platform": "all", "position_info": "", "resource_type": meta.resourceType, "resource_id": meta.resourceID, "type": "mask"}
	}
	w.addMat("masks", entry())
	n := entry()
	n["config"].(map[string]any)["expansion"] = 0.0
	for k, v := range map[string]any{"category": "video", "category_id": "jichu", "category_name": "基础", "is_old_version": false, "loader_work_space": "",
		"panel": "", "source_platform": 0, "track_segment": "", "text_config": map[string]any{"align_type": 15, "bold_width": 0.0, "char_spacing": 0.0,
			"content": "", "font_name": "", "font_path": "", "font_resource_id": "", "font_size": 15.0, "has_underline": false, "italic_degree": 0, "line_gap": 0.0, "scale": 1.0}} {
		n[k] = v
	}
	w.addMat("common_mask", n)
	refs(seg, id)
}

func maskFile(dir, id string, from int64) string {
	return filepath.Join(dir, fmt.Sprintf("mask-%s-%d.png", strings.ReplaceAll(id, ":", "-"), from))
}
