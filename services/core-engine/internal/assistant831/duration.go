package assistant831

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	SupportedTemplateID   = "831-general-7.2"
	SupportedTemplateName = "通用831专用分镜7.2版"
	DefaultGatewayOrigin  = "https://w2.831xz.com"
)

var (
	ErrTemplateUnsupported = errors.New("分镜模板校验拦截：请联系管理员增加时长规则")
	ErrInvalidInput        = errors.New("831 参数校验失败")
	ErrNotFound            = errors.New("指定的剧本或批次记录不存在")
	ErrForbidden           = errors.New("无权操作其他成员的私有剧本或生成批次")
	ErrBatchRunning        = errors.New("该批次正在执行中，请勿重复提交")
)

type StoryboardTemplate struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Supported bool   `json:"supported"`
}

func AllTemplates() []StoryboardTemplate {
	return []StoryboardTemplate{
		{ID: SupportedTemplateID, Name: SupportedTemplateName, Supported: true},
		{ID: "sep-19.937", Name: "9月2号最新分镜19.937版", Supported: false},
		{ID: "3d-ss7.9", Name: "10月31号3D古代SS7.9版", Supported: false},
		{ID: "3d-fantasy-ss7.9", Name: "10月31号3D玄幻分镜SS7.9版", Supported: false},
		{ID: "3d-city-ss8.0", Name: "10月31号3D都市分镜SS8.0版", Supported: false},
		{ID: "831-no-music-7.2", Name: "通用831没有音乐7.2版", Supported: false},
		{ID: "other", Name: "其他 / 新分镜模板", Supported: false},
	}
}

// RequireSupportedTemplate enforces the 5.5.91 rule:
// Only "通用831专用分镜7.2版" ("831-general-7.2") is allowed; empty, "没有音乐7.2版", or legacy templates are strictly blocked.
func RequireSupportedTemplate(rawTemplate string) (string, error) {
	t := strings.TrimSpace(rawTemplate)
	if t == "" {
		return "", fmt.Errorf("%w：请先选择实际使用的分镜模板（仅「%s」已适配，其他模板请联系管理员增加时长规则）", ErrTemplateUnsupported, SupportedTemplateName)
	}
	if t == SupportedTemplateID || t == SupportedTemplateName {
		return SupportedTemplateID, nil
	}
	return "", fmt.Errorf("%w：当前所选模板「%s」暂不支持时长识别与定时批量生成，请联系管理员增加时长规则", ErrTemplateUnsupported, t)
}

// NormalizeGatewayURL unifies legacy 831 domains (831xz.com / www.831xz.com / w1.831xz.com / http://...) to https://w2.831xz.com
// while preserving path and query parameters for full work URLs (e.g. /section?id=1539 or /video-generation/1539/clip-manage).
func NormalizeGatewayURL(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\u3000", " "))
	if s == "" {
		return DefaultGatewayOrigin
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return DefaultGatewayOrigin
	}
	// Strip embedded credentials to avoid accidental credential leaks in URLs/logs.
	u.User = nil
	hostLower := strings.ToLower(u.Hostname())
	if hostLower == "831xz.com" || strings.HasSuffix(hostLower, ".831xz.com") {
		u.Scheme = "https"
		u.Host = "w2.831xz.com"
		cleanPath := strings.TrimRight(u.Path, "/")
		if cleanPath == "" && u.RawQuery == "" && u.Fragment == "" {
			return DefaultGatewayOrigin
		}
		u.Path = cleanPath
		return u.String()
	}
	// Strip default ports (:443 for https, :80 for http)
	if (strings.EqualFold(u.Scheme, "https") && u.Port() == "443") ||
		(strings.EqualFold(u.Scheme, "http") && u.Port() == "80") {
		u.Host = u.Hostname()
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return strings.TrimRight(u.String(), "/")
}

// NormalizeGatewayOrigin returns only the canonical scheme://host origin (no path/query),
// rewriting any legacy 831xz.com / www.831xz.com / w1.831xz.com work URL to https://w2.831xz.com.
func NormalizeGatewayOrigin(raw string) string {
	norm := NormalizeGatewayURL(raw)
	u, err := url.Parse(norm)
	if err != nil || u.Host == "" {
		return DefaultGatewayOrigin
	}
	return u.Scheme + "://" + u.Host
}

type ParsedDuration struct {
	Seconds *float64 `json:"seconds"`
	Reason  string   `json:"reason"`
}

var (
	reHTMLBlock   = regexp.MustCompile(`(?i)</?(?:div|p|li|br|h[1-6])\b[^>]*>`)
	reHTMLAnyTag  = regexp.MustCompile(`<[^>]*>`)
	reDigitDotFix = regexp.MustCompile(`(\d)[。·](\d)`)

	// Matches heading timeline spans at start of line: e.g. "0-6秒：", "[0—6.5秒]", "- 3.5~11.5s:"
	reHeadingTimeline = regexp.MustCompile(`(?im)^[ \t]*(?:[-*•]\s*)?[【\[（(]?\s*(\d+(?:[.,]\d+)?)\s*(?:秒|s(?:ec(?:ond)?s?)?)?\s*[-–—―~～至到]\s*(\d+(?:[.,]\d+)?)[ \t]*(?:秒|s(?:ec(?:ond)?s?)?|[】\])）:：]|$)`)

	// Matches inline ranges with explicit second unit: e.g. "0-6秒", "0—6.5秒", "3~8.5s"
	reInlineRange = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:秒|s(?:ec(?:ond)?s?)?)?\s*[-–—―~～至到]\s*(\d+(?:[.,]\d+)?)\s*(?:秒|s(?:ec(?:ond)?s?)?\b)`)

	// Matches explicit total duration declaration: e.g. "总时长：8.5秒", "时长: 6s"
	reTotalDecl = regexp.MustCompile(`(?im)(?:总时长|总长|独立时间轴|时长|duration)\s*[:：=]?\s*(?:0(?:\.0+)?\s*[-–—―~～至到]\s*)?(\d+(?:[.,]\d+)?)[ \t]*(?:秒|s(?:ec(?:ond)?s?)?\b|$)`)

	// Matches standalone single value prompt: e.g. "6.5秒"
	reStandaloneSec = regexp.MustCompile(`(?i)^\s*(\d+(?:[.,]\d+)?)\s*(?:秒|s(?:ec(?:ond)?s?)?)\s*$`)

	// Matches trailing decimal number at end of timeline prompt
	reTrailingEndNum = regexp.MustCompile(`\n[ \t]*(\d+[.,]\d+)[ \t]*$`)
)

func parseFloatSec(raw string) (float64, bool) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), ",", ".")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return v, true
}

// ParsePromptDuration faithfully implements 5.5.88 / 5.5.89 / 5.5.95 duration-core.js rules:
// - Recognizes 0-6秒, 0—6.5秒 (fullwidth dashes, tildes, decimals);
// - Uses ONLY the shot's final end timestamp (never double-adding sub-spans, and resilient to mid-shot typos like 19—11.5 followed by 11.5—13 -> 13s);
// - Never invents seconds when missing!
func ParsePromptDuration(rawPrompt string) ParsedDuration {
	text := reHTMLBlock.ReplaceAllString(rawPrompt, "\n")
	text = reHTMLAnyTag.ReplaceAllString(text, " ")
	text = strings.NewReplacer(
		"‐", "-", "‑", "-", "‒", "-", "﹘", "-", "﹣", "-", "−", "-", "－", "-",
	).Replace(text)
	for reDigitDotFix.MatchString(text) {
		text = reDigitDotFix.ReplaceAllString(text, "$1.$2")
	}

	headingIdxs := reHeadingTimeline.FindAllStringSubmatchIndex(text, -1)
	inlineIdxs := reInlineRange.FindAllStringSubmatchIndex(text, -1)

	if len(headingIdxs) > 0 || len(inlineIdxs) > 0 {
		if len(headingIdxs) > 0 {
			if tm := reTrailingEndNum.FindStringSubmatch(strings.TrimRight(text, " \t\r\n")); len(tm) == 2 {
				if v, ok := parseFloatSec(tm[1]); ok {
					return ParsedDuration{Seconds: &v, Reason: "提示词时间轴最终值"}
				}
			}
		}
		// Pick whichever timeline range appears LAST in document order (handles both multi-line headings
		// and semicolon-separated same-line sub-beats like "0-3秒 拔剑；2-9秒 收剑" -> 9s).
		bestStart := -1
		bestEndStr := ""
		for _, loc := range headingIdxs {
			if len(loc) >= 6 && loc[4] >= 0 && loc[0] >= bestStart {
				bestStart = loc[0]
				bestEndStr = text[loc[4]:loc[5]]
			}
		}
		for _, loc := range inlineIdxs {
			if len(loc) >= 6 && loc[4] >= 0 && loc[0] >= bestStart {
				bestStart = loc[0]
				bestEndStr = text[loc[4]:loc[5]]
			}
		}
		if endSec, ok := parseFloatSec(bestEndStr); ok {
			return ParsedDuration{Seconds: &endSec, Reason: "提示词时间轴最终值"}
		}
	}

	totals := reTotalDecl.FindAllStringSubmatch(text, -1)
	if len(totals) > 0 {
		var uniqueVal float64
		same := true
		for i, m := range totals {
			v, ok := parseFloatSec(m[1])
			if !ok {
				same = false
				break
			}
			if i == 0 {
				uniqueVal = v
			} else if math.Abs(uniqueVal-v) > 1e-6 {
				same = false
				break
			}
		}
		if same && uniqueVal > 0 {
			return ParsedDuration{Seconds: &uniqueVal, Reason: "提示词标注时长"}
		}
	}

	if sm := reStandaloneSec.FindStringSubmatch(text); len(sm) == 2 {
		if v, ok := parseFloatSec(sm[1]); ok {
			return ParsedDuration{Seconds: &v, Reason: "提示词标注时长"}
		}
	}

	if strings.TrimSpace(text) == "" {
		return ParsedDuration{Seconds: nil, Reason: "缺少视频提示词"}
	}
	return ParsedDuration{Seconds: nil, Reason: "未识别到明确的最终秒数"}
}

// RecoverDurationFromAcceptedHistory checks accepted seq_XX history records when a shot prompt was truncated (5.5.89 rule).
func RecoverDurationFromAcceptedHistory(seqNum int, truncatedPrompt, acceptedHistoryText string) *ParsedDuration {
	if seqNum <= 0 || strings.TrimSpace(acceptedHistoryText) == "" {
		return nil
	}
	reSeq := regexp.MustCompile(fmt.Sprintf(`(?i)【seq_0*%d】([^\r\n]*)`, seqNum))
	m := reSeq.FindStringSubmatch(acceptedHistoryText)
	if len(m) != 2 {
		return nil
	}
	parsed := ParsePromptDuration(m[1])
	if parsed.Seconds != nil && *parsed.Seconds > 0 {
		sec := *parsed.Seconds
		return &ParsedDuration{
			Seconds: &sec,
			Reason:  "已采纳原始分镜独立时间轴（章节、序号与正文核对一致）",
		}
	}
	return nil
}

// --- Batch Analysis Summary (120/150/180 min ranges + Continuous Non-Overlapping Person Grouping) ---

type ShotAnalysisItem struct {
	ShotID        string   `json:"shotId"`
	ShotTitle     string   `json:"shotTitle"`
	Seconds       *float64 `json:"seconds"`
	Reason        string   `json:"reason"`
	RefImageCount int      `json:"refImageCount"`
}

type ChapterAnalysisRow struct {
	ChapterID         string             `json:"chapterId"`
	Title             string             `json:"title"`
	Shots             []ShotAnalysisItem `json:"shots"`
	Seconds           float64            `json:"seconds"`
	MissingCount      int                `json:"missingCount"`
	EmptyChapter      bool               `json:"emptyChapter"`
	CumulativeSeconds float64            `json:"cumulativeSeconds"`
	PrefixComplete    bool               `json:"prefixComplete"`
	Error             string             `json:"error,omitempty"`
}

type RangeTargetMilestone struct {
	Minutes          int     `json:"minutes"` // 120 | 150 | 180
	Status           string  `json:"status"`  // reached | exact | short
	Reliable         bool    `json:"reliable"`
	LastFullChapter  string  `json:"lastFullChapter,omitempty"`
	CrossingChapter  string  `json:"crossingChapter,omitempty"`
	OffsetSeconds    float64 `json:"offsetSeconds,omitempty"`
	ShortfallSeconds float64 `json:"shortfallSeconds,omitempty"`
	ReachedSeconds   float64 `json:"reachedSeconds"`
	Description      string  `json:"description"`
}

type PersonAssignmentGroup struct {
	GroupIndex    int     `json:"groupIndex"`
	AssigneeLabel string  `json:"assigneeLabel"`
	StartChapter  string  `json:"startChapter"`
	EndChapter    string  `json:"endChapter"`
	ChapterCount  int     `json:"chapterCount"`
	Seconds       float64 `json:"seconds"`
	FormattedTime string  `json:"formattedTime"`
	Uncertain     bool    `json:"uncertain"`
}

type BatchDurationSummary struct {
	TemplateID         string                  `json:"templateId"`
	TemplateName       string                  `json:"templateName"`
	MinutesPerPerson   float64                 `json:"minutesPerPerson"`
	TotalSeconds       float64                 `json:"totalSeconds"`
	FormattedTotal     string                  `json:"formattedTotal"`
	TotalShots         int                     `json:"totalShots"`
	KnownShots         int                     `json:"knownShots"`
	MissingShots       int                     `json:"missingShots"`
	Complete           bool                    `json:"complete"`
	EmptyChapters      []string                `json:"emptyChapters"`
	PendingReviewNotes []string                `json:"pendingReviewNotes"`
	Targets            []RangeTargetMilestone  `json:"targets"`
	Groups             []PersonAssignmentGroup `json:"groups"`
	Chapters           []ChapterAnalysisRow    `json:"chapters"`
}

func FormatMinutesSeconds(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	whole := int64(math.Floor(sec))
	frac := sec - float64(whole)
	mins := whole / 60
	remSec := float64(whole%60) + frac
	if math.Abs(frac) < 1e-6 {
		return fmt.Sprintf("%d分%02d秒", mins, whole%60)
	}
	return fmt.Sprintf("%d分%04.1f秒", mins, remSec)
}

func SummarizeChaptersDuration(templateID string, chapters []*ScriptChapter, minutesPerPerson float64) (*BatchDurationSummary, error) {
	normTpl, err := RequireSupportedTemplate(templateID)
	if err != nil {
		return nil, err
	}
	if minutesPerPerson <= 0 || math.IsNaN(minutesPerPerson) || math.IsInf(minutesPerPerson, 0) {
		return nil, fmt.Errorf("%w: 请输入大于 0 的每人分钟数（如 30 或 35）", ErrInvalidInput)
	}

	groupTargetSec := minutesPerPerson * 60.0
	var totalSec float64
	var totalShots, knownShots, missingShots int
	complete := true
	var emptyChaps []string
	var pendingNotes []string

	rows := make([]ChapterAnalysisRow, 0, len(chapters))
	for _, ch := range chapters {
		row := ChapterAnalysisRow{
			ChapterID: ch.ID,
			Title:     ch.Name,
			Shots:     make([]ShotAnalysisItem, 0, len(ch.Shots)),
		}
		if len(ch.Shots) == 0 {
			row.EmptyChapter = true
			complete = false
			emptyChaps = append(emptyChaps, ch.Name)
			pendingNotes = append(pendingNotes, fmt.Sprintf("章节【%s】无分镜内容（空章），待人工核对，未捏造时长", ch.Name))
		}
		for idx, sh := range ch.Shots {
			parsed := ParsePromptDuration(sh.VideoPrompt)
			if parsed.Seconds == nil && sh.AcceptedHistory != "" {
				if rec := RecoverDurationFromAcceptedHistory(idx+1, sh.VideoPrompt, sh.AcceptedHistory); rec != nil {
					parsed = *rec
				}
			}
			sTitle := sh.Title
			if strings.TrimSpace(sTitle) == "" {
				sTitle = fmt.Sprintf("镜头%d", idx+1)
			}
			item := ShotAnalysisItem{
				ShotID:        sh.ID,
				ShotTitle:     sTitle,
				Seconds:       parsed.Seconds,
				Reason:        parsed.Reason,
				RefImageCount: sh.RefImageCount,
			}
			row.Shots = append(row.Shots, item)
			totalShots++
			if parsed.Seconds != nil {
				row.Seconds += *parsed.Seconds
				knownShots++
			} else {
				row.MissingCount++
				missingShots++
				pendingNotes = append(pendingNotes, fmt.Sprintf("章节【%s】%s：%s（待人工核对）", ch.Name, sTitle, parsed.Reason))
			}
		}
		if row.MissingCount > 0 {
			complete = false
		}
		totalSec += row.Seconds
		row.CumulativeSeconds = totalSec
		row.PrefixComplete = complete
		rows = append(rows, row)
	}

	// Compute 120 / 150 / 180 minute range milestones
	targets := make([]RangeTargetMilestone, 0, 3)
	for _, mins := range []int{120, 150, 180} {
		limit := float64(mins * 60)
		var sum float64
		var lastFull string
		var built *RangeTargetMilestone
		for _, ch := range rows {
			if sum+ch.Seconds > limit+1e-7 {
				offset := limit - sum
				desc := fmt.Sprintf("累计至【%s】已达 %s，进入【%s】再取 %.1f 秒即满 %d 分钟",
					defaultNonEmpty(lastFull, "首章前"), FormatMinutesSeconds(sum), ch.Title, offset, mins)
				if !ch.PrefixComplete {
					desc += "（前序含待核对空章/缺秒镜头，节点仅供参考）"
				}
				built = &RangeTargetMilestone{
					Minutes:         mins,
					Status:          "reached",
					Reliable:        ch.PrefixComplete,
					LastFullChapter: lastFull,
					CrossingChapter: ch.Title,
					OffsetSeconds:   math.Round(offset*10) / 10,
					ReachedSeconds:  math.Round(sum*10) / 10,
					Description:     desc,
				}
				break
			}
			sum += ch.Seconds
			if ch.Seconds > 0 {
				lastFull = ch.Title
			}
			if math.Abs(sum-limit) <= 1e-7 {
				desc := fmt.Sprintf("截至【%s】恰好满 %d 分钟（%s）", lastFull, mins, FormatMinutesSeconds(sum))
				built = &RangeTargetMilestone{
					Minutes:         mins,
					Status:          "exact",
					Reliable:        ch.PrefixComplete,
					LastFullChapter: lastFull,
					ReachedSeconds:  math.Round(sum*10) / 10,
					Description:     desc,
				}
				break
			}
		}
		if built == nil {
			shortfall := math.Max(0, limit-sum)
			built = &RangeTargetMilestone{
				Minutes:          mins,
				Status:           "short",
				Reliable:         complete,
				LastFullChapter:  lastFull,
				ShortfallSeconds: math.Round(shortfall*10) / 10,
				ReachedSeconds:   math.Round(sum*10) / 10,
				Description:      fmt.Sprintf("当前全剧已知总长 %s，距离 %d 分钟还差 %s", FormatMinutesSeconds(sum), mins, FormatMinutesSeconds(shortfall)),
			}
		}
		targets = append(targets, *built)
	}

	// Continuous non-overlapping person grouping (empty chapters do not fragment groups!)
	var groups []PersonAssignmentGroup
	var cur *PersonAssignmentGroup
	for _, ch := range rows {
		if len(ch.Shots) == 0 {
			continue
		}
		if ch.Seconds > 0 && cur != nil && cur.Seconds > 0 &&
			math.Abs(cur.Seconds-groupTargetSec) <= math.Abs(cur.Seconds+ch.Seconds-groupTargetSec) {
			cur.Seconds = math.Round(cur.Seconds*10) / 10
			cur.FormattedTime = FormatMinutesSeconds(cur.Seconds)
			groups = append(groups, *cur)
			cur = nil
		}
		if cur == nil {
			idx := len(groups) + 1
			cur = &PersonAssignmentGroup{
				GroupIndex:    idx,
				AssigneeLabel: fmt.Sprintf("第 %d 组", idx),
				StartChapter:  ch.Title,
				EndChapter:    ch.Title,
			}
		}
		cur.EndChapter = ch.Title
		cur.Seconds += ch.Seconds
		cur.ChapterCount++
		if ch.MissingCount > 0 || ch.Error != "" {
			cur.Uncertain = true
		}
	}
	if cur != nil && (cur.Seconds > 0 || cur.ChapterCount > 0) {
		cur.Seconds = math.Round(cur.Seconds*10) / 10
		cur.FormattedTime = FormatMinutesSeconds(cur.Seconds)
		groups = append(groups, *cur)
	}

	return &BatchDurationSummary{
		TemplateID:         normTpl,
		TemplateName:       SupportedTemplateName,
		MinutesPerPerson:   minutesPerPerson,
		TotalSeconds:       math.Round(totalSec*10) / 10,
		FormattedTotal:     FormatMinutesSeconds(totalSec),
		TotalShots:         totalShots,
		KnownShots:         knownShots,
		MissingShots:       missingShots,
		Complete:           complete,
		EmptyChapters:      emptyChaps,
		PendingReviewNotes: pendingNotes,
		Targets:            targets,
		Groups:             groups,
		Chapters:           rows,
	}, nil
}

// ResolveChapterRange matches whole episode numbers ("30", "30-35") or exact segment ranges ("40-1", "40-3").
func ResolveChapterRange(chapters []*ScriptChapter, rawStart, rawEnd string) ([]*ScriptChapter, error) {
	if len(chapters) == 0 {
		return nil, fmt.Errorf("%w: 当前剧本没有任何章节", ErrInvalidInput)
	}
	sNorm := normalizeChapToken(rawStart)
	eNorm := normalizeChapToken(rawEnd)

	// Support combined range input in rawStart such as "30-35" (when rawEnd is empty) or "40-1~40-3"
	if eNorm == "" && strings.ContainsAny(sNorm, "~～") {
		parts := regexp.MustCompile(`[~～]`).Split(sNorm, 2)
		sNorm = normalizeChapToken(parts[0])
		eNorm = normalizeChapToken(parts[1])
	} else if eNorm == "" && regexp.MustCompile(`^\d+-\d+$`).MatchString(sNorm) {
		// Check if an exact sub-chapter like "34-1" exists in chapters; if NOT, treat "30-35" as episode 30 to 35!
		exactSubExists := false
		for _, ch := range chapters {
			if normalizeChapToken(ch.Code) == sNorm || normalizeChapToken(ch.Name) == sNorm {
				exactSubExists = true
				break
			}
		}
		if !exactSubExists {
			parts := strings.SplitN(sNorm, "-", 2)
			sNorm = parts[0]
			eNorm = parts[1]
		}
	}
	if sNorm == "" && eNorm == "" {
		return chapters, nil
	}
	if eNorm == "" {
		eNorm = sNorm
	}
	if sNorm == "" {
		sNorm = eNorm
	}

	matchIndices := func(token string) []int {
		isPureDigits := regexp.MustCompile(`^\d+$`).MatchString(token)
		var exactHits []int
		var boundaryHits []int
		for i, ch := range chapters {
			code := normalizeChapToken(ch.Code)
			name := normalizeChapToken(ch.Name)
			if isPureDigits {
				if code == token || strings.HasPrefix(code, token+"-") || name == token || strings.HasPrefix(name, token+"-") || name == "第"+token+"章" || name == "第"+token+"集" {
					exactHits = append(exactHits, i)
				} else if matchesTokenWithDigitBoundary(name, "第"+token+"章") || matchesTokenWithDigitBoundary(name, "第"+token+"集") {
					boundaryHits = append(boundaryHits, i)
				}
			} else {
				if code == token || name == token {
					exactHits = append(exactHits, i)
				} else if matchesTokenWithDigitBoundary(name, token) {
					boundaryHits = append(boundaryHits, i)
				}
			}
		}
		if len(exactHits) > 0 {
			return exactHits
		}
		return boundaryHits
	}

	fromHits := matchIndices(sNorm)
	if len(fromHits) == 0 {
		return nil, fmt.Errorf("%w: 没有找到开始章节“%s”，请核对当前作品章节号", ErrInvalidInput, rawStart)
	}
	toHits := matchIndices(eNorm)
	if len(toHits) == 0 {
		return nil, fmt.Errorf("%w: 没有找到结束章节“%s”，请核对当前作品章节号", ErrInvalidInput, rawEnd)
	}
	startIdx := fromHits[0]
	endIdx := toHits[len(toHits)-1]
	if startIdx > endIdx {
		return nil, fmt.Errorf("%w: 开始章节（%s）不能在结束章节（%s）之后", ErrInvalidInput, rawStart, rawEnd)
	}
	return chapters[startIdx : endIdx+1], nil
}

func matchesTokenWithDigitBoundary(text, token string) bool {
	if token == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(text[offset:], token)
		if idx < 0 {
			return false
		}
		pos := offset + idx
		end := pos + len(token)
		beforeOK := pos == 0 || !isASCIIDigit(text[pos-1])
		afterOK := end >= len(text) || !isASCIIDigit(text[end])
		if beforeOK && afterOK {
			return true
		}
		offset = pos + 1
	}
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func normalizeChapToken(s string) string {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("–", "-", "—", "-", "－", "-", " ", "").Replace(s)
	return s
}

func defaultNonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
