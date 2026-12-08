package petagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"huahua-toolbox/core-engine/internal/editing"
)

func (s *Service) buildEditingTools() []AgentToolSpec {
	return []AgentToolSpec{
		// 1. huahua-edit: 花花剪辑 (分轨时间线)
		{
			Name:           "edit_video_project",
			Title:          "花花多轨自动剪辑与导出",
			Category:       "editing",
			CatalogToolIDs: []string{"huahua-edit"},
			Description:    "给定本机视频文件或素材文件夹路径，自动新建工程、导入全部音视频与字幕素材到帧精确多轨时间线，按自然语言指令执行剪辑（去气口静音、变速、改画幅比例、加转场、对齐双语字幕等），并可直接导出剪映草稿或渲染 MP4 成片。",
			ExamplePrompts: []string{
				"帮我把 D:\\短剧\\第1集 里的视频剪辑成 9:16 竖屏并导出剪映草稿",
				"剪辑 /tmp/demo_clips 文件夹，去掉停顿气口并加快 1.2 倍速",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":             map[string]any{"type": "string", "description": "视频文件或素材文件夹路径"},
					"projectId":        map[string]any{"type": "string", "description": "可选：已有剪辑工程 ID"},
					"projectName":      map[string]any{"type": "string", "description": "工程或草稿名称"},
					"ratio":            map[string]any{"type": "string", "description": "画幅比例，如 9:16、16:9、4:5、1:1、21:9"},
					"instruction":      map[string]any{"type": "string", "description": "自然语言剪辑要求，如 紧凑去气口、1.2倍速、关闭空隙"},
					"exportJianying":   map[string]any{"type": "boolean", "description": "是否导出剪映 6.0.1 草稿（默认 true）"},
					"registerJianying": map[string]any{"type": "boolean", "description": "是否直接注册进本机剪映草稿目录"},
					"renderMp4":        map[string]any{"type": "boolean", "description": "是否直接渲染导出 MP4 成片"},
					"outputDir":        map[string]any{"type": "string", "description": "可选：导出目录路径"},
				},
			},
			Execute: s.execEditVideoProject,
		},

		// 2. codex-edit: Codex 实时剪辑工作台
		{
			Name:           "codex_ai_edit",
			Title:          "Codex AI 对话精剪与去重审片",
			Category:       "editing",
			CatalogToolIDs: []string{"codex-edit"},
			Description:    "使用 Codex 三模智能体引擎对剪辑工程（或新导入的素材目录）执行自然语言对话精剪、重复NG镜头优选、静音检测、自动配乐音效或镜头复核打点。",
			ExamplePrompts: []string{
				"用 Codex 把当前工程里的停顿气口收紧，并把画幅改成 9:16",
				"用 Codex 智能初剪 D:\\素材\\EP02 并自动清理重复镜头",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"instruction":    map[string]any{"type": "string", "description": "自然语言精剪指令"},
					"path":           map[string]any{"type": "string", "description": "可选：若提供文件夹或视频路径则先自动建工程导入"},
					"projectId":      map[string]any{"type": "string", "description": "可选：目标工程 ID"},
					"preset":         map[string]any{"type": "string", "description": "可选预设：rough_cut_preset | tighten_pauses | auto_bgm_sfx | clean_captions"},
					"exportDraftDir": map[string]any{"type": "string", "description": "可选：顺带导出剪映草稿目录"},
				},
				"required": []string{"instruction"},
			},
			Execute: s.execCodexAIEdit,
		},

		// 3. drama-roughcut: 剧集粗剪 (含海外漫剧)
		{
			Name:           "drama_roughcut_run",
			Title:          "剧集粗剪（国内短剧 & 海外双语漫剧）",
			Category:       "editing",
			CatalogToolIDs: []string{"drama-roughcut"},
			Description:    "对给定素材文件夹执行剧集自动粗剪（支持国内 FunASR 台词对齐与海外 Whisper 双语漫剧模式），自动识别剧本与音视频对齐并生成 9:16/16:9 剪映草稿与时间线工程。",
			ExamplePrompts: []string{
				"帮我把 D:\\短剧素材\\霸总EP01 粗剪一下，竖屏 9:16 导出剪映草稿",
				"用海外双语模式粗剪 D:\\overseas\\ep1 素材目录",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"mediaDir":       map[string]any{"type": "string", "description": "视频素材所在文件夹路径（或单文件路径）"},
					"mode":           map[string]any{"type": "string", "description": "domestic（国内短剧）或 overseas（海外双语）"},
					"title":          map[string]any{"type": "string", "description": "剧集标题"},
					"ratio":          map[string]any{"type": "string", "description": "画幅比例，默认 9:16"},
					"scriptPath":     map[string]any{"type": "string", "description": "可选：剧本文件路径（未填则自动扫描同目录 txt/docx/srt）"},
					"scriptText":     map[string]any{"type": "string", "description": "可选：直接传入剧本文本"},
					"outputDir":      map[string]any{"type": "string", "description": "可选：粗剪产物与剪映草稿输出目录"},
				},
				"required": []string{"mediaDir"},
			},
			Execute: s.execDramaRoughCut,
		},

		// 4. production-workflow: 剧集制作工作流
		{
			Name:           "production_workflow_run",
			Title:          "剧集全流程制作工作流（分集+封面+预告+推剧）",
			Category:       "editing",
			CatalogToolIDs: []string{"production-workflow"},
			Description:    "一键运行短剧成片全流程制作工作流：2K 横竖屏分集、首帧封面合成、高光预告片、推剧素材生成及断点续作。",
			ExamplePrompts: []string{
				"对 D:\\母片\\风雪长歌 运行剧集制作工作流，输出 9:16 竖屏成片和预告片",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"inputDir":     map[string]any{"type": "string", "description": "源视频目录路径"},
					"title":        map[string]any{"type": "string", "description": "剧名"},
					"outputDir":    map[string]any{"type": "string", "description": "输出根目录"},
					"ratio":        map[string]any{"type": "string", "description": "目标画幅比例，如 9:16 或 16:9"},
					"episodeCount": map[string]any{"type": "integer", "description": "目标集数"},
					"trailer":      map[string]any{"type": "boolean", "description": "是否生成预告片"},
					"promote":      map[string]any{"type": "boolean", "description": "是否生成推剧切片"},
				},
				"required": []string{"inputDir"},
			},
			Execute: s.execProductionWorkflow,
		},

		// 5. series-workflow: 自由分集与短剧分集
		{
			Name:           "series_episode_split",
			Title:          "智能防切嘴自由分集（8模式）",
			Category:       "editing",
			CatalogToolIDs: []string{"series-workflow"},
			Description:    "将长视频、工程或剪映草稿按固定时长（如每集90秒）、目标集数、文件大小、静音气口（Silero VAD 防切嘴）、镜头切点或章节自动拆分为多集视频或剪映草稿。",
			ExamplePrompts: []string{
				"把 D:\\母片\\全集.mp4 按每集 90 秒智能防切嘴分集到 D:\\输出分集",
				"把 D:\\母片\\合集.mp4 平均分成 5 集",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":              map[string]any{"type": "string", "description": "长视频文件路径或剪映草稿文件夹路径"},
					"mode":              map[string]any{"type": "string", "description": "by_duration | by_count | by_size | by_scene | by_dialogue | by_company_preset"},
					"targetDurationSec": map[string]any{"type": "number", "description": "按时长分集时的单集目标秒数（如 90）"},
					"targetCount":       map[string]any{"type": "integer", "description": "按集数分集时的总集数"},
					"dramaTitle":        map[string]any{"type": "string", "description": "剧集名称"},
					"outputDir":         map[string]any{"type": "string", "description": "分集输出目录"},
					"exportVideos":      map[string]any{"type": "boolean", "description": "是否直接切割导出 MP4 视频文件（默认 true）"},
				},
				"required": []string{"path"},
			},
			Execute: s.execSeriesEpisodeSplit,
		},

		// 6. smart-mix: 智能混剪
		{
			Name:           "smart_mix_videos",
			Title:          "多素材去重卡点智能混剪",
			Category:       "editing",
			CatalogToolIDs: []string{"smart-mix"},
			Description:    "扫描素材目录中的多个视频，结合镜头切点检测与音乐节拍卡点（Beat-Sync），自动生成多套高光去重混剪方案并导出剪映草稿或 MP4。",
			ExamplePrompts: []string{
				"帮我把 D:\\混剪素材 做成 30 秒竖屏高光混剪，生成 3 个版本",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"mediaDir":     map[string]any{"type": "string", "description": "混剪视频文件夹路径"},
					"musicPath":    map[string]any{"type": "string", "description": "可选：背景音乐音频文件路径"},
					"mixMode":      map[string]any{"type": "string", "description": "highlight | beat_sync | sequential"},
					"targetSec":    map[string]any{"type": "number", "description": "目标时长秒数（默认 30）"},
					"variantCount": map[string]any{"type": "integer", "description": "混剪变体套数（默认 2）"},
					"ratio":        map[string]any{"type": "string", "description": "画幅比例，默认 9:16"},
					"outputDir":    map[string]any{"type": "string", "description": "输出目录"},
					"exportMp4":    map[string]any{"type": "boolean", "description": "是否直接导出 MP4"},
				},
				"required": []string{"mediaDir"},
			},
			Execute: s.execSmartMix,
		},

		// 7. jianying-batch: 剪映一键处理
		{
			Name:           "jianying_batch_process",
			Title:          "剪映草稿批量处理与素材重定位",
			Category:       "editing",
			CatalogToolIDs: []string{"jianying-batch"},
			Description:    "批量扫描剪映草稿根目录，支持一键批量修改画幅比例、人声增益 dB、统一字幕字号、清理字幕或跨电脑重定位丢失的媒体素材路径。",
			ExamplePrompts: []string{
				"扫描 D:\\JianyingPro Drafts 下的所有草稿并统一改成 9:16 画幅、人声增益 +6dB",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"draftsRoot":      map[string]any{"type": "string", "description": "剪映草稿根目录路径"},
					"scanOnly":        map[string]any{"type": "boolean", "description": "仅扫描健康状态不修改"},
					"targetRatio":     map[string]any{"type": "string", "description": "可选：统一修改画幅比例，如 9:16"},
					"voiceGainDb":     map[string]any{"type": "number", "description": "可选：人声音量增益 dB"},
					"unifiedFontSize": map[string]any{"type": "number", "description": "可选：统一字幕字号"},
					"cleanSubtitles":  map[string]any{"type": "boolean", "description": "可选：清空原有字幕"},
				},
				"required": []string{"draftsRoot"},
			},
			Execute: s.execJianyingBatch,
		},

		// 8. jianying-draft-split: 剪映草稿分集
		{
			Name:           "jianying_draft_split",
			Title:          "剪映总草稿无损拆分为单集草稿",
			Category:       "editing",
			CatalogToolIDs: []string{"jianying-draft-split"},
			Description:    "扫描剪映长剧总草稿的集段接缝（支持1-2集续段合并与 VAD 气口对齐），无损拆分为逐集独立剪映草稿。",
			ExamplePrompts: []string{
				"把剪映总草稿 D:\\Drafts\\重生总集 拆分成单集草稿输出到 D:\\Drafts\\拆分结果",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"draftDir":               map[string]any{"type": "string", "description": "待拆分的剪映总草稿目录"},
					"outputDir":              map[string]any{"type": "string", "description": "单集草稿输出目录"},
					"dramaTitle":             map[string]any{"type": "string", "description": "剧集标题"},
					"mergeFirstContinuation": map[string]any{"type": "boolean", "description": "是否合并 1-2 集续段"},
					"inspectOnly":            map[string]any{"type": "boolean", "description": "仅预览扫描集段不输出"},
				},
				"required": []string{"draftDir"},
			},
			Execute: s.execJianyingDraftSplit,
		},

		// 9. jianying-draft-library: 剪映草稿共享库
		{
			Name:           "jianying_draft_library",
			Title:          "剪映草稿搬家共享库与安全回收站",
			Category:       "editing",
			CatalogToolIDs: []string{"jianying-draft-library"},
			Description:    "管理剪映草稿共享库：查看已归档草稿总览、将本地草稿按 SHA-256 去重打包归档、还原草稿到剪映目录，或安全回收/恢复草稿。",
			ExamplePrompts: []string{
				"查看剪映草稿共享库里的所有归档草稿",
				"把 D:\\Drafts\\第3集精剪 归档到剪映草稿共享库",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":           map[string]any{"type": "string", "description": "overview | archive | restore | recycle | recover"},
					"draftDir":         map[string]any{"type": "string", "description": "草稿目录路径（归档/回收时必填）"},
					"dramaTitle":       map[string]any{"type": "string", "description": "剧名"},
					"episodeLabel":     map[string]any{"type": "string", "description": "集数标签，如 EP03"},
					"archiveId":        map[string]any{"type": "string", "description": "还原时的归档 ID"},
					"targetDraftsRoot": map[string]any{"type": "string", "description": "还原目标目录"},
					"recycleId":        map[string]any{"type": "string", "description": "恢复回收站记录 ID"},
				},
			},
			Execute: s.execJianyingDraftLibrary,
		},

		// 9b. jianying-batch-migrate: 剪映草稿批量无损迁移腾空间
		{
			Name:           "jianying_batch_migrate",
			Title:          "剪映草稿批量无损迁移腾空间",
			Category:       "editing",
			WorkflowGroup:  "jianying_draft",
			Featured:       true,
			CatalogToolIDs: []string{"jianying-draft-library"},
			Description:    "将 C 盘或指定草稿目录下的剪映草稿批量无损迁移至大容量磁盘目录（如 D:/E: 盘），自动在原位置创建 NTFS 目录联接（mklink /J）并生成迁移索引，100% 释放 C 盘空间且剪映无缝继续编辑。",
			ExamplePrompts: []string{
				"把 C:\\Users\\Admin\\AppData\\Local\\JianyingPro\\User Data\\Projects\\com.lveditor.draft 里的草稿批量无损迁移到 D:\\JianyingMigratedDrafts 腾出C盘空间",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"draftPaths":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "指定要迁移的剪映草稿目录路径列表"},
					"sourceRoot":       map[string]any{"type": "string", "description": "可选：待扫描迁移的剪映草稿根目录（未传 draftPaths 时自动扫描该目录下未迁移的草稿）"},
					"targetRoot":       map[string]any{"type": "string", "description": "迁移目标大容量磁盘目录，如 D:\\JianyingMigratedDrafts"},
					"createJunction":   map[string]any{"type": "boolean", "description": "是否在原路径保留 NTFS 目录联接（默认 true）"},
					"registerJianying": map[string]any{"type": "boolean", "description": "是否同时注册到剪映默认草稿目录（默认 false）"},
				},
				"required": []string{"targetRoot"},
			},
			Execute: s.execJianyingBatchMigrate,
		},

		// 10. first-frame: 首帧封面替换
		{
			Name:           "replace_video_first_frame",
			Title:          "批量高速视频首帧封面替换（Smart GOP）",
			Category:       "editing",
			CatalogToolIDs: []string{"first-frame"},
			Description:    "将视频目录与封面图片目录按集数自动配对，采用 Smart GOP 仅重编码首段关键帧组高速注入首帧封面（免全片重编码）。",
			ExamplePrompts: []string{
				"把 D:\\成片 里的视频首帧替换成 D:\\封面 里的图片，输出到 D:\\带封面成片",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"videoDir":    map[string]any{"type": "string", "description": "视频文件夹路径"},
					"coverDir":    map[string]any{"type": "string", "description": "封面图片文件夹路径"},
					"outputDir":   map[string]any{"type": "string", "description": "输出目录路径"},
					"ratio":       map[string]any{"type": "string", "description": "画幅比例，默认 9:16"},
					"previewOnly": map[string]any{"type": "boolean", "description": "仅预览配对关系"},
				},
				"required": []string{"videoDir", "coverDir"},
			},
			Execute: s.execReplaceFirstFrame,
		},

		// 11. video-border-detector: 视频黑边检测器
		{
			Name:           "detect_video_black_borders",
			Title:          "视频纯黑边与黑帧6段扫描检测",
			Category:       "editing",
			CatalogToolIDs: []string{"video-border-detector"},
			Description:    "对单个视频或整个成片文件夹执行 6 段采样像素亮度扫描，精准定位上下左右纯黑边与黑帧时间点，并给出 FFmpeg 裁切参数与 HTML 质检报告。",
			ExamplePrompts: []string{
				"帮我检测 D:\\待审成片 文件夹里所有视频有没有黑边",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"targetPath":            map[string]any{"type": "string", "description": "视频文件或文件夹路径"},
					"sampleIntervalSeconds": map[string]any{"type": "number", "description": "采样间隔秒数（默认 2.0）"},
				},
				"required": []string{"targetPath"},
			},
			Execute: s.execDetectVideoBorders,
		},

		// 12. video-sequence-rename: 视频顺序重命名
		{
			Name:           "rename_video_sequence",
			Title:          "视频自然章节排序批量重命名（支持事务回滚）",
			Category:       "editing",
			CatalogToolIDs: []string{"video-sequence-rename"},
			Description:    "对文件夹内的剧集视频按自然集数顺序规范化批量重命名（如《剧名》第01集.mp4 或 EP01.mp4），支持预览与原子回滚。",
			ExamplePrompts: []string{
				"把 D:\\导出成片 里的视频按顺序重命名为 龙王归来 第01集 格式",
			},
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"folderPath":    map[string]any{"type": "string", "description": "待重命名的视频文件夹路径"},
					"dramaName":     map[string]any{"type": "string", "description": "剧名或前缀"},
					"namingMode":    map[string]any{"type": "string", "description": "drama_episode 或 prefix_number"},
					"startNumber":   map[string]any{"type": "integer", "description": "起始集数（默认 1）"},
					"padding":       map[string]any{"type": "integer", "description": "补零位数（默认 2）"},
					"previewOnly":   map[string]any{"type": "boolean", "description": "仅生成预览不改名"},
					"rollbackTxId":  map[string]any{"type": "string", "description": "可选：回滚指定的历史重命名事务 ID"},
				},
			},
			Execute: s.execSequenceRename,
		},
	}
}

func (s *Service) execEditVideoProject(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	rawPath := strArg(args, "path", "mediaDir", "inputPath", "folder", "videoPath")
	projectID := strArg(args, "projectId")
	ratio := normalizeRatioArg(strArg(args, "ratio", "aspectRatio"))
	instruction := strArg(args, "instruction", "prompt")
	projName := strArg(args, "projectName", "name", "title")
	exportJY := boolArg(args, rawPath != "", "exportJianying", "exportDraft")
	registerJY := boolArg(args, false, "registerJianying")
	renderMP4 := boolArg(args, false, "renderMp4")
	outDir := strArg(args, "outputDir", "exportDraftDir")

	var scanned *ScannedFolderAssets
	if rawPath != "" {
		var err error
		scanned, err = s.ResolveAndScanPath(uid, rawPath)
		if err != nil {
			return nil, err
		}
		if projName == "" {
			base := filepath.Base(scanned.RootPath)
			if !scanned.IsDir {
				base = strings.TrimSuffix(base, filepath.Ext(base))
			}
			projName = base + "_智能精剪"
		}
	}
	if projName == "" {
		projName = "花花桌宠智能剪辑工程"
	}

	var proj *editing.EditProject
	var err error
	if projectID != "" {
		proj, err = s.deps.Editing.GetProject(uid, projectID)
		if err != nil {
			return nil, err
		}
	} else {
		needSeed := scanned == nil || (len(scanned.VideoFiles) == 0 && len(scanned.AudioFiles) == 0)
		proj, err = s.deps.Editing.CreateProject(uid, editing.CreateProjectRequest{
			Name:            projName,
			Ratio:           ratio,
			Language:        "both",
			FPS:             "30",
			ProtectDialogue: true,
			SeedSampleShots: needSeed,
		})
		if err != nil {
			return nil, err
		}
	}

	importedCount := 0
	if scanned != nil {
		allMedia := append([]string{}, scanned.VideoFiles...)
		allMedia = append(allMedia, scanned.AudioFiles...)
		if len(allMedia) > 0 {
			updatedProj, imported, impErr := s.deps.Editing.ImportProjectMedia(ctx, uid, proj.ID, allMedia, true)
			if impErr != nil {
				return nil, impErr
			}
			proj = updatedProj
			importedCount = len(imported)
		}
	}

	// Automatically align subtitle files if present in folder
	var zhSub, enSub string
	if scanned != nil && len(scanned.SubtitleFiles) > 0 {
		if rawSub, rErr := os.ReadFile(scanned.SubtitleFiles[0]); rErr == nil {
			zhSub = string(rawSub)
		}
		if len(scanned.SubtitleFiles) > 1 {
			if rawSub2, rErr2 := os.ReadFile(scanned.SubtitleFiles[1]); rErr2 == nil {
				enSub = string(rawSub2)
			}
		}
	}

	var codexSummary string
	if instruction != "" || zhSub != "" || ratio != "" {
		execInst := instruction
		if execInst == "" {
			execInst = "关闭轨道空隙并整理画幅比例为 " + ratio
		}
		updatedProj, rec, cErr := s.deps.Editing.ExecuteCodexInstruction(uid, editing.CodexExecuteRequest{
			ProjectID:   proj.ID,
			Instruction: execInst,
			Preset:      "tighten_pauses",
			DriverMode:  editing.CodexDriverAuto,
			ZhSubtitle:  zhSub,
			EnSubtitle:  enSub,
		})
		if cErr == nil && updatedProj != nil {
			proj = updatedProj
			if rec != nil {
				codexSummary = rec.Summary
			}
		}
	}

	var outputPaths []string
	var exportInfo any
	if exportJY {
		draftParent := outDir
		if draftParent == "" {
			if scanned != nil {
				if scanned.IsDir {
					draftParent = filepath.Join(scanned.RootPath, "huahua_jianying_drafts")
				} else {
					draftParent = filepath.Join(filepath.Dir(scanned.RootPath), "huahua_jianying_drafts")
				}
			} else {
				draftParent = filepath.Join(s.deps.DataDir, "exports", "jianying_drafts")
			}
		}
		_ = os.MkdirAll(draftParent, 0o755)
		expRes, expErr := s.deps.Editing.ExportProjectJianyingDraft(uid, editing.ExportDraftRequest{
			ProjectID:         proj.ID,
			DraftName:         projName,
			OutputParentDir:   draftParent,
			AllowOverwrite:    true,
			AllowWhileRunning: true,
			AspectRatio:       ratio,
		})
		if expErr == nil && expRes != nil {
			exportInfo = expRes
			if expRes.DraftDir != "" {
				outputPaths = append(outputPaths, expRes.DraftDir)
			}
		}
	}

	var regInfo any
	if registerJY {
		regRes, regErr := s.deps.Editing.RegisterProjectDraftToJianying(ctx, uid, editing.RegisterJianyingRequest{
			ProjectID: proj.ID,
			DraftName: projName,
		})
		if regErr == nil && regRes != nil {
			regInfo = regRes
			if regRes.RegisteredDir != "" {
				outputPaths = append(outputPaths, regRes.RegisteredDir)
			}
		}
	}

	var mp4Info any
	if renderMP4 {
		renderOutDir := outDir
		if renderOutDir == "" && scanned != nil {
			if scanned.IsDir {
				renderOutDir = filepath.Join(scanned.RootPath, "huahua_renders")
			} else {
				renderOutDir = filepath.Join(filepath.Dir(scanned.RootPath), "huahua_renders")
			}
		}
		mp4Res, rErr := s.deps.Editing.RenderProjectMP4(ctx, uid, editing.RenderMP4Request{
			ProjectID:   proj.ID,
			OutputDir:   renderOutDir,
			AspectRatio: ratio,
		})
		if rErr == nil && mp4Res != nil {
			mp4Info = mp4Res
			if mp4Res.OutputPath != "" {
				outputPaths = append(outputPaths, mp4Res.OutputPath)
			}
		}
	}

	clipCount := 0
	if proj.Timeline != nil {
		clipCount = len(proj.Timeline.Clips)
	}
	summaryParts := []string{
		fmt.Sprintf("已完成「%s」多轨剪辑（画幅 %s，导入 %d 个素材，时间线共 %d 个片段）", projName, ratio, importedCount, clipCount),
	}
	if codexSummary != "" {
		summaryParts = append(summaryParts, codexSummary)
	}
	if len(outputPaths) > 0 {
		summaryParts = append(summaryParts, "产物已输出至: "+strings.Join(outputPaths, " ; "))
	}

	cmds := []ClientCommand{
		{
			Type:    "store_sync",
			Target:  "editing.activeProject",
			Payload: map[string]any{"project": proj, "exportDraft": exportInfo},
		},
		{
			Type:   "open_tool",
			ToolID: "huahua-edit",
			Params: map[string]any{"projectId": proj.ID},
		},
	}

	return &ToolExecutionOutput{
		OK:             true,
		CatalogToolID:  "huahua-edit",
		Summary:        strings.Join(summaryParts, "；"),
		OutputPaths:    outputPaths,
		ClientCommands: cmds,
		Data: map[string]any{
			"project":        proj,
			"importedCount":  importedCount,
			"clipCount":      clipCount,
			"jianyingExport": exportInfo,
			"jianyingReg":    regInfo,
			"mp4Render":      mp4Info,
		},
	}, nil
}

func (s *Service) execCodexAIEdit(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	instruction := strArg(args, "instruction", "prompt")
	if instruction == "" {
		instruction = "收紧停顿气口并关闭轨道空隙"
	}
	projectID := strArg(args, "projectId")
	rawPath := strArg(args, "path", "mediaDir")

	if projectID == "" && rawPath != "" {
		initOut, err := s.execEditVideoProject(ctx, actor, map[string]any{
			"path":           rawPath,
			"exportJianying": false,
		})
		if err != nil {
			return nil, err
		}
		if dm, ok := initOut.Data.(map[string]any); ok {
			if p, ok2 := dm["project"].(*editing.EditProject); ok2 && p != nil {
				projectID = p.ID
			}
		}
	}
	if projectID == "" {
		list, activeID, _ := s.deps.Editing.ListProjects(uid)
		if activeID != "" {
			projectID = activeID
		} else if len(list) > 0 {
			projectID = list[0].ID
		} else {
			p, err := s.deps.Editing.CreateProject(uid, editing.CreateProjectRequest{
				Name:            "Codex 实时剪辑工程",
				Ratio:           "9:16",
				Language:        "both",
				FPS:             "30",
				SeedSampleShots: true,
			})
			if err != nil {
				return nil, err
			}
			projectID = p.ID
		}
	}

	proj, rec, err := s.deps.Editing.ExecuteCodexInstruction(uid, editing.CodexExecuteRequest{
		ProjectID:      projectID,
		Instruction:    instruction,
		Preset:         strArg(args, "preset"),
		DriverMode:     editing.CodexDriverAuto,
		ExportDraftDir: strArg(args, "exportDraftDir"),
	})
	if err != nil {
		return nil, err
	}
	summary := "Codex 智能精剪已完成"
	if rec != nil && rec.Summary != "" {
		summary = rec.Summary
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "codex-edit",
		Summary:       summary,
		Data:          map[string]any{"project": proj, "record": rec},
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.activeProject", Payload: map[string]any{"project": proj}},
			{Type: "open_tool", ToolID: "codex-edit", Params: map[string]any{"projectId": proj.ID}},
		},
	}, nil
}

func (s *Service) execDramaRoughCut(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	rawMedia := strArg(args, "mediaDir", "path", "inputDir", "folder")
	if rawMedia == "" {
		return nil, errors.New("请提供剧集素材文件夹路径 mediaDir")
	}
	scanned, err := s.ResolveAndScanPath(uid, rawMedia)
	if err != nil {
		return nil, err
	}
	mediaDir := scanned.RootPath
	if !scanned.IsDir {
		mediaDir = filepath.Dir(scanned.RootPath)
	}
	mode := strings.ToLower(strArg(args, "mode"))
	if mode != "overseas" {
		mode = "domestic"
	}
	ratio := normalizeRatioArg(strArg(args, "ratio", "aspectRatio"))
	title := strArg(args, "title")
	if title == "" {
		title = filepath.Base(mediaDir)
	}
	scriptPath := strArg(args, "scriptPath")
	if scriptPath == "" && len(scanned.ScriptFiles) > 0 {
		scriptPath = scanned.ScriptFiles[0]
	} else if scriptPath == "" && len(scanned.SubtitleFiles) > 0 {
		scriptPath = scanned.SubtitleFiles[0]
	}
	outDir := strArg(args, "outputDir", "exportDraftDir")
	if outDir == "" {
		outDir = filepath.Join(mediaDir, "roughcut_output")
	}

	res, err := s.deps.Editing.RunDramaRoughCut(ctx, uid, editing.RoughCutRequest{
		Mode:              mode,
		Title:             title,
		Ratio:             ratio,
		MediaDir:          mediaDir,
		ScriptPath:        scriptPath,
		ScriptText:        strArg(args, "scriptText"),
		OutputDir:         outDir,
		ExportDraftDir:    outDir,
		ExportSRT:         true,
		CreateEditProject: true,
	})
	if err != nil {
		return nil, err
	}
	var outPaths []string
	if outDir != "" {
		outPaths = append(outPaths, outDir)
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "drama-roughcut",
		Summary:       fmt.Sprintf("已完成剧集「%s」粗剪（模式: %s，画幅: %s），输出目录: %s", title, mode, ratio, outDir),
		OutputPaths:   outPaths,
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.roughCut", Payload: res},
			{Type: "open_tool", ToolID: "drama-roughcut"},
		},
	}, nil
}

func (s *Service) execProductionWorkflow(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	rawInput := strArg(args, "inputDir", "path", "mediaDir")
	if rawInput == "" {
		return nil, errors.New("请提供剧集母片文件夹路径 inputDir")
	}
	scanned, err := s.ResolveAndScanPath(uid, rawInput)
	if err != nil {
		return nil, err
	}
	inputDir := scanned.RootPath
	if !scanned.IsDir {
		inputDir = filepath.Dir(scanned.RootPath)
	}
	title := strArg(args, "title")
	if title == "" {
		title = filepath.Base(inputDir)
	}
	outBase := strArg(args, "outputDir")
	if outBase == "" {
		outBase = filepath.Join(inputDir, "workflow_output")
	}
	ratio := normalizeRatioArg(strArg(args, "ratio", "splitRatio"))
	epCount := intArg(args, 3, "episodeCount")

	cp, err := s.deps.Editing.RunProductionWorkflow(ctx, uid, editing.ProductionWorkflowRequest{
		Title:            title,
		InputDir:         inputDir,
		MakeSplit:        true,
		SplitMode:        "firstTen",
		FirstTenMin:      150,
		EpisodeCount:     epCount,
		SkipEpisodeCover: true,
		SplitRatio:       ratio,
		SplitOutputDir:   filepath.Join(outBase, "split"),
		Trailer:          boolArg(args, true, "trailer"),
		TrailerMode:      "fixed",
		TrailerMinSec:    15,
		TrailerCount:     1,
		TrailerRatio:     ratio,
		TrailerOutputDir: filepath.Join(outBase, "trailer"),
		Promote:          boolArg(args, false, "promote"),
		PromoteMode:      "fixed",
		PromoteMinSec:    20,
		PromoteCount:     1,
		PromoteRatio:     ratio,
		PromoteOutputDir: filepath.Join(outBase, "promote"),
		Quality2K:        boolArg(args, true, "quality2k"),
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "production-workflow",
		Summary:       fmt.Sprintf("剧集制作工作流「%s」执行完成，输出目录: %s", title, outBase),
		OutputPaths:   []string{outBase},
		Data:          cp,
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.workflowCheckpoint", Payload: cp},
			{Type: "open_tool", ToolID: "production-workflow"},
		},
	}, nil
}

func (s *Service) execSeriesEpisodeSplit(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	rawPath := strArg(args, "path", "videoPath", "draftDir", "inputPath")
	if rawPath == "" {
		return nil, errors.New("请提供待分集的视频路径或剪映草稿路径 path")
	}
	scanned, err := s.ResolveAndScanPath(uid, rawPath)
	if err != nil {
		return nil, err
	}
	mode := strArg(args, "mode")
	durSec := floatArg(args, 0, "targetDurationSec", "durationSec", "seconds")
	cnt := intArg(args, 0, "targetCount", "count", "episodes")
	if mode == "" {
		if cnt > 0 {
			mode = "by_count"
		} else {
			mode = "by_duration"
			if durSec <= 0 {
				durSec = 90
			}
		}
	}

	splitReq := editing.FlexibleSplitRequest{
		Mode:               mode,
		TargetDurationSec:  durSec,
		TargetCount:        cnt,
		DramaTitle:         strArg(args, "dramaTitle", "title"),
		StartEpisodeNumber: intArg(args, 1, "startEpisodeNumber"),
		EnableVAD:          true,
	}
	outDir := strArg(args, "outputDir")
	if len(scanned.DraftDirs) > 0 {
		splitReq.DraftDir = scanned.DraftDirs[0]
		if outDir == "" {
			outDir = filepath.Join(filepath.Dir(scanned.DraftDirs[0]), filepath.Base(scanned.DraftDirs[0])+"_分集结果")
		}
	} else if len(scanned.VideoFiles) > 0 {
		splitReq.VideoPath = scanned.VideoFiles[0]
		if outDir == "" {
			outDir = filepath.Join(filepath.Dir(scanned.VideoFiles[0]), "episodes_split")
		}
	} else {
		return nil, errors.New("该路径下未找到可分集的视频文件或剪映草稿")
	}
	if splitReq.DramaTitle == "" {
		splitReq.DramaTitle = strings.TrimSuffix(filepath.Base(scanned.RootPath), filepath.Ext(scanned.RootPath))
	}

	plan, err := s.deps.Editing.PlanFlexibleEpisodeSplit(uid, splitReq)
	if err != nil {
		return nil, err
	}
	execRes, err := s.deps.Editing.ExecuteFlexibleEpisodeSplit(uid, editing.FlexibleSplitExecuteRequest{
		FlexibleSplitRequest: splitReq,
		OutputDir:            outDir,
		Episodes:             plan.Episodes,
		ExportVideos:         boolArg(args, true, "exportVideos"),
		AllowOverwrite:       true,
		AllowWhileRunning:    true,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "series-workflow",
		Summary:       fmt.Sprintf("已按 %s 模式智能拆分为 %d 集（防切嘴气口对齐已启用），输出至: %s", mode, len(plan.Episodes), outDir),
		OutputPaths:   []string{outDir},
		Data:          map[string]any{"plan": plan, "result": execRes},
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.flexibleSplit", Payload: map[string]any{"plan": plan, "result": execRes}},
			{Type: "open_tool", ToolID: "series-workflow"},
		},
	}, nil
}

func (s *Service) execSmartMix(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	rawDir := strArg(args, "mediaDir", "path", "folder")
	if rawDir == "" {
		return nil, errors.New("请提供混剪素材目录 mediaDir")
	}
	scanned, err := s.ResolveAndScanPath(uid, rawDir)
	if err != nil {
		return nil, err
	}
	mediaDir := scanned.RootPath
	if !scanned.IsDir {
		mediaDir = filepath.Dir(scanned.RootPath)
	}
	outDir := strArg(args, "outputDir")
	if outDir == "" {
		outDir = filepath.Join(mediaDir, "smart_mix_out")
	}
	mixMode := strArg(args, "mixMode")
	if mixMode == "" {
		mixMode = "highlight"
	}
	musicPath := strArg(args, "musicPath", "bgmPath")
	if musicPath == "" && len(scanned.AudioFiles) > 0 {
		musicPath = scanned.AudioFiles[0]
		if strArg(args, "mixMode") == "" {
			mixMode = "beat_sync"
		}
	}
	ratio := normalizeRatioArg(strArg(args, "ratio", "aspectRatio"))
	targetSec := floatArg(args, 30, "targetSec", "durationSec")
	variants := intArg(args, 2, "variantCount", "count")

	res, err := s.deps.Editing.PlanSmartMix(ctx, uid, editing.SmartMixRequest{
		MediaDir:          mediaDir,
		MediaPaths:        scanned.VideoFiles,
		MusicPath:         musicPath,
		MixMode:           mixMode,
		DurationMode:      "fixed",
		TargetSec:         targetSec,
		HighlightPercent:  60,
		Ratio:             ratio,
		VariantCount:      variants,
		CreateEditProject: true,
		ExportDraftDir:    outDir,
		ExportMP4:         boolArg(args, false, "exportMp4"),
		OutputDir:         outDir,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "smart-mix",
		Summary:       fmt.Sprintf("已完成智能混剪（模式: %s，画幅: %s，共生成 %d 套去重方案），输出至: %s", mixMode, ratio, len(res.Variants), outDir),
		OutputPaths:   []string{outDir},
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.smartMixResult", Payload: res},
			{Type: "open_tool", ToolID: "smart-mix"},
		},
	}, nil
}

func (s *Service) execJianyingBatch(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	root := strArg(args, "draftsRoot", "path", "folder")
	if root == "" {
		return nil, errors.New("请提供剪映草稿根目录 draftsRoot")
	}
	items, err := s.deps.Editing.ScanJianyingDrafts(uid, root)
	if err != nil {
		return nil, err
	}
	scanOnly := boolArg(args, false, "scanOnly")
	targetRatio := strArg(args, "targetRatio", "ratio")
	hasGain := args["voiceGainDb"] != nil
	fontSize := floatArg(args, 0, "unifiedFontSize")
	cleanSub := boolArg(args, false, "cleanSubtitles")
	relocNew := strArg(args, "relocateNewDir")

	if scanOnly || (targetRatio == "" && !hasGain && fontSize <= 0 && !cleanSub && relocNew == "") {
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "jianying-batch",
			Summary:       fmt.Sprintf("已扫描剪映草稿目录 %s，共发现 %d 个草稿", root, len(items)),
			Data:          map[string]any{"drafts": items},
			ClientCommands: []ClientCommand{
				{Type: "store_sync", Target: "editing.batchDrafts", Payload: items},
				{Type: "open_tool", ToolID: "jianying-batch"},
			},
		}, nil
	}

	var gainPtr *float64
	if hasGain {
		g := floatArg(args, 0, "voiceGainDb")
		gainPtr = &g
	}
	applyRes, err := s.deps.Editing.ApplyJianyingBatch(uid, editing.JianyingBatchApplyRequest{
		DraftsRoot:        root,
		CreateBackup:      true,
		TargetRatio:       targetRatio,
		VoiceGainDB:       gainPtr,
		CleanSubtitles:    cleanSub,
		UnifiedFontSize:   fontSize,
		RelocateOldPrefix: strArg(args, "relocateOldPrefix"),
		RelocateNewDir:    relocNew,
		AllowWhileRunning: true,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "jianying-batch",
		Summary:       fmt.Sprintf("已完成 %d 个剪映草稿的一键批处理（自动备份已创建）", len(items)),
		Data:          map[string]any{"drafts": items, "result": applyRes},
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.batchLastResult", Payload: applyRes},
			{Type: "open_tool", ToolID: "jianying-batch"},
		},
	}, nil
}

func (s *Service) execJianyingDraftSplit(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	draftDir := strArg(args, "draftDir", "path")
	if draftDir == "" {
		return nil, errors.New("请提供剪映总草稿目录 draftDir")
	}
	insp, err := s.deps.Editing.InspectDraftSplit(uid, editing.DraftSplitInspectRequest{
		DraftDir:               draftDir,
		MergeFirstContinuation: boolArg(args, true, "mergeFirstContinuation"),
		FirstTenMinSec:         intArg(args, 120, "firstTenMinSec"),
		StartEpisodeNumber:     intArg(args, 1, "startEpisodeNumber"),
		EnableVAD:              true,
	})
	if err != nil {
		return nil, err
	}
	if boolArg(args, false, "inspectOnly") {
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "jianying-draft-split",
			Summary:       fmt.Sprintf("已扫描剪映总草稿，共识别出 %d 集拆分点", len(insp.Episodes)),
			Data:          insp,
			ClientCommands: []ClientCommand{
				{Type: "store_sync", Target: "editing.splitInspect", Payload: insp},
				{Type: "open_tool", ToolID: "jianying-draft-split"},
			},
		}, nil
	}
	outDir := strArg(args, "outputDir")
	if outDir == "" {
		outDir = filepath.Join(filepath.Dir(draftDir), filepath.Base(draftDir)+"_拆分单集")
	}
	title := strArg(args, "dramaTitle", "title")
	if title == "" {
		title = filepath.Base(draftDir)
	}
	execRes, err := s.deps.Editing.ExecuteDraftSplit(uid, editing.DraftSplitExecuteRequest{
		DraftDir:       draftDir,
		OutputDir:      outDir,
		DramaTitle:     title,
		Episodes:       insp.Episodes,
		AllowOverwrite: true,
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "jianying-draft-split",
		Summary:       fmt.Sprintf("剪映总草稿已无损拆分为 %d 个单集草稿，输出目录: %s", len(insp.Episodes), outDir),
		OutputPaths:   []string{outDir},
		Data:          map[string]any{"inspect": insp, "result": execRes},
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.splitExecResult", Payload: execRes},
			{Type: "open_tool", ToolID: "jianying-draft-split"},
		},
	}, nil
}

func (s *Service) execJianyingDraftLibrary(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	act := strings.ToLower(strArg(args, "action"))
	if act == "" {
		if strArg(args, "draftDir", "path") != "" {
			act = "archive"
		} else {
			act = "overview"
		}
	}

	switch act {
	case "archive":
		dir := strArg(args, "draftDir", "path")
		entry, err := s.deps.Editing.ArchiveDraftToLibrary(uid, editing.ArchiveDraftRequest{
			DraftDir:     dir,
			DramaTitle:   strArg(args, "dramaTitle", "title"),
			EpisodeLabel: strArg(args, "episodeLabel"),
			Author:       actor.DisplayName,
		})
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "jianying-draft-library",
			Summary:       fmt.Sprintf("已将草稿「%s」SHA-256 校验归档至共享库（ID: %s）", entry.DraftName, entry.ID),
			Data:          entry,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "jianying-draft-library"},
			},
		}, nil
	case "restore":
		restored, err := s.deps.Editing.RestoreDraftFromLibrary(uid, strArg(args, "archiveId"), strArg(args, "targetDraftsRoot"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "jianying-draft-library",
			Summary:       "草稿已从共享库还原至: " + restored,
			OutputPaths:   []string{restored},
			Data:          map[string]any{"restoredPath": restored},
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "jianying-draft-library"},
			},
		}, nil
	case "recycle":
		rec, err := s.deps.Editing.RecycleDraftSafely(uid, strArg(args, "draftDir", "path"), strArg(args, "reason"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "jianying-draft-library",
			Summary:       fmt.Sprintf("草稿「%s」已安全移入回收站（可随时恢复）", rec.DraftName),
			Data:          rec,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "jianying-draft-library"},
			},
		}, nil
	case "recover":
		rec, err := s.deps.Editing.RecoverRecycledDraft(uid, strArg(args, "recycleId"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "jianying-draft-library",
			Summary:       fmt.Sprintf("已恢复回收站草稿「%s」", rec.DraftName),
			Data:          rec,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "jianying-draft-library"},
			},
		}, nil
	default:
		ov, err := s.deps.Editing.ScanDraftLibraryOverview(uid, strArg(args, "draftsRoot"))
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "jianying-draft-library",
			Summary:       "已加载剪映草稿搬家共享库总览",
			Data:          ov,
			ClientCommands: []ClientCommand{
				{Type: "store_sync", Target: "editing.libraryOverview", Payload: ov},
				{Type: "open_tool", ToolID: "jianying-draft-library"},
			},
		}, nil
	}
}

func (s *Service) execReplaceFirstFrame(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	videoDir := strArg(args, "videoDir", "path")
	coverDir := strArg(args, "coverDir")
	if videoDir == "" || coverDir == "" {
		return nil, errors.New("请同时提供视频目录 videoDir 与封面图片目录 coverDir")
	}
	if boolArg(args, false, "previewOnly") {
		pairs, err := s.deps.Editing.PreviewFirstFramePairs(uid, videoDir, coverDir)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "first-frame",
			Summary:       fmt.Sprintf("已配对 %d 组视频与首帧封面", len(pairs)),
			Data:          map[string]any{"pairs": pairs},
			ClientCommands: []ClientCommand{
				{Type: "store_sync", Target: "editing.firstFramePairs", Payload: pairs},
				{Type: "open_tool", ToolID: "first-frame"},
			},
		}, nil
	}
	outDir := strArg(args, "outputDir")
	if outDir == "" {
		outDir = filepath.Join(videoDir, "first_frame_replaced")
	}
	res, err := s.deps.Editing.ExecuteFirstFrameBatch(ctx, uid, editing.FirstFrameExecuteRequest{
		VideoDir:      videoDir,
		CoverDir:      coverDir,
		OutputDir:     outDir,
		Mode:          "ffmpeg",
		Ratio:         normalizeRatioArg(strArg(args, "ratio")),
		ScaleMode:     "fill",
		OperationMode: "replace",
	})
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "first-frame",
		Summary:       fmt.Sprintf("已完成批量首帧封面替换，输出目录: %s", outDir),
		OutputPaths:   []string{outDir},
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.firstFrameResult", Payload: res},
			{Type: "open_tool", ToolID: "first-frame"},
		},
	}, nil
}

func (s *Service) execDetectVideoBorders(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	target := strArg(args, "targetPath", "path", "videoDir", "folder")
	if target == "" {
		return nil, errors.New("请提供待检测黑边的视频文件或目录路径 targetPath")
	}
	scanned, err := s.ResolveAndScanPath(uid, target)
	if err != nil {
		return nil, err
	}
	results, err := s.deps.Editing.ScanVideoBorders(ctx, uid, editing.VideoBorderScanRequest{
		TargetPath:            scanned.RootPath,
		SampleIntervalSeconds: floatArg(args, 2.0, "sampleIntervalSeconds"),
		BlackThreshold:        18,
		PureBlackThreshold:    18,
		MinimumBorderPixels:   4,
		MinimumBorderFraction: 0.90,
	})
	if err != nil {
		return nil, err
	}
	issueCount := 0
	for _, r := range results {
		if r != nil && (len(r.Incidents) > 0 || r.Status == "发现黑边") {
			issueCount++
		}
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "video-border-detector",
		Summary:       fmt.Sprintf("黑边检测完成：共扫描 %d 个视频，发现 %d 个存在纯黑边/黑帧异常", len(results), issueCount),
		Data:          map[string]any{"results": results, "issueCount": issueCount},
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.borderResults", Payload: results},
			{Type: "open_tool", ToolID: "video-border-detector"},
		},
	}, nil
}

func (s *Service) execSequenceRename(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	if txID := strArg(args, "rollbackTxId", "transactionId"); txID != "" {
		tx, err := s.deps.Editing.RollbackSequenceRename(uid, txID)
		if err != nil {
			return nil, err
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "video-sequence-rename",
			Summary:       fmt.Sprintf("已原子回滚重命名事务 %s（共恢复 %d 个文件）", tx.ID, tx.ItemCount),
			Data:          tx,
			ClientCommands: []ClientCommand{
				{Type: "open_tool", ToolID: "video-sequence-rename"},
			},
		}, nil
	}

	folder := strArg(args, "folderPath", "path", "dir")
	if folder == "" {
		return nil, errors.New("请提供待顺序重命名的文件夹路径 folderPath")
	}
	scanned, err := s.ResolveAndScanPath(uid, folder)
	if err != nil {
		return nil, err
	}
	targetDir := scanned.RootPath
	if !scanned.IsDir {
		targetDir = filepath.Dir(scanned.RootPath)
	}
	dramaName := strArg(args, "dramaName", "prefix", "title")
	if dramaName == "" {
		dramaName = filepath.Base(targetDir)
	}
	namingMode := strArg(args, "namingMode")
	if namingMode == "" {
		namingMode = "drama_episode"
	}
	req := editing.SequenceRenameRequest{
		SourceFolders: []string{targetDir},
		RenameInPlace: true,
		NamingMode:    namingMode,
		DramaName:     dramaName,
		Prefix:        dramaName,
		StartNumber:   intArg(args, 1, "startNumber"),
		Padding:       intArg(args, 2, "padding"),
	}
	if boolArg(args, false, "previewOnly") {
		plan, pErr := s.deps.Editing.PreviewSequenceRename(uid, req)
		if pErr != nil {
			return nil, pErr
		}
		return &ToolExecutionOutput{
			OK:            true,
			CatalogToolID: "video-sequence-rename",
			Summary:       fmt.Sprintf("已生成 %d 个视频的顺序重命名预览方案", len(plan.Items)),
			Data:          plan,
			ClientCommands: []ClientCommand{
				{Type: "store_sync", Target: "editing.renamePlan", Payload: plan},
				{Type: "open_tool", ToolID: "video-sequence-rename"},
			},
		}, nil
	}
	tx, plan, err := s.deps.Editing.ExecuteSequenceRename(uid, req)
	if err != nil {
		return nil, err
	}
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "video-sequence-rename",
		Summary:       fmt.Sprintf("已完成 %d 个视频按集数顺序重命名（事务 ID: %s，支持一键回滚）", tx.ItemCount, tx.ID),
		OutputPaths:   []string{targetDir},
		Data:          map[string]any{"transaction": tx, "plan": plan},
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.renamePlan", Payload: plan},
			{Type: "open_tool", ToolID: "video-sequence-rename"},
		},
	}, nil
}

func (s *Service) execJianyingBatchMigrate(ctx context.Context, actor Actor, args map[string]any) (*ToolExecutionOutput, error) {
	if s.deps.Editing == nil {
		return nil, errors.New("剪辑微内核服务未初始化")
	}
	uid := normalizeUserID(actor.UserID)
	targetRoot := strArg(args, "targetRoot", "outputDir", "destDir")
	if targetRoot == "" {
		return nil, errors.New("请提供目标迁移磁盘目录 targetRoot（如 D:\\JianyingMigratedDrafts）")
	}

	var draftPaths []string
	seen := map[string]bool{}
	addDraft := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			draftPaths = append(draftPaths, trimmed)
		}
	}

	switch raw := args["draftPaths"].(type) {
	case []string:
		for _, p := range raw {
			addDraft(p)
		}
	case []any:
		for _, v := range raw {
			if sVal, ok := v.(string); ok {
				addDraft(sVal)
			}
		}
	}
	if single := strArg(args, "draftDir", "draftPath"); single != "" {
		addDraft(single)
	}

	if len(draftPaths) == 0 {
		srcRoot := strArg(args, "sourceRoot", "draftsRoot", "path")
		if srcRoot != "" {
			scanned, err := s.ResolveAndScanPath(uid, srcRoot)
			if err != nil {
				return nil, err
			}
			for _, d := range scanned.DraftDirs {
				if fi, lErr := os.Lstat(d); lErr == nil && fi.Mode()&os.ModeSymlink != 0 {
					continue
				}
				addDraft(d)
			}
		} else if s.mode == "local" {
			env := s.deps.Editing.DiscoverEditingTools()
			for _, root := range env.JianyingDraftRoots {
				scanned, err := s.ResolveAndScanPath(uid, root)
				if err != nil || scanned == nil {
					continue
				}
				for _, d := range scanned.DraftDirs {
					if fi, lErr := os.Lstat(d); lErr == nil && fi.Mode()&os.ModeSymlink != 0 {
						continue
					}
					addDraft(d)
				}
			}
		}
	}
	if len(draftPaths) == 0 {
		return nil, errors.New("未找到可迁移的剪映草稿目录，请提供 draftPaths 或 sourceRoot")
	}

	res, err := s.deps.Editing.BatchMigrateDrafts(uid, editing.BatchMigrateDraftsRequest{
		DraftPaths:       draftPaths,
		TargetRoot:       targetRoot,
		CreateJunction:   boolArg(args, true, "createJunction"),
		RegisterJianying: boolArg(args, false, "registerJianying"),
	})
	if err != nil {
		return nil, err
	}

	var outPaths []string
	for _, it := range res.Items {
		if it.TargetPath != "" {
			outPaths = append(outPaths, it.TargetPath)
		}
	}
	freedMB := float64(res.FreedBytes) / (1024.0 * 1024.0)
	return &ToolExecutionOutput{
		OK:            true,
		CatalogToolID: "jianying-draft-library",
		Summary:       fmt.Sprintf("已无损迁移 %d 个剪映草稿至 %s（释放原盘空间 %.2f MB，原路径目录联接已就绪）", res.MigratedCount, targetRoot, freedMB),
		OutputPaths:   outPaths,
		Data:          res,
		ClientCommands: []ClientCommand{
			{Type: "store_sync", Target: "editing.draftMigrate", Payload: res},
			{Type: "open_tool", ToolID: "jianying-draft-library"},
		},
	}, nil
}

func normalizeRatioArg(raw string) string {
	r := strings.TrimSpace(raw)
	switch r {
	case "9:16", "16:9", "4:5", "1:1", "3:4", "4:3", "21:9":
		return r
	}
	if strings.Contains(r, "横") {
		return "16:9"
	}
	return "9:16"
}
