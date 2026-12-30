package cut

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Units match Inspector. A bare 106 on the scale control means 106%.
// Only these typed fields can be assigned. Text is never evaluated as JSON.
type studioNumber struct {
	names, target, group, key string
	div, low, high            float64
}

var studioNumbers = []studioNumber{
	{"缩放|缩放比例|缩放大小|画面大小|放大到|放大至|缩小到|缩小至|scale", "visual", "transform", "scale", 100, 1, 2000},
	{"位置x|x位置|横向位置|水平位置|x轴", "visual", "transform", "x", 100, -200, 200},
	{"位置y|y位置|纵向位置|垂直位置|y轴", "visual", "transform", "y", 100, -200, 200},
	{"旋转|旋转角度|角度", "visual", "transform", "rotation", 1, -3600, 3600},
	{"不透明度|透明度", "visual", "transform", "opacity", 100, 0, 100},
	{"曝光|曝光度|亮度", "picture", "grade", "exposure", 100, -100, 100},
	{"对比度|对比", "picture", "grade", "contrast", 100, -100, 100},
	{"饱和度|饱和", "picture", "grade", "saturation", 100, -100, 100},
	{"色温", "picture", "grade", "temperature", 100, -100, 100},
	{"色调", "picture", "grade", "tint", 100, -100, 100},
	{"高光|亮部", "picture", "grade", "highlights", 100, -100, 100},
	{"中间调|中间色", "picture", "grade", "midtones", 100, -100, 100},
	{"阴影|暗部", "picture", "grade", "shadows", 100, -100, 100},
	{"美颜|磨皮|柔肤|美颜强度", "picture", "grade", "beauty", 100, 0, 100},
	{"锐度|锐化", "picture", "grade", "sharpen", 100, 0, 100},
	{"暗角", "picture", "grade", "vignette", 100, 0, 100},
	{"滤镜强度", "picture", "grade", "intensity", 100, 0, 100},
	{"裁左|左裁|左边裁剪|裁剪左边|左侧裁剪|左边裁掉", "picture", "crop", "l", 100, 0, 90},
	{"裁右|右裁|右边裁剪|裁剪右边|右侧裁剪|右边裁掉", "picture", "crop", "r", 100, 0, 90},
	{"裁上|上裁|上边裁剪|裁剪上边|顶部裁剪|上边裁掉", "picture", "crop", "t", 100, 0, 90},
	{"裁下|下裁|下边裁剪|裁剪下边|底部裁剪|下边裁掉", "picture", "crop", "b", 100, 0, 90},
	{"羽化|羽化程度|蒙版羽化", "picture", "mask", "feather", 100, 0, 100},
	{"蒙版大小|蒙版高度", "picture", "mask", "h", 100, 1, 500},
	{"蒙版宽度", "picture", "mask", "w", 100, 1, 500},
	{"蒙版圆角|圆角", "picture", "mask", "round", 100, 0, 100},
	{"蒙版位置x|蒙版x", "picture", "mask", "x", 100, -200, 200},
	{"蒙版位置y|蒙版y", "picture", "mask", "y", 100, -200, 200},
	{"蒙版旋转", "picture", "mask", "rotation", 1, -3600, 3600},
	{"字号|字体大小|字大小|大小", "text", "style", "size", 1000, 20, 200},
	{"字距|字间距", "text", "style", "letterSpacing", 100, -20, 100},
	{"行距|行间距", "text", "style", "lineHeight", 1, .8, 3},
	{"描边宽度|描边粗细", "text", "style", "strokeWidth", 100, 0, 50},
	{"阴影模糊|阴影强度", "text", "style", "shadowBlur", 100, 0, 100},
	{"音量|响度", "audio", "", "volume", 100, 0, 400},
	{"淡入|淡入时长", "audio", "", "fadeInUs", 1, 0, 10},
	{"淡出|淡出时长", "audio", "", "fadeOutUs", 1, 0, 10},
	{"人声闪避|闪避|人声压低", "audio", "", "duckDb", 1, -60, 0},
	{"特效强度|效果强度", "fx", "", "strength", 100, 0, 100},
}

const numStudio = `[+-]?(?:[0-9]{1,6}(?:\.[0-9]{1,5})?|\.[0-9]{1,5})`
const setStudio = `(?:数值|参数|值|为|成|到|至|是|调|改|设置|设定|设|均|都|统一|调节|调整|调低|调高|调快|调慢|变|换|改动|=|:)*`

var (
	studioValue  = regexp.MustCompile(`^(.{0,8}?(?:色调|中间调)|.+?)` + setStudio + `(` + numStudio + `)(%|度|°|秒|s|毫秒|ms|db|分贝|倍|x|号|px)?$`)
	studioSpeed  = regexp.MustCompile(`^(?:视频|音频|播放|片段|画面|镜头|正常|常规|整体|主轨|总|的|所有|统一|都|调整|调|设置|改)*(?:(?:变速|播放速度|速度|倍速|加速|减速|快放|慢放)` + setStudio + `(` + numStudio + `)(倍速|倍|x|%)?|` + setStudio + `(` + numStudio + `)(倍速|倍|x)(?:播放|变速)?)$`)
	studioLead   = regexp.MustCompile(`^(?:(?:片段|素材|视频|镜头|画面|图像|图片|文字|字幕|字体|音频|声音|原声|背景音乐|音乐|配乐|bgm|音效|调色|色彩|画布|整体)(?:的)?){1,3}`)
	studioColor  = regexp.MustCompile(`^(字幕|文字|字体|画面)?(文字|字体|颜色|字色|描边|背景|底色|阴影|高亮|背景填充|填充)(?:色|颜色)?` + setStudio + `(#[a-f0-9]{6}|[红黄蓝绿白黑橙粉紫青金灰]色?|透明|无)$`)
	studioRatio  = regexp.MustCompile(`^(?:项目|画布|视频|画面|屏幕)?(?:宽高比|比例|尺寸|画幅)?` + setStudio + `(9:16|16:9|1:1|3:4|4:3|21:9|原比例|原始比例|横屏|竖屏|正方形)$`)
	studioKey    = regexp.MustCompile(`^(?:在|打上|打|加|添加|设置|插入|给)*(开头|结尾|片头|片尾|起点|终点|播放头|当前位置|第?[0-9]+(?:\.[0-9]+)?秒)(?:处|的|打上|添加|加|设置|一个|画面|视频|片段)*(缩放|旋转|不透明度|音量|位置[xy]|蒙版位置[xy]|蒙版羽化|蒙版旋转|蒙版宽度|蒙版高度)(?:关键帧)?` + setStudio + `(` + numStudio + `)(?:%|度|°)?(?:的)?(?:关键帧)?(线性|缓入缓出|缓入|缓出|定格)?$`)
	studioFreeze = regexp.MustCompile(`^(?:在|画面|视频|当前|位置|播放头|处|此处)*(?:定格|冻结)(?:画面|帧)?([0-9]+(?:\.[0-9]+)?)秒$`)
	studioMarker = regexp.MustCompile(`^(?:在|当前|位置|播放头|处|此处)*(?:打|添加|加|插入|新增)(?:个|一个)?标记(?:点)?(?:名为|:)?([^\\/:]{0,40})$`)
)

func studioFloat(v string) float64 { n, _ := strconv.ParseFloat(v, 64); return n }
func studioDict(vals ...string) map[string]string {
	m := make(map[string]string, len(vals)/2)
	for i := 0; i < len(vals); i += 2 {
		for _, a := range strings.Split(vals[i], "|") {
			m[a] = vals[i+1]
		}
	}
	return m
}
func studioRole(p string) string {
	switch {
	case strings.Contains(p, "音效"):
		return "sfx"
	case strings.Contains(p, "音乐") || strings.Contains(p, "配乐") || strings.Contains(p, "bgm"):
		return "music"
	default:
		return "audio"
	}
}
func (s *studioCommand) invalid(label string, low, high float64) bool {
	s.problem = fmt.Sprintf("%s请填写 %g 到 %g 之间的数值，未改动草稿。", label, low, high)
	return true
}
func (s *studioCommand) numeric(part string) bool {
	m := studioValue.FindStringSubmatch(part)
	if m == nil {
		return false
	}
	name, val, unit := m[1], studioFloat(m[2]), m[3]
	name = strings.ReplaceAll(name, "原生音量", "原声音量")
	short := studioLead.ReplaceAllString(name, "")
	if short == "" {
		short = name
	}
	if (short == "帧率" || short == "fps") && val == math.Trunc(val) {
		if !validFPS(int(val)) {
			s.problem = "请使用画布支持的帧率，例如 24、25、30 或 60。"
			return true
		}
		s.edit("set_project", "", "画布帧率 "+m[2], map[string]any{"fps": int(val)})
		return true
	}
	if (short == "短边" || short == "分辨率") && (val == 720 || val == 1080 || val == 1440 || val == 2160) {
		s.edit("set_project", "", "画布短边 "+m[2], map[string]any{"shortSide": int(val)})
		return true
	}
	if short == "背景模糊" || short == "模糊背景" || short == "背景填充模糊" {
		if val < 10 || val > 100 {
			return s.invalid("背景模糊", 10, 100)
		}
		s.patch("picture", part, map[string]any{"background": map[string]any{"kind": "blur", "blur": val / 100}})
		return true
	}
	if short == "左右各裁" || short == "左右裁剪" || short == "上下裁剪" || short == "上下各裁" || short == "四边各裁" {
		if val < 0 || val >= 50 {
			return s.invalid(short, 0, 49)
		}
		crop := map[string]any{}
		if !strings.Contains(short, "上下") {
			crop["l"], crop["r"] = val/100, val/100
		}
		if !strings.Contains(short, "左右") {
			crop["t"], crop["b"] = val/100, val/100
		}
		s.patch("picture", part, map[string]any{"crop": crop})
		return true
	}
	for _, f := range studioNumbers {
		if !strings.Contains("|"+f.names+"|", "|"+name+"|") && !strings.Contains("|"+f.names+"|", "|"+short+"|") {
			continue
		}
		if name == "大小" || strings.ContainsAny(name, "|") {
			return false
		}
		target := f.target
		switch target {
		case "visual":
			if strings.HasPrefix(name, "字幕") || strings.HasPrefix(name, "文字") {
				target = "text"
			} else if short != name {
				target = "picture"
			}
		case "audio":
			target = studioRole(name)
			if f.key == "volume" && unit == "" && (strings.HasPrefix(m[2], "-") || strings.HasPrefix(m[2], "+") || strings.Contains(name, "原声") && val <= 12) {
				unit = "db"
				part = fmt.Sprintf("原声音量 %g dB", val)
				s.levelNote = fmt.Sprintf("音量未标单位，按剪辑面板的 %g dB 预览。若是百分比，请在数值后加 %% 。", val)
				s.manualOnly = true
			}
		}
		switch unit {
		case "db", "分贝":
			if f.key == "volume" {
				if val < -60 || val > 12 {
					return s.invalid("分贝", -60, 12)
				}
				s.field(target, "", "volume", math.Pow(10, val/20), part)
				return true
			}
			if f.key != "duckDb" {
				return false
			}
		case "毫秒", "ms", "秒", "s":
			if !strings.HasSuffix(f.key, "Us") {
				return false
			}
			if unit == "毫秒" || unit == "ms" {
				val /= 1000
			}
		case "度", "°":
			if f.key != "rotation" {
				return false
			}
		case "倍", "x":
			if f.key == "scale" {
				val *= 100
			} else if f.key != "lineHeight" {
				return false
			}
		case "%":
			if f.div != 100 {
				return false
			}
		case "号":
			if f.key != "size" {
				return false
			}
		case "px":
			return false
		}
		if val < f.low || val > f.high {
			return s.invalid(name, f.low, f.high)
		}
		var value any = val / f.div
		if strings.HasSuffix(f.key, "Us") {
			value = int64(math.Round(val * float64(Second)))
		}
		if short == "透明度" {
			value = 1 - val/100
		}
		label := part
		if f.key == "scale" {
			label = fmt.Sprintf("缩放至 %g%%", val)
		}
		s.field(target, f.group, f.key, value, label)
		return true
	}
	return false
}

func (s *studioCommand) control(part string) bool {
	if part == "" {
		return false
	}
	if m := studioKey.FindStringSubmatch(part); m != nil && strings.Contains(part, "关键帧") {
		prop := studioDict("缩放", "scale", "旋转", "rotation", "位置x", "x", "位置y", "y", "不透明度", "opacity", "音量", "volume", "蒙版位置x", "maskX", "蒙版位置y", "maskY", "蒙版羽化", "maskFeather", "蒙版旋转", "maskRotation", "蒙版宽度", "maskW", "蒙版高度", "maskH")[m[2]]
		val := studioFloat(m[3])
		if prop != "rotation" && prop != "maskRotation" {
			val /= 100
		}
		if val != clampProp(prop, val) {
			s.problem = "关键帧数值超出可用范围。"
			return true
		}
		at := int64(0)
		switch m[1] {
		case "开头", "片头", "起点":
		case "结尾", "片尾", "终点":
			at = -1
		case "播放头", "当前位置":
			at = -2
		default:
			n := studioFloat(strings.TrimSuffix(strings.TrimPrefix(m[1], "第"), "秒"))
			if n > 86400 {
				return s.invalid("关键帧时间", 0, 86400)
			}
			at = int64(math.Round(n * float64(Second)))
		}
		target := "visual"
		if prop == "volume" {
			target = "audio"
		}
		s.edit("add_keyframe", target, part, map[string]any{"atUs": at, "property": prop, "value": val, "ease": studioDict("线性", "linear", "缓入缓出", "inout", "缓入", "in", "缓出", "out", "定格", "hold")[m[4]]})
		return true
	}
	if m := studioRatio.FindStringSubmatch(part); m != nil {
		ratio := m[1]
		if v := studioDict("竖屏", "9:16", "横屏", "16:9", "正方形", "1:1", "原比例|原始比例", RatioOriginal)[ratio]; v != "" {
			ratio = v
		}
		s.edit("set_project", "", "画布比例 "+ratio, map[string]any{"ratio": ratio})
		return true
	}
	if m := studioFreeze.FindStringSubmatch(part); m != nil {
		seconds := studioFloat(m[1])
		if seconds < .05 || seconds > 600 {
			return s.invalid("定格秒数", .05, 600)
		}
		s.edit("freeze_frame", "video", part, map[string]any{"durationUs": int64(math.Round(seconds * float64(Second)))})
		return true
	}
	if m := studioMarker.FindStringSubmatch(part); m != nil {
		s.edit("add_marker", "", "在播放头添加标记", map[string]any{"label": m[1]})
		return true
	}
	if m := studioSpeed.FindStringSubmatch(part); m != nil {
		v := studioFloat(m[1] + m[3])
		if m[2] == "%" {
			v /= 100
		}
		if v < .1 || v > 100 {
			return s.invalid("倍速", .1, 100)
		}
		s.edit("speed", "speed", fmt.Sprintf("速度 %g 倍", v), map[string]any{"speed": v})
		return true
	}
	if s.numeric(part) {
		return true
	}
	if m := studioColor.FindStringSubmatch(part); m != nil {
		col := studioDict("白", "#FFFFFF", "黑", "#000000", "红", "#FF4040", "黄", "#FFFF00", "蓝", "#0080FF", "绿", "#00FF00", "粉", "#FF98C3", "金", "#FFD27A", "青", "#00FFFF", "橙", "#FF8800", "紫", "#A56BFF", "灰", "#808080", "无|透明", "")[strings.TrimSuffix(m[3], "色")]
		if strings.HasPrefix(m[3], "#") {
			col = strings.ToUpper(m[3])
		}
		if (m[2] == "背景" || m[2] == "背景填充" || m[2] == "填充") && m[1] != "字幕" && m[1] != "文字" {
			if col == "" {
				s.field("picture", "", "background", nil, part)
			} else {
				s.field("picture", "", "background", map[string]any{"kind": "color", "color": col}, part)
			}
			return true
		}
		field := studioDict("字体|文字|颜色|字色", "color", "描边", "stroke", "底色|背景|填充|背景填充", "background", "阴影", "shadow", "高亮", "highlight")[m[2]]
		if col == "" && field == "color" {
			return false
		}
		patch := map[string]any{field: col}
		if field == "stroke" && col != "" {
			patch["strokeWidth"] = .12
		}
		s.field("text", "", "style", patch, part)
		return true
	}
	return s.namedControl(part)
}
