package creation

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ============================================================================
// Real Skill Asset Loaders:
//  - tools/seedance-combat-prompt (27 files ~0.98MB)
//  - tools/bgm-recommender        (38 files ~80KB)
//  - tools/ai-manga-assistant     (23 files ~0.55MB Chrome MV3 extension)
// Plus Standard Skill ZIP Export & One-Click Install (Claude/Codex/Yingce/WorkBuddy/OpenClaw)
// ============================================================================

const Sd05SkillDisplayName = "【Skill】专业SD-05 打斗场景"

type SkillResourceEntry struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"` // sd05 | unarmed | weapon | core | theme | story_beat | reference | agent
	RelativePath string `json:"relativePath"`
	SizeBytes    int64  `json:"sizeBytes"`
	Summary      string `json:"summary,omitempty"`
}

type CombatLibraryInfo struct {
	Available       bool                 `json:"available"`
	RootDir         string               `json:"rootDir"`
	FileCount       int                  `json:"fileCount"`
	TotalBytes      int64                `json:"totalBytes"`
	HasSD05Skill    bool                 `json:"hasSd05Skill"`
	Styles          []map[string]string  `json:"styles"`
	Techniques      []SkillResourceEntry `json:"techniques"`
	CoreDocs        []SkillResourceEntry `json:"coreDocs"`
	VisualStyles    []string             `json:"visualStyles"`
	DurationPresets []string             `json:"durationPresets"`
	CameraPresets   []string             `json:"cameraPresets"`
	RhythmPresets   []string             `json:"rhythmPresets"`
}

type BgmLibraryInfo struct {
	Available       bool                 `json:"available"`
	RootDir         string               `json:"rootDir"`
	FileCount       int                  `json:"fileCount"`
	TotalBytes      int64                `json:"totalBytes"`
	Themes          []SkillResourceEntry `json:"themes"`
	StoryBeats      []SkillResourceEntry `json:"storyBeats"`
	References      []SkillResourceEntry `json:"references"`
	DurationPresets []string             `json:"durationPresets"`
	InstallTargets  []map[string]string  `json:"installTargets"`
}

type MangaExtensionStatus struct {
	Available           bool     `json:"available"`
	RootDir             string   `json:"rootDir"`
	FileCount           int      `json:"fileCount"`
	TotalBytes          int64    `json:"totalBytes"`
	Name                string   `json:"name"`
	Version             string   `json:"version"`
	Description         string   `json:"description"`
	HasDoubaoDownloader bool     `json:"hasDoubaoDownloader"`
	HasCanvasAutoPaste  bool     `json:"hasCanvasAutoPaste"`
	Platforms           []string `json:"platforms"`
}

type bgmRuleDef struct {
	Label    string
	FileName string
	Keywords []string
}

var bgmThemeDefs = []bgmRuleDef{
	{Label: "玄幻仙侠·宗门修真", FileName: "01-xianxia-cultivation.md", Keywords: []string{"仙侠", "修真", "宗门", "剑", "灵气", "渡劫", "飞升", "长老", "秘境", "道侣", "丹药", "御剑"}},
	{Label: "异兽进化·万妖流", FileName: "02-monster-evolution.md", Keywords: []string{"异兽", "妖兽", "进化", "吞噬", "凶兽", "神兽", "巨蟒", "血脉", "妖王"}},
	{Label: "都市逆袭·隐藏大佬", FileName: "03-urban-counterattack.md", Keywords: []string{"逆袭", "战神", "首富", "豪门", "总裁", "打脸", "身份曝光", "都市", "赘婿", "隐藏大佬"}},
	{Label: "古风女频·重生宅斗", FileName: "04-ancient-female.md", Keywords: []string{"重生", "嫡女", "庶女", "宅斗", "王妃", "侯府", "世子", "嫁衣", "和离", "古风女频"}},
	{Label: "种田穿越·年代开荒", FileName: "05-farming-rebirth.md", Keywords: []string{"种田", "穿越", "开荒", "逃荒", "空间", "发家致富", "农家", "囤货"}},
	{Label: "古代战争·家国权谋", FileName: "06-ancient-war.md", Keywords: []string{"战争", "将军", "边关", "攻城", "铁骑", "大军", "沙场", "家国", "兵临城下", "权谋"}},
	{Label: "沙雕搞笑·表情包漫剧", FileName: "07-sandiao-comedy.md", Keywords: []string{"沙雕", "搞笑", "无厘头", "吐槽", "表情包", "离谱", "社死", "哈哈", "爆笑"}},
	{Label: "悬疑灵异·诡异复苏", FileName: "08-suspense-horror.md", Keywords: []string{"悬疑", "灵异", "诡异", "规则怪谈", "凶案", "鬼", "恐怖", "密室", "阴森", "破庙"}},
	{Label: "萌宝带娃·家庭伦理", FileName: "09-mengbao-family.md", Keywords: []string{"萌宝", "萌娃", "奶团子", "爹地", "妈咪", "带娃", "亲生", "家庭"}},
	{Label: "民国谍战·年代风云", FileName: "10-republican-spy.md", Keywords: []string{"民国", "谍战", "特工", "电报", "上海滩", "军阀", "潜伏", "密码"}},
	{Label: "科幻末世·机甲异能", FileName: "11-sci-fi-apocalypse.md", Keywords: []string{"末世", "丧尸", "机甲", "科幻", "星际", "废土", "辐射", "异能", "赛博"}},
	{Label: "现代情感·都市虐恋", FileName: "12-modern-romance.md", Keywords: []string{"虐恋", "分手", "离婚", "哭", "眼泪", "背叛", "深情", "遗憾", "都市情感", "悲伤"}},
	{Label: "宫廷权谋·宫斗宅斗", FileName: "13-palace-power.md", Keywords: []string{"皇帝", "皇后", "妃子", "太后", "宫斗", "朝堂", "圣旨", "金銮殿", "锦衣卫", "陛下"}},
	{Label: "都市异能·脑洞爽文", FileName: "14-urban-ability.md", Keywords: []string{"异能", "超能力", "觉醒", "都市异能", "序列", "神明代理", "副本", "脑洞"}},
	{Label: "年代乡村·家长里短", FileName: "15-rural-period.md", Keywords: []string{"七零", "八零", "年代", "知青", "村口", "供销社", "乡村", "家长里短"}},
	{Label: "系统流·通用爽感", FileName: "16-system-flow.md", Keywords: []string{"系统", "叮", "面板", "签到", "抽奖", "任务完成", "奖励", "升级", "爽感"}},
}

var bgmBeatDefs = []bgmRuleDef{
	{Label: "开场建立", FileName: "01-opening.md", Keywords: []string{"开场", "建立", "序幕", "风雪", "夜晚", "街道", "清晨"}},
	{Label: "人物登场", FileName: "02-character-entry.md", Keywords: []string{"登场", "出场", "走来", "亮相", "缓缓走入", "推门"}},
	{Label: "觉醒突破", FileName: "03-awakening.md", Keywords: []string{"觉醒", "突破", "晋升", "激活", "金光", "血脉", "顿悟"}},
	{Label: "逆袭反杀", FileName: "04-counterattack.md", Keywords: []string{"逆袭", "反杀", "打脸", "反转", "曝光", "下跪", "震惊"}},
	{Label: "战斗高潮", FileName: "05-battle-climax.md", Keywords: []string{"打", "战", "剑", "刀", "杀", "爆发", "交锋", "决战", "劈", "拳", "枪"}},
	{Label: "情感爆发", FileName: "06-emotional-break.md", Keywords: []string{"哭", "泪", "悲", "痛", "别", "死", "拥抱", "崩溃", "告白"}},
	{Label: "结尾收束", FileName: "07-ending.md", Keywords: []string{"结尾", "收束", "离去", "背影", "悬念", "未完待续", "片尾"}},
}

func (s *Service) resolveToolAssetDir(toolName string) string {
	if linked := s.readRuntimeLink(toolName); linked != "" {
		if fi, err := os.Stat(linked); err == nil && fi.IsDir() {
			return filepath.Clean(linked)
		}
	}
	for _, root := range s.discoverAppRoots() {
		cand := filepath.Join(root, "tools", toolName)
		if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
			return filepath.Clean(cand)
		}
	}
	return ""
}

func summarizeMarkdownHeading(filePath string) string {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for _, ln := range lines {
		t := strings.TrimSpace(strings.TrimLeft(ln, "#>*- "))
		if t == "" || strings.HasPrefix(t, "---") || strings.HasPrefix(t, "<!--") || strings.HasPrefix(t, "name:") || strings.HasPrefix(t, "description:") {
			continue
		}
		runes := []rune(t)
		if len(runes) > 64 {
			return string(runes[:64]) + "…"
		}
		return t
	}
	return ""
}

// GetCombatLibrary scans all 27 real files in tools/seedance-combat-prompt/.
func (s *Service) GetCombatLibrary() CombatLibraryInfo {
	dir := s.resolveToolAssetDir("seedance-combat-prompt")
	info := CombatLibraryInfo{
		RootDir: dir,
		Styles: []map[string]string{
			{"value": "wuxia_sword", "label": "武侠刀剑冷兵器对决"},
			{"value": "modern_mma", "label": "现代近身格斗 (拳击/MMA)"},
			{"value": "super_chase", "label": "高能超凡追逐与特效战斗"},
			{"value": "gun_tactical", "label": "战术枪战与掩体对抗 (CQB/实弹火拼)"},
		},
		VisualStyles:    []string{"日式动漫电影感", "国风修仙动画", "写实电影动作", "水墨武侠", "赛博朋克"},
		DurationPresets: []string{"15 秒", "30 秒（双 15 秒拼接）", "按剧情自动拆分（每段≤15秒）"},
		CameraPresets:   []string{"自动匹配运镜", "贴身手持跟拍", "低角度仰拍压迫", "360°环绕交锋", "过肩轴线对招", "120fps 命中升格慢镜"},
		RhythmPresets:   []string{"标准起承转合", "15秒高密度快打（前2秒接敌）", "30秒两轮试探+终结压防链", "慢镜蓄力+爆发一击"},
	}
	if dir == "" {
		return info
	}

	info.Available = true
	sd05Path := filepath.Join(dir, "专业SD-05 打斗场景", "SKILL.md")
	if fi, err := os.Stat(sd05Path); err == nil && !fi.IsDir() {
		info.HasSD05Skill = true
		info.Techniques = append(info.Techniques, SkillResourceEntry{
			ID:           "sd05",
			Name:         Sd05SkillDisplayName,
			Category:     "sd05",
			RelativePath: filepath.ToSlash(filepath.Join("专业SD-05 打斗场景", "SKILL.md")),
			SizeBytes:    fi.Size(),
			Summary:      "Seedance 2.0 (Higgsfield) 专业动作场景与分镜总规（自动拆每段≤15秒）",
		})
	}

	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		fi, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		info.FileCount++
		info.TotalBytes += fi.Size()

		rel, _ := filepath.Rel(dir, p)
		relSlash := filepath.ToSlash(rel)
		if relSlash == "专业SD-05 打斗场景/SKILL.md" {
			return nil
		}
		base := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		if strings.HasSuffix(d.Name(), "专项.md") {
			cat := "unarmed"
			if strings.HasPrefix(d.Name(), "兵器技法") {
				cat = "weapon"
			}
			info.Techniques = append(info.Techniques, SkillResourceEntry{
				ID:           base,
				Name:         base,
				Category:     cat,
				RelativePath: relSlash,
				SizeBytes:    fi.Size(),
				Summary:      summarizeMarkdownHeading(p),
			})
		} else if strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			info.CoreDocs = append(info.CoreDocs, SkillResourceEntry{
				ID:           base,
				Name:         base,
				Category:     "core",
				RelativePath: relSlash,
				SizeBytes:    fi.Size(),
				Summary:      summarizeMarkdownHeading(p),
			})
		}
		return nil
	})

	sort.Slice(info.Techniques, func(i, j int) bool {
		if info.Techniques[i].Category == "sd05" {
			return true
		}
		if info.Techniques[j].Category == "sd05" {
			return false
		}
		return info.Techniques[i].Name < info.Techniques[j].Name
	})
	sort.Slice(info.CoreDocs, func(i, j int) bool { return info.CoreDocs[i].Name < info.CoreDocs[j].Name })
	return info
}

// matchCombatTechniqueFile locates either an explicitly requested specialty file or auto-matches the best
// martial art / weapon .md from the 27-file tools/seedance-combat-prompt/ library.
func (s *Service) matchCombatTechniqueFile(requested, story, style string) (displayName, relPath, excerpt, fullContent string) {
	dir := s.resolveToolAssetDir("seedance-combat-prompt")
	if dir == "" {
		return "", "", "", ""
	}
	reqTrim := strings.TrimSpace(requested)
	if reqTrim == "sd05" || reqTrim == Sd05SkillDisplayName {
		p := filepath.Join(dir, "专业SD-05 打斗场景", "SKILL.md")
		if raw, err := os.ReadFile(p); err == nil {
			txt := string(raw)
			return Sd05SkillDisplayName, "专业SD-05 打斗场景/SKILL.md", clipRunes(txt, 240), txt
		}
	}

	// Explicit match by relative path or display name
	if reqTrim != "" && reqTrim != "auto" && reqTrim != "自动匹配（推荐）" {
		cleanRel := filepath.Clean(reqTrim)
		if !strings.Contains(cleanRel, "..") && !filepath.IsAbs(cleanRel) {
			cand := filepath.Join(dir, cleanRel)
			if raw, err := os.ReadFile(cand); err == nil {
				txt := string(raw)
				name := strings.TrimSuffix(filepath.Base(cand), filepath.Ext(cand))
				return name, filepath.ToSlash(cleanRel), clipRunes(txt, 240), txt
			}
		}
		if matches, err := filepath.Glob(filepath.Join(dir, "*专项.md")); err == nil {
			for _, m := range matches {
				base := strings.TrimSuffix(filepath.Base(m), filepath.Ext(m))
				if strings.EqualFold(base, reqTrim) || strings.Contains(base, reqTrim) {
					if raw, err := os.ReadFile(m); err == nil {
						txt := string(raw)
						return base, filepath.Base(m), clipRunes(txt, 240), txt
					}
				}
			}
		}
	}

	// Keyword-driven auto-matching against real 18 specialty libraries!
	hay := strings.ToLower(story + " " + style)
	keywordToFile := []struct {
		file string
		kws  []string
	}{
		{"兵器技法资料库_修仙高级剑招专项.md", []string{"修仙", "御剑", "剑气", "飞剑", "仙侠", "灵剑", "寒霜"}},
		{"兵器技法资料库_梦想一心太刀专项.md", []string{"太刀", "雷电", "居合", "拔刀斩", "梦想一心"}},
		{"兵器技法资料库_绯雪樱灼流单太刀专项.md", []string{"樱", "单太刀", "绯雪", "刀客", "断魂"}},
		{"兵器技法资料库_剑法专项.md", []string{"剑", "刺剑", "青霜", "双剑", "劈剑"}},
		{"兵器技法资料库_长柄镰刀专项.md", []string{"镰刀", "长柄", "收割"}},
		{"兵器技法资料库_高级轻功专项.md", []string{"轻功", "飞檐", "踏雪", "凌空", "屋顶", "追逐"}},
		{"徒手技法资料库_咏春拳专项.md", []string{"咏春", "寸拳", "黐手", "中线", "快打"}},
		{"徒手技法资料库_太极拳专项.md", []string{"太极", "化劲", "借力", "缠丝", "推手"}},
		{"徒手技法资料库_八卦掌后天六十四掌专项.md", []string{"八卦掌", "游身", "趟泥步", "走圆", "掌法"}},
		{"徒手技法资料库_形意拳专项.md", []string{"形意", "崩拳", "劈拳", "三体式"}},
		{"徒手技法资料库_泰拳专项.md", []string{"泰拳", "膝撞", "肘击", "低扫", "mma", "拳击"}},
		{"徒手技法资料库_洪拳十二桥手专项.md", []string{"洪拳", "桥手", "铁线拳", "硬桥"}},
		{"徒手技法资料库_爪法专项.md", []string{"爪", "龙爪", "鹰爪", "擒拿爪"}},
		{"徒手技法资料库_三十六路擒拿专项.md", []string{"擒拿", "锁腕", "关节", "制服"}},
		{"徒手技法资料库_醉拳醉八仙专项.md", []string{"醉拳", "醉八仙", "醉步"}},
		{"徒手技法资料库_睡梦罗汉拳专项.md", []string{"罗汉", "睡梦"}},
		{"徒手技法资料库_巴西战舞专项.md", []string{"战舞", "卡波耶拉", "空翻", "踢技"}},
		{"徒手技法资料库_36路腿法专项.md", []string{"腿法", "旋踢", "连环踢", "高鞭腿"}},
	}
	for _, m := range keywordToFile {
		for _, kw := range m.kws {
			if strings.Contains(hay, kw) {
				full := filepath.Join(dir, m.file)
				if raw, err := os.ReadFile(full); err == nil {
					txt := string(raw)
					base := strings.TrimSuffix(m.file, ".md")
					return base, m.file, clipRunes(txt, 240), txt
				}
			}
		}
	}

	// Fallback to SD-05 skill doc if present
	if raw, err := os.ReadFile(filepath.Join(dir, "专业SD-05 打斗场景", "SKILL.md")); err == nil {
		txt := string(raw)
		return Sd05SkillDisplayName, "专业SD-05 打斗场景/SKILL.md", clipRunes(txt, 240), txt
	}
	return "", "", "", ""
}

// BuildCombatSkillInvocation builds the 1:1 original Seedance 2.0 AI Skill invocation prompt
// (embedding the full selected specialty or SD-05 SKILL.md rules so external AI platforms need zero setup).
func (s *Service) BuildCombatSkillInvocation(req CombatPromptRequest) (string, string, string, error) {
	story := strings.TrimSpace(req.StoryText)
	if story == "" {
		return "", "", "", fmt.Errorf("%w: 请先粘贴原剧情或写下动作要求", ErrCreationBadInput)
	}
	duration := defaultStrC(req.DurationMode, "按剧情自动拆分（每段≤15秒）")
	visualStyle := defaultStrC(req.VisualStyle, "日式动漫电影感")
	techName, techRel, _, techContent := s.matchCombatTechniqueFile(req.TechniqueFile, story, req.Style)
	displayTech := defaultStrC(techName, "自动匹配（推荐）")

	var b strings.Builder
	if displayTech == Sd05SkillDisplayName {
		b.WriteString("请严格使用文末内置的《专业SD-05 打斗场景》Skill 完整规则，生成 Seedance 2.0（Higgsfield）动作与打斗视频提示词。不要要求用户另行安装或上传 Skill。\n\n")
	} else {
		b.WriteString("请调用 $seedance-combat-prompt skill，严格依据该 skill 的《打戏系统资料索引.md》与下方内置专项资料，生成 Seedance 2.0 高强度打戏分镜提示词。\n\n")
	}
	b.WriteString("【本次任务】\n")
	b.WriteString("- 动作流派：" + resolveCombatStyle(req.Style).label + "\n")
	b.WriteString("- 时长体系：" + duration + "\n")
	b.WriteString("- 画面风格：" + visualStyle + "\n")
	b.WriteString("- 专项资料：" + displayTech + "\n")
	if strings.TrimSpace(req.CameraPreset) != "" && req.CameraPreset != "自动匹配运镜" {
		b.WriteString("- 运镜偏好：" + strings.TrimSpace(req.CameraPreset) + "\n")
	}
	if strings.TrimSpace(req.RhythmPreset) != "" && req.RhythmPreset != "标准起承转合" {
		b.WriteString("- 动作节奏：" + strings.TrimSpace(req.RhythmPreset) + "\n")
	}
	if strings.TrimSpace(req.Environment) != "" {
		b.WriteString("- 场景环境：" + strings.TrimSpace(req.Environment) + "\n")
	}
	b.WriteString("- 输出目标：可直接复制到 Seedance 2.0 使用的标准分镜提示词（每段严格 ≤15 秒）\n\n")

	if len(req.Materials) > 0 {
		b.WriteString(buildMaterialManifest(req.Materials) + "\n")
		b.WriteString("每项参考素材都必须在对应分镜正文中至少引用一次，不得只列清单不使用。\n\n")
	}

	b.WriteString("【原剧情——唯一剧情依据】\n" + story + "\n\n")
	b.WriteString("【执行铁律】\n")
	b.WriteString("1. 不改变人物身份、胜负、生死、伤势、事件顺序和结局；不得擅自增加人物、武器、能力、对白或反转。\n")
	b.WriteString("2. 开头 2 秒必须建立对手、距离、武器/武术风格和能量节奏；动作必须有蓄力、执行、碰撞、反应和恢复的物理因果。\n")
	b.WriteString("3. 使用有效中景裁切和清楚的镜头轴线，角色位置、朝向、左右手、武器、伤势、服装破损与环境损坏必须连续。\n")
	if strings.Contains(duration, "30") {
		b.WriteString("4. 按 30 秒双 15 秒体系输出两个可独立生成又能无缝拼接的分镜；第二镜必须精确承接第一镜最后姿势、方向、伤势和镜头运动。\n")
	} else if strings.Contains(duration, "自动") {
		b.WriteString("4. 先理解完整剧情，再按具体事件节点拆镜；每段最多 15 秒，不机械凑满。每段写「承接上一镜」和「下一镜衔接点」。\n")
	} else {
		b.WriteString("4. 按 15 秒体系输出清楚的相对时间轴，动作量必须能在标注时间内真实完成，并在明确剧情结果处结束。\n")
	}
	b.WriteString("5. 写清攻击路径、防守/闪避、冲击反应、环境反馈、相机运动与速度变化，避免空泛的「激烈打斗」。\n")
	if !req.ExcludeSound {
		b.WriteString("6. 为每个关键动作同步打击声、兵器声、脚步、呼吸、环境声和配乐节拍，音效必须与碰撞帧对齐。\n")
	}
	if !req.ExcludeNegative {
		b.WriteString("7. 末尾附负面约束与连续性自检：禁止瞬移、跳轴、穿模、武器复原、伤势消失、动作重复、速度失真和无反应碰撞。\n")
	}
	b.WriteString("\n请直接输出最终分镜提示词，不要复述需求，不要省略时间轴、连续性起点/终点、相机与声音。\n")

	if techContent != "" {
		heading := "【内置专项资料原文——请直接据此编排，不要求本机另装 Skill】"
		if displayTech == Sd05SkillDisplayName {
			heading = "【内置《专业SD-05 打斗场景》Skill 完整原文——必须严格执行，不要求本机另装 Skill】"
		}
		b.WriteString("\n" + heading + "\n" + strings.TrimSpace(techContent))
	}

	return strings.TrimSpace(b.String()), displayTech, techRel, nil
}

// GetBgmLibrary scans all 38 real files in tools/bgm-recommender/.
func (s *Service) GetBgmLibrary() BgmLibraryInfo {
	dir := s.resolveToolAssetDir("bgm-recommender")
	info := BgmLibraryInfo{
		RootDir:         dir,
		DurationPresets: []string{"按剧本时间自动判断", "约 15 秒", "约 30 秒", "约 60 秒", "约 90 秒", "约 180 秒", "自定义（写在剧本中）"},
		InstallTargets: []map[string]string{
			{"id": "claude", "label": "Claude Code", "hint": `%USERPROFILE%\.claude\skills`},
			{"id": "codex", "label": "Codex / ChatGPT 桌面", "hint": `%USERPROFILE%\.agents\skills`},
			{"id": "yingce", "label": "影策 / WorkBuddy", "hint": `%USERPROFILE%\.workbuddy\skills`},
			{"id": "openclaw", "label": "OpenClaw", "hint": `%USERPROFILE%\.openclaw\skills`},
		},
	}
	if dir == "" {
		return info
	}
	info.Available = true
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		fi, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		info.FileCount++
		info.TotalBytes += fi.Size()
		return nil
	})

	for _, td := range bgmThemeDefs {
		rel := filepath.ToSlash(filepath.Join("references", "themes", td.FileName))
		full := filepath.Join(dir, "references", "themes", td.FileName)
		if fi, err := os.Stat(full); err == nil {
			info.Themes = append(info.Themes, SkillResourceEntry{
				ID:           td.Label,
				Name:         td.Label,
				Category:     "theme",
				RelativePath: rel,
				SizeBytes:    fi.Size(),
				Summary:      summarizeMarkdownHeading(full),
			})
		}
	}
	for _, bd := range bgmBeatDefs {
		rel := filepath.ToSlash(filepath.Join("references", "story-beats", bd.FileName))
		full := filepath.Join(dir, "references", "story-beats", bd.FileName)
		if fi, err := os.Stat(full); err == nil {
			info.StoryBeats = append(info.StoryBeats, SkillResourceEntry{
				ID:           bd.Label,
				Name:         bd.Label,
				Category:     "story_beat",
				RelativePath: rel,
				SizeBytes:    fi.Size(),
				Summary:      summarizeMarkdownHeading(full),
			})
		}
	}

	coreRefs := []string{
		"SKILL.md",
		"references/emotion-classification.md",
		"references/music-elements.md",
		"references/music-structure.md",
		"references/bgm-scene-template.md",
		"references/platform-keywords.md",
		"references/bgm-mapping-rules.md",
		"references/output-template.md",
	}
	for _, rel := range coreRefs {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if fi, err := os.Stat(full); err == nil {
			info.References = append(info.References, SkillResourceEntry{
				ID:           strings.TrimSuffix(filepath.Base(rel), ".md"),
				Name:         filepath.Base(rel),
				Category:     "reference",
				RelativePath: rel,
				SizeBytes:    fi.Size(),
				Summary:      summarizeMarkdownHeading(full),
			})
		}
	}
	return info
}

func (s *Service) detectBgmThemeAndBeat(req BGMRecommendRequest) (themeDef bgmRuleDef, beatDef bgmRuleDef, jianyingKws, aigeiKws []string, musicElements string) {
	combined := strings.ToLower(req.ScriptExcerpt + " " + strings.Join(req.MoodTags, " ") + " " + req.SceneType)

	// Theme match
	themeDef = bgmThemeDefs[0]
	matchedTheme := false
	reqTheme := strings.TrimSpace(req.Theme)
	if reqTheme != "" && reqTheme != "自动判断（推荐）" && reqTheme != "auto" {
		for _, td := range bgmThemeDefs {
			if td.Label == reqTheme || strings.Contains(td.Label, reqTheme) || td.FileName == reqTheme {
				themeDef = td
				matchedTheme = true
				break
			}
		}
	}
	if !matchedTheme {
		bestScore := 0
		for _, td := range bgmThemeDefs {
			score := 0
			for _, kw := range td.Keywords {
				if strings.Contains(combined, strings.ToLower(kw)) {
					score++
				}
			}
			if score > bestScore {
				bestScore = score
				themeDef = td
			}
		}
	}

	// Story beat match
	beatDef = bgmBeatDefs[4] // default 战斗高潮
	matchedBeat := false
	reqBeat := strings.TrimSpace(req.StoryBeat)
	if reqBeat != "" && reqBeat != "自动识别（推荐）" && reqBeat != "auto" {
		for _, bd := range bgmBeatDefs {
			if bd.Label == reqBeat || strings.Contains(bd.Label, reqBeat) || bd.FileName == reqBeat {
				beatDef = bd
				matchedBeat = true
				break
			}
		}
	}
	if !matchedBeat {
		bestScore := 0
		for _, bd := range bgmBeatDefs {
			score := 0
			for _, kw := range bd.Keywords {
				if strings.Contains(combined, strings.ToLower(kw)) {
					score++
				}
			}
			if score > bestScore {
				bestScore = score
				beatDef = bd
			}
		}
	}

	// Parse real keywords & music elements directly from references/themes/<file>
	dir := s.resolveToolAssetDir("bgm-recommender")
	if dir != "" {
		themePath := filepath.Join(dir, "references", "themes", themeDef.FileName)
		if raw, err := os.ReadFile(themePath); err == nil {
			jy, ag, elems := parseBgmThemeMarkdown(string(raw))
			jianyingKws = jy
			aigeiKws = ag
			musicElements = elems
		}
	}
	if len(jianyingKws) == 0 {
		jianyingKws = []string{themeDef.Label + "纯音乐", beatDef.Label + "燃向配乐", "影视紧张史诗鼓点"}
	}
	if len(aigeiKws) == 0 {
		aigeiKws = []string{"影视配乐纯音乐", "短剧悬疑紧张BGM", "高燃转场管弦乐"}
	}
	return themeDef, beatDef, jianyingKws, aigeiKws, musicElements
}

func parseBgmThemeMarkdown(md string) (jianyingKws, aigeiKws []string, musicElements string) {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	section := ""
	var elemParts []string
	for _, raw := range lines {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "#") {
			low := strings.ToLower(ln)
			switch {
			case strings.Contains(low, "剪映"):
				section = "jianying"
			case strings.Contains(low, "爱给"):
				section = "aigei"
			case strings.Contains(low, "关键词") || strings.Contains(low, "搜索词"):
				section = "keywords"
			case strings.Contains(low, "乐器") || strings.Contains(low, "元素") || strings.Contains(low, "配器"):
				section = "elements"
			default:
				section = ""
			}
			continue
		}
		item := strings.TrimSpace(strings.TrimLeft(ln, "-*•0123456789.、 "))
		if item == "" {
			continue
		}
		if strings.Contains(item, "剪映") && (strings.Contains(item, "：") || strings.Contains(item, ":")) {
			parts := strings.SplitN(strings.ReplaceAll(item, "：", ":"), ":", 2)
			for _, tok := range splitKeywordList(parts[1]) {
				if len(jianyingKws) < 6 {
					jianyingKws = append(jianyingKws, tok)
				}
			}
			continue
		}
		if strings.Contains(item, "爱给") && (strings.Contains(item, "：") || strings.Contains(item, ":")) {
			parts := strings.SplitN(strings.ReplaceAll(item, "：", ":"), ":", 2)
			for _, tok := range splitKeywordList(parts[1]) {
				if len(aigeiKws) < 6 {
					aigeiKws = append(aigeiKws, tok)
				}
			}
			continue
		}
		switch section {
		case "jianying":
			for _, tok := range splitKeywordList(item) {
				if len(jianyingKws) < 6 {
					jianyingKws = append(jianyingKws, tok)
				}
			}
		case "aigei":
			for _, tok := range splitKeywordList(item) {
				if len(aigeiKws) < 6 {
					aigeiKws = append(aigeiKws, tok)
				}
			}
		case "keywords":
			for _, tok := range splitKeywordList(item) {
				if len(jianyingKws) < 4 {
					jianyingKws = append(jianyingKws, tok)
				} else if len(aigeiKws) < 4 {
					aigeiKws = append(aigeiKws, tok)
				}
			}
		case "elements":
			if len(elemParts) < 4 {
				elemParts = append(elemParts, item)
			}
		}
	}
	return jianyingKws, aigeiKws, strings.Join(elemParts, "；")
}

func splitKeywordList(s string) []string {
	var out []string
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool {
		return r == '、' || r == '，' || r == ',' || r == '/' || r == '｜' || r == '|' || r == '；' || r == ';'
	}) {
		t := strings.TrimSpace(strings.Trim(tok, "`\"'“”「」"))
		if t != "" && len([]rune(t)) <= 24 {
			out = append(out, t)
		}
	}
	return out
}

// BuildBgmSkillInvocation builds the 1:1 original MainForm.BgmRecommender.cs full Skill invocation prompt
// by directly reading tools/bgm-recommender/SKILL.md + core references + matched theme & story-beat markdown files.
func (s *Service) BuildBgmSkillInvocation(req BGMRecommendRequest) (string, error) {
	script := strings.TrimSpace(req.ScriptExcerpt)
	if script == "" {
		return "", fmt.Errorf("%w: 请先粘贴剧本、分镜或剧情简介", ErrCreationBadInput)
	}
	dir := s.resolveToolAssetDir("bgm-recommender")
	if dir == "" {
		return "", fmt.Errorf("%w: 未找到内置 tools/bgm-recommender Skill 资源库", ErrCreationNotFound)
	}
	themeDef, beatDef, _, _, _ := s.detectBgmThemeAndBeat(req)
	themeLabel := defaultStrC(req.Theme, themeDef.Label)
	beatLabel := defaultStrC(req.StoryBeat, beatDef.Label)
	durLabel := defaultStrC(req.DurationLabel, "按剧本时间自动判断")

	var p strings.Builder
	p.WriteString("请直接执行下方内置的《剧本情绪 BGM 推荐》Skill 规则。不要要求用户安装、上传或配置 Skill，也不要省略分析步骤。\n")
	p.WriteString("你的任务是把剧本拆成真正需要换音乐的场次与情绪阶段，输出剪辑人员能直接照做的纯音乐 BGM 方案。\n\n")
	p.WriteString("【本次任务】\n")
	p.WriteString("- 题材：" + themeLabel + "\n")
	p.WriteString("- 剧情节点：" + beatLabel + "\n")
	p.WriteString("- 参考时长：" + durLabel + "\n")
	if req.FullEpisode || !req.SingleClipOnly {
		p.WriteString("- 分析范围：完整剧本；按场次和情绪转折自动分段\n")
	} else {
		p.WriteString("- 分析范围：当前片段；只分析必要的音乐变化\n")
	}
	if !req.OmitTiming {
		p.WriteString("- 时间设计：必须给出 BGM 进入、变化、高潮、退出的时间或明确剧情锚点\n")
	} else {
		p.WriteString("- 时间设计：可用剧情锚点代替具体秒数\n")
	}
	p.WriteString("- 音乐限制：只推荐纯音乐/影视配乐方向，不推荐具体歌曲名，不要歌词和人声歌曲\n\n")
	p.WriteString("【输出格式——必须完整】\n")
	p.WriteString("1. 标题：作品/集数 + BGM 推荐。\n")
	p.WriteString("2. 每个场次先写「场次、场景名、预计时长」和一句剧情/情绪曲线说明。\n")
	p.WriteString("3. 按情绪变化拆成阶段，每阶段写：时间范围或剧情锚点、剧情功能、题材、主/副情绪、强度、节奏、推荐音乐方向、音乐元素、BGM进入、BGM变化、结束方式。\n")
	p.WriteString("4. 每阶段分别给出 3 个可复制的「剪映搜索词」和 3 个「爱给网搜索词」，再给 1 个搜索不到时的备选方向。\n")
	p.WriteString("5. 同一场不能从头到尾只用一条高燃音乐；必须跟随铺垫、升级、高潮、收尾变化。\n\n")
	p.WriteString("【原剧本——唯一剧情依据】\n" + script + "\n\n")

	appendFile := func(rel, heading string) {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return
		}
		p.WriteString("【内置规则：" + heading + "】\n")
		p.WriteString(strings.TrimSpace(string(raw)) + "\n\n")
	}

	appendFile("SKILL.md", "核心 Skill")
	for _, rel := range []string{
		"references/emotion-classification.md",
		"references/music-elements.md",
		"references/music-structure.md",
		"references/bgm-scene-template.md",
		"references/platform-keywords.md",
		"references/bgm-mapping-rules.md",
		"references/output-template.md",
	} {
		appendFile(rel, strings.TrimSuffix(filepath.Base(rel), ".md"))
	}
	appendFile("references/themes/"+themeDef.FileName, "题材专项规则："+themeDef.Label)
	if strings.TrimSpace(req.StoryBeat) != "" && req.StoryBeat != "自动识别（推荐）" {
		appendFile("references/story-beats/"+beatDef.FileName, "剧情节点规则："+beatDef.Label)
	} else {
		for _, bd := range bgmBeatDefs {
			appendFile("references/story-beats/"+bd.FileName, "剧情节点规则："+bd.Label)
		}
	}
	return strings.TrimSpace(p.String()), nil
}

// resolveSkillPackageInfo maps skillID ("combat" | "seedance-combat-prompt" | "bgm" | "bgm-recommender")
// to its source directory and canonical install folder name.
func (s *Service) resolveSkillPackageInfo(skillID string) (srcDir, folderName, zipFileName string, err error) {
	switch strings.ToLower(strings.TrimSpace(skillID)) {
	case "combat", "seedance", "seedance-combat-prompt", "sd05":
		srcDir = s.resolveToolAssetDir("seedance-combat-prompt")
		folderName = "seedance-combat-prompt"
		zipFileName = "seedance-combat-prompt-skill.zip"
	case "bgm", "bgm-recommender", "script-bgm-recommender":
		srcDir = s.resolveToolAssetDir("bgm-recommender")
		folderName = "script-bgm-recommender"
		zipFileName = "script-bgm-recommender-skill.zip"
	default:
		return "", "", "", fmt.Errorf("%w: 不支持的 Skill 标识 %q（支持 combat / bgm）", ErrCreationBadInput, skillID)
	}
	if srcDir == "" {
		return "", "", "", fmt.Errorf("%w: 未在本地找到 %s Skill 资源目录", ErrCreationNotFound, folderName)
	}
	return srcDir, folderName, zipFileName, nil
}

// ExportSkillZip packages all real files of seedance-combat-prompt (27 files) or bgm-recommender (38 files)
// into a standard portable Skill ZIP archive (optionally writing to savePath in local mode).
func (s *Service) ExportSkillZip(skillID, savePath string) (zipBytes []byte, fileName string, fileCount int, savedTo string, err error) {
	srcDir, _, zipName, err := s.resolveSkillPackageInfo(skillID)
	if err != nil {
		return nil, "", 0, "", err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err = filepath.WalkDir(srcDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d == nil || d.IsDir() {
			return walkErr
		}
		rel, relErr := filepath.Rel(srcDir, p)
		if relErr != nil {
			return relErr
		}
		w, createErr := zw.Create(filepath.ToSlash(rel))
		if createErr != nil {
			return createErr
		}
		f, openErr := os.Open(p)
		if openErr != nil {
			return openErr
		}
		_, copyErr := io.Copy(w, f)
		_ = f.Close()
		if copyErr != nil {
			return copyErr
		}
		fileCount++
		return nil
	})
	if err != nil {
		_ = zw.Close()
		return nil, "", 0, "", err
	}
	if err := zw.Close(); err != nil {
		return nil, "", 0, "", err
	}
	data := buf.Bytes()

	cleanSave := strings.TrimSpace(strings.Trim(savePath, `"`))
	if cleanSave != "" {
		if s.mode == "server" {
			return nil, "", 0, "", fmt.Errorf("%w: 云端多租户模式不支持写入宿主机任意路径", ErrCreationForbidden)
		}
		if !strings.HasSuffix(strings.ToLower(cleanSave), ".zip") {
			cleanSave += ".zip"
		}
		if err := os.MkdirAll(filepath.Dir(cleanSave), 0o755); err != nil {
			return nil, "", 0, "", err
		}
		if err := os.WriteFile(cleanSave, data, 0o644); err != nil {
			return nil, "", 0, "", err
		}
		savedTo = cleanSave
	}
	return data, zipName, fileCount, savedTo, nil
}

// InstallSkillToPlatforms installs a real Skill directory (27 or 38 files) into local Claude/Codex/Yingce/OpenClaw/custom skill folders.
func (s *Service) InstallSkillToPlatforms(skillID string, platforms []string, customTargetDir string) (map[string]any, error) {
	if s.mode == "server" {
		return nil, fmt.Errorf("%w: 云端多租户模式不支持写入宿主机 Skill 目录，请导出标准 Skill ZIP 包", ErrCreationForbidden)
	}
	srcDir, folderName, _, err := s.resolveSkillPackageInfo(skillID)
	if err != nil {
		return nil, err
	}

	home, _ := os.UserHomeDir()
	var targets []string
	seen := make(map[string]bool)
	addTarget := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		low := strings.ToLower(clean)
		if !seen[low] {
			seen[low] = true
			targets = append(targets, clean)
		}
	}

	for _, plat := range platforms {
		switch strings.ToLower(strings.TrimSpace(plat)) {
		case "claude", "claude_code":
			if home != "" {
				addTarget(filepath.Join(home, ".claude", "skills", folderName))
			}
		case "codex", "agents", "chatgpt":
			if home != "" {
				addTarget(filepath.Join(home, ".agents", "skills", folderName))
			}
		case "yingce", "workbuddy", "codebuddy":
			if home != "" {
				addTarget(filepath.Join(home, ".workbuddy", "skills", folderName))
			}
			if yDir := s.readRuntimeLink("yingce"); yDir != "" {
				addTarget(filepath.Join(yDir, "skills", folderName))
			}
		case "openclaw":
			if home != "" {
				addTarget(filepath.Join(home, ".openclaw", "skills", folderName))
			}
		case "all":
			if home != "" {
				addTarget(filepath.Join(home, ".claude", "skills", folderName))
				addTarget(filepath.Join(home, ".agents", "skills", folderName))
				addTarget(filepath.Join(home, ".workbuddy", "skills", folderName))
				addTarget(filepath.Join(home, ".openclaw", "skills", folderName))
			}
		}
	}

	if custom := strings.TrimSpace(strings.Trim(customTargetDir, `"`)); custom != "" {
		if strings.EqualFold(filepath.Base(custom), folderName) {
			addTarget(custom)
		} else {
			addTarget(filepath.Join(custom, folderName))
		}
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: 请至少选择一个目标平台或指定自定义安装目录", ErrCreationBadInput)
	}

	copiedFiles := 0
	for _, target := range targets {
		n, copyErr := copyDirRecursive(srcDir, target)
		if copyErr != nil {
			return nil, fmt.Errorf("安装 Skill 到 %s 失败: %w", target, copyErr)
		}
		copiedFiles = n
	}

	return map[string]any{
		"ok":               true,
		"skillName":        folderName,
		"fileCount":        copiedFiles,
		"installedTargets": targets,
	}, nil
}

func copyDirRecursive(src, dst string) (int, error) {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	count := 0
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(src, p)
		if relErr != nil {
			return relErr
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		if writeErr := os.WriteFile(target, raw, 0o644); writeErr != nil {
			return writeErr
		}
		count++
		return nil
	})
	return count, err
}

// GetMangaExtensionStatus inspects the migrated 23-file tools/ai-manga-assistant MV3 Chrome extension.
func (s *Service) GetMangaExtensionStatus() MangaExtensionStatus {
	dir := s.resolveToolAssetDir("ai-manga-assistant")
	st := MangaExtensionStatus{
		RootDir:   dir,
		Platforms: []string{"豆包", "即梦", "可灵", "DeepSeek", "Kimi", "通义千问", "Gemini", "ChatGPT", "LiblibAI"},
	}
	if dir == "" {
		return st
	}
	manifestPath := filepath.Join(dir, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return st
	}
	st.Available = true
	var manifest struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}
	if json.Unmarshal(raw, &manifest) == nil {
		st.Name = manifest.Name
		st.Version = manifest.Version
		st.Description = manifest.Description
	}
	if _, err := os.Stat(filepath.Join(dir, "content-scripts", "doubao", "downloader-bridge.js")); err == nil {
		st.HasDoubaoDownloader = true
	}
	if _, err := os.Stat(filepath.Join(dir, "content-scripts", "canvas-auto-paste.js")); err == nil {
		st.HasCanvasAutoPaste = true
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d == nil || d.IsDir() {
			return nil
		}
		if fi, e := d.Info(); e == nil {
			st.FileCount++
			st.TotalBytes += fi.Size()
		}
		return nil
	})
	return st
}

func clipRunes(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen]) + "…"
}
