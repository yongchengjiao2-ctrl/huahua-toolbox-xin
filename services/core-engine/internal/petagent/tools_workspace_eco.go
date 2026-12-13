package petagent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/ecosystem"
	"huahua-toolbox/core-engine/internal/studio"
)

var (
	toolWorkflowGroupMap = map[string]string{
		// Stage 1: script_preprod
		"assistant831_add_script":       "script_preprod",
		"assistant831_script_download":  "script_preprod",
		"assistant831_batch_analysis":   "script_preprod",
		"assistant831_asset_upload":     "script_preprod",
		"assistant831_episode_download": "script_preprod",
		"script_viewer_open":            "script_preprod",
		"process_copywriting":           "script_preprod",
		"generate_combat_prompt":        "script_preprod",
		"manga_assistant_generate":      "script_preprod",
		"collab_canvas_manage":          "script_preprod",

		// Stage 2: core_roughcut
		"drama_roughcut_run":      "core_roughcut",
		"edit_video_project":      "core_roughcut",
		"codex_ai_edit":           "core_roughcut",
		"production_workflow_run": "core_roughcut",
		"series_episode_split":    "core_roughcut",
		"smart_mix_videos":        "core_roughcut",

		// Stage 3: jianying_draft
		"jianying_batch_migrate": "jianying_draft",
		"jianying_batch_process": "jianying_draft",
		"jianying_draft_split":   "jianying_draft",
		"jianying_draft_library": "jianying_draft",

		// Stage 4: post_polish
		"tts_voice_studio":           "post_polish",
		"audio_library_manage":       "post_polish",
		"recommend_bgm":              "post_polish",
		"generate_drama_cover":       "post_polish",
		"replace_video_first_frame":  "post_polish",
		"remove_video_subtitles":     "post_polish",
		"detect_video_black_borders": "post_polish",
		"rename_video_sequence":      "post_polish",

		// Stage 5: review_ops
		"review_import_to_timeline":        "review_ops",
		"review_workspace_manage":          "review_ops",
		"drama_registry_manage":            "review_ops",
		"cost_ledger_manage":               "review_ops",
		"daily_work_manage":                "review_ops",
		"drama_metrics_track":              "review_ops",
		"drama_intel_and_overseas_ranking": "review_ops",
		"memo_knowledge_manage":            "review_ops",
		"team_chat_action":                 "review_ops",
		"nas_files_manage":                 "review_ops",
		"skill_hub_manage":                 "review_ops",
		"workspace_home_overview":          "review_ops",
		"membership_status_manage":         "review_ops",
		"recharge_and_redeem":              "review_ops",
		"bug_feedback_submit":              "review_ops",
		"desktop_pet_control":              "review_ops",
		"entertainment_suite_control":      "review_ops",
		"usage_guide_query":                "review_ops",
		"system_and_runtime_manage":        "review_ops",
		"navigate_workspace_tool":          "review_ops",
	}

	// Top 8 flagship tools marked Featured: true
	featuredToolsSet = map[string]bool{
		"drama_roughcut_run":        true,
		"edit_video_project":        true,
		"codex_ai_edit":             true,
		"series_episode_split":      true,
		"jianying_batch_migrate":    true,
		"jianying_batch_process":    true,
		"tts_voice_studio":          true,
		"review_import_to_timeline": true,
	}
)

func (s *Service) registerAllTools() {
	var all []AgentToolSpec
	all = append(all, s.buildEditingTools()...)
	all = append(all, s.buildCreationAnd831Tools()...)
	all = append(all, s.buildWorkspaceAndEcoTools()...)

	for i := range all {
		if grp, ok := toolWorkflowGroupMap[all[i].Name]; ok {
			all[i].WorkflowGroup = grp
		} else if all[i].WorkflowGroup == "" {
			all[i].WorkflowGroup = "review_ops"
		}
		if featuredToolsSet[all[i].Name] {
			all[i].Featured = true
		}
	}

	s.tools = all
	s.toolMap = make(map[string]AgentToolSpec, len(all))
	for _, t := range all {
		s.toolMap[t.Name] = t
	}
}

func (s *Service) toStudioActor(actor Actor) studio.Actor {
	uid := normalizeUserID(actor.UserID)
	name := actor.DisplayName
	if name == "" {
		name = actor.Username
	}
	if name == "" {
		name = uid
	}
	return studio.Actor{
		UserID:      uid,
		Username:    actor.Username,
		DisplayName: name,
		IsAdmin:     actor.IsAdmin || s.mode == "local",
	}
}

func (s *Service) toEcoActor(actor Actor) ecosystem.Actor {
	uid := normalizeUserID(actor.UserID)
	name := actor.DisplayName
	if name == "" {
		name = actor.Username
	}
	if name == "" {
		name = uid
	}
	return ecosystem.Actor{
		UserID:      uid,
		DisplayName: name,
		IsAdmin:     actor.IsAdmin || s.mode == "local",
	}
}

func (s *Service) buildWorkspaceAndEcoTools() []AgentToolSpec {
	return []AgentToolSpec{
		// ====================================================================
		// 核心工作台 (15 tools)
		// ====================================================================

		// 1. home: 工具首页（秒薪计时、下班提醒、常用收藏）
		{
			Name:           "workspace_home_overview",
			Title:          "首页秒薪计时、下班提醒与常用工具管理",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"home"},
			Description:    "查询今日实时秒薪收益与常用工具、暂停/恢复秒薪计时、配置月薪或设置准点下班提醒倒计时。",
			ExamplePrompts: []string{
				"查一下我今天赚了多少秒薪",
				"设置每天 18:30 下班提醒",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":         map[string]any{"type": "string", "description": "overview | pause_salary | set_salary | set_leave_reminder | toggle_favorite"},
					"monthlySalary":  map[string]any{"type": "number", "description": "设置月薪金额（元）"},
					"leaveTime":      map[string]any{"type": "string", "description": "下班时间 HH:MM，如 18:30"},
					"favoriteToolId": map[string]any{"type": "string", "description": "收藏或取消收藏的工具 ID"},
				},
			},
			Execute: s.execHomeOverview,
		},

		// 2. membership-center: 会员与积分中心
		{
			Name:           "membership_status_manage",
			Title:          "会员等级、双账本积分余额与离线租约查询",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"membership-center"},
			Description:    "查看当前账号会员等级、订阅与永久双账本微积分余额、消费流水或签发/查看防篡改离线权益租约。",
			ExamplePrompts: []string{
				"查看我的会员等级和剩余积分余额",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "status | issue_lease"},
				},
			},
			Execute: s.execMembershipManage,
		},

		// 3. recharge-center: 充值与卡密兑换
		{
			Name:           "recharge_and_redeem",
			Title:          "积分充值收银台与卡密兑换",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"recharge-center"},
			Description:    "使用卡密直接兑换会员/算力积分，或查看五渠道支付列表并打开充值收银台。",
			ExamplePrompts: []string{
				"帮我兑换卡密 HHCARD-XXXX",
				"打开积分充值中心",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "providers | redeem"},
					"code":   map[string]any{"type": "string", "description": "兑换卡密代码"},
				},
			},
			Execute: s.execRechargeAndRedeem,
		},

		// 4. yingce-collab-canvas: 无限画布 (多人协作)
		{
			Name:           "collab_canvas_manage",
			Title:          "影策多人协作无限画布与 35+ 多模态模型生成",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"yingce-collab-canvas"},
			Description:    "列出或创建影策多人实时协作无限画布房间、创建房间快照，或在画布中提交多模态 AI 生图/生视频/剧本节点任务。",
			ExamplePrompts: []string{
				"创建一个名叫《寒江孤影》的影策多人协作画布房间",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "list_rooms | create_room | generate_task"},
					"name":   map[string]any{"type": "string", "description": "新建画布房间名称"},
					"roomId": map[string]any{"type": "string", "description": "画布房间 ID"},
					"kind":   map[string]any{"type": "string", "description": "节点类型：script | character | scene | storyboard | image | video | audio"},
					"prompt": map[string]any{"type": "string", "description": "多模态生成提示词"},
				},
			},
			Execute: s.execCollabCanvas,
		},

		// 5. team-chat: 即时聊天 2.0
		{
			Name:           "team_chat_action",
			Title:          "团队与好友即时聊天 2.0（发消息/搜记录/独立窗）",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"team-chat"},
			Description:    "查询聊天频道与局域网在线同伴、检索聊天记录、向群组或好友发送消息，或弹出独立聊天窗口。",
			ExamplePrompts: []string{
				"在全员群发一条消息：第5集精剪已上传到 NAS，请审片",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":     map[string]any{"type": "string", "description": "send | list_channels | search | open_standalone"},
					"channelId":  map[string]any{"type": "string", "description": "频道 ID（默认 group:all 全员群）"},
					"content":    map[string]any{"type": "string", "description": "发送的消息正文"},
					"query":      map[string]any{"type": "string", "description": "搜索聊天记录关键词"},
					"standalone": map[string]any{"type": "boolean", "description": "是否打开独立聊天窗口"},
				},
			},
			Execute: s.execTeamChat,
		},

		// 6. personal-memo: 个人与团队备忘录
		{
			Name:           "memo_knowledge_manage",
			Title:          "个人与团队备忘录知识库管理",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"personal-memo"},
			Description:    "新建、搜索、置顶、共享、移入回收站或恢复个人与团队备忘录笔记。",
			ExamplePrompts: []string{
				"帮我记一条备忘录：明天下午3点审《风雪长歌》第12集粗剪",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":  map[string]any{"type": "string", "description": "save | list | delete | restore"},
					"title":   map[string]any{"type": "string", "description": "备忘录标题"},
					"content": map[string]any{"type": "string", "description": "备忘录正文内容"},
					"tags":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "标签数组"},
					"query":   map[string]any{"type": "string", "description": "搜索关键词"},
					"memoId":  map[string]any{"type": "string", "description": "备忘录 ID"},
				},
			},
			Execute: s.execMemoManage,
		},

		// 7. drama-metrics: 剧集数据日报 (红果追踪)
		{
			Name:           "drama_metrics_track",
			Title:          "短剧红果热度/收藏抓取与数据日报追踪",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"drama-metrics"},
			Description:    "查看短剧热度/收藏/预约台账、通过红果分享链接实时抓取热度数据、登记每日剧集数据快照或检查版权续期预警。",
			ExamplePrompts: []string{
				"查看剧集数据日报和版权到期预警",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":    map[string]any{"type": "string", "description": "list | fetch_hongguo | record_snapshot | renewal_alerts"},
					"shareUrl":  map[string]any{"type": "string", "description": "红果短剧分享链接"},
					"title":     map[string]any{"type": "string", "description": "剧名"},
					"favorites": map[string]any{"type": "integer", "description": "收藏数"},
					"heat":      map[string]any{"type": "integer", "description": "热度值"},
				},
			},
			Execute: s.execDramaMetrics,
		},

		// 8. daily-work: 今日工作任务
		{
			Name:           "daily_work_manage",
			Title:          "今日上下午工作任务排期与回执",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"daily-work"},
			Description:    "查询今日工作任务清单、新增上下午排期任务、更新任务完成阶段或提交每日产出回执。",
			ExamplePrompts: []string{
				"帮我添加一条今日下午工作任务：完成第 8-10 集精剪与字幕核对",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":    map[string]any{"type": "string", "description": "list | add | update_stage | submit_receipt"},
					"title":     map[string]any{"type": "string", "description": "任务标题"},
					"detail":    map[string]any{"type": "string", "description": "任务详情"},
					"dramaName": map[string]any{"type": "string", "description": "关联剧名"},
					"phase":     map[string]any{"type": "string", "description": "AM 或 PM"},
					"taskId":    map[string]any{"type": "string", "description": "更新阶段时的任务 ID"},
					"stage":     map[string]any{"type": "string", "description": "todo | in_progress | done"},
				},
			},
			Execute: s.execDailyWork,
		},

		// 9. drama-registry: 剧集协作台账
		{
			Name:           "drama_registry_manage",
			Title:          "剧集协作进度与成员分工台账",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"drama-registry"},
			Description:    "查询全团队剧集交付进度台账、筛选超期剧集，或登记/更新剧集总集数、已交付集数与制作阶段。",
			ExamplePrompts: []string{
				"登记新剧《九霄剑尊》共 80 集，目前已交付 15 集，处于粗剪阶段",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":            map[string]any{"type": "string", "description": "list | upsert"},
					"title":             map[string]any{"type": "string", "description": "剧名"},
					"totalEpisodes":     map[string]any{"type": "integer", "description": "总集数"},
					"deliveredEpisodes": map[string]any{"type": "integer", "description": "已交付集数"},
					"stage":             map[string]any{"type": "string", "description": "pending | roughcut | review | completed"},
					"overdueOnly":       map[string]any{"type": "boolean", "description": "是否仅看超期剧集"},
				},
			},
			Execute: s.execDramaRegistry,
		},

		// 10. review-workspace: 审片工作台
		{
			Name:           "review_workspace_manage",
			Title:          "逐帧审片工作台与本地成片目录流式审阅",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"review-workspace"},
			Description:    "加载本机审片视频文件夹、创建逐帧批注审片会话、查看待返修审片记录或唤醒原生 LibVLC 审片播放器。",
			ExamplePrompts: []string{
				"打开审片工作台并加载 D:\\待审成片\\第1-10集",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":       map[string]any{"type": "string", "description": "scan_folder | create_session | list_sessions"},
					"folderPath":   map[string]any{"type": "string", "description": "本地审片文件夹路径"},
					"videoPath":    map[string]any{"type": "string", "description": "单个审片视频路径"},
					"dramaTitle":   map[string]any{"type": "string", "description": "剧名"},
					"episodeLabel": map[string]any{"type": "string", "description": "集数标签，如 EP01"},
				},
			},
			Execute: s.execReviewWorkspace,
		},

		// 10b. review-import-to-timeline: 审片批注一键导入时间轴
		{
			Name:           "review_import_to_timeline",
			Title:          "审片批注一键导入时间轴",
			Category:       "workspace_studio",
			WorkflowGroup:  "review_ops",
			Featured:       true,
			CatalogToolIDs: []string{"review-workspace", "huahua-edit"},
			Description:    "将审片工作台会话中的逐帧批注、时间码与画面标记点坐标一键导入花花剪辑时间轴打点或直接注入剪映草稿修改轨道。",
			ExamplePrompts: []string{
				"把最新的审片批注一键导入花花剪辑时间轴",
				"将当前审片修改意见导入到剪映草稿 D:\\Drafts\\第1集精剪",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sessionId": map[string]any{"type": "string", "description": "审片会话 ID（留空则自动选取最近一条带批注的审片会话）"},
					"target":    map[string]any{"type": "string", "description": "huahua_edit（花花剪辑时间轴，默认）| jianying_draft（剪映草稿修改轨）"},
					"draftDir":  map[string]any{"type": "string", "description": "可选：目标为 jianying_draft 时指定已有剪映草稿目录"},
					"projectId": map[string]any{"type": "string", "description": "可选：目标为 huahua_edit 时指定已有剪辑工程 ID"},
				},
			},
			Execute: s.execReviewImportToTimeline,
		},

		// 11. cost-ledger: 剧集费用核算
		{
			Name:           "cost_ledger_manage",
			Title:          "剧集成本核算与本地文件夹时长自动扫描计费",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"cost-ledger"},
			Description:    "汇总查询剧集生视频/配音/算力成本台账、直接扫描本地视频文件夹按每秒单价自动核算全剧集费用，或登记单笔成本明细。",
			ExamplePrompts: []string{
				"扫描 D:\\成片\\风雪长歌 文件夹自动核算剧集视频时长与制作成本",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":      map[string]any{"type": "string", "description": "list | scan_folder | add_entry"},
					"folderPath":  map[string]any{"type": "string", "description": "要扫描核算时长的成片目录"},
					"projectName": map[string]any{"type": "string", "description": "剧集名称"},
					"unitRate":    map[string]any{"type": "number", "description": "每秒单价（默认 0.28 元/秒）"},
					"amount":      map[string]any{"type": "number", "description": "手工记账金额"},
					"category":    map[string]any{"type": "string", "description": "video | compute | tts | labor"},
				},
			},
			Execute: s.execCostLedger,
		},

		// 12. bug-feedback: Bug反馈与回执中心
		{
			Name:           "bug_feedback_submit",
			Title:          "问题反馈提交与处理回执查询",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"bug-feedback"},
			Description:    "查看历史问题反馈及管理员处理回执，或一键提交带环境诊断的问题反馈单。",
			ExamplePrompts: []string{
				"帮我提交一条问题反馈：导出第 8 集草稿时提示磁盘空间不足",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "list | submit"},
					"title":  map[string]any{"type": "string", "description": "问题标题"},
					"module": map[string]any{"type": "string", "description": "所属模块名称"},
					"steps":  map[string]any{"type": "string", "description": "复现步骤或详细说明"},
				},
			},
			Execute: s.execBugFeedback,
		},

		// 13. nas-files: NAS 与共享文件中心
		{
			Name:           "nas_files_manage",
			Title:          "企业双活 NAS 与共享文件中心浏览及新建目录",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"nas-files"},
			Description:    "探测主备双活 SMB NAS 在线状态、浏览团队共享目录文件列表、创建交接文件夹或唤起原生 NAS 远程窗口。",
			ExamplePrompts: []string{
				"查看 NAS 共享文件根目录和主备服务器状态",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":     map[string]any{"type": "string", "description": "list | probe | mkdir | open_remote"},
					"relDir":     map[string]any{"type": "string", "description": "相对目录路径"},
					"openNative": map[string]any{"type": "boolean", "description": "是否打开原生 NAS 远程窗口"},
				},
			},
			Execute: s.execNASFiles,
		},

		// 14. overseas-drama-ranking: 短剧热力与海外剧榜单分析
		{
			Name:           "drama_intel_and_overseas_ranking",
			Title:          "剧查查热力大盘、爆款音乐榜与海外剧四维 BI 选品",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"overseas-drama-ranking"},
			Description:    "查询国内/红果/海外短剧热力榜、爆款 BGM 音乐榜及海外短剧平台（ReelShort/DramaBox等）四维选品分析报告。",
			ExamplePrompts: []string{
				"查一下今天最新的短剧热力榜和爆款音乐榜前十名",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"view":     map[string]any{"type": "string", "description": "dashboard | charts | music | overseas_bi"},
					"market":   map[string]any{"type": "string", "description": "all | domestic | overseas"},
					"platform": map[string]any{"type": "string", "description": "可选：海外平台过滤，如 ReelShort"},
				},
			},
			Execute: s.execDramaIntelAndOverseas,
		},

		// 15. skill-hub: Skill 技能库与流程规范
		{
			Name:           "skill_hub_manage",
			Title:          "Skill 创作技能中心检索、创建与一键导入画布",
			Category:       "workspace_studio",
			CatalogToolIDs: []string{"skill-hub"},
			Description:    "搜索团队 Skill 技能与标准制作 SOP、创建新技能，或将技能工作流节点图一键导入影策多人协作画布。",
			ExamplePrompts: []string{
				"搜索 Skill 技能库里的分镜或打戏工作流",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":   map[string]any{"type": "string", "description": "list | create | import_canvas"},
					"query":    map[string]any{"type": "string", "description": "搜索关键词"},
					"category": map[string]any{"type": "string", "description": "技能分类"},
					"skillId":  map[string]any{"type": "string", "description": "技能 ID（导入画布时使用）"},
					"roomId":   map[string]any{"type": "string", "description": "目标影策画布房间 ID"},
					"name":     map[string]any{"type": "string", "description": "新建技能名称"},
					"prompt":   map[string]any{"type": "string", "description": "新建技能提示词模板"},
				},
			},
			Execute: s.execSkillHub,
		},

		// ====================================================================
		// 生态与管理 (4 tools) + 全局导航器
		// ====================================================================

		// 16. desktop-pet: 花花桌宠 & 鲸鱼娘
		{
			Name:           "desktop_pet_control",
			Title:          "469款桌面宠物形象切换、动作互动与缩放置顶控制",
			Category:       "ecosystem_system",
			CatalogToolIDs: []string{"desktop-pet"},
			Description:    "控制当前桌面宠物自身：在 469 款开源精灵角色中按名字搜索切换形象（如花花小猫、柯基、小水獭、鲸鱼娘）、切换动作（待机/巡逻走路/挥手/跳跃/专注陪剪）、调整像素大小、开关置顶或显示隐藏。",
			ExamplePrompts: []string{
				"把桌宠换成元气柯基并开启桌面巡逻走路",
				"桌宠跳个舞，放大到 260 像素",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"characterQuery": map[string]any{"type": "string", "description": "角色名称关键词或 ID，如 柯基、水獭、花花、鲸鱼娘"},
					"action":         map[string]any{"type": "string", "description": "idle | walk | wave | jump | focus"},
					"sizePx":         map[string]any{"type": "integer", "description": "尺寸 120~360"},
					"enabled":        map[string]any{"type": "boolean", "description": "显示或隐藏桌宠"},
					"topMost":        map[string]any{"type": "boolean", "description": "是否始终置顶"},
				},
			},
			Execute: s.execDesktopPetControl,
		},

		// 17. entertainment-suite: 游戏大厅 / 花花影视 / Piik共享
		{
			Name:           "entertainment_suite_control",
			Title:          "放松娱乐套件（花花影视 / 街机红白机 / 斗地主 / Piik 局域网共享）",
			Category:       "ecosystem_system",
			CatalogToolIDs: []string{"entertainment-suite"},
			Description:    "启动独立花花影视、打开街机与 517 款红白机游戏大厅、创建斗地主/大富翁房间，或开启/关闭 Piik 局域网屏幕共享。",
			ExamplePrompts: []string{
				"打开花花影视",
				"启动 Piik 局域网屏幕共享",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": map[string]any{"type": "string", "description": "film | arcade | fc | doudizhu | monopoly | piik_start | piik_stop | leaderboard"},
					"title":  map[string]any{"type": "string", "description": "可选：创建游戏或共享房间标题"},
				},
			},
			Execute: s.execEntertainmentSuite,
		},

		// 18. usage-guide: 新电脑使用教程
		{
			Name:           "usage_guide_query",
			Title:          "全功能使用教程与新电脑开箱配置指引",
			Category:       "ecosystem_system",
			CatalogToolIDs: []string{"usage-guide"},
			Description:    "解答花花工具箱全模块操作方法、新电脑环境配置、一机一码激活、831 插件登录、剪映草稿目录绑定等问题并定位到对应教程章节。",
			ExamplePrompts: []string{
				"新电脑怎么配置剪映草稿路径和 831 助手？",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"topic": map[string]any{"type": "string", "description": "咨询的功能主题或问题关键词"},
				},
			},
			Execute: s.execUsageGuide,
		},

		// 19. admin-settings: 管理员后台 & 环境设置
		{
			Name:           "system_and_runtime_manage",
			Title:          "运行库自检、主题外观切换、在线更新与系统设置",
			Category:       "ecosystem_system",
			CatalogToolIDs: []string{"admin-settings"},
			Description:    "扫描本机运行库状态（FFmpeg/Whisper/VAD/VSR/TTS/Photoshop）、切换工作台五套经典主题（暖阳黄/护眼绿/雾灰/淡雅紫/夜间黑）、检查客户端版本更新或查看 AI 渠道列表。",
			ExamplePrompts: []string{
				"检查本机 FFmpeg、TTS 和剪辑运行库安装状态",
				"把界面主题切换成夜间黑模式",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "runtime_status | set_theme | check_update | list_ai_channels | open_admin"},
					"theme":  map[string]any{"type": "string", "description": "dark | warm | green | slate | purple"},
				},
			},
			Execute: s.execSystemAndRuntime,
		},

		// 20. Universal Workspace Navigator & File Locator
		{
			Name:           "navigate_workspace_tool",
			Title:          "快速打开/独立弹出任意工具箱模块或定位本地目录",
			Category:       "ecosystem_system",
			CatalogToolIDs: []string{},
			Description:    "按名称或工具 ID 直接在前台或独立窗口打开花花工具箱任意模块，或在系统资源管理器中打开指定输出文件夹。",
			ExamplePrompts: []string{
				"在新窗口打开无限画布",
				"在资源管理器打开 D:\\成片输出",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"toolId":       map[string]any{"type": "string", "description": "目标工具 ID 或工具中文名"},
					"detached":     map[string]any{"type": "boolean", "description": "是否以独立系统窗口弹出"},
					"explorerPath": map[string]any{"type": "string", "description": "可选：在资源管理器中定位该路径"},
				},
			},
			Execute: s.execNavigateTool,
		},
	}
}

func (s *Service) execHomeOverview(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	act := strings.ToLower(strArg(args, "action"))

	switch act {
	case "pause_salary":
		sal, err := s.deps.Studio.ToggleSalaryPause(stAct, stAct.UserID)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "home",
			Summary:       fmt.Sprintf("已切换秒薪计时状态（%s，今日累计 ¥%.2f）", sal.StatusLabel, sal.EarnedToday),
			Data:          sal,
		}, nil
	case "set_salary":
		monthly := floatArg(args, 10000, "monthlySalary", "salary")
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/studio/salary", map[string]any{
			"monthlySalary": monthly,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "home",
			Summary:       fmt.Sprintf("已更新月薪基准为 ¥%.0f", monthly),
			Data:          resp,
		}, nil
	case "set_leave_reminder":
		rawTime := strArg(args, "leaveTime", "time")
		endMin := 18*60 + 30
		if parts := strings.Split(rawTime, ":"); len(parts) == 2 {
			var h, m int
			_, _ = fmt.Sscanf(rawTime, "%d:%d", &h, &m)
			if h >= 0 && h < 24 && m >= 0 && m < 60 {
				endMin = h*60 + m
			}
		}
		cfg, err := s.deps.Studio.UpdateLeaveReminderConfig(stAct, studio.LeaveReminderConfig{
			UserID:        stAct.UserID,
			Enabled:       true,
			EndMinute:     endMin,
			LeadMinutes:   5,
			SoundEnabled:  true,
			SnoozeMinutes: 10,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "home",
			Summary:       fmt.Sprintf("已开启每日 %02d:%02d 下班温馨提醒（提前 %d 分钟响铃）", endMin/60, endMin%60, cfg.LeadMinutes),
			Data:          cfg,
		}, nil
	case "toggle_favorite":
		favs, err := s.deps.Studio.ToggleFavoriteTool(stAct, stAct.UserID, strArg(args, "favoriteToolId", "toolId"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "home",
			Summary:       fmt.Sprintf("已更新我的常用工具列表（共 %d 项）", len(favs)),
			Data:          map[string]any{"favorites": favs},
		}, nil
	default:
		sal, favs, err := s.deps.Studio.GetHomeState(stAct, stAct.UserID)
		if err != nil {
			return nil, err
		}
		leaveCfg, _ := s.deps.Studio.GetLeaveReminderConfig(stAct, stAct.UserID)
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "home",
			Summary:       fmt.Sprintf("今日实时已赚秒薪 ¥%.2f，收藏常用工具 %d 个", sal.EarnedToday, len(favs)),
			Data: map[string]any{
				"salary":        sal,
				"favorites":     favs,
				"leaveReminder": leaveCfg,
			},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "home"},
			},
		}, nil
	}
}

func (s *Service) execMembershipManage(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	act := strings.ToLower(strArg(args, "action"))
	if act == "issue_lease" {
		_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/membership/lease", nil)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "membership-center",
			Summary:       "已签发 Ed25519 数字签名离线会员权益租约",
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "membership-center"},
			},
		}, nil
	}
	_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/membership/state", nil)
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "membership-center",
		Summary:       "已获取当前账号会员等级与双桶积分账本状态",
		Data:          resp,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "membership-center"},
		},
	}, nil
}

func (s *Service) execRechargeAndRedeem(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	code := strArg(args, "code", "redeemCode")
	if code != "" || strings.EqualFold(strArg(args, "action"), "redeem") {
		if code == "" {
			return nil, errors.New("请提供需要兑换的卡密代码 code")
		}
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/membership/redeem", map[string]any{"code": code})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "recharge-center",
			Summary:       fmt.Sprintf("卡密 %s 兑换成功！", code),
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "recharge-center"},
			},
		}, nil
	}
	_, resp, _ := s.DispatchInternal(ctx, actor, "GET", "/api/v1/payment/providers", nil)
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "recharge-center",
		Summary:       "已查询可用支付渠道并打开充值与卡密兑换中心",
		Data:          resp,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "recharge-center"},
		},
	}, nil
}

func (s *Service) execCollabCanvas(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	act := strings.ToLower(strArg(args, "action"))
	if act == "" {
		if strArg(args, "prompt") != "" {
			act = "generate_task"
		} else if strArg(args, "name") != "" {
			act = "create_room"
		} else {
			act = "list_rooms"
		}
	}

	switch act {
	case "create_room":
		name := strArg(args, "name", "title")
		if name == "" {
			name = "花花智能体协作画布"
		}
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/collab/rooms", map[string]any{"name": name})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "yingce-collab-canvas",
			Summary:       fmt.Sprintf("已创建影策多人实时协作画布房间「%s」", name),
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "yingce-collab-canvas"},
			},
		}, nil
	case "generate_task":
		kind := strArg(args, "kind")
		if kind == "" {
			kind = "storyboard"
		}
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/yingce/tasks/generate", map[string]any{
			"kind":   kind,
			"prompt": strArg(args, "prompt", "text"),
			"roomId": strArg(args, "roomId"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "yingce-collab-canvas",
			Summary:       fmt.Sprintf("已在影策网关提交 %s 多模态生成任务", kind),
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "yingce-collab-canvas"},
			},
		}, nil
	default:
		_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/collab/rooms", nil)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "yingce-collab-canvas",
			Summary:       "已查询影策多人协作无限画布房间列表并打开画布",
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "yingce-collab-canvas"},
			},
		}, nil
	}
}

func (s *Service) execTeamChat(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	act := strings.ToLower(strArg(args, "action"))
	content := strArg(args, "content", "message", "text")
	chID := strArg(args, "channelId")
	if chID == "" {
		chID = "group:all"
	}
	if act == "" {
		if content != "" {
			act = "send"
		} else if strArg(args, "query") != "" {
			act = "search"
		} else {
			act = "list_channels"
		}
	}

	var cmds []ClientCommand
	if boolArg(args, false, "standalone") || act == "open_standalone" {
		cmds = append(cmds, ClientCommand{
			Type:   "native_bridge",
			Target: "open_standalone_chat",
			Params: map[string]any{"channelId": chID},
		})
	} else {
		cmds = append(cmds, ClientCommand{Type: "open_tool", ToolID: "team-chat"})
	}

	switch act {
	case "send":
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/chat/messages", map[string]any{
			"channelId": chID,
			"content":   content,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:             true,
			CatalogToolID:  "team-chat",
			Summary:        fmt.Sprintf("已向频道 %s 发送消息：%s", chID, content),
			Data:           resp,
			ClientCommands: cmds,
		}, nil
	case "search":
		q := strArg(args, "query")
		_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/chat/search?q="+q, nil)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:             true,
			CatalogToolID:  "team-chat",
			Summary:        fmt.Sprintf("已检索聊天记录关键词「%s」", q),
			Data:           resp,
			ClientCommands: cmds,
		}, nil
	default:
		_, resp, _ := s.DispatchInternal(ctx, actor, "GET", "/api/v1/chat/channels", nil)
		return &ToolExecutionOutput{
			OK:             true,
			CatalogToolID:  "team-chat",
			Summary:        "已加载即时聊天频道与联系人列表",
			Data:           resp,
			ClientCommands: cmds,
		}, nil
	}
}

func (s *Service) execMemoManage(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	act := strings.ToLower(strArg(args, "action"))
	content := strArg(args, "content", "text", "body")
	title := strArg(args, "title")
	if act == "" {
		if content != "" || title != "" {
			act = "save"
		} else {
			act = "list"
		}
	}

	switch act {
	case "save":
		if title == "" {
			r := []rune(content)
			if len(r) > 18 {
				title = string(r[:18]) + "…"
			} else if len(r) > 0 {
				title = string(r)
			} else {
				title = "桌宠速记备忘"
			}
		}
		memo, err := s.deps.Studio.SaveMemo(stAct, studio.SaveMemoRequest{
			ID:      strArg(args, "memoId", "id"),
			Title:   title,
			Content: content,
			Tags:    strSliceArg(args, "tags"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "personal-memo",
			Summary:       fmt.Sprintf("已保存备忘录「%s」", memo.Title),
			Data:          memo,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "personal-memo"},
			},
		}, nil
	case "delete":
		memo, err := s.deps.Studio.SoftDeleteMemo(stAct, strArg(args, "memoId", "id"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "personal-memo",
			Summary:       fmt.Sprintf("已将备忘录「%s」移入回收站", memo.Title),
			Data:          memo,
		}, nil
	case "restore":
		memo, err := s.deps.Studio.RestoreMemo(stAct, strArg(args, "memoId", "id"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "personal-memo",
			Summary:       fmt.Sprintf("已从回收站恢复备忘录「%s」", memo.Title),
			Data:          memo,
		}, nil
	default:
		q := strArg(args, "query", "keyword")
		memos := s.deps.Studio.ListMemos(stAct, "", "", q)
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "personal-memo",
			Summary:       fmt.Sprintf("共查询到 %d 条备忘录笔记", len(memos)),
			Data:          map[string]any{"memos": memos},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "personal-memo"},
			},
		}, nil
	}
}

func (s *Service) execDramaMetrics(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	act := strings.ToLower(strArg(args, "action"))
	shareURL := strArg(args, "shareUrl", "url")
	if act == "fetch_hongguo" || shareURL != "" {
		res, entry, err := s.deps.Studio.Reports(actor.UserID).FetchHongguoMetrics(ctx, studio.HongguoFetchRequest{
			Title:        strArg(args, "title"),
			ShareURL:     shareURL,
			SaveSnapshot: true,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "drama-metrics",
			Summary:       fmt.Sprintf("已抓取红果短剧「%s」实时数据并写入日报台账", res.Title),
			Data:          map[string]any{"fetched": res, "entry": entry},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "drama-metrics"},
			},
		}, nil
	}
	if act == "record_snapshot" || (strArg(args, "title") != "" && (args["favorites"] != nil || args["heat"] != nil)) {
		fav := int64(intArg(args, 0, "favorites"))
		heat := int64(intArg(args, 0, "heat"))
		entry, _, err := s.deps.Studio.Reports(actor.UserID).RecordDramaSnapshot(studio.RecordDramaSnapshotInput{
			Title:                  strArg(args, "title"),
			Season:                 1,
			Date:                   time.Now().Format("2006-01-02"),
			Favorites:              &fav,
			Heat:                   &heat,
			MissingReservationZero: true,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "drama-metrics",
			Summary:       fmt.Sprintf("已登记剧集《%s》数据日报快照", entry.Title),
			Data:          entry,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "drama-metrics"},
			},
		}, nil
	}

	items := s.deps.Studio.Reports(actor.UserID).ListDramaMetrics("", true)
	alerts := s.deps.Studio.Reports(actor.UserID).ListDramaRenewalAlerts(time.Now(), 30)
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "drama-metrics",
		Summary:       fmt.Sprintf("当前追踪剧集 %d 部，30 天内版权续期预警 %d 项", len(items), len(alerts)),
		Data:          map[string]any{"dramas": items, "renewalAlerts": alerts},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "drama-metrics"},
		},
	}, nil
}

func (s *Service) execDailyWork(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	today := time.Now().Format("2006-01-02")
	act := strings.ToLower(strArg(args, "action"))
	title := strArg(args, "title", "task")
	if act == "" {
		if title != "" {
			act = "add"
		} else {
			act = "list"
		}
	}

	switch act {
	case "add":
		phase := strings.ToUpper(strArg(args, "phase"))
		if phase != "PM" {
			phase = "AM"
		}
		task, err := s.deps.Studio.UpsertDailyTask(stAct, studio.UpsertDailyTaskRequest{
			Date:         today,
			AssigneeID:   stAct.UserID,
			AssigneeName: stAct.DisplayName,
			Title:        title,
			Detail:       strArg(args, "detail"),
			DramaName:    strArg(args, "dramaName"),
			Priority:     "normal",
			Phase:        phase,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "daily-work",
			Summary:       fmt.Sprintf("已添加今日(%s)工作任务：「%s」", phase, task.Title),
			Data:          task,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "daily-work"},
			},
		}, nil
	case "update_stage":
		stage := strArg(args, "stage")
		if stage == "" {
			stage = "done"
		}
		task, err := s.deps.Studio.RecordDailyStage(stAct, strArg(args, "taskId"), stage, strArg(args, "detail", "note"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "daily-work",
			Summary:       fmt.Sprintf("已将任务「%s」状态更新为 %s", task.Title, stage),
			Data:          task,
		}, nil
	case "submit_receipt":
		rec, err := s.deps.Studio.SubmitDailyReceipt(stAct, today, "PM", strArg(args, "detail", "title"), strArg(args, "episodes"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "daily-work",
			Summary:       "已提交今日工作产出回执",
			Data:          rec,
		}, nil
	default:
		tasks, err := s.deps.Studio.ListDailyWork(stAct, today, "")
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "daily-work",
			Summary:       fmt.Sprintf("今日（%s）共有 %d 项工作排期任务", today, len(tasks)),
			Data:          map[string]any{"date": today, "tasks": tasks},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "daily-work"},
			},
		}, nil
	}
}

func (s *Service) execDramaRegistry(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	title := strArg(args, "title")
	if strings.EqualFold(strArg(args, "action"), "upsert") || title != "" {
		stage := strArg(args, "stage")
		if stage == "" {
			stage = "roughcut"
		}
		item, err := s.deps.Studio.UpsertDramaRegistry(stAct, studio.DramaRegistryItem{
			Title:             title,
			Season:            1,
			TotalEpisodes:     intArg(args, 60, "totalEpisodes"),
			DeliveredEpisodes: intArg(args, 0, "deliveredEpisodes"),
			Stage:             stage,
			Notes:             strArg(args, "notes"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "drama-registry",
			Summary:       fmt.Sprintf("已登记/更新剧集台账《%s》（进度 %d/%d 集）", item.Title, item.DeliveredEpisodes, item.TotalEpisodes),
			Data:          item,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "drama-registry"},
			},
		}, nil
	}
	items := s.deps.Studio.Reports(actor.UserID).ListDramaRegistry(strArg(args, "stage"), boolArg(args, false, "overdueOnly"))
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "drama-registry",
		Summary:       fmt.Sprintf("剧集协作台账共收录 %d 部在制/完结剧集", len(items)),
		Data:          map[string]any{"items": items},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "drama-registry"},
		},
	}, nil
}

func (s *Service) execReviewWorkspace(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	folder := strArg(args, "folderPath", "path")
	vid := strArg(args, "videoPath")

	if folder != "" {
		cleanDir, items, err := s.deps.Studio.ScanLocalReviewFolder(stAct, folder)
		if err != nil {
			// Check if single file was passed
			if vid == "" {
				vid = folder
			}
		} else {
			return &ToolExecutionOutput{
				OK:            true,
				CatalogToolID: "review-workspace",
				Summary:       fmt.Sprintf("已加载本地审片目录 %s（共 %d 个视频可供逐帧批注审阅）", cleanDir, len(items)),
				Data:          map[string]any{"folder": cleanDir, "videos": items},
				ClientCommands: []ClientCommand{
					{Type: "open_tool", ToolID: "review-workspace"},
					{Type: "native_bridge", Target: "review_player_load_folder", Params: map[string]any{"folderPath": cleanDir}},
				},
			}, nil
		}
	}
	if vid != "" {
		sess, err := s.deps.Studio.CreateReviewSession(stAct, strArg(args, "dramaTitle", "title"), strArg(args, "episodeLabel"), vid, 30)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "review-workspace",
			Summary:       fmt.Sprintf("已创建逐帧审片会话「%s」（ID: %s）", sess.DramaTitle, sess.ID),
			Data:          sess,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "review-workspace"},
			},
		}, nil
	}

	sessions := s.deps.Studio.ListReviewSessions(stAct)
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "review-workspace",
		Summary:       fmt.Sprintf("当前共有 %d 个审片工作台会话", len(sessions)),
		Data:          map[string]any{"sessions": sessions},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "review-workspace"},
		},
	}, nil
}

func (s *Service) execReviewImportToTimeline(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("审片工作台服务未初始化")
	}
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	sessionID := strArg(args, "sessionId", "reviewSessionId", "id")
	if sessionID == "" {
		sessions := s.deps.Studio.ListReviewSessions(stAct)
		for _, sess := range sessions {
			if sess != nil && len(sess.Annotations) > 0 {
				sessionID = sess.ID
				break
			}
		}
		if sessionID == "" && len(sessions) > 0 && sessions[0] != nil {
			sessionID = sessions[0].ID
		}
	}
	if sessionID == "" {
		return nil, errors.New("当前没有可导入的审片会话，请先在审片工作台创建审片会话并添加批注")
	}

	target := strings.ToLower(strArg(args, "target", "mode"))
	if target == "" {
		if strArg(args, "draftDir") != "" {
			target = "jianying_draft"
		} else {
			target = "huahua_edit"
		}
	}

	res, err := s.deps.Studio.ExportReviewToTimeline(ctx, stAct, s.deps.Editing, studio.ExportReviewTimelineRequest{
		SessionID: sessionID,
		Target:    target,
		DraftDir:  strArg(args, "draftDir", "path"),
		ProjectID: strArg(args, "projectId"),
	})
	if err != nil {
		return nil, err
	}

	var outPaths []string
	openToolID := "huahua-edit"
	openParams := map[string]any{}
	if res.ProjectID != "" {
		openParams["projectId"] = res.ProjectID
	}
	if res.DraftDir != "" {
		outPaths = append(outPaths, res.DraftDir)
		openToolID = "jianying-draft-library"
	}

	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: openToolID,
		Summary:       res.Message,
		OutputPaths:   outPaths,
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "studio.reviewTimelineExport", Payload: res},
			{Type: "open_tool", ToolID: openToolID, Params: openParams},
		},
	}, nil
}

func (s *Service) execCostLedger(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	folder := strArg(args, "folderPath", "path")
	if folder != "" || strings.EqualFold(strArg(args, "action"), "scan_folder") {
		if folder == "" {
			return nil, errors.New("请提供需要核算成本的视频文件夹路径 folderPath")
		}
		res, err := s.deps.Studio.ScanLocalCostFolder(ctx, stAct, studio.CostFolderScanRequest{
			FolderPath:  folder,
			ProjectName: strArg(args, "projectName", "title"),
			UnitRate:    floatArg(args, 0.28, "unitRate"),
			Date:        time.Now().Format("2006-01-02"),
			Commit:      true,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "cost-ledger",
			Summary:       fmt.Sprintf("已扫描目录并写入成本核算台账（共 %d 个剧集文件，总计 ¥%.2f）", len(res.Episodes), res.TotalAmount),
			Data:          res,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "cost-ledger"},
			},
		}, nil
	}
	if strings.EqualFold(strArg(args, "action"), "add_entry") || args["amount"] != nil {
		entry, err := s.deps.Studio.UpsertCostEntry(stAct, studio.CostLedgerEntry{
			ProjectName:   strArg(args, "projectName", "title"),
			Category:      strArg(args, "category"),
			Amount:        floatArg(args, 0, "amount"),
			Description:   strArg(args, "description"),
			GeneratedDate: time.Now().Format("2006-01-02"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "cost-ledger",
			Summary:       fmt.Sprintf("已登记成本条目「%s」¥%.2f", entry.ProjectName, entry.Amount),
			Data:          entry,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "cost-ledger"},
			},
		}, nil
	}

	entries, groups, summary := s.deps.Studio.ListCostLedger("", "", "")
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "cost-ledger",
		Summary:       fmt.Sprintf("费用核算台账共 %d 条明细记录", len(entries)),
		Data:          map[string]any{"entries": entries, "groups": groups, "summary": summary},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "cost-ledger"},
		},
	}, nil
}

func (s *Service) execBugFeedback(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	title := strArg(args, "title")
	if strings.EqualFold(strArg(args, "action"), "submit") || title != "" {
		if title == "" {
			title = "桌宠助手代提交问题反馈"
		}
		rep, err := s.deps.Studio.SubmitBugReport(stAct, studio.SubmitBugReportInput{
			Title:       title,
			Module:      strArg(args, "module"),
			Steps:       strArg(args, "steps", "content"),
			DiagSummary: "Submitted via Huahua Desktop Pet AI Agent (" + s.mode + ")",
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "bug-feedback",
			Summary:       fmt.Sprintf("已提交问题反馈「%s」（工单号: %s）", rep.Title, rep.ID),
			Data:          rep,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "bug-feedback"},
			},
		}, nil
	}
	reports, unread, err := s.deps.Studio.ListBugReports(stAct)
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "bug-feedback",
		Summary:       fmt.Sprintf("共有 %d 条反馈工单（%d 条未读处理回执）", len(reports), len(unread)),
		Data:          map[string]any{"reports": reports, "unreadReplies": unread},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "bug-feedback"},
		},
	}, nil
}

func (s *Service) execNASFiles(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Studio == nil {
		return nil, errors.New("工作台服务未初始化")
	}
	stAct := s.toStudioActor(actor)
	act := strings.ToLower(strArg(args, "action"))
	relDir := strArg(args, "relDir", "path")

	if act == "open_remote" || boolArg(args, false, "openNative") {
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "nas-files",
			Summary:       "已请求唤起企业 NAS 远程访问门户窗口",
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "nas-files"},
				{Type: "native_bridge", Target: "open_nas_remote"},
			},
		}, nil
	}
	if act == "mkdir" && relDir != "" {
		created, err := s.deps.Studio.MakeNASDir(stAct, relDir)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "nas-files",
			Summary:       "已在共享文件中心创建目录: " + created,
			Data:          map[string]any{"createdDir": created},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "nas-files"},
			},
		}, nil
	}
	if act == "probe" {
		status := s.deps.Studio.ProbeDualActiveNAS("", 1500*time.Millisecond)
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "nas-files",
			Summary:       "已完成主备双活 SMB NAS 在线连通性探测",
			Data:          status,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "nas-files"},
			},
		}, nil
	}

	files, curRel, cfg, err := s.deps.Studio.ListNASFiles(relDir)
	if err != nil {
		return nil, err
	}
	mounts := s.deps.Studio.ListNASMounts()
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "nas-files",
		Summary:       fmt.Sprintf("已列出 NAS 共享目录「/%s」（共 %d 个文件/文件夹，%d 个挂载源）", curRel, len(files), len(mounts)),
		Data:          map[string]any{"files": files, "currentDir": curRel, "mounts": mounts, "config": cfg},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "nas-files"},
		},
	}, nil
}

func (s *Service) execDramaIntelAndOverseas(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	view := strings.ToLower(strArg(args, "view"))
	market := strArg(args, "market")
	if market == "" {
		market = "all"
	}
	if view == "overseas_bi" || strArg(args, "platform") != "" {
		_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/overseas-ranking/analytics", nil)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "overseas-drama-ranking",
			Summary:       "已生成海外短剧四维 BI 选品热力分析报告",
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "overseas-drama-ranking"},
			},
		}, nil
	}
	if view == "music" {
		_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/drama-intel/music?market="+market, nil)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "overseas-drama-ranking",
			Summary:       "已获取最新短剧爆款音乐榜数据",
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "overseas-drama-ranking"},
			},
		}, nil
	}
	_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/drama-intel/dashboard?market="+market, nil)
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "overseas-drama-ranking",
		Summary:       "已获取剧查查短剧热力大盘与趋势风向报告",
		Data:          resp,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "overseas-drama-ranking"},
		},
	}, nil
}

func (s *Service) execSkillHub(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	act := strings.ToLower(strArg(args, "action"))
	if act == "import_canvas" || (strArg(args, "skillId") != "" && strArg(args, "roomId") != "") {
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/skills/import-canvas", map[string]any{
			"skillId": strArg(args, "skillId"),
			"roomId":  strArg(args, "roomId"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "skill-hub",
			Summary:       "已将该 Skill 拓扑工作流一键导入影策协作画布",
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "yingce-collab-canvas"},
			},
		}, nil
	}
	if act == "create" || strArg(args, "name") != "" {
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/skills", map[string]any{
			"name":           strArg(args, "name"),
			"category":       strArg(args, "category"),
			"purpose":        strArg(args, "purpose", "prompt"),
			"promptTemplate": strArg(args, "prompt"),
			"kind":           "skill",
			"visibility":     "team",
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "skill-hub",
			Summary:       fmt.Sprintf("已在 Skill 技能库创建新技能「%s」", strArg(args, "name")),
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "skill-hub"},
			},
		}, nil
	}

	q := strArg(args, "query", "keyword")
	_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/skills?q="+q, nil)
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "skill-hub",
		Summary:       "已检索 Skill 创作技能与流程规范库",
		Data:          resp,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "skill-hub"},
		},
	}, nil
}

func (s *Service) execDesktopPetControl(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Ecosystem == nil {
		return nil, errors.New("生态服务未初始化")
	}
	ecoAct := s.toEcoActor(actor)
	var patch ecosystem.UpdatePetRequest

	if args["enabled"] != nil {
		en := boolArg(args, true, "enabled")
		patch.Enabled = &en
	} else {
		en := true
		patch.Enabled = &en
	}
	if args["topMost"] != nil {
		tm := boolArg(args, true, "topMost")
		patch.TopMost = &tm
	}
	if sz := intArg(args, 0, "sizePx", "size"); sz > 0 {
		patch.SizePx = &sz
	}
	if act := strArg(args, "action"); act != "" {
		patch.Action = act
	}

	if q := strArg(args, "characterQuery", "characterId", "character"); q != "" {
		// Builtin friendly aliases
		low := strings.ToLower(q)
		switch {
		case strings.Contains(low, "花花") || strings.Contains(low, "金渐层") || strings.Contains(low, "小猫") || low == "huahua-kitten":
			patch.CharacterID = "huahua-kitten"
		case strings.Contains(low, "鲸鱼"):
			patch.CharacterID = "whale-musume"
		case strings.Contains(low, "柯基") || strings.Contains(low, "corgi"):
			patch.CharacterID = "corgi-companion--cxian0928-afk"
		case strings.Contains(low, "水獭") || strings.Contains(low, "otter"):
			patch.CharacterID = "desk-otter--zihualiu1997"
		default:
			lib := s.deps.Ecosystem.ListPetLibrary(q, "", false, 0, 5)
			if len(lib.Characters) > 0 {
				patch.CharacterID = lib.Characters[0].ID
			}
		}
	}

	updated, err := s.deps.Ecosystem.UpdatePetState(ecoAct, patch)
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "desktop-pet",
		Summary:       fmt.Sprintf("桌宠已切换为「%s」（动作: %s，尺寸: %dpx，显示=%v）", updated.CharacterName, updated.Action, updated.SizePx, updated.Enabled),
		Data:          updated,
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "pet.state", Payload: updated},
		},
	}, nil
}

func (s *Service) execEntertainmentSuite(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Ecosystem == nil {
		return nil, errors.New("生态服务未初始化")
	}
	ecoAct := s.toEcoActor(actor)
	target := strings.ToLower(strArg(args, "target", "action"))

	switch target {
	case "film", "huahua_film":
		st, _ := s.deps.Ecosystem.LaunchHuahuaFilm()
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "entertainment-suite",
			Summary:       "已唤起花花影视客户端",
			Data:          st,
			ClientCommands: []ClientCommand{
				{Type: "native_bridge", Target: "open_huahua_film"},
				{Type: "open_tool", ToolID: "entertainment-suite"},
			},
		}, nil
	case "arcade", "fc":
		cat := s.deps.Ecosystem.GetArcadeCatalog()
		bridgeTarget := "open_arcade_window"
		if target == "fc" {
			bridgeTarget = "open_fc_window"
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "entertainment-suite",
			Summary:       "已打开街机与 517 款经典红白机游戏大厅",
			Data:          cat,
			ClientCommands: []ClientCommand{
				{Type: "native_bridge", Target: bridgeTarget},
				{Type: "open_tool", ToolID: "entertainment-suite"},
			},
		}, nil
	case "doudizhu":
		room, err := s.deps.Ecosystem.CreateDdzRoom(ecoAct, strArg(args, "title"), true)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "entertainment-suite",
			Summary:       fmt.Sprintf("已创建三人斗地主房间（ID: %s）", room.ID),
			Data:          room,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "entertainment-suite"},
			},
		}, nil
	case "monopoly":
		room, err := s.deps.Ecosystem.CreateMonopolyRoom(ecoAct, strArg(args, "title"), "", true)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "entertainment-suite",
			Summary:       fmt.Sprintf("已创建大富翁桌游房间（ID: %s）", room.ID),
			Data:          room,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "entertainment-suite"},
			},
		}, nil
	case "piik_start":
		st, err := s.deps.Ecosystem.StartPiikLAN("", 0)
		if err != nil {
			// Still open Piik UI tab even if external binary isn't installed on Linux/CI
			cur := s.deps.Ecosystem.GetPiikLANStatus()
			return &ToolExecutionOutput{
				OK:            true,
				CatalogToolID: "entertainment-suite",
				Summary:       "已打开 Piik 局域网屏幕共享面板",
				Data:          cur,
				ClientCommands: []ClientCommand{
					{Type: "open_tool", ToolID: "entertainment-suite"},
				},
			}, nil
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "entertainment-suite",
			Summary:       "已开启 Piik 局域网实时屏幕共享服务",
			Data:          st,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "entertainment-suite"},
			},
		}, nil
	case "piik_stop":
		st := s.deps.Ecosystem.StopPiikLAN()
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "entertainment-suite",
			Summary:       "已停止 Piik 局域网屏幕共享服务",
			Data:          st,
		}, nil
	default:
		boards := s.deps.Ecosystem.GetLeaderboards()
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "entertainment-suite",
			Summary:       "已打开休闲娱乐大厅与排行榜",
			Data:          map[string]any{"leaderboards": boards},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "entertainment-suite"},
			},
		}, nil
	}
}

func (s *Service) execUsageGuide(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	topic := strArg(args, "topic", "query")
	guideTips := map[string]string{
		"剪辑":  "直接告诉桌宠素材文件夹路径（如「把 D:\\素材\\第1集 粗剪成 9:16 导出剪映草稿」），微内核会自动扫描音视频与字幕、创建时间线工程并生成剪映 6.0.1 草稿。",
		"831": "在「831 助手与剧本 -> 剧集下载与续点」内置双核浏览器登录一次后，Cookie 会自动加密同步到微内核，支持自动绕过虚拟网卡直连下载与失败自动续点。",
		"配音":  "在「AI 创作与音频 -> TTS 配音」可一键启动本地 Index-TTS2 (:7860) 与 VoxCPM2 (:8808)，支持 24kHz 参考音频零样本克隆与桌宠语音联动。",
		"运行库": "在「设置 -> 运行库管理」可一键扫描或关联非系统盘（D:/E:）中的 FFmpeg、Whisper VAD、VSR 去字幕及大模型 TTS 目录。",
	}
	matchedTip := "已为您打开《花花工具箱全流程图文使用教程》，涵盖一机一码授权、剪映草稿配置、831 助手、AI 画布与全套剪辑工作流自检清单。"
	for k, v := range guideTips {
		if strings.Contains(topic, k) {
			matchedTip = v
			break
		}
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "usage-guide",
		Summary:       matchedTip,
		Data:          map[string]any{"topic": topic, "guide": matchedTip},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "usage-guide"},
		},
	}, nil
}

func (s *Service) execSystemAndRuntime(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	act := strings.ToLower(strArg(args, "action"))
	theme := strings.ToLower(strArg(args, "theme"))
	if act == "" && theme != "" {
		act = "set_theme"
	}

	switch act {
	case "set_theme":
		if s.deps.Studio != nil {
			t := theme
			_, _ = s.deps.Studio.UpdateUserPreferences(s.toStudioActor(actor), studio.UpdateUserPreferencesInput{
				Theme: &t,
			})
		}
		appearance := "light"
		accent := theme
		if theme == "dark" || strings.Contains(theme, "夜") || strings.Contains(theme, "黑") {
			appearance = "dark"
			accent = "warm"
			theme = "dark"
		} else if strings.Contains(theme, "绿") {
			accent = "green"
			theme = "green"
		} else if strings.Contains(theme, "紫") {
			accent = "purple"
			theme = "purple"
		} else if strings.Contains(theme, "灰") || strings.Contains(theme, "蓝") {
			accent = "slate"
			theme = "slate"
		} else {
			accent = "warm"
			theme = "warm"
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "admin-settings",
			Summary:       fmt.Sprintf("已将工作台界面主题切换为 %s", theme),
			Data:          map[string]any{"theme": theme, "appearance": appearance, "accent": accent},
			ClientCommands: []ClientCommand{
				{Type: "set_theme", Params: map[string]any{"theme": theme, "appearance": appearance, "accent": accent}},
			},
		}, nil
	case "check_update":
		_, resp, err := s.DispatchInternal(ctx, actor, "GET", "/api/v1/updater/status", nil)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "admin-settings",
			Summary:       "已查询客户端在线更新状态",
			Data:          resp,
		}, nil
	case "list_ai_channels":
		var chs any
		if s.deps.YingceChannels != nil {
			chs = s.deps.YingceChannels.ListVisibleChannels(normalizeUserID(actor.UserID), actor.IsAdmin || s.mode == "local")
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "admin-settings",
			Summary:       "已查询可用 AI 模型渠道配置",
			Data:          map[string]any{"channels": chs},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "admin-settings"},
			},
		}, nil
	case "open_admin":
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "admin-settings",
			Summary:       "已打开管理后台与环境设置中心",
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "admin-settings"},
			},
		}, nil
	default:
		_, rtResp, _ := s.DispatchInternal(ctx, actor, "GET", "/api/v1/runtimes/status", nil)
		var editTools any
		if s.deps.Editing != nil {
			editTools = s.deps.Editing.DiscoverEditingTools()
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "admin-settings",
			Summary:       "已完成本机 FFmpeg、剪辑引擎、VAD 与大模型 TTS 运行库环境自检",
			Data:          map[string]any{"runtimes": rtResp, "editingTools": editTools},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "admin-settings"},
			},
		}, nil
	}
}

func (s *Service) execNavigateTool(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if expPath := strArg(args, "explorerPath", "openFolder"); expPath != "" {
		return &ToolExecutionOutput{
			OK:      true,
			Summary: "已在系统资源管理器定位路径: " + expPath,
			ClientCommands: []ClientCommand{
				{Type: "native_bridge", Target: "open_in_explorer", Params: map[string]any{"path": expPath, "selectFile": false}},
			},
		}, nil
	}

	rawTarget := strings.TrimSpace(strArg(args, "toolId", "tool", "name"))
	if rawTarget == "" {
		return nil, errors.New("请指定要打开的工具名称或 ID")
	}
	resolvedID := ""
	resolvedName := rawTarget
	low := strings.ToLower(rawTarget)
	for _, item := range catalog.AllTools() {
		if strings.EqualFold(item.ID, rawTarget) || strings.Contains(strings.ToLower(item.Name), low) || strings.Contains(low, strings.ToLower(item.Name)) {
			resolvedID = item.ID
			resolvedName = item.Name
			break
		}
	}
	if resolvedID == "" {
		resolvedID = rawTarget
	}

	detached := boolArg(args, false, "detached")
	var cmds []ClientCommand
	if detached {
		cmds = append(cmds, ClientCommand{
			Type:   "native_bridge",
			Target: "open_detached_tool",
			Params: map[string]any{"toolId": resolvedID, "title": resolvedName},
		})
	} else {
		cmds = append(cmds, ClientCommand{
			Type:   "open_tool",
			ToolID: resolvedID,
		})
	}
	return &ToolExecutionOutput{
		OK:             true,
		CatalogToolID:  resolvedID,
		Summary:        fmt.Sprintf("已为您打开「%s」", resolvedName),
		Data:           map[string]any{"toolId": resolvedID, "name": resolvedName, "detached": detached},
		ClientCommands: cmds,
	}, nil
}
