package skillhub

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

type curatedSkillSpec struct {
	ID             string
	Slug           string
	Name           string
	Category       string
	Purpose        string
	UsageGuide     string
	PromptTemplate string
	Tags           []string
	SOPSteps       []SOPStep
}

func resolveRawCuratedSkillFile(slug string) string {
	var candidates []string
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "tools", "curated-skills", slug, "SKILL.md"),
			filepath.Join(exeDir, "..", "tools", "curated-skills", slug, "SKILL.md"),
		)
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		candidates = append(candidates,
			filepath.Join(wd, "tools", "curated-skills", slug, "SKILL.md"),
			filepath.Join(wd, "..", "..", "tools", "curated-skills", slug, "SKILL.md"),
		)
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err == nil && len(raw) > 64 {
			return strings.TrimSpace(string(raw)) + "\n"
		}
	}
	return ""
}

func resolveCuratedSkillMarkdown(slug string) string {
	text := strings.TrimSpace(resolveRawCuratedSkillFile(slug))
	if text == "" {
		return ""
	}
	if len([]rune(text)) > 16000 {
		text = string([]rune(text)[:16000]) + "\n\n> 完整扩展参考已随本地 `tools/curated-skills/" + slug + "/SKILL.md` 一并打包，点击「一键导入 AI 工具」即可部署完整文件。"
	}
	return text
}

func defaultCuratedCanvasGraph(prefix, titleA, promptA, modelA, kindB, titleB, promptB, modelB string) ([]CanvasTemplateNode, []CanvasTemplateEdge) {
	n1 := prefix + "_in"
	n2 := prefix + "_out"
	nodes := []CanvasTemplateNode{
		{
			ID:            n1,
			Kind:          "script",
			Title:         titleA,
			Prompt:        promptA,
			SelectedModel: modelA,
			X:             100,
			Y:             140,
			Status:        "idle",
		},
		{
			ID:            n2,
			Kind:          kindB,
			Title:         titleB,
			Prompt:        promptB,
			SelectedModel: modelB,
			X:             480,
			Y:             140,
			Status:        "idle",
		},
	}
	edges := []CanvasTemplateEdge{
		{
			ID:     prefix + "_e1",
			FromID: n1,
			ToID:   n2,
			Label:  "阶段交付流转",
		},
	}
	return nodes, edges
}

// ensureCuratedSkillsSeeded guarantees all 16 extracted industry creation & production Skills
// are automatically present in SkillHub (both fresh installations and upgraded databases).
func (s *Service) ensureCuratedSkillsSeeded() {
	specs := []curatedSkillSpec{
		{
			ID:       "builtin_skill_short_drama_master",
			Slug:     "short-drama-master",
			Name:     "短剧与动态漫全流程制片总控 · Agent Skill",
			Category: "剧本拆解",
			Purpose:  "统筹 AI 短剧与漫剧全生命周期（覆盖实拍仿真人、二维动态漫、国漫二次元、风格化三维、水墨笔触、Q版 6 大制作形态），按阶段契约调度拆书、立项、编剧、资产锁定、分镜与多模型出片。",
			UsageGuide: "### 核心用途\n- 新开一部短剧或 AI 漫剧时，作为总控导演 Skill 选定视觉形态、单集时长与受众信息释放节奏。\n- 一键导入 Codex / Claude / DeepSeek / Cursor 后，输入题材或原著大纲即可按阶段推进制片文档。",
			PromptTemplate: "你是短剧与 AI 漫剧全流程总制片导演。请根据以下项目方向，先确定制作形态（仿真人实拍 / 二维动态漫 / 国漫二次元 / 风格化三维 / 水墨国风）、目标受众、核心情绪爽点与前 3 集钩子架构，并输出分阶段执行清单：\n\n项目方向：{{topic}}",
			Tags: []string{"短剧总控", "动态漫", "制片流程", "AgentSkill", "6大画风形态"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "选定制作形态与受众锚点", Role: "总制片 Agent", InputSpec: "题材创意或原著文本", ActionDetail: "从 6 大形态卡中锁定画风、画幅比例与成本档位", OutputSpec: "项目形态契约卡", QualityGate: "画风与题材受众高度匹配", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "规划前 3 集留存钩子与信息差", Role: "总导演 Agent", InputSpec: "项目形态契约卡", ActionDetail: "拆解认知差、身份差与集末悬念断章节点", OutputSpec: "分集叙事推进表", QualityGate: "每集结尾具备强追更驱动力", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_novel_analyze",
			Slug:     "short-drama-novel-analyze",
			Name:     "网文小说改编短剧拆书评估 · Agent Skill",
			Category: "剧本拆解",
			Purpose:  "针对长篇网文/小说 IP 进行短剧化改编可行性筛查：精准提炼高冲突名场面、人物情绪账本、删减冗余支线并映射为 60~100 集高留存短剧分集结构。",
			UsageGuide: "### 适用场景\n- 拿到数万字至百万字小说原著，需快速评估是否适合改编真人短剧或 AI 漫剧。\n- 自动输出改编价值评级、核心爽点密度表与前 10 集章节合并拆解方案。",
			PromptTemplate: "请按《网文改编短剧拆书评估规范》拆解以下小说章节：\n1) 核心人设反差与主线情绪引擎；\n2) 可直接视觉化的名场面与打脸/反转节点提取；\n3) 必须砍掉的慢热铺垫与支线；\n4) 映射为前 5 集竖屏短剧（每集 75~90 秒）的分集卡点大纲。\n\n原著内容：\n{{novel_text}}",
			Tags: []string{"小说拆书", "IP改编", "短剧评估", "爽点提炼", "AgentSkill"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "改编可行性与爽点密度诊断", Role: "文学策划", InputSpec: "小说前 20~50 章文本", ActionDetail: "评估冲突爆发速度、视觉奇观度与人物动机清晰度", OutputSpec: "改编分级评估报告", QualityGate: "前 3 集具备明确身份/认知落差", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "章节压缩与分集钩子映射", Role: "剧本统筹", InputSpec: "原著章节事件表", ActionDetail: "合并慢热章节，按每集 1 小钩 + 3 集 1 大反转重排事件", OutputSpec: "分集改编映射表", QualityGate: "零无效过场戏", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_develop",
			Slug:     "short-drama-develop",
			Name:     "短剧立项与 15 大爆款题材钩子引擎 · Agent Skill",
			Category: "剧本拆解",
			Purpose:  "内置逆袭、复仇打脸、豪门婚恋、重生穿越、系统流、仙侠修真、古装权谋、悬疑规则、身份错位、破镜重圆等 15 类爆款题材钩子卡，一键构建故事引擎与导演阐述。",
			UsageGuide: "### 核心亮点\n- 覆盖国内红果/抖音与出海主流 15 大验证爆款题材模型。\n- 自动检查「主角受压迫机制 → 隐藏底牌/金手指 → 公开兑现反转」三段闭环，杜绝自嗨设定。",
			PromptTemplate: "请调用 15 大爆款短剧题材钩子手册，围绕以下设定完成立项开发：\n1) 归属主/副题材卡与核心受众爽点承诺；\n2) 主角初始困境、核心底牌与对手压迫链条；\n3) 第 1 集前 3 秒开场暴击画面与第 1~10 集逐集留存钩子。\n\n初始设定：{{premise}}",
			Tags: []string{"15大题材卡", "爆款钩子", "短剧立项", "故事引擎", "系统流逆袭"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "匹配 15 大题材钩子模板", Role: "主笔编剧", InputSpec: "一句话创意", ActionDetail: "锁定核心情绪账本（憋屈度 vs 兑现烈度）与人物关系三角", OutputSpec: "故事引擎设定书", QualityGate: "人物动机立得住、冲突不悬浮", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "搭建前 10 集付费/追更架构", Role: "内容主编", InputSpec: "故事引擎设定书", ActionDetail: "编排逐集悬念断章与阶段性大高潮兑现点", OutputSpec: "分集钩子架构表", QualityGate: "每集末尾留白悬念明确", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_write",
			Slug:     "short-drama-write",
			Name:     "短剧高张力分集剧本与去 AI 腔对白 · Agent Skill",
			Category: "剧本拆解",
			Purpose:  "专治通用大模型「书面语说教、台词冗长、缺乏潜台词动作」顽疾，按工业可拍剧本标准输出带动作反应、视线博弈与短句暴击的分集正文剧本。",
			UsageGuide: "### 核心能力\n- 强制单句台词口语化、短句化，每段对白绑定人物微动作与道具交互。\n- 严格遵循竖屏短剧场次头、△动作提示、内心 OS 与集末定格钩子格式。",
			PromptTemplate: "请按工业级竖屏短剧拍摄剧本格式撰写本集正文（时长 75~90 秒）：\n- 严禁出现书面化总结陈词与空洞形容词，所有情绪必须通过具体动作（△）与短促交锋台词体现；\n- 前 3 秒直接切入冲突现场，集末最后一行必须停在悬念反转动作或台词上。\n\n本集大纲：{{episode_outline}}",
			Tags: []string{"分集剧本", "去AI腔台词", "高张力对白", "黄金前3秒", "编剧实战"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "场次节拍与前 3 秒钩子落笔", Role: "执行编剧", InputSpec: "单集分场大纲", ActionDetail: "砍掉寒暄入场，第一镜直接呈现利益冲突或视觉奇观", OutputSpec: "分场节拍草稿", QualityGate: "前 3 秒信息抓人且无废话", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "对白去 AI 腔与动作绑定精修", Role: "台词指导", InputSpec: "分场节拍草稿", ActionDetail: "将长句拆为 12 字以内口语交锋，补齐停顿、眼神与道具动作", OutputSpec: "可拍定稿剧本", QualityGate: "朗读顺口、可直接进分镜", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_assets",
			Slug:     "short-drama-assets",
			Name:     "短剧角色/场景/声音资产连续性圣经 · Agent Skill",
			Category: "角色一致性",
			Purpose:  "在多集生成前建立统一的角色外观锚点、服装状态变迁表、主场景空间方位图与角色声线情绪档案，从源头杜绝跨镜头换脸、换衣与左右跳轴。",
			UsageGuide: "### 适用阶段\n- 剧本定稿后、进入出图与生视频前必跑步骤。\n- 输出标准化角色四格设定描述、场景主光源与陈设锚点、以及 TTS 配音情绪参考。",
			PromptTemplate: "请从以下剧本中提取全部出场角色、核心场景与关键道具，生成《资产连续性锁定圣经》：\n1) 每位角色的固定骨相/发型/标志配饰与不同场次服装编号；\n2) 主场景的空间布局（门窗/主桌/光源方向）以锁定后续机位轴线；\n3) 角色音色年龄感、语速基调与情绪爆发特征。\n\n剧本文本：{{script}}",
			Tags: []string{"角色连续性", "场景空间锁锚", "道具台账", "配音设定", "防穿帮"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "提取角色与服装状态矩阵", Role: "美术统筹", InputSpec: "定稿剧本", ActionDetail: "固化不可变面部特征词与按场次切换的服装造型编号", OutputSpec: "角色造型锁定表", QualityGate: "同一场戏服饰道具零矛盾", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "建立场景平面轴线与声线卡", Role: "美术/配音导演", InputSpec: "定稿剧本", ActionDetail: "明确场景东西南北陈设关系与角色 TTS 配音参数建议", OutputSpec: "场景与声音圣经", QualityGate: "空间方位可支撑正反打不跳轴", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_storyboard",
			Slug:     "short-drama-storyboard",
			Name:     "短剧专业分镜导演、走位调度与打戏拆镜 · Agent Skill",
			Category: "打戏提示词",
			Purpose:  "将文字剧本拆解为包含景别、机位角度、轴线关系、人物站位移动、运镜轨迹与武打招式衔接的导演级逐镜分镜表。",
			UsageGuide: "### 实战经验内置\n- 融合四路 Skills 成片实测教训：多人对白戏显式锁死左右站位与坐站姿态过渡，精细手部道具动作（如盖章、拔剑、递物）自动拆为独立特写镜。",
			PromptTemplate: "请担任专业短剧分镜导演，将以下场次剧本拆解为逐镜拍摄分镜表（含镜号、时长、景别、机位角度、运镜方式、画面主体与左右站位、动作起止状态、台词/音效）：\n- 注意保持 180 度轴线连贯，人物坐/站切换必须给出过渡镜头，关键道具交互单独给近景特写。\n\n场次剧本：{{scene_script}}",
			Tags: []string{"导演分镜表", "轴线调度", "打戏拆镜", "首尾帧规划", "防坐站回退"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "场次空间定轴与走位规划", Role: "分镜导演", InputSpec: "剧本+场景资产卡", ActionDetail: "划定本场对话主轴线与各角色初始/结束位置状态", OutputSpec: "场面调度草图说明", QualityGate: "相邻镜头视线方向严格咬合", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "逐镜景别运镜与特写拆分", Role: "分镜画师", InputSpec: "场面调度说明", ActionDetail: "输出逐镜时长、景别、运镜及首尾帧画面描述", OutputSpec: "标准执行分镜表", QualityGate: "精细手部动作已独立成特写镜", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_image_prompts",
			Slug:     "short-drama-image-prompts",
			Name:     "短剧角色四格板与关键帧图片提示词 · Agent Skill",
			Category: "视频生图工作流",
			Purpose:  "把资产设定与分镜表转化为高一致性的角色四格设定图、场景空镜基准图及逐镜首尾关键帧提示词（支持 Flux / GPT Image 2 / Midjourney / 即梦）。",
			UsageGuide: "### 核心技巧\n- 先出无人物干扰的「主场景空镜基准图」与「角色多角度设定板」，再组合参考图生成每镜首帧，显著降低多人同框崩坏率。",
			PromptTemplate: "请根据角色/场景资产圣经与以下分镜列表，分别输出：\n1) 角色标准设定板提示词（含正侧全身与特写同板排版）；\n2) 主场景纯净空镜提示词（锁定主光源色温与空间透视）；\n3) 每一镜的首帧关键帧生图提示词（明确引用参考资产编号、景别构图与人物姿态）。\n\n输入分镜：\n{{storyboard}}",
			Tags: []string{"关键帧生图", "角色四格板", "场景空镜", "Flux", "GPT-Image-2"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "生成角色设定板与场景空镜词", Role: "AI 美术师", InputSpec: "资产连续性圣经", ActionDetail: "编写统一画风前缀、光影质感与多视角排版提示词", OutputSpec: "基准资产出图提示词包", QualityGate: "光影色温与时代质感统一", RecommendedModel: "flux-pro-1.1"},
				{StepNo: 2, Title: "逐镜首尾帧构图提示词生成", Role: "关键帧画师", InputSpec: "分镜表+基准资产", ActionDetail: "按镜头景别输出人物站位、表情张力与前景遮挡构图词", OutputSpec: "逐镜关键帧提示词表", QualityGate: "竖屏/横屏安全区构图合规", RecommendedModel: "flux-pro-1.1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_video_prompts",
			Slug:     "short-drama-video-prompts",
			Name:     "多模型短剧生视频提示词适配 (Seedance/Kling/Wan) · Skill",
			Category: "视频生图工作流",
			Purpose:  "深度适配 Seedance 2.0 / 2.5、可灵 Kling 4.0、万相 Wan 3.0、MiniMax H3 等主流视频模型的运镜语法、参考图职责绑定与表演时序控制。",
			UsageGuide: "### 内置多模型适配铁律\n- 明确标注每张参考图职责（图1锁定空间环境/前片尾帧，图2锁定主角外观）；\n- 按时间切片写出动作起止与摄影机运动，避免长提示词后半段失效。",
			PromptTemplate: "请针对目标视频模型【{{target_model|Seedance 2.0 / Kling 4.0 / Wan 3.0}}】，将以下分镜与参考图清单转化为可直接提交的生视频提示词：\n- 逐一声明各参考图绑定职责（优先建议绑定上一镜实取尾帧锁空间）；\n- 按 [0-3s] / [3-6s] 拆解人物动作幅度、微表情变化、摄影机推拉摇移与环境物理反馈；\n- 附上防崩坏负面约束。\n\n分镜信息：\n{{shot_detail}}",
			Tags: []string{"Seedance 2.0", "Kling 4.0", "Wan 3.0", "多模型视频词", "实取尾帧接续"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "绑定参考图职责与前片尾帧", Role: "视频提示词工程师", InputSpec: "分镜表+关键帧/前片截图", ActionDetail: "明确声明空间基准图、角色参考图与道具参考图职责", OutputSpec: "多参考图绑定清单", QualityGate: "不超目标模型参考图上限且职责无冲突", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "生成模型专属时序运镜提示词", Role: "AI 视频导演", InputSpec: "绑定清单+目标模型型号", ActionDetail: "按模型专属语法编写分段动作、运镜路径与原声对白/音效词", OutputSpec: "可直投视频生成提示词", QualityGate: "动作幅度在单镜时长内物理自然可完成", RecommendedModel: "seedance-2.0"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_review",
			Slug:     "short-drama-review",
			Name:     "短剧反模板化终审与成片穿帮质检修复 · Agent Skill",
			Category: "批量校验质检",
			Purpose:  "对照四路短剧成片实测高频翻车项（错人入画、动作重置、坐站无过渡回退、手部道具失真、屏幕文字乱码、AI 腔台词），在出片前后执行严格质检并给出最小返修方案。",
			UsageGuide: "### 核心价值\n- 既能审剧本/提示词中的 AI 套路化毛病，也能对已生成的视频片段逐镜排查连续性硬伤并给出补拍/切特写救场方案。",
			PromptTemplate: "请按《短剧成片交付质检量表》审查以下剧本/提示词或分镜序列：\n1) 排查是否存在错人入画隐患、相邻镜头坐/站姿态断裂、左右轴线翻转、精细道具全身镜失控；\n2) 排查台词是否存在 AI 模板化说教与情绪悬浮；\n3) 针对每处风险给出最低成本的改词、拆特写或首尾帧补救方案。\n\n待审内容：\n{{content}}",
			Tags: []string{"成片质检", "防穿帮审查", "反AI模板化", "返修救场", "交付验收"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "连续性与视觉穿帮风险扫描", Role: "成片质检总监", InputSpec: "分镜提示词或样片记录", ActionDetail: "逐镜核对人数、站位左右、坐站状态、服饰道具与文字标识", OutputSpec: "严重问题定位清单", QualityGate: "100% 拦截影响剧情理解的穿帮", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "输出最小代价补拍与剪辑救场单", Role: "执行导演", InputSpec: "严重问题定位清单", ActionDetail: "通过局部特写替换、首尾帧重锁或台词改写修复瑕疵", OutputSpec: "可执行返修指令单", QualityGate: "无需推翻整场戏即可闭环修复", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_breakdown",
			Slug:     "short-drama-breakdown",
			Name:     "爆款短剧/漫剧深度拉片拆解与反推复刻 · Agent Skill",
			Category: "剧本拆解",
			Purpose:  "沉淀自 1,019 部抖音超创与红果爆款短剧/AI 漫剧拆解方法论：按「一页结论 → 角色/场景图鉴 → 逐集钩子与认知差 → 情绪曲线 → 可借鉴方法」五维结构深度拆解任意参考片。",
			UsageGuide: "### 适用场景\n- 看到同行爆款短剧或 AI 漫剧，把字幕稿、录屏摘要或剧情梗概喂给本 Skill，自动生成可指导团队立项仿写的万字级拉片报告。",
			PromptTemplate: "请采用「五维爆款拉片拆解法」深度解析以下参考作品素材：\n1) 【一页结论】核心戏核、目标受众与爆款传播机制；\n2) 【角色与场景图鉴】主角互补/对立关系与核心奇观场景；\n3) 【逐集钩子拆解】前 3 秒抓手、认知差铺设与集末断章设计；\n4) 【情绪曲线】压抑-蓄力-爆发兑现的时间点分布；\n5) 【可迁移借鉴方法】可直接复用到新项目的 3~5 条结构技巧。\n\n参考作品素材：\n{{reference_drama}}",
			Tags: []string{"爆款拉片", "1019作品方法论", "钩子反推", "情绪曲线", "同行拆解"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "量化拆解镜头节拍与钩子结构", Role: "拉片分析师", InputSpec: "参考剧字幕/剧情记录", ActionDetail: "标注每集开场冲突秒数、反转频次与知情差结构", OutputSpec: "逐集拉片结构表", QualityGate: "区分客观镜头事实与传播机制推论", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "提炼可迁移创作母题与打法", Role: "内容研发主管", InputSpec: "逐集拉片结构表", ActionDetail: "抽离具体人名地名，提炼可跨题材复用的叙事模具", OutputSpec: "可复用创作方法卡", QualityGate: "方法具体可执行、不抄袭原台词", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_short_drama_edit",
			Slug:     "short-drama-edit",
			Name:     "短剧成片剪辑单与竖屏卡点交付规约 · Agent Skill",
			Category: "剪辑成片SOP",
			Purpose:  "将生成好的多段视频素材、TTS 配音与 BGM 编排为精确到秒的竖屏短剧剪辑执行单（含气口修剪、J-Cut/L-Cut 声音先行、双行字幕安全区与转场重音标定）。",
			UsageGuide: "### 联动花花工具箱\n- 生成剪辑单后，可直接配合花花工具箱内置「剧集粗剪（FFmpeg+离线语音）」「双行字幕样式」与「智能分集」高速出片。",
			PromptTemplate: "请根据以下本集分镜素材列表与配音台词，输出《竖屏短剧精剪执行单》：\n1) 每段素材的入出点修剪建议（剔除首尾静止帧与动作崩坏帧）；\n2) 对白气口压缩与 J-Cut/L-Cut 声音抢入点；\n3) BGM 情绪起落点、卡点音效（Boom/Whoosh/心跳）位置及混音电平；\n4) 9:16 竖屏双行字幕断句与重点花字提示。\n\n素材与台词：\n{{clips_and_lines}}",
			Tags: []string{"短剧剪辑单", "竖屏卡点", "气口修剪", "字幕安全区", "成片交付"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "废帧剔除与对白节奏收紧", Role: "粗剪师", InputSpec: "原始生成视频片段+配音轨", ActionDetail: "裁掉 AI 视频首尾停顿帧，收紧对白间隔至 0.15~0.3s", OutputSpec: "紧凑画面主轨顺片单", QualityGate: "全片无拖沓冷场与崩坏尾帧", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "音画卡点与字幕花字封装", Role: "精剪包装师", InputSpec: "主轨顺片单", ActionDetail: "对齐反转重音、BGM 闪避人声与 9:16 底部安全区字幕", OutputSpec: "终混成片交付核对单", QualityGate: "人声清晰响度达标、字幕无遮挡", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_weapon_visual_director",
			Slug:     "weapon-visual-director",
			Name:     "冷热兵器视觉导演与三模型提示词适配 · Agent Skill",
			Category: "角色一致性",
			Purpose:  "专为古风武侠、仙侠玄幻、赛博科幻漫剧与短剧打造：将刀、剑、枪、弓、盾、法器或科幻武器结合角色身世与时代背景进行可信衍生设计，一键输出 Midjourney、Nano Banana Pro、GPT Image 2 三平台专属提示词与设定介绍卡。",
			UsageGuide: "### 工作流步骤\n1. 收敛兵器形制标签（时代、刃型、护手结构、材质锻纹、战斗痕迹）；\n2. 结合剧情宿命与角色身份做合理视觉衍生（拒绝堆砌廉价发光特效）；\n3. 同时输出 Midjourney、Nano Banana Pro 与 GPT Image 2（含主视觉+局部特写+设定标签卡排版）三套高精度提示词。",
			PromptTemplate: "请担任《武器视觉导演》，为以下角色与剧情设计专属核心兵器：\n1) 先收敛历史/世界观形制基准、材质工艺、尺寸比例与使用痕迹（战损/包浆/铭文）；\n2) 说明该武器细节如何呼应角色身份与关键剧情伏笔；\n3) 分别输出适配【Midjourney】、【Nano Banana Pro】与【GPT Image 2 设定介绍卡（主视觉+护手/刃纹局部放大+简短设定标签）】的三套完整生图提示词。\n\n角色与兵器需求：{{weapon_brief}}",
			Tags: []string{"兵器设计", "道具设定卡", "Midjourney", "GPT-Image-2", "武侠仙侠漫剧"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "兵器形制考据与剧情化衍生", Role: "概念美术导演", InputSpec: "角色身份+武器类型", ActionDetail: "锁定真实力学结构、材质工艺与剧情专属印记", OutputSpec: "兵器视觉设定方案", QualityGate: "结构可握持可战斗、无廉价网游塑料感", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "三模型专属提示词与设定卡输出", Role: "提示词主美", InputSpec: "兵器视觉设定方案", ActionDetail: "分别编译 MJ、Nano Banana Pro 与 GPT Image 2 图文设定卡提示词", OutputSpec: "三平台即用提示词包", QualityGate: "三视图与局部微距纹理清晰一致", RecommendedModel: "flux-pro-1.1"},
			},
		},
		{
			ID:       "builtin_skill_knowledge_card_generator",
			Slug:     "knowledge-card-generator",
			Name:     "高密度中文知识卡片与剧集宣发图生成 · Agent Skill",
			Category: "封面CTR与前3秒",
			Purpose:  "将长文章、拉片报告、视频文稿、小红书/公众号干货或剧集世界观设定，一键提炼排版为结构清晰、高审美密度的中文 PNG 知识卡片与图文宣发海报提示词。",
			UsageGuide: "### 适用场景\n- 把复杂的短剧拉片复盘、团队制作 SOP 或剧集人物关系图提炼成一张高颜值中文信息图卡片，方便发群同步或做小红书/公众号矩阵宣发。",
			PromptTemplate: "请将以下长文本内容提炼并设计为一套高信息密度、杂志级排版的《中文知识卡片》生图方案：\n1) 提炼主标题（12字内强记忆点）、副标题与 3~5 个结构化知识模块（每个模块字数精炼、无错别字风险）；\n2) 设计版式网格（顶栏眉标、核心视觉锚点、分栏卡片、底部金句总结）与配色方案；\n3) 输出可直接交给 GPT Image 2 / 即梦生成高清中文知识卡的完整排版生图提示词。\n\n源内容：\n{{source_text}}",
			Tags: []string{"中文知识卡片", "小红书图文", "信息图排版", "拉片总结卡", "宣发物料"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "核心信息降噪与卡片分栏提炼", Role: "视觉编辑", InputSpec: "长文/视频稿/报告", ActionDetail: "浓缩核心结论为短标题与模块化要点，严控单卡字数密度", OutputSpec: "卡片文案结构表", QualityGate: "重点一眼可见、中文字符精炼", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "杂志级网格版式与生图指令编译", Role: "平面设计师", InputSpec: "卡片文案结构表", ActionDetail: "设定纸张肌理、字体层级、色卡对比与插画视觉元素", OutputSpec: "中文知识卡生图提示词", QualityGate: "构图平衡、阅读动线清晰", RecommendedModel: "flux-pro-1.1"},
			},
		},
		{
			ID:       "builtin_skill_product_demo_prd",
			Slug:     "product-demo-prd",
			Name:     "产品 Demo / 录屏逆向拆解与研发 PRD · Agent Skill",
			Category: "剧本拆解",
			Purpose:  "从现有软件 Demo、竞品录屏、界面截图或本地仓库入手，系统梳理页面入口、功能规则、状态切换、跨模块联动与异常分支，输出可直接交付研发评审与验收的标准 PRD 文档。",
			UsageGuide: "### 适用场景\n- 团队开发内部 AI 工具、改版现有工作台、或参考优秀产品录屏梳理需求文档时，一键把零散录屏/截图转化为严谨的功能清单与验收用例。",
			PromptTemplate: "请按《产品拆解与研发验收 PRD 规范》拆解以下产品模块或录屏描述：\n1) 模块定位、用户角色与主业务闭环链路；\n2) 逐项功能规则表（入口、前置条件、用户操作、系统反馈、持久化结果、默认值与权限约束）；\n3) 跨模块联动影响、边界异常分支与空状态处理；\n4) 待核实问题清单与 QA 研发验收测试用例。\n\n产品/录屏素材说明：\n{{product_context}}",
			Tags: []string{"产品拆解", "PRD需求文档", "研发验收", "竞品分析", "工具开发"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "主链路走查与状态规则盘点", Role: "高级产品经理", InputSpec: "产品链接/录屏/截图", ActionDetail: "逐页梳理交互入口、字段校验、默认状态与保存副作用", OutputSpec: "功能规则矩阵表", QualityGate: "已区分实测事实与待核实项", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "异常分支补齐与验收标准成稿", Role: "技术产品专家", InputSpec: "功能规则矩阵表", ActionDetail: "补充失败重试、权限边界、跨模块同步与验收场景", OutputSpec: "完整可评审 PRD 文档", QualityGate: "研发可直接据此估时与编码测试", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_finesse_ui",
			Slug:     "finesse-ui",
			Name:     "Finesse UI · 高级界面构建与反 AI 廉价感审查 · Skill",
			Category: "封面CTR与前3秒",
			Purpose:  "面向品牌官网、AI 创作工作台、数据看板与移动端页面的视觉设计体系 Skill：内置反 AI 廉价紫蓝渐变审查清单、苹果级空间留白与微交互规范。",
			UsageGuide: "### 核心价值\n- 构建或改版网页/桌面软件 UI 时，自动剔除千篇一律的 AI 塑料模板感，建立克制高级的排版层级、语义色卡与丝滑动效。",
			PromptTemplate: "请运用《Finesse UI 视觉体系与反廉价感审查规范》设计或优化以下界面：\n1) 明确页面类型、信息主次层级与克制的主题色板（严禁滥用廉价高饱和霓虹紫蓝渐变与无意义发光边框）；\n2) 给出栅格布局、字号字重对比、圆角间距 Token 与空/加载/悬浮微交互细节；\n3) 输出生产级组件结构与样式代码。\n\n界面需求：\n{{ui_request}}",
			Tags: []string{"FinesseUI", "高级界面设计", "反AI廉价感", "工作台美学", "前端动效"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "视觉身份定义与反廉价感排雷", Role: "首席 UI 设计师", InputSpec: "页面目标与受众", ActionDetail: "确立版式密度、冷暖中性底色与单一高质感强调色", OutputSpec: "设计规范与色板 Token", QualityGate: "零 AI 套路化廉价渐变与杂乱阴影", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "响应式布局与微交互落地审查", Role: "前端体验工程师", InputSpec: "设计规范 Token", ActionDetail: "实现排版对齐、键盘焦点可访问性与自然物理缓动反馈", OutputSpec: "生产级界面代码与走查单", QualityGate: "桌面与移动端视觉一致性达标", RecommendedModel: "deepseek-r1"},
			},
		},
		{
			ID:       "builtin_skill_celebrity_face_screening",
			Slug:     "celebrity-face-screening",
			Name:     "AI 短剧角色定妆图撞脸风险合规筛查 · Agent Skill",
			Category: "批量校验质检",
			Purpose:  "针对 AI 仿真人短剧上线审核与肖像权合规要求：在角色定妆图锁锚前，系统筛查是否与公众人物/明星高度撞脸，并提供骨相五官微调去重提示词策略。",
			UsageGuide: "### 为什么必做\n- AI 仿真人模型在输入「霸总、清冷女主、老戏骨」等词时极易滑向知名演员长相，导致短剧投流被拒审或面临肖像侵权下架。\n- 定妆入库前用本 Skill 走完五官去敏微调与合规留档，确保全剧商单与平台审核安全过关。",
			PromptTemplate: "请按《AI 短剧角色图肖像合规与去撞脸微调指南》对以下角色定妆提示词/外观描述进行合规加固：\n1) 检查提示词中是否含有隐性指向公众人物/经典影视角色的高风险词并予以替换；\n2) 拆解骨相（脸型/眉弓/鼻梁/下颌角）与辨识度微特征（发型分线/眉尾/非对称细节），构造独创且高颜值的原创演员面孔词；\n3) 输出上线前肖像合规人工复核清单。\n\n当前角色描述：\n{{character_prompt}}",
			Tags: []string{"肖像权合规", "防明星撞脸", "仿真人短剧", "投流过审", "定妆风控"},
			SOPSteps: []SOPStep{
				{StepNo: 1, Title: "提示词隐性名人指向词清洗", Role: "合规风控专员", InputSpec: "原始角色定妆词", ActionDetail: "剥离影视剧名、明星代称及高撞脸组合标签", OutputSpec: "去敏原创骨相描述词", QualityGate: "不含任何真实公众人物指向", RecommendedModel: "deepseek-r1"},
				{StepNo: 2, Title: "多角度相似度筛查与人工复核归档", Role: "美术制片", InputSpec: "候选角色三视图", ActionDetail: "从正脸、侧颜与动态表情核验无高危撞脸后签发入库", OutputSpec: "合规角色定妆放行单", QualityGate: "满足抖音/红果/海外投流审核标准", RecommendedModel: "flux-pro-1.1"},
			},
		},
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	changed := false
	baseTime := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	for idx, sp := range specs {
		guide := sp.UsageGuide
		if diskMD := resolveCuratedSkillMarkdown(sp.Slug); diskMD != "" {
			guide = sp.UsageGuide + "\n\n---\n\n" + diskMD
		}
		if existing, ok := s.skills[sp.ID]; ok {
			// If disk SKILL.md became available later, enrich UsageGuide once without clobbering user edits.
			if existing.BuiltIn && len(guide) > len(existing.UsageGuide)+128 {
				existing.UsageGuide = guide
				changed = true
			}
			continue
		}

		nodes, edges := defaultCuratedCanvasGraph(
			"cur_"+sp.Slug,
			"1. 输入创作素材与需求 ("+sp.Name+")",
			sp.Purpose,
			"deepseek-r1",
			"script",
			"2. "+sp.Name+" · 结构化交付物",
			sp.PromptTemplate,
			"deepseek-r1",
		)
		ts := baseTime.Add(time.Duration(idx) * 6 * time.Hour)
		s.skills[sp.ID] = &SkillItem{
			ID:             sp.ID,
			Name:           sp.Name,
			Slug:           sp.Slug,
			Kind:           KindSkill,
			Category:       sp.Category,
			Purpose:        sp.Purpose,
			UsageGuide:     guide,
			PromptTemplate: sp.PromptTemplate,
			SOPSteps:       sp.SOPSteps,
			CanvasNodes:    nodes,
			CanvasEdges:    edges,
			Tags:           sp.Tags,
			Version:        "1.2.0",
			AuthorID:       "system-huahua",
			AuthorName:     "花花精选技能库",
			Visibility:     VisibilityPublic,
			BuiltIn:        true,
			Downloads:      180 + idx*17,
			ImportsCount:   240 + idx*23,
			Likes:          95 + idx*11,
			CreatedAt:      ts,
			UpdatedAt:      ts,
		}
		changed = true
	}

	if changed {
		_ = s.persistLocked()
	}
}
