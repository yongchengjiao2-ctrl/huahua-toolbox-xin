package cut

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// 三段调色：阴影、中间调、高光，各有一个偏色轮和一个明暗。
// 公式和系数搬自 AIYOUMOVIE（MIT，yubowen123/AIYOUMOVIE@d5729aa，Editroom/Model/ColorGrade.swift，
// 许可见 internal/cutgw/agentskills/LICENSE-AIYOUMOVIE）。数值不要改，testdata/tone_vectors.json 由原文求值得出。
// 界面 editor/tone.ts 是同一套算法。

const (
	wheelReach = 0.22 // 轮推到边时的偏移
	levelReach = 0.2  // 明暗推满时的偏移
	toneCube   = 33   // 查找表每轴点数；公式是亮度的二次式，插值误差不到 0.1 级
)

// WheelPoint 色轮里的位置：x 向右、y 向下，半径不超过 1。红在 0°，绿在 120°，蓝在 240°。
type WheelPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func (w *WheelPoint) offset() [3]float64 {
	if w == nil {
		return [3]float64{}
	}
	m := math.Min(1, math.Sqrt(w.X*w.X+w.Y*w.Y)) * wheelReach
	if !(m > 0) {
		return [3]float64{}
	}
	a, third := math.Atan2(w.Y, w.X), 2*math.Pi/3
	return [3]float64{math.Cos(a) * m, math.Cos(a-third) * m, math.Cos(a+third) * m}
}

// toneCurve 各通道在阴影、中间调、高光三段的偏移。
type toneCurve [3][3]float64

func toneOf(g *Grade) (toneCurve, bool) {
	var out toneCurve
	if g == nil {
		return out, false
	}
	used := false
	for i, part := range []struct {
		wheel *WheelPoint
		level float64
	}{{g.ShadowWheel, g.Shadows}, {g.MidtoneWheel, g.Midtones}, {g.HighlightWheel, g.Highlights}} {
		o := part.wheel.offset()
		level := math.Min(1, math.Max(-1, part.level)) * levelReach
		for c := range o {
			out[i][c] = o[c] + level
			used = used || out[i][c] != 0
		}
	}
	return out, used
}

func (t toneCurve) apply(rgb [3]float64) [3]float64 {
	l := math.Min(1, math.Max(0, 0.2126*rgb[0]+0.7152*rgb[1]+0.0722*rgb[2]))
	sh, mid := 1-l, 4*l*(1-l)
	for c := range rgb {
		rgb[c] += t[0][c]*sh + t[1][c]*mid + t[2][c]*l
	}
	return rgb
}

// cubeText 查找表。超出 0..1 的值原样写，由滤镜在插值之后截断，边缘才准。
func (t toneCurve) cubeText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "LUT_3D_SIZE %d\n", toneCube)
	const n = toneCube - 1
	for bl := 0; bl <= n; bl++ {
		for g := 0; g <= n; g++ {
			for r := 0; r <= n; r++ {
				v := t.apply([3]float64{float64(r) / n, float64(g) / n, float64(bl) / n})
				fmt.Fprintf(&b, "%.6f %.6f %.6f\n", v[0], v[1], v[2])
			}
		}
	}
	return b.String()
}

// toneFilter 写出查找表并返回滤镜。几段画面会同时渲染，用内容命名并改名落位，不会读到写了一半的文件。
func toneFilter(g *Grade, dir string) string {
	t, ok := toneOf(g)
	if !ok {
		return ""
	}
	if dir == "" {
		dir = os.TempDir()
	}
	sum := sha1.Sum([]byte(fmt.Sprint(t)))
	path := filepath.Join(dir, "tone-"+hex.EncodeToString(sum[:8])+".cube")
	if _, err := os.Stat(path); err != nil {
		f, err := os.CreateTemp(dir, "tone-*.tmp")
		if err != nil {
			return ""
		}
		_, err = f.WriteString(t.cubeText())
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(f.Name(), path)
		}
		if err != nil {
			_ = os.Remove(f.Name())
			return ""
		}
	}
	return "lut3d=file=" + fq(path) + ":interp=trilinear"
}

func normalizeTone(g *Grade) {
	for _, v := range []*float64{&g.Shadows, &g.Midtones, &g.Highlights} {
		*v = math.Min(1, math.Max(-1, *v))
	}
	for _, w := range []**WheelPoint{&g.ShadowWheel, &g.MidtoneWheel, &g.HighlightWheel} {
		p := *w
		if p == nil {
			continue
		}
		if r := math.Hypot(p.X, p.Y); r > 1 {
			p.X, p.Y = p.X/r, p.Y/r
		}
		if p.X == 0 && p.Y == 0 {
			*w = nil
		}
	}
}
