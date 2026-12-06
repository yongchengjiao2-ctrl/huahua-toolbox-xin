package petagent

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"huahua-toolbox/core-engine/internal/assistant831"
	"huahua-toolbox/core-engine/internal/creation"
	"huahua-toolbox/core-engine/internal/ttsruntime"
)

func (s *Service) buildCreationAnd831Tools() []AgentToolSpec {
	return []AgentToolSpec{
		// ====================================================================
		// AI 创作与配音音频 (8 tools)
		// ====================================================================

		// 1. combat-prompt: 打戏提示词
		{
			Name:           "generate_combat_prompt",
			Title:          "Seedance 2.0 专业武打动作分镜提示词生成",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"combat-prompt"},
			Description:    "根据剧情描述、武学流派（修仙剑法/太刀/咏春/八卦掌/现代搏击/枪战）与场景生成 ≤15s 连续电影级打戏分镜提示词，支持一键推送到影策协作画布。",
			ExamplePrompts: []string{
				"帮我生成一段风雪古庙双人太刀对决 15 秒打戏提示词",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"storyText":      map[string]any{"type": "string", "description": "打戏剧情或招式描述"},
					"style":          map[string]any{"type": "string", "description": "wuxia_sword | modern_mma | super_chase | gun_tactical"},
					"environment":    map[string]any{"type": "string", "description": "战斗环境，如 竹林夜雨、风雪古庙"},
					"targetTotalSec": map[string]any{"type": "integer", "description": "总时长秒数（默认 15）"},
					"pushRoomId":     map[string]any{"type": "string", "description": "可选：推送到影策无限画布房间 ID"},
				},
				"required": []string{"storyText"},
			},
			Execute: s.execGenerateCombatPrompt,
		},

		// 2. bgm-recommender: BGM 智能推荐
		{
			Name:           "recommend_bgm",
			Title:          "情绪与剧情卡点 BGM 智能推荐",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"bgm-recommender"},
			Description:    "分析剧本台词片段、情绪标签与反转节点，智能推荐匹配的背景音乐结构、搜索关键词与本地曲库曲目。",
			ExamplePrompts: []string{
				"帮我为一段都市龙王身份揭晓、全场震惊反转的剧情推荐 BGM",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scriptExcerpt": map[string]any{"type": "string", "description": "剧本片段或剧情情绪描述"},
					"moodTags":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "情绪标签，如 反转、燃向、压迫感"},
					"sceneType":     map[string]any{"type": "string", "description": "场景类型，如 身份揭晓、决战、虐心"},
				},
				"required": []string{"scriptExcerpt"},
			},
			Execute: s.execRecommendBGM,
		},

		// 3. ai-manga-assistant: AI 漫剧助手
		{
			Name:           "manga_assistant_generate",
			Title:          "AI 漫剧角色一致性资产与分镜生成",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"ai-manga-assistant"},
			Description:    "管理漫剧固定角色外观卡片，并将分镜剧本批量转换为锁定角色外貌一致性的 AI 漫剧生图/生视频提示词（支持桌面壳注入即梦/豆包/可灵）。",
			ExamplePrompts: []string{
				"用 AI 漫剧助手生成国风修仙画风的 3 个分镜提示词：男主白衣执剑立于崖顶",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":         map[string]any{"type": "string", "description": "generate | list_characters | upsert_character"},
					"shots":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "分镜描述数组"},
					"prompt":         map[string]any{"type": "string", "description": "单条分镜或角色描述"},
					"globalArtStyle": map[string]any{"type": "string", "description": "全局画风，如 精致国风漫剧、韩漫厚涂、赛博霓虹"},
					"characterName":  map[string]any{"type": "string", "description": "新增/更新角色名"},
					"appearance":     map[string]any{"type": "string", "description": "新增/更新角色外貌特征词"},
					"ratio":          map[string]any{"type": "string", "description": "画幅比例，默认 9:16"},
				},
			},
			Execute: s.execMangaAssistant,
		},

		// 4. cover-generator: 剧集封面生成
		{
			Name:           "generate_drama_cover",
			Title:          "剧集海报封面生成与 Photoshop 批量套版",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"cover-generator"},
			Description:    "为短剧生成多集海报封面（支持黑金/仙侠/霓虹/宫廷配色），或探测/驱动本机 Adobe Photoshop 执行 PSD 模板批量出图。",
			ExamplePrompts: []string{
				"为《寒渊归来》生成第 1 到 5 集 9:16 竖屏黑金风格剧集封面",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dramaTitle":      map[string]any{"type": "string", "description": "剧名"},
					"subtitle":        map[string]any{"type": "string", "description": "副标题或核心爽点文案"},
					"episodeStart":    map[string]any{"type": "integer", "description": "起始集数（默认 1）"},
					"episodeEnd":      map[string]any{"type": "integer", "description": "结束集数（默认 3）"},
					"aspectRatio":     map[string]any{"type": "string", "description": "9:16 | 16:9 | 4:5"},
					"palette":         map[string]any{"type": "string", "description": "crimson_gold | jade_wuxia | night_neon | royal_purple"},
					"psdTemplatePath": map[string]any{"type": "string", "description": "可选：PSD 模板文件路径（触发 Photoshop 批量套版）"},
					"outputDir":       map[string]any{"type": "string", "description": "可选：Photoshop 输出目录"},
				},
				"required": []string{"dramaTitle"},
			},
			Execute: s.execGenerateCover,
		},

		// 5. tts-studio: TTS 配音 1 & 2 (Index-TTS2 / VoxCPM2)
		{
			Name:           "tts_voice_studio",
			Title:          "TTS 配音工坊（Index-TTS2 / VoxCPM2 / 云端配音 / 引擎启停）",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"tts-studio"},
			Description:    "查看或启停本机 Index-TTS2 (tts1) 与 VoxCPM2 (tts2) 大模型配音引擎、列出克隆音色，或直接把台词合成为真实语音音频文件。",
			ExamplePrompts: []string{
				"帮我合成一句霸总配音：三年之期已到，恭迎龙王归位",
				"查看本机 TTS 配音引擎运行状态",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":             map[string]any{"type": "string", "description": "synthesize | status | start_tts1 | start_tts2 | stop_tts1 | stop_tts2 | list_voices"},
					"text":               map[string]any{"type": "string", "description": "要合成配音的台词文本"},
					"engine":             map[string]any{"type": "string", "description": "auto | local_indextts2 | local_voxcpm2 | openai_tts"},
					"voice":              map[string]any{"type": "string", "description": "音色名或克隆音色 ID"},
					"emotion":            map[string]any{"type": "string", "description": "情绪控制词，如 冷峻威严、激动颤抖"},
					"referenceAudioPath": map[string]any{"type": "string", "description": "可选：参考音色 WAV/MP3 路径"},
					"outputPath":         map[string]any{"type": "string", "description": "可选：保存生成的音频文件路径"},
				},
			},
			Execute: s.execTTSVoiceStudio,
		},

		// 6. copywriting: 文案处理
		{
			Name:           "process_copywriting",
			Title:          "剧本台词提取、字幕清洗与 Word 导出",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"copywriting"},
			Description:    "支持直接读取 .srt/.ass/.txt/.docx 文件或原始文本（自动识别 UTF-8/GB18030），执行 7.2 台词提取、字幕时间轴清洗或推剧文案润色，并可导出 .docx/.srt 文件。",
			ExamplePrompts: []string{
				"帮我提取 D:\\剧本\\第1集.srt 里的纯净台词并导出 Word 文档",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filePath":   map[string]any{"type": "string", "description": "可选：本地字幕或剧本文件路径 (.srt/.ass/.txt/.docx)"},
					"inputText":  map[string]any{"type": "string", "description": "可选：直接处理的文本内容"},
					"mode":       map[string]any{"type": "string", "description": "clean_subtitles | extract_72_dialogue | polish_promo"},
					"title":      map[string]any{"type": "string", "description": "文档标题"},
					"outputPath": map[string]any{"type": "string", "description": "可选：导出 .docx 或 .srt 文件路径"},
				},
			},
			Execute: s.execProcessCopywriting,
		},

		// 7. subtitle-removal: 去字幕工具
		{
			Name:           "remove_video_subtitles",
			Title:          "视频硬字幕擦除重绘（VSR）",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"subtitle-removal"},
			Description:    "探测 VSR 视频去字幕运行库并对指定视频文件或目录执行底部/指定区域硬字幕画面重绘擦除。",
			ExamplePrompts: []string{
				"帮我把 D:\\素材\\带字幕原片.mp4 底部的硬字幕去掉",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"videoPath": map[string]any{"type": "string", "description": "待去字幕的视频文件路径"},
					"outputDir": map[string]any{"type": "string", "description": "输出目录"},
					"y":         map[string]any{"type": "number", "description": "字幕区域起始纵向百分比（默认 76）"},
					"height":    map[string]any{"type": "number", "description": "字幕区域高度百分比（默认 18）"},
				},
				"required": []string{"videoPath"},
			},
			Execute: s.execRemoveSubtitles,
		},

		// 8. audio-library: 音乐音效库 & 洛雪音乐
		{
			Name:           "audio_library_manage",
			Title:          "2.6万+音效音乐库检索、剪映无损插音频与洛雪音乐",
			Category:       "creation_audio",
			CatalogToolIDs: []string{"audio-library"},
			Description:    "检索本机/云端音效与背景音乐库、扫描自定义音频文件夹、启动洛雪音乐，或将选中的音效/BGM 无损插入指定剪映草稿轨道。",
			ExamplePrompts: []string{
				"在音效库里搜索 重击拔剑 音效",
				"打开洛雪音乐",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":     map[string]any{"type": "string", "description": "search | scan_folder | insert_jianying | launch_lxmusic | cloud_search"},
					"query":      map[string]any{"type": "string", "description": "搜索关键词，如 拔剑、紧张悬疑、转场"},
					"category":   map[string]any{"type": "string", "description": "分类过滤"},
					"folderPath": map[string]any{"type": "string", "description": "扫描本地音频目录路径"},
					"trackId":    map[string]any{"type": "string", "description": "要插入剪映草稿的音频 ID"},
					"draftDir":   map[string]any{"type": "string", "description": "目标剪映草稿目录"},
				},
			},
			Execute: s.execAudioLibrary,
		},

		// ====================================================================
		// 831 助手与剧本中心 (6 tools)
		// ====================================================================

		// 9. 831-episode-download: 剧集下载 & 定时续点
		{
			Name:           "assistant831_episode_download",
			Title:          "831 平台剧集扫描下载与定时续点生视频",
			Category:       "script_831",
			CatalogToolIDs: []string{"831-episode-download"},
			Description:    "查询 831 会话状态与远程作品列表、扫描章节视频、并发下载剧集到本地目录，或启动失败自动续点生视频批次任务。",
			ExamplePrompts: []string{
				"查看 831 助手登录状态和作品列表",
				"下载 831 作品到 D:\\831下载 目录",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":       map[string]any{"type": "string", "description": "status | list_works | download | start_generation | list_jobs"},
					"creationId":   map[string]any{"type": "string", "description": "831 作品 creationId"},
					"startChapter": map[string]any{"type": "string", "description": "起始章节"},
					"endChapter":   map[string]any{"type": "string", "description": "结束章节"},
					"destDir":      map[string]any{"type": "string", "description": "本地保存目录"},
				},
			},
			Execute: s.exec831EpisodeDownload,
		},

		// 10. 831-add-script: 添加剧本
		{
			Name:           "assistant831_add_script",
			Title:          "831 剧本场次结构解析与入库上传",
			Category:       "script_831",
			CatalogToolIDs: []string{"831-add-script"},
			Description:    "读取本地剧本文档 (.docx/.txt/.md) 或直接传入剧本文本，自动解析分章分镜结构并保存到剧本工程或上传至 831 平台。",
			ExamplePrompts: []string{
				"把 D:\\剧本\\龙王全本.docx 解析并添加到 831 剧本库",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filePath":   map[string]any{"type": "string", "description": "本地剧本文件路径 (.docx/.txt/.md)"},
					"manuscript": map[string]any{"type": "string", "description": "直接传入的剧本正文"},
					"title":      map[string]any{"type": "string", "description": "剧本标题"},
					"templateId": map[string]any{"type": "string", "description": "分镜模板 ID（默认 7.2）"},
				},
			},
			Execute: s.exec831AddScript,
		},

		// 11. 831-batch-analysis: 批量分析
		{
			Name:           "assistant831_batch_analysis",
			Title:          "831 分镜时长统计与每人30/35分钟智能分组",
			Category:       "script_831",
			CatalogToolIDs: []string{"831-batch-analysis"},
			Description:    "对剧本工程或 831 作品执行全章节分镜时长核算，并按每人 30/35 分钟连续不重叠规则输出团队排产分组。",
			ExamplePrompts: []string{
				"按每人 30 分钟对最新剧本工程做批量时长分组分析",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectId":        map[string]any{"type": "string", "description": "剧本工程 ID（未填则默认取最近工程）"},
					"minutesPerPerson": map[string]any{"type": "number", "description": "每人分配目标分钟数（默认 30）"},
					"startChapter":     map[string]any{"type": "string", "description": "可选：起始章节"},
					"endChapter":       map[string]any{"type": "string", "description": "可选：结束章节"},
				},
			},
			Execute: s.exec831BatchAnalysis,
		},

		// 12. 831-asset-upload: 批量上传资产图
		{
			Name:           "assistant831_asset_upload",
			Title:          "831 角色/场景/道具图智能相似度匹配与上传",
			Category:       "script_831",
			CatalogToolIDs: []string{"831-asset-upload"},
			Description:    "扫描资产图片文件夹，自动按角色名/场景名/道具名做相似度匹配与 SHA-256 去重校验，生成并执行批量上传。",
			ExamplePrompts: []string{
				"扫描 D:\\资产图\\角色立绘 并匹配当前剧本角色资产",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"folderPath": map[string]any{"type": "string", "description": "角色/场景/道具图片所在目录"},
					"projectId":  map[string]any{"type": "string", "description": "剧本工程 ID"},
					"category":   map[string]any{"type": "string", "description": "character | scene | prop"},
				},
			},
			Execute: s.exec831AssetUpload,
		},

		// 13. 831-script-download: 831剧本一键下载
		{
			Name:           "assistant831_script_download",
			Title:          "831 整剧分章剧本一键归档导出",
			Category:       "script_831",
			CatalogToolIDs: []string{"831-script-download"},
			Description:    "将剧本工程或 831 远程作品按章节范围导出保存为本地归档文件 (.zip/.txt/.md)。",
			ExamplePrompts: []string{
				"把当前剧本工程全章导出保存到 D:\\导出剧本",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"projectId":    map[string]any{"type": "string", "description": "剧本工程 ID"},
					"outputDir":    map[string]any{"type": "string", "description": "导出保存目录"},
					"format":       map[string]any{"type": "string", "description": "txt | md | json | zip"},
					"startChapter": map[string]any{"type": "string", "description": "起始章节"},
					"endChapter":   map[string]any{"type": "string", "description": "结束章节"},
				},
			},
			Execute: s.exec831ScriptDownload,
		},

		// 14. script-viewer: 剧本查看器
		{
			Name:           "script_viewer_open",
			Title:          "分章剧本查看器与悬浮置顶提词器",
			Category:       "script_831",
			CatalogToolIDs: []string{"script-viewer"},
			Description:    "检索剧本中的角色台词与场次，打开分章高亮剧本查看器，或在桌面端弹出原生置顶悬浮剧本窗口对照剪辑。",
			ExamplePrompts: []string{
				"在剧本里搜索 萧寒 的台词并打开悬浮剧本查看器",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":    map[string]any{"type": "string", "description": "可选：搜索角色名或台词关键词"},
					"filePath": map[string]any{"type": "string", "description": "可选：打开指定的本地剧本文件"},
					"floating": map[string]any{"type": "boolean", "description": "是否同时弹出原生置顶悬浮窗"},
				},
			},
			Execute: s.execScriptViewer,
		},
	}
}

func (s *Service) execGenerateCombatPrompt(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Creation == nil {
		return nil, errors.New("AI 创作服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	story := strArg(args, "storyText", "prompt", "description")
	if story == "" {
		story = "古风剑客在竹林暴雨中交锋，三招之内剑气破竹分出胜负"
	}
	style := strArg(args, "style")
	if style == "" {
		style = "wuxia_sword"
	}
	env := strArg(args, "environment")
	if env == "" {
		env = "夜雨古庙"
	}
	totalSec := intArg(args, 15, "targetTotalSec", "durationSec")
	res, err := s.deps.Creation.GenerateCombatPrompts(uid, creation.CombatPromptRequest{
		StoryText:      story,
		Style:          style,
		Environment:    env,
		TargetTotalSec: totalSec,
		MaxSegmentSec:  15,
		BYOK:           true,
	})
	if err != nil {
		return nil, err
	}
	if roomID := strArg(args, "pushRoomId"); roomID != "" {
		_, _, _ = s.DispatchInternal(ctx, actor, "POST", "/api/v1/creation/combat-prompt/push-canvas", map[string]any{
			"roomId":   roomID,
			"segments": res.Segments,
		})
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "combat-prompt",
		Summary:       fmt.Sprintf("已生成 %d 段 Seedance 2.0 专业武打动作分镜提示词（风格: %s）", len(res.Segments), style),
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "combat-prompt"},
		},
	}, nil
}

func (s *Service) execRecommendBGM(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Creation == nil {
		return nil, errors.New("AI 创作服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	excerpt := strArg(args, "scriptExcerpt", "prompt", "text")
	if excerpt == "" {
		excerpt = "众人嘲讽男主之际，殿外战神仪仗齐鸣，全场骤然死寂反转"
	}
	moods := strSliceArg(args, "moodTags")
	if len(moods) == 0 {
		moods = []string{"反转", "压迫感", "史诗"}
	}
	res, err := s.deps.Creation.RecommendBGM(uid, creation.BGMRecommendRequest{
		ScriptExcerpt: excerpt,
		MoodTags:      moods,
		SceneType:     strArg(args, "sceneType"),
		BYOK:          true,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "bgm-recommender",
		Summary:       "已完成剧情情绪与卡点分析，生成专属 BGM 推荐方案",
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "bgm-recommender"},
		},
	}, nil
}

func (s *Service) execMangaAssistant(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Creation == nil {
		return nil, errors.New("AI 创作服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	act := strings.ToLower(strArg(args, "action"))
	if act == "list_characters" {
		chars := s.deps.Creation.ListMangaCharacters(uid)
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "ai-manga-assistant",
			Summary:       fmt.Sprintf("当前共有 %d 张漫剧固定角色资产卡", len(chars)),
			Data:          map[string]any{"characters": chars},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "ai-manga-assistant"},
			},
		}, nil
	}
	if act == "upsert_character" || (strArg(args, "characterName") != "" && strArg(args, "appearance") != "") {
		card, err := s.deps.Creation.UpsertMangaCharacter(uid, creation.MangaCharacterCard{
			Name:     strArg(args, "characterName", "name"),
			Outfit:   strArg(args, "appearance"),
			ArtStyle: strArg(args, "globalArtStyle", "style"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "ai-manga-assistant",
			Summary:       fmt.Sprintf("已保存漫剧角色一致性卡片「%s」", card.Name),
			Data:          card,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "ai-manga-assistant"},
			},
		}, nil
	}

	shots := strSliceArg(args, "shots", "rawShots")
	if len(shots) == 0 {
		if p := strArg(args, "prompt", "text"); p != "" {
			shots = []string{p}
		} else {
			shots = []string{"主角屹立在云海仙山之巅，衣袂翻飞，远景镜头推进"}
		}
	}
	artStyle := strArg(args, "globalArtStyle", "style")
	if artStyle == "" {
		artStyle = "精致国风漫剧"
	}
	chars := s.deps.Creation.ListMangaCharacters(uid)
	charIDs := make([]string, 0, len(chars))
	for _, c := range chars {
		if c != nil {
			charIDs = append(charIDs, c.ID)
		}
	}
	res, err := s.deps.Creation.GenerateConsistentMangaPrompts(uid, creation.MangaGenerateRequest{
		CharacterIDs:   charIDs,
		GlobalArtStyle: artStyle,
		RawShots:       shots,
		Ratio:          normalizeRatioArg(strArg(args, "ratio")),
		BYOK:           true,
	})
	if err != nil {
		return nil, err
	}
	cmds := []ClientCommand{{Type: "open_tool", ToolID: "ai-manga-assistant"}}
	if len(res.Shots) > 0 {
		cmds = append(cmds, ClientCommand{
			Type:   "native_bridge",
			Target: "queue_manga_prompt",
			Params: map[string]any{"prompt": res.Shots[0].ConsistentPrompt},
		})
	}
	return &ToolExecutionOutput{
		OK:             true,
		CatalogToolID:  "ai-manga-assistant",
		Summary:        fmt.Sprintf("已生成 %d 条锁定角色一致性的 AI 漫剧分镜提示词（画风: %s）", len(res.Shots), artStyle),
		Data:           res,
		ClientCommands: cmds,
	}, nil
}

func (s *Service) execGenerateCover(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Creation == nil {
		return nil, errors.New("AI 创作服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	title := strArg(args, "dramaTitle", "title")
	if title == "" {
		title = "爆款新剧"
	}
	if psdPath := strArg(args, "psdTemplatePath"); psdPath != "" {
		outDir := strArg(args, "outputDir")
		if outDir == "" {
			outDir = filepath.Join(filepath.Dir(psdPath), "covers_out")
		}
		job, err := s.deps.Creation.StartPhotoshopCoverBatch(creation.PhotoshopBatchRequest{
			PSDPath:      psdPath,
			OutputDir:    outDir,
			EpisodeStart: intArg(args, 1, "episodeStart"),
			EpisodeEnd:   intArg(args, 5, "episodeEnd"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "cover-generator",
			Summary:       fmt.Sprintf("已启动 Photoshop PSD 模板批量出图任务（Job: %s）", job.JobID),
			OutputPaths:   []string{outDir},
			Data:          job,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "cover-generator"},
			},
		}, nil
	}

	palette := strArg(args, "palette")
	if palette == "" {
		palette = "crimson_gold"
	}
	res, err := s.deps.Creation.GenerateCovers(uid, creation.CoverGenerateRequest{
		DramaTitle:   title,
		Subtitle:     strArg(args, "subtitle"),
		TagBadge:     strArg(args, "tagBadge"),
		EpisodeStart: intArg(args, 1, "episodeStart"),
		EpisodeEnd:   intArg(args, 3, "episodeEnd"),
		AspectRatio:  normalizeRatioArg(strArg(args, "aspectRatio", "ratio")),
		Palette:      palette,
		VisualPrompt: strArg(args, "visualPrompt"),
		BYOK:         true,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "cover-generator",
		Summary:       fmt.Sprintf("已为《%s》生成 %d 张剧集海报封面", title, len(res.Posters)),
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "cover-generator"},
		},
	}, nil
}

func (s *Service) execTTSVoiceStudio(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	act := strings.ToLower(strArg(args, "action"))
	text := strArg(args, "text", "prompt")
	if act == "" {
		if text != "" {
			act = "synthesize"
		} else {
			act = "status"
		}
	}

	switch act {
	case "status":
		caps := s.ProbeVoiceCapabilities(ctx, actor)
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "tts-studio",
			Summary: fmt.Sprintf("TTS 引擎状态：Index-TTS2 运行=%v，VoxCPM2 运行=%v，克隆音色=%d 个",
				caps.IndexTTS2Running, caps.VoxCPM2Running, caps.ClonedVoiceCount),
			Data: caps,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "tts-studio"},
			},
		}, nil
	case "list_voices":
		var voices []*creation.TTSVoiceProfile
		if s.deps.Creation != nil {
			voices = s.deps.Creation.ListVoices(normalizeUserID(actor.UserID))
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "tts-studio",
			Summary:       fmt.Sprintf("已查询到 %d 个可用配音音色", len(voices)),
			Data:          map[string]any{"voices": voices},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "tts-studio"},
			},
		}, nil
	case "start_tts1", "start_tts2", "stop_tts1", "stop_tts2":
		eng := ttsruntime.EngineTTS1
		if strings.HasSuffix(act, "tts2") {
			eng = ttsruntime.EngineTTS2
		}
		op := "start"
		if strings.HasPrefix(act, "stop") {
			op = "stop"
		}
		_, resp, err := s.DispatchInternal(ctx, actor, "POST", "/api/v1/tts/"+eng+"/"+op, map[string]any{})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "tts-studio",
			Summary:       fmt.Sprintf("已执行 %s %s 操作", eng, op),
			Data:          resp,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "tts-studio"},
			},
		}, nil
	default:
		if text == "" {
			return nil, errors.New("请提供需要合成配音的台词 text")
		}
		synthRes, err := s.SynthesizeSpeech(ctx, actor, SpeechSynthesizeInput{
			Text:          text,
			Engine:        strArg(args, "engine"),
			Voice:         strArg(args, "voice"),
			ReferencePath: strArg(args, "referenceAudioPath"),
			EmotionText:   strArg(args, "emotion"),
		})
		if err != nil {
			return nil, err
		}
		var outPaths []string
		if outPath := strArg(args, "outputPath"); outPath != "" && synthRes.AudioBase64 != "" {
			if rawAudio, decErr := base64.StdEncoding.DecodeString(synthRes.AudioBase64); decErr == nil {
				_ = os.MkdirAll(filepath.Dir(outPath), 0o755)
				if wErr := os.WriteFile(outPath, rawAudio, 0o644); wErr == nil {
					outPaths = append(outPaths, outPath)
				}
			}
		}
		summary := fmt.Sprintf("已完成台词语音合成（引擎: %s）", synthRes.Engine)
		if synthRes.FallbackWebSpeech {
			summary = "已触发客户端低延迟语音合成播报（可启动本地 Index-TTS2/VoxCPM2 或配置云端 TTS 生成录音棚级 WAV）"
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "tts-studio",
			Summary:       summary,
			OutputPaths:   outPaths,
			Data:          synthRes,
		}, nil
	}
}

func (s *Service) execProcessCopywriting(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	uid := normalizeUserID(actor.UserID)
	rawFile := strArg(args, "filePath", "path")
	inputText := strArg(args, "inputText", "text")
	title := strArg(args, "title")

	if rawFile != "" && inputText == "" {
		scanned, err := s.ResolveAndScanPath(uid, rawFile)
		if err != nil {
			return nil, err
		}
		targetFile := scanned.RootPath
		if scanned.IsDir {
			if len(scanned.SubtitleFiles) > 0 {
				targetFile = scanned.SubtitleFiles[0]
			} else if len(scanned.ScriptFiles) > 0 {
				targetFile = scanned.ScriptFiles[0]
			} else {
				return nil, errors.New("该文件夹内未找到 .srt/.ass/.txt/.docx 字幕或剧本文档")
			}
		}
		docTitle, decoded, _, rErr := creation.ReadScriptFileFromDisk(targetFile)
		if rErr != nil {
			return nil, rErr
		}
		inputText = decoded
		if title == "" {
			title = docTitle
		}
	}
	if inputText == "" {
		return nil, errors.New("请提供文件路径 filePath 或需要处理的文案文本 inputText")
	}
	if title == "" {
		title = "文案台词提取"
	}
	mode := strArg(args, "mode")
	if mode == "" {
		mode = "clean_subtitles"
	}
	res, err := creation.ProcessCopywriting(creation.CopywritingProcessRequest{
		Mode:      mode,
		Title:     title,
		InputText: inputText,
	})
	if err != nil {
		return nil, err
	}

	var outPaths []string
	if outPath := strArg(args, "outputPath"); outPath != "" {
		_ = os.MkdirAll(filepath.Dir(outPath), 0o755)
		ext := strings.ToLower(filepath.Ext(outPath))
		if ext == ".docx" {
			lines := res.Lines
			if len(lines) == 0 {
				lines = strings.Split(res.ProcessedText, "\n")
			}
			if docxBytes, dErr := creation.BuildDocxBytes(title, "花花桌宠智能提取", lines); dErr == nil {
				if os.WriteFile(outPath, docxBytes, 0o644) == nil {
					outPaths = append(outPaths, outPath)
				}
			}
		} else {
			if os.WriteFile(outPath, []byte(res.ProcessedText), 0o644) == nil {
				outPaths = append(outPaths, outPath)
			}
		}
	}

	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "copywriting",
		Summary:       fmt.Sprintf("已完成「%s」文案处理（模式: %s，输出 %d 字符）", title, mode, res.CharCount),
		OutputPaths:   outPaths,
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "copywriting"},
		},
	}, nil
}

func (s *Service) execRemoveSubtitles(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Creation == nil {
		return nil, errors.New("AI 创作服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	rawVid := strArg(args, "videoPath", "path", "inputVideoPath")
	if rawVid == "" {
		return nil, errors.New("请提供待去字幕的视频路径 videoPath")
	}
	scanned, err := s.ResolveAndScanPath(uid, rawVid)
	if err != nil {
		return nil, err
	}
	vidPath := scanned.RootPath
	if scanned.IsDir {
		if len(scanned.VideoFiles) == 0 {
			return nil, errors.New("指定文件夹内未找到视频文件")
		}
		vidPath = scanned.VideoFiles[0]
	}
	outDir := strArg(args, "outputDir")
	if outDir == "" {
		outDir = filepath.Join(filepath.Dir(vidPath), "vsr_clean_output")
	}
	res, err := s.deps.Creation.ExecuteSubtitleRemoval(ctx, uid, creation.SubtitleRemovalRequest{
		InputVideoPath: vidPath,
		OutputDir:      outDir,
		Unit:           "percent",
		X:              floatArg(args, 8, "x"),
		Y:              floatArg(args, 76, "y"),
		Width:          floatArg(args, 84, "width"),
		Height:         floatArg(args, 18, "height"),
		BYOK:           true,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "subtitle-removal",
		Summary:       fmt.Sprintf("已完成视频去字幕任务处理，输出目录: %s", outDir),
		OutputPaths:   []string{outDir},
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "subtitle-removal"},
		},
	}, nil
}

func (s *Service) execAudioLibrary(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Creation == nil {
		return nil, errors.New("AI 创作服务未初始化")
	}
	act := strings.ToLower(strArg(args, "action"))
	if act == "launch_lxmusic" {
		if s.deps.Ecosystem != nil {
			st, spec, _ := s.deps.Ecosystem.LaunchLxMusic()
			return &ToolExecutionOutput{
				OK:            true,
				CatalogToolID: "audio-library",
				Summary:       "已请求启动洛雪音乐客户端",
				Data:          map[string]any{"status": st, "spec": spec},
				ClientCommands: []ClientCommand{
					{Type: "native_bridge", Target: "open_lx_music"},
				},
			}, nil
		}
	}
	if act == "scan_folder" || strArg(args, "folderPath") != "" {
		res, err := s.deps.Creation.ScanLocalAudioFolder(strArg(args, "folderPath", "path"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "audio-library",
			Summary:       "已扫描并索引本地音效音乐目录",
			Data:          res,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "audio-library"},
			},
		}, nil
	}
	if act == "insert_jianying" || (strArg(args, "trackId") != "" && strArg(args, "draftDir") != "") {
		insRes, err := s.deps.Creation.InsertAudioIntoJianyingDraft(ctx, creation.JianyingInsertAudioRequest{
			SourceType: strArg(args, "sourceType"),
			TrackID:    strArg(args, "trackId"),
			DraftDir:   strArg(args, "draftDir"),
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "audio-library",
			Summary:       "已将音效/音乐无损写入剪映草稿音轨",
			Data:          insRes,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "audio-library"},
			},
		}, nil
	}

	q := strArg(args, "query", "keyword")
	cat := strArg(args, "category")
	items := s.deps.Creation.QueryAudioLibrary(cat, q, 20)
	cloud := s.deps.Creation.QueryCloudAudio(creation.CloudAudioQueryOptions{Query: q, PageSize: 10})
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "audio-library",
		Summary:       fmt.Sprintf("音效音乐库检索「%s」：匹配本机曲目 %d 首，云共享曲目 %d 首", q, len(items), len(cloud.Items)),
		Data:          map[string]any{"localTracks": items, "cloudTracks": cloud.Items},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "audio-library"},
		},
	}, nil
}

func (s *Service) exec831EpisodeDownload(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Assistant831 == nil {
		return nil, errors.New("831 助手服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	act := strings.ToLower(strArg(args, "action"))
	sess := s.deps.Assistant831.GetSessionStatus(ctx, uid, false)

	switch act {
	case "list_works":
		works, err := s.deps.Assistant831.ListRemoteWorks(ctx, uid)
		if err != nil {
			return &ToolExecutionOutput{
				OK:            true,
				CatalogToolID: "831-episode-download",
				Summary:       "尚未检测到有效的 831 平台在线 Cookie 会话，已为您打开 831 剧集下载与续点面板同步登录",
				Data:          map[string]any{"session": sess, "remoteHint": err.Error()},
				ClientCommands: []ClientCommand{
					{Type: "open_tool", ToolID: "831-episode-download"},
				},
			}, nil
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "831-episode-download",
			Summary:       fmt.Sprintf("已获取 831 在线作品列表，共 %d 部作品", len(works)),
			Data:          map[string]any{"works": works, "session": sess},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "831-episode-download"},
			},
		}, nil
	case "download":
		cid := strArg(args, "creationId")
		if cid == "" {
			return &ToolExecutionOutput{
				OK:            true,
				CatalogToolID: "831-episode-download",
				Summary:       "已打开 831 剧集下载工作台，请选择目标作品后即可高速并发下载",
				Data:          map[string]any{"session": sess, "destDir": strArg(args, "destDir", "path")},
				ClientCommands: []ClientCommand{
					{Type: "open_tool", ToolID: "831-episode-download"},
				},
			}, nil
		}
		job, err := s.deps.Assistant831.StartRemoteEpisodeDownload(ctx, uid, assistant831.StartRemoteEpisodeDownloadReq{
			CreationID:   cid,
			StartChapter: strArg(args, "startChapter"),
			EndChapter:   strArg(args, "endChapter"),
			DestDir:      strArg(args, "destDir", "path"),
			Concurrency:  4,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "831-episode-download",
			Summary:       fmt.Sprintf("已启动 831 剧集并发下载任务（Job: %s）", job.ID),
			Data:          job,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "831-episode-download"},
			},
		}, nil
	default:
		dlJobs := s.deps.Assistant831.ListRemoteEpisodeDownloadJobs(uid)
		genJobs := s.deps.Assistant831.ListRemoteGenerationJobs(uid)
		localBatches := s.deps.Assistant831.ListGenerationBatches(uid)
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "831-episode-download",
			Summary:       fmt.Sprintf("831 状态：会话已绑定=%v，下载任务=%d 个，续点生视频任务=%d 个", sess.Connected, len(dlJobs), len(genJobs)+len(localBatches)),
			Data: map[string]any{
				"session":      sess,
				"downloadJobs": dlJobs,
				"genJobs":      genJobs,
				"localBatches": localBatches,
			},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "831-episode-download"},
			},
		}, nil
	}
}

func (s *Service) exec831AddScript(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Assistant831 == nil {
		return nil, errors.New("831 助手服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	manuscript := strArg(args, "manuscript", "content", "text")
	title := strArg(args, "title")
	if rawPath := strArg(args, "filePath", "path"); rawPath != "" && manuscript == "" {
		scanned, err := s.ResolveAndScanPath(uid, rawPath)
		if err != nil {
			return nil, err
		}
		targetFile := scanned.RootPath
		if scanned.IsDir {
			if len(scanned.ScriptFiles) > 0 {
				targetFile = scanned.ScriptFiles[0]
			} else {
				return nil, errors.New("文件夹内未找到 .docx/.txt/.md 剧本文件")
			}
		}
		docTitle, text, _, rErr := creation.ReadScriptFileFromDisk(targetFile)
		if rErr != nil {
			return nil, rErr
		}
		manuscript = text
		if title == "" {
			title = docTitle
		}
	}
	if manuscript == "" {
		return nil, errors.New("请提供剧本文件路径 filePath 或剧本内容 manuscript")
	}
	if title == "" {
		title = "新导入剧本"
	}
	tpl := strArg(args, "templateId")
	if tpl == "" {
		tpl = "7.2"
	}
	proj, err := s.deps.Assistant831.SaveManuscriptProject(uid, assistant831.AddScriptRequest{
		Title:      title,
		TemplateID: tpl,
		Manuscript: manuscript,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "831-add-script",
		Summary:       fmt.Sprintf("已解析并添加剧本《%s》（共 %d 章），工程 ID: %s", proj.Title, len(proj.Chapters), proj.ID),
		Data:          proj,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "831-add-script"},
		},
	}, nil
}

func (s *Service) exec831BatchAnalysis(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Assistant831 == nil {
		return nil, errors.New("831 助手服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	pid := strArg(args, "projectId")
	if pid == "" {
		projs := s.deps.Assistant831.ListProjects(uid)
		if len(projs) > 0 && projs[0] != nil {
			pid = projs[0].ID
		}
	}
	if pid == "" {
		return nil, errors.New("当前暂无剧本工程，请先导入剧本后再做时长分组分析")
	}
	mins := floatArg(args, 30, "minutesPerPerson", "minutes")
	summary, err := s.deps.Assistant831.RunBatchAnalysis(uid, assistant831.RunAnalysisRequest{
		ProjectID:        pid,
		MinutesPerPerson: mins,
		StartChapter:     strArg(args, "startChapter"),
		EndChapter:       strArg(args, "endChapter"),
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "831-batch-analysis",
		Summary:       fmt.Sprintf("已完成 831 批量时长统计与每人 %.0f 分钟连续分组分析", mins),
		Data:          summary,
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "831-batch-analysis"},
		},
	}, nil
}

func (s *Service) exec831AssetUpload(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Assistant831 == nil {
		return nil, errors.New("831 助手服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	pid := strArg(args, "projectId")
	if pid == "" {
		projs := s.deps.Assistant831.ListProjects(uid)
		if len(projs) > 0 && projs[0] != nil {
			pid = projs[0].ID
		}
	}
	cat := strArg(args, "category")
	if cat == "" {
		cat = "character"
	}
	folder := strArg(args, "folderPath", "path")
	if folder == "" {
		assets, _ := s.deps.Assistant831.ListProjectAssets(uid, pid, cat)
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "831-asset-upload",
			Summary:       fmt.Sprintf("当前工程共有 %d 项 %s 资产卡，已打开资产上传面板", len(assets), cat),
			Data:          map[string]any{"assets": assets},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "831-asset-upload"},
			},
		}, nil
	}
	scanned, err := s.ResolveAndScanPath(uid, folder)
	if err != nil {
		return nil, err
	}
	inputs := make([]assistant831.AssetFileInput, 0, len(scanned.ImageFiles))
	for _, img := range scanned.ImageFiles {
		inputs = append(inputs, assistant831.AssetFileInput{
			Name:         filepath.Base(img),
			RelativePath: img,
		})
	}
	rows, err := s.deps.Assistant831.PreviewAssetMatch(uid, pid, cat, inputs)
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "831-asset-upload",
		Summary:       fmt.Sprintf("已扫描 %d 张图片并完成 831 资产名称相似度匹配", len(rows)),
		Data:          map[string]any{"matches": rows},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "831-asset-upload"},
		},
	}, nil
}

func (s *Service) exec831ScriptDownload(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Assistant831 == nil {
		return nil, errors.New("831 助手服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	pid := strArg(args, "projectId")
	if pid == "" {
		projs := s.deps.Assistant831.ListProjects(uid)
		if len(projs) > 0 && projs[0] != nil {
			pid = projs[0].ID
		}
	}
	if pid == "" {
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "831-script-download",
			Summary:       "已为您打开 831 剧本一键下载面板",
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "831-script-download"},
			},
		}, nil
	}
	format := strArg(args, "format")
	if format == "" {
		format = "txt"
	}
	rawBytes, fileName, _, err := s.deps.Assistant831.ExportScriptArchive(uid, pid, strArg(args, "startChapter"), strArg(args, "endChapter"), format)
	if err != nil {
		return nil, err
	}
	var outPaths []string
	outDir := strArg(args, "outputDir", "path")
	if outDir == "" {
		outDir = filepath.Join(s.deps.DataDir, "exports", "scripts")
	}
	_ = os.MkdirAll(outDir, 0o755)
	fullOut := filepath.Join(outDir, fileName)
	if os.WriteFile(fullOut, rawBytes, 0o644) == nil {
		outPaths = append(outPaths, fullOut)
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "831-script-download",
		Summary:       fmt.Sprintf("已导出整剧剧本归档至: %s（%d 字节）", fullOut, len(rawBytes)),
		OutputPaths:   outPaths,
		Data:          map[string]any{"fileName": fileName, "savedPath": fullOut, "bytes": len(rawBytes)},
		ClientCommands: []ClientCommand{
			{Type: "open_tool", ToolID: "831-script-download"},
		},
	}, nil
}

func (s *Service) execScriptViewer(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	uid := normalizeUserID(actor.UserID)
	query := strArg(args, "query", "keyword")
	floating := boolArg(args, false, "floating")

	var hits []assistant831.ScriptSearchHit
	var chapterTitle, chapterContent string
	if rawFile := strArg(args, "filePath", "path"); rawFile != "" {
		if scanned, err := s.ResolveAndScanPath(uid, rawFile); err == nil {
			target := scanned.RootPath
			if scanned.IsDir && len(scanned.ScriptFiles) > 0 {
				target = scanned.ScriptFiles[0]
			}
			t, txt, _, rErr := creation.ReadScriptFileFromDisk(target)
			if rErr == nil {
				chapterTitle = t
				chapterContent = txt
			}
		}
	} else if s.deps.Assistant831 != nil {
		projs := s.deps.Assistant831.ListProjects(uid)
		if len(projs) > 0 && projs[0] != nil {
			if query != "" {
				hits, _ = s.deps.Assistant831.SearchScript(uid, projs[0].ID, query)
			}
			if len(projs[0].Chapters) > 0 && projs[0].Chapters[0] != nil {
				chapterTitle = projs[0].Chapters[0].Name
			}
		}
	}

	cmds := []ClientCommand{
		{Type: "open_tool", ToolID: "script-viewer", Params: map[string]any{"q": query}},
	}
	if floating {
		cmds = append(cmds, ClientCommand{
			Type:   "native_bridge",
			Target: "open_script_viewer_floating",
			Params: map[string]any{
				"title":   chapterTitle,
				"content": chapterContent,
			},
		})
	}
	summary := "已打开分章剧本查看器"
	if query != "" {
		summary = fmt.Sprintf("已在剧本中检索「%s」（命中 %d 处台词）并打开查看器", query, len(hits))
	}
	return &ToolExecutionOutput{
		OK:             true,
		CatalogToolID:  "script-viewer",
		Summary:        summary,
		Data:           map[string]any{"hits": hits, "title": chapterTitle},
		ClientCommands: cmds,
	}, nil
}
