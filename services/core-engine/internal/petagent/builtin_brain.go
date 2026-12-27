package petagent

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
)

var (
	reQuotedPath  = regexp.MustCompile(`["'“”‘’「」『』]((?:[A-Za-z]:[\\/]|\\\\|/)[^"'“”‘’「」『』]+)["'“”‘’「」『』]`)
	reWinPath     = regexp.MustCompile(`([A-Za-z]:[\\/][^\s"'“”‘’「」，。！？；,!?;]+)`)
	reUNCPath     = regexp.MustCompile(`(\\\\[^\s"'“”‘’「」，。！？；,!?;]+)`)
	reUnixPath    = regexp.MustCompile(`((?:/(?:home|tmp|var|mnt|opt|data|root|Users|Volumes|workspaces|media)|\.{1,2}/)[^\s"'“”‘’「」，。！？；,!?;]*)`)
	reDurationSec = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(秒|分钟|分)`)
	reEpisodeCnt  = regexp.MustCompile(`(\d+)\s*集`)
	reTimeHHMM    = regexp.MustCompile(`(\d{1,2})[:：点时](\d{1,2})?`)
	reSizePx      = regexp.MustCompile(`(\d{3})\s*(?:px|像素)`)
	reRedeemCode  = regexp.MustCompile(`([A-Za-z0-9]{3,}-[A-Za-z0-9-]{4,})`)
	reHttpURL     = regexp.MustCompile(`(https?://[^\s"'，。！？；]+)`)
)

// extractPathsFromText extracts one or more local/sandbox paths mentioned in natural language.
func extractPathsFromText(text, contextPath string) []string {
	var found []string
	seen := map[string]bool{}
	add := func(p string) {
		cleaned := strings.Trim(strings.TrimSpace(p), `"'“”‘’「」『』，。！？；,!?;`)
		if cleaned == "" || seen[cleaned] {
			return
		}
		seen[cleaned] = true
		found = append(found, cleaned)
	}
	if strings.TrimSpace(contextPath) != "" {
		add(contextPath)
	}
	for _, m := range reQuotedPath.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, m := range reWinPath.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, m := range reUNCPath.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, m := range reUnixPath.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	return found
}

func extractRatioFromText(text string) string {
	for _, r := range []string{"9:16", "16:9", "4:5", "1:1", "21:9", "3:4", "4:3"} {
		if strings.Contains(text, r) {
			return r
		}
	}
	if strings.Contains(text, "横屏") {
		return "16:9"
	}
	if strings.Contains(text, "竖屏") {
		return "9:16"
	}
	return ""
}

func extractColonPayload(text string) string {
	for _, sep := range []string{"：", ":"} {
		if idx := strings.Index(text, sep); idx >= 0 && idx+len(sep) < len(text) {
			candidate := strings.TrimSpace(text[idx+len(sep):])
			// Ignore Windows drive letters like D:\
			if len(candidate) > 0 && candidate[0] != '\\' && candidate[0] != '/' {
				return candidate
			}
		}
	}
	return ""
}

var reCompoundSplit = regexp.MustCompile(`(?:[；;\n]+|[，,]\s*(?:顺便|再帮我|然后再|然后|同时|另外|并且|接着|再)\s*)`)

// planBuiltinToolCalls deterministically maps single or multi-channel compound instructions into real AgentToolSpec calls.
func (s *Service) planBuiltinToolCalls(userText, contextPath string) ([]ToolCall, string) {
	msg := strings.TrimSpace(userText)
	if msg == "" && strings.TrimSpace(contextPath) == "" {
		return nil, "wave"
	}

	allPaths := extractPathsFromText(msg, contextPath)
	sharedPrimaryPath := contextPath
	if len(allPaths) > 0 {
		sharedPrimaryPath = allPaths[0]
	}

	// Check if user issued a multi-channel compound instruction (e.g. "粗剪 X，顺便检测黑边，再记一条备忘录：...")
	clauses := reCompoundSplit.Split(msg, -1)
	if len(clauses) >= 2 {
		var combined []ToolCall
		seenKey := map[string]bool{}
		finalAction := "wave"
		for _, rawClause := range clauses {
			c := strings.TrimSpace(rawClause)
			if c == "" {
				continue
			}
			subCalls, subAct := s.planSingleClauseToolCalls(c, sharedPrimaryPath)
			for _, sc := range subCalls {
				// Avoid falling back to generic edit_video_project for non-editing sub-clauses that merely inherited sharedPrimaryPath
				if sc.Name == "edit_video_project" && len(extractPathsFromText(c, "")) == 0 && !containsAny(strings.ToLower(c), "剪辑", "精剪", "去气口", "变速") {
					continue
				}
				dedupKey := fmt.Sprintf("%s:%v", sc.Name, sc.Arguments)
				if !seenKey[dedupKey] {
					seenKey[dedupKey] = true
					combined = append(combined, sc)
					if subAct == "focus" || subAct == "jump" {
						finalAction = subAct
					}
				}
			}
		}
		if len(combined) >= 2 {
			return combined, finalAction
		}
	}

	return s.planSingleClauseToolCalls(msg, contextPath)
}

func (s *Service) planSingleClauseToolCalls(userText, contextPath string) ([]ToolCall, string) {
	msg := strings.TrimSpace(userText)
	low := strings.ToLower(msg)
	paths := extractPathsFromText(msg, contextPath)
	primaryPath := ""
	secondPath := ""
	if len(paths) > 0 {
		primaryPath = paths[0]
	}
	if len(paths) > 1 {
		secondPath = paths[1]
	}
	ratio := extractRatioFromText(msg)

	makeCall := func(name string, args map[string]any) []ToolCall {
		return []ToolCall{{
			ID:        newShortID("call"),
			Name:      name,
			Arguments: args,
		}}
	}

	// 0. High-priority explicit framing intents (where message payload may mention editing terms like "粗剪"/"分集")
	if containsAny(low, "备忘录", "记一下", "记一条", "添加笔记", "新建备忘") {
		content := extractColonPayload(msg)
		act := "list"
		if content != "" || containsAny(low, "记一下", "记一条", "新建备忘", "添加笔记") {
			act = "save"
			if content == "" {
				content = msg
			}
		}
		return makeCall("memo_knowledge_manage", map[string]any{
			"action":  act,
			"content": content,
		}), "wave"
	}
	if containsAny(low, "今日任务", "工作任务", "添加任务", "日报回执") {
		payload := extractColonPayload(msg)
		act := "list"
		if payload != "" || strings.Contains(low, "添加") {
			act = "add"
			if payload == "" {
				payload = msg
			}
		}
		phase := "AM"
		if strings.Contains(low, "下午") {
			phase = "PM"
		}
		return makeCall("daily_work_manage", map[string]any{
			"action": act,
			"title":  payload,
			"phase":  phase,
		}), "wave"
	}
	if containsAny(low, "发消息", "全员群", "在群里说", "发送消息") {
		payload := extractColonPayload(msg)
		return makeCall("team_chat_action", map[string]any{
			"content":    payload,
			"standalone": strings.Contains(low, "独立窗口"),
		}), "wave"
	}
	if containsAny(low, "bug反馈", "问题反馈", "提交反馈", "报个bug") {
		payload := extractColonPayload(msg)
		return makeCall("bug_feedback_submit", map[string]any{
			"title": payload,
			"steps": msg,
		}), "wave"
	}
	if strings.HasPrefix(low, "配音") || strings.HasPrefix(low, "合成语音") || strings.HasPrefix(low, "念一下") || containsAny(low, "合成一句配音", "帮我配音") {
		payload := extractColonPayload(msg)
		act := "status"
		if payload != "" {
			act = "synthesize"
		}
		return makeCall("tts_voice_studio", map[string]any{
			"action": act,
			"text":   payload,
		}), "wave"
	}
	if (containsAny(low, "审片", "批注", "修改意见") && containsAny(low, "导入时间轴", "导入剪辑", "导入剪映", "导出到时间轴", "导出时间轴", "同步时间轴")) ||
		containsAny(low, "批注一键导入", "审片批注导入") {
		target := "huahua_edit"
		if strings.Contains(low, "剪映") {
			target = "jianying_draft"
		}
		return makeCall("review_import_to_timeline", map[string]any{
			"target":   target,
			"draftDir": primaryPath,
		}), "focus"
	}

	// 1. Video Editing & Post-Production (12 tools)
	if containsAny(low, "黑边", "黑帧", "border") {
		return makeCall("detect_video_black_borders", map[string]any{"targetPath": primaryPath}), "focus"
	}
	if containsAny(low, "重命名", "批量改名", "顺序改名", "回滚改名") {
		return makeCall("rename_video_sequence", map[string]any{"folderPath": primaryPath}), "focus"
	}
	if containsAny(low, "首帧", "替换封面帧") && primaryPath != "" {
		return makeCall("replace_video_first_frame", map[string]any{
			"videoDir": primaryPath,
			"coverDir": chooseNonEmpty(secondPath, primaryPath),
			"ratio":    chooseNonEmpty(ratio, "9:16"),
		}), "focus"
	}
	if containsAny(low, "草稿分集", "拆分草稿", "总草稿拆分") {
		return makeCall("jianying_draft_split", map[string]any{
			"draftDir":  primaryPath,
			"outputDir": secondPath,
		}), "focus"
	}
	if containsAny(low, "无损迁移", "迁移草稿", "草稿迁移", "腾出c盘", "腾c盘", "腾空间", "迁到d盘", "迁到e盘") {
		srcPath := ""
		dstPath := primaryPath
		if secondPath != "" {
			srcPath = primaryPath
			dstPath = secondPath
		}
		return makeCall("jianying_batch_migrate", map[string]any{
			"sourceRoot":     srcPath,
			"targetRoot":     dstPath,
			"createJunction": true,
		}), "focus"
	}
	if containsAny(low, "草稿共享库", "归档草稿", "还原草稿", "回收草稿", "草稿搬家") {
		act := "overview"
		if strings.Contains(low, "归档") && primaryPath != "" {
			act = "archive"
		} else if strings.Contains(low, "回收") && primaryPath != "" {
			act = "recycle"
		}
		return makeCall("jianying_draft_library", map[string]any{
			"action":   act,
			"draftDir": primaryPath,
		}), "focus"
	}
	if containsAny(low, "剪映一键处理", "批量改草稿", "扫描剪映草稿", "重定位草稿") {
		return makeCall("jianying_batch_process", map[string]any{
			"draftsRoot":  primaryPath,
			"targetRatio": ratio,
		}), "focus"
	}
	if containsAny(low, "混剪", "卡点视频", "smart mix") {
		dur := 30.0
		if m := reDurationSec.FindStringSubmatch(msg); len(m) > 2 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				if strings.HasPrefix(m[2], "分") {
					dur = v * 60
				} else {
					dur = v
				}
			}
		}
		return makeCall("smart_mix_videos", map[string]any{
			"mediaDir":  primaryPath,
			"targetSec": dur,
			"ratio":     chooseNonEmpty(ratio, "9:16"),
			"outputDir": secondPath,
		}), "focus"
	}
	if containsAny(low, "分集", "切集", "拆成") && !strings.Contains(low, "草稿分集") {
		args := map[string]any{"path": primaryPath, "outputDir": secondPath}
		if m := reDurationSec.FindStringSubmatch(msg); len(m) > 2 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				if strings.HasPrefix(m[2], "分") {
					args["targetDurationSec"] = v * 60
				} else {
					args["targetDurationSec"] = v
				}
				args["mode"] = "by_duration"
			}
		} else if m := reEpisodeCnt.FindStringSubmatch(msg); len(m) > 1 {
			if c, err := strconv.Atoi(m[1]); err == nil && c > 0 {
				args["targetCount"] = c
				args["mode"] = "by_count"
			}
		}
		return makeCall("series_episode_split", args), "focus"
	}
	if containsAny(low, "制作工作流", "预告片", "推剧切片") && primaryPath != "" {
		return makeCall("production_workflow_run", map[string]any{
			"inputDir":  primaryPath,
			"outputDir": secondPath,
			"ratio":     chooseNonEmpty(ratio, "9:16"),
		}), "focus"
	}
	if containsAny(low, "粗剪", "roughcut", "海外漫剧") {
		mode := "domestic"
		if containsAny(low, "海外", "双语", "英文", "overseas") {
			mode = "overseas"
		}
		return makeCall("drama_roughcut_run", map[string]any{
			"mediaDir":  primaryPath,
			"mode":      mode,
			"ratio":     chooseNonEmpty(ratio, "9:16"),
			"outputDir": secondPath,
		}), "focus"
	}
	// A media path under .codex is not an explicit request for the Codex editor.
	intent := low
	for _, path := range paths {
		intent = strings.ReplaceAll(intent, strings.ToLower(path), " ")
	}
	if containsAny(intent, "codex", "去重镜头", "ng镜头", "收紧气口") {
		return makeCall("codex_ai_edit", map[string]any{
			"instruction": msg,
			"path":        primaryPath,
		}), "focus"
	}
	if containsAny(low, "剪辑", "剪一下", "剪成", "去静音", "导出剪映", "渲染成片", "剪这个", "帮我剪") {
		return makeCall("edit_video_project", map[string]any{
			"path":           primaryPath,
			"ratio":          chooseNonEmpty(ratio, "9:16"),
			"instruction":    msg,
			"exportJianying": true,
			"renderMp4":      containsAny(low, "渲染", "导出mp4", "生成mp4", "成片"),
			"outputDir":      secondPath,
		}), "focus"
	}

	// 2. AI Creation & Audio (8 tools)
	if containsAny(low, "去字幕", "擦除字幕", "擦字幕", "vsr") {
		return makeCall("remove_video_subtitles", map[string]any{
			"videoPath": primaryPath,
			"outputDir": secondPath,
		}), "focus"
	}
	if containsAny(low, "提取台词", "文案处理", "字幕清洗", "提取文案", "导出word") {
		return makeCall("process_copywriting", map[string]any{
			"filePath":  primaryPath,
			"inputText": extractColonPayload(msg),
			"mode":      "clean_subtitles",
		}), "focus"
	}
	if containsAny(low, "打戏", "武打", "动作提示词", "剑招", "seedance") {
		return makeCall("generate_combat_prompt", map[string]any{
			"storyText": msg,
		}), "focus"
	}
	if containsAny(low, "推荐bgm", "bgm推荐", "配什么音乐", "推荐背景音乐", "推荐配乐") {
		return makeCall("recommend_bgm", map[string]any{
			"scriptExcerpt": msg,
		}), "focus"
	}
	if containsAny(low, "漫剧", "角色一致性") {
		return makeCall("manga_assistant_generate", map[string]any{
			"prompt": msg,
			"ratio":  chooseNonEmpty(ratio, "9:16"),
		}), "focus"
	}
	if containsAny(low, "生成封面", "剧集封面", "海报生成", "photoshop套版", "psd封面") {
		title := extractColonPayload(msg)
		if title == "" {
			title = "短剧海报"
		}
		return makeCall("generate_drama_cover", map[string]any{
			"dramaTitle":  title,
			"aspectRatio": chooseNonEmpty(ratio, "9:16"),
		}), "focus"
	}
	if containsAny(low, "配音", "合成语音", "念一下", "朗读", "index-tts", "voxcpm", "tts") {
		payload := extractColonPayload(msg)
		act := "status"
		if payload != "" {
			act = "synthesize"
		}
		return makeCall("tts_voice_studio", map[string]any{
			"action": act,
			"text":   payload,
		}), "wave"
	}
	if containsAny(low, "洛雪音乐", "音效库", "搜音效", "搜索音效", "音乐库") {
		act := "search"
		if strings.Contains(low, "洛雪") {
			act = "launch_lxmusic"
		}
		return makeCall("audio_library_manage", map[string]any{
			"action": act,
			"query":  extractColonPayload(msg),
		}), "wave"
	}

	// 3. 831 Assistant & Script (6 tools)
	if containsAny(low, "831下载", "定时续点", "831作品", "831状态") {
		return makeCall("assistant831_episode_download", map[string]any{
			"action":  "status",
			"destDir": primaryPath,
		}), "focus"
	}
	if containsAny(low, "添加剧本", "导入剧本") {
		return makeCall("assistant831_add_script", map[string]any{
			"filePath":   primaryPath,
			"manuscript": extractColonPayload(msg),
		}), "focus"
	}
	if containsAny(low, "批量分析", "时长统计", "30分钟分组", "35分钟分组") {
		return makeCall("assistant831_batch_analysis", map[string]any{}), "focus"
	}
	if containsAny(low, "上传资产图", "资产图匹配", "角色立绘匹配") {
		return makeCall("assistant831_asset_upload", map[string]any{
			"folderPath": primaryPath,
		}), "focus"
	}
	if containsAny(low, "剧本下载", "下载剧本", "导出剧本") {
		return makeCall("assistant831_script_download", map[string]any{
			"outputDir": primaryPath,
		}), "focus"
	}
	if containsAny(low, "剧本查看器", "提词器", "搜台词") {
		return makeCall("script_viewer_open", map[string]any{
			"filePath": primaryPath,
			"query":    extractColonPayload(msg),
			"floating": strings.Contains(low, "悬浮") || strings.Contains(low, "置顶"),
		}), "focus"
	}

	// 4. Core Workspace & Studio (15 tools)
	if containsAny(low, "备忘录", "记一下", "记一条", "添加笔记") {
		content := extractColonPayload(msg)
		act := "list"
		if content != "" || containsAny(low, "记一下", "记一条", "新建备忘", "添加笔记") {
			act = "save"
			if content == "" {
				content = msg
			}
		}
		return makeCall("memo_knowledge_manage", map[string]any{
			"action":  act,
			"content": content,
		}), "wave"
	}
	if containsAny(low, "今日任务", "工作任务", "添加任务", "日报回执") {
		payload := extractColonPayload(msg)
		act := "list"
		if payload != "" || strings.Contains(low, "添加") {
			act = "add"
			if payload == "" {
				payload = msg
			}
		}
		phase := "AM"
		if strings.Contains(low, "下午") {
			phase = "PM"
		}
		return makeCall("daily_work_manage", map[string]any{
			"action": act,
			"title":  payload,
			"phase":  phase,
		}), "wave"
	}
	if containsAny(low, "秒薪", "赚了多少", "下班提醒", "工资计时") {
		act := "overview"
		leaveTime := ""
		if strings.Contains(low, "下班提醒") {
			act = "set_leave_reminder"
			if m := reTimeHHMM.FindStringSubmatch(msg); len(m) > 1 {
				hh, _ := strconv.Atoi(m[1])
				mm := 0
				if len(m) > 2 && m[2] != "" {
					mm, _ = strconv.Atoi(m[2])
				}
				leaveTime = fmt.Sprintf("%02d:%02d", hh, mm)
			} else {
				leaveTime = "18:30"
			}
		} else if strings.Contains(low, "暂停") {
			act = "pause_salary"
		}
		return makeCall("workspace_home_overview", map[string]any{
			"action":    act,
			"leaveTime": leaveTime,
		}), "jump"
	}
	if containsAny(low, "红果", "数据日报", "版权续期", "收藏热度") {
		urlStr := ""
		if m := reHttpURL.FindStringSubmatch(msg); len(m) > 1 {
			urlStr = m[1]
		}
		return makeCall("drama_metrics_track", map[string]any{
			"shareUrl": urlStr,
		}), "focus"
	}
	if containsAny(low, "剧集台账", "协作台账", "登记新剧") {
		return makeCall("drama_registry_manage", map[string]any{
			"title": extractColonPayload(msg),
		}), "focus"
	}
	if containsAny(low, "审片", "逐帧批注") {
		return makeCall("review_workspace_manage", map[string]any{
			"folderPath": primaryPath,
		}), "focus"
	}
	if containsAny(low, "费用核算", "成本核算", "核算成本", "算一下成本") {
		return makeCall("cost_ledger_manage", map[string]any{
			"folderPath": primaryPath,
		}), "focus"
	}
	if containsAny(low, "bug反馈", "问题反馈", "提交反馈", "报个bug") {
		payload := extractColonPayload(msg)
		return makeCall("bug_feedback_submit", map[string]any{
			"title": payload,
			"steps": msg,
		}), "wave"
	}
	if containsAny(low, "nas", "共享文件", "共享盘") {
		return makeCall("nas_files_manage", map[string]any{
			"relDir": primaryPath,
		}), "focus"
	}
	if containsAny(low, "热力榜", "剧查查", "爆款音乐榜", "海外剧榜", "海外选品") {
		view := "dashboard"
		if strings.Contains(low, "音乐") {
			view = "music"
		} else if strings.Contains(low, "海外") {
			view = "overseas_bi"
		}
		return makeCall("drama_intel_and_overseas_ranking", map[string]any{
			"view": view,
		}), "focus"
	}
	if containsAny(low, "skill", "技能库", "流程规范", "sop") {
		return makeCall("skill_hub_manage", map[string]any{
			"query": extractColonPayload(msg),
		}), "focus"
	}
	if containsAny(low, "无限画布", "协作画布", "花花画布", "影策画布", "创建画布房间") {
		act := "list_rooms"
		name := extractColonPayload(msg)
		if strings.Contains(low, "创建") || strings.Contains(low, "新建") {
			act = "create_room"
		}
		return makeCall("collab_canvas_manage", map[string]any{
			"action": act,
			"name":   name,
		}), "focus"
	}
	if containsAny(low, "发消息", "全员群", "好友聊天", "打开聊天") {
		payload := extractColonPayload(msg)
		return makeCall("team_chat_action", map[string]any{
			"content":    payload,
			"standalone": strings.Contains(low, "独立窗口"),
		}), "wave"
	}
	if containsAny(low, "会员", "积分余额", "离线租约", "算力余额") {
		return makeCall("membership_status_manage", map[string]any{}), "wave"
	}
	if containsAny(low, "充值", "兑换卡密", "卡密") {
		code := ""
		if m := reRedeemCode.FindStringSubmatch(msg); len(m) > 1 {
			code = m[1]
		}
		return makeCall("recharge_and_redeem", map[string]any{"code": code}), "wave"
	}

	// 5. Ecosystem, Pet Control & System Settings (4 tools + Navigator)
	if containsAny(low, "换桌宠", "换成柯基", "柯基", "水獭", "鲸鱼娘", "巡逻走路", "跳个舞", "挥个手", "放大桌宠", "缩小桌宠", "隐藏桌宠", "召唤桌宠") {
		args := map[string]any{}
		for _, kw := range []string{"柯基", "水獭", "鲸鱼娘", "花花"} {
			if strings.Contains(msg, kw) {
				args["characterQuery"] = kw
				break
			}
		}
		switch {
		case strings.Contains(low, "巡逻") || strings.Contains(low, "走路"):
			args["action"] = "walk"
		case strings.Contains(low, "跳"):
			args["action"] = "jump"
		case strings.Contains(low, "挥手") || strings.Contains(low, "招手"):
			args["action"] = "wave"
		case strings.Contains(low, "专注"):
			args["action"] = "focus"
		}
		if m := reSizePx.FindStringSubmatch(low); len(m) > 1 {
			if sz, err := strconv.Atoi(m[1]); err == nil {
				args["sizePx"] = sz
			}
		} else if strings.Contains(low, "放大") {
			args["sizePx"] = 260
		} else if strings.Contains(low, "缩小") {
			args["sizePx"] = 160
		}
		if strings.Contains(low, "隐藏桌宠") {
			args["enabled"] = false
		}
		return makeCall("desktop_pet_control", args), "jump"
	}
	if containsAny(low, "花花影视", "游戏大厅", "红白机", "街机", "斗地主", "大富翁", "piik", "屏幕共享") {
		target := "arcade"
		switch {
		case strings.Contains(low, "影视"):
			target = "film"
		case strings.Contains(low, "红白机") || strings.Contains(low, "fc"):
			target = "fc"
		case strings.Contains(low, "斗地主"):
			target = "doudizhu"
		case strings.Contains(low, "大富翁"):
			target = "monopoly"
		case strings.Contains(low, "停止共享") || strings.Contains(low, "关闭共享"):
			target = "piik_stop"
		case strings.Contains(low, "piik") || strings.Contains(low, "屏幕共享"):
			target = "piik_start"
		}
		return makeCall("entertainment_suite_control", map[string]any{"target": target}), "jump"
	}
	if containsAny(low, "使用教程", "怎么配置", "怎么用", "新电脑") {
		return makeCall("usage_guide_query", map[string]any{"topic": msg}), "wave"
	}
	if containsAny(low, "夜间模式", "夜间黑", "暖阳黄", "护眼绿", "淡雅紫", "雾灰", "切换主题", "运行库状态", "检查更新", "管理后台") {
		if containsAny(low, "夜间", "暖阳", "护眼绿", "淡雅紫", "雾灰", "主题") {
			theme := "dark"
			switch {
			case strings.Contains(low, "暖阳") || strings.Contains(low, "黄"):
				theme = "warm"
			case strings.Contains(low, "绿"):
				theme = "green"
			case strings.Contains(low, "紫"):
				theme = "purple"
			case strings.Contains(low, "灰"):
				theme = "slate"
			}
			return makeCall("system_and_runtime_manage", map[string]any{"action": "set_theme", "theme": theme}), "wave"
		}
		if strings.Contains(low, "检查更新") {
			return makeCall("system_and_runtime_manage", map[string]any{"action": "check_update"}), "wave"
		}
		if strings.Contains(low, "管理后台") {
			return makeCall("system_and_runtime_manage", map[string]any{"action": "open_admin"}), "focus"
		}
		return makeCall("system_and_runtime_manage", map[string]any{"action": "runtime_status"}), "focus"
	}

	// Generic "打开 XXX" matching any of the 45 catalog tools
	if containsAny(low, "打开", "进入", "跳转到", "切换到") {
		for _, item := range catalog.AllTools() {
			if strings.Contains(low, strings.ToLower(item.ID)) || strings.Contains(msg, item.Name) {
				return makeCall("navigate_workspace_tool", map[string]any{
					"toolId":   item.ID,
					"detached": strings.Contains(low, "新窗口") || strings.Contains(low, "独立窗口"),
				}), "wave"
			}
		}
		if primaryPath != "" && strings.Contains(low, "资源管理器") {
			return makeCall("navigate_workspace_tool", map[string]any{"explorerPath": primaryPath}), "wave"
		}
	}

	// If user dropped a folder/video path directly without explicit verb, default to intelligent video edit!
	if primaryPath != "" {
		return makeCall("edit_video_project", map[string]any{
			"path":           primaryPath,
			"ratio":          chooseNonEmpty(ratio, "9:16"),
			"instruction":    msg,
			"exportJianying": true,
		}), "focus"
	}

	return nil, "wave"
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if n != "" && strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func chooseNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
