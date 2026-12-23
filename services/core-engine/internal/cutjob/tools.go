package cutjob

import (
	"slices"
	"strings"
)

// Craft is both the stable key and the Chinese label shown on a cursor.
type Craft string

const (
	CraftMedia   Craft = "素材"
	CraftCut     Craft = "剪辑"
	CraftSound   Craft = "声音"
	CraftGrade   Craft = "调色"
	CraftTitle   Craft = "标题"
	CraftCaption Craft = "字幕"
	CraftDeliver Craft = "交付"
)

// Tool describes a capability a Skill may be granted. ReadOnly means the call
// never changes the timeline and needs no confirmation: it runs while planning.
// Every other tool may only be staged in a plan the user has to approve.
type Tool struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Craft    Craft  `json:"craft"`
	ReadOnly bool   `json:"readOnly"`
	// Film marks the tools made for the film Skill. The console does not
	// preselect them for other Skills.
	Film bool `json:"film,omitempty"`
}

// ToolSubmitPlan only hands a finished plan to the user. Without it an agent
// could never deliver, so it is part of every effective whitelist.
const ToolSubmitPlan = "submit_plan"

// ToolMakeSound needs the optional sound step of a Skill.
const ToolMakeSound = "make_sound"

// AgentToolset tells a desktop which tools the server knows. A server without
// it refuses every request that names the tools of the film Skill.
const AgentToolset = 2

// tools is the complete set, in display order. There is no approval tool.
var tools = []Tool{
	{"get_project", "读取时间线", CraftMedia, true, false},
	{"list_media", "读取素材列表", CraftMedia, true, false},
	{"get_transcript", "读取逐字稿", CraftCaption, true, false},
	{"read_script", "读取剧本", CraftCaption, true, true},
	{"look_at_media", "查看素材画面", CraftMedia, true, false},
	{"note_media", "记录画面笔记", CraftMedia, true, false},
	{"get_frame", "查看成片画面", CraftCut, true, false},
	{"search_media", "查找素材", CraftMedia, true, false},
	{"analyze_media", "分析素材", CraftMedia, true, false},
	{"review_takes", "检查重拍", CraftMedia, true, true},
	{"add_clip", "放入素材", CraftMedia, false, false},
	{"move_clip", "移动片段", CraftCut, false, false},
	{"trim_clip", "修剪片段", CraftCut, false, false},
	{"split_clip", "分割片段", CraftCut, false, false},
	{"delete_clips", "删除片段", CraftCut, false, false},
	{"set_speed", "调整速度", CraftCut, false, false},
	{"add_title", "添加标题", CraftTitle, false, false},
	{"set_captions", "制作字幕", CraftCaption, false, false},
	{"set_bilingual_captions", "制作中英字幕", CraftCaption, false, true},
	{"set_grade", "调色", CraftGrade, false, false},
	{"set_audio", "调整音量和淡变", CraftSound, false, false},
	{"mix_audio", "混音和压低音乐", CraftSound, false, false},
	{"set_transition", "设置转场", CraftCut, false, false},
	{"set_transform", "调整构图", CraftCut, false, false},
	{"freeze_frame", "定格画面", CraftCut, false, false},
	{"set_track", "设置轨道", CraftSound, false, false},
	{"close_gaps", "补上空隙", CraftCut, false, false},
	{"search_audio", "查找音乐音效", CraftSound, true, false},
	{"import_audio", "导入音乐音效", CraftSound, false, false},
	{"detach_audio", "分离原声", CraftSound, false, true},
	{"compose_score", "分段配乐", CraftSound, false, true},
	{ToolMakeSound, "生成音效", CraftSound, false, true},
	{"place_sound", "放入音效", CraftSound, false, true},
	{"export", "导出成片", CraftDeliver, false, false},
	{ToolSubmitPlan, "提交计划", CraftCut, true, false},
}

// actionTools maps each action of the single-call dialog to the tool that
// grants it. music and sfx only place audio that is already in the project.
var actionTools = map[string]string{
	"trim": "trim_clip", "split": "split_clip", "move": "move_clip", "delete": "delete_clips",
	"subtitle": "set_captions", "caption": "set_captions", "volume": "set_audio",
	"music": "add_clip", "sfx": "add_clip", "transition": "set_transition",
}

// Tools returns a copy of the complete table.
func Tools() []Tool { return slices.Clone(tools) }

func FindTool(name string) (Tool, bool) {
	i := slices.IndexFunc(tools, func(t Tool) bool { return t.Name == name })
	if i < 0 {
		return Tool{}, false
	}
	return tools[i], true
}

// UnknownTools returns the names which are not in the table.
func UnknownTools(names []string) (unknown []string) {
	for _, name := range names {
		if _, ok := FindTool(name); !ok {
			unknown = append(unknown, name)
		}
	}
	return unknown
}

// LegacyTools is the grant of a Skill saved before the tools field existed:
// what its 10 actions could change, plus the timeline and source list which
// that request always carried.
func LegacyTools() []string {
	names := []string{"get_project", "list_media", ToolSubmitPlan}
	for _, name := range actionTools {
		names = append(names, name)
	}
	return orderTools(names)
}

// EffectiveTools is the only whitelist an executor may use. It is ordered,
// without duplicates or unknown names. An empty list means a legacy Skill.
func EffectiveTools(names []string) []string {
	if len(names) == 0 {
		return LegacyTools()
	}
	return orderTools(append(slices.Clone(names), ToolSubmitPlan))
}

func orderTools(names []string) []string {
	out := []string{}
	for _, t := range tools {
		if slices.Contains(names, t.Name) {
			out = append(out, t.Name)
		}
	}
	return out
}

// ActionAllowed enforces a whitelist on the actions of the single-call dialog.
func ActionAllowed(kind string, whitelist []string) bool {
	name, ok := actionTools[kind]
	return ok && slices.Contains(whitelist, name)
}

// KnownAction reports whether the single-call dialog has this action at all.
func KnownAction(kind string) bool { _, ok := actionTools[kind]; return ok }

// AllowedActions lists the action kinds covered by a whitelist.
func AllowedActions(whitelist []string) []string {
	return slices.DeleteFunc(slices.Clone(actionKinds), func(kind string) bool { return !ActionAllowed(kind, whitelist) })
}

// ToolLabels renders names for people, leaving unknown names untouched.
func ToolLabels(names []string) string {
	labels := make([]string, len(names))
	for i, name := range names {
		labels[i] = name
		if t, ok := FindTool(name); ok {
			labels[i] = t.Label
		}
	}
	return strings.Join(labels, "、")
}
