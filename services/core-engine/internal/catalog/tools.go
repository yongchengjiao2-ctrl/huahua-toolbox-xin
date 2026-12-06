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
		// 1. 数据汇总
		{ID: "home", Group: "数据汇总", Name: "数据总览", Icon: "⌂", LocalSupported: true, LegacySource: "MainForm.HomeCompact.cs", Description: "项目总览、分集进度与今日待办"},
		{ID: "overseas-drama-ranking", Group: "数据汇总", Name: "榜单选品", Icon: "🌍", Badge: "选品", LocalSupported: true, LegacySource: "v6.0 海外选品中心", Description: "短剧榜单与热门音乐风向"},
		{ID: "drama-metrics", Group: "数据汇总", Name: "热度日报", Icon: "📈", LocalSupported: true, LegacySource: "DramaMetrics.cs", Description: "红果收藏与预约趋势追踪"},
		{ID: "cost-ledger", Group: "数据汇总", Name: "费用核算", Icon: "💰", LocalSupported: true, LegacySource: "MainForm.CostSchedule.cs + CostDailyReport.cs", Description: "按剧集汇总算力与制作成本"},
		{ID: "drama-registry", Group: "数据汇总", Name: "剧集台账", Icon: "■", LocalSupported: true, LegacySource: "CollaborationStore.cs", Description: "剧集立项、进度与交付追踪"},
		{ID: "daily-work", Group: "数据汇总", Name: "今日任务", Icon: "📌", LocalSupported: true, LegacySource: "DailyWork.cs", Description: "每日排期清单与任务核对"},
		{ID: "personal-memo", Group: "数据汇总", Name: "备忘录", Icon: "📝", LocalSupported: true, LegacySource: "MainForm.MemoWorkspace.cs", Description: "个人与团队轻量记录"},

		// 2. 漫剧创作
		{ID: "yingce-collab-canvas", Group: "漫剧创作", Name: "分集协作画布", Icon: "▧", Badge: "多人同集", LocalSupported: true, CreditScene: "canvas_ai_gen", LegacySource: "YingceWorkspace.cs", Description: "按项目分集账号协同画布，含小说改原创与剧本流"},
		{ID: "tts-studio", Group: "漫剧创作", Name: "AI 配音", Icon: "🎙", LocalSupported: true, CreditScene: "tts_synth", LegacySource: "MainForm.Tts.cs + VoxCPM", Description: "角色音色克隆与对白配音"},
		{ID: "cover-generator", Group: "漫剧创作", Name: "剧集封面", Icon: "🖌", LocalSupported: true, CreditScene: "image_gen", LegacySource: "MainForm.IntegratedProduction.cs", Description: "剧集海报与模板批量出图"},
		{ID: "combat-prompt", Group: "漫剧创作", Name: "打戏提示词", Icon: "⚔", LocalSupported: true, CreditScene: "llm_prompt", LegacySource: "tools/seedance-combat-prompt", Description: "连续动作分镜提示词生成"},
		{ID: "copywriting", Group: "漫剧创作", Name: "剧本文案", Icon: "✍", LocalSupported: true, LegacySource: "MainForm.Copywriting.cs", Description: "剧本台词清洗与文档导出"},

		// 3. 831 助手（6 大子类别）
		{ID: "831-add-script", Group: "831 助手", Name: "添加剧本", Icon: "➕", LocalSupported: true, LegacySource: "tools/831-extension", Description: "导入剧本自动拆章并上传核验"},
		{ID: "831-batch-analysis", Group: "831 助手", Name: "批量分析", Icon: "📊", LocalSupported: true, LegacySource: "tools/831-extension", Description: "分镜分析、资产提取与时长分组"},
		{ID: "831-asset-upload", Group: "831 助手", Name: "资产管理", Icon: "🖼", LocalSupported: true, LegacySource: "tools/831-extension/asset-upload-core.js", Description: "角色场景道具图匹配与批量上传"},
		{ID: "831-episode-download", Group: "831 助手", Name: "剧集下载与生视频", Icon: "⬇", LocalSupported: true, CreditScene: "831_video_gen", LegacySource: "MainForm.831Segment.cs", Description: "定时续点生视频与选集批量下载"},
		{ID: "831-script-download", Group: "831 助手", Name: "剧本下载", Icon: "📥", LocalSupported: true, LegacySource: "MainForm.831ScriptDownload.cs", Description: "整剧分章剧本一键导出归档"},
		{ID: "script-viewer", Group: "831 助手", Name: "剧本阅读", Icon: "📖", LocalSupported: true, LegacySource: "ScriptViewerForm.cs", Description: "分章高亮阅读与台词检索"},

		// 4. 资产与Skill
		{ID: "skill-hub", Group: "资产与Skill", Name: "Skill 汇总", Icon: "🧩", Badge: "安装包", LocalSupported: true, LegacySource: "v6.0 技能规范中心", Description: "导入专用资产包、SOP 与画布模板"},
		{ID: "ai-manga-assistant", Group: "资产与Skill", Name: "角色视觉库", Icon: "🎨", LocalSupported: true, CreditScene: "manga_gen", LegacySource: "tools/ai-manga-assistant", Description: "角色设定卡与一致性提示词"},
		{ID: "audio-library", Group: "资产与Skill", Name: "音效配乐库", Icon: "🎧", LocalSupported: true, LegacySource: "MainForm.AudioLibrary.cs + lx-music", Description: "音效试听检索与音乐管理"},
		{ID: "bgm-recommender", Group: "资产与Skill", Name: "BGM 推荐", Icon: "🎵", LocalSupported: true, CreditScene: "llm_prompt", LegacySource: "tools/bgm-recommender", Description: "按剧情情绪自动匹配配乐"},

		// 5. 分集成片
		{ID: "series-workflow", Group: "分集成片", Name: "智能分集", Icon: "🎞", LocalSupported: true, LegacySource: "ProductionWorkflowWorkspace.cs", Description: "按时长、集数与加长模式智能分集"},
		{ID: "production-workflow", Group: "分集成片", Name: "全套成片", Icon: "🏭", LocalSupported: true, LegacySource: "ProductionWorkflowWorkspace.cs", Description: "分集、封面与预告一键生成"},
		{ID: "huahua-edit", Group: "分集成片", Name: "多轨精剪", Icon: "✂", LocalSupported: true, CreditScene: "ai_roughcut", LegacySource: "tools/huahua-edit", Description: "多轨时间线精剪与剪映导出"},
		{ID: "drama-roughcut", Group: "分集成片", Name: "剧集粗剪", Icon: "🎞", LocalSupported: true, CreditScene: "ai_roughcut", LegacySource: "DramaRoughCutWorkspace.cs + overseas-roughcut", Description: "字幕语音对齐与快速粗剪成片"},
		{ID: "codex-edit", Group: "分集成片", Name: "AI 对话剪辑", Icon: "⚡", LocalSupported: true, CreditScene: "codex_mcp_edit", LegacySource: "MainForm.CodexEdit.cs", Description: "智能体辅助初剪与配乐"},
		{ID: "smart-mix", Group: "分集成片", Name: "智能混剪", Icon: "🔀", LocalSupported: true, LegacySource: "SmartMixEngine.cs", Description: "多素材去重混剪与卡点拼装"},
		{ID: "jianying-batch", Group: "分集成片", Name: "剪映批处理", Icon: "🎯", LocalSupported: true, LegacySource: "JianyingBatchEngine.cs", Description: "剪映草稿批量识别与转换"},
		{ID: "jianying-draft-split", Group: "分集成片", Name: "草稿分集", Icon: "📂", LocalSupported: true, LegacySource: "src/JianyingDraftSplit", Description: "按接缝与集段拆分剪映草稿"},
		{ID: "jianying-draft-library", Group: "分集成片", Name: "草稿共享库", Icon: "🗄", LocalSupported: true, LegacySource: "src/JianyingDraftLibrary", Description: "团队剪映草稿上传与还原"},
		{ID: "first-frame", Group: "分集成片", Name: "首帧替换", Icon: "🖼", LocalSupported: true, LegacySource: "src/FirstFrameTool", Description: "批量替换视频首帧封面"},
		{ID: "subtitle-removal", Group: "分集成片", Name: "视频去字幕", Icon: "🧼", LocalSupported: true, CreditScene: "video_inpaint", LegacySource: "MainForm.SubtitleRemoval.cs", Description: "硬字幕区域擦除与重绘"},
		{ID: "video-border-detector", Group: "分集成片", Name: "黑边检测", Icon: "⬛", LocalSupported: true, LegacySource: "VideoBorderDetectorEngine.cs", Description: "黑边与黑帧扫描定位"},
		{ID: "video-sequence-rename", Group: "分集成片", Name: "顺序重命名", Icon: "🔢", LocalSupported: true, LegacySource: "VideoSequenceRenameEngine.cs", Description: "章节序号批量规范改名"},
		{ID: "review-workspace", Group: "分集成片", Name: "审片交付", Icon: "🎬", LocalSupported: true, LegacySource: "MainForm.ReviewWorkspace.cs", Description: "逐帧批注与返修核验"},
		{ID: "nas-files", Group: "分集成片", Name: "共享网盘", Icon: "🖧", LocalSupported: true, LegacySource: "NasRemoteWindow.cs", Description: "团队成片与素材共享目录"},

		// 6. 休闲娱乐
		{ID: "entertainment-suite", Group: "休闲娱乐", Name: "游戏与影视", Icon: "🎮", LocalSupported: true, LegacySource: "ArcadeWindow.cs + DdzStore.cs + BoardGameWindow.cs + Film + PiikLan", Description: "休闲小游戏、影视与音乐"},
		{ID: "team-chat", Group: "休闲娱乐", Name: "团队聊天", Icon: "💬", LocalSupported: true, LegacySource: "MainForm.TeamChat.cs", Description: "账号群聊、私聊与文件传输"},
		{ID: "desktop-pet", Group: "休闲娱乐", Name: "花花桌宠", Icon: "🐾", LocalSupported: true, LegacySource: "src/HuahuaDesktopPet + HuahuaWhalePet", Description: "桌面萌宠陪伴与外观切换"},

		// 7. 账户与后台
		{ID: "membership-center", Group: "账户与后台", Name: "会员积分", Icon: "💎", LocalSupported: true, LegacySource: "v6.0 新增模块", Description: "会员等级与积分明细"},
		{ID: "recharge-center", Group: "账户与后台", Name: "充值兑换", Icon: "💳", LocalSupported: true, LegacySource: "payment-plugins", Description: "在线充值、套餐购买与卡密兑换"},
		{ID: "admin-settings", Group: "账户与后台", Name: "站长后台", Icon: "⚙", Badge: "后台", LocalSupported: true, LegacySource: "MainForm.Admin.cs", Description: "模型API部署、支付配置与账号管理"},
		{ID: "bug-feedback", Group: "账户与后台", Name: "问题反馈", Icon: "🐞", LocalSupported: true, LegacySource: "MainForm.BugFeedback.cs + BugReportStore.cs", Description: "提交使用反馈与查看处理回执"},
		{ID: "usage-guide", Group: "账户与后台", Name: "使用帮助", Icon: "📘", LocalSupported: true, LegacySource: "tools/usage-guide", Description: "快速上手与常见问题指南"},
	}
}
