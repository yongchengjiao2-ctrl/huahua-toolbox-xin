package cut

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// The editor, not the model, owns selection, filesystem access and the
// operation whitelist. Only whole, unambiguous instructions take this path.
// Open-ended editing and translation still use the streaming gateway.
type studioCommand struct {
	fees                     *cutjob.DialogFees
	fxIDs                    []string
	allowBorders             bool
	filmPreset               bool
	comic                    bool // 漫剧一键成片，走 film_run.go
	keepMain                 bool // 保留主轨画面，只补后面的步骤
	film                     *filmAsk
	report                   *filmReport
	genre, pacing, sceneMode string
	dedupe                   bool
	manualOnly               bool
	fromPlayhead             bool
	briefLanguage            bool
	levelNote                string
	closeGaps, keepGaps      bool
	edits                    []studioEdit
	audio                    []studioSound
	language                 string
	clean, all, selected     bool
	problem                  string
}
type studioEdit struct {
	kind, target, label string
	args                map[string]any
}
type studioSound struct {
	kind, query string
	count       int
}

func (s *studioCommand) edit(kind, target, label string, args map[string]any) {
	s.edits = append(s.edits, studioEdit{kind, target, label, args})
}
func (s *studioCommand) patch(target, label string, args map[string]any) {
	s.edit("patch", target, label, args)
}
func (s *studioCommand) field(target, group, key string, value any, label string) {
	args := map[string]any{key: value}
	if group != "" {
		args = map[string]any{group: args}
	}
	s.patch(target, label, args)
}

var (
	studioBreak         = regexp.MustCompile(`(?:[，,。；;、！!\n]+|然后再?|接着|同时再?|并且再?|之后再|顺便|并再?|再帮我)`)
	studioPolite        = regexp.MustCompile(`^(?:你好|麻烦|请你?|帮我|为我|给我|我想要?|我需要|我要|我希望|你帮我|可以帮我|能帮我|直接|先|把|将|给|对(?:所选(?:中)?|选中)(?:的)?(?:内容|素材|片段|视频|镜头|画面)?|让|用ai|ai帮我?|自动帮我|帮忙|请帮忙|再|一键|统一|批量|全部选中(?:的)?|我?所选(?:中)?(?:的)?(?:内容|素材|片段|视频|镜头|画面)?|(?:当前)?选中(?:的)?(?:内容|素材|片段|视频|镜头|画面)?|这些(?:片段|镜头|素材|视频|画面)?|当前(?:的)?(?:片段|镜头|视频|画面)|全片|整段视频|整个视频|全部(?:的)?(?:片段|镜头|视频|画面)?|所有(?:的)?(?:视频|片段|镜头)?|每个(?:片段|镜头)|预览一下|先预览|预览|仅预览)+`)
	studioScopeAll      = regexp.MustCompile(`全片|整段视频|整个视频|全部(?:的)?(?:片段|镜头|视频|画面|字幕|文字)|所有(?:的)?(?:片段|镜头|视频|画面|字幕|文字)|整条主轨|每个(?:片段|镜头)|(?:全部|所有)(?:的)?转场|清空转场`)
	studioScopeSelected = regexp.MustCompile(`选中|所选|选区|这些(?:片段|镜头|素材)|框选`)
	studioQuestion      = regexp.MustCompile(`怎么|如何|什么是|为什么|是否|能否|哪[些个]|[吗么？?]|能不能|可不可以|会不会|假如|如果|是不是|能做什么|解释|教学|举例|例如|[别勿](?:帮我)?(?:再|给|分|加|改|调|动|做|放|用|删|变)`)
	studioSplit         = regexp.MustCompile(`^(?:对|视频|影片|片段|画面|镜头|内容|素材|进行|按|根据|的)*(?:(?:自动|智能)(?:识别|检测|分割|切分|拆分|切割|分镜|分段|切开|切镜头|分切)|(?:按|根据)?镜头(?:变化|切点)?(?:分割|切分|切开|切割|拆分)|识别镜头|场景检测|镜头检测)(?:镜头|视频|片段|场景|内容|切点|变化|素材|分割|拆分|切分|分段|一下)*$`)
	studioDetach        = regexp.MustCompile(`^(?:在|视频|影片|画面|片段|镜头|素材|内容|里|中|的|和|将|把|所有|单独|进行)*(?:(?:分离|抽离|提取|拆分|分出|拆出)(?:出|一下|掉)?(?:视频|片段|素材|画面|镜头|中|的|自带|原始)*(?:原声|原音|音频|声音|声轨|音轨|音效|音视频)|(?:音画|音视频|声音和画面|音频和视频|视频和音频|原声|音频|原音|声音|音轨)(?:单独)?(?:分离|提取|拆分|分开))(?:出来|一下|到单独音轨)?$`)
	studioSpeech        = regexp.MustCompile(`^(?:在|给|视频|影片|画面|片段|素材|添加|加上|加个|加|生成|打上|自动|识别|转录|听写|本机|对白|语音|原声|原文|转|做|配上|上|一份|一个|中英双语|双语|中文|英文|英语|的|出)*字幕(?:吧|一下)?$`)
	studioPrivate       = regexp.MustCompile(`标点|变电符号|本机.{0,12}(?:音乐|音效|配乐|bgm)|本地.{0,12}(?:音乐|音效|配乐|bgm)|音乐库|音效库|音频库|素材库.{0,12}(?:配乐|音乐|音效)|(?:字幕|文字).{0,10}(?:替换|改成[“「"])|[a-z]:\\|\\\\`)
)

// Only break a conjunction when the next phrase independently names
// an edit. "背景音乐和音效" and other paired objects must stay together.
var studioNext = regexp.MustCompile(`(?:和|跟|以及|还有|后再|再把|再|[ \t]+)(分离(?:音频|声音|原声)|智能分割|提取原声|自动调色|画面缩放|画面位置|视频缩放|[水平垂直]{2}翻转|设置缩放|缩放|去除标点|去掉标点|去标点|字幕去|加上字幕|听写|加上背景音乐|添加背景音乐|添加音效|添加特效|添加转场|添加滤镜|调整速度|变速|音量|曝光|对比度|饱和度|亮度|降噪|[人原]声增强|柔肤|美颜|导出成片)`)
var studioAdjacent = regexp.MustCompile(`(分离音频|提取原声|智能分割镜头|智能分割|自动调色|智能调色|生成字幕|自动字幕|加上字幕)(分离音频|智能分割|画面缩放|视频缩放|缩放|自动调色|美颜|去除标点|去掉标点|不要标点|字幕去|去标点)`)
var studioNegative = regexp.MustCompile(`(?:不要|不用|别|勿|禁止|不能|不允许|不想|不需|先不|暂不|不)(?:要|再|给我|帮我|为我|直接|自动|继续|把|修改|调整|给|动|视频|原声|画面|音频|字幕|的)*(?:分离|提取|分割|切分|智能分割|加|添加|做|选用|改|调|缩放|变速|删除|删掉|生成|移动|应用|执行|写入|选|替换|裁剪|导出|动|去掉|去除|清除|清空|移除|配乐)`)
var studioNoExport = regexp.MustCompile(`^(?:无需|先不|别|不需要|不用|不要|不|暂不)(?:再|自动|直接)?(?:硬件加速|显卡加速|gpu加速|快速)?导出(?:成片|视频|文件)?$`)
var studioHardwareExport = regexp.MustCompile(`^(?:用|使用|开启)?(?:硬件加速|显卡加速|gpu加速|快速)导出(?:成片|视频|mp4)?$`)

// Retain spaces inside one command ("字幕 去标点", "请 帮我 分离音频")
// and split sequences such as "分离音频 画面缩放106".
func studioClauses(text string) string {
	var out strings.Builder
	start := 0
	for _, v := range studioNext.FindAllStringSubmatchIndex(text, -1) {
		prev := strings.TrimSpace(text[start:v[0]])
		if i := strings.LastIndexAny(prev, "，,、。;；\n"); i >= 0 {
			prev = string([]rune(prev[i:])[1:])
		}
		short := studioPolite.ReplaceAllString(strings.ReplaceAll(prev, " ", ""), "")
		if short == "" || short == "字幕" || short == "画面" || short == "视频" || short == "音频" || short == "文字" || short == "原声" || short == "音乐" || short == "背景音乐" || short == "音效" {
			continue
		}
		out.WriteString(text[start:v[0]])
		out.WriteString("，")
		start = v[2]
	}
	if start == 0 {
		return text
	}
	out.WriteString(text[start:])
	return out.String()
}

var studioUpgrade = regexp.MustCompile(`^(?:在|给|视频|画面|当前|已有|原有|现有|现在|只|中文|英文|英语|汉语|中英|字幕|的|上|基础上|本机|听写|原文|原声|已听写|识别|（中文）|（英文）|手上|转成|翻译成|改为|变成|改成|转为|换成|升级为|补全|补齐|变为|添加|加上|生成|加|补上|增加|做成|转换成|翻译为|转|做|加个|一份|成)*(?:中英双语字幕|中英文双语字幕|中英文字幕|双语字幕|中英字幕)$`)
var studioGaps = regexp.MustCompile(`^(?:视频|片段|主轨|镜头|变速|加速|切换|剪完|之后|以后|后|中间|之间|空白处|自动|都|全部|有的|所有的|的|帮我|把|上|相邻|不要有|不要留|不要|不需要有|不留|不留有|无|去掉|去除|移除|删除|清除|消除|补齐|补上|填补|合拢|合并|关闭|衔接)*(空隙|间隙|缝隙|空档|空当|空白|空位|空格|间隔|黑场|空段)(?:都|全部|给我|自动|不要|去掉|删除|补齐|补上|去除|合拢|消除)*$`)
var studioGapVerb = regexp.MustCompile(`补|合|去|移除|删除|清除|消除|关闭|不要|不需|不留|无`)
var studioKeep = regexp.MustCompile(`^(?:要|保持|保留|维持|不改变)(?:各段|各个|原来|的|原有|片段|视频|主轨|原)*(?:空隙|位置|间隔|起点|空白|空档|原位)(?:不变)?$`)

func parseStudio(raw string) *studioCommand {
	text := strings.TrimSpace(raw)
	if preset := parseDialogSkill(text); preset != nil {
		return preset
	}
	if strings.ContainsAny(text, "“「\"") {
		if cmd := studioQuoted(text); cmd != nil {
			return cmd
		}
		if studioPrivate.MatchString(strings.ToLower(text)) {
			return &studioCommand{problem: "请把本机编辑单独发一条，如「字幕去标点」或「添加本地背景音乐」。"}
		}
		return nil
	}
	text = strings.NewReplacer("％", "%", "：", ":", "＋", "+", "－", "-", "−", "-", "×", "x", "　", " ", "\r", "\n").Replace(strings.ToLower(text))
	text = studioClauses(text)
	text = studioAdjacent.ReplaceAllString(text, "$1，$2")
	text = strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), "\t", "")
	if studioNegative.MatchString(studioNoExportClauses(text)) {
		return &studioCommand{problem: "检测到否定要求，本轮没有改动。请只写要执行的操作，例「画面缩放106，不要导出」。"}
	}
	if text == "" || studioQuestion.MatchString(text) {
		if studioPrivate.MatchString(text) {
			return &studioCommand{problem: "本机可直接处理已有字幕和已绑定音频。请说明具体改动，如「字幕去标点」或「用本地库添加背景音乐和音效」。"}
		}
		return nil
	}
	s := &studioCommand{all: studioScopeAll.MatchString(text), selected: studioScopeSelected.MatchString(text)}
	parts := studioBreak.Split(text, -1)
	if len(parts) > 32 {
		return &studioCommand{problem: "要求过多，请分成几条指令发送。"}
	}
	unknown, skipExport, withExport := false, false, false
	for _, rawPart := range parts {
		if rawPart == "" {
			continue
		}
		part := studioPolite.ReplaceAllString(strings.TrimSuffix(rawPart, "吧"), "")
		part = strings.TrimPrefix(part, "选区")
		switch {
		case (part == "" || part == "不要直接应用" || part == "不要写入" || part == "不要应用" || part == "不应用") && wantPreview.MatchString(rawPart):
			s.manualOnly = true
		case part == "允许露边" || part == "允许黑边" || part == "不限制位置":
			s.allowBorders = true
		case studioNoExport.MatchString(part):
			skipExport = true
		case studioFilmType.MatchString(part):
			s.genre = strings.TrimPrefix(part, "片型")
		case part == "节奏舒缓" || part == "节奏自然" || part == "节奏紧凑" || part == "保留原节奏":
			s.pacing = part
		case part == "保留原分镜" || part == "识别镜头分镜":
			s.sceneMode = part
		case studioAuto.MatchString(part):
			s.edit("auto", "", "自动剪辑主轨", nil)
		case studioAssemble.MatchString(part):
			s.edit("assemble", "", "按导入顺序排片", nil)
		case studioDedupe.MatchString(part) && strings.ContainsAny(part, "去移略删跳除"):
			s.dedupe = true
		case studioTight.MatchString(part) && cutjob.WantsTighten(part):
			if !slices.ContainsFunc(s.edits, func(a studioEdit) bool { return a.kind == "tighten" }) {
				s.edit("tighten", "", "检查停顿和重复镜头", nil)
			}
		case studioKeep.MatchString(part):
			s.keepGaps = true
		case part == "首尾相接" || part == "自动合拢" || part == "无缝衔接" || part == "自动补齐" || part == "主轨合拢" || studioGaps.MatchString(part) && studioGapVerb.MatchString(part):
			s.closeGaps = true
		case part == "打开联动" || part == "开启联动" || part == "打开主轨联动" || part == "开启主轨联动" || part == "关闭联动" || part == "关闭主轨联动":
			s.edit("linkage", "", part, map[string]any{"linkage": !strings.HasPrefix(part, "关闭")})
		case studioDetach.MatchString(part):
			s.edit("detach_audio", "video", "分离视频原声", nil)
		case studioSplit.MatchString(part):
			s.edit("scenes", "video", "智能分割镜头", nil)
		case part == "自动调色" || part == "智能调色" || part == "自动校色":
			s.edit("grade", "picture", "自动调色", nil)
		case studioUpgrade.MatchString(part):
			s.edit("transcribe", "speech", "补全中英双语字幕", map[string]any{"language": "bilingual"})
		case s.caption(part):
			if part == "中文" || part == "英文" || part == "汉语" || part == "英语" || part == "双语" || part == "纯中文" || part == "纯英文" {
				s.briefLanguage = true
			}
		case s.sound(part):
		case s.control(part):
		case studioSpeech.MatchString(part) && part != "字幕":
			lang := "original"
			if strings.Contains(part, "双语") {
				lang = "bilingual"
			} else if strings.Contains(part, "中文") {
				lang = "zh"
			}
			s.edit("transcribe", "speech", "识别对白并生成字幕", map[string]any{"language": lang})
		case studioHardwareExport.MatchString(part):
			withExport = true
			s.edit("export", "", "硬件加速导出成片", map[string]any{"hw": true})
		case part == "导出成片" || part == "导出视频" || part == "导出" || part == "导出mp4":
			withExport = true
			s.edit("export", "", "导出成片", nil)
		default:
			unknown = true
		}
	}
	if s.genre != "" || s.sceneMode != "" || s.pacing != "" {
		automatic := slices.ContainsFunc(s.edits, func(a studioEdit) bool { return a.kind == "auto" })
		if !automatic && s.genre == "" && s.sceneMode == "" {
			return nil
		}
		if unknown || !automatic || withExport {
			return &studioCommand{problem: "请重新选择自动剪辑选项，或将其他操作分开发送。自动剪辑只生成预览，不同时导出。"}
		}
		s.manualOnly = true
	}
	if s.closeGaps && s.keepGaps {
		return &studioCommand{problem: "请确定主轨变速后是自动合拢，还是保留原位置。"}
	}
	if s.dedupe && !slices.ContainsFunc(s.edits, func(a studioEdit) bool { return a.kind == "auto" || a.kind == "assemble" }) {
		return nil
	}
	if slices.ContainsFunc(s.edits, func(a studioEdit) bool { return a.kind == "auto" }) {
		s.edits = slices.DeleteFunc(s.edits, func(a studioEdit) bool { return a.kind == "tighten" })
	}
	speeds := 0
	for _, a := range s.edits {
		if a.kind == "speed" || a.kind == "ramp" {
			speeds++
		}
	}
	if speeds > 1 {
		return &studioCommand{problem: "同一组选区请只指定一种变速方式。"}
	}
	if s.closeGaps && speeds == 0 {
		s.edit("close", "picture", "补齐主轨空隙", nil)
	}
	if skipExport && (withExport || unknown || len(s.edits) == 0 && len(s.audio) == 0 && !s.clean && s.language == "") {
		return &studioCommand{problem: "本轮没有导出，也没有修改草稿。请写明要执行的编辑操作。"}
	}
	if unknown || len(s.edits) == 0 && len(s.audio) == 0 && !s.clean && s.language == "" && s.problem == "" {
		if studioPrivate.MatchString(text) || len(s.audio) > 0 {
			s.problem = "未能完整识别这组本机编辑，没有修改草稿。请分开发送，例如「字幕去标点，保留纯中文」或「从本地库加背景音乐和音效」。"
			return s
		}
		return nil
	}
	if s.briefLanguage && (s.clean || len(s.edits) != 0) {
		s.briefLanguage = false
	}
	if s.all && s.selected {
		s.all = false
	} // never silently widen an explicit selection
	return s
}

func studioNoExportClauses(text string) string {
	var out []string
	for _, v := range studioBreak.Split(text, -1) {
		if !studioNoExport.MatchString(v) && v != "不要直接应用" && v != "不要写入" && v != "不要应用" && v != "不应用" {
			out = append(out, v)
		}
	}
	return strings.Join(out, "，")
}

func studioMatches(t *Track, c *Clip, target string) bool {
	switch target {
	case "text":
		return t.Kind == TrackText && (c.Kind == "text" || c.Kind == "caption")
	case "video":
		return c.Kind == "video"
	case "picture":
		return t.Kind == TrackVideo && (c.Kind == "video" || c.Kind == "image" || c.Kind == "freeze" || c.Kind == "compound" || c.Kind == "solid")
	case "visual":
		return t.Kind == TrackVideo || t.Kind == TrackText || t.Kind == TrackSticker
	case "speed":
		return c.Kind == "video" || c.Kind == "audio" || c.Kind == "compound"
	case "speech", "audio":
		return c.Kind == "video" || c.Kind == "audio"
	case "fx":
		return c.Kind == "effect"
	case "music", "sfx", "dialogue":
		return t.Kind == TrackAudio && t.AudioRole == target
	case "compound":
		return c.Kind == "compound"
	}
	return false
}

// Expand right-hand pieces only for the selected sources. A selected audio
// or subtitle clip can never implicitly authorize editing another video.
func (s *studioCommand) targets(d *dialogDraft, turn cutjob.DialogTurn, target string) ([]string, error) {
	if target == "fx" && len(s.fxIDs) > 0 {
		for _, id := range s.fxIDs {
			tr, c := d.p.locate(id)
			if c == nil || c.Kind != "effect" || tr.Locked {
				return nil, errors.New("所选特效已变化或轨道被锁定，请重新选择")
			}
		}
		return s.fxIDs, nil
	}
	sel := turn.Selected
	if s.selected && len(sel) == 0 {
		return nil, errors.New("请先选中要处理的片段")
	}
	if s.all {
		sel = nil
	}
	keep := map[string]bool{}
	for _, id := range d.withSplits(sel) {
		keep[id] = true
	}
	// A video selection is a set of time intervals for subtitle edits.
	// Explicitly selected text takes priority. Never use the whole timeline
	// as the fallback for gaps, a missing clip or a non-dialogue selection.
	var windows []dialogSpan
	if target == "text" && len(sel) > 0 {
		for id := range keep {
			tr, _, c := d.p.FindClip(id)
			if c == nil {
				continue
			}
			if tr.Kind == TrackText {
				windows = nil
				break
			}
			if c.Kind == "video" || c.Kind == "audio" || c.Kind == "compound" || c.Kind == "image" || c.Kind == "freeze" {
				windows = append(windows, dialogSpan{c.StartUs, c.EndUs()})
			}
		}
		windows = mergeDialogSpans(windows)
	}
	var ids []string
	seen := map[string]bool{}
	for _, tr := range d.p.Tracks {
		if s.all && (target == "speed" || target == "audio") && tr.Kind == TrackAudio {
			continue
		}
		role := target == "music" || target == "sfx" || target == "dialogue"
		if len(sel) == 0 && !s.all && !tr.Main && target != "text" && target != "fx" && !role {
			continue
		}
		if tr.Hidden && (len(sel) == 0 || len(windows) > 0) && !(target == "text" && s.language != "") {
			continue
		}
		for _, c := range tr.Clips {
			if len(windows) > 0 && (!timedLabel(tr, c) || !slices.ContainsFunc(windows, func(w dialogSpan) bool { return w.start < c.EndUs() && w.end > c.StartUs })) {
				continue
			}
			if len(windows) == 0 && len(sel) > 0 && !keep[c.ID] || !studioMatches(tr, c, target) {
				continue
			}
			if tr.Locked {
				return nil, fmt.Errorf("「%s」所在轨道已锁定，请先解锁", tr.Name)
			}
			id := c.ID
			if target == "audio" && c.Kind == "video" {
				if m := d.p.FindMedia(c.MediaID); m == nil || !m.HasAudio {
					continue
				}
				pair, voice, err := pairedDialogue(d.p, c)
				if err != nil {
					return nil, err
				}
				if voice != nil {
					if pair.Locked {
						return nil, fmt.Errorf("「%s」原声已锁定，未更改视频音量", pair.Name)
					}
					id = voice.ID
				} else if !audible(c) && voiceElsewhere(d.p, c) {
					return nil, errors.New("原声与画面没有完全对齐。请直接选中对应原声，避免重复播放")
				}
			}

			if !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
		}
	}
	if len(ids) == 0 {
		if len(windows) > 0 {
			return nil, errors.New("所选视频或音频时段内没有可编辑的字幕。可先说「识别原声字幕」，或选中已有字幕再试。")
		}
		name := map[string]string{"text": "已有字幕或文字", "video": "视频", "picture": "画面", "visual": "画面或文字", "audio": "音频或有声视频", "speech": "有声片段", "speed": "可变速的片段", "music": "背景音乐", "sfx": "音效", "dialogue": "原声", "fx": "特效", "compound": "复合片段"}[target]
		return nil, fmt.Errorf("没有找到适用的%s，请检查选区后再试", name)
	}
	if len(windows) > 0 {
		note := fmt.Sprintf("按选中片段的时段匹配 %d 条字幕，不含其他时段和标题。", len(ids))
		if !slices.Contains(d.notes, note) {
			d.notes = append(d.notes, note)
		}
	}
	return ids, nil
}

// Work on the original project, before cuts, joins, splits or speed changes.
// Summing individual clips excludes gaps and counts each selected ID once.
func filmInputDuration(p *Project, turn cutjob.DialogTurn) int64 {
	var duration int64
	selected := make(map[string]bool, len(turn.Selected))
	for _, id := range turn.Selected {
		selected[id] = true
	}
	if tr := p.MainTrack(); tr != nil && len(tr.Clips) > 0 {
		for _, c := range tr.Clips {
			if len(selected) == 0 || selected[c.ID] {
				duration += c.DurationUs
			}
		}
	} else if len(selected) == 0 && len(turn.Clips) == 0 {
		// Empty timeline: the picker requires explicitly selecting imported videos.
		for _, v := range turn.Bin {
			duration += v.Duration
		}
	}
	return duration
}

func (s *studioCommand) filmKey() string {
	if !s.filmPreset {
		return ""
	}
	if s.genre == "产品展示" {
		return "commerce"
	}
	return "comic"
}

// filmDuration 报价用的时长：漫剧按要处理的素材，电商按选区或主轨。
func (s *studioCommand) filmDuration(p *Project, turn cutjob.DialogTurn) int64 {
	if s.comic {
		return filmMaterialUs(p, s.keepMain)
	}
	return filmInputDuration(p, turn)
}

func (s *studioCommand) checkFilmQuote(q *filmQuote, p *Project, turn cutjob.DialogTurn) error {
	key := s.filmKey()
	if key == "" {
		if q != nil {
			return errors.New("未识别成片方案，请从指令示例中重新选择 Skill")
		}
		return nil
	}
	var price float64
	if s.fees != nil {
		if err := s.fees.Validate(); err != nil {
			return errors.New("无法读取成片价格，请联系站长核对单价")
		}
		price = s.fees.Comic.PointsPerMinute
		if key == "commerce" {
			price = s.fees.Commerce.PointsPerMinute
		}
	}
	if q == nil && price == 0 {
		return nil
	}
	if q == nil || q.Skill != key || q.PointsPerMinute != price || q.DurationUs <= 0 || q.DurationUs != s.filmDuration(p, turn) {
		return errors.New("成片价格或处理范围已变，请从「指令示例 → Skill」确认报价后再提交")
	}
	return nil
}

func (e *Engine) planStudio(ctx context.Context, login soundSession, p *Project, turn cutjob.DialogTurn, s *studioCommand, history []*ChatMsg, msg *ChatMsg, stage func(string)) ([]*PlanStep, string, *dialogAudioPlan, error) {
	if s.problem != "" {
		return nil, s.problem, nil, nil
	}
	if prompt := s.languageChoice(&turn, history, msg, p.Rev); prompt != "" {
		return nil, prompt, nil, nil
	}
	if s.comic {
		s.film.translate = turn.Translate
		if s.fees != nil {
			_, s.film.hint = s.fees.Estimate("comic", s.filmDuration(p, turn))
		}
		steps, notice, report, err := e.planFilm(ctx, login, p, *s.film, stage)
		s.report = report
		return steps, notice, nil, err
	}
	if s.selected && len(turn.Selected) == 0 {
		return nil, "", nil, errors.New("请先选中要处理的片段")
	}
	d := &dialogDraft{p: cloneProject(p), refs: map[string]string{}}
	stage("正在本机核对选区与编辑参数")
	if s.levelNote != "" {
		d.notes = append(d.notes, s.levelNote)
	}
	var audio *dialogAudioPlan
	var export, transcribed bool
	// Retiming and split before detachment. Video and original audio then
	// have identical in/out points, also on the right side of a new cut.
	rank := func(k string) int {
		switch k {
		case "assemble", "auto":
			return -2
		case "tighten":
			return -1
		case "speed", "ramp":
			return 0
		case "scenes":
			return 1
		case "transcribe":
			return 4
		case "detach_audio":
			return 5
		case "export":
			return 6
		}
		return 2
	}
	slices.SortStableFunc(s.edits, func(a, b studioEdit) int { return rank(a.kind) - rank(b.kind) })
	for _, a := range s.coalesce() {
		if ctx.Err() != nil {
			return nil, "", nil, ctx.Err()
		}
		if a.kind == "auto" || a.kind == "assemble" || a.kind == "tighten" {
			if err := e.studioAutoEdit(ctx, d, turn, s, a, stage); err != nil {
				return nil, "", nil, err
			}
			continue
		}
		if a.kind == "export" {
			d.hardwareExport = a.args["hw"] == true
			export = true
			continue
		}
		switch a.kind {
		case "quality":
			return nil, e.dialogQuality(ctx, p, stage), nil, ctx.Err()
		case "polish":
			if err := e.dialogPolish(ctx, d, turn, stage); err != nil {
				return nil, "", nil, err
			}
			continue
		case "productTitles":
			if err := s.productTitles(d, turn, a); err != nil {
				return nil, "", nil, err
			}
			continue
		case "captions":
			if count := dialogueCaptionCount(p, turn.Selected); count > 0 {
				return nil, fmt.Sprintf("选区已有 %d 条字幕，时间码已保留。可以继续发送「生成中英双语字幕」或「字幕去标点」。", count), nil, nil
			}
			a.kind = "transcribe"
		}
		if a.kind == "library" {
			if e.Music == nil {
				return nil, "", nil, errAudioUnavailable
			}
			status, err := e.Music.refreshStudioLibrary(ctx)
			if err != nil {
				return nil, "", nil, err
			}
			d.notes = append(d.notes, status)
			continue
		}
		if a.target == "" {
			if err := s.projectEdit(d, turn, a); err != nil {
				return nil, "", nil, err
			}
			continue
		}
		if a.kind == "transcribe" && (a.args["language"] == "bilingual" || s.language == "both") {
			if transcribed {
				return nil, "", nil, errors.New("请每轮只生成一次字幕")
			}
			handled, err := e.upgradeSubtitles(ctx, login, d, turn, s, stage)
			if err != nil {
				return nil, "", nil, err
			}
			if handled {
				transcribed = true
				continue
			}
		}
		ids, err := s.targets(d, turn, a.target)
		if err != nil {
			return nil, "", nil, err
		}
		stage(fmt.Sprintf("本机处理 · %s · %d 段", a.label, len(ids)))
		switch a.kind {
		case "scenes", "grade", "transcribe":
			act := cutjob.Action{Kind: a.kind, Scope: "selected"}
			if a.kind == "transcribe" {
				if transcribed {
					return nil, "", nil, errors.New("每轮可生成一次字幕。要同时显示中英文，请使用「生成中英双语字幕」")
				}
				transcribed = true
				d.cleanSpeech = s.clean
				act.Language, _ = a.args["language"].(string)
				if s.language != "" {
					// Only explicit recognition can operate on the newly
					// transcribed cues. Never modify unrelated text tracks.
					if s.language == "en" {
						return nil, "", nil, errors.New("如原声为英文，请使用「识别原声字幕，去标点」。本机不会把其他语言误标为英文")
					}
					act.Language = map[string]string{"zh": "zh", "both": "bilingual"}[s.language]
				}
				if d.cleanSpeech {
					d.notes = append(d.notes, "仅处理新识别的字幕，去掉标点并保留时间码。")
				}
				if act.Language != "original" && !turn.Translate {
					return nil, "", nil, errors.New("请先允许本轮翻译对白，或改用「听写原文字幕」")
				}
			}
			scope := turn
			scope.Selected = ids
			_, _, err = e.extendDialog(ctx, login, d, scope, []cutjob.Action{act}, stage)
		case "detach_audio":
			var voices []string
			for _, id := range ids {
				tr, _, c := d.p.FindClip(id)
				m := d.p.FindMedia(c.MediaID)
				if !tr.Muted && !tr.Hidden && m != nil && m.HasAudio && audible(c) {
					voices = append(voices, id)
				}
			}
			if skip := len(ids) - len(voices); skip != 0 {
				d.notes = append(d.notes, fmt.Sprintf("%d 段已分离、已静音或没有原声，未重复分离。", skip))
			}
			if len(voices) > 0 {
				err = d.add(mustOp("detach_audio", map[string]any{"clipIds": voices}), fmt.Sprintf("分离 %d 段原声，保留原始时间和音量", len(voices)))
			}
		default:
			err = s.applyControl(ctx, d, turn, a, ids)
		}
		if err != nil {
			return nil, "", nil, err
		}
	}
	if !transcribed && (s.clean || s.language != "") {
		stage("正在本机处理字幕，保留原有时间码")
		if err := s.applyCaptions(d, turn); err != nil {
			return nil, "", nil, err
		}
	}
	if len(s.audio) > 0 {
		stage("正在本机匹配音乐与音效")
		var err error
		n, notes := len(d.steps), len(d.notes)
		audio, err = e.studioAudio(ctx, login, p, d, turn, s, stage)
		if err != nil && s.filmPreset && ctx.Err() == nil {
			// Optional score. Do not replay a partial audio plan or discard
			// validated subtitles merely because a library is offline.
			audio = nil
			d.steps, d.notes = d.steps[:n], d.notes[:notes]
			d.notes = append(d.notes, "未新增配乐与音效。"+err.Error()+"。可在音频面板检查本地库后单独添加。")
		} else if err != nil {
			return nil, "", nil, err
		}
	}
	if export {
		if audio != nil {
			return nil, "请先应用配乐方案，再发送「导出成片」确认导出。", nil, nil
		}
		if _, _, err := e.extendDialog(ctx, login, d, turn, []cutjob.Action{{Kind: "export"}}, stage); err != nil {
			return nil, "", nil, err
		}
	}
	if s.filmPreset && s.fees != nil && len(d.steps) > 0 {
		before := filmInputDuration(p, turn)
		if _, hint := s.fees.Estimate(s.filmKey(), before); hint != "" {
			d.notes = append([]string{hint}, d.notes...)
		}
	}
	if len(d.steps) > 0 {
		d.notes = append(d.notes, "本机编辑，可整组撤销。")
	}
	return d.steps, strings.Join(d.notes, " "), audio, nil
}

// The wire format only identifies actual timeline clips. Project virtual
// selections to their hosts for validation but keep effect IDs for execution.
// Never forward an unrecognized instruction with the host substituted.
func (p *Project) studioSelection(turn *cutjob.DialogTurn) *studioCommand {
	cmd := parseStudio(turn.Instruction)
	ids := turn.Selected
	if len(ids) == 0 || len(ids) > 256 {
		return cmd
	}
	var trCount, fxCount int
	var hosts []string
	for i, id := range ids {
		var host *Clip
		if strings.HasPrefix(id, trPrefix) {
			_, host = p.findTransition(id)
			trCount++
		} else if _, _, c := p.FindClip(id); c != nil {
			if c.Kind == "effect" {
				fxCount++
			}
			continue
		} else {
			_, host, _ = p.findFX(id, false)
			if host != nil {
				fxCount++
			}
		}
		if host == nil {
			continue
		} // stale IDs fail DialogTurn.Valid
		if hosts == nil {
			hosts = slices.Clone(ids)
		}
		hosts[i] = host.ID
	}
	if hosts != nil {
		turn.Selected = hosts
	}
	if trCount+fxCount == 0 {
		return cmd
	}
	only := cmd != nil && len(cmd.audio) == 0 && cmd.language == "" && !cmd.clean && len(cmd.edits) == 1
	if trCount != 0 {
		if trCount == len(ids) && only && (cmd.edits[0].kind == "removeTransitions" || cmd.edits[0].kind == "transition") {
			return cmd
		}
		return &studioCommand{problem: "选中的是转场。请只选转场后说「删除转场」，或点选下方视频片段再编辑画面。"}
	}
	if fxCount == len(ids) && only {
		a := &cmd.edits[0]
		if _, clearing := a.args["fx"]; clearing && a.kind == "patch" && a.args["fx"] == nil {
			a.kind, a.target = "removeFX", "fx"
		}
		if a.target == "fx" {
			cmd.fxIDs = slices.Clone(ids)
			return cmd
		}
	}
	return &studioCommand{problem: "选区包含特效条。请只选特效后说「特效强度40%」或「删除特效」。要编辑视频，请点击特效条上方的画面。"}
}
