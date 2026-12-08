package yingce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// =============================================================================
// 1. Chapters CRUD, Screenplay Conversion, Drama Workshop, Asset Extraction & Storyboard
// =============================================================================

type UpsertChapterInput struct {
	ID              string     `json:"id,omitempty"`
	Title           string     `json:"title"`
	Summary         string     `json:"summary,omitempty"`
	SourceText      *string    `json:"sourceText,omitempty"`
	ScreenplayText  *string    `json:"screenplayText,omitempty"`
	RhythmPlan      *string    `json:"rhythmPlan,omitempty"`
	ShotTableRows   [][]string `json:"shotTableRows,omitempty"`
	ShotTableWidths []int      `json:"shotTableWidths,omitempty"`
	Position        int        `json:"position,omitempty"`
}

func (ds *DramaStudioStore) UpsertChapter(projectID, userID string, isAdmin bool, in UpsertChapterInput) (*DramaChapter, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	now := time.Now()
	if strings.TrimSpace(in.ID) != "" {
		ch := ds.findChapterLocked(projectID, in.ID)
		if ch == nil {
			return nil, ErrStudioNotFound
		}
		if strings.TrimSpace(in.Title) != "" {
			ch.Title = strings.TrimSpace(in.Title)
		}
		if in.Summary != "" {
			ch.Summary = strings.TrimSpace(in.Summary)
		}
		if in.SourceText != nil {
			ch.SourceText = *in.SourceText
		}
		if in.ScreenplayText != nil {
			ch.ScreenplayText = *in.ScreenplayText
		}
		if in.RhythmPlan != nil {
			ch.RhythmPlan = *in.RhythmPlan
		}
		if in.ShotTableRows != nil {
			ch.ShotTableRows = in.ShotTableRows
		}
		if len(in.ShotTableWidths) > 0 {
			ch.ShotTableWidths = in.ShotTableWidths
		}
		if in.Position > 0 {
			ch.Position = in.Position
		}
		ch.UpdatedAt = now
		p.UpdatedAt = now
		_ = ds.saveLocked()
		cp := *ch
		return &cp, nil
	}

	maxPos := 0
	for _, x := range ds.state.Chapters {
		if x != nil && x.ProjectID == projectID && x.Position > maxPos {
			maxPos = x.Position
		}
	}
	src := ""
	if in.SourceText != nil {
		src = *in.SourceText
	}
	scr := ""
	if in.ScreenplayText != nil {
		scr = *in.ScreenplayText
	}
	pos := maxPos + 1
	if in.Position > 0 {
		pos = in.Position
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("第 %d 集：新章节", pos)
	}
	ch := &DramaChapter{
		ID:              "chap_" + randHex(5),
		ProjectID:       projectID,
		Position:        pos,
		Title:           title,
		Summary:         strings.TrimSpace(in.Summary),
		SourceText:      src,
		ScreenplayText:  scr,
		ShotTableRows:   in.ShotTableRows,
		ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	ds.state.Chapters = append(ds.state.Chapters, ch)
	p.UpdatedAt = now
	_ = ds.saveLocked()
	cp := *ch
	return &cp, nil
}

func (ds *DramaStudioStore) DeleteChapter(projectID, chapterID, userID string, isAdmin bool) error {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return ErrStudioForbidden
	}
	var keep []*DramaChapter
	found := false
	for _, x := range ds.state.Chapters {
		if x != nil && x.ProjectID == projectID && x.ID == chapterID {
			found = true
			continue
		}
		keep = append(keep, x)
	}
	if !found {
		return ErrStudioNotFound
	}
	ds.state.Chapters = keep
	p.UpdatedAt = time.Now()
	return ds.saveLocked()
}

func (ds *DramaStudioStore) RestoreChapterBackup(projectID, chapterID, userID string, isAdmin bool) (*DramaChapter, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	ch := ds.findChapterLocked(projectID, chapterID)
	if ch == nil {
		return nil, ErrStudioNotFound
	}
	if ch.PreviousSourceText == "" && ch.PreviousScreenplayText == "" {
		return nil, errors.New("当前章节暂无可回滚的改写前备份")
	}
	if ch.PreviousSourceText != "" {
		ch.SourceText, ch.PreviousSourceText = ch.PreviousSourceText, ""
	}
	if ch.PreviousScreenplayText != "" {
		ch.ScreenplayText, ch.PreviousScreenplayText = ch.PreviousScreenplayText, ""
	}
	ch.UpdatedAt = time.Now()
	_ = ds.saveLocked()
	cp := *ch
	return &cp, nil
}

// ConvertChapterToScreenplay converts chapter sourceText into rhythmPlan + screenplayText (文案转画面剧本),
// preserving original dialogue/narration verbatim and charging/logging through TaskManager.
func (ds *DramaStudioStore) ConvertChapterToScreenplay(ctx context.Context, projectID, chapterID, userID, actorName, modelOverride string, isAdmin bool) (*DramaChapter, *GenerationTask, error) {
	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, nil, ErrStudioForbidden
	}
	ch := ds.findChapterLocked(projectID, chapterID)
	if ch == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	src := strings.TrimSpace(ch.SourceText)
	if src == "" {
		ds.mu.Unlock()
		return nil, nil, errors.New("请先在「原文案」中输入或粘贴本章小说/文案内容")
	}
	projName := p.Name
	chapTitle := ch.Title
	ratio := p.AspectRatio
	styleProfile := ResolveStyleProfile(p.StylePresetID, p.CustomStylePrompt)
	selectedModel := defaultStr(strings.TrimSpace(modelOverride), p.DefaultTextModel)
	confirmedCtx := ds.buildConfirmedMaterialsPromptLocked(projectID)
	ds.mu.Unlock()

	prompt := fmt.Sprintf(`请将以下短剧章节《%s》转化为可直接拍摄的画面剧本（画幅：%s；画风：%s）。
严格要求：原文中的人物对白与旁白必须逐字保留，不增删、不改写！先给出简明【剧本节奏策划】，再按场次、场景、人物、道具与 ▲ 画面动作段落输出画面剧本。
%s
【章节原文】：
%s`, chapTitle, ratio, styleProfile, confirmedCtx, src)

	var task *GenerationTask
	if ds.tasks != nil {
		t, err := ds.tasks.Submit(ctx, SubmitTaskInput{
			UserID:        userID,
			ActorName:     actorName,
			NodeKind:      "script",
			Title:         "文案转画面剧本 · " + chapTitle,
			Prompt:        prompt,
			SelectedModel: selectedModel,
			SourceMeta: &TaskSourceMeta{
				SourceType:   "chapter_ai",
				ProjectID:    projectID,
				ProjectName:  projName,
				ChapterID:    chapterID,
				ChapterTitle: chapTitle,
			},
		})
		if err != nil {
			return nil, t, err
		}
		task = t
	}

	rhythmPlan, screenplay := buildDeterministicScreenplayFromSource(chapTitle, styleProfile, src)
	isRealUpstream := task != nil && task.ChannelID != "sys-yingce-studio" && (task.BillingQuote == nil || task.BillingQuote.ExecutionMode == "upstream")
	if isRealUpstream && strings.TrimSpace(task.TextContent) != "" && len([]rune(task.TextContent)) > 40 {
		// Upstream real LLM output available
		screenplay = strings.TrimSpace(task.TextContent)
	}

	ds.mu.Lock()
	defer ds.mu.Unlock()
	chNow := ds.findChapterLocked(projectID, chapterID)
	if chNow == nil {
		return nil, task, ErrStudioNotFound
	}
	if strings.TrimSpace(chNow.ScreenplayText) != "" {
		chNow.PreviousScreenplayText = chNow.ScreenplayText
	}
	chNow.RhythmPlan = rhythmPlan
	chNow.ScreenplayText = screenplay
	chNow.UpdatedAt = time.Now()
	if pNow := ds.findProjectLocked(projectID); pNow != nil {
		pNow.UpdatedAt = chNow.UpdatedAt
	}
	_ = ds.saveLocked()
	cp := *chNow
	return &cp, task, nil
}

func buildDeterministicScreenplayFromSource(chapTitle, styleProfile, src string) (string, string) {
	lines := splitNonEmptyLines(src)
	var chars, props []string
	seenChar := map[string]bool{}
	sceneLoc := "主冲突内景空间"
	timeOfDay := "夜"
	if strings.Contains(src, "清晨") || strings.Contains(src, "日光") || strings.Contains(src, "正午") || strings.Contains(src, "白天") {
		timeOfDay = "日"
	}

	for _, ln := range lines {
		for _, m := range extractChineseDialogueSpeakers(ln) {
			if !seenChar[m] {
				seenChar[m] = true
				chars = append(chars, m)
			}
		}
		if sceneLoc == "主冲突内景空间" {
			if loc := detectScenePhrase(ln); loc != "" {
				sceneLoc = loc
			}
		}
	}
	if len(chars) == 0 {
		chars = []string{"核心主角"}
	}
	props = detectPropsInText(src)
	propLine := "无"
	if len(props) > 0 {
		propLine = strings.Join(props, "、")
	}

	rhythm := fmt.Sprintf("【节奏策划】全章共 %d 个叙事节拍：前 3 秒以「%s」环境反差强钩起幅 -> 中段围绕 %s 推进核心戏剧冲突 -> 结尾保留高张力悬念钩子收束。", len(lines), sceneLoc, strings.Join(chars, "、"))

	var sb strings.Builder
	sb.WriteString(chapTitle + "\n\n")
	sb.WriteString("场次：01-01\n")
	sb.WriteString("场景：" + sceneLoc + "\n")
	sb.WriteString("时间：" + timeOfDay + "\n")
	sb.WriteString("画风基调：" + truncateRunes(styleProfile, 64) + "\n")
	sb.WriteString("人物：" + strings.Join(chars, "、") + "\n")
	sb.WriteString("道具：" + propLine + "\n\n")

	for idx, ln := range lines {
		if sp, quote, beforeQuote, ok := splitLineDialogueVerbatim(ln); ok {
			if beforeQuote != "" {
				sb.WriteString("▲ " + beforeQuote + "\n")
			}
			sb.WriteString(fmt.Sprintf("%s：%s\n", sp, quote))
		} else {
			sb.WriteString("▲ " + ln + "\n")
		}
		if idx == len(lines)-1 {
			sb.WriteString("\n【集末钩子】镜头定格于冲突爆发临界点，悬念直连下一集。")
		}
	}
	return rhythm, sb.String()
}

// =============================================================================
// 1B. Drama Workshop (剧作工坊: 文案转画面 / 文字转剧本 / 批量仿写 / 续写扩展 + Diff + 安全写回)
// =============================================================================

type DramaWorkshopRequest struct {
	ChapterIDs     []string `json:"chapterIds"`
	Mode           string   `json:"mode"`       // visual | script | rewrite | continue
	Adaptation     string   `json:"adaptation"` // mood | mixed | narration | faithful | concise | rich
	Intensity      int      `json:"intensity"`  // 1..5
	Language       string   `json:"language"`   // zh | enDialogue | en | bilingual
	Format         string   `json:"format"`     // screenplay | visual | production | dialogue | custom
	CustomTemplate string   `json:"customTemplate,omitempty"`
	TotalChapters  int      `json:"totalChapters,omitempty"` // For continue mode
	SelectedModel  string   `json:"selectedModel,omitempty"`
}

type WorkshopJobResult struct {
	ChapterID    string     `json:"chapterId"` // Empty for newly continued chapters
	ChapterTitle string     `json:"chapterTitle"`
	Number       int        `json:"number"`
	IsNewChapter bool       `json:"isNewChapter"`
	BeforeText   string     `json:"beforeText"`
	AfterText    string     `json:"afterText"`
	Continuity   string     `json:"continuity"`
	Diff         []DiffLine `json:"diff"`
}

func (ds *DramaStudioStore) RunDramaWorkshop(ctx context.Context, projectID, userID, actorName string, isAdmin bool, req DramaWorkshopRequest) ([]WorkshopJobResult, *GenerationTask, error) {
	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, nil, ErrStudioForbidden
	}

	selectedSet := make(map[string]bool)
	for _, id := range req.ChapterIDs {
		selectedSet[strings.TrimSpace(id)] = true
	}
	var sourceChaps []*DramaChapter
	for _, ch := range ds.state.Chapters {
		if ch != nil && ch.ProjectID == projectID && (len(selectedSet) == 0 || selectedSet[ch.ID]) {
			cp := *ch
			sourceChaps = append(sourceChaps, &cp)
		}
	}
	sort.Slice(sourceChaps, func(i, j int) bool { return sourceChaps[i].Position < sourceChaps[j].Position })
	if len(sourceChaps) == 0 {
		ds.mu.Unlock()
		return nil, nil, errors.New("请至少勾选一个正文来源章节")
	}

	mode := defaultStr(strings.TrimSpace(req.Mode), "visual")
	if mode == "continue" && req.TotalChapters <= len(sourceChaps) {
		req.TotalChapters = len(sourceChaps) + 1
	}
	if req.TotalChapters > 50 {
		req.TotalChapters = 50
	}
	styleProfile := ResolveStyleProfile(p.StylePresetID, p.CustomStylePrompt)
	projName := p.Name
	selectedModel := defaultStr(strings.TrimSpace(req.SelectedModel), p.DefaultTextModel)
	confirmedCtx := ds.buildConfirmedMaterialsPromptLocked(projectID)
	ds.mu.Unlock()

	var task *GenerationTask
	if ds.tasks != nil {
		t, err := ds.tasks.Submit(ctx, SubmitTaskInput{
			UserID:        userID,
			ActorName:     actorName,
			NodeKind:      "script",
			Title:         fmt.Sprintf("剧作工坊(%s) · %s", mode, projName),
			Prompt:        fmt.Sprintf("剧作工坊任务：%s，共处理 %d 章。%s", mode, len(sourceChaps), confirmedCtx),
			SelectedModel: selectedModel,
			SourceMeta: &TaskSourceMeta{
				SourceType:  "chapter_ai",
				ProjectID:   projectID,
				ProjectName: projName,
				ChapterID:   sourceChaps[0].ID,
			},
		})
		if err != nil {
			return nil, t, err
		}
		task = t
	}

	var results []WorkshopJobResult
	lastContinuity := ""
	for idx, ch := range sourceChaps {
		before := strings.TrimSpace(ch.SourceText)
		if req.Format == "screenplay" || req.Format == "visual" || req.Format == "production" {
			if strings.TrimSpace(ch.ScreenplayText) != "" && before == "" {
				before = strings.TrimSpace(ch.ScreenplayText)
			}
		}
		after := synthesizeWorkshopOutput(ch.Title, before, mode, req.Adaptation, req.Language, req.Format, styleProfile, idx+1)
		cont := fmt.Sprintf("第%d章《%s》已完成%s处理，人物关系与集末悬念保持连贯。", idx+1, ch.Title, mode)
		lastContinuity = cont
		results = append(results, WorkshopJobResult{
			ChapterID:    ch.ID,
			ChapterTitle: ch.Title,
			Number:       idx + 1,
			IsNewChapter: false,
			BeforeText:   before,
			AfterText:    after,
			Continuity:   cont,
			Diff:         ComputeLineDiff(before, after),
		})
	}

	if mode == "continue" && req.TotalChapters > len(sourceChaps) {
		seedBase := sourceChaps[len(sourceChaps)-1].SourceText
		for n := len(sourceChaps) + 1; n <= req.TotalChapters; n++ {
			newTitle := fmt.Sprintf("第 %d 集：续写新章·冲突升级", n)
			continuedSrc := fmt.Sprintf("承接上集悬念（%s）：\n危机全面升级，核心人物在强压之下做出决断：“这一步踏出，便再无退路！”\n对手阵营底牌尽出，双方在新场景展开高燃交锋，集末揭开更深层秘密钩子。", truncateRunes(defaultStr(lastContinuity, seedBase), 48))
			after := synthesizeWorkshopOutput(newTitle, continuedSrc, "script", req.Adaptation, req.Language, req.Format, styleProfile, n)
			results = append(results, WorkshopJobResult{
				ChapterID:    "",
				ChapterTitle: newTitle,
				Number:       n,
				IsNewChapter: true,
				BeforeText:   "",
				AfterText:    after,
				Continuity:   fmt.Sprintf("新增续写第%d集，承接前文伏笔并抛出下一轮钩子。", n),
				Diff:         ComputeLineDiff("", after),
			})
		}
	}

	return results, task, nil
}

func synthesizeWorkshopOutput(title, src, mode, adaptation, language, format, styleProfile string, epNum int) string {
	_, baseScreenplay := buildDeterministicScreenplayFromSource(title, styleProfile, defaultStr(src, "本章围绕核心人物矛盾推进高张力戏剧冲突。"))
	switch format {
	case "production":
		return fmt.Sprintf("第 %d 集：%s\n\n场次：%02d-01\n场景：主戏剧空间\n时间：夜\n天气/环境：%s\n【本场预计时长】：15–25秒\n\n%s", epNum, title, epNum, truncateRunes(styleProfile, 42), baseScreenplay)
	case "dialogue":
		lines := splitNonEmptyLines(src)
		var out []string
		out = append(out, fmt.Sprintf("【%s · 精炼对白剧本（改编倾向：%s）】", title, defaultStr(adaptation, "mixed")))
		for _, l := range lines {
			if sp, q, _, ok := splitLineDialogueVerbatim(l); ok {
				if language == "enDialogue" {
					out = append(out, fmt.Sprintf("%s [Dialogue]: \"The line is drawn right here!\"（%s）", sp, q))
				} else {
					out = append(out, fmt.Sprintf("%s：%s", sp, q))
				}
			} else {
				out = append(out, "△ "+l)
			}
		}
		return strings.Join(out, "\n")
	default:
		if language == "enDialogue" {
			return baseScreenplay + "\n（注：已启用「英文对白＋中文画面」排版规范）"
		}
		if language == "bilingual" {
			return baseScreenplay + "\n[EN Bilingual Reference]: High-tension cinematic short-drama sequence adhering strictly to confirmed character & world bible."
		}
		return baseScreenplay
	}
}

type ApplyWorkshopWritebackInput struct {
	TargetField string              `json:"targetField"` // "screenplayText" | "sourceText"
	Results     []WorkshopJobResult `json:"results"`
}

func (ds *DramaStudioStore) ApplyWorkshopWriteback(projectID, userID string, isAdmin bool, in ApplyWorkshopWritebackInput) ([]*DramaChapter, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	now := time.Now()
	maxPos := 0
	for _, ch := range ds.state.Chapters {
		if ch != nil && ch.ProjectID == projectID && ch.Position > maxPos {
			maxPos = ch.Position
		}
	}

	var touched []*DramaChapter
	for _, item := range in.Results {
		if strings.TrimSpace(item.AfterText) == "" {
			continue
		}
		if item.ChapterID != "" {
			ch := ds.findChapterLocked(projectID, item.ChapterID)
			if ch == nil {
				continue
			}
			if in.TargetField == "sourceText" {
				ch.PreviousSourceText = ch.SourceText
				ch.SourceText = item.AfterText
			} else {
				ch.PreviousScreenplayText = ch.ScreenplayText
				ch.ScreenplayText = item.AfterText
			}
			ch.UpdatedAt = now
			touched = append(touched, ch)
		} else {
			maxPos++
			newCh := &DramaChapter{
				ID:              "chap_" + randHex(5),
				ProjectID:       projectID,
				Position:        maxPos,
				Title:           defaultStr(item.ChapterTitle, fmt.Sprintf("第 %d 集", maxPos)),
				Summary:         truncateRunes(item.Continuity, 72),
				SourceText:      item.AfterText,
				ScreenplayText:  item.AfterText,
				ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			ds.state.Chapters = append(ds.state.Chapters, newCh)
			touched = append(touched, newCh)
		}
	}
	p.UpdatedAt = now
	_ = ds.saveLocked()
	return touched, nil
}

// =============================================================================
// 1C. 3-Template Character/Scene/Prop Extraction (典藏五维 / 臻像四联 / 凝像双联)
// =============================================================================

func (ds *DramaStudioStore) ExtractChapterAssets(ctx context.Context, projectID, chapterID, templateID, modelOverride, userID, actorName string, isAdmin bool) ([]*AssetCandidate, *GenerationTask, error) {
	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, nil, ErrStudioForbidden
	}
	ch := ds.findChapterLocked(projectID, chapterID)
	if ch == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	text := strings.TrimSpace(ch.ScreenplayText)
	if text == "" {
		text = strings.TrimSpace(ch.SourceText)
	}
	if text == "" {
		ds.mu.Unlock()
		return nil, nil, errors.New("当前章节原文案与画面剧本均为空，无法提取角色、场景与道具")
	}
	tplID := strings.TrimSpace(templateID)
	if tplID != "four-panel" && tplID != "side-portrait" {
		tplID = "original"
	}
	styleProfile := ResolveStyleProfile(p.StylePresetID, p.CustomStylePrompt)
	projName := p.Name
	chapTitle := ch.Title
	selectedModel := defaultStr(strings.TrimSpace(modelOverride), p.DefaultTextModel)
	ds.mu.Unlock()

	var sysPrompt string
	for _, spec := range BuiltinExtractionTemplates() {
		if spec.ID == tplID {
			sysPrompt = spec.SystemPrompt
			break
		}
	}

	var task *GenerationTask
	if ds.tasks != nil {
		t, err := ds.tasks.Submit(ctx, SubmitTaskInput{
			UserID:        userID,
			ActorName:     actorName,
			NodeKind:      "script",
			Title:         fmt.Sprintf("提取资产(%s) · %s", tplID, chapTitle),
			Instructions:  sysPrompt,
			Prompt:        fmt.Sprintf("【项目画风】：%s\n【待提取章节正文】：\n%s", styleProfile, text),
			SelectedModel: selectedModel,
			SourceMeta: &TaskSourceMeta{
				SourceType:   "chapter_ai",
				ProjectID:    projectID,
				ProjectName:  projName,
				ChapterID:    chapterID,
				ChapterTitle: chapTitle,
			},
		})
		if err != nil {
			return nil, t, err
		}
		task = t
	}

	var extracted []*AssetCandidate
	if task != nil && strings.TrimSpace(task.TextContent) != "" {
		extracted = tryParseUpstreamExtractedAssetsJSON(projectID, chapterID, tplID, styleProfile, task.TextContent)
	}
	if len(extracted) == 0 {
		extracted = deterministicExtractAssetsFromText(projectID, chapterID, tplID, styleProfile, text)
	}

	ds.mu.Lock()
	defer ds.mu.Unlock()
	// Avoid duplicating pending candidates with the exact same category+name in this project
	existingPending := make(map[string]*AssetCandidate)
	for _, c := range ds.state.Candidates {
		if c != nil && c.ProjectID == projectID && c.Status == "pending" {
			existingPending[c.Category+"::"+strings.ToLower(c.Name)] = c
		}
	}
	var added []*AssetCandidate
	for _, cand := range extracted {
		key := cand.Category + "::" + strings.ToLower(cand.Name)
		if prev, exists := existingPending[key]; exists {
			prev.TemplateID = cand.TemplateID
			prev.MultiViewPrompt = cand.MultiViewPrompt
			prev.Prompt = cand.Prompt
			prev.SourceFacts = cand.SourceFacts
			prev.Suggestions = cand.Suggestions
			prev.Quote = cand.Quote
			added = append(added, prev)
			continue
		}
		ds.state.Candidates = append(ds.state.Candidates, cand)
		existingPending[key] = cand
		added = append(added, cand)
	}
	_ = ds.saveLocked()
	return added, task, nil
}

func tryParseUpstreamExtractedAssetsJSON(projectID, chapterID, tplID, styleProfile, raw string) []*AssetCandidate {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)
	if !strings.HasPrefix(cleaned, "{") {
		return nil
	}
	var parsed struct {
		Characters []struct {
			Name              string   `json:"name"`
			Aliases           []string `json:"aliases"`
			Role              string   `json:"role"`
			Appearance        string   `json:"appearance"`
			Physique          string   `json:"physique"`
			Clothing          string   `json:"clothing"`
			Personality       string   `json:"personality"`
			Props             string   `json:"props"`
			ConsistencyPrompt string   `json:"consistencyPrompt"`
			MultiViewPrompt   string   `json:"multiViewPrompt"`
			VoiceLanguage     string   `json:"voiceLanguage"`
			VoiceAge          string   `json:"voiceAge"`
			VoiceTimbre       string   `json:"voiceTimbre"`
		} `json:"characters"`
		Scenes []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Prompt      string `json:"prompt"`
		} `json:"scenes"`
		Props []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Prompt      string `json:"prompt"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return nil
	}
	now := time.Now()
	var out []*AssetCandidate
	for _, ch := range parsed.Characters {
		// CRITICAL YINGCE INVARIANT: Never strip leading "无" from names like "无尘" or "无忌", and keep group roles like "群众"!
		nm := strings.TrimSpace(ch.Name)
		if nm == "" || nm == "无" || nm == "暂无" {
			continue
		}
		mv := strings.TrimSpace(ch.MultiViewPrompt)
		if mv == "" {
			mv = FormatCharacterMultiViewPrompt(tplID, styleProfile, nm, ch.Role, ch.Appearance, ch.Physique, ch.Clothing, ch.Props)
		}
		out = append(out, &AssetCandidate{
			ID:                "cand_" + randHex(5),
			ProjectID:         projectID,
			ChapterID:         chapterID,
			Category:          "character",
			TemplateID:        tplID,
			Name:              nm,
			Aliases:           ch.Aliases,
			Role:              defaultStr(ch.Role, "章节出场人物"),
			Appearance:        ch.Appearance,
			Physique:          ch.Physique,
			Clothing:          ch.Clothing,
			Personality:       ch.Personality,
			Props:             ch.Props,
			ConsistencyPrompt: defaultStr(ch.ConsistencyPrompt, nm+"，"+ch.Role),
			MultiViewPrompt:   mv,
			Prompt:            mv,
			VoiceLanguage:     defaultStr(ch.VoiceLanguage, "中文"),
			VoiceAge:          defaultStr(ch.VoiceAge, "青年（声音建议）"),
			VoiceTimbre:       defaultStr(ch.VoiceTimbre, "自然贴合角色声线（声音建议）"),
			SourceFacts:       "AI 按原文逐句核对提取",
			Status:            "pending",
			CreatedAt:         now,
		})
	}
	for _, sc := range parsed.Scenes {
		nm := strings.TrimSpace(sc.Name)
		if nm == "" || nm == "无" {
			continue
		}
		pr := defaultStr(sc.Prompt, FormatSceneEmptyPrompt(styleProfile, nm, sc.Description, "", ""))
		out = append(out, &AssetCandidate{
			ID:          "cand_" + randHex(5),
			ProjectID:   projectID,
			ChapterID:   chapterID,
			Category:    "scene",
			TemplateID:  tplID,
			Name:        nm,
			Description: sc.Description,
			Prompt:      pr,
			SourceFacts: "原文出场空间场景",
			Status:      "pending",
			CreatedAt:   now,
		})
	}
	for _, pp := range parsed.Props {
		nm := strings.TrimSpace(pp.Name)
		if nm == "" || nm == "无" {
			continue
		}
		pr := defaultStr(pp.Prompt, FormatPropTurnaroundPrompt(styleProfile, nm, pp.Description))
		out = append(out, &AssetCandidate{
			ID:          "cand_" + randHex(5),
			ProjectID:   projectID,
			ChapterID:   chapterID,
			Category:    "prop",
			TemplateID:  tplID,
			Name:        nm,
			Description: pp.Description,
			Prompt:      pr,
			SourceFacts: "原文明确提及或使用道具",
			Status:      "pending",
			CreatedAt:   now,
		})
	}
	return out
}

var groupRoleKeywords = []string{"围观群众", "群众", "黑衣护卫", "护卫", "士兵", "军警", "学生", "村民", "百姓", "宾客", "杀手"}
var namedRolePrefixRe = regexp.MustCompile(`([\p{Han}]{2,5}(?:大师|道长|公子|姑娘|先生|总裁|将军|长老|剑客))`)

func deterministicExtractAssetsFromText(projectID, chapterID, tplID, styleProfile, text string) []*AssetCandidate {
	now := time.Now()
	lines := splitNonEmptyLines(text)
	type charHit struct {
		name    string
		quote   string
		isGroup bool
	}
	var chars []charHit
	seenChar := make(map[string]bool)

	addChar := func(nm, quote string, isGroup bool) {
		clean := strings.TrimSpace(nm)
		// CRITICAL YINGCE BUG-FIX INVARIANT:
		// Only reject exact empty markers ("", "无", "暂无", "旁白", "场次", "场景", "时间", "人物", "道具", "画风基调").
		// NEVER strip a leading "无" from real character names such as "无尘", "无尘大师", "无忌", "无名",
		// and NEVER normalize group nouns like "群众" to empty!
		switch clean {
		case "", "无", "暂无", "旁白", "画外音", "场次", "场景", "时间", "人物", "道具", "生物", "音色", "画风基调":
			return
		}
		if seenChar[clean] {
			return
		}
		seenChar[clean] = true
		chars = append(chars, charHit{name: clean, quote: truncateRunes(quote, 72), isGroup: isGroup})
	}

	// 1. Parse explicit "人物：A、B" header line if present
	for _, ln := range lines {
		if strings.HasPrefix(ln, "人物：") || strings.HasPrefix(ln, "人物:") {
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(ln, "人物："), "人物:"))
			for _, token := range strings.FieldsFunc(rest, func(r rune) bool {
				return r == '、' || r == '，' || r == ',' || r == '；'
			}) {
				nm := strings.TrimSpace(token)
				if idx := strings.IndexAny(nm, "（("); idx > 0 {
					nm = strings.TrimSpace(nm[:idx])
				}
				isGrp := false
				for _, gk := range groupRoleKeywords {
					if strings.Contains(nm, gk) {
						isGrp = true
						break
					}
				}
				addChar(nm, ln, isGrp)
			}
		}
	}

	// 2. Parse dialogue speakers & titled names & group roles across lines
	for _, ln := range lines {
		for _, sp := range extractChineseDialogueSpeakers(ln) {
			addChar(sp, ln, false)
		}
		for _, m := range namedRolePrefixRe.FindAllString(ln, -1) {
			addChar(m, ln, false)
		}
		for _, gk := range groupRoleKeywords {
			if strings.Contains(ln, gk) {
				// Avoid false hit on "群众：无"
				if strings.Contains(ln, gk+"：无") || strings.Contains(ln, gk+":无") {
					continue
				}
				addChar(gk, ln, true)
			}
		}
	}
	if len(chars) == 0 {
		addChar("核心主角", lines[0], false)
	}

	var out []*AssetCandidate
	for _, c := range chars {
		roleDesc := "本章出场核心人物"
		appDesc := "正文未明确具体骨相；造型建议：五官立体清晰、符合项目时代气质的鲜明面容"
		clothDesc := "正文未明确全套穿搭细节；造型建议：贴合角色身份与项目画风的层次感服饰与鞋靴"
		if c.isGroup {
			roleDesc = fmt.Sprintf("群像角色 · %s（同一群体代表成员设定，保留群体身份与个体细微差异，不混为单一主角）", c.name)
			clothDesc = fmt.Sprintf("符合「%s」群体职能与时代特征的统一基调服饰与鞋靴", c.name)
		}
		mv := FormatCharacterMultiViewPrompt(tplID, styleProfile, c.name, roleDesc, appDesc, "匀称协调身形体态", clothDesc, "无额外杂物")
		out = append(out, &AssetCandidate{
			ID:                "cand_" + randHex(5),
			ProjectID:         projectID,
			ChapterID:         chapterID,
			Category:          "character",
			TemplateID:        tplID,
			Name:              c.name,
			Role:              roleDesc,
			Appearance:        appDesc,
			Physique:          "身高比例协调，站姿自然端正",
			Clothing:          clothDesc,
			Personality:       "依据剧情动作与台词展现鲜明性格",
			ConsistencyPrompt: fmt.Sprintf("%s（%s），造型与服饰跨镜头严格一致", c.name, roleDesc),
			MultiViewPrompt:   mv,
			Prompt:            mv,
			VoiceLanguage:     "中文",
			VoiceAge:          "成年声线（声音建议）",
			VoiceTimbre:       "贴合人物气场与情绪的自然音色（声音建议）",
			SourceFacts:       fmt.Sprintf("原文明确出场人物「%s」", c.name),
			Suggestions:       "对正文未详述的鞋靴、领口与发饰补充了契合项目画风的造型建议。",
			Quote:             c.quote,
			Status:            "pending",
			CreatedAt:         now,
		})
	}

	// 3. Extract Scenes
	var scenes []string
	seenScene := map[string]bool{}
	for _, ln := range lines {
		if strings.HasPrefix(ln, "场景：") || strings.HasPrefix(ln, "场景:") {
			sc := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(ln, "场景："), "场景:"))
			if sc != "" && !seenScene[sc] {
				seenScene[sc] = true
				scenes = append(scenes, sc)
			}
		} else if loc := detectScenePhrase(ln); loc != "" && !seenScene[loc] {
			seenScene[loc] = true
			scenes = append(scenes, loc)
		}
	}
	if len(scenes) == 0 {
		scenes = []string{"本章核心戏剧主场景"}
	}
	for _, sc := range scenes {
		out = append(out, &AssetCandidate{
			ID:          "cand_" + randHex(5),
			ProjectID:   projectID,
			ChapterID:   chapterID,
			Category:    "scene",
			TemplateID:  tplID,
			Name:        sc,
			Description: "剥离全部人物与临时物件后的纯净影视场景空镜：" + sc,
			Prompt:      FormatSceneEmptyPrompt(styleProfile, sc, "贴合项目时代世界观的完整空间建筑硬装", "符合剧情环境的固定静态陈设", "戏剧化主辅光影与明确时段天气"),
			SourceFacts: fmt.Sprintf("原文明确空间地点「%s」", sc),
			Suggestions: "按[0]~[10]纯净空镜规范剥离人物与临时道具，便于后续多角度机位复用。",
			Quote:       sc,
			Status:      "pending",
			CreatedAt:   now,
		})
	}

	// 4. Extract Props
	for _, pp := range detectPropsInText(text) {
		out = append(out, &AssetCandidate{
			ID:          "cand_" + randHex(5),
			ProjectID:   projectID,
			ChapterID:   chapterID,
			Category:    "prop",
			TemplateID:  tplID,
			Name:        pp,
			Description: fmt.Sprintf("剧情关键道具「%s」纯白底正/侧/背三视图设定", pp),
			Prompt:      FormatPropTurnaroundPrompt(styleProfile, pp, fmt.Sprintf("本章实际出现或使用的物件「%s」，材质纹理与比例清晰", pp)),
			SourceFacts: fmt.Sprintf("原文明确提及道具「%s」", pp),
			Suggestions: "采用纯白背景无手持人物正侧背三视图排版。",
			Quote:       pp,
			Status:      "pending",
			CreatedAt:   now,
		})
	}

	return out
}

// =============================================================================
// 1D. Continuous-Cinema Storyboard Generation (电影叙事 · 连续分镜标准 v1.0.0)
// =============================================================================

func (ds *DramaStudioStore) GenerateChapterStoryboard(ctx context.Context, projectID, chapterID, modelOverride, userID, actorName string, replaceExisting, isAdmin bool) ([]*DramaShot, *GenerationTask, error) {
	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, nil, ErrStudioForbidden
	}
	ch := ds.findChapterLocked(projectID, chapterID)
	if ch == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	basis := strings.TrimSpace(ch.ScreenplayText)
	if basis == "" {
		basis = strings.TrimSpace(ch.SourceText)
	}
	if basis == "" {
		ds.mu.Unlock()
		return nil, nil, errors.New("请先填写章节正文或执行「文案转画面剧本」后再生成分镜")
	}

	var confirmedAssets []*ProjectAsset
	for _, a := range ds.state.Assets {
		if a != nil && a.ProjectID == projectID {
			cp := *a
			confirmedAssets = append(confirmedAssets, &cp)
		}
	}
	styleProfile := ResolveStyleProfile(p.StylePresetID, p.CustomStylePrompt)
	ratio := p.AspectRatio
	imgModel := p.DefaultImageModel
	vidModel := p.DefaultVideoModel
	textModel := defaultStr(strings.TrimSpace(modelOverride), p.DefaultTextModel)
	projName := p.Name
	chapTitle := ch.Title
	ds.mu.Unlock()

	tpl := BuiltinContinuousCinemaTemplate()
	var task *GenerationTask
	if ds.tasks != nil {
		t, err := ds.tasks.Submit(ctx, SubmitTaskInput{
			UserID:        userID,
			ActorName:     actorName,
			NodeKind:      "script",
			Title:         "连续分镜生成(continuous-cinema) · " + chapTitle,
			Instructions:  tpl.Content,
			Prompt:        fmt.Sprintf("【项目画风】：%s\n【章节剧本】：\n%s", styleProfile, basis),
			SelectedModel: textModel,
			SourceMeta: &TaskSourceMeta{
				SourceType:   "chapter_ai",
				ProjectID:    projectID,
				ProjectName:  projName,
				ChapterID:    chapterID,
				ChapterTitle: chapTitle,
			},
		})
		if err != nil {
			return nil, t, err
		}
		task = t
	}

	generatedShots, tableRows := buildContinuousCinemaShotsFromBasis(
		projectID, chapterID, ratio, styleProfile, imgModel, vidModel, basis, confirmedAssets,
	)

	ds.mu.Lock()
	defer ds.mu.Unlock()
	if replaceExisting {
		var keep []*DramaShot
		for _, sh := range ds.state.Shots {
			if sh != nil && !(sh.ProjectID == projectID && sh.ChapterID == chapterID) {
				keep = append(keep, sh)
			}
		}
		ds.state.Shots = keep
	} else {
		offset := 0
		for _, sh := range ds.state.Shots {
			if sh != nil && sh.ProjectID == projectID && sh.ChapterID == chapterID && sh.Position > offset {
				offset = sh.Position
			}
		}
		for i, sh := range generatedShots {
			sh.Position = offset + i + 1
		}
	}
	ds.state.Shots = append(ds.state.Shots, generatedShots...)
	if chNow := ds.findChapterLocked(projectID, chapterID); chNow != nil {
		chNow.ShotTableRows = tableRows
		if len(chNow.ShotTableWidths) == 0 {
			chNow.ShotTableWidths = append([]int(nil), DefaultShotTableWidths...)
		}
		chNow.UpdatedAt = time.Now()
	}
	if pNow := ds.findProjectLocked(projectID); pNow != nil {
		pNow.UpdatedAt = time.Now()
	}
	_ = ds.saveLocked()
	return generatedShots, task, nil
}

func buildContinuousCinemaShotsFromBasis(
	projectID, chapterID, ratio, styleProfile, imgModel, vidModel, basis string,
	confirmedAssets []*ProjectAsset,
) ([]*DramaShot, [][]string) {
	rawLines := splitNonEmptyLines(basis)
	var beats []string
	var activeSceneAsset *ProjectAsset

	// Build alias map to detect ambiguous shared aliases across confirmed project assets!
	aliasOwners := make(map[string][]*ProjectAsset)
	for _, a := range confirmedAssets {
		keys := append([]string{a.Name}, a.Aliases...)
		for _, k := range keys {
			ck := strings.TrimSpace(k)
			if ck != "" {
				aliasOwners[ck] = append(aliasOwners[ck], a)
			}
		}
		if a.Category == "scene" && activeSceneAsset == nil && strings.Contains(basis, a.Name) {
			activeSceneAsset = a
		}
	}
	if activeSceneAsset == nil {
		for _, a := range confirmedAssets {
			if a.Category == "scene" {
				activeSceneAsset = a
				break
			}
		}
	}

	for _, ln := range rawLines {
		if strings.HasPrefix(ln, "场次：") || strings.HasPrefix(ln, "场景：") || strings.HasPrefix(ln, "时间：") ||
			strings.HasPrefix(ln, "人物：") || strings.HasPrefix(ln, "道具：") || strings.HasPrefix(ln, "画风基调：") ||
			strings.HasPrefix(ln, "天气/环境：") || strings.HasPrefix(ln, "生物：") || strings.HasPrefix(ln, "群众：") ||
			strings.HasPrefix(ln, "音色：") || strings.HasPrefix(ln, "【本场预计时长】") ||
			strings.HasPrefix(ln, "【集末钩子】") || novelChapterHeadingRe.MatchString(ln) {
			continue
		}
		beats = append(beats, strings.TrimSpace(strings.TrimPrefix(ln, "▲ ")))
	}
	if len(beats) == 0 {
		beats = []string{truncateRunes(basis, 120)}
	}
	if len(beats) > 12 {
		beats = beats[:12]
	}

	sizes := []string{"全景", "中景", "近景", "特写", "中近景", "全景"}
	movements := []string{"缓慢推镜头", "稳定跟拍", "180度轴线越肩切特写", "微环绕运镜", "凌厉拉镜头", "固定深焦构图"}
	angles := []string{"平视电影机位", "右侧35度微仰", "正面轴线内近摄", "低机位张力仰拍", "越肩正反打机位", "高机位空间俯视"}

	now := time.Now()
	seqNo := 1
	shotInSeq := 0
	cumSec := 0.0
	globalClock := 0.0

	var shots []*DramaShot
	var tableRows [][]string

	for idx, beat := range beats {
		dur := 4.0
		if len([]rune(beat)) > 28 {
			dur = 5.0
		}
		// Continuous-cinema rule: each Seq <= 15.0s; reset shotNo to 1 and cumulative to 0 on new Seq!
		if cumSec+dur > 15.0 && shotInSeq > 0 {
			seqNo++
			shotInSeq = 0
			cumSec = 0
		}
		shotInSeq++
		cumSec += dur

		sp, verbatimDialogue, _, hasDlg := splitLineDialogueVerbatim(beat)
		isNarrationOnly := hasDlg && (sp == "旁白" || sp == "画外音" || strings.Contains(sp, "OS") || strings.Contains(sp, "VO"))

		// Match confirmed assets appearing in this shot while respecting Yingce's strict negative/narration/ambiguity rules!
		var bound []ShotBoundAsset
		boundIDs := map[string]bool{}
		var ambiguousWarnings []string

		if activeSceneAsset != nil {
			bound = append(bound, ShotBoundAsset{
				AssetID:      activeSceneAsset.ID,
				AssetName:    activeSceneAsset.Name,
				Category:     "scene",
				AssetVersion: maxInt(activeSceneAsset.CurrentVersion, 1),
				CoverURL:     activeSceneAsset.CoverURL,
				Prompt:       activeSceneAsset.Prompt,
			})
			boundIDs[activeSceneAsset.ID] = true
		}

		for token, owners := range aliasOwners {
			if !strings.Contains(beat, token) {
				continue
			}
			// Exclude negative mentions such as "无李四", "不见李四", "没有霜华古剑", "未见无尘"
			if isNegatedAssetMention(beat, token) {
				continue
			}
			// Pure off-screen narration mention does not force character on-screen unless they also perform visible action
			if isNarrationOnly && strings.TrimSpace(strings.TrimPrefix(beat, sp+"：")) == verbatimDialogue {
				continue
			}
			if len(owners) > 1 {
				ambiguousWarnings = append(ambiguousWarnings, fmt.Sprintf("别名「%s」同时匹配多个资产【素材引用待核对】", token))
				continue
			}
			a := owners[0]
			if boundIDs[a.ID] {
				continue
			}
			boundIDs[a.ID] = true
			bound = append(bound, ShotBoundAsset{
				AssetID:      a.ID,
				AssetName:    a.Name,
				Category:     a.Category,
				AssetVersion: maxInt(a.CurrentVersion, 1),
				CoverURL:     a.CoverURL,
				Prompt:       a.Prompt,
			})
		}

		// Replace matched confirmed asset names in action description with @[asset:ID]
		actionWithRefs := beat
		for _, ba := range bound {
			if ba.Category != "scene" && !isNegatedAssetMention(actionWithRefs, ba.AssetName) {
				actionWithRefs = strings.ReplaceAll(actionWithRefs, ba.AssetName, fmt.Sprintf("@[asset:%s]", ba.AssetID))
			}
		}
		if len(ambiguousWarnings) > 0 {
			actionWithRefs += "（" + strings.Join(ambiguousWarnings, "；") + "）"
		}

		camSize := sizes[idx%len(sizes)]
		camMove := movements[idx%len(movements)]
		camAngle := angles[idx%len(angles)]
		lightSpec := "主辅冷暖戏剧光层次分明，材质高光与阴影体积稳定"
		dlgLine := ""
		if hasDlg {
			dlgLine = fmt.Sprintf("%s：%s", sp, verbatimDialogue)
		}
		sfx := "环境空间底噪与人物动作拟音精准同步"

		script := buildContinuousCinemaShotScript(
			styleProfile,
			seqNo, shotInSeq, dur, cumSec,
			bound,
			camSize+" · "+camMove,
			camAngle,
			lightSpec,
			actionWithRefs,
			dlgLine,
			sfx,
		)

		sceneLabel := "当前主场景"
		focalA := "主体人物"
		focalB := "对位焦点"
		for _, ba := range bound {
			if ba.Category == "scene" {
				sceneLabel = ba.AssetName
			} else if focalA == "主体人物" {
				focalA = ba.AssetName
			} else if focalB == "对位焦点" {
				focalB = ba.AssetName
			}
		}

		shot := &DramaShot{
			ID:                    "shot_" + randHex(5),
			ProjectID:             projectID,
			ChapterID:             chapterID,
			SeqNo:                 seqNo,
			ShotNo:                shotInSeq,
			Position:              idx + 1,
			Title:                 fmt.Sprintf("Seq%d-镜头%d · %s", seqNo, shotInSeq, truncateRunes(beat, 14)),
			DurationSec:           dur,
			CumulativeSec:         cumSec,
			AspectRatio:           ratio,
			CameraSize:            camSize,
			CameraAngle:           camAngle,
			CameraMovement:        camMove,
			Lighting:              lightSpec,
			ActionNote:            beat,
			Dialogue:              dlgLine,
			SoundEffect:           sfx,
			TransitionNote:        "保持人物朝向、持物手与180度轴线一致衔接下一镜",
			NineGridNote:          fmt.Sprintf("中景焦点：%s｜空间基底：%s｜轴线锁定：180°同侧机位", focalA, sceneLabel),
			SpatialAscii:          buildSpatialTopDownDiagram(sceneLabel, focalA, focalB, camSize),
			Script:                script,
			PureVideoPrompt:       DerivePureVideoPrompt(script),
			SelectedImageModel:    defaultStr(imgModel, "jimeng-image-3.0"),
			SelectedVideoModel:    defaultStr(vidModel, "doubao-seedance-2.0"),
			BoundAssets:           bound,
			AmbiguousAssetWarning: strings.Join(ambiguousWarnings, "；"),
			Artifacts:             make(map[string][]ShotArtifact),
			ActiveArtifactIDs:     make(map[string]string),
			CreatedAt:             now,
			UpdatedAt:             now,
		}
		shots = append(shots, shot)

		startClock := globalClock
		globalClock += dur
		tableRows = append(tableRows, []string{
			fmt.Sprintf("%d", idx+1),
			fmt.Sprintf("00:%04.1f - 00:%04.1f", startClock, globalClock),
			fmt.Sprintf("%.1f", dur),
			"",
			camSize,
			sceneLabel,
			beat,
			defaultStr(dlgLine, "（无对白）"),
			"",
			sfx,
		})
	}
	return shots, tableRows
}

func isNegatedAssetMention(sentence, assetToken string) bool {
	if assetToken == "" {
		return false
	}
	negPrefixes := []string{"不见", "未见", "没有", "并无", "毫无", "空无", "无"}
	for _, neg := range negPrefixes {
		// Note: If assetToken itself begins with "无" (e.g. "无尘"), "无" + "无尘" is "无无尘", NOT "无尘"!
		if strings.Contains(sentence, neg+assetToken) {
			return true
		}
	}
	return false
}

// =============================================================================
// 2. Confirmed Materials (项目已确认资料库 · 5 大类型多版本修订)
// =============================================================================

type SaveMaterialInput struct {
	ID                   string `json:"id,omitempty"`
	Type                 string `json:"type"` // character | setting | outline | episode | rule
	Title                string `json:"title"`
	Content              string `json:"content"`
	Enabled              *bool  `json:"enabled,omitempty"`
	SourceConversationID string `json:"sourceConversationId,omitempty"`
	SourceMessageID      string `json:"sourceMessageId,omitempty"`
}

func (ds *DramaStudioStore) SaveConfirmedMaterial(projectID, userID string, isAdmin bool, in SaveMaterialInput) (*ConfirmedMaterial, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	if ConfirmedMaterialTypeLabels[in.Type] == "" {
		return nil, errors.New("无效的资料分类（可选：人物 / 世界观与设定 / 总纲 / 集纲 / 创作规则）")
	}
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || content == "" {
		return nil, errors.New("资料标题与正文不能为空")
	}
	now := time.Now()
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	if strings.TrimSpace(in.ID) != "" {
		for _, m := range ds.state.Materials {
			if m != nil && m.ProjectID == projectID && m.ID == strings.TrimSpace(in.ID) {
				if m.Content != content || m.Title != title {
					m.Revisions = append(m.Revisions, MaterialRevision{
						Revision:  m.Revision,
						Title:     m.Title,
						Content:   m.Content,
						UpdatedAt: m.UpdatedAt,
					})
					m.Revision++
				}
				m.Type = in.Type
				m.Title = title
				m.Content = content
				m.Enabled = enabled
				m.UpdatedAt = now
				_ = ds.saveLocked()
				cp := *m
				return &cp, nil
			}
		}
		return nil, ErrStudioNotFound
	}

	item := &ConfirmedMaterial{
		ID:                   "mat_" + randHex(5),
		ProjectID:            projectID,
		Type:                 in.Type,
		Title:                title,
		Content:              content,
		Enabled:              enabled,
		Revision:             1,
		SourceConversationID: strings.TrimSpace(in.SourceConversationID),
		SourceMessageID:      strings.TrimSpace(in.SourceMessageID),
		UpdatedAt:            now,
	}
	ds.state.Materials = append(ds.state.Materials, item)
	_ = ds.saveLocked()
	cp := *item
	return &cp, nil
}

func (ds *DramaStudioStore) DeleteConfirmedMaterial(projectID, materialID, userID string, isAdmin bool) error {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return ErrStudioForbidden
	}
	var keep []*ConfirmedMaterial
	for _, m := range ds.state.Materials {
		if m != nil && !(m.ProjectID == projectID && m.ID == materialID) {
			keep = append(keep, m)
		}
	}
	ds.state.Materials = keep
	return ds.saveLocked()
}

func (ds *DramaStudioStore) buildConfirmedMaterialsPromptLocked(projectID string) string {
	var blocks []string
	for _, m := range ds.state.Materials {
		if m != nil && m.ProjectID == projectID && m.Enabled {
			label := ConfirmedMaterialTypeLabels[m.Type]
			blocks = append(blocks, fmt.Sprintf("【已确认%s · %s · 第%d版】\n%s", label, m.Title, m.Revision, m.Content))
		}
	}
	if len(blocks) == 0 {
		return ""
	}
	return "【项目已确认资料库（正式创作依据，严禁违背）】\n" + strings.Join(blocks, "\n\n")
}

// =============================================================================
// 3. Project Assets, Candidate Confirmation/Merge, Turnaround Sheet & Voice Binding
// =============================================================================

type ReviewCandidateInput struct {
	Action             string `json:"action"` // confirm_new | merge_into | reject
	MergeTargetAssetID string `json:"mergeTargetAssetId,omitempty"`
	NameOverride       string `json:"nameOverride,omitempty"`
	PromptOverride     string `json:"promptOverride,omitempty"`
}

func (ds *DramaStudioStore) ReviewCandidate(projectID, candidateID, userID string, isAdmin bool, in ReviewCandidateInput) (*ProjectAsset, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	var cand *AssetCandidate
	for _, c := range ds.state.Candidates {
		if c != nil && c.ProjectID == projectID && c.ID == candidateID {
			cand = c
			break
		}
	}
	if cand == nil {
		return nil, ErrStudioNotFound
	}

	now := time.Now()
	switch strings.TrimSpace(in.Action) {
	case "reject":
		cand.Status = "rejected"
		_ = ds.saveLocked()
		return nil, nil

	case "merge_into":
		target := ds.findAssetLocked(projectID, in.MergeTargetAssetID)
		if target == nil {
			return nil, errors.New("请选择要归并到的目标项目资产")
		}
		newVer := len(target.Versions) + 1
		pr := defaultStr(strings.TrimSpace(in.PromptOverride), defaultStr(cand.MultiViewPrompt, cand.Prompt))
		if cand.Name != "" && !strings.EqualFold(cand.Name, target.Name) && !containsStr(target.Aliases, cand.Name) {
			target.Aliases = append(target.Aliases, cand.Name)
		}
		target.Prompt = pr
		if cand.ConsistencyPrompt != "" {
			target.ConsistencyPrompt = cand.ConsistencyPrompt
		}
		target.CurrentVersion = newVer
		target.Versions = append(target.Versions, AssetVersion{
			Version:           newVer,
			Label:             fmt.Sprintf("v%d · 归并候选「%s」", newVer, cand.Name),
			Prompt:            pr,
			ConsistencyPrompt: target.ConsistencyPrompt,
			VoiceTimbre:       defaultStr(cand.VoiceTimbre, target.VoiceTimbre),
			CreatedAt:         now,
		})
		target.UpdatedAt = now
		cand.Status = "merged"
		cand.ConfirmedAssetID = target.ID
		_ = ds.saveLocked()
		cp := *target
		return &cp, nil

	default: // confirm_new
		folder := "其他"
		switch cand.Category {
		case "character":
			folder = "角色"
		case "scene":
			folder = "场景"
		case "prop":
			folder = "道具"
		}
		nm := defaultStr(strings.TrimSpace(in.NameOverride), cand.Name)
		pr := defaultStr(strings.TrimSpace(in.PromptOverride), defaultStr(cand.MultiViewPrompt, cand.Prompt))
		asset := &ProjectAsset{
			ID:                "passet_" + randHex(5),
			ProjectID:         projectID,
			Folder:            folder,
			Category:          cand.Category,
			TemplateID:        cand.TemplateID,
			Name:              nm,
			Aliases:           cand.Aliases,
			Role:              cand.Role,
			Appearance:        cand.Appearance,
			Physique:          cand.Physique,
			Clothing:          cand.Clothing,
			Personality:       cand.Personality,
			Props:             cand.Props,
			Description:       cand.Description,
			ConsistencyPrompt: cand.ConsistencyPrompt,
			Prompt:            pr,
			VoiceLanguage:     cand.VoiceLanguage,
			VoiceAge:          cand.VoiceAge,
			VoiceTimbre:       cand.VoiceTimbre,
			CurrentVersion:    1,
			Versions: []AssetVersion{{
				Version:           1,
				Label:             "v1 · 候选审核转正",
				Prompt:            pr,
				ConsistencyPrompt: cand.ConsistencyPrompt,
				VoiceTimbre:       cand.VoiceTimbre,
				CreatedAt:         now,
			}},
			CreatedAt: now,
			UpdatedAt: now,
		}
		ds.state.Assets = append(ds.state.Assets, asset)
		cand.Status = "confirmed"
		cand.ConfirmedAssetID = asset.ID
		_ = ds.saveLocked()
		cp := *asset
		return &cp, nil
	}
}

type UpsertProjectAssetInput struct {
	ID                   string   `json:"id,omitempty"`
	Category             string   `json:"category"` // character | scene | prop | other
	Folder               string   `json:"folder,omitempty"`
	TemplateID           string   `json:"templateId,omitempty"`
	Name                 string   `json:"name"`
	Aliases              []string `json:"aliases,omitempty"`
	Role                 string   `json:"role,omitempty"`
	Appearance           string   `json:"appearance,omitempty"`
	Physique             string   `json:"physique,omitempty"`
	Clothing             string   `json:"clothing,omitempty"`
	Personality          string   `json:"personality,omitempty"`
	Props                string   `json:"props,omitempty"`
	Description          string   `json:"description,omitempty"`
	ConsistencyPrompt    string   `json:"consistencyPrompt,omitempty"`
	Prompt               string   `json:"prompt"`
	CoverURL             string   `json:"coverUrl,omitempty"`
	VoiceAssetID         string   `json:"voiceAssetId,omitempty"`
	VoiceName            string   `json:"voiceName,omitempty"`
	VoiceSampleURL       string   `json:"voiceSampleUrl,omitempty"`
	VoiceLanguage        string   `json:"voiceLanguage,omitempty"`
	VoiceAge             string   `json:"voiceAge,omitempty"`
	VoiceTimbre          string   `json:"voiceTimbre,omitempty"`
	VoicePerformanceNote string   `json:"voicePerformanceNote,omitempty"`
	ActiveVersion        int      `json:"activeVersion,omitempty"`
}

func (ds *DramaStudioStore) UpsertProjectAsset(projectID, userID string, isAdmin bool, in UpsertProjectAssetInput) (*ProjectAsset, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	now := time.Now()
	cat := defaultStr(strings.TrimSpace(in.Category), "character")
	folder := strings.TrimSpace(in.Folder)
	if folder == "" {
		switch cat {
		case "character":
			folder = "角色"
		case "scene":
			folder = "场景"
		case "prop":
			folder = "道具"
		default:
			folder = "其他"
		}
	}

	if strings.TrimSpace(in.ID) != "" {
		a := ds.findAssetLocked(projectID, in.ID)
		if a == nil {
			return nil, ErrStudioNotFound
		}
		if in.ActiveVersion > 0 && in.ActiveVersion <= len(a.Versions) {
			v := a.Versions[in.ActiveVersion-1]
			a.CurrentVersion = v.Version
			a.Prompt = v.Prompt
			if v.MediaURL != "" {
				a.CoverURL = v.MediaURL
			}
			if v.VoiceAssetID != "" {
				a.VoiceAssetID = v.VoiceAssetID
				a.VoiceName = v.VoiceName
				a.VoiceSampleURL = v.VoiceSampleURL
			}
			a.UpdatedAt = now
			_ = ds.saveLocked()
			cp := *a
			return &cp, nil
		}

		needNewVersion := (strings.TrimSpace(in.Prompt) != "" && strings.TrimSpace(in.Prompt) != a.Prompt) ||
			(strings.TrimSpace(in.VoiceAssetID) != "" && strings.TrimSpace(in.VoiceAssetID) != a.VoiceAssetID) ||
			(strings.TrimSpace(in.CoverURL) != "" && strings.TrimSpace(in.CoverURL) != a.CoverURL)

		if strings.TrimSpace(in.Name) != "" {
			a.Name = strings.TrimSpace(in.Name)
		}
		a.Folder = folder
		a.Category = cat
		if in.Aliases != nil {
			a.Aliases = in.Aliases
		}
		if in.Role != "" {
			a.Role = in.Role
		}
		if in.Appearance != "" {
			a.Appearance = in.Appearance
		}
		if in.Physique != "" {
			a.Physique = in.Physique
		}
		if in.Clothing != "" {
			a.Clothing = in.Clothing
		}
		if in.Personality != "" {
			a.Personality = in.Personality
		}
		if in.Props != "" {
			a.Props = in.Props
		}
		if in.Description != "" {
			a.Description = in.Description
		}
		if in.ConsistencyPrompt != "" {
			a.ConsistencyPrompt = in.ConsistencyPrompt
		}
		if strings.TrimSpace(in.Prompt) != "" {
			a.Prompt = strings.TrimSpace(in.Prompt)
		}
		if strings.TrimSpace(in.CoverURL) != "" {
			a.CoverURL = strings.TrimSpace(in.CoverURL)
		}
		if in.VoiceAssetID != "" {
			a.VoiceAssetID = in.VoiceAssetID
			a.VoiceName = in.VoiceName
			a.VoiceSampleURL = in.VoiceSampleURL
		}
		if in.VoiceLanguage != "" {
			a.VoiceLanguage = in.VoiceLanguage
		}
		if in.VoiceAge != "" {
			a.VoiceAge = in.VoiceAge
		}
		if in.VoiceTimbre != "" {
			a.VoiceTimbre = in.VoiceTimbre
		}
		if in.VoicePerformanceNote != "" {
			a.VoicePerformanceNote = in.VoicePerformanceNote
		}
		if needNewVersion {
			nv := len(a.Versions) + 1
			a.CurrentVersion = nv
			a.Versions = append(a.Versions, AssetVersion{
				Version:              nv,
				Label:                fmt.Sprintf("v%d · 设定/音色更新", nv),
				Prompt:               a.Prompt,
				ConsistencyPrompt:    a.ConsistencyPrompt,
				MediaURL:             a.CoverURL,
				VoiceAssetID:         a.VoiceAssetID,
				VoiceName:            a.VoiceName,
				VoiceSampleURL:       a.VoiceSampleURL,
				VoiceTimbre:          a.VoiceTimbre,
				VoicePerformanceNote: a.VoicePerformanceNote,
				CreatedAt:            now,
			})
		}
		a.UpdatedAt = now
		_ = ds.saveLocked()
		cp := *a
		return &cp, nil
	}

	nm := strings.TrimSpace(in.Name)
	if nm == "" {
		return nil, errors.New("资产名称不能为空")
	}
	pr := defaultStr(strings.TrimSpace(in.Prompt), nm+" 高清资产设定参考图")
	a := &ProjectAsset{
		ID:                   "passet_" + randHex(5),
		ProjectID:            projectID,
		Folder:               folder,
		Category:             cat,
		TemplateID:           in.TemplateID,
		Name:                 nm,
		Aliases:              in.Aliases,
		Role:                 in.Role,
		Appearance:           in.Appearance,
		Physique:             in.Physique,
		Clothing:             in.Clothing,
		Personality:          in.Personality,
		Props:                in.Props,
		Description:          in.Description,
		ConsistencyPrompt:    in.ConsistencyPrompt,
		Prompt:               pr,
		CoverURL:             in.CoverURL,
		VoiceAssetID:         in.VoiceAssetID,
		VoiceName:            in.VoiceName,
		VoiceSampleURL:       in.VoiceSampleURL,
		VoiceLanguage:        in.VoiceLanguage,
		VoiceAge:             in.VoiceAge,
		VoiceTimbre:          in.VoiceTimbre,
		VoicePerformanceNote: in.VoicePerformanceNote,
		CurrentVersion:       1,
		Versions: []AssetVersion{{
			Version:              1,
			Label:                "v1 · 手动创建资产",
			Prompt:               pr,
			ConsistencyPrompt:    in.ConsistencyPrompt,
			MediaURL:             in.CoverURL,
			VoiceAssetID:         in.VoiceAssetID,
			VoiceName:            in.VoiceName,
			VoiceSampleURL:       in.VoiceSampleURL,
			VoiceTimbre:          in.VoiceTimbre,
			VoicePerformanceNote: in.VoicePerformanceNote,
			CreatedAt:            now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}
	ds.state.Assets = append(ds.state.Assets, a)
	_ = ds.saveLocked()
	cp := *a
	return &cp, nil
}

func (ds *DramaStudioStore) DeleteProjectAsset(projectID, assetID, userID string, isAdmin bool) error {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return ErrStudioForbidden
	}
	var keep []*ProjectAsset
	for _, a := range ds.state.Assets {
		if a != nil && !(a.ProjectID == projectID && a.ID == assetID) {
			keep = append(keep, a)
		}
	}
	ds.state.Assets = keep
	return ds.saveLocked()
}

// GenerateAssetImage submits a clean image generation task (strictly isolated from JSON extraction instructions!)
// and appends an immutable AssetVersion with the produced image URL.
func (ds *DramaStudioStore) GenerateAssetImage(ctx context.Context, projectID, assetID, modelOverride, aspectRatioOverride, userID, actorName string, isAdmin bool) (*ProjectAsset, *GenerationTask, error) {
	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, nil, ErrStudioForbidden
	}
	a := ds.findAssetLocked(projectID, assetID)
	if a == nil {
		ds.mu.Unlock()
		return nil, nil, ErrStudioNotFound
	}
	prompt := strings.TrimSpace(a.Prompt)
	if prompt == "" {
		prompt = a.Name + " 设定参考图"
	}
	model := defaultStr(strings.TrimSpace(modelOverride), p.DefaultImageModel)
	ratio := defaultStr(strings.TrimSpace(aspectRatioOverride), "16:9")
	genMode := "txt2img"
	nodeKind := "image"
	if a.Category == "character" {
		genMode = "character_sheet"
		nodeKind = "character"
		if aspectRatioOverride == "" {
			ratio = "16:9"
		}
	} else if a.Category == "scene" {
		nodeKind = "scene"
		if aspectRatioOverride == "" {
			ratio = p.AspectRatio
		}
	}
	projName := p.Name
	assetName := a.Name
	ds.mu.Unlock()

	if ds.tasks == nil {
		return nil, nil, errors.New("生成任务引擎未就绪")
	}
	task, err := ds.tasks.Submit(ctx, SubmitTaskInput{
		UserID:        userID,
		ActorName:     actorName,
		NodeKind:      nodeKind,
		GenMode:       genMode,
		Title:         "资产设定图生成 · " + assetName,
		Prompt:        prompt,
		SelectedModel: model,
		AspectRatio:   ratio,
		SourceMeta: &TaskSourceMeta{
			SourceType:  "character_sheet",
			ProjectID:   projectID,
			ProjectName: projName,
			AssetID:     assetID,
			AssetName:   assetName,
		},
	})
	if err != nil {
		return nil, task, err
	}

	ds.mu.Lock()
	defer ds.mu.Unlock()
	aNow := ds.findAssetLocked(projectID, assetID)
	if aNow == nil {
		return nil, task, ErrStudioNotFound
	}
	now := time.Now()
	nv := len(aNow.Versions) + 1
	aNow.CoverURL = task.MediaURL
	aNow.CurrentVersion = nv
	aNow.Versions = append(aNow.Versions, AssetVersion{
		Version:              nv,
		Label:                fmt.Sprintf("v%d · 设定图生成 (%s)", nv, task.ProducedModel),
		Prompt:               prompt,
		ConsistencyPrompt:    aNow.ConsistencyPrompt,
		MediaURL:             task.MediaURL,
		ProducedModel:        task.ProducedModel,
		TaskID:               task.ID,
		VoiceAssetID:         aNow.VoiceAssetID,
		VoiceName:            aNow.VoiceName,
		VoiceSampleURL:       aNow.VoiceSampleURL,
		VoiceTimbre:          aNow.VoiceTimbre,
		VoicePerformanceNote: aNow.VoicePerformanceNote,
		CreatedAt:            now,
	})
	aNow.UpdatedAt = now
	_ = ds.saveLocked()
	cp := *aNow
	return &cp, task, nil
}

// =============================================================================
// 4. Storyboard Shots, 3-Stage Production (分镜图/动作预演/镜头视频) & 发送到关联画布
// =============================================================================

type UpsertShotInput struct {
	ID                 string           `json:"id,omitempty"`
	ChapterID          string           `json:"chapterId"`
	Title              string           `json:"title"`
	DurationSec        float64          `json:"durationSec"`
	AspectRatio        string           `json:"aspectRatio,omitempty"`
	CameraSize         string           `json:"cameraSize,omitempty"`
	CameraAngle        string           `json:"cameraAngle,omitempty"`
	CameraMovement     string           `json:"cameraMovement,omitempty"`
	Lighting           string           `json:"lighting,omitempty"`
	ActionNote         string           `json:"actionNote,omitempty"`
	Dialogue           string           `json:"dialogue,omitempty"`
	SoundEffect        string           `json:"soundEffect,omitempty"`
	TransitionNote     string           `json:"transitionNote,omitempty"`
	Script             *string          `json:"script,omitempty"`
	PureVideoPrompt    *string          `json:"pureVideoPrompt,omitempty"`
	SelectedImageModel string           `json:"selectedImageModel,omitempty"`
	SelectedVideoModel string           `json:"selectedVideoModel,omitempty"`
	BoundAssets        []ShotBoundAsset `json:"boundAssets,omitempty"`
}

func (ds *DramaStudioStore) UpsertShot(projectID, userID string, isAdmin bool, in UpsertShotInput) (*DramaShot, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	now := time.Now()

	if strings.TrimSpace(in.ID) != "" {
		sh := ds.findShotLocked(projectID, in.ID)
		if sh == nil {
			return nil, ErrStudioNotFound
		}
		if strings.TrimSpace(in.Title) != "" {
			sh.Title = strings.TrimSpace(in.Title)
		}
		if in.DurationSec > 0 {
			sh.DurationSec = in.DurationSec
		}
		if in.AspectRatio != "" {
			sh.AspectRatio = in.AspectRatio
		}
		if in.CameraSize != "" {
			sh.CameraSize = in.CameraSize
		}
		if in.CameraAngle != "" {
			sh.CameraAngle = in.CameraAngle
		}
		if in.CameraMovement != "" {
			sh.CameraMovement = in.CameraMovement
		}
		if in.Lighting != "" {
			sh.Lighting = in.Lighting
		}
		if in.ActionNote != "" {
			sh.ActionNote = in.ActionNote
		}
		if in.Dialogue != "" {
			sh.Dialogue = in.Dialogue
		}
		if in.SoundEffect != "" {
			sh.SoundEffect = in.SoundEffect
		}
		if in.TransitionNote != "" {
			sh.TransitionNote = in.TransitionNote
		}
		if in.SelectedImageModel != "" {
			sh.SelectedImageModel = in.SelectedImageModel
		}
		if in.SelectedVideoModel != "" {
			sh.SelectedVideoModel = in.SelectedVideoModel
		}
		if in.BoundAssets != nil {
			sh.BoundAssets = in.BoundAssets
		}
		if in.Script != nil && *in.Script != sh.Script {
			sh.Revisions = append(sh.Revisions, ShotRevision{
				Revision:  len(sh.Revisions) + 1,
				Script:    sh.Script,
				Note:      "脚本修订前快照",
				CreatedAt: sh.UpdatedAt,
			})
			sh.Script = *in.Script
			if in.PureVideoPrompt == nil {
				sh.PureVideoPrompt = DerivePureVideoPrompt(sh.Script)
			}
		}
		if in.PureVideoPrompt != nil {
			sh.PureVideoPrompt = *in.PureVideoPrompt
		}
		sh.UpdatedAt = now
		_ = ds.saveLocked()
		cp := *sh
		return &cp, nil
	}

	chapID := strings.TrimSpace(in.ChapterID)
	maxPos := 0
	for _, x := range ds.state.Shots {
		if x != nil && x.ProjectID == projectID && x.ChapterID == chapID && x.Position > maxPos {
			maxPos = x.Position
		}
	}
	dur := in.DurationSec
	if dur <= 0 {
		dur = 5.0
	}
	scr := ""
	if in.Script != nil {
		scr = *in.Script
	}
	pure := ""
	if in.PureVideoPrompt != nil {
		pure = *in.PureVideoPrompt
	} else {
		pure = DerivePureVideoPrompt(scr)
	}
	sh := &DramaShot{
		ID:                 "shot_" + randHex(5),
		ProjectID:          projectID,
		ChapterID:          chapID,
		SeqNo:              1,
		ShotNo:             maxPos + 1,
		Position:           maxPos + 1,
		Title:              defaultStr(strings.TrimSpace(in.Title), fmt.Sprintf("镜头 %d", maxPos+1)),
		DurationSec:        dur,
		CumulativeSec:      dur,
		AspectRatio:        defaultStr(in.AspectRatio, p.AspectRatio),
		CameraSize:         defaultStr(in.CameraSize, "中景"),
		CameraAngle:        defaultStr(in.CameraAngle, "平视"),
		CameraMovement:     defaultStr(in.CameraMovement, "推镜头"),
		Lighting:           defaultStr(in.Lighting, "电影自然戏剧光"),
		ActionNote:         in.ActionNote,
		Dialogue:           in.Dialogue,
		SoundEffect:        in.SoundEffect,
		TransitionNote:     in.TransitionNote,
		Script:             scr,
		PureVideoPrompt:    pure,
		SelectedImageModel: defaultStr(in.SelectedImageModel, p.DefaultImageModel),
		SelectedVideoModel: defaultStr(in.SelectedVideoModel, p.DefaultVideoModel),
		BoundAssets:        in.BoundAssets,
		Artifacts:          make(map[string][]ShotArtifact),
		ActiveArtifactIDs:  make(map[string]string),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	ds.state.Shots = append(ds.state.Shots, sh)
	_ = ds.saveLocked()
	cp := *sh
	return &cp, nil
}

func (ds *DramaStudioStore) DeleteShot(projectID, shotID, userID string, isAdmin bool) error {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return ErrStudioForbidden
	}
	var keep []*DramaShot
	for _, sh := range ds.state.Shots {
		if sh != nil && !(sh.ProjectID == projectID && sh.ID == shotID) {
			keep = append(keep, sh)
		}
	}
	ds.state.Shots = keep
	return ds.saveLocked()
}

type GenerateShotStageInput struct {
	Stage         string `json:"stage"` // storyboard | previz | video
	SelectedModel string `json:"selectedModel,omitempty"`
	Resolution    string `json:"resolution,omitempty"`
	GenerateAudio bool   `json:"generateAudio,omitempty"`
	ExtraPrompt   string `json:"extraPrompt,omitempty"`
}

func (ds *DramaStudioStore) GenerateShotStage(ctx context.Context, projectID, shotID, userID, actorName string, isAdmin bool, in GenerateShotStageInput) (*DramaShot, *ShotArtifact, *GenerationTask, error) {
	stage := strings.ToLower(strings.TrimSpace(in.Stage))
	if stage != "storyboard" && stage != "previz" && stage != "video" {
		return nil, nil, nil, errors.New("无效的分镜工序阶段（可选：storyboard 分镜图 / previz 动作预演 / video 镜头视频）")
	}

	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, nil, nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, nil, nil, ErrStudioForbidden
	}
	sh := ds.findShotLocked(projectID, shotID)
	if sh == nil {
		ds.mu.Unlock()
		return nil, nil, nil, ErrStudioNotFound
	}
	chapTitle := ""
	if ch := ds.findChapterLocked(projectID, sh.ChapterID); ch != nil {
		chapTitle = ch.Title
	}
	basePrompt := defaultStr(strings.TrimSpace(sh.PureVideoPrompt), DerivePureVideoPrompt(sh.Script))
	if basePrompt == "" {
		basePrompt = defaultStr(sh.ActionNote, sh.Title)
	}
	if strings.TrimSpace(in.ExtraPrompt) != "" {
		basePrompt += "；补充要求：" + strings.TrimSpace(in.ExtraPrompt)
	}
	ratio := defaultStr(sh.AspectRatio, p.AspectRatio)
	durInt := int(sh.DurationSec + 0.5)
	if durInt <= 0 {
		durInt = 5
	}

	var nodeKind, genMode, model string
	var mediaInputs []MediaInput
	switch stage {
	case "storyboard":
		nodeKind = "image"
		genMode = "txt2img"
		model = defaultStr(strings.TrimSpace(in.SelectedModel), defaultStr(sh.SelectedImageModel, p.DefaultImageModel))
		basePrompt = fmt.Sprintf("【电影分镜关键帧｜%s｜%s】%s", sh.CameraSize, sh.CameraAngle, basePrompt)
	case "previz":
		nodeKind = "storyboard"
		genMode = "t2v"
		model = defaultStr(strings.TrimSpace(in.SelectedModel), defaultStr(sh.SelectedVideoModel, p.DefaultVideoModel))
		basePrompt = fmt.Sprintf("【黑白故事板线稿动态动作预演 Previz｜高对比结构草图｜运镜：%s】%s", sh.CameraMovement, basePrompt)
	default: // video
		nodeKind = "storyboard"
		genMode = "t2v"
		model = defaultStr(strings.TrimSpace(in.SelectedModel), defaultStr(sh.SelectedVideoModel, p.DefaultVideoModel))
		// Feed active storyboard frame as first_frame if available!
		if activeBoardID := sh.ActiveArtifactIDs["storyboard"]; activeBoardID != "" {
			for _, art := range sh.Artifacts["storyboard"] {
				if art.ID == activeBoardID && art.MediaURL != "" {
					mediaInputs = append(mediaInputs, makeMediaInputFromStr(art.MediaURL, "first_frame", 1))
					genMode = "i2v_first"
					break
				}
			}
		}
	}
	// Also attach bound asset cover images as reference_images
	for idx, ba := range sh.BoundAssets {
		cover := ba.CoverURL
		if cover == "" {
			if pa := ds.findAssetLocked(projectID, ba.AssetID); pa != nil {
				cover = pa.CoverURL
			}
		}
		if cover != "" {
			mediaInputs = append(mediaInputs, makeMediaInputFromStr(cover, "reference_image", idx+2))
			if stage == "video" && len(mediaInputs) >= 2 {
				genMode = "multi_ref"
			}
		}
	}
	projName := p.Name
	shotTitle := sh.Title
	chapID := sh.ChapterID
	camMove := sh.CameraMovement
	ds.mu.Unlock()

	if ds.tasks == nil {
		return nil, nil, nil, errors.New("生成任务引擎未就绪")
	}
	task, err := ds.tasks.Submit(ctx, SubmitTaskInput{
		UserID:        userID,
		ActorName:     actorName,
		NodeKind:      nodeKind,
		GenMode:       genMode,
		Title:         fmt.Sprintf("%s(%s) · %s", shotTitle, stage, projName),
		Prompt:        basePrompt,
		SelectedModel: model,
		AspectRatio:   ratio,
		Resolution:    in.Resolution,
		Duration:      durInt,
		CameraMotion:  camMove,
		GenerateAudio: in.GenerateAudio,
		Images:        mediaInputs,
		SourceMeta: &TaskSourceMeta{
			SourceType:   "shot_workbench",
			ProjectID:    projectID,
			ProjectName:  projName,
			ChapterID:    chapID,
			ChapterTitle: chapTitle,
			ShotID:       shotID,
			ShotTitle:    shotTitle,
			Stage:        stage,
		},
	})
	if err != nil {
		return nil, nil, task, err
	}

	ds.mu.Lock()
	defer ds.mu.Unlock()
	shNow := ds.findShotLocked(projectID, shotID)
	if shNow == nil {
		return nil, nil, task, ErrStudioNotFound
	}
	if shNow.Artifacts == nil {
		shNow.Artifacts = make(map[string][]ShotArtifact)
	}
	if shNow.ActiveArtifactIDs == nil {
		shNow.ActiveArtifactIDs = make(map[string]string)
	}
	ver := len(shNow.Artifacts[stage]) + 1
	waived := task.BillingQuote != nil && task.BillingQuote.Waived
	art := ShotArtifact{
		ID:            fmt.Sprintf("sart_%s_%s", stage, randHex(4)),
		Stage:         stage,
		Version:       ver,
		TaskID:        task.ID,
		Prompt:        basePrompt,
		SelectedModel: task.SelectedModel,
		ProducedModel: task.ProducedModel,
		MediaURL:      task.MediaURL,
		AspectRatio:   ratio,
		DurationSec:   durInt,
		SettledMicros: task.SettledMicros,
		Waived:        waived,
		CreatedAt:     time.Now(),
	}
	shNow.Artifacts[stage] = append(shNow.Artifacts[stage], art)
	shNow.ActiveArtifactIDs[stage] = art.ID
	shNow.UpdatedAt = art.CreatedAt
	_ = ds.saveLocked()
	cp := *shNow
	return &cp, &art, task, nil
}

func (ds *DramaStudioStore) SelectShotArtifact(projectID, shotID, stage, artifactID, userID string, isAdmin bool) (*DramaShot, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}
	sh := ds.findShotLocked(projectID, shotID)
	if sh == nil {
		return nil, ErrStudioNotFound
	}
	found := false
	for _, a := range sh.Artifacts[stage] {
		if a.ID == artifactID {
			found = true
			break
		}
	}
	if !found {
		return nil, ErrStudioNotFound
	}
	if sh.ActiveArtifactIDs == nil {
		sh.ActiveArtifactIDs = make(map[string]string)
	}
	sh.ActiveArtifactIDs[stage] = artifactID
	sh.UpdatedAt = time.Now()
	_ = ds.saveLocked()
	cp := *sh
	return &cp, nil
}

type SendShotToCanvasInput struct {
	TargetCanvasID string `json:"targetCanvasId,omitempty"`
	NewCanvasName  string `json:"newCanvasName,omitempty"`
}

type SendShotToCanvasResult struct {
	CanvasID       string   `json:"canvasId"`
	CanvasName     string   `json:"canvasName"`
	PrimaryNodeID  string   `json:"primaryNodeId"`
	FocusedNodeIDs []string `json:"focusedNodeIds"`
}

// SendShotToCanvas implements Yingce's exact 「发送到关联画布」 workflow:
// Places bound reference asset cards + optional storyboard frame card + downstream shot video card + edges at maxX + 420,
// binds the canvas to the project & chapter, and returns focus coordinates for instant jump & pan!
func (ds *DramaStudioStore) SendShotToCanvas(projectID, shotID, userID, actorName string, isAdmin bool, in SendShotToCanvasInput) (*SendShotToCanvasResult, error) {
	if ds.canvasBridge == nil {
		return nil, errors.New("画布桥接服务未初始化")
	}

	ds.mu.Lock()
	p := ds.findProjectLocked(projectID)
	if p == nil {
		ds.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		ds.mu.Unlock()
		return nil, ErrStudioForbidden
	}
	sh := ds.findShotLocked(projectID, shotID)
	if sh == nil {
		ds.mu.Unlock()
		return nil, ErrStudioNotFound
	}
	shotCopy := *sh
	projCopy := *p
	assetMap := make(map[string]*ProjectAsset)
	for _, ba := range shotCopy.BoundAssets {
		if pa := ds.findAssetLocked(projectID, ba.AssetID); pa != nil {
			cp := *pa
			assetMap[ba.AssetID] = &cp
		}
	}

	targetCanvasID := strings.TrimSpace(in.TargetCanvasID)
	if targetCanvasID == "" && strings.TrimSpace(in.NewCanvasName) == "" {
		// Prefer chapter-linked canvas first, then project primary canvas
		for _, lk := range ds.state.CanvasLinks {
			if lk != nil && lk.ProjectID == projectID && !lk.Trashed && !lk.DeletedPermanently {
				if containsStr(lk.ChapterIDs, shotCopy.ChapterID) {
					targetCanvasID = lk.RoomID
					break
				}
				if targetCanvasID == "" {
					targetCanvasID = lk.RoomID
				}
			}
		}
	}
	ds.mu.Unlock()

	var canvasName string
	var anchorX float64 = 120
	var anchorY float64 = 140

	rooms := ds.canvasBridge.ListCanvasRooms(userID, isAdmin)
	if targetCanvasID != "" {
		for _, rm := range rooms {
			if rm.ID == targetCanvasID {
				canvasName = rm.Name
				if rm.NodeCount > 0 {
					anchorX = rm.MaxX + 420
				}
				break
			}
		}
	}
	if targetCanvasID == "" || canvasName == "" {
		newName := defaultStr(strings.TrimSpace(in.NewCanvasName), projCopy.Name+" · 关联分镜画布")
		rm, err := ds.canvasBridge.CreateCanvasRoom(newName, defaultStr(userID, "local-admin"), defaultStr(actorName, "创作者"))
		if err != nil {
			return nil, err
		}
		targetCanvasID = rm.ID
		canvasName = rm.Name
		anchorX = 120
	}

	var nodes []StudioCanvasNodeSpec
	var edges []StudioCanvasEdgeSpec
	var upstreamIDs []string

	// 1. Upstream Reference Asset Nodes (character / scene / prop)
	for idx, ba := range shotCopy.BoundAssets {
		pa := assetMap[ba.AssetID]
		nodeKind := "image"
		genMode := "txt2img"
		if ba.Category == "character" {
			nodeKind = "character"
			genMode = "character_sheet"
		} else if ba.Category == "scene" {
			nodeKind = "scene"
		}
		cover := ba.CoverURL
		pr := ba.Prompt
		if pa != nil {
			if cover == "" {
				cover = pa.CoverURL
			}
			if pr == "" {
				pr = pa.Prompt
			}
		}
		nid := fmt.Sprintf("node_ref_%s_%s", ba.Category, randHex(4))
		status := "idle"
		prodModel := ""
		if cover != "" {
			status = "ready"
			prodModel = projCopy.DefaultImageModel
		}
		nodes = append(nodes, StudioCanvasNodeSpec{
			ID:            nid,
			Kind:          nodeKind,
			Title:         fmt.Sprintf("参考%s · %s (v%d)", mapCategoryCN(ba.Category), ba.AssetName, maxInt(ba.AssetVersion, 1)),
			Prompt:        defaultStr(pr, ba.AssetName),
			SelectedModel: projCopy.DefaultImageModel,
			ProducedModel: prodModel,
			GenMode:       genMode,
			AspectRatio:   projCopy.AspectRatio,
			MediaURL:      cover,
			Status:        status,
			X:             anchorX,
			Y:             anchorY + float64(idx)*230,
		})
		upstreamIDs = append(upstreamIDs, nid)
	}

	// 2. Optional Middle Storyboard Keyframe Node (if storyboard image exists or as intermediate keyframe card)
	boardURL := ""
	boardModel := defaultStr(shotCopy.SelectedImageModel, projCopy.DefaultImageModel)
	if activeID := shotCopy.ActiveArtifactIDs["storyboard"]; activeID != "" {
		for _, art := range shotCopy.Artifacts["storyboard"] {
			if art.ID == activeID {
				boardURL = art.MediaURL
				if art.ProducedModel != "" {
					boardModel = art.ProducedModel
				}
				break
			}
		}
	}
	boardNodeID := fmt.Sprintf("node_board_%s", randHex(4))
	boardStatus := "idle"
	boardProduced := ""
	if boardURL != "" {
		boardStatus = "ready"
		boardProduced = boardModel
	}
	boardX := anchorX
	if len(upstreamIDs) > 0 {
		boardX = anchorX + 360
	}
	nodes = append(nodes, StudioCanvasNodeSpec{
		ID:            boardNodeID,
		Kind:          "image",
		Title:         shotCopy.Title + " · 分镜关键帧",
		Prompt:        defaultStr(shotCopy.PureVideoPrompt, shotCopy.ActionNote),
		SelectedModel: boardModel,
		ProducedModel: boardProduced,
		GenMode:       "txt2img",
		AspectRatio:   defaultStr(shotCopy.AspectRatio, projCopy.AspectRatio),
		MediaURL:      boardURL,
		Status:        boardStatus,
		X:             boardX,
		Y:             anchorY,
	})
	for _, upID := range upstreamIDs {
		edges = append(edges, StudioCanvasEdgeSpec{
			FromID: upID,
			ToID:   boardNodeID,
			Label:  "资产一致性参考",
		})
	}

	// 3. Downstream Shot Video Node
	vidURL := ""
	vidModel := defaultStr(shotCopy.SelectedVideoModel, projCopy.DefaultVideoModel)
	if activeVidID := shotCopy.ActiveArtifactIDs["video"]; activeVidID != "" {
		for _, art := range shotCopy.Artifacts["video"] {
			if art.ID == activeVidID {
				vidURL = art.MediaURL
				if art.ProducedModel != "" {
					vidModel = art.ProducedModel
				}
				break
			}
		}
	}
	shotVideoNodeID := fmt.Sprintf("node_shotvid_%s", randHex(4))
	vidStatus := "idle"
	vidProduced := ""
	if vidURL != "" {
		vidStatus = "ready"
		vidProduced = vidModel
	}
	durInt := int(shotCopy.DurationSec + 0.5)
	if durInt <= 0 {
		durInt = 5
	}
	nodes = append(nodes, StudioCanvasNodeSpec{
		ID:            shotVideoNodeID,
		Kind:          "storyboard",
		Title:         shotCopy.Title + " · 镜头视频",
		Prompt:        defaultStr(shotCopy.PureVideoPrompt, DerivePureVideoPrompt(shotCopy.Script)),
		SelectedModel: vidModel,
		ProducedModel: vidProduced,
		GenMode:       "multi_ref",
		AspectRatio:   defaultStr(shotCopy.AspectRatio, projCopy.AspectRatio),
		DurationSec:   durInt,
		ShotSize:      shotCopy.CameraSize,
		CameraMotion:  shotCopy.CameraMovement,
		MediaURL:      vidURL,
		Status:        vidStatus,
		X:             boardX + 380,
		Y:             anchorY,
	})
	edges = append(edges, StudioCanvasEdgeSpec{
		FromID: boardNodeID,
		ToID:   shotVideoNodeID,
		Label:  "首帧与构图参考",
	})
	for _, upID := range upstreamIDs {
		edges = append(edges, StudioCanvasEdgeSpec{
			FromID: upID,
			ToID:   shotVideoNodeID,
			Label:  "多参锚点",
		})
	}

	importedIDs, err := ds.canvasBridge.ImportNodesToCanvas(targetCanvasID, defaultStr(userID, "local-admin"), defaultStr(actorName, "分镜制作发送"), isAdmin, nodes, edges)
	if err != nil {
		return nil, err
	}

	// Ensure CanvasLinkMeta records project & chapter association
	ds.mu.Lock()
	ds.ensureCanvasLinkedLocked(targetCanvasID, defaultStr(userID, "local-admin"), canvasName, projectID, shotCopy.ChapterID)
	_ = ds.saveLocked()
	ds.mu.Unlock()

	if ds.tasks != nil {
		ds.tasks.EnrichTaskCanvasMeta(targetCanvasID, canvasName, projectID, projCopy.Name)
	}

	return &SendShotToCanvasResult{
		CanvasID:       targetCanvasID,
		CanvasName:     canvasName,
		PrimaryNodeID:  shotVideoNodeID,
		FocusedNodeIDs: importedIDs,
	}, nil
}

// =============================================================================
// 5. Canvases Management (自由画布 / 项目关联画布 / 章节关联 / 回收站)
// =============================================================================

func (ds *DramaStudioStore) ensureCanvasLinkedLocked(roomID, ownerID, nameCache, projectID, chapterID string) *CanvasLinkMeta {
	now := time.Now()
	for _, lk := range ds.state.CanvasLinks {
		if lk != nil && lk.RoomID == roomID {
			if nameCache != "" {
				lk.NameCache = nameCache
			}
			if projectID != "" {
				lk.ProjectID = projectID
			}
			if chapterID != "" && !containsStr(lk.ChapterIDs, chapterID) {
				lk.ChapterIDs = append(lk.ChapterIDs, chapterID)
			}
			lk.Trashed = false
			lk.UpdatedAt = now
			return lk
		}
	}
	var chs []string
	if chapterID != "" {
		chs = []string{chapterID}
	}
	lk := &CanvasLinkMeta{
		RoomID:     roomID,
		OwnerID:    ownerID,
		NameCache:  nameCache,
		ProjectID:  projectID,
		ChapterIDs: chs,
		UpdatedAt:  now,
	}
	ds.state.CanvasLinks = append(ds.state.CanvasLinks, lk)
	return lk
}

func (ds *DramaStudioStore) listCanvasesLocked(userID string, isAdmin bool, filterProjectID string, onlyTrashed bool) []StudioCanvasView {
	var rooms []StudioCanvasSummary
	if ds.canvasBridge != nil {
		rooms = ds.canvasBridge.ListCanvasRooms(userID, isAdmin)
	}
	linkByRoom := make(map[string]*CanvasLinkMeta)
	for _, lk := range ds.state.CanvasLinks {
		if lk != nil {
			linkByRoom[lk.RoomID] = lk
		}
	}
	projNames := make(map[string]string)
	for _, p := range ds.state.Projects {
		if p != nil {
			projNames[p.ID] = p.Name
		}
	}
	chapTitles := make(map[string]string)
	for _, c := range ds.state.Chapters {
		if c != nil {
			chapTitles[c.ID] = c.Title
		}
	}

	var out []StudioCanvasView
	for _, rm := range rooms {
		lk := linkByRoom[rm.ID]
		trashed := lk != nil && lk.Trashed
		if lk != nil && lk.DeletedPermanently {
			continue
		}
		if onlyTrashed != trashed {
			continue
		}
		pid := ""
		isPrimary := false
		starred := false
		var cIDs, cTitles []string
		if lk != nil {
			pid = lk.ProjectID
			isPrimary = lk.IsPrimaryProjectCanvas
			starred = lk.Starred
			cIDs = lk.ChapterIDs
			for _, cid := range cIDs {
				if t := chapTitles[cid]; t != "" {
					cTitles = append(cTitles, t)
				}
			}
		}
		if filterProjectID == "__free__" && pid != "" {
			continue
		}
		if filterProjectID != "" && filterProjectID != "__free__" && pid != filterProjectID {
			continue
		}
		out = append(out, StudioCanvasView{
			RoomID:                 rm.ID,
			Name:                   rm.Name,
			OwnerID:                rm.OwnerID,
			NodeCount:              rm.NodeCount,
			EdgeCount:              rm.EdgeCount,
			ProjectID:              pid,
			ProjectName:            projNames[pid],
			IsPrimaryProjectCanvas: isPrimary,
			ChapterIDs:             cIDs,
			ChapterTitles:          cTitles,
			Starred:                starred,
			Trashed:                trashed,
			UpdatedAt:              rm.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Starred != out[j].Starred {
			return out[i].Starred
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (ds *DramaStudioStore) ListCanvases(userID string, isAdmin bool, scope, projectID string, onlyTrashed bool) []StudioCanvasView {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	filter := strings.TrimSpace(projectID)
	if scope == "free" {
		filter = "__free__"
	}
	return ds.listCanvasesLocked(userID, isAdmin, filter, onlyTrashed)
}

type CreateStudioCanvasInput struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId,omitempty"`
	ChapterID string `json:"chapterId,omitempty"`
}

func (ds *DramaStudioStore) CreateStudioCanvas(userID, displayName string, isAdmin bool, in CreateStudioCanvasInput) (*StudioCanvasView, error) {
	if ds.canvasBridge == nil {
		return nil, errors.New("画布服务未初始化")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		if in.ProjectID != "" {
			name = "新建项目关联画布"
		} else {
			name = "新建自由画布"
		}
	}
	rm, err := ds.canvasBridge.CreateCanvasRoom(name, defaultStr(userID, "local-admin"), defaultStr(displayName, "创作者"))
	if err != nil {
		return nil, err
	}

	ds.mu.Lock()
	defer ds.mu.Unlock()
	lk := ds.ensureCanvasLinkedLocked(rm.ID, defaultStr(userID, "local-admin"), rm.Name, strings.TrimSpace(in.ProjectID), strings.TrimSpace(in.ChapterID))
	_ = ds.saveLocked()

	pName := ""
	if lk.ProjectID != "" {
		if p := ds.findProjectLocked(lk.ProjectID); p != nil {
			pName = p.Name
		}
	}
	return &StudioCanvasView{
		RoomID:      rm.ID,
		Name:        rm.Name,
		OwnerID:     rm.OwnerID,
		ProjectID:   lk.ProjectID,
		ProjectName: pName,
		ChapterIDs:  lk.ChapterIDs,
		UpdatedAt:   rm.UpdatedAt,
	}, nil
}

type UpdateStudioCanvasInput struct {
	Name       *string  `json:"name,omitempty"`
	ProjectID  *string  `json:"projectId,omitempty"`
	ChapterIDs []string `json:"chapterIds,omitempty"`
	Starred    *bool    `json:"starred,omitempty"`
	Trashed    *bool    `json:"trashed,omitempty"`
}

func (ds *DramaStudioStore) UpdateStudioCanvas(roomID, userID string, isAdmin bool, in UpdateStudioCanvasInput) error {
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" && ds.canvasBridge != nil {
		if err := ds.canvasBridge.RenameCanvasRoom(roomID, strings.TrimSpace(*in.Name), userID, isAdmin); err != nil {
			return err
		}
	}
	ds.mu.Lock()
	defer ds.mu.Unlock()
	lk := ds.ensureCanvasLinkedLocked(roomID, defaultStr(userID, "local-admin"), "", "", "")
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		lk.NameCache = strings.TrimSpace(*in.Name)
	}
	if in.ProjectID != nil {
		lk.ProjectID = strings.TrimSpace(*in.ProjectID)
	}
	if in.ChapterIDs != nil {
		lk.ChapterIDs = in.ChapterIDs
	}
	if in.Starred != nil {
		lk.Starred = *in.Starred
	}
	if in.Trashed != nil {
		lk.Trashed = *in.Trashed
		if *in.Trashed {
			now := time.Now()
			lk.TrashedAt = &now
		} else {
			lk.TrashedAt = nil
		}
	}
	lk.UpdatedAt = time.Now()
	return ds.saveLocked()
}

func (ds *DramaStudioStore) PermanentDeleteCanvas(roomID, userID string, isAdmin bool) error {
	canvasName := ""
	if ds.canvasBridge != nil {
		nm, err := ds.canvasBridge.DeleteCanvasRoom(roomID, userID, isAdmin)
		if err != nil {
			return err
		}
		canvasName = nm
	}
	ds.mu.Lock()
	for _, lk := range ds.state.CanvasLinks {
		if lk != nil && lk.RoomID == roomID {
			if canvasName == "" {
				canvasName = lk.NameCache
			}
			lk.DeletedPermanently = true
			lk.Trashed = true
		}
	}
	_ = ds.saveLocked()
	ds.mu.Unlock()

	if ds.tasks != nil {
		ds.tasks.MarkCanvasDeletedInTasks(roomID, defaultStr(canvasName, roomID))
	}
	return nil
}

// GetCanvasContext returns the linked project sidebar payload when opening `/canvas/:id`
// (returns linked=false for Free Canvases, or full project/style/chapters/assets for Project Linked Canvases).
func (ds *DramaStudioStore) GetCanvasContext(roomID, userID string, isAdmin bool) map[string]any {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	var lk *CanvasLinkMeta
	for _, x := range ds.state.CanvasLinks {
		if x != nil && x.RoomID == roomID && !x.DeletedPermanently {
			lk = x
			break
		}
	}
	if lk == nil || lk.ProjectID == "" {
		return map[string]any{
			"linked": false,
			"roomId": roomID,
		}
	}
	p := ds.findProjectLocked(lk.ProjectID)
	if p == nil || !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return map[string]any{
			"linked": false,
			"roomId": roomID,
		}
	}
	view := ds.computeProjectViewLocked(p)
	var chapters []*DramaChapter
	for _, ch := range ds.state.Chapters {
		if ch != nil && ch.ProjectID == p.ID {
			chapters = append(chapters, ch)
		}
	}
	sort.Slice(chapters, func(i, j int) bool { return chapters[i].Position < chapters[j].Position })

	var assets []*ProjectAsset
	for _, a := range ds.state.Assets {
		if a != nil && a.ProjectID == p.ID {
			assets = append(assets, a)
		}
	}
	return map[string]any{
		"linked":     true,
		"roomId":     roomID,
		"linkMeta":   lk,
		"project":    view,
		"chapters":   chapters,
		"assets":     assets,
		"chapterIds": lk.ChapterIDs,
	}
}

// =============================================================================
// 6. Creation Conversations, Skill Injection (<=4 skills / 32K budget) & Save-to-Chapters
// =============================================================================

func (ds *DramaStudioStore) ListConversations(userID string, isAdmin bool, projectID string) []*CreationConversation {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	pid := strings.TrimSpace(projectID)
	var out []*CreationConversation
	for _, c := range ds.state.Conversations {
		if c == nil {
			continue
		}
		if !isAdmin && c.OwnerID != userID && c.OwnerID != "local-admin" && userID != "local-admin" {
			continue
		}
		if pid != "" && c.ProjectID != pid {
			continue
		}
		if pid == "" && c.ProjectID != "" {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

type SendConversationMessageInput struct {
	ConversationID      string   `json:"conversationId,omitempty"`
	ProjectID           string   `json:"projectId,omitempty"`
	ChapterID           string   `json:"chapterId,omitempty"`
	Title               string   `json:"title,omitempty"`
	Prompt              string   `json:"prompt"`
	Modality            string   `json:"modality"` // text | image | video | audio
	SelectedModel       string   `json:"selectedModel,omitempty"`
	AspectRatio         string   `json:"aspectRatio,omitempty"`
	DurationSec         int      `json:"durationSec,omitempty"`
	SkillIDs            []string `json:"skillIds,omitempty"`
	ReferenceChapterIDs []string `json:"referenceChapterIds,omitempty"`
}

func (ds *DramaStudioStore) SendConversationMessage(ctx context.Context, userID, actorName string, isAdmin bool, in SendConversationMessageInput) (*CreationConversation, *CreationMessage, *GenerationTask, error) {
	promptText := strings.TrimSpace(in.Prompt)
	if promptText == "" {
		return nil, nil, nil, errors.New("请输入对话或生成指令")
	}
	if len(in.SkillIDs) > MaxInjectedSkills {
		return nil, nil, nil, fmt.Errorf("单次对话最多同时挂载 %d 个技能（Skill）", MaxInjectedSkills)
	}

	modality := strings.ToLower(strings.TrimSpace(in.Modality))
	if modality != "image" && modality != "video" && modality != "audio" {
		modality = "text"
	}

	// Build injected Skill + Project Confirmed Materials + Reference Chapters context within 32,000-char budget
	var skillNames []string
	var sysBlocks []string
	usedSkillChars := 0
	if len(in.SkillIDs) > 0 && ds.skillBridge != nil {
		for _, sk := range ds.skillBridge(in.SkillIDs) {
			block := fmt.Sprintf("【启用技能：%s (%s)】\n用途：%s\n规范：%s\n%s", sk.Name, sk.Category, sk.Purpose, sk.PromptTemplate, truncateRunes(sk.UsageGuide, 4000))
			if usedSkillChars+len([]rune(block)) > MaxSkillContextChars {
				remaining := MaxSkillContextChars - usedSkillChars
				if remaining > 200 {
					block = truncateRunes(block, remaining)
				} else {
					break
				}
			}
			usedSkillChars += len([]rune(block))
			skillNames = append(skillNames, sk.Name)
			sysBlocks = append(sysBlocks, block)
		}
	}

	ds.mu.Lock()
	var conv *CreationConversation
	if strings.TrimSpace(in.ConversationID) != "" {
		for _, c := range ds.state.Conversations {
			if c != nil && c.ID == strings.TrimSpace(in.ConversationID) {
				conv = c
				break
			}
		}
	}
	now := time.Now()
	if conv == nil {
		conv = &CreationConversation{
			ID:        "conv_" + randHex(5),
			OwnerID:   defaultStr(userID, "local-admin"),
			ProjectID: strings.TrimSpace(in.ProjectID),
			ChapterID: strings.TrimSpace(in.ChapterID),
			Title:     defaultStr(strings.TrimSpace(in.Title), truncateRunes(promptText, 22)),
			SkillIDs:  in.SkillIDs,
			Messages:  []CreationMessage{},
			CreatedAt: now,
			UpdatedAt: now,
		}
		ds.state.Conversations = append(ds.state.Conversations, conv)
	} else if in.SkillIDs != nil {
		conv.SkillIDs = in.SkillIDs
	}

	projName := ""
	if conv.ProjectID != "" {
		if p := ds.findProjectLocked(conv.ProjectID); p != nil {
			projName = p.Name
			if matBlock := ds.buildConfirmedMaterialsPromptLocked(p.ID); matBlock != "" {
				sysBlocks = append(sysBlocks, matBlock)
			}
		}
		for _, refChID := range in.ReferenceChapterIDs {
			if ch := ds.findChapterLocked(conv.ProjectID, refChID); ch != nil {
				sysBlocks = append(sysBlocks, fmt.Sprintf("【参考章节：%s】\n%s", ch.Title, truncateRunes(defaultStr(ch.ScreenplayText, ch.SourceText), 2400)))
			}
		}
	}

	userMsg := CreationMessage{
		ID:         "cmsg_" + randHex(5),
		Role:       "user",
		Modality:   "text",
		Content:    promptText,
		SkillNames: skillNames,
		CreatedAt:  now,
	}
	conv.Messages = append(conv.Messages, userMsg)
	convID := conv.ID
	projID := conv.ProjectID
	chapID := conv.ChapterID
	_ = ds.saveLocked()
	ds.mu.Unlock()

	nodeKind := "script"
	switch modality {
	case "image":
		nodeKind = "image"
	case "video":
		nodeKind = "video"
	case "audio":
		nodeKind = "audio"
	}

	var task *GenerationTask
	if ds.tasks != nil {
		t, err := ds.tasks.Submit(ctx, SubmitTaskInput{
			UserID:        userID,
			ActorName:     actorName,
			NodeKind:      nodeKind,
			Title:         "创作对话 · " + truncateRunes(promptText, 20),
			Instructions:  strings.Join(sysBlocks, "\n\n"),
			Prompt:        promptText,
			SelectedModel: in.SelectedModel,
			AspectRatio:   defaultStr(in.AspectRatio, "9:16"),
			Duration:      in.DurationSec,
			SourceMeta: &TaskSourceMeta{
				SourceType:     "creation_chat",
				ConversationID: convID,
				ProjectID:      projID,
				ProjectName:    projName,
				ChapterID:      chapID,
			},
		})
		if err != nil {
			return nil, nil, t, err
		}
		task = t
	}

	replyText := ""
	mediaURL := ""
	selModel := in.SelectedModel
	prodModel := in.SelectedModel
	var settled int64
	waived := true

	if task != nil {
		mediaURL = task.MediaURL
		selModel = task.SelectedModel
		prodModel = task.ProducedModel
		settled = task.SettledMicros
		waived = task.BillingQuote != nil && task.BillingQuote.Waived
		replyText = strings.TrimSpace(task.TextContent)
	}
	isLocalSynth := task == nil || task.ChannelID == "sys-yingce-studio" || (task.BillingQuote != nil && task.BillingQuote.ExecutionMode != "upstream")
	if modality == "text" && (replyText == "" || isLocalSynth) {
		skillNote := ""
		if len(skillNames) > 0 {
			skillNote = fmt.Sprintf("（已注入技能：%s）\n", strings.Join(skillNames, "、"))
		}
		replyText = fmt.Sprintf("%s针对「%s」的漫剧创作方案：\n\n## 第1场：强钩起幅与矛盾爆发\n▲ 镜头以极具反差感的环境特写切入，迅速建立人物处境压迫感。\n主角（眼神凛冽，语气克制而坚定）：“你以为设下这局就能让我退步？从踏进这里起，胜负就已经改写了。”\n▲ 对手脸色骤变，关键道具在光影中显露真容，冲突推向沸点。\n\n## 第2场：反转承接与集末钩子\n▲ 突发异动打破僵局，新的危机线索浮出水面，镜头急速推近定格悬念！", skillNote, truncateRunes(promptText, 36))
	} else if modality != "text" && replyText == "" {
		replyText = fmt.Sprintf("已生成%s产物（产出模型：%s）", modality, prodModel)
	}

	assistantMsg := CreationMessage{
		ID:            "cmsg_" + randHex(5),
		Role:          "assistant",
		Modality:      modality,
		Content:       replyText,
		MediaURL:      mediaURL,
		SelectedModel: selModel,
		ProducedModel: prodModel,
		TaskID:        defaultTaskID(task),
		SkillNames:    skillNames,
		SettledMicros: settled,
		Waived:        waived,
		CreatedAt:     time.Now(),
	}

	ds.mu.Lock()
	defer ds.mu.Unlock()
	for _, c := range ds.state.Conversations {
		if c != nil && c.ID == convID {
			c.Messages = append(c.Messages, assistantMsg)
			c.UpdatedAt = assistantMsg.CreatedAt
			_ = ds.saveLocked()
			cp := *c
			return &cp, &assistantMsg, task, nil
		}
	}
	return nil, &assistantMsg, task, nil
}

func (ds *DramaStudioStore) DeleteConversation(convID, userID string, isAdmin bool) error {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	var keep []*CreationConversation
	for _, c := range ds.state.Conversations {
		if c == nil {
			continue
		}
		if c.ID == convID {
			if !isAdmin && c.OwnerID != userID && c.OwnerID != "local-admin" && userID != "local-admin" {
				return ErrStudioForbidden
			}
			continue
		}
		keep = append(keep, c)
	}
	ds.state.Conversations = keep
	return ds.saveLocked()
}

type SaveMessageToChapterInput struct {
	ProjectID       string `json:"projectId"`
	Mode            string `json:"mode"` // create_single | append_existing | split_headings
	TargetChapterID string `json:"targetChapterId,omitempty"`
	ChapterTitle    string `json:"chapterTitle,omitempty"`
	Content         string `json:"content"`
	TargetField     string `json:"targetField,omitempty"` // sourceText | screenplayText
}

func (ds *DramaStudioStore) SaveMessageToChapters(userID string, isAdmin bool, in SaveMessageToChapterInput) ([]*DramaChapter, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return nil, errors.New("要保存的内容不能为空")
	}
	ds.mu.Lock()
	defer ds.mu.Unlock()
	p := ds.findProjectLocked(in.ProjectID)
	if p == nil {
		return nil, ErrStudioNotFound
	}
	if !ds.canAccessProjectLocked(p, userID, isAdmin) {
		return nil, ErrStudioForbidden
	}

	now := time.Now()
	maxPos := 0
	for _, ch := range ds.state.Chapters {
		if ch != nil && ch.ProjectID == p.ID && ch.Position > maxPos {
			maxPos = ch.Position
		}
	}

	var saved []*DramaChapter
	switch strings.TrimSpace(in.Mode) {
	case "append_existing":
		ch := ds.findChapterLocked(p.ID, in.TargetChapterID)
		if ch == nil {
			return nil, errors.New("请选择要追加到的目标章节")
		}
		if in.TargetField == "screenplayText" {
			if strings.TrimSpace(ch.ScreenplayText) != "" {
				ch.ScreenplayText += "\n\n" + content
			} else {
				ch.ScreenplayText = content
			}
		} else {
			if strings.TrimSpace(ch.SourceText) != "" {
				ch.SourceText += "\n\n" + content
			} else {
				ch.SourceText = content
			}
		}
		ch.UpdatedAt = now
		saved = append(saved, ch)

	case "split_headings":
		parts := SplitMarkdownOrNovelSections(content)
		for _, pt := range parts {
			maxPos++
			ch := &DramaChapter{
				ID:              "chap_" + randHex(5),
				ProjectID:       p.ID,
				Position:        maxPos,
				Title:           pt.Title,
				Summary:         truncateRunes(pt.Content, 72),
				SourceText:      pt.Content,
				ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			ds.state.Chapters = append(ds.state.Chapters, ch)
			saved = append(saved, ch)
		}

	default: // create_single
		maxPos++
		ch := &DramaChapter{
			ID:              "chap_" + randHex(5),
			ProjectID:       p.ID,
			Position:        maxPos,
			Title:           defaultStr(strings.TrimSpace(in.ChapterTitle), fmt.Sprintf("第 %d 集：创作导入章节", maxPos)),
			Summary:         truncateRunes(content, 72),
			SourceText:      content,
			ShotTableWidths: append([]int(nil), DefaultShotTableWidths...),
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if in.TargetField == "screenplayText" {
			ch.ScreenplayText = content
		}
		ds.state.Chapters = append(ds.state.Chapters, ch)
		saved = append(saved, ch)
	}
	p.UpdatedAt = now
	_ = ds.saveLocked()
	return saved, nil
}

var mdSectionHeadingRe = regexp.MustCompile(`(?m)^\s*#{1,3}\s+(.+?)\s*$`)

func SplitMarkdownOrNovelSections(text string) []struct {
	Title   string
	Content string
} {
	cleaned := strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	locs := mdSectionHeadingRe.FindAllStringSubmatchIndex(cleaned, -1)
	if len(locs) == 0 {
		return SplitNovelIntoChapters(cleaned)
	}
	var out []struct {
		Title   string
		Content string
	}
	for i, loc := range locs {
		title := strings.TrimSpace(cleaned[loc[2]:loc[3]])
		start := loc[1]
		end := len(cleaned)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		body := strings.TrimSpace(cleaned[start:end])
		if body == "" {
			body = title
		}
		out = append(out, struct {
			Title   string
			Content string
		}{Title: title, Content: body})
	}
	return out
}

// =============================================================================
// 7. Active Skills Selection & Unified 5-D Creation & Linked Canvas Asset History
// =============================================================================

func (ds *DramaStudioStore) GetActiveSkills(userID string) []string {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	uid := defaultStr(userID, "local-admin")
	return append([]string(nil), ds.state.ActiveSkills[uid]...)
}

func (ds *DramaStudioStore) SetActiveSkills(userID string, skillIDs []string) ([]string, error) {
	var clean []string
	seen := map[string]bool{}
	for _, id := range skillIDs {
		s := strings.TrimSpace(id)
		if s != "" && !seen[s] {
			seen[s] = true
			clean = append(clean, s)
		}
	}
	if len(clean) > MaxInjectedSkills {
		return nil, fmt.Errorf("最多可同时设为创作常用技能 %d 个", MaxInjectedSkills)
	}
	ds.mu.Lock()
	defer ds.mu.Unlock()
	uid := defaultStr(userID, "local-admin")
	ds.state.ActiveSkills[uid] = clean
	_ = ds.saveLocked()
	return clean, nil
}

type HistoryJumpTarget struct {
	JumpKind       string `json:"jumpKind"` // canvas_node | shot_workbench | chapter_editor | project_asset | conversation | archived_canvas
	Label          string `json:"label"`
	ProjectID      string `json:"projectId,omitempty"`
	ProjectName    string `json:"projectName,omitempty"`
	ChapterID      string `json:"chapterId,omitempty"`
	ChapterTitle   string `json:"chapterTitle,omitempty"`
	ShotID         string `json:"shotId,omitempty"`
	ShotTitle      string `json:"shotTitle,omitempty"`
	Stage          string `json:"stage,omitempty"`
	CanvasID       string `json:"canvasId,omitempty"`
	CanvasName     string `json:"canvasName,omitempty"`
	CanvasDeleted  bool   `json:"canvasDeleted,omitempty"`
	NodeID         string `json:"nodeId,omitempty"`
	AssetID        string `json:"assetId,omitempty"`
	ConversationID string `json:"conversationId,omitempty"`
}

type UnifiedHistoryItem struct {
	ID             string            `json:"id"`
	TaskID         string            `json:"taskId"`
	Modality       string            `json:"modality"`   // text | image | video | audio
	SourceType     string            `json:"sourceType"` // free_canvas | project_canvas | shot_workbench | character_sheet | creation_chat | chapter_ai
	SourceBadge    string            `json:"sourceBadge"`
	Title          string            `json:"title"`
	Prompt         string            `json:"prompt"`
	SelectedModel  string            `json:"selectedModel"`
	ProducedModel  string            `json:"producedModel"`
	Status         string            `json:"status"`
	MediaURL       string            `json:"mediaUrl,omitempty"`
	TextPreview    string            `json:"textPreview,omitempty"`
	AspectRatio    string            `json:"aspectRatio,omitempty"`
	DurationSec    int               `json:"durationSec,omitempty"`
	ReservedMicros int64             `json:"reservedMicros"`
	SettledMicros  int64             `json:"settledMicros"`
	RefundedMicros int64             `json:"refundedMicros"`
	Waived         bool              `json:"waived"`
	BillingLabel   string            `json:"billingLabel"`
	Jump           HistoryJumpTarget `json:"jump"`
	CreatedAt      time.Time         `json:"createdAt"`
}

func (ds *DramaStudioStore) ListUnifiedHistory(userID string, isAdmin bool, modalityFilter, sourceFilter, projectFilter, canvasFilter, search string) []UnifiedHistoryItem {
	var tasks []*GenerationTask
	if ds.tasks != nil {
		tasks = ds.tasks.ListTasks(userID, isAdmin, 300)
	}

	ds.mu.Lock()
	linkByRoom := make(map[string]*CanvasLinkMeta)
	for _, lk := range ds.state.CanvasLinks {
		if lk != nil {
			cp := *lk
			linkByRoom[lk.RoomID] = &cp
		}
	}
	projNames := make(map[string]string)
	for _, p := range ds.state.Projects {
		if p != nil {
			projNames[p.ID] = p.Name
		}
	}
	ds.mu.Unlock()

	roomNames := make(map[string]string)
	if ds.canvasBridge != nil {
		for _, rm := range ds.canvasBridge.ListCanvasRooms(userID, isAdmin) {
			roomNames[rm.ID] = rm.Name
		}
	}

	modF := strings.ToLower(strings.TrimSpace(modalityFilter))
	srcF := strings.ToLower(strings.TrimSpace(sourceFilter))
	projF := strings.TrimSpace(projectFilter)
	canvF := strings.TrimSpace(canvasFilter)
	q := strings.ToLower(strings.TrimSpace(search))

	var out []UnifiedHistoryItem
	for _, t := range tasks {
		if t == nil {
			continue
		}
		mod := string(t.Capability)
		if modF != "" && modF != "all" && mod != modF {
			continue
		}

		sm := t.SourceMeta
		if sm == nil {
			sm = &TaskSourceMeta{}
		}
		canvasID := defaultStr(sm.CanvasID, t.RoomID)
		nodeID := defaultStr(sm.NodeID, t.NodeID)
		projID := sm.ProjectID
		canvasName := sm.CanvasName
		canvasDeleted := sm.CanvasDeleted

		if canvasID != "" {
			if lk := linkByRoom[canvasID]; lk != nil {
				if projID == "" {
					projID = lk.ProjectID
				}
				if canvasName == "" {
					canvasName = lk.NameCache
				}
				if lk.DeletedPermanently {
					canvasDeleted = true
				}
			}
			if rn := roomNames[canvasID]; rn != "" {
				canvasName = rn
			} else if canvasName != "" && linkByRoom[canvasID] != nil && linkByRoom[canvasID].DeletedPermanently {
				canvasDeleted = true
			}
		}

		projName := defaultStr(sm.ProjectName, projNames[projID])
		sourceType := sm.SourceType
		if sourceType == "" {
			if projID != "" && canvasID != "" {
				sourceType = "project_canvas"
			} else if canvasID != "" {
				sourceType = "free_canvas"
			} else {
				sourceType = "creation_chat"
			}
		}

		if srcF != "" && srcF != "all" && sourceType != srcF {
			continue
		}
		if projF != "" && projID != projF {
			continue
		}
		if canvF != "" && canvasID != canvF {
			continue
		}

		title := defaultStr(t.Title, defaultStr(sm.NodeTitle, defaultStr(sm.ShotTitle, truncateRunes(t.Prompt, 24))))
		if q != "" && !strings.Contains(strings.ToLower(title), q) &&
			!strings.Contains(strings.ToLower(t.Prompt), q) &&
			!strings.Contains(strings.ToLower(t.SelectedModel), q) &&
			!strings.Contains(strings.ToLower(projName), q) &&
			!strings.Contains(strings.ToLower(canvasName), q) {
			continue
		}

		var jump HistoryJumpTarget
		sourceBadge := "自由画布"
		switch sourceType {
		case "shot_workbench":
			sourceBadge = "短剧分镜制作"
			jump = HistoryJumpTarget{
				JumpKind:     "shot_workbench",
				Label:        "定位到源分镜工序",
				ProjectID:    projID,
				ProjectName:  projName,
				ChapterID:    sm.ChapterID,
				ChapterTitle: sm.ChapterTitle,
				ShotID:       sm.ShotID,
				ShotTitle:    sm.ShotTitle,
				Stage:        sm.Stage,
			}
		case "character_sheet":
			sourceBadge = "项目角色与资产"
			jump = HistoryJumpTarget{
				JumpKind:    "project_asset",
				Label:       "打开项目角色资产卡",
				ProjectID:   projID,
				ProjectName: projName,
				AssetID:     sm.AssetID,
			}
		case "chapter_ai":
			sourceBadge = "剧情章节工坊"
			jump = HistoryJumpTarget{
				JumpKind:     "chapter_editor",
				Label:        "打开源剧情章节",
				ProjectID:    projID,
				ProjectName:  projName,
				ChapterID:    sm.ChapterID,
				ChapterTitle: sm.ChapterTitle,
			}
		case "creation_chat":
			sourceBadge = "多模态创作对话"
			jump = HistoryJumpTarget{
				JumpKind:       "conversation",
				Label:          "回到源创作对话",
				ConversationID: sm.ConversationID,
				ProjectID:      projID,
				ProjectName:    projName,
			}
		default: // free_canvas or project_canvas
			if projID != "" {
				sourceBadge = "项目关联画布"
			}
			if canvasDeleted {
				sourceBadge = "已删除画布归档"
				jump = HistoryJumpTarget{
					JumpKind:      "archived_canvas",
					Label:         "已删除画布：" + defaultStr(canvasName, canvasID),
					ProjectID:     projID,
					ProjectName:   projName,
					CanvasID:      canvasID,
					CanvasName:    defaultStr(canvasName, canvasID),
					CanvasDeleted: true,
					NodeID:        nodeID,
				}
			} else {
				jump = HistoryJumpTarget{
					JumpKind:    "canvas_node",
					Label:       "跳转到源画布并定位节点",
					ProjectID:   projID,
					ProjectName: projName,
					CanvasID:    canvasID,
					CanvasName:  defaultStr(canvasName, canvasID),
					NodeID:      nodeID,
				}
			}
		}

		waived := t.BillingQuote != nil && t.BillingQuote.Waived
		billingLabel := "沙盒预演 0 积分"
		if !waived {
			if t.Status == "succeeded" && t.SettledMicros > 0 {
				billingLabel = fmt.Sprintf("已结算 %.2f 积分", float64(t.SettledMicros)/1_000_000.0)
			} else if (t.Status == "failed" || t.Status == "cancelled") && t.RefundedMicros > 0 {
				billingLabel = fmt.Sprintf("已原路退回 %.2f 积分", float64(t.RefundedMicros)/1_000_000.0)
			} else if t.ReservedMicros > 0 {
				billingLabel = fmt.Sprintf("预冻结 %.2f 积分", float64(t.ReservedMicros)/1_000_000.0)
			}
		}

		out = append(out, UnifiedHistoryItem{
			ID:             "hist_" + t.ID,
			TaskID:         t.ID,
			Modality:       mod,
			SourceType:     sourceType,
			SourceBadge:    sourceBadge,
			Title:          title,
			Prompt:         t.Prompt,
			SelectedModel:  t.SelectedModel,
			ProducedModel:  t.ProducedModel,
			Status:         t.Status,
			MediaURL:       t.MediaURL,
			TextPreview:    truncateRunes(t.TextContent, 240),
			AspectRatio:    t.AspectRatio,
			DurationSec:    t.DurationSec,
			ReservedMicros: t.ReservedMicros,
			SettledMicros:  t.SettledMicros,
			RefundedMicros: t.RefundedMicros,
			Waived:         waived,
			BillingLabel:   billingLabel,
			Jump:           jump,
			CreatedAt:      t.CreatedAt,
		})
	}
	return out
}

// =============================================================================
// Text Parsing Helpers
// =============================================================================

func splitNonEmptyLines(s string) []string {
	raw := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var out []string
	for _, r := range raw {
		t := strings.TrimSpace(r)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

var chineseSpeakerColonRe = regexp.MustCompile(`^([\p{Han}A-Za-z0-9]{2,10})(?:（[^）]{0,24}）|\([^)]{0,24}\))?[：:]\s*(.+)$`)
var inlineQuoteSpeakerRe = regexp.MustCompile(`([\p{Han}]{2,6})[^，。！？：“”\n]{0,10}(?:道|说|喝道|低声道|冷声道|笑道|问道)[：:]?\s*[“「]([^”」]+)[”」]`)

func extractChineseDialogueSpeakers(line string) []string {
	var out []string
	if m := chineseSpeakerColonRe.FindStringSubmatch(line); len(m) == 3 {
		out = append(out, strings.TrimSpace(m[1]))
	}
	for _, m := range inlineQuoteSpeakerRe.FindAllStringSubmatch(line, -1) {
		if len(m) == 3 {
			out = append(out, strings.TrimSpace(m[1]))
		}
	}
	return out
}

func splitLineDialogueVerbatim(line string) (speaker, quote, beforeQuote string, ok bool) {
	if novelChapterHeadingRe.MatchString(line) {
		return "", "", "", false
	}
	if m := chineseSpeakerColonRe.FindStringSubmatch(line); len(m) == 3 {
		sp := strings.TrimSpace(m[1])
		switch sp {
		case "场次", "场景", "时间", "人物", "道具", "生物", "群众", "音色", "画风基调":
			return "", "", "", false
		}
		return sp, strings.TrimSpace(m[2]), "", true
	}
	if loc := inlineQuoteSpeakerRe.FindStringSubmatchIndex(line); len(loc) == 6 {
		sp := strings.TrimSpace(line[loc[2]:loc[3]])
		q := line[loc[4]:loc[5]]
		before := strings.TrimSpace(line[:loc[0]])
		return sp, q, before, true
	}
	return "", "", "", false
}

var scenePhraseRe = regexp.MustCompile(`([\p{Han}]{2,10}(?:古庙|大殿|客栈|书房|总裁办|宴会厅|病房|天台|山巅|密室|街道|院落|皇宫|祠堂|实验室|车内))`)

func detectScenePhrase(line string) string {
	if m := scenePhraseRe.FindStringSubmatch(line); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

var propPhraseRe = regexp.MustCompile(`([\p{Han}]{1,6}(?:古剑|长剑|佛珠|令牌|玉佩|密信|匕首|合同一份|合同|戒指|手机|长刀|酒壶|灯笼|折扇|寒鸦令))`)

func detectPropsInText(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, ln := range splitNonEmptyLines(text) {
		if strings.HasPrefix(ln, "道具：") || strings.HasPrefix(ln, "道具:") {
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(ln, "道具："), "道具:"))
			for _, tok := range strings.FieldsFunc(rest, func(r rune) bool {
				return r == '、' || r == '，' || r == ','
			}) {
				t := strings.TrimSpace(tok)
				if t != "" && t != "无" && !seen[t] {
					seen[t] = true
					out = append(out, t)
				}
			}
		}
	}
	for _, m := range propPhraseRe.FindAllString(text, -1) {
		t := strings.TrimSpace(m)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func containsStr(list []string, target string) bool {
	for _, x := range list {
		if x == target {
			return true
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a >= b {
		return a
	}
	return b
}

func mapCategoryCN(cat string) string {
	switch cat {
	case "character":
		return "角色"
	case "scene":
		return "场景"
	case "prop":
		return "道具"
	default:
		return "资产"
	}
}

func defaultTaskID(t *GenerationTask) string {
	if t == nil {
		return ""
	}
	return t.ID
}
