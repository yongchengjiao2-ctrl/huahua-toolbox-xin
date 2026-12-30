package cutjob

import (
	"regexp"
	"slices"
)

// Clients opt in on each request. The legacy task gateway and its frozen
// receipts do not acquire access to local analysis, imports or exports.
const DialogV2 = 2

func (t DialogTurn) validDialogMetadata(clips map[string]bool) bool {
	if t.Tighten && (t.EditVersion != DialogV2 || t.TightenScope() == "" || !WantsTighten(t.Instruction)) {
		return false
	}
	if t.EditVersion != DialogV2 {
		return t.EditVersion == 0 && len(t.Main) == 0 && len(t.Rates) == 0 && len(t.Bin) == 0 && !t.Translate
	}
	if len(t.Bin) > 256 || len(t.Main) > len(clips) || len(t.Bin) > 0 && len(t.Clips) > 0 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range t.Main {
		if !clips[id] || seen[id] {
			return false
		}
		seen[id] = true
	}
	for id, r := range t.Rates {
		if !clips[id] || !(r >= 0.1 && r <= 100) {
			return false
		}
	}
	for _, m := range t.Bin {
		if m.Kind != "video" || !dialogID.MatchString(m.ID) || seen[m.ID] || m.Duration < 1 || m.Duration > 7*24*3600*1000000 {
			return false
		}
		seen[m.ID] = true
	}
	return true
}

var (
	explicitExport = regexp.MustCompile(`(?i)导出|输出成片|生成成片|保存成片|渲染成片|export\b|render\b`)
	noExport       = regexp.MustCompile(`(?i)(别|不要|不必|不可|不许|不再|无需|不需要|不能|不用|不想|不准|暂不|先不|勿|拒绝|取消|禁止|避免|停止|暂缓|暂停|如何|怎么|能否|是否|可否|上次|刚才|已经|之前|刚刚|为什么|字幕.{0,5}(是|写|为|改成|显示))[^，。！？,!?；;\n]{0,12}(导出|输出|生成成片|保存成片|渲染|export|render)|不\s*(导出|输出|渲染|生成成片|保存成片)|(do not|don't|never|cancel|without|no|how to|where|when|can you)\s+.{0,14}(export|render)|(导出|输出成片|生成成片|保存成片|渲染成片|export|render)[^，。,；;\n]{0,64}(吗|呢|哪里|在哪|多久|如何|怎么|支持|[?？])`)
	quotedText     = regexp.MustCompile("“[^”]*”|「[^」]*」|『[^』]*』|\"[^\"]*\"|‘[^’]*’|'[^']*'")
)

func AllowsExport(command string) bool {
	command = quotedText.ReplaceAllString(command, "")
	return explicitExport.MatchString(command) && !noExport.MatchString(command)
}

// A pacing request is not permission to delete a list of clips guessed by a
// model. The client explicitly negotiates a single, locally verified edit.
var redundantShot = regexp.MustCompile(`(?i)无用|没用|无效|多余|冗余|冗长|拖沓|空镜|废镜|停顿|空拍|冷场|静默|静音段|重复(片段|画面|镜头)|空白(片段|画面|镜头)`)
var shortenShot = regexp.MustCompile(`去掉|去除|删掉|删除|剪掉|剪去|减掉|清理|剔除|裁掉|移除|拿掉|压缩|缩短|精简|砍掉|切掉`)
var quickPace = regexp.MustCompile(`节奏.{0,8}(快|紧凑|利落|紧密)|(加快|加速|提速|紧凑).{0,6}节奏|紧凑(一)?点|快剪`)
var avoidShorten = regexp.MustCompile(`[?？]|慢点|慢一|放慢|慢下|减慢|太快|过快|偏快|快了|太紧|太短|保留停顿|宁可|能不能|例如|如何|怎么|是否|能否|吗|解释|示例|只回答|字幕.{0,5}(写|为|显示)|保留(全部|所有|每个|每一|原有)|不[要用准许必可想能需得再动]?|避免|禁止|别|勿|上次|之前|刚才|第[0-9一二三四五六七八九十]+|[0-9]+(秒|帧|倍)|[0-9]{1,2}:`)

func WantsTighten(command string) bool {
	command = quotedText.ReplaceAllString(command, "")
	// Negated export is common. It never grants export or changes the edit.
	command = regexpNoRender.ReplaceAllString(command, "")
	if avoidShorten.MatchString(command) {
		return false
	}
	return redundantShot.MatchString(command) && (shortenShot.MatchString(command) || quickPace.MatchString(command)) ||
		quickPace.MatchString(command) && !regexpSpecificEdit.MatchString(command)
}

var regexpNoRender = regexp.MustCompile(`(先|暂时|暂)?(不需要|不要|不用|不必|无需|不|别|勿)(再|自动|直接)?(导出|输出成片|渲染成片)`)
var regexpSpecificEdit = regexp.MustCompile(`变速|倍速|加速播放|快放|配乐|音乐|音量|伴奏|鼓点|音效|台词|语速|剪辑方法|转场|片头|片尾|改成|字幕|文案|标题|写上|字体|调色`)

func (t DialogTurn) TightenScope() string {
	if len(t.Main) == 0 {
		return ""
	}
	if len(t.Selected) == 0 {
		return "main"
	}
	for _, id := range t.Selected {
		if slices.Contains(t.Main, id) {
			return "selected"
		}
	}
	return ""
}

// Validate native directives independently from the frozen legacy schema.
// A scope can only resolve to IDs the editor supplied, never to file paths.
func (t DialogTurn) ValidateActions(steps []Action) ActionIssue {
	if t.EditVersion != DialogV2 {
		return ValidateActions(steps, t.Input())
	}
	if !t.Valid() || len(steps) == 0 {
		return ActionInvalid
	}
	if len(steps) > 64 {
		return ActionTooMany
	}
	clips := map[string]Clip{}
	for _, c := range t.Clips {
		clips[c.ID] = c
	}
	if t.Tighten && steps[0].Kind != "tighten" {
		return ActionTarget
	}
	var classic []Action
	seen := map[string]bool{}
	for i, a := range steps {
		want := Action{Kind: a.Kind}
		if t.Tighten && i > 0 && a.Kind != "export" {
			return ActionInvalid
		}
		switch a.Kind {
		case "tighten":
			if !t.Tighten || i != 0 || a.Scope != t.TightenScope() {
				return ActionTarget
			}
			want.Scope = a.Scope
		case "assemble":
			if len(t.Bin) == 0 || i != 0 || (a.Scope != "all" && a.Scope != "dedupe") {
				return ActionTarget
			}
			want.Scope = a.Scope
		case "export":
			if i != len(steps)-1 || !AllowsExport(t.Instruction) || !slices.Contains([]string{"", "source", "480", "720", "1080", "1440", "2160"}, a.Resolution) {
				return ActionInvalid
			}
			want.Resolution = a.Resolution
		case "scenes", "transcribe", "speed", "grade", "beauty":
			if a.ClipID != "" {
				if a.Scope != "" {
					return ActionTarget
				}
				c, ok := clips[a.ClipID]
				if !ok || !nativeTarget(a.Kind, c.Kind) {
					return ActionTarget
				}
				want.ClipID = a.ClipID
			} else {
				switch a.Scope {
				case "main":
					if len(t.Main) == 0 && !(len(t.Bin) > 0 && steps[0].Kind == "assemble") {
						return ActionTarget
					}
				case "selected":
					if len(t.Selected) == 0 {
						return ActionTarget
					}
				default:
					return ActionTarget
				}
				want.Scope = a.Scope
			}
			if a.Kind == "speed" {
				if a.Rate == nil || !(*a.Rate >= 0.1 && *a.Rate <= 16) {
					return ActionInvalid
				}
				want.Rate = a.Rate
			}
			if a.Kind == "beauty" || a.Kind == "grade" {
				if a.Strength != nil && !(*a.Strength >= 0 && *a.Strength <= 1) {
					return ActionInvalid
				}
				want.Strength = a.Strength
			}
			if a.Kind == "transcribe" {
				if !slices.Contains([]string{"", "original", "zh", "bilingual"}, a.Language) {
					return ActionInvalid
				}
				if a.Language != "" && a.Language != "original" && !t.Translate {
					return ActionInvalid
				}
				want.Language = a.Language
			}
		default:
			if len(t.Bin) > 0 {
				return ActionTarget
			}
			classic = append(classic, a)
			if a.Kind == "delete" {
				delete(clips, a.ClipID)
			}
			continue
		}
		if a != want {
			return ActionInvalid
		}
		k := a.Kind + "/" + a.Scope + "/" + a.ClipID
		if seen[k] {
			return ActionInvalid
		}
		seen[k] = true
	}
	if len(t.Bin) > 0 && steps[0].Kind != "assemble" {
		return ActionTarget
	}
	if len(classic) > 0 {
		return ValidateActions(classic, t.Input())
	}
	return ActionOK
}

func nativeTarget(kind, media string) bool {
	if media == "video" {
		return true
	}
	return (media == "audio" && (kind == "transcribe" || kind == "speed")) || (media == "image" && (kind == "grade" || kind == "beauty"))
}

// Main uses the live working copy so it also covers a just assembled track.
// Selected IDs never fall back to a broader scope if a selection disappears.
func (t DialogTurn) Targets(a Action, main []string, kindOf func(string) string) []string {
	ids := []string{a.ClipID}
	if a.Scope == "main" {
		ids = main
	}
	if a.Scope == "selected" {
		ids = t.Selected
	}
	var out []string
	seen := map[string]bool{}
	for _, id := range ids {
		if !seen[id] && nativeTarget(a.Kind, kindOf(id)) {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out
}

func DialogKind(kind string) bool {
	switch kind {
	case "tighten", "assemble", "scenes", "speed", "transcribe", "grade", "beauty", "export":
		return true
	}
	return KnownAction(kind)
}
