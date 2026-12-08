package yingce

import (
	"fmt"
	"strings"
)

type DramaStylePreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Badge       string `json:"badge"`
	Medium      string `json:"medium"`
	Era         string `json:"era"`
	PromptBlock string `json:"promptBlock"`
	AccentColor string `json:"accentColor"`
}

type ExtractionTemplateSpec struct {
	ID           string `json:"id"` // original | four-panel | side-portrait
	Name         string `json:"name"`
	ShortName    string `json:"shortName"`
	LayoutBadge  string `json:"layoutBadge"`
	Description  string `json:"description"`
	SystemPrompt string `json:"systemPrompt"`
}

type StoryboardTemplateSpec struct {
	SchemaVersion        int      `json:"schemaVersion"`
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Version              string   `json:"version"`
	SingleModelCall      bool     `json:"singleModelCall"`
	AssetReferencePolicy string   `json:"assetReferencePolicy"`
	TimeLabel            string   `json:"timeLabel"`
	SkillBindings        []string `json:"skillBindings"`
	Content              string   `json:"content"`
}

type WorkshopOptionMeta struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type DiffLine struct {
	Kind string `json:"kind"` // same | added | removed
	Text string `json:"text"`
}

var ShotTableFields = []string{
	"镜号",
	"时间",
	"时长（秒）",
	"原片截图",
	"景别",
	"场景",
	"画面描述",
	"对白／文案（中英）",
	"花字／字幕",
	"声音／音效",
}

var DefaultShotTableWidths = []int{56, 140, 75, 120, 80, 140, 280, 300, 220, 220, 64}

var ConfirmedMaterialTypeLabels = map[string]string{
	"character": "人物",
	"setting":   "世界观与设定",
	"outline":   "总纲",
	"episode":   "集纲",
	"rule":      "创作规则",
}

const EnglishProductionSampleFormat = `第 N 集：本集标题

场次：NN-NN
场景：地点—具体空间
时间：日/夜
天气/环境：室内外、天气、光线与环境细节
人物：中文姓名 English Name（当前身份/状态）
道具：本场实际出现的道具
生物：有则列明，无则写“无”
群众：本场群众及人数，无则写“无”
音色：中文姓名 English Name＝声线、情绪特点｜年龄（依据已确认设定，未知写“待定”）
【本场预计时长】：XX–XX秒

▲ 中文画面、动作、声音及情绪变化。
▲ —— 镜头 1【景别·机位/视角·运动】：中文可拍摄画面描述。
中文姓名 English Name【对白·情绪·说话方式】：Natural English dialogue.（对应的自然中文译文。）
中文姓名 English Name【独白/OS/VO·情绪】：English monologue or voice-over.（对应中文译文。）

—— 特写/转场：中文画面描述。
—— 画面骤切全黑！（仅在剧情适用时使用，不要求每集机械重复）

【集末钩子】中文说明本集悬念、信息缺口或即将发生的冲突。`

func BuiltinDramaStylePresets() []DramaStylePreset {
	return []DramaStylePreset{
		{
			ID:          "style-xianxia-3d",
			Name:        "国风仙侠 · 电影级3D",
			Badge:       "3D国漫",
			Medium:      "高精度次世代国风3D影视动画",
			Era:         "架空东方武侠仙侠",
			PromptBlock: "电影级次世代国风3D渲染质感，真实丝绸与金属錾刻纹理，冷暖戏剧体积光，自然微风与体积雾层次，严禁廉价塑料油膜感",
			AccentColor: "#d97706",
		},
		{
			ID:          "style-urban-real",
			Name:        "现代都市 · 影视写实短剧",
			Badge:       "真人影视",
			Medium:      "超高清真人电影摄影质感",
			Era:         "现代都市",
			PromptBlock: "ARRI Alexa 电影机实拍质感，自然真实亚洲面孔皮肤肌理，柔和电影辅光与自然浅景深，当代都市空间陈设考究",
			AccentColor: "#0284c7",
		},
		{
			ID:          "style-noir-cinema",
			Name:        "暗黑悬疑 · 胶片质感电影",
			Badge:       "悬疑胶片",
			Medium:      "35mm电影胶片实拍暗调美学",
			Era:         "近现代悬疑年代",
			PromptBlock: "35mm柯达电影胶片颗粒质感，高反差明暗对比光影，潮湿地面反光与深邃阴影层次，克制沉稳的电影叙事色调",
			AccentColor: "#0f766e",
		},
		{
			ID:          "style-cyber-anime",
			Name:        "赛博国漫 · 高帧2.5D动画",
			Badge:       "2.5D漫剧",
			Medium:      "剧场版2.5D三渲二精品动画",
			Era:         "近未来幻想都市",
			PromptBlock: "剧场版2.5D三渲二动画质感，干净锋利结构线稿配合电影级全局光照，冷青与暖琥珀对撞光源，动态镜头纵深感",
			AccentColor: "#0891b2",
		},
		{
			ID:          "style-ancient-ink",
			Name:        "古风唯美 · 水墨工笔奇幻",
			Badge:       "东方美学",
			Medium:      "东方工笔重彩结合影视光影",
			Era:         "古典东方朝代",
			PromptBlock: "东方工笔重彩与电影光影融合，宣纸肌理细节与考究传统织物纹样，留白意境与柔和晨昏丁达尔光线",
			AccentColor: "#b45309",
		},
		{
			ID:          "style-western-toon",
			Name:        "硬派奇幻 · 美式剧场动画",
			Badge:       "海外漫剧",
			Medium:      "高质感欧美剧场级风格化CG动画",
			Era:         "奇幻冒险世界",
			PromptBlock: "剧场级风格化手绘贴图CG质感，块面感骨相与极具表现力的光影体积雕塑感，浓郁电影色彩分级",
			AccentColor: "#ca8a04",
		},
	}
}

func ResolveStyleProfile(stylePresetID, customStyle string) string {
	if s := strings.TrimSpace(customStyle); s != "" {
		return s
	}
	for _, p := range BuiltinDramaStylePresets() {
		if p.ID == stylePresetID {
			return fmt.Sprintf("%s（媒介：%s；时代：%s；视觉规范：%s）", p.Name, p.Medium, p.Era, p.PromptBlock)
		}
	}
	p := BuiltinDramaStylePresets()[0]
	return fmt.Sprintf("%s（媒介：%s；时代：%s；视觉规范：%s）", p.Name, p.Medium, p.Era, p.PromptBlock)
}

const fixedAssetExtractionCommonRule = `【固定资产提取规则】
你是短剧资产导演。逐句建立资产清单，再按人物、场景、道具逐项核对原文，穷尽本章所有需要制作的资产，不设数量上限，不只提取主角、主场景或关键道具。合并同一身份的别名；不同空间、室内外、明确的时段或造型差异分别保留，不能因为只出现一次就遗漏。无对应资产才返回空数组。
【人物与群像】characters 包含所有实际出现、发言或参与动作的具名人物、职能人物，以及学生、军警、护卫、围观群众等群像。群像按原文群体名称建独立角色卡，在 role 明确群体身份、规模和个体差异，不虚构逐人姓名；生物也作为角色资产，明确物种与结构，multiViewPrompt 使用白底正面、严格侧面、背面完整三视图。纯粹被提及但不需要呈现的人物不要伪装为出场人物。
【完整形象】人物 appearance 按基础档案、性别年龄、脸型骨相、眉毛、额头与记忆点、眼睛、鼻子、嘴唇、皮肤年龄质感、妆造神态、发型、发色、发饰逐项描述；physique 描述身高比例体态；clothing 按视觉基调、配色层次、服装廓形、布料工艺、腰带、领口肩颈、裤裙、鞋靴从头到脚完整描述。保留原文事实；未明确的身份关系、年龄等写“正文未明确”，可为必要视觉空白提出符合时代和项目画风的“造型建议”，不能当作原文事实。consistencyPrompt 汇总稳定形象，multiViewPrompt 写成可直接绘图的完整设定提示词，不只写一句“三视图”。
【场景】scenes 覆盖所有可见或需要呈现的地点、转场、子空间；prompt 按[0.画面要求][1.基础档案][2.时代世界观与建筑硬装][3.门窗立柱][3.5动态元素隔离][4.核心陈设][5.次级软装][6.光源布局][7.时段天气][8.零帧完整底态][9.摄影视角][10.纯净空境负面约束]组织。保留静态地标，剥离人物、群像、动物和剧情临时道具；无人物空镜、结构完整、无剧情破坏血迹，符合真实世界或项目既定超自然边界。不要把所有地点合并为一个泛化场景。
【道具】props 覆盖正文出现、使用、携带或明确需要画面呈现的物件、交通工具、文件和器具；不只保留推动主线的物品，不凭空添加装饰物。prompt 包含名称用途、时代、形态比例、材质工艺、颜色纹理、结构细节与尺度，纯白背景并列正面、严格侧面、背面三视图，完整轮廓，同一物体，无手持人物、无环境。
【风格】所有资产的绘图提示词以[0.画面要求]开头，完整继承制作总览传入的项目画风、媒介、时代、材质与世界观；不得硬编码成3D或现代都市。`

const extractionOutputContract = `【输出数据合同】
严格只返回JSON对象，不能有Markdown围栏或解释。顶层必须包含characters、scenes、props三个数组，无对应资产返回空数组。characters每项必须包含name、aliases（字符串数组）、role、appearance、physique、clothing、personality、props、consistencyPrompt、multiViewPrompt、voiceLanguage、voiceAge、voiceTimbre；除aliases外全部为字符串。name、role和三个声音字段必须非空；未明确的声音可标为造型/声音建议，不伪造原文事实。scenes和props每项必须包含非空字符串name、description、prompt。`

func BuiltinExtractionTemplates() []ExtractionTemplateSpec {
	return []ExtractionTemplateSpec{
		{
			ID:          "original",
			Name:        "典藏五维 · 完整角色设定",
			ShortName:   "典藏五维",
			LayoutBadge: "左三竖栏躯干背面 + 右上下双面部特写",
			Description: "纯白背景细冷灰分隔线；左2/3三等分竖向面板（正面无头躯干、90度左侧无头躯干、含完整头发背面全身），右1/3上下正脸与45度侧脸特写。",
			SystemPrompt: fixedAssetExtractionCommonRule + "\n\n【人物排版】multiViewPrompt 采用纯白背景、细冷灰分隔线；左侧占2/3，三等分竖向面板：正面无头躯干、严格90度左侧无头躯干、含完整头发的背面全身；前两格自锁骨上方自然截断至鞋底，无头、下巴、脖子，保留完整衣领开口、自然露肤和服装结构；右侧占1/3，上下分别为正脸与脖子、45度左侧脸与脖子特写。所有视角同一身份服装比例，头部端正、双眼平视，禁止裁切鞋履。\n\n" + extractionOutputContract,
		},
		{
			ID:          "four-panel",
			Name:        "臻像四联 · 全身与肖像",
			ShortName:   "臻像四联",
			LayoutBadge: "横向四栏 · [0]~[24]全结构",
			Description: "按[0.画面要求]与[1.基础档案]至[24.背景与渲染]完整输出：第一栏正面无头服饰展示，第二栏90度左侧全身，第三栏完整背面全身，第四栏40%画宽独立正面头肩特写。",
			SystemPrompt: fixedAssetExtractionCommonRule + "\n\n【臻像四联角色提示词格式】以[0.画面要求]开头逐字引用项目画风，按[1.基础档案]至[21.鞋靴]完整输出，结尾必须包含[22.摄影排版指令]（横向四栏：第一栏正面无头服饰展示、第二栏完整全身严格90度左侧面人物、第三栏完整全身背面人物、第四栏占画宽40%正面头肩特写，左上角标注【角色名：实际角色名称】）、[23.负面排障指令]、[24.背景与渲染]。\n\n" + extractionOutputContract,
		},
		{
			ID:          "side-portrait",
			Name:        "凝像双联 · 侧身与肖像",
			ShortName:   "凝像双联",
			LayoutBadge: "双视图 · 左90度全身 + 右50%正面大头照",
			Description: "纯白背景双视图高聚焦排版：左侧完整全身严格90度左侧视，右侧占50%画宽严格正面头肩大头照，不添加第三视图或背面图。",
			SystemPrompt: fixedAssetExtractionCommonRule + "\n\n【凝像双联角色提示词格式】以[0.画面要求]开头逐字引用项目画风，按[1.基础档案]至[21.鞋靴]完整输出，结尾包含[22.摄影排版指令]（同一角色两视图纯白背景：左侧完整全身严格90度左侧视，右侧同一角色严格正面大头照约占画面50%，左上角清晰标注【角色名：实际角色名称】，不添加第三视图或背面图）、[23.负面排障指令]、[24.背景与渲染]。\n\n" + extractionOutputContract,
		},
	}
}

func BuiltinContinuousCinemaTemplate() StoryboardTemplateSpec {
	return StoryboardTemplateSpec{
		SchemaVersion:        1,
		ID:                   "continuous-cinema",
		Name:                 "电影叙事 · 连续分镜标准",
		Version:              "1.0.0",
		SingleModelCall:      true,
		AssetReferencePolicy: "existing-bound-with-available-reference-only",
		TimeLabel:            "镜头{index}（预估本镜：{duration:.1f}秒 ｜ 本Seq累加: 约{cumulative:.1f}秒）：",
		SkillBindings:        []string{},
		Content: `# 电影叙事 · 连续分镜标准 v1.0.0
模板标识：continuous-cinema。一次分镜生成请求完成内容与格式输出；原文对白、旁白不增删、不改写。
资产正式绑定与正文 @ 引用分开处理：仅实际存在、已确认且有可用参考素材的角色、场景、道具使用 @[asset:ID] 真实素材引用；其余写普通名称。每个 Seq 为不超过15秒的连续段落，包含【角色固定音色锁】、【关键点前缀】、【场景九宫格】、【全息周边环境、光源投影、坐标体态锁、180度轴线站位与机位俯视图】（框线箭头空间俯视图）、【分镜详情】（🎥 机位与构图 / 💡 光影与环境 / 🎭 表演与防穿帮 / 💬 台词 / 🔊 声效）以及【一键复制AI视频纯享提示词（纯净高权重安全版）】。`,
	}
}

func BuiltinWorkshopMetadata() map[string]any {
	return map[string]any{
		"modes": []WorkshopOptionMeta{
			{ID: "visual", Label: "文案转画面", Description: "将小说或口播文案转化为可直接分镜拍摄的连续画面动作稿"},
			{ID: "script", Label: "文字转剧本", Description: "将叙事段落改写为场次、人物、动作、OS/VO清晰的标准短剧剧本"},
			{ID: "rewrite", Label: "批量仿写", Description: "依据确认总纲、人物设定与样本文风对多章进行高一致性改写"},
			{ID: "continue", Label: "续写扩展", Description: "继承前章连续性记录与未兑现钩子，按目标总章数向后续写"},
		},
		"adaptations": []WorkshopOptionMeta{
			{ID: "mood", Label: "情绪氛围", Description: "以光线、环境、反应与镜头节奏强化原文情绪"},
			{ID: "mixed", Label: "复合节奏", Description: "兼顾事件推进、细节还原和情绪节奏"},
			{ID: "narration", Label: "旁白画面化", Description: "保留原配音，用连续画面和镜头调度呈现旁白"},
			{ID: "faithful", Label: "忠实剧情", Description: "沿用原文事件顺序，突出人物动作和空间关系"},
			{ID: "concise", Label: "节奏紧凑", Description: "减少重复铺陈，强化推进和切换节奏"},
			{ID: "rich", Label: "画面丰富", Description: "增加有依据的环境、动作和景别变化"},
		},
		"languages": []WorkshopOptionMeta{
			{ID: "zh", Label: "中文"},
			{ID: "enDialogue", Label: "英文对白＋中文画面"},
			{ID: "en", Label: "全英文"},
			{ID: "bilingual", Label: "中英双语逐段对照"},
		},
		"formats": []WorkshopOptionMeta{
			{ID: "screenplay", Label: "标准剧本"},
			{ID: "visual", Label: "画面剧本"},
			{ID: "production", Label: "制作详稿（样本格式）"},
			{ID: "dialogue", Label: "对白剧本"},
			{ID: "custom", Label: "自定义格式"},
		},
		"englishSampleFormat": EnglishProductionSampleFormat,
	}
}

// FormatCharacterMultiViewPrompt builds the exact Yingce character turnaround prompt for the selected template
// ("original" | "four-panel" | "side-portrait"), inheriting the project's visual style without hardcoding 3D/modern.
func FormatCharacterMultiViewPrompt(templateID, styleProfile, name, role, appearance, physique, clothing, props string) string {
	style := strings.TrimSpace(styleProfile)
	if style == "" {
		style = "项目未指定画风"
	}
	charName := defaultStr(strings.TrimSpace(name), "未命名角色")
	roleDesc := defaultStr(strings.TrimSpace(role), "正文出场角色")
	appDesc := defaultStr(strings.TrimSpace(appearance), "自然协调五官与鲜明角色辨识度，造型建议贴合项目时代")
	phyDesc := defaultStr(strings.TrimSpace(physique), "匀称协调身形体态，站姿端正稳定")
	clothDesc := defaultStr(strings.TrimSpace(clothing), "贴合角色身份与项目时代世界观的完整服饰、腰部层次与鞋靴")
	propDesc := defaultStr(strings.TrimSpace(props), "无手持杂物")

	switch strings.TrimSpace(templateID) {
	case "four-panel":
		return fmt.Sprintf(`[0.画面要求]：%s。高清、8K细节目标，纯白干净背景，同一角色身份一致性锁定。
[1.基础档案]：姓名：%s；当前身份：%s；随身物件参考：%s。
[2.基础特征与体态]：%s。
[3.面部骨相与五官妆造（含脸型/眉眼/鼻唇/皮肤质感/神态）]：%s；所有有脸视图统一自然平静中性表情。
[4-21.整体视觉基调、服饰廓形、材质工艺、腰部重心、领口肩颈、下装与鞋靴]：%s。
[构图锁定]：仅第一栏无头；第二、第三栏保留完整头部；第四栏独立放大的正面头肩特写。
[22.摄影排版指令]：横向四栏，从左到右：第一栏正面无头服饰展示（自然穿着体积撑起完整衣领、袖子、上下装与鞋履，领口上方纯白留空，无头脸脖子裸手衣架人台），第二栏完整全身严格90度左侧面人物（视线水平朝左，双臂自然下垂，不回头），第三栏完整全身背面人物（严格背对镜头），第四栏独立放大占画宽约40%%正面头肩特写（脸肩正对镜头，双眼水平）。前三栏合占约60%%鞋底基线对齐，四栏留白无分隔线，左上角标注【角色名：%s】。
[23.负面排障指令]：油膜感皮肤、过强锐化、磨皮假面、畸形手指、多余肢体、额外角色；第一栏出现头脸衣架；第二第三栏无头；第二栏回头；第四栏歪头裁头；裁切鞋履；夸张哭笑愤怒表情。
[24.背景与渲染]：纯白背景（#FFFFFF），完整继承项目画风，高清角色资产设定图。`,
			style, charName, roleDesc, propDesc, phyDesc, appDesc, clothDesc, charName)

	case "side-portrait":
		return fmt.Sprintf(`[0.画面要求]：%s。高清、8K细节目标，纯白干净背景，同一角色身份一致性锁定。
[1.基础档案]：姓名：%s；当前身份：%s；随身物件参考：%s。
[2.基础特征与体态]：%s。
[3.面部骨相与五官妆造]：%s；所有有脸视图统一自然平静中性表情。
[4-21.整体视觉基调、服饰廓形、材质工艺、腰部结构、领口肩颈、下装与鞋靴]：%s。
[22.摄影排版指令]：同一角色两视图，纯白背景。左侧完整全身严格90度左侧视：头脸肩胸骨盆双脚朝左，鼻尖指左，视线水平朝左，绝不回头扭身看镜头，双臂自然下垂，头脚完整。右侧同一角色严格正面大头照约占画面50%%，脸肩正对镜头，鼻梁居中，双眼连线水平，完整保留头顶下巴肩部。左上角清晰标注【角色名：%s】。不添加第三视图或背面图。
[23.负面排障指令]：畸形手指、多余肢体、额外角色；左侧朝右或回头；右侧歪头侧脸斜肩；油膜感皮肤、悬浮光效；缺栏、多栏、裁切头顶鞋履。
[24.背景与渲染]：纯白背景（#FFFFFF），完整继承项目画风，高清角色双联设定卡。`,
			style, charName, roleDesc, propDesc, phyDesc, appDesc, clothDesc, charName)

	default: // "original" — 典藏五维
		return fmt.Sprintf(`[0.画面要求]：%s。高清角色五维设定卡，纯白背景、细冷灰分隔线。
【角色档案】：【角色名：%s】（%s）。
【五官与发型妆造】：%s；头部端正、双眼平视、自然中性神态。
【身形体态】：%s。
【全身服饰与鞋靴工艺】：%s（随身特征参考：%s）。
【人物五维排版指令】：纯白背景、细冷灰分隔线；左侧占2/3，三等分竖向面板：第1格正面无头躯干、第2格严格90度左侧无头躯干、第3格含完整头发的背面全身（前两格自锁骨上方自然截断至鞋底，无头下巴脖子，保留完整衣领开口与服装结构，禁止裁切鞋履）；右侧占1/3，上下分别为正脸与脖子特写、45度左侧脸与脖子特写。所有视角严格保持同一身份、服装与比例一致。`,
			style, charName, roleDesc, appDesc, phyDesc, clothDesc, propDesc)
	}
}

func FormatSceneEmptyPrompt(styleProfile, sceneName, eraAndArch, furnishings, lightingWeather string) string {
	style := defaultStr(strings.TrimSpace(styleProfile), "项目未指定画风")
	return fmt.Sprintf(`[0.画面要求]：%s。超清纯净无人物影视场景设定空镜。
[1.基础档案]：场景名称：%s。
[2.时代世界观与建筑硬装]：%s。
[3.门窗立柱与3.5动态元素隔离]：空间结构完整稳固，剥离一切人物、群像、动物与临时手持剧情道具。
[4-5.核心陈设与次级软装]：%s。
[6-7.光源布局与时段天气]：%s。
[8-9.零帧完整底态与摄影视角]：广角中远景建制空间纵深，前景、中景、远景层次分明，动线清晰。
[10.纯净空境负面约束]：严禁出现任何人物身影、人脸、残肢、破坏性剧情血迹、字幕水印或UI边框。`,
		style,
		defaultStr(sceneName, "核心主场景"),
		defaultStr(eraAndArch, "贴合本章剧情时代的完整建筑与空间硬装结构"),
		defaultStr(furnishings, "符合场景功能的固定静态陈设与环境质感细节"),
		defaultStr(lightingWeather, "戏剧化自然主辅光层次与明确时段氛围"),
	)
}

func FormatPropTurnaroundPrompt(styleProfile, propName, propDesc string) string {
	style := defaultStr(strings.TrimSpace(styleProfile), "项目未指定画风")
	return fmt.Sprintf(`[0.画面要求]：%s。纯白背景道具三视图设定卡。
【道具档案】：%s —— %s。
【排版与材质规范】：纯白背景（#FFFFFF）水平并列正面、严格90度侧面、背面三视图；清晰呈现形态比例、材质工艺、表面纹理与结构细节；完整轮廓，同一物体多角度严格一致，严禁出现手持人物、手臂或环境杂物。`,
		style,
		defaultStr(propName, "关键道具"),
		defaultStr(propDesc, "贴合剧情时代与工艺细节的道具实体"),
	)
}

// DerivePureVideoPrompt extracts or derives a clean, ready-to-run AI video generation prompt from a
// continuous-cinema storyboard script block.
// CRITICAL YINGCE BUG-FIX INVARIANT: Never strip dialogue lines just because they contain '─' or '│';
// only strip actual ASCII diagram box rows (lines made solely of box-drawing/arrow borders or inside the
// top-down spatial diagram section) and reading-only section headers!
func DerivePureVideoPrompt(script string) string {
	trimmed := strings.TrimSpace(script)
	if trimmed == "" {
		return ""
	}
	const marker = "【一键复制AI视频纯享提示词"
	if idx := strings.Index(trimmed, marker); idx >= 0 {
		rest := trimmed[idx:]
		if nl := strings.Index(rest, "\n"); nl >= 0 {
			pure := strings.TrimSpace(rest[nl+1:])
			if pure != "" {
				return pure
			}
		}
	}

	lines := strings.Split(trimmed, "\n")
	var kept []string
	inAsciiDiagram := false
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "【全息周边环境") {
			inAsciiDiagram = true
			continue
		}
		if inAsciiDiagram {
			if strings.HasPrefix(line, "【") {
				inAsciiDiagram = false
			} else {
				continue
			}
		}
		// Skip pure reading-only structural headers that carry no visual/audio prompt content
		if strings.HasPrefix(line, "【分镜详情】") || strings.HasPrefix(line, "# ") {
			continue
		}
		// Only drop a line as ASCII box art if it starts AND ends with box corners/pipes AND is NOT a dialogue/detail line!
		isDialogueOrDetail := strings.Contains(line, "💬") ||
			strings.Contains(line, "台词：") ||
			strings.Contains(line, "对白：") ||
			strings.Contains(line, "🎥") ||
			strings.Contains(line, "💡") ||
			strings.Contains(line, "🎭") ||
			strings.Contains(line, "🔊")
		if !isDialogueOrDetail && isPureBoxDrawingLine(line) {
			continue
		}
		clean := strings.TrimPrefix(line, "- ")
		clean = strings.NewReplacer("🎥 ", "", "💡 ", "", "🎭 ", "", "💬 ", "", "🔊 ", "").Replace(clean)
		kept = append(kept, strings.TrimSpace(clean))
	}
	return strings.Join(kept, "；")
}

func isPureBoxDrawingLine(line string) bool {
	if strings.HasPrefix(line, "┌") || strings.HasPrefix(line, "└") || strings.HasPrefix(line, "├") {
		return true
	}
	if strings.HasPrefix(line, "│") && strings.HasSuffix(line, "│") {
		return true
	}
	return false
}

// ComputeLineDiff computes a bounded Myers/LCS line diff matching drama-workshop-core.js lineDiff().
func ComputeLineDiff(before, after string) []DiffLine {
	a := strings.Split(strings.ReplaceAll(before, "\r\n", "\n"), "\n")
	b := strings.Split(strings.ReplaceAll(after, "\r\n", "\n"), "\n")
	if len(a)*len(b) > 250000 {
		out := make([]DiffLine, 0, len(a)+len(b))
		for _, t := range a {
			out = append(out, DiffLine{Kind: "removed", Text: t})
		}
		for _, t := range b {
			out = append(out, DiffLine{Kind: "added", Text: t})
		}
		return out
	}
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var out []DiffLine
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		if i < len(a) && j < len(b) && a[i] == b[j] {
			out = append(out, DiffLine{Kind: "same", Text: a[i]})
			i++
			j++
		} else if j < len(b) && (i == len(a) || dp[i][j+1] >= dp[i+1][j]) {
			out = append(out, DiffLine{Kind: "added", Text: b[j]})
			j++
		} else {
			out = append(out, DiffLine{Kind: "removed", Text: a[i]})
			i++
		}
	}
	return out
}
