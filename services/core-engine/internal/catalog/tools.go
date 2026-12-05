package catalog

// ToolItem represents a feature module inside Huahua Toolbox 6.0.
// Every single module from v5.6.12 is preserved, plus new v6.0 commercial & collaboration features.
type ToolItem struct {
	ID             string `json:"id"`
	Group          string `json:"group"`
	Name           string `json:"name"`
	Icon           string `json:"icon"`
	Badge          string `json:"badge,omitempty"`
	LocalSupported bool   `json:"localSupported"`
	CreditScene    string `json:"creditScene,omitempty"`
	LegacySource   string `json:"legacySource"`
	Description    string `json:"description"`
}

func AllTools() []ToolItem {
	return []ToolItem{
		// 1. 核心与商业工作台
		{ID: "home", Group: "核心工作台", Name: "工具首页", Icon: "⌂", LocalSupported: true, LegacySource: "MainForm.HomeCompact.cs", Description: "工作概览、薪资计时卡、我的常用工具与本机运行库状态监控"},
		{ID: "membership-center", Group: "核心工作台", Name: "会员与积分中心", Icon: "💎", Badge: "NEW", LocalSupported: true, LegacySource: "v6.0 新增模块", Description: "会员等级订阅、双账本积分钱包、消费预冻结明细与离线租约管理"},
		{ID: "recharge-center", Group: "核心工作台", Name: "充值与卡密兑换", Icon: "💳", Badge: "五渠道", LocalSupported: true, LegacySource: "payment-plugins", Description: "微信扫码/支付宝/易支付/虎皮椒/ZhiFuFM 五大真实支付渠道充值、会员直购与卡密兑换"},
		{ID: "yingce-collab-canvas", Group: "核心工作台", Name: "无限画布 (多人协作)", Icon: "▧", Badge: "协作升级", LocalSupported: true, CreditScene: "canvas_ai_gen", LegacySource: "YingceWorkspace.cs", Description: "基于影策个人版升级：支持局域网/云端多人实时光标感知、节点协同编排与35+模型生成"},
		{ID: "team-chat", Group: "核心工作台", Name: "即时聊天 2.0", Icon: "💬", Badge: "零卡顿", LocalSupported: true, LegacySource: "MainForm.TeamChat.cs", Description: "WebSocket 实时流 + 本地索引 + 虚拟视口列表，支持全员群/自定义群/私聊/语音/视频预览"},
		{ID: "personal-memo", Group: "核心工作台", Name: "个人与团队备忘录", Icon: "📝", LocalSupported: true, LegacySource: "MainForm.MemoWorkspace.cs", Description: "富文本、贴图、PDF 预览、防抖自动保存与团队共享撤回"},
		{ID: "drama-metrics", Group: "核心工作台", Name: "剧集数据日报", Icon: "📈", LocalSupported: true, LegacySource: "DramaMetrics.cs", Description: "红果收藏/热度/预约追踪、历史曲线与本机独立台账"},
		{ID: "daily-work", Group: "核心工作台", Name: "今日工作任务", Icon: "📌", LocalSupported: true, LegacySource: "DailyWork.cs", Description: "上下午排期清单、核对状态与本地/团队双模记录"},
		{ID: "drama-registry", Group: "核心工作台", Name: "剧集协作台账", Icon: "■", LocalSupported: true, LegacySource: "CollaborationStore.cs", Description: "剧集进度登记、成员分工与资产交付状态追踪"},
		{ID: "review-workspace", Group: "核心工作台", Name: "审片工作台", Icon: "🎬", LocalSupported: true, LegacySource: "MainForm.ReviewWorkspace.cs", Description: "逐帧批注、问题打点与返修状态核验"},
		{ID: "cost-ledger", Group: "核心工作台", Name: "剧集费用核算", Icon: "💰", Badge: "成本日报", LocalSupported: true, LegacySource: "MainForm.CostSchedule.cs + CostDailyReport.cs", Description: "按组管理剧集算力/生视频/配音/人力成本明细、全剧集金额汇总扫描、异常重试标记与每日成本核算日报导出"},
		{ID: "bug-feedback", Group: "核心工作台", Name: "Bug反馈与回执中心", Icon: "🐞", LocalSupported: true, LegacySource: "MainForm.BugFeedback.cs + BugReportStore.cs", Description: "问题简述、复现步骤、环境诊断摘要与截图提交，管理员处理回执自动推送提醒"},
		{ID: "nas-files", Group: "核心工作台", Name: "NAS 与共享文件中心", Icon: "🖧", LocalSupported: true, LegacySource: "NasRemoteWindow.cs", Description: "受沙箱根目录严格保护的团队共享素材浏览、剧集交接文件上传下载与 QuickConnect/SMB 映射指引"},
		{ID: "overseas-drama-ranking", Group: "核心工作台", Name: "海外剧榜单分析", Icon: "🌍", Badge: "四维BI", LocalSupported: true, LegacySource: "v6.0 海外选品中心", Description: "覆盖主流海外短剧平台的平台/集数/时长/主题四维分析、交叉热力矩阵、CSV/JSON批量导入与选品报表导出"},
		{ID: "skill-hub", Group: "核心工作台", Name: "Skill 技能库与流程规范", Icon: "🧩", Badge: "一键入画布", LocalSupported: true, LegacySource: "v6.0 技能规范中心", Description: "自由上传 Skill 与制作流程规范 SOP、支持 .zip/.md/.json 打包下载及一键合成节点图导入影策无限画布"},

		// 2. 统一剪辑与视频成片中心
		{ID: "huahua-edit", Group: "剪辑与成片", Name: "花花剪辑 (分轨时间线)", Icon: "✂", Badge: "帧精确", LocalSupported: true, CreditScene: "ai_roughcut", LegacySource: "tools/huahua-edit", Description: "RationalTime 帧精确多轨时间线、音画显式编组、中英双语字幕与剪映草稿导出"},
		{ID: "codex-edit", Group: "剪辑与成片", Name: "Codex 实时剪辑工作台", Icon: "⚡", LocalSupported: true, CreditScene: "codex_mcp_edit", LegacySource: "MainForm.CodexEdit.cs", Description: "MCP 智能体对话初剪、重复镜头优选、自动配乐音效与换段复核"},
		{ID: "drama-roughcut", Group: "剪辑与成片", Name: "剧集粗剪 (含海外漫剧)", Icon: "🎞", LocalSupported: true, CreditScene: "ai_roughcut", LegacySource: "DramaRoughCutWorkspace.cs + overseas-roughcut", Description: "FunASR 离线对齐、海外双英文模型中英字幕匹配、9:16/16:9 剪映草稿生成"},
		{ID: "production-workflow", Group: "剪辑与成片", Name: "剧集制作工作流", Icon: "🏭", LocalSupported: true, LegacySource: "ProductionWorkflowWorkspace.cs", Description: "2K 横竖屏分集、PSD 独立封面、预告、推剧、仅裁剪无封面模式与断点续作"},
		{ID: "series-workflow", Group: "剪辑与成片", Name: "剧集分集工作流", Icon: "🎞", LocalSupported: true, LegacySource: "ProductionWorkflowWorkspace.cs", Description: "独立快速剧集分集与画幅裁剪成片工作流，与剧集制作工作流共享底层帧精确引擎"},
		{ID: "smart-mix", Group: "剪辑与成片", Name: "智能混剪", Icon: "🔀", LocalSupported: true, LegacySource: "SmartMixEngine.cs", Description: "多素材去重混剪、节奏卡点与高光拼装"},
		{ID: "jianying-batch", Group: "剪辑与成片", Name: "剪映一键处理", Icon: "🎯", LocalSupported: true, LegacySource: "JianyingBatchEngine.cs", Description: "适配剪映 6.0.1.11779 草稿离线加解密与批量识别"},
		{ID: "jianying-draft-split", Group: "剪辑与成片", Name: "剪映草稿分集", Icon: "📂", LocalSupported: true, LegacySource: "src/JianyingDraftSplit", Description: "集段接缝扫描、1-2续段合并、逐集草稿生成与核对表"},
		{ID: "jianying-draft-library", Group: "剪辑与成片", Name: "剪映草稿共享库", Icon: "🗄", LocalSupported: true, LegacySource: "src/JianyingDraftLibrary", Description: "按 SHA-256 校验上传/还原草稿与缺素材安全回收"},
		{ID: "first-frame", Group: "剪辑与成片", Name: "首帧封面替换", Icon: "🖼", LocalSupported: true, LegacySource: "src/FirstFrameTool", Description: "批量高速首帧注入与连续编号封面匹配"},
		{ID: "video-border-detector", Group: "剪辑与成片", Name: "视频黑边检测器", Icon: "⬛", LocalSupported: true, LegacySource: "VideoBorderDetectorEngine.cs", Description: "黑帧/黑边扫描报告与问题时间点定位"},
		{ID: "video-sequence-rename", Group: "剪辑与成片", Name: "视频顺序重命名", Icon: "🔢", LocalSupported: true, LegacySource: "VideoSequenceRenameEngine.cs", Description: "自然章节排序与规范化批量改名"},

		// 3. 831 助手与剧本中心
		{ID: "831-episode-download", Group: "831 助手与剧本", Name: "剧集下载 & 定时续点", Icon: "⬇", LocalSupported: true, CreditScene: "831_video_gen", LegacySource: "MainForm.831Segment.cs", Description: "w2.831xz.com 剧集下载、7.2分镜时长统计、定时生视频与失败持续续点"},
		{ID: "831-add-script", Group: "831 助手与剧本", Name: "添加剧本", Icon: "➕", LocalSupported: true, LegacySource: "tools/831-extension", Description: "场次结构上传与分镜解析校验"},
		{ID: "831-batch-analysis", Group: "831 助手与剧本", Name: "批量分析", Icon: "📊", LocalSupported: true, LegacySource: "tools/831-extension", Description: "每人30/35分钟连续不重叠分组与总时长核验"},
		{ID: "831-asset-upload", Group: "831 助手与剧本", Name: "批量上传资产图", Icon: "🖼", LocalSupported: true, LegacySource: "tools/831-extension/asset-upload-core.js", Description: "角色图/场景图/道具图命名规范自动相似度匹配、SHA-256 去重与批量上传队列核验"},
		{ID: "831-script-download", Group: "831 助手与剧本", Name: "831剧本一键下载", Icon: "📥", LocalSupported: true, LegacySource: "MainForm.831ScriptDownload.cs", Description: "整剧分章剧本归档导出"},
		{ID: "script-viewer", Group: "831 助手与剧本", Name: "剧本查看器", Icon: "📖", LocalSupported: true, LegacySource: "ScriptViewerForm.cs", Description: "多章节高亮阅读、角色台词检索与对照"},

		// 4. AI 创作与配音音频
		{ID: "combat-prompt", Group: "AI 创作与音频", Name: "打戏提示词", Icon: "⚔", LocalSupported: true, CreditScene: "llm_prompt", LegacySource: "tools/seedance-combat-prompt", Description: "Seedance 2.0 动作编舞与 ≤15s 连续分镜提示词生成"},
		{ID: "bgm-recommender", Group: "AI 创作与音频", Name: "BGM 智能推荐", Icon: "🎵", LocalSupported: true, CreditScene: "llm_prompt", LegacySource: "tools/bgm-recommender", Description: "情绪/节奏分析匹配本地与在线曲库"},
		{ID: "ai-manga-assistant", Group: "AI 创作与音频", Name: "AI 漫剧助手", Icon: "🎨", LocalSupported: true, CreditScene: "manga_gen", LegacySource: "tools/ai-manga-assistant", Description: "角色一致性资产与分镜提示词快速插入"},
		{ID: "cover-generator", Group: "AI 创作与音频", Name: "剧集封面生成", Icon: "🖌", LocalSupported: true, CreditScene: "image_gen", LegacySource: "MainForm.IntegratedProduction.cs", Description: "PSD 模板联动与 AI 剧集海报批量生成"},
		{ID: "tts-studio", Group: "AI 创作与音频", Name: "TTS 配音 1 & 2 (VoxCPM)", Icon: "🎙", LocalSupported: true, CreditScene: "tts_synth", LegacySource: "MainForm.Tts.cs + VoxCPM", Description: "参考音色克隆、多角色情感配音与波形预览"},
		{ID: "copywriting", Group: "AI 创作与音频", Name: "文案处理", Icon: "✍", LocalSupported: true, LegacySource: "MainForm.Copywriting.cs", Description: "7.2 台词提取、字幕清洗与 Word 文档导出"},
		{ID: "subtitle-removal", Group: "AI 创作与音频", Name: "去字幕工具", Icon: "🧼", LocalSupported: true, CreditScene: "video_inpaint", LegacySource: "MainForm.SubtitleRemoval.cs", Description: "视频硬字幕区域擦除与画面重绘"},
		{ID: "audio-library", Group: "AI 创作与音频", Name: "音乐音效库 & 洛雪音乐", Icon: "🎧", LocalSupported: true, LegacySource: "MainForm.AudioLibrary.cs + lx-music", Description: "波形秒级试听、分类音效检索与在线音乐接入"},

		// 5. 桌宠、娱乐与系统管理
		{ID: "desktop-pet", Group: "生态与管理", Name: "花花桌宠 & 鲸鱼娘", Icon: "🐾", LocalSupported: true, LegacySource: "src/HuahuaDesktopPet + HuahuaWhalePet", Description: "469 项角色透明置顶桌宠、自由缩放与按需资源加载"},
		{ID: "entertainment-suite", Group: "生态与管理", Name: "游戏大厅 / 花花影视 / Piik共享", Icon: "🎮", LocalSupported: true, LegacySource: "ArcadeWindow.cs + DdzStore.cs + BoardGameWindow.cs + Film + PiikLan", Description: "三人斗地主/大富翁桌游/坦克大战/贪吃蛇/2048/消消乐/俄罗斯方块排行榜、花花影视与局域网屏幕共享"},
		{ID: "usage-guide", Group: "生态与管理", Name: "新电脑使用教程", Icon: "📘", LocalSupported: true, LegacySource: "tools/usage-guide", Description: "离线图文交互式《花花工具箱新电脑开箱与全流程使用教程》，含一机一码、831助手、剪映配置与自检清单"},
		{ID: "admin-settings", Group: "生态与管理", Name: "管理员后台 & 环境设置", Icon: "⚙", Badge: "双模管控", LocalSupported: true, LegacySource: "MainForm.Admin.cs", Description: "五大支付渠道AES-GCM加密配置、五套主题、系统公告、Bug回执、账号权限与云端双模配置"},
	}
}
