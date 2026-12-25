package cut

import (
	"encoding/json"
	"strings"
)

// 片段上滤镜的强度。以前这个数值存了却没有用，大于 0 就是全强度；改成按数值生效后，
// 老工程的画面不能变，所以新写入的带 LookMix 标记，没有标记的照旧。界面上老数据显示 100%。

// lookLevel 是滤镜实际生效的强度 0..1。
func lookLevel(g *Grade) float64 {
	switch {
	case g == nil || g.Intensity <= 0:
		return 0
	case !g.LookMix || g.Intensity > 1:
		return 1
	}
	return g.Intensity
}

// markLook 在 set_clip 合并了 patch 里的 grade 以后调用：写了滤镜或强度的，从此按数值生效。
// 写明了 lookMix 的照写（套用老预设时是 false）。was 是合并之前的。
func markLook(g *Grade, was *Grade, patch json.RawMessage) {
	if g == nil {
		return
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(patch, &raw)
	has := map[string]bool{}
	for k := range raw {
		has[strings.ToLower(k)] = true
	}
	if !has["lookmix"] && (has["look"] || has["intensity"]) {
		old := was != nil && was.Look != "" && !was.LookMix
		// 读出整套调色、改了别的再写回来：滤镜没动，画面也不能动
		echo := old && has["look"] && has["intensity"] && len(has) > 2 && g.Look == was.Look && g.Intensity == was.Intensity
		if !echo {
			if !has["intensity"] && (was == nil || !was.LookMix) {
				g.Intensity = 1 // 只换滤镜，没说强度
			}
			g.LookMix = true
		}
	}
	if g.Look == "" {
		g.LookMix = false
	}
}
