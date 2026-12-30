package cut

import (
	"regexp"
	"strings"
)

// Names and values are the same as editor/looks.ts, clipanim.ts and
// props/TextStyle.tsx. Prefer engine names for masks, effects and looks.
var (
	studioAdd        = regexp.MustCompile(`^(?:视频|画面|片段|镜头|给|加上|添加|加|使用|用|套用|套上|增加|设为|设置为|设成|换成|改成|改为|启用|打开|一个|一层|点|的|进行)+`)
	studioStrength   = regexp.MustCompile(`^(.+?)(?:强度|程度|时长|持续)?` + setStudio + `([0-9]+(?:\.[0-9]+)?)(%|秒|s)?$`)
	studioAlign      = regexp.MustCompile(`^(画面|字幕|文字|视频|片段)?(?:都|左右|全部|水平|统一|位置|对齐到|放到|放在|靠|移到|移至|移动到|设置为|改为)*(左上角?|右上角?|左下角?|右下角?|顶部|底部|左侧|右侧|上方|下方|居中|居左|居右|左对齐|右对齐|居中对齐|中心|中间|正中间|统一位置)$`)
	studioTextPreset = regexp.MustCompile(`^(?:字幕|文字|字体|预设|样式|风格|设置为|效果|动画|用|改成|换成|切换为|改为|套用|使用|的|加上|采用|加|变成)+(默认|霓虹|金字|综艺|清新|打字机|卡拉ok|电影|黑体|微软雅黑|仿宋|宋体|楷体|行楷|arial|georgia|impact|弹出|弹跳|渐显|打字|无动画)(?:风格|预设|样式|效果|动画|字体|字幕|字)?$`)
	studioVoice      = regexp.MustCompile(`^(?:声音|音频|原声|变声|音效|设置为|切换为|调成|变成|改成|改为|采用|使用|用|变为|改|加上|变|换成|人声|的)+(花栗鼠|大叔|机器人|回声|原声)(?:变声|音色|声|声音|音效)?$`)
	studioTransition = studioDict("叠化|溶解|交叉淡化", "dissolve", "闪黑", "fade_black", "闪白", "flash", "左擦除", "wipe_left", "右擦除", "wipe_right", "拉近", "zoom", "故障", "glitch")
	studioRamp       = studioDict("蒙太奇", "montage", "英雄时刻", "hero", "子弹时间", "bullet", "跳接", "jump", "闪进", "flash_in", "闪出", "flash_out")
	studioIn         = studioDict("淡入|渐显", "fade_in", "放大", "zoom_in", "缩小", "zoom_out", "向左滑入", "slide_left", "向右滑入", "slide_right", "向上滑入", "slide_up", "向下滑入", "slide_down", "旋转进入", "rotate_in", "弹入", "pop")
	studioOut        = studioDict("淡出|渐隐", "fade_out", "放大消失", "zoom_in", "缩小消失", "zoom_out", "向左滑出", "slide_left", "向右滑出", "slide_right", "向上滑出", "slide_up", "向下滑出", "slide_down", "旋转消失", "rotate_out")
	studioCombo      = studioDict("缓慢放大|慢推", "zoom_slow", "缓慢缩小|慢拉", "zoom_slow_out", "镜头左移", "pan_left", "镜头右移", "pan_right", "左右摇摆", "swing", "上下浮动", "float")
	studioFont       = studioDict("默认", "", "黑体", "SimHei", "微软雅黑", "Microsoft YaHei UI", "宋体", "SimSun", "仿宋", "FangSong", "楷体", "KaiTi", "行楷", "STXingkai", "arial", "Arial", "georgia", "Georgia", "impact", "Impact")
	studioVoiceName  = studioDict("花栗鼠", "chipmunk", "大叔", "deep", "机器人", "robot", "回声", "echo", "原声", "")
	studioBlend      = studioDict("正常", "", "正片叠底", "multiply", "滤色", "screen", "叠加", "overlay", "变亮", "lighten", "变暗", "darken", "相加|线性减淡", "add")
	studioStyle      = map[string]map[string]any{
		"默认":   {"size": .055, "color": "#FFFFFF", "stroke": "#000000", "strokeWidth": .12, "bold": true},
		"霓虹":   {"size": .065, "color": "#FFFFFF", "stroke": "#FF5FA2", "strokeWidth": .16, "bold": true, "animation": "pop"},
		"金字":   {"size": .07, "color": "#FFD27A", "stroke": "#5A2A00", "strokeWidth": .16, "bold": true, "animation": "bounce"},
		"综艺":   {"size": .075, "color": "#FFF04D", "stroke": "#1A1A1A", "strokeWidth": .2, "bold": true, "animation": "pop"},
		"清新":   {"size": .05, "color": "#E7FFF6", "stroke": "#0E6B57", "strokeWidth": .1, "bold": false, "animation": "fade"},
		"打字机":  {"size": .05, "color": "#FFFFFF", "background": "rgba(0,0,0,.55)", "bold": false, "animation": "typewriter"},
		"卡拉ok": {"size": .06, "color": "#FFFFFF", "stroke": "#000000", "strokeWidth": .12, "bold": true, "animation": "karaoke", "highlight": "#FF5FA2"},
		"电影":   {"size": .042, "color": "#F2F2F2", "bold": false, "animation": "fade"},
	}
	studioGradePresets = map[string]map[string]any{
		"提亮": {"exposure": .25, "shadows": .15}, "压暗": {"exposure": -.25, "highlights": -.15}, "增强对比": {"contrast": .3},
		"柔和": {"contrast": -.2, "highlights": -.1}, "鲜艳": {"saturation": .3}, "素淡": {"saturation": -.35},
	}
)

func studioName(part string, names map[string]string) string {
	for id, name := range names {
		if name == "" {
			continue
		}
		if strings.ToLower(strings.ReplaceAll(name, " ", "")) == part {
			return id
		}
	}
	return ""
}
func studioStrip(part string, words ...string) string {
	for _, w := range words {
		part = strings.TrimSuffix(strings.TrimPrefix(part, w), w)
	}
	return part
}

func (s *studioCommand) namedControl(part string) bool {
	simple := studioAdd.ReplaceAllString(part, "")
	if part == "加粗" || part == "镜头左移" || part == "镜头右移" {
		simple = part
	}
	switch simple {
	case "水平翻转", "水平镜像", "左右翻转", "镜像", "水平镜像翻转", "左右镜像":
		s.field("picture", "transform", "flipX", true, part)
	case "垂直翻转", "垂直镜像", "上下翻转", "上下镜像":
		s.field("picture", "transform", "flipY", true, part)
	case "取消水平翻转", "取消水平镜像":
		s.field("picture", "transform", "flipX", false, part)
	case "取消垂直翻转", "取消垂直镜像":
		s.field("picture", "transform", "flipY", false, part)
	case "取消翻转", "取消镜像":
		s.patch("picture", part, map[string]any{"transform": map[string]any{"flipX": false, "flipY": false}})
	case "左转90", "左转90度", "逆时针旋转90度", "向左旋转90度":
		s.edit("rotate", "picture", part, map[string]any{"degrees": -90.0})
	case "右转90", "右转90度", "顺时针旋转90度", "向右旋转90度":
		s.edit("rotate", "picture", part, map[string]any{"degrees": 90.0})
	case "倒放", "反向播放", "反放":
		s.field("speed", "", "reversed", true, part)
	case "关闭倒放", "取消倒放", "正放", "正向播放":
		s.field("speed", "", "reversed", false, part)
	case "重置位置和缩放":
		s.field("picture", "", "transform", map[string]any{"x": 0, "y": 0, "scale": 1}, part)
	case "重置画面", "还原画面", "重置变换":
		// A partial JSON patch omits false values on Transform. Send the
		// two flags explicitly so old flips cannot survive a reset.
		s.field("picture", "", "transform", map[string]any{"x": 0, "y": 0, "scale": 1, "rotation": 0, "opacity": 1, "flipX": false, "flipY": false}, part)
	case "重置调色", "还原调色", "清除调色", "取消调色":
		s.field("picture", "", "grade", nil, part)
	case "清除滤镜", "取消滤镜", "移除滤镜", "去掉滤镜":
		s.field("picture", "grade", "look", "", part)
	case "重置速度", "取消变速", "恢复原速", "还原变速", "原速":
		s.edit("speed", "speed", part, map[string]any{"speed": 1.0})
	case "去掉蒙版", "取消蒙版", "清除蒙版", "移除蒙版":
		s.field("picture", "", "mask", nil, part)
	case "蒙版反转", "反转蒙版", "蒙版反向", "反向蒙版":
		s.field("picture", "mask", "invert", true, part)
	case "取消反转蒙版", "蒙版取消反转":
		s.field("picture", "mask", "invert", false, part)
	case "取消裁剪", "清除裁剪", "重置裁剪", "还原裁剪":
		s.field("picture", "", "crop", nil, part)
	case "背景模糊", "模糊背景", "背景填充模糊":
		s.field("picture", "", "background", map[string]any{"kind": "blur", "blur": .5}, part)
	case "取消背景填充", "去掉背景填充", "重置背景", "清除背景填充":
		s.field("picture", "", "background", nil, part)
	case "取消转场", "清除转场", "去掉转场", "移除转场", "批量删除转场", "删除转场", "删掉转场", "删除选中的转场", "删除所选转场", "删除所有转场", "删除全部转场", "清空转场", "转场全部删除", "把转场都删掉", "转场全部删掉":
		if strings.Contains(part, "全部") || strings.Contains(part, "所有") || part == "清空转场" {
			s.all = true
		}
		s.edit("removeTransitions", "picture", "移除转场", nil)
	case "清除动画", "取消动画", "去掉动画", "移除动画":
		s.field("visual", "", "anim", nil, part)
	case "清除特效", "取消特效", "去掉特效", "移除特效", "清除片段特效", "删除特效", "删掉特效", "删除选中的特效", "删除所选特效":
		s.patch("picture", part, map[string]any{"effects": nil, "fx": nil})
	case "美颜", "美颜一下", "自动美颜", "磨皮", "柔肤", "轻度美颜", "轻微美颜":
		s.field("picture", "grade", "beauty", .38, part)
	case "关闭美颜", "取消美颜", "去掉美颜":
		s.field("picture", "grade", "beauty", 0, part)
	case "降噪", "音频降噪", "声音降噪", "原声降噪", "降噪处理", "去除底噪", "消除底噪", "去噪", "去除噪音", "音频去噪":
		s.field("audio", "", "denoise", true, part)
	case "关闭降噪", "取消降噪", "关闭音频降噪":
		s.field("audio", "", "denoise", false, part)
	case "增强人声", "人声增强", "强化人声", "增强对白", "对白增强", "让人声更清晰":
		s.field("audio", "", "enhance", true, part)
	case "关闭人声增强", "取消人声增强":
		s.field("audio", "", "enhance", false, part)
	case "静音", "音频静音", "去掉原声", "关闭原声", "关闭声音", "原声静音", "关闭音频":
		s.field("audio", "", "volume", 0, part)
	case "取消静音", "恢复原声", "恢复原音", "打开原声", "恢复音量":
		s.field("audio", "", "volume", 1, part)
	case "原声分割", "按原声分割":
		s.edit("split_voice", "dialogue", "按原声分割", nil)
	case "清除变声", "取消变声", "关闭变声":
		s.field("audio", "", "voice", "", part)
	case "加粗", "字幕加粗", "文字加粗", "字体加粗", "字幕粗体", "粗体":
		s.field("text", "style", "bold", true, part)
	case "取消加粗", "字幕取消加粗", "文字取消加粗":
		s.field("text", "style", "bold", false, part)
	case "斜体", "字幕斜体", "文字斜体", "字体倾斜":
		s.field("text", "style", "italic", true, part)
	case "取消斜体", "字幕取消斜体":
		s.field("text", "style", "italic", false, part)
	case "字幕去描边", "去掉描边", "取消描边":
		s.field("text", "style", "stroke", "", part)
	case "字幕统一位置", "字幕统一一下位置", "统一字幕位置", "字幕位置统一", "统一位置":
		s.edit("alignText", "text", "按字幕轨分别统一位置", nil)
	case "复合片段", "创建复合片段", "新建复合片段", "组合成复合片段":
		s.edit("create_compound", "picture", part, nil)
	case "解散复合片段", "拆分复合片段", "解除复合片段":
		s.edit("dissolve_compound", "compound", part, nil)
	case "删除关键帧", "清除关键帧", "清空关键帧", "清除画面关键帧", "清除音量关键帧":
		s.edit("delete_keyframes", "speed", part, nil)
	default:
		return s.preset(part, simple)
	}
	return true
}

func (s *studioCommand) preset(part, simple string) bool {
	if m := studioAlign.FindStringSubmatch(part); m != nil {
		target := "visual"
		if m[1] == "文字" || m[1] == "字幕" {
			target = "text"
		}
		if m[2] == "统一位置" {
			s.edit("alignText", "text", "按轨道统一字幕位置", nil)
			return true
		}
		args := map[string]any{}
		x, y := 0., 0.
		if strings.Contains(m[2], "左") {
			x = -1
		}
		if strings.Contains(m[2], "右") {
			x = 1
		}
		if strings.ContainsAny(m[2], "上顶") {
			y = 1
		}
		if strings.ContainsAny(m[2], "下底") {
			y = -1
		}
		if target == "text" || strings.Contains(m[2], "对齐") {
			target = "text"
			if y != 0 {
				args["transform"] = map[string]any{"y": .68 * y}
			} else {
				align := map[float64]string{0: "center", -1: "left", 1: "right"}[x]
				args["style"] = map[string]any{"align": align}
				args["transform"] = map[string]any{"x": 0}
			}
		} else {
			args["transform"] = map[string]any{"x": x, "y": y}
		}
		s.patch(target, part, args)
		return true
	}
	if m := studioTextPreset.FindStringSubmatch(part); m != nil {
		name := m[1]
		if font, ok := studioFont[name]; ok && (name != "默认" || strings.Contains(part, "字体")) {
			s.field("text", "style", "font", font, part)
		} else if preset, ok := studioStyle[name]; ok {
			fields := map[string]any{"stroke": "", "strokeWidth": 0, "background": "", "animation": "", "highlight": "", "shadow": "", "italic": false}
			for k, v := range preset {
				fields[k] = v
			}
			s.field("text", "", "style", fields, part)
		} else {
			s.field("text", "style", "animation", studioDict("弹出", "pop", "弹跳", "bounce", "渐显", "fade", "打字", "typewriter", "无动画", "")[name], part)
		}
		return true
	}
	if m := studioVoice.FindStringSubmatch(part); m != nil {
		s.field("audio", "", "voice", studioVoiceName[m[1]], part)
		return true
	}
	if p, ok := studioGradePresets[studioStrip(simple, "调色", "色调")]; ok {
		fields := map[string]any{}
		for k, v := range p {
			fields[k] = v
		}
		s.field("picture", "", "grade", fields, part)
		return true
	}
	if id := studioRamp[studioStrip(simple, "曲线变速", "变速曲线", "速度曲线", "变速", "使用")]; id != "" {
		s.edit("ramp", "speed", part, map[string]any{"ramp": SpeedRamp{Preset: id}})
		return true
	}
	if strings.Contains(simple, "混合") {
		if id, ok := studioBlend[studioStrip(simple, "混合模式", "混合", "设为", "改成", "设置为", "改为", "为")]; ok {
			s.field("picture", "", "blend", id, part)
			return true
		}
	}
	if strings.Contains(simple, "蒙版") || strings.Contains(simple, "蒙板") {
		if key := studioName(studioStrip(simple, "蒙版", "蒙板", "设为", "改成", "设置为", "改为", "为"), maskNames); key != "" {
			s.field("picture", "mask", "shape", key, part)
			return true
		}
	}
	name := simple
	n := -1.
	unit := ""
	if m := studioStrength.FindStringSubmatch(name); m != nil {
		name = m[1]
		n = studioFloat(m[2])
		unit = m[3]
	}
	if strings.Contains(name, "转场") {
		if id := studioTransition[studioStrip(name, "转场", "设为", "改成", "设置为", "改为", "为")]; id != "" {
			if n < 0 {
				n = .5
			}
			if n < .05 || n > 10 || unit == "%" {
				return s.invalid("转场秒数", .05, 10)
			}
			s.edit("transition", "picture", part, map[string]any{"transitionIn": Transition{Kind: id, DurationUs: int64(n * float64(Second))}})
			return true
		}
	}
	if strings.Contains(name, "场") || strings.Contains(name, "动画") || strings.Contains(name, "组合") {
		key := studioStrip(name, "动画", "组合", "入场", "出场", "动画", "设为", "改成", "设置为", "改为", "为")
		if strings.Contains(name, "组合") || studioCombo[key] != "" {
			if id := studioCombo[key]; id != "" && n < 0 {
				s.field("visual", "", "anim", map[string]any{"in": "", "out": "", "combo": id}, part)
				return true
			}
		}
		field, id := "in", studioIn[key]
		if strings.Contains(name, "出场") || id == "" && !strings.Contains(name, "入场") {
			field = "out"
			id = studioOut[key]
		}
		if id != "" {
			if n < 0 {
				n = .5
			}
			if n < .05 || n > 30 || unit == "%" {
				return s.invalid("动画秒数", .05, 30)
			}
			s.field("visual", "", "anim", map[string]any{field: id, field + "Us": int64(n * float64(Second)), "combo": ""}, part)
			return true
		}
	}
	if unit == "s" || unit == "秒" {
		return false
	}
	if id := studioName(studioStrip(name, "滤镜", "风格", "设为", "改成", "设置为", "改为", "为"), lookNames); id != "" {
		if n < 0 {
			n = 100
		}
		if n > 100 {
			return s.invalid("滤镜强度", 0, 100)
		}
		s.field("picture", "", "grade", map[string]any{"look": id, "intensity": n / 100, "lookMix": true}, part)
		return true
	}
	key := studioStrip(name, "画面特效", "片段特效", "特效", "效果", "设为", "改成", "设置为", "改为", "为")
	if id := studioName(key, EffectNames); id != "" && id != fxFilter && id != fxAdjust {
		if n < 0 {
			n = 50
		}
		if n > 100 {
			return s.invalid("特效强度", 0, 100)
		}
		s.edit("add_effect", "picture", part, map[string]any{"effect": id, "strength": n / 100})
		return true
	}
	return false
}
