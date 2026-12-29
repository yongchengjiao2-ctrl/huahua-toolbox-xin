package catalog

import "strings"

// Entry.ID is also the data-cut-entry value on the corresponding control.
// Multiple controls can open one feature, and one launcher can open multiple features.
type Entry struct {
	ID     string `json:"entryId"`
	Area   string `json:"area"`
	Label  string `json:"label"`
	Source string `json:"source,omitempty"`
}
type Feature struct {
	AppID      string  `json:"appId"`
	ID         string  `json:"featureId"`
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Capability string  `json:"capability,omitempty"`
	Mode       string  `json:"mode,omitempty"`
	Billing    string  `json:"billing"`
	Entries    []Entry `json:"entries"`
}

func entry(id, label, component string) Entry {
	area, _, _ := strings.Cut(id, ".")
	return Entry{id, area, label, "apps/huahua-cut-ui/src/" + component + ".tsx"}
}
func editor(id, label, component string) Entry { return entry(id, label, "editor/"+component) }
func card(id, label string) Entry              { return editor("left.ai."+id, "AI / "+label, "Library") }

func cutFeatures() []Feature {
	var out []Feature
	add := func(key, name, category, billing, capability, mode string, entries ...Entry) {
		// The two rail launchers open groups, not additional billable operations.
		var opensAI, opensMusic bool
		for _, e := range entries {
			opensAI = opensAI || strings.HasPrefix(e.ID, "left.ai.")
			opensMusic = opensMusic || strings.HasPrefix(e.ID, "left.music.") || strings.HasPrefix(e.ID, "left.sfx.") || e.ID == "left.woosh"
		}
		if opensAI {
			entries = append(entries, editor("left.tab.ai", "AI", "Library"))
		}
		if opensMusic {
			entries = append(entries, editor("left.tab.music", "音乐音效", "Library"))
		}
		out = append(out, Feature{"cut", "cut." + key, name, category, capability, mode, billing, entries})
	}
	// A service selection has one canonical feature ID. Only the existing gateway
	// handles quotes and settlement. Never sum prices across entry aliases.
	ai := func(key, name string, entries ...Entry) {
		cap, mode, _ := strings.Cut(key, ".")
		add(key, name, "ai", "gateway", cap, mode, entries...)
	}
	local := func(key, name string, entries ...Entry) { add(key, name, "local", "free", "", "", entries...) }
	launcher := editor("top.agent", "粗剪 / 对话", "Editor")
	rough := editor("right.rough", "粗剪", "AgentPanel")
	script := editor("right.script", "粗剪 / 剧本剪辑", "RoughCut")
	ai("copywrite", "粗剪 · 剧本规划与文案", launcher, rough, script, card("copywrite", "文案"))
	ai("agent", "对话改片", launcher, editor("right.chat", "对话", "AgentPanel"))
	ai("vision", "画面识别", card("vision", "画面理解"), script, editor("left.music.vision", "音乐音效 / 云端视觉增强", "SoundAutomation"))
	ai("asr", "语音识别与字幕", card("asr", "识别字幕"), editor("left.text.asr", "文本 / 识别字幕与文稿匹配", "Library"), script)
	ai("tts", "配音", card("tts", "配音"), editor("right.tts", "文字检查器 / 文本朗读", "Inspector"))
	soundCard := card("sfx", "音效（请在音乐音效面板生成）")
	ai("sfx.text", "文字生成音效", editor("left.sfx.text", "音乐音效 / AI 声音设计 / 独立音效", "SoundDesign"),
		editor("left.sfx.music", "音乐音效 / AI 声音设计 / 独立音乐", "SoundDesign"), soundCard)
	ai("sfx.video", "视频拟音", editor("left.sfx.video", "音乐音效 / AI 声音设计 / 视频配声", "SoundDesign"),
		editor("left.music.cloud", "音乐音效 / AI 声音设计", "MusicTab"), soundCard)
	ai("sfx.separate", "音乐与人声分离", editor("left.sfx.separate", "音乐音效 / AI 声音设计 / 历史订单 / 历史分轨", "SfxStudio"), soundCard)
	ai("title", "标题生成", card("title", "标题"))
	ai("translate", "字幕翻译", card("translate", "字幕翻译"))
	ai("cover", "封面生成", card("cover", "AI 图片"))
	local("music.plan", "本机分段配乐", editor("left.music.plan", "音乐音效 / 本地库 / 分段配乐", "SoundAutomation"))
	local("music.tags", "本机听音打标", editor("left.music.tags", "音乐音效 / 本地库 / 听音打标", "SoundAutomation"))
	local("music.local", "本机音乐与音效库", editor("left.music.local", "音乐音效 / 本地库", "MusicTab"))
	add("music.lx", "洛雪音乐", "resource", "free", "", "", editor("left.music.lx", "音乐音效 / 洛雪音乐", "MusicTab"))
	// 声音设计有自己的开关、单价和账本（站长后台「声音设计」页），不走剪辑网关，也不受云端锁影响；编号和积分账本里的一致
	add("sound.design", "声音设计", "resource", "sound", "", "", editor("left.music.design", "音频 / 声音设计", "MusicTab"),
		editor("left.sound.design", "音频 / 声音设计 / 生成声音", "design/Panels"), editor("timeline.menu.sound", "片段右键 / 生成声音", "Timeline"))
	add("sound.split", "拆分声音", "resource", "sound", "", "", editor("left.music.split", "音频 / 拆分声音", "MusicTab"),
		editor("left.sound.split", "音频 / 拆分声音 / 拆分", "design/Panels"))
	local("sfx.woosh", "本机 Woosh 音效", editor("left.woosh", "音乐音效 / 本地库 / 本机 Woosh", "SfxStudio"))
	add("account", "会员账户与积分", "member", "account", "", "", entry("top.account", "头像 / 账号与积分", "ui/AvatarMenu"))
	local("export", "导出成片", editor("top.export", "导出", "Editor"))
	local("split", "片段分割", editor("timeline.split", "分割 Ctrl+B", "Timeline"), editor("timeline.menu.split", "片段右键 / 分割", "Timeline"))
	local("scenes", "智能镜头分割", card("scenes", "镜头切分"), editor("timeline.scenes", "智能分割", "Timeline"), editor("timeline.menu.scenes", "片段右键 / 智能镜头分割", "Timeline"))
	for _, v := range [][2]string{{"media", "素材"}, {"text", "文本与字幕"}, {"sticker", "贴纸"}, {"effect", "特效"}, {"transition", "转场"}, {"filter", "滤镜"}, {"adjust", "调节"}} {
		local(v[0], v[1], editor("left.tab."+v[0], v[1], "Library"))
	}
	for _, v := range [][2]string{{"beat", "节拍检测"}, {"zoom", "自动推拉"}, {"grade", "调色"}, {"denoise", "降噪"}, {"loudness", "响度统一"}, {"autocut", "去停顿"}} {
		local(v[0], v[1], card(v[0], v[1]))
	}
	return out
}

var features = cutFeatures()

// The task executor has no step for these two. Their Skills and bindings can be
// kept as drafts, but no release will ever contain them.
var unpublishable = map[string]string{
	"cut.cover":        "封面生成",
	"cut.sfx.separate": "音乐与人声分离",
}

// PublishIssue explains, before any release work starts, why a feature cannot
// be published. Empty means it can.
func PublishIssue(feature string) string {
	name := unpublishable[feature]
	if name == "" {
		return ""
	}
	return name + "暂不支持发布。草稿和模型绑定可以保存，剪辑端暂时用不到"
}

// CutFeatureID returns no binding for unsupported capability/mode combinations.
func CutFeatureID(capability, mode string) string {
	if capability == "" {
		return ""
	}
	if capability != "sfx" {
		mode = ""
	}
	for _, f := range features {
		if f.Capability == capability && f.Mode == mode {
			return f.ID
		}
	}
	return ""
}

// CutServiceFeatureID also resolves bundled and cached services that predate featureId.
func CutServiceFeatureID(capability, mode, service string) string {
	if capability == "roughcut" {
		switch service {
		case "rc.quickcut", "rc.polish", "rc.check":
			// Cached local services keep their historical identity. These IDs
			// have no current launcher and must not enter the live directory.
			return "cut." + service
		case "rc.subs":
			return CutFeatureID("asr", "")
		}
		capability = service
	}
	for _, f := range features {
		if f.Category == "local" && f.ID == "cut."+capability {
			return f.ID
		}
	}
	return CutFeatureID(capability, mode)
}

type FeatureQuery struct{ AppID, FeatureID, EntryID, Area, Capability, Mode string }

func Features(q FeatureQuery, public bool) []Feature {
	out := []Feature{}
	for _, f := range features {
		if q.AppID != f.AppID || (q.FeatureID != "" && q.FeatureID != f.ID) ||
			(q.Capability != "" && q.Capability != f.Capability) || (q.Mode != "" && q.Mode != f.Mode) {
			continue
		}
		entries := []Entry{}
		for _, e := range f.Entries {
			if (q.EntryID != "" && q.EntryID != e.ID) || (q.Area != "" && q.Area != e.Area) {
				continue
			}
			if public {
				e.Source = ""
			}
			entries = append(entries, e)
		}
		if len(entries) > 0 {
			f.Entries = entries
			out = append(out, f)
		}
	}
	return out
}
