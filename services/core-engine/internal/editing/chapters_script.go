package editing

import (
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type ChapterSortKey struct {
	HasMainNumber bool   `json:"hasMainNumber"`
	MainNumber    int    `json:"mainNumber"`
	HasSubChapter bool   `json:"hasSubChapter"`
	SubNumbers    []int  `json:"subNumbers,omitempty"`
	Normalized    string `json:"normalized"`
}

var (
	reExplicitChapter = regexp.MustCompile(`(?i)(?:第\s*([0-9零〇一二两三四五六七八九十百千]+)\s*[章节集回幕部话]|(?:ep|episode|ch|chapter)\s*0*([0-9]+))`)
	reSubAfterChapter = regexp.MustCompile(`^[\s\-_—\.·:：]*(?:([0-9]+)|([零〇一二两三四五六七八九十百]+)|[\(（\[]?\s*(上|中|下|下半部分|上半部分|续)\s*[\)）\]]?)`)
	reLeadingNumSub   = regexp.MustCompile(`^\s*0*([0-9]+)(?:[\s\-_—]+0*([0-9]+)(?:[\s\-_—]+0*([0-9]+))?)?`)
	reAnyChineseNum   = regexp.MustCompile(`[零〇一二两三四五六七八九十百千]+`)
	reAnyDigits       = regexp.MustCompile(`[0-9]+`)
	reEpisodeLabeled  = regexp.MustCompile(`(?i)第\s*0*([0-9零〇一二两三四五六七八九十百千]+)\s*集`)
	reEpisodeLeading  = regexp.MustCompile(`^\s*0*([0-9]+)(?:$|[\s_\-—\.（\(])`)
	reEpisodeTrailing = regexp.MustCompile(`0*([0-9]+)\s*$`)
)

// ParseChineseOrArabicInt parses both Arabic integers ("04", "10") and Chinese numerals ("四", "十", "十二", "二十", "一百零八").
func ParseChineseOrArabicInt(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if v, err := strconv.Atoi(s); err == nil {
		return v, true
	}

	digitMap := map[rune]int{
		'零': 0, '〇': 0,
		'一': 1, '二': 2, '两': 2, '三': 3, '四': 4,
		'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
	}
	unitMap := map[rune]int{
		'十': 10,
		'百': 100,
		'千': 1000,
	}

	total := 0
	current := 0
	hasCurrent := false
	matchedAny := false

	for _, r := range s {
		if d, ok := digitMap[r]; ok {
			current = d
			hasCurrent = true
			matchedAny = true
		} else if u, ok := unitMap[r]; ok {
			matchedAny = true
			if !hasCurrent {
				// Handle leading "十" -> 10, "十二" -> 12
				current = 1
			}
			total += current * u
			current = 0
			hasCurrent = false
		} else {
			return 0, false
		}
	}
	if !matchedAny {
		return 0, false
	}
	if hasCurrent {
		total += current
	}
	return total, true
}

// ParseChapterSortKey builds a deterministic sort key fixing BugFix #6:
// - Main chapter ("第4章", "第四章", "4", "04") has HasSubChapter=false -> ALWAYS sorts BEFORE "4-1", "4-2", "4-10" (HasSubChapter=true)!
// - Sub-chapter numbers compare numerically: "4-1" < "4-2" < "4-10"!
// - Chinese numerals ("第四章", "第十章", "第一百零二章") sort seamlessly alongside Arabic numbers ("4", "10", "102")!
func ParseChapterSortKey(nameOrPath string) ChapterSortKey {
	base := filepath.Base(strings.TrimSpace(nameOrPath))
	ext := filepath.Ext(base)
	if len(ext) > 0 && len(ext) <= 6 {
		// Strip file extension (.mp4, .mov, .txt, etc.) ONLY if suffix isn't part of a pure decimal chapter like "4.1" without media ext
		lowerExt := strings.ToLower(ext)
		switch lowerExt {
		case ".mp4", ".mov", ".mkv", ".avi", ".m4v", ".webm", ".ts", ".wmv", ".flv",
			".wav", ".mp3", ".m4a", ".aac", ".ogg", ".flac",
			".jpg", ".jpeg", ".png", ".webp", ".bmp",
			".txt", ".md", ".docx", ".html", ".htm", ".srt", ".vtt", ".json":
			base = strings.TrimSuffix(base, ext)
		}
	}
	clean := strings.TrimSpace(base)
	key := ChapterSortKey{
		Normalized: strings.ToLower(clean),
	}

	// 1. Explicit "第X章/集" or "EpX"
	if loc := reExplicitChapter.FindStringSubmatchIndex(clean); loc != nil {
		rawMain := ""
		if loc[2] >= 0 && loc[3] >= 0 {
			rawMain = clean[loc[2]:loc[3]]
		} else if loc[4] >= 0 && loc[5] >= 0 {
			rawMain = clean[loc[4]:loc[5]]
		}
		if n, ok := ParseChineseOrArabicInt(rawMain); ok {
			key.HasMainNumber = true
			key.MainNumber = n
			tail := clean[loc[1]:]
			parseTailSubs(tail, &key)
			return key
		}
	}

	// 2. Leading numeric pattern: "4", "04", "4-1", "4-2", "4-10", "04_02"
	if m := reLeadingNumSub.FindStringSubmatch(clean); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			key.HasMainNumber = true
			key.MainNumber = n
			if m[2] != "" {
				if s1, err := strconv.Atoi(m[2]); err == nil {
					key.HasSubChapter = true
					key.SubNumbers = append(key.SubNumbers, s1)
				}
			}
			if m[3] != "" {
				if s2, err := strconv.Atoi(m[3]); err == nil {
					key.HasSubChapter = true
					key.SubNumbers = append(key.SubNumbers, s2)
				}
			}
			if !key.HasSubChapter {
				rest := strings.TrimPrefix(clean, m[0])
				parsePartLabelSubs(rest, &key)
			}
			return key
		}
	}

	// 3. Pure or leading Chinese numeral chapter without "第...章" (e.g. "四", "四-1", "十二-2")
	if loc := reAnyChineseNum.FindStringIndex(clean); loc != nil && loc[0] == 0 {
		if n, ok := ParseChineseOrArabicInt(clean[loc[0]:loc[1]]); ok {
			key.HasMainNumber = true
			key.MainNumber = n
			parseTailSubs(clean[loc[1]:], &key)
			return key
		}
	}

	// 4. Fallback: find first number in filename and optional "-sub"
	if loc := reAnyDigits.FindStringIndex(clean); loc != nil {
		if n, err := strconv.Atoi(clean[loc[0]:loc[1]]); err == nil {
			key.HasMainNumber = true
			key.MainNumber = n
			parseTailSubs(clean[loc[1]:], &key)
			return key
		}
	}

	return key
}

func parseTailSubs(tail string, key *ChapterSortKey) {
	rem := strings.TrimSpace(tail)
	if rem == "" {
		return
	}
	// Check explicit "-1", "_2", "-10" right after chapter marker
	reDashNums := regexp.MustCompile(`^[\s\-_—]+0*([0-9]+)(?:[\s\-_—]+0*([0-9]+))?`)
	if m := reDashNums.FindStringSubmatch(rem); m != nil {
		if s1, err := strconv.Atoi(m[1]); err == nil {
			key.HasSubChapter = true
			key.SubNumbers = append(key.SubNumbers, s1)
		}
		if m[2] != "" {
			if s2, err := strconv.Atoi(m[2]); err == nil {
				key.SubNumbers = append(key.SubNumbers, s2)
			}
		}
		return
	}
	parsePartLabelSubs(rem, key)
}

func parsePartLabelSubs(rem string, key *ChapterSortKey) {
	if m := reSubAfterChapter.FindStringSubmatch(rem); m != nil {
		if m[3] != "" {
			key.HasSubChapter = true
			switch m[3] {
			case "上", "上半部分":
				key.SubNumbers = append(key.SubNumbers, 1)
			case "中":
				key.SubNumbers = append(key.SubNumbers, 2)
			case "下", "下半部分", "续":
				key.SubNumbers = append(key.SubNumbers, 3)
			}
		}
	}
}

// CompareChapterNames returns <0 if a comes before b, 0 if equal, >0 if a comes after b.
func CompareChapterNames(a, b string) int {
	ka := ParseChapterSortKey(a)
	kb := ParseChapterSortKey(b)

	if ka.HasMainNumber != kb.HasMainNumber {
		if ka.HasMainNumber {
			return -1
		}
		return 1
	}
	if ka.HasMainNumber && ka.MainNumber != kb.MainNumber {
		if ka.MainNumber < kb.MainNumber {
			return -1
		}
		return 1
	}
	// CRITICAL BugFix #6: Main chapter (HasSubChapter == false, e.g. "第4章" / "4") MUST precede "4-1", "4-2", "4-10"!
	if ka.HasSubChapter != kb.HasSubChapter {
		if !ka.HasSubChapter {
			return -1
		}
		return 1
	}
	maxLen := len(ka.SubNumbers)
	if len(kb.SubNumbers) > maxLen {
		maxLen = len(kb.SubNumbers)
	}
	for i := 0; i < maxLen; i++ {
		if i >= len(ka.SubNumbers) {
			return -1
		}
		if i >= len(kb.SubNumbers) {
			return 1
		}
		if ka.SubNumbers[i] != kb.SubNumbers[i] {
			if ka.SubNumbers[i] < kb.SubNumbers[i] {
				return -1
			}
			return 1
		}
	}
	return strings.Compare(ka.Normalized, kb.Normalized)
}

func SortChapterStrings(items []string) []string {
	out := make([]string, len(items))
	copy(out, items)
	sort.SliceStable(out, func(i, j int) bool {
		return CompareChapterNames(out[i], out[j]) < 0
	})
	return out
}

// IsFirstEpisodeContinuation checks whether a segment/clip represents a continuation of Episode 1 ("1-2", "1_2", "下半部分", "第1集(下)").
func IsFirstEpisodeContinuation(name string) bool {
	s := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(s, "下半部分") || strings.Contains(s, "下集") || strings.Contains(s, "1-2") || strings.Contains(s, "01-2") || strings.Contains(s, "1_2") || strings.Contains(s, "01_2") {
		return true
	}
	k := ParseChapterSortKey(name)
	return k.HasMainNumber && k.MainNumber == 1 && k.HasSubChapter && len(k.SubNumbers) > 0 && k.SubNumbers[0] >= 2
}

// ParseEpisodeNumber extracts an episode number (>0) from video or cover filenames without misreading trailing years like "04-横版-2026.jpg".
func ParseEpisodeNumber(nameOrPath string) (int, bool) {
	base := filepath.Base(strings.TrimSpace(nameOrPath))
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if strings.TrimSpace(stem) == "" {
		return 0, false
	}
	if m := reEpisodeLabeled.FindStringSubmatch(stem); m != nil {
		if n, ok := ParseChineseOrArabicInt(m[1]); ok && n > 0 {
			return n, true
		}
	}
	if m := reEpisodeLeading.FindStringSubmatch(stem); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n, true
		}
	}
	if m := reEpisodeTrailing.FindStringSubmatch(stem); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n, true
		}
	}
	all := reAnyDigits.FindAllString(stem, -1)
	if len(all) > 0 {
		if n, err := strconv.Atoi(all[len(all)-1]); err == nil && n > 0 {
			return n, true
		}
	}
	return 0, false
}

// ============================================================================
// BugFix #6: 7.2 Storyboard Script Dialogue Extraction & ASR Alignment Safety
// ============================================================================

type ExtractedDialogueLine struct {
	Index     int    `json:"index"`
	ShotCode  string `json:"shotCode,omitempty"`
	Speaker   string `json:"speaker,omitempty"`
	TextZh    string `json:"textZh"`
	TextEn    string `json:"textEn,omitempty"`
	RawSource string `json:"rawSource"`
}

type ASRCue struct {
	WordStarts []int64 `json:"wordStarts,omitempty"`
	Index      int     `json:"index"`
	StartMs    int64   `json:"startMs"`
	EndMs      int64   `json:"endMs"`
	Confidence float64 `json:"confidence"` // 0..1 (0 means not provided -> default ok if valid bounds)
	Text       string  `json:"text,omitempty"`
}

type AlignedDialogueItem struct {
	ID         string  `json:"id"`
	LineIndex  int     `json:"lineIndex"`
	ShotCode   string  `json:"shotCode,omitempty"`
	Speaker    string  `json:"speaker,omitempty"`
	TextZh     string  `json:"textZh"`
	TextEn     string  `json:"textEn,omitempty"`
	StartMs    int64   `json:"startMs"`
	EndMs      int64   `json:"endMs"`
	Confidence float64 `json:"confidence"`
}

type RoughCutReviewItem struct {
	ID           string `json:"id"`
	LineIndex    int    `json:"lineIndex"`
	ShotCode     string `json:"shotCode,omitempty"`
	Speaker      string `json:"speaker,omitempty"`
	TextZh       string `json:"textZh"`
	TextEn       string `json:"textEn,omitempty"`
	ReasonCode   string `json:"reasonCode"` // missing_asr_timestamp | invalid_timestamp | timestamp_overlap | out_of_bounds | low_confidence
	ReasonDetail string `json:"reasonDetail"`
	SuggestedMs  int64  `json:"suggestedMs,omitempty"`
	Resolved     bool   `json:"resolved"`
}

var (
	// Screen prop / signage / non-spoken overlay prefixes that MUST be excluded from spoken subtitle extraction
	rePropLine = regexp.MustCompile(`(?i)^\s*(?:【\s*(?:屏幕字|道具字|花字|屏幕字幕|字幕条|地点字幕|时间字幕|系统提示|画面文字)[^】]*】|\[\s*(?:屏幕字|道具字|花字|prop|sign|on-screen\s*text|sfx|音效|环境音)[^\]]*\]|(?:屏幕字|道具字|花字|牌匾特写|画面文字|音效|SFX|BGM)\s*[:：])`)
	// Inline bracketed stage directions / sound effects to strip from spoken dialogue
	reInlineBracketSFX = regexp.MustCompile(`(?:【[^】]*(?:音效|屏幕字|道具字|花字|笑|哭|喘|叹气|停顿|动作|混响|旁白提示|BGM)[^】]*】|\[[^\]]*(?:音效|SFX|laugh|sigh|cough|pause|action|prop)[^\]]*\]|（[^）]{1,18}）|\([^\)]{1,24}\))`)
	reShotHeader       = regexp.MustCompile(`(?i)^\s*(?:镜号|分镜|镜头|shot|scene|场次)\s*([0-9A-Za-z\-_\.]+)`)
	reSpeakerDialogue  = regexp.MustCompile(`^\s*([^\s:：\[\]【】]{1,16}?)(?:\s*[\(（](?:OS|VO|内心|旁白|画外音)[\)）])?\s*[:：]\s*(.+)$`)
	reQuotedDialogue   = regexp.MustCompile(`“([^”]+)”|"([^"]+)"|「([^」]+)」`)
)

// Extract72Dialogues extracts clean spoken lines from a 7.2 storyboard script or bilingual overseas script,
// strictly excluding screen prop text (屏幕字/道具字/花字) and stripping sound-effect/action brackets!
func Extract72Dialogues(scriptText string, mode string) []ExtractedDialogueLine {
	lines := strings.Split(strings.ReplaceAll(scriptText, "\r\n", "\n"), "\n")
	var out []ExtractedDialogueLine
	currentShot := ""

	for i := 0; i < len(lines); i++ {
		raw := strings.TrimSpace(lines[i])
		if raw == "" || strings.HasPrefix(raw, "---") || strings.HasPrefix(raw, "===") || strings.HasPrefix(raw, "#") {
			continue
		}

		// Track shot code headers (e.g. "镜号 7.2-03" or "镜头01：画面描述")
		if m := reShotHeader.FindStringSubmatch(raw); m != nil {
			currentShot = m[1]
			// If the header line has no dialogue quote and is purely visual/header, continue
			if !strings.Contains(raw, "台词") && !strings.Contains(raw, "对白") && !reQuotedDialogue.MatchString(raw) {
				continue
			}
		}

		// Exclude pure screen-prop / signage / SFX lines
		if rePropLine.MatchString(raw) {
			continue
		}
		// Exclude visual/camera metadata rows common in 7.2 scripts
		lower := strings.ToLower(raw)
		if strings.HasPrefix(lower, "画面：") || strings.HasPrefix(lower, "画面:") ||
			strings.HasPrefix(lower, "景别：") || strings.HasPrefix(lower, "景别:") ||
			strings.HasPrefix(lower, "运镜：") || strings.HasPrefix(lower, "运镜:") ||
			strings.HasPrefix(lower, "动作：") || strings.HasPrefix(lower, "动作:") ||
			strings.HasPrefix(lower, "提示词：") || strings.HasPrefix(lower, "prompt:") {
			continue
		}

		speaker := ""
		body := raw

		// Handle "台词：角色：内容" or "对白：内容"
		for _, pfx := range []string{"台词：", "台词:", "对白：", "对白:"} {
			if strings.HasPrefix(body, pfx) {
				body = strings.TrimSpace(strings.TrimPrefix(body, pfx))
			}
		}
		if body == "无" || body == "（无）" || body == "(无)" || body == "-" || body == "—" {
			continue
		}

		if m := reSpeakerDialogue.FindStringSubmatch(body); m != nil {
			candSpeaker := strings.TrimSpace(m[1])
			if !isMetadataLabel(candSpeaker) {
				speaker = candSpeaker
				body = strings.TrimSpace(m[2])
			}
		} else if qm := reQuotedDialogue.FindStringSubmatch(body); qm != nil {
			for k := 1; k <= 3; k++ {
				if strings.TrimSpace(qm[k]) != "" {
					body = strings.TrimSpace(qm[k])
					break
				}
			}
		}

		// Strip inline SFX / stage-direction brackets & inline prop tags
		body = stripInlinePropsAndSFX(body)
		body = strings.Trim(body, `"“”「」' `)
		if body == "" {
			continue
		}

		zhText, enText := splitBilingualLine(body)

		// In overseas / bilingual mode, check if next line is the paired translation line
		if mode == "overseas" && (zhText == "" || enText == "") && i+1 < len(lines) {
			nextRaw := strings.TrimSpace(lines[i+1])
			if nextRaw != "" && !rePropLine.MatchString(nextRaw) && !reShotHeader.MatchString(nextRaw) {
				nextClean := stripInlinePropsAndSFX(nextRaw)
				nz, ne := splitBilingualLine(nextClean)
				if zhText == "" && enText != "" && nz != "" && ne == "" {
					zhText = nz
					i++
				} else if enText == "" && zhText != "" && ne != "" && nz == "" {
					enText = ne
					i++
				}
			}
		}

		if zhText == "" && enText == "" {
			continue
		}
		out = append(out, ExtractedDialogueLine{
			Index:     len(out) + 1,
			ShotCode:  currentShot,
			Speaker:   speaker,
			TextZh:    zhText,
			TextEn:    enText,
			RawSource: raw,
		})
	}
	return out
}

// AlignRoughCutDialogues aligns extracted script lines against ASR cues & total media duration (ms).
// BugFix #6: NEVER fabricates overlapping fake subtitles when ASR timestamps are missing, out-of-bounds, or overlapping!
// Any anomalous line is placed cleanly into the ReviewQueue ("待核对复核列表").
func AlignRoughCutDialogues(lines []ExtractedDialogueLine, cues []ASRCue, totalDurationMs int64, autoDistributeWhenNoASR bool) ([]AlignedDialogueItem, []RoughCutReviewItem) {
	cueByIndex := make(map[int]ASRCue, len(cues))
	for _, c := range cues {
		cueByIndex[c.Index] = c
	}

	var aligned []AlignedDialogueItem
	var review []RoughCutReviewItem
	var lastEndMs int64 = 0

	for idx, line := range lines {
		cue, hasCue := cueByIndex[line.Index]
		if !hasCue && idx < len(cues) && cues[idx].Index == 0 {
			cue = cues[idx]
			hasCue = true
		}

		if !hasCue {
			if autoDistributeWhenNoASR && len(cues) == 0 && totalDurationMs >= int64(len(lines))*800 {
				// Pure script draft mode (when user explicitly has 0 ASR cues and wants initial even draft layout)
				slotMs := totalDurationMs / int64(len(lines))
				startMs := int64(idx) * slotMs
				endMs := startMs + slotMs - 80
				if endMs <= startMs {
					endMs = startMs + slotMs
				}
				aligned = append(aligned, AlignedDialogueItem{
					ID:         "aln_" + strconv.Itoa(line.Index),
					LineIndex:  line.Index,
					ShotCode:   line.ShotCode,
					Speaker:    line.Speaker,
					TextZh:     line.TextZh,
					TextEn:     line.TextEn,
					StartMs:    startMs,
					EndMs:      endMs,
					Confidence: 0.75,
				})
				lastEndMs = endMs
				continue
			}
			// ASR mode with missing cue -> NEVER fabricate overlapping subtitle; isolate to ReviewQueue!
			review = append(review, RoughCutReviewItem{
				ID:           "rev_line_" + strconv.Itoa(line.Index),
				LineIndex:    line.Index,
				ShotCode:     line.ShotCode,
				Speaker:      line.Speaker,
				TextZh:       line.TextZh,
				TextEn:       line.TextEn,
				ReasonCode:   "missing_asr_timestamp",
				ReasonDetail: "ASR 未识别到该句有效时间戳，已拒绝伪造重叠字幕并转入待核对列表",
				SuggestedMs:  lastEndMs,
			})
			continue
		}

		// Validate ASR cue bounds & non-overlap
		if cue.StartMs < 0 || cue.EndMs <= cue.StartMs {
			review = append(review, RoughCutReviewItem{
				ID:           "rev_line_" + strconv.Itoa(line.Index),
				LineIndex:    line.Index,
				ShotCode:     line.ShotCode,
				Speaker:      line.Speaker,
				TextZh:       line.TextZh,
				TextEn:       line.TextEn,
				ReasonCode:   "invalid_timestamp",
				ReasonDetail: "ASR 时间戳起止异常（起点小于0或终点不晚于起点），已转入待核对列表",
				SuggestedMs:  lastEndMs,
			})
			continue
		}
		if totalDurationMs > 0 && cue.EndMs > totalDurationMs+50 {
			review = append(review, RoughCutReviewItem{
				ID:           "rev_line_" + strconv.Itoa(line.Index),
				LineIndex:    line.Index,
				ShotCode:     line.ShotCode,
				Speaker:      line.Speaker,
				TextZh:       line.TextZh,
				TextEn:       line.TextEn,
				ReasonCode:   "out_of_bounds",
				ReasonDetail: "ASR 时间戳超出当前章节视频总时长，已转入待核对列表",
				SuggestedMs:  lastEndMs,
			})
			continue
		}
		if cue.StartMs < lastEndMs {
			review = append(review, RoughCutReviewItem{
				ID:           "rev_line_" + strconv.Itoa(line.Index),
				LineIndex:    line.Index,
				ShotCode:     line.ShotCode,
				Speaker:      line.Speaker,
				TextZh:       line.TextZh,
				TextEn:       line.TextEn,
				ReasonCode:   "timestamp_overlap",
				ReasonDetail: "ASR 时间戳与上一句已对齐台词发生重叠，已拦截伪造并转入待核对列表",
				SuggestedMs:  lastEndMs,
			})
			continue
		}
		if cue.Confidence > 0 && cue.Confidence < 0.45 {
			review = append(review, RoughCutReviewItem{
				ID:           "rev_line_" + strconv.Itoa(line.Index),
				LineIndex:    line.Index,
				ShotCode:     line.ShotCode,
				Speaker:      line.Speaker,
				TextZh:       line.TextZh,
				TextEn:       line.TextEn,
				ReasonCode:   "low_confidence",
				ReasonDetail: "ASR 语音识别置信度过低 (<0.45)，请人工核对时间点",
				SuggestedMs:  cue.StartMs,
			})
			continue
		}

		conf := cue.Confidence
		if conf <= 0 {
			conf = 0.95
		}
		aligned = append(aligned, AlignedDialogueItem{
			ID:         "aln_" + strconv.Itoa(line.Index),
			LineIndex:  line.Index,
			ShotCode:   line.ShotCode,
			Speaker:    line.Speaker,
			TextZh:     line.TextZh,
			TextEn:     line.TextEn,
			StartMs:    cue.StartMs,
			EndMs:      cue.EndMs,
			Confidence: conf,
		})
		lastEndMs = cue.EndMs
	}
	return aligned, review
}

func isMetadataLabel(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "画面", "景别", "运镜", "动作", "音效", "配乐", "bgm", "sfx", "屏幕字", "道具字", "花字", "备注", "时长", "镜号", "场景":
		return true
	}
	return false
}

func stripInlinePropsAndSFX(s string) string {
	// Remove 【屏幕字：...】, 【道具字：...】, （叹气）, (SFX...) etc.
	cleaned := reInlineBracketSFX.ReplaceAllString(s, "")
	// Also strip any remaining 【屏幕字...】 or 【道具...】
	reAnyProp := regexp.MustCompile(`【[^】]*(?:屏幕|道具|花字|字幕|音效)[^】]*】`)
	cleaned = reAnyProp.ReplaceAllString(cleaned, "")
	return strings.TrimSpace(cleaned)
}

func splitBilingualLine(s string) (zh, en string) {
	// Support inline separator " | " or " / " when one side has CJK and the other is ASCII English
	for _, sep := range []string{" | ", " / ", "\t"} {
		if strings.Contains(s, sep) {
			parts := strings.SplitN(s, sep, 2)
			p0, p1 := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			cjk0, cjk1 := containsCJK(p0), containsCJK(p1)
			if cjk0 && !cjk1 && containsASCIILetter(p1) {
				return p0, p1
			}
			if !cjk0 && cjk1 && containsASCIILetter(p0) {
				return p1, p0
			}
		}
	}
	if containsCJK(s) {
		return s, ""
	}
	if containsASCIILetter(s) {
		return "", s
	}
	return s, ""
}

func containsCJK(s string) bool {
	for _, r := range s {
		if r >= 0x3400 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

func containsASCIILetter(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || unicode.IsLetter(r) && r < 0x0250 {
			return true
		}
	}
	return false
}
