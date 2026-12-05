package editing

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"huahua-toolbox/core-engine/internal/timeline"
)

// ============================================================================
// M16 / M23 / M27: Industrial Subtitle Alignment, Free Canvas & Dual-Line Style Engine
// ============================================================================

type SubtitleLineStyle = timeline.SubtitleLineStyle
type SubtitleStyleConfig = timeline.SubtitleStyleConfig
type SubtitleAlignRequest = BilingualAlignRequest
type SubtitleAlignResult = BilingualAlignResult

// ResolveCanvasDimensions resolves free aspect ratios ("9:16", "16:9", "4:5", "1:1", "3:4", "4:3",
// "21:9", "custom") and optional custom pixel dimensions (clamped to even integers in [240, 7680])
// into exact canvas width, height, and normalized ratio.
func ResolveCanvasDimensions(aspectRatio string, customWidth, customHeight int) (width, height int, normalizedRatio string) {
	return timeline.ResolveCustomCanvasDimensions(aspectRatio, customWidth, customHeight)
}

type SubtitleCue struct {
	Index    int      `json:"index"`
	StartMs  int64    `json:"startMs"`
	EndMs    int64    `json:"endMs"`
	Text     string   `json:"text"`
	Style    string   `json:"style,omitempty"`
	RawLines []string `json:"rawLines,omitempty"`
}

type BilingualAlignRequest struct {
	ZhContent                string               `json:"zhContent,omitempty"`
	EnContent                string               `json:"enContent,omitempty"`
	MergedContent            string               `json:"mergedContent,omitempty"`
	ZhPath                   string               `json:"zhPath,omitempty"`
	EnPath                   string               `json:"enPath,omitempty"`
	MergedPath               string               `json:"mergedPath,omitempty"`
	ZhFormat                 string               `json:"zhFormat,omitempty"`                 // auto | srt | ass | ssa | vtt
	EnFormat                 string               `json:"enFormat,omitempty"`                 // auto | srt | ass | ssa | vtt
	SubtitleMode             string               `json:"subtitleMode,omitempty"`             // "" | auto | zh_only | en_only | bilingual
	AnchorMode               string               `json:"anchorMode,omitempty"`               // zh | en | union (default: zh)
	ManualOffsetMs           *int64               `json:"manualOffsetMs,omitempty"`
	MaxSearchDriftMs         int64                `json:"maxSearchDriftMs,omitempty"`         // default 5000ms
	DisableAutoCalibrate     bool                 `json:"disableAutoCalibrate,omitempty"`
	DisableSegmentDrift      bool                 `json:"disableSegmentDrift,omitempty"`
	SplitLongCues            bool                 `json:"splitLongCues,omitempty"`            // when true, 1:N splits long cue at punctuation along anchor boundaries
	StripPunctuation         bool                 `json:"stripPunctuation,omitempty"`
	EnableAutoLineWrap       bool                 `json:"enableAutoLineWrap,omitempty"`       // default false: strictly preserve user's original subtitle line breaks
	MaxCharsPerLine          int                  `json:"maxCharsPerLine,omitempty"`          // optional line-wrap width, ONLY active when EnableAutoLineWrap == true && MaxCharsPerLine > 0
	MaxZhCharsPerLine        int                  `json:"maxZhCharsPerLine,omitempty"`        // legacy alias for MaxCharsPerLine, ONLY active when EnableAutoLineWrap == true
	StripTrailingPunctuation bool                 `json:"stripTrailingPunctuation,omitempty"` // strip trailing 。，、, while preserving ？！?!…
	FixOverlapAndMinDuration bool                 `json:"fixOverlapAndMinDuration,omitempty"` // default enabled in monolingual modes: fix overlaps & <300ms flicker
	MaxZhCPS                 float64              `json:"maxZhCps,omitempty"`                 // default 16.0 (bilingual) / 7.5 (zh_only)
	MaxEnCPS                 float64              `json:"maxEnCps,omitempty"`                 // default 24.0
	MinConfidence            float64              `json:"minConfidence,omitempty"`            // default 0.65
	SeparateJianyingTracks   bool                 `json:"separateJianyingTracks,omitempty"`
	AspectRatio              string               `json:"aspectRatio,omitempty"`              // "9:16" | "16:9" | "4:5" | "1:1" | "3:4" | "4:3" | "21:9" | "custom"
	CanvasWidth              int                  `json:"canvasWidth,omitempty"`              // custom pixel width (240..7680 even)
	CanvasHeight             int                  `json:"canvasHeight,omitempty"`             // custom pixel height (240..7680 even)
	StyleConfig              *SubtitleStyleConfig `json:"styleConfig,omitempty"`              // independent Line 1 & Line 2 style/position + canvas config
	ProjectID                string               `json:"projectId,omitempty"`
	ApplyToProject           bool                 `json:"applyToProject,omitempty"`
}

type DriftSegment struct {
	SegmentIndex int   `json:"segmentIndex"`
	StartMs      int64 `json:"startMs"`
	EndMs        int64 `json:"endMs"`
	OffsetMs     int64 `json:"offsetMs"`
	CueCount     int   `json:"cueCount"`
}

type AlignedBilingualCue struct {
	Index           int      `json:"index"`
	StartMs         int64    `json:"startMs"`
	EndMs           int64    `json:"endMs"`
	ZhText          string   `json:"zhText"`
	EnText          string   `json:"enText"`
	Line1Text       string   `json:"line1Text,omitempty"`
	Line2Text       string   `json:"line2Text,omitempty"`
	ZhSourceIndices []int    `json:"zhSourceIndices,omitempty"`
	EnSourceIndices []int    `json:"enSourceIndices,omitempty"`
	IoU             float64  `json:"iou"`
	DriftMs         int64    `json:"driftMs"`
	Confidence      float64  `json:"confidence"`
	ZhCPS           float64  `json:"zhCps"`
	EnCPS           float64  `json:"enCps"`
	MatchKind       string   `json:"matchKind"` // one_to_one | many_to_one | one_to_many | zh_only | en_only | monolingual_zh | monolingual_en
	NeedsReview     bool     `json:"needsReview"`
	ReviewReasons   []string `json:"reviewReasons,omitempty"`
}

type JianyingBilingualTracks struct {
	CanvasConfig  timeline.JianyingCanvasConfig   `json:"canvasConfig"`
	CombinedClips []timeline.Clip                 `json:"combinedClips"`
	ZhClips       []timeline.Clip                 `json:"zhClips"`
	EnClips       []timeline.Clip                 `json:"enClips"`
	Line1Clips    []timeline.Clip                 `json:"line1Clips,omitempty"`
	Line2Clips    []timeline.Clip                 `json:"line2Clips,omitempty"`
	Tracks        []timeline.JianyingTrack        `json:"tracks,omitempty"`
	ZhTrack       timeline.JianyingTrack          `json:"zhTrack,omitzero"`
	EnTrack       timeline.JianyingTrack          `json:"enTrack,omitzero"`
	Line1Track    timeline.JianyingTrack          `json:"line1Track,omitzero"`
	Line2Track    timeline.JianyingTrack          `json:"line2Track,omitzero"`
	TextMaterials []timeline.JianyingTextMaterial `json:"textMaterials"`
}

type BilingualAlignStats struct {
	TotalZhInput            int     `json:"totalZhInput"`
	TotalEnInput            int     `json:"totalEnInput"`
	AlignedPairs            int     `json:"alignedPairs"`
	MatchedBothCount        int     `json:"matchedBothCount"`
	MergedManyToOneCount    int     `json:"mergedManyToOneCount"`
	SplitOneToManyCount     int     `json:"splitOneToManyCount"`
	MissingTranslationCount int     `json:"missingTranslationCount"`
	NeedsReviewCount        int     `json:"needsReviewCount"`
	AvgConfidence           float64 `json:"avgConfidence"`
	AvgIoU                  float64 `json:"avgIou"`
	SplitLongLineCount      int     `json:"splitLongLineCount,omitempty"`
	OverlapFixedCount       int     `json:"overlapFixedCount,omitempty"`
	MinDurationFixedCount   int     `json:"minDurationFixedCount,omitempty"`
}

type BilingualAlignResult struct {
	OK                  bool                    `json:"ok"`
	Error               string                  `json:"error,omitempty"`
	ResolvedMode        string                  `json:"resolvedMode"` // zh_only | en_only | bilingual
	AnchorMode          string                  `json:"anchorMode"`
	AspectRatio         string                  `json:"aspectRatio"`
	ResolvedWidth       int                     `json:"resolvedWidth"`
	ResolvedHeight      int                     `json:"resolvedHeight"`
	StyleConfig         SubtitleStyleConfig     `json:"styleConfig"`
	DetectedZhFormat    string                  `json:"detectedZhFormat,omitempty"`
	DetectedEnFormat    string                  `json:"detectedEnFormat,omitempty"`
	SplitFromSingleFile bool                    `json:"splitFromSingleFile"`
	CalibrationMode     string                  `json:"calibrationMode"` // auto | manual | none
	EstimatedOffsetMs   int64                   `json:"estimatedOffsetMs"`
	SegmentDrifts       []DriftSegment          `json:"segmentDrifts,omitempty"`
	Items               []AlignedBilingualCue   `json:"items"`
	Stats               BilingualAlignStats     `json:"stats"`
	BilingualSRT        string                  `json:"bilingualSrt"`
	ZhSRT               string                  `json:"zhSrt"`
	EnSRT               string                  `json:"enSrt"`
	ASSContent          string                  `json:"assContent"`
	JianyingTracks      JianyingBilingualTracks `json:"jianyingTracks"`

	appliedStripPunct         bool
	appliedStripTrailingPunct bool
	explicitCanvas            bool
	explicitStyle             bool
}

var (
	reSRTTimeRange  = regexp.MustCompile(`^\s*(\d{1,2}:)?(\d{1,2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{1,2}:)?(\d{1,2}):(\d{2})[,.](\d{1,3})`)
	reASSTags       = regexp.MustCompile(`\{[^}]*\}`)
	reHTMLTags      = regexp.MustCompile(`</?(?:i|b|u|s|font|c|v|ruby|rt|lang)[^>]*>`)
	reWhitespaceRun = regexp.MustCompile(`[ \t]+`)
)

// ParseSubtitleContent robustly parses SRT, ASS/SSA, or WebVTT subtitle content.
// Automatically strips UTF-8 BOM, normalizes CRLF/LF, preserves multiline structure, and cleans styling tags.
func ParseSubtitleContent(raw string, formatHint string) ([]SubtitleCue, string, error) {
	cleaned := strings.TrimPrefix(raw, "\xef\xbb\xbf")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	if strings.TrimSpace(cleaned) == "" {
		return nil, "", nil
	}

	fmtKind := strings.ToLower(strings.TrimSpace(formatHint))
	if fmtKind == "" || fmtKind == "auto" {
		fmtKind = detectSubtitleFormat(cleaned)
	}

	var cues []SubtitleCue
	var err error
	switch fmtKind {
	case "ass", "ssa":
		cues, err = parseASSSubtitle(cleaned)
	case "vtt", "webvtt":
		fmtKind = "vtt"
		cues, err = parseSRTOrVTT(cleaned, true)
	default:
		fmtKind = "srt"
		cues, err = parseSRTOrVTT(cleaned, false)
	}
	if err != nil {
		return nil, fmtKind, err
	}

	sort.SliceStable(cues, func(i, j int) bool {
		if cues[i].StartMs != cues[j].StartMs {
			return cues[i].StartMs < cues[j].StartMs
		}
		return cues[i].EndMs < cues[j].EndMs
	})
	for i := range cues {
		cues[i].Index = i + 1
	}
	return cues, fmtKind, nil
}

func detectSubtitleFormat(text string) string {
	trimmed := strings.TrimSpace(text)
	upperHead := strings.ToUpper(trimmed)
	if len(upperHead) > 600 {
		upperHead = upperHead[:600]
	}
	if strings.HasPrefix(upperHead, "WEBVTT") {
		return "vtt"
	}
	if strings.Contains(upperHead, "[SCRIPT INFO]") || strings.Contains(upperHead, "[EVENTS]") || strings.Contains(trimmed, "\nDialogue:") || strings.HasPrefix(trimmed, "Dialogue:") {
		return "ass"
	}
	// Inspect first timestamp line for "." vs "," heuristic if WEBVTT header was omitted
	for _, line := range strings.Split(trimmed, "\n") {
		if strings.Contains(line, "-->") {
			if strings.Contains(line, ".") && !strings.Contains(line, ",") {
				return "vtt"
			}
			return "srt"
		}
	}
	return "srt"
}

func parseSRTOrVTT(text string, isVTT bool) ([]SubtitleCue, error) {
	lines := strings.Split(text, "\n")
	var cues []SubtitleCue

	i := 0
	for i < len(lines) {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			i++
			continue
		}
		// Skip VTT header / NOTE / STYLE / REGION blocks
		if isVTT && (strings.HasPrefix(strings.ToUpper(line), "WEBVTT") ||
			strings.HasPrefix(line, "NOTE") ||
			strings.HasPrefix(line, "STYLE") ||
			strings.HasPrefix(line, "REGION")) {
			i++
			for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
				i++
			}
			continue
		}

		// Optional numeric/string cue identifier line preceding timestamp
		if !strings.Contains(line, "-->") {
			if i+1 < len(lines) && strings.Contains(lines[i+1], "-->") {
				i++
				line = strings.TrimSpace(lines[i])
			} else {
				i++
				continue
			}
		}

		startMs, endMs, ok := parseSRTTimeRangeLine(line)
		if !ok {
			i++
			continue
		}
		i++

		var rawLines []string
		for i < len(lines) {
			tl := lines[i]
			if strings.TrimSpace(tl) == "" {
				i++
				break
			}
			// Guard against malformed SRT missing blank line between cues
			if strings.Contains(tl, "-->") {
				break
			}
			// Guard against numeric index immediately followed by timecode without blank line
			if isAllDigits(strings.TrimSpace(tl)) && i+1 < len(lines) && strings.Contains(lines[i+1], "-->") {
				break
			}
			cleanedLine := cleanSubtitleTextLine(tl)
			if cleanedLine != "" {
				rawLines = append(rawLines, cleanedLine)
			}
			i++
		}
		if len(rawLines) == 0 || endMs <= startMs {
			continue
		}
		cues = append(cues, SubtitleCue{
			StartMs:  startMs,
			EndMs:    endMs,
			Text:     strings.Join(rawLines, "\n"),
			RawLines: rawLines,
		})
	}
	return cues, nil
}

func parseSRTTimeRangeLine(line string) (int64, int64, bool) {
	m := reSRTTimeRange.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, false
	}
	sMs := composeTimeMs(m[1], m[2], m[3], m[4])
	eMs := composeTimeMs(m[5], m[6], m[7], m[8])
	if sMs < 0 || eMs <= sMs {
		return 0, 0, false
	}
	return sMs, eMs, true
}

func composeTimeMs(hourOpt, minStr, secStr, fracStr string) int64 {
	var h int64
	if hourOpt != "" {
		h, _ = strconv.ParseInt(strings.TrimSuffix(hourOpt, ":"), 10, 64)
	}
	mi, _ := strconv.ParseInt(minStr, 10, 64)
	sc, _ := strconv.ParseInt(secStr, 10, 64)
	// Pad or normalize fractional digits: "5" -> 500ms, "52" -> 520ms, "523" -> 523ms
	for len(fracStr) < 3 {
		fracStr += "0"
	}
	if len(fracStr) > 3 {
		fracStr = fracStr[:3]
	}
	ms, _ := strconv.ParseInt(fracStr, 10, 64)
	return ((h*60+mi)*60+sc)*1000 + ms
}

func parseASSSubtitle(text string) ([]SubtitleCue, error) {
	lines := strings.Split(text, "\n")
	var cues []SubtitleCue

	// Default ASS v4+ Events column indices
	startCol, endCol, styleCol, textCol := 1, 2, 3, 9
	formatColCount := 10
	inEvents := false

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inEvents = strings.EqualFold(line, "[Events]")
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "format:") && (inEvents || strings.Contains(strings.ToLower(line), "start")) {
			cols := strings.Split(line[len("format:"):], ",")
			formatColCount = len(cols)
			for idx, col := range cols {
				switch strings.ToLower(strings.TrimSpace(col)) {
				case "start":
					startCol = idx
				case "end":
					endCol = idx
				case "style":
					styleCol = idx
				case "text":
					textCol = idx
				}
			}
			continue
		}
		if !strings.HasPrefix(strings.ToLower(line), "dialogue:") {
			continue
		}
		payload := strings.TrimSpace(line[len("dialogue:"):])
		maxSplit := formatColCount
		if textCol+1 > maxSplit {
			maxSplit = textCol + 1
		}
		fields := strings.SplitN(payload, ",", maxSplit)
		if len(fields) <= textCol || len(fields) <= startCol || len(fields) <= endCol {
			continue
		}
		startMs, ok1 := parseASSTimestamp(fields[startCol])
		endMs, ok2 := parseASSTimestamp(fields[endCol])
		if !ok1 || !ok2 || endMs <= startMs {
			continue
		}
		style := ""
		if styleCol >= 0 && styleCol < len(fields) {
			style = strings.TrimSpace(fields[styleCol])
		}
		rawText := fields[textCol]
		// Strip ASS override blocks {\pos...}, convert \N / \n to line breaks, \h to space
		rawText = reASSTags.ReplaceAllString(rawText, "")
		rawText = strings.ReplaceAll(rawText, `\N`, "\n")
		rawText = strings.ReplaceAll(rawText, `\n`, "\n")
		rawText = strings.ReplaceAll(rawText, `\h`, " ")

		var subLines []string
		for _, sl := range strings.Split(rawText, "\n") {
			cl := cleanSubtitleTextLine(sl)
			if cl != "" {
				subLines = append(subLines, cl)
			}
		}
		if len(subLines) == 0 {
			continue
		}
		cues = append(cues, SubtitleCue{
			StartMs:  startMs,
			EndMs:    endMs,
			Text:     strings.Join(subLines, "\n"),
			Style:    style,
			RawLines: subLines,
		})
	}
	return cues, nil
}

func parseASSTimestamp(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, err1 := strconv.ParseInt(parts[0], 10, 64)
	m, err2 := strconv.ParseInt(parts[1], 10, 64)
	secParts := strings.SplitN(parts[2], ".", 2)
	sec, err3 := strconv.ParseInt(secParts[0], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	var ms int64
	if len(secParts) == 2 {
		f := secParts[1]
		for len(f) < 3 {
			f += "0"
		}
		if len(f) > 3 {
			f = f[:3]
		}
		ms, _ = strconv.ParseInt(f, 10, 64)
	}
	return ((h*60+m)*60+sec)*1000 + ms, true
}

func cleanSubtitleTextLine(line string) string {
	s := reASSTags.ReplaceAllString(line, "")
	s = reHTMLTags.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\u200b", "")
	s = strings.ReplaceAll(s, "\ufeff", "")
	s = reWhitespaceRun.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// SplitBilingualSingleTrack splits a merged bilingual subtitle cue list (SRT/ASS/VTT containing both Chinese & English lines or styles)
// cleanly into separate Chinese and English cue slices preserving original timestamps!
func SplitBilingualSingleTrack(cues []SubtitleCue) (zhCues []SubtitleCue, enCues []SubtitleCue, didSplit bool) {
	for _, c := range cues {
		styleLower := strings.ToLower(strings.TrimSpace(c.Style))
		lines := c.RawLines
		if len(lines) == 0 {
			lines = strings.Split(c.Text, "\n")
		}

		var zhParts []string
		var enParts []string
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if l == "" {
				continue
			}
			// Check inline bilingual separator like "中文台词 | English line"
			if zInline, eInline := splitBilingualLine(l); zInline != "" && eInline != "" {
				zhParts = append(zhParts, zInline)
				enParts = append(enParts, eInline)
				continue
			}
			cjkCnt, latinCnt := countScriptRunes(l)
			switch {
			case cjkCnt > 0 && latinCnt == 0:
				zhParts = append(zhParts, l)
			case latinCnt > 0 && cjkCnt == 0:
				enParts = append(enParts, l)
			case cjkCnt > 0 && latinCnt > 0:
				// Mixed line (e.g. "使用API接口" -> Chinese; "Hello 你好" -> classify by dominant script or style)
				if strings.Contains(styleLower, "en") && latinCnt >= cjkCnt {
					enParts = append(enParts, l)
				} else if cjkCnt*2 >= latinCnt {
					zhParts = append(zhParts, l)
				} else {
					enParts = append(enParts, l)
				}
			default:
				// Pure digits/symbols -> classify by style hint, defaulting to zh
				if strings.Contains(styleLower, "en") || strings.Contains(styleLower, "eng") {
					enParts = append(enParts, l)
				} else {
					zhParts = append(zhParts, l)
				}
			}
		}

		if len(zhParts) > 0 {
			zhCues = append(zhCues, SubtitleCue{
				Index:   len(zhCues) + 1,
				StartMs: c.StartMs,
				EndMs:   c.EndMs,
				Text:    strings.Join(zhParts, "\n"),
				Style:   c.Style,
			})
		}
		if len(enParts) > 0 {
			enCues = append(enCues, SubtitleCue{
				Index:   len(enCues) + 1,
				StartMs: c.StartMs,
				EndMs:   c.EndMs,
				Text:    strings.Join(enParts, "\n"),
				Style:   c.Style,
			})
		}
	}
	return zhCues, enCues, len(zhCues) > 0 && len(enCues) > 0
}

func countScriptRunes(s string) (cjk int, latin int) {
	for _, r := range s {
		if (r >= 0x3400 && r <= 0x9FFF) || (r >= 0xF900 && r <= 0xFAFF) {
			cjk++
		} else if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			latin++
		}
	}
	return cjk, latin
}

const (
	defaultMonoMaxZhCPS     = 7.5
	defaultMonoMaxEnCPS     = 24.0
	monoFlickerThresholdMs  = int64(300)
	monoTargetMinDurationMs = int64(400)
)

func resolveRequestStyleConfig(req BilingualAlignRequest) (cfg SubtitleStyleConfig, explicitCanvas bool, explicitStyle bool) {
	explicitStyle = req.StyleConfig != nil
	explicitCanvas = strings.TrimSpace(req.AspectRatio) != "" || (req.CanvasWidth > 0 && req.CanvasHeight > 0)
	if req.StyleConfig != nil && (strings.TrimSpace(req.StyleConfig.AspectRatio) != "" || (req.StyleConfig.CanvasWidth > 0 && req.StyleConfig.CanvasHeight > 0)) {
		explicitCanvas = true
	}
	cfg = timeline.NormalizeSubtitleStyleConfig(req.StyleConfig, req.AspectRatio, req.CanvasWidth, req.CanvasHeight)
	return cfg, explicitCanvas, explicitStyle
}

func normalizeSubtitleMode(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return "auto", nil
	case "zh_only", "zh", "monolingual_zh":
		return "zh_only", nil
	case "en_only", "en", "monolingual_en":
		return "en_only", nil
	case "bilingual", "both":
		return "bilingual", nil
	default:
		return "", fmt.Errorf("不支持的字幕模式 %q（仅支持 auto | zh_only | en_only | bilingual）", raw)
	}
}

// isGenuineBilingualSingleTrack distinguishes a true merged bilingual subtitle file
// (dual-line SRT, inline "中文 | English", or overlapping dual-style ASS events) from a
// monolingual Chinese file that merely contains occasional acronyms like "OK", "VIP", or "CEO".
func isGenuineBilingualSingleTrack(orig, zhSplit, enSplit []SubtitleCue) bool {
	if len(zhSplit) == 0 || len(enSplit) == 0 {
		return false
	}
	// 1. Any single cue that cleanly splits into BOTH Chinese and English lines/parts
	for _, c := range orig {
		lines := c.RawLines
		if len(lines) == 0 {
			lines = strings.Split(c.Text, "\n")
		}
		styleLower := strings.ToLower(strings.TrimSpace(c.Style))
		hasZh, hasEn := false, false
		for _, l := range lines {
			l = strings.TrimSpace(l)
			if l == "" {
				continue
			}
			if zInline, eInline := splitBilingualLine(l); zInline != "" && eInline != "" {
				hasZh, hasEn = true, true
				break
			}
			cjkCnt, latinCnt := countScriptRunes(l)
			switch {
			case cjkCnt > 0 && latinCnt == 0:
				hasZh = true
			case latinCnt > 0 && cjkCnt == 0:
				hasEn = true
			case cjkCnt > 0 && latinCnt > 0:
				if strings.Contains(styleLower, "en") && latinCnt >= cjkCnt {
					hasEn = true
				} else if cjkCnt*2 >= latinCnt {
					hasZh = true
				} else {
					hasEn = true
				}
			}
		}
		if hasZh && hasEn {
			return true
		}
	}

	// 2. Overlapping separate cues (e.g., dual-style ASS Dialogue tracks covering the same time spans)
	for _, e := range enSplit {
		for _, z := range zhSplit {
			if e.StartMs < z.EndMs && z.StartMs < e.EndMs {
				return true
			}
		}
	}

	// 3. Multiple genuine multi-word English sentences making up a significant share of the file
	realEnSentences := 0
	for _, e := range enSplit {
		_, latin := countScriptRunes(e.Text)
		if len(strings.Fields(e.Text)) >= 2 && latin >= 6 {
			realEnSentences++
		}
	}
	return realEnSentences >= 2 && float64(len(enSplit))/float64(len(orig)) >= 0.25
}

func detectDominantMonoMode(cues []SubtitleCue) string {
	totalCJK, totalLatin := 0, 0
	for _, c := range cues {
		cjk, lat := countScriptRunes(c.Text)
		totalCJK += cjk
		totalLatin += lat
	}
	if totalCJK == 0 && totalLatin > 0 {
		return "en_only"
	}
	return "zh_only"
}

// ProcessMonolingualSubtitles runs the monolingual subtitle normalization engine
// for pure Chinese ("zh_only") or pure English ("en_only") subtitles:
//   - Parses SRT / ASS / SSA / WebVTT (auto BOM strip & tag cleanup)
//   - By default (EnableAutoLineWrap == false), strictly preserves user's original subtitle text & line breaks
//   - Only when EnableAutoLineWrap == true && MaxCharsPerLine > 0, optionally splits long lines proportionally
//   - Heals overlapping timestamps and stretches <300ms flicker cues to >=400ms without colliding
//   - Optionally strips trailing weak punctuation (。，、,) while preserving emotional marks (？！?!…)
//   - Inspects reading speed (ZhCPS > 7.5 default for zh_only, EnCPS > 24.0 for en_only)
//   - Emits pure SRT, ASS (with free canvas PlayResX/Y & independent Line1/Line2 styles), and Jianying 6.0.1 tracks
func ProcessMonolingualSubtitles(req BilingualAlignRequest) BilingualAlignResult {
	modeReq, modeErr := normalizeSubtitleMode(req.SubtitleMode)
	if modeErr != nil {
		return BilingualAlignResult{OK: false, Error: modeErr.Error(), AnchorMode: "zh"}
	}

	zhSrc := strings.TrimSpace(req.ZhContent)
	enSrc := strings.TrimSpace(req.EnContent)
	mergedSrc := strings.TrimSpace(req.MergedContent)

	var rawSrc, fmtHint, targetMode string
	switch modeReq {
	case "zh_only":
		targetMode = "zh_only"
		if zhSrc != "" {
			rawSrc, fmtHint = zhSrc, req.ZhFormat
		} else if mergedSrc != "" {
			rawSrc, fmtHint = mergedSrc, req.ZhFormat
		} else {
			return BilingualAlignResult{
				OK:           false,
				Error:        "当前指定为纯中文字幕模式 (zh_only)，但未提供有效中文字幕内容",
				ResolvedMode: "zh_only",
				AnchorMode:   "zh",
			}
		}
	case "en_only":
		targetMode = "en_only"
		if enSrc != "" {
			rawSrc, fmtHint = enSrc, req.EnFormat
		} else if mergedSrc != "" {
			rawSrc, fmtHint = mergedSrc, req.EnFormat
		} else {
			return BilingualAlignResult{
				OK:           false,
				Error:        "当前指定为纯英文字幕模式 (en_only)，但未提供有效英文字幕内容",
				ResolvedMode: "en_only",
				AnchorMode:   "en",
			}
		}
	default: // auto / fallback
		if zhSrc != "" {
			targetMode = "zh_only"
			rawSrc, fmtHint = zhSrc, req.ZhFormat
		} else if enSrc != "" {
			targetMode = "en_only"
			rawSrc, fmtHint = enSrc, req.EnFormat
		} else if mergedSrc != "" {
			rawSrc, fmtHint = mergedSrc, req.ZhFormat
		} else {
			return BilingualAlignResult{
				OK:         false,
				Error:      "未解析到任何有效字幕条目，请检查 SRT / ASS / VTT 内容格式",
				AnchorMode: "zh",
			}
		}
	}

	cues, fmtDet, err := ParseSubtitleContent(rawSrc, fmtHint)
	if err != nil {
		return BilingualAlignResult{OK: false, Error: "解析字幕失败: " + err.Error(), ResolvedMode: targetMode, AnchorMode: "zh"}
	}
	if len(cues) == 0 {
		return BilingualAlignResult{
			OK:           false,
			Error:        "未解析到任何有效字幕条目，请检查 SRT / ASS / VTT 内容格式",
			ResolvedMode: targetMode,
			AnchorMode:   "zh",
		}
	}
	if targetMode == "" {
		targetMode = detectDominantMonoMode(cues)
	}
	// If MergedContent was explicitly passed with zh_only or en_only and is genuinely bilingual, extract target language
	if zhSrc == "" && enSrc == "" && mergedSrc != "" {
		zSplit, eSplit, did := SplitBilingualSingleTrack(cues)
		if did && isGenuineBilingualSingleTrack(cues, zSplit, eSplit) {
			if targetMode == "zh_only" && len(zSplit) > 0 {
				cues = zSplit
			} else if targetMode == "en_only" && len(eSplit) > 0 {
				cues = eSplit
			}
		}
	}
	return processMonolingualCues(cues, fmtDet, targetMode, req)
}

type monoWorkingCue struct {
	startMs  int64
	endMs    int64
	text     string
	srcIndex int
}

func processMonolingualCues(rawCues []SubtitleCue, fmtDet string, resolvedMode string, req BilingualAlignRequest) BilingualAlignResult {
	isZh := resolvedMode != "en_only"
	if isZh {
		resolvedMode = "zh_only"
	} else {
		resolvedMode = "en_only"
	}
	anchor := "zh"
	if !isZh {
		anchor = "en"
	}

	if len(rawCues) == 0 {
		return BilingualAlignResult{
			OK:           false,
			Error:        "未解析到任何有效字幕条目，请检查 SRT / ASS / VTT 内容格式",
			ResolvedMode: resolvedMode,
			AnchorMode:   anchor,
		}
	}

	styleCfg, explicitCanvas, explicitStyle := resolveRequestStyleConfig(req)

	// Optional auto line wrapping is STRICTLY opt-in: ONLY enabled when EnableAutoLineWrap == true AND a positive max width is given!
	wrapMaxChars := 0
	if req.EnableAutoLineWrap {
		wrapMaxChars = req.MaxCharsPerLine
		if wrapMaxChars <= 0 {
			wrapMaxChars = req.MaxZhCharsPerLine
		}
	}
	doAutoWrap := req.EnableAutoLineWrap && wrapMaxChars > 0

	maxZhCPS := req.MaxZhCPS
	if maxZhCPS <= 0 {
		maxZhCPS = defaultMonoMaxZhCPS
	}
	maxEnCPS := req.MaxEnCPS
	if maxEnCPS <= 0 {
		maxEnCPS = defaultMonoMaxEnCPS
	}

	// Preserve user's original line breaks by default; flatten only when explicit opt-in reflow is requested
	baseCues := make([]monoWorkingCue, 0, len(rawCues))
	for i, c := range rawCues {
		var txt string
		if doAutoWrap {
			txt = joinMonoCueLines(c, isZh)
		} else {
			txt = preserveMonoCueLines(c)
		}
		if txt == "" {
			continue
		}
		srcIdx := c.Index
		if srcIdx <= 0 {
			srcIdx = i + 1
		}
		st, ed := c.StartMs, c.EndMs
		if st < 0 {
			st = 0
		}
		if ed <= st {
			ed = st + monoTargetMinDurationMs
		}
		baseCues = append(baseCues, monoWorkingCue{
			startMs:  st,
			endMs:    ed,
			text:     txt,
			srcIndex: srcIdx,
		})
	}
	if len(baseCues) == 0 {
		return BilingualAlignResult{
			OK:           false,
			Error:        "未解析到任何有效字幕条目，请检查 SRT / ASS / VTT 内容格式",
			ResolvedMode: resolvedMode,
			AnchorMode:   anchor,
		}
	}

	sort.SliceStable(baseCues, func(i, j int) bool {
		if baseCues[i].startMs != baseCues[j].startMs {
			return baseCues[i].startMs < baseCues[j].startMs
		}
		return baseCues[i].endMs < baseCues[j].endMs
	})

	// Stage 1: Heal overlaps on raw cues
	overlapFixed1 := fixMonoCueOverlaps(baseCues)

	// Stage 2: Strictly preserve user text by default; optionally split long lines ONLY when EnableAutoLineWrap && wrapMaxChars > 0
	working := make([]monoWorkingCue, 0, len(baseCues))
	splitLongCount := 0
	for _, mc := range baseCues {
		txt := mc.text
		if req.StripTrailingPunctuation && !req.StripPunctuation {
			txt = stripTrailingWeakPunctuation(txt)
		}
		if doAutoWrap && len([]rune(txt)) > wrapMaxChars {
			var pieces []string
			if isZh {
				allowTrailingWeak := req.StripTrailingPunctuation && !req.StripPunctuation
				pieces = splitLongZhLine(txt, wrapMaxChars, allowTrailingWeak)
			} else {
				pieces = splitLongEnLine(txt, wrapMaxChars)
			}
			if len(pieces) > 1 {
				splitLongCount++
				subRanges := distributeProportionalTimestamps(mc.startMs, mc.endMs, pieces, isZh)
				for k, piece := range pieces {
					ptxt := strings.TrimSpace(piece)
					if req.StripTrailingPunctuation && !req.StripPunctuation {
						ptxt = stripTrailingWeakPunctuation(ptxt)
					}
					if ptxt == "" {
						continue
					}
					working = append(working, monoWorkingCue{
						startMs:  subRanges[k][0],
						endMs:    subRanges[k][1],
						text:     ptxt,
						srcIndex: mc.srcIndex,
					})
				}
				continue
			}
		}
		working = append(working, monoWorkingCue{
			startMs:  mc.startMs,
			endMs:    mc.endMs,
			text:     txt,
			srcIndex: mc.srcIndex,
		})
	}

	// Stage 3: Post-processing overlap & ultra-short (<300ms -> >=400ms) flicker self-healing without colliding with neighbors
	overlapFixed2 := fixMonoCueOverlaps(working)
	minDurFixed := repairFlickerMinDurations(working, monoFlickerThresholdMs, monoTargetMinDurationMs)
	totalOverlapFixed := overlapFixed1 + overlapFixed2

	// Stage 4: Build clean monolingual items with pure reading-speed (CPS) quality inspection (ZERO missing_translation!)
	items := make([]AlignedBilingualCue, 0, len(working))
	stats := BilingualAlignStats{
		AlignedPairs:          len(working),
		SplitLongLineCount:    splitLongCount,
		OverlapFixedCount:     totalOverlapFixed,
		MinDurationFixedCount: minDurFixed,
	}
	if isZh {
		stats.TotalZhInput = len(rawCues)
	} else {
		stats.TotalEnInput = len(rawCues)
	}

	var confSum, iouSum float64
	for i, mc := range working {
		durSec := float64(mc.endMs-mc.startMs) / 1000.0
		if durSec <= 0.05 {
			durSec = 0.05
		}
		l1Text, l2Text := timeline.SplitDualSubtitleLines(mc.text)
		item := AlignedBilingualCue{
			Index:      i + 1,
			StartMs:    mc.startMs,
			EndMs:      mc.endMs,
			Line1Text:  l1Text,
			Line2Text:  l2Text,
			IoU:        1.0,
			DriftMs:    0,
			Confidence: 1.0,
		}
		if isZh {
			item.ZhText = mc.text
			item.ZhSourceIndices = []int{mc.srcIndex}
			item.MatchKind = "monolingual_zh"
			item.ZhCPS = round2(float64(countReadableZhChars(mc.text)) / durSec)
			if item.ZhCPS > maxZhCPS {
				item.NeedsReview = true
				item.ReviewReasons = []string{"cps_too_fast"}
			}
		} else {
			item.EnText = mc.text
			item.EnSourceIndices = []int{mc.srcIndex}
			item.MatchKind = "monolingual_en"
			item.EnCPS = round2(float64(countReadableEnChars(mc.text)) / durSec)
			if item.EnCPS > maxEnCPS {
				item.NeedsReview = true
				item.ReviewReasons = []string{"cps_too_fast"}
			}
		}
		if item.NeedsReview {
			stats.NeedsReviewCount++
		}
		confSum += item.Confidence
		iouSum += item.IoU
		items = append(items, item)
	}
	if len(items) > 0 {
		stats.AvgConfidence = round3(confSum / float64(len(items)))
		stats.AvgIoU = round3(iouSum / float64(len(items)))
	}

	// Stage 5: Render pure single-language SRT, styled ASS, & Jianying 6.0.1 track output
	var zhSRT, enSRT, biSRT, detZhFmt, detEnFmt string
	if isZh {
		zhSRT = renderAlignedSRT(items, "zh", req.StripPunctuation)
		enSRT = ""
		biSRT = zhSRT // backward-compatible main output field
		detZhFmt = fmtDet
	} else {
		enSRT = renderAlignedSRT(items, "en", req.StripPunctuation)
		zhSRT = ""
		biSRT = enSRT // backward-compatible main output field
		detEnFmt = fmtDet
	}
	assContent := RenderAlignedASS(items, resolvedMode, styleCfg, req.StripPunctuation, doAutoWrap)
	jyTracks := buildJianyingTracksForMode(items, resolvedMode, req.StripPunctuation, styleCfg)

	return BilingualAlignResult{
		OK:                        true,
		ResolvedMode:              resolvedMode,
		AnchorMode:                anchor,
		AspectRatio:               styleCfg.AspectRatio,
		ResolvedWidth:             styleCfg.CanvasWidth,
		ResolvedHeight:            styleCfg.CanvasHeight,
		StyleConfig:               styleCfg,
		DetectedZhFormat:          detZhFmt,
		DetectedEnFormat:          detEnFmt,
		SplitFromSingleFile:       false,
		CalibrationMode:           "none",
		EstimatedOffsetMs:         0,
		Items:                     items,
		Stats:                     stats,
		BilingualSRT:              biSRT,
		ZhSRT:                     zhSRT,
		EnSRT:                     enSRT,
		ASSContent:                assContent,
		JianyingTracks:            jyTracks,
		appliedStripPunct:         req.StripPunctuation,
		appliedStripTrailingPunct: req.StripTrailingPunctuation,
		explicitCanvas:            explicitCanvas,
		explicitStyle:             explicitStyle,
	}
}

func preserveMonoCueLines(c SubtitleCue) string {
	lines := c.RawLines
	if len(lines) == 0 {
		lines = strings.Split(c.Text, "\n")
	}
	cleaned := make([]string, 0, len(lines))
	for _, l := range lines {
		cl := strings.TrimSpace(reWhitespaceRun.ReplaceAllString(l, " "))
		if cl != "" {
			cleaned = append(cleaned, cl)
		}
	}
	return strings.Join(cleaned, "\n")
}

func preserveLineBreaks(text string) string {
	norm := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		cl := strings.TrimSpace(reWhitespaceRun.ReplaceAllString(l, " "))
		if cl != "" {
			out = append(out, cl)
		}
	}
	return strings.Join(out, "\n")
}

func splitLongEnLine(text string, maxChars int) []string {
	clean := strings.TrimSpace(text)
	if clean == "" || maxChars <= 0 || len([]rune(clean)) <= maxChars {
		if clean == "" {
			return nil
		}
		return []string{clean}
	}
	words := strings.Fields(clean)
	if len(words) <= 1 {
		return []string{clean}
	}
	var pieces []string
	var cur strings.Builder
	for _, w := range words {
		if cur.Len() == 0 {
			cur.WriteString(w)
			continue
		}
		if len([]rune(cur.String()))+1+len([]rune(w)) <= maxChars {
			cur.WriteByte(' ')
			cur.WriteString(w)
		} else {
			pieces = append(pieces, cur.String())
			cur.Reset()
			cur.WriteString(w)
		}
	}
	if cur.Len() > 0 {
		pieces = append(pieces, cur.String())
	}
	return pieces
}

func joinMonoCueLines(c SubtitleCue, isZh bool) string {
	lines := c.RawLines
	if len(lines) == 0 {
		lines = strings.Split(c.Text, "\n")
	}
	var cleaned []string
	for _, l := range lines {
		cl := strings.TrimSpace(reWhitespaceRun.ReplaceAllString(l, " "))
		if cl != "" {
			cleaned = append(cleaned, cl)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	if !isZh || len(cleaned) == 1 {
		return strings.Join(cleaned, " ")
	}
	var b strings.Builder
	for i, part := range cleaned {
		if i > 0 {
			prevRunes := []rune(cleaned[i-1])
			last := prevRunes[len(prevRunes)-1]
			if !isStrongZhPunct(last) && !isPauseZhPunct(last) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(part)
	}
	return strings.TrimSpace(b.String())
}

// fixMonoCueOverlaps resolves any case where cues[i].startMs < cues[i-1].endMs while preserving
// each cue's voice-onset attack time whenever the predecessor retains >= 400ms duration.
func fixMonoCueOverlaps(cues []monoWorkingCue) int {
	fixed := 0
	for i := 1; i < len(cues); i++ {
		if cues[i].startMs < cues[i-1].endMs {
			fixed++
			if cues[i].startMs >= cues[i-1].startMs+monoTargetMinDurationMs {
				// Cleanest fix: trim lingering tail of previous cue to exact onset of next cue
				cues[i-1].endMs = cues[i].startMs
			} else {
				// Near-simultaneous start overlap: split span cleanly without crushing predecessor
				desiredSeam := maxInt64(cues[i].startMs, cues[i-1].startMs+monoTargetMinDurationMs)
				if desiredSeam <= cues[i].endMs-monoTargetMinDurationMs {
					cues[i-1].endMs = desiredSeam
					cues[i].startMs = desiredSeam
				} else if cues[i].endMs > cues[i-1].startMs+200 {
					mid := (cues[i-1].startMs + cues[i].endMs) / 2
					cues[i-1].endMs = mid
					cues[i].startMs = mid
				} else {
					if cues[i-1].endMs < cues[i-1].startMs+monoTargetMinDurationMs {
						cues[i-1].endMs = cues[i-1].startMs + monoTargetMinDurationMs
					}
					cues[i].startMs = cues[i-1].endMs
					if cues[i].endMs <= cues[i].startMs {
						cues[i].endMs = cues[i].startMs + monoTargetMinDurationMs
					}
				}
			}
		}
		if cues[i].endMs <= cues[i].startMs {
			cues[i].endMs = cues[i].startMs + monoTargetMinDurationMs
		}
	}
	return fixed
}

// repairFlickerMinDurations stretches cues shorter than flickerThreshMs (300ms) up to targetMinMs (400ms)
// without ever overlapping the following or preceding cue.
func repairFlickerMinDurations(cues []monoWorkingCue, flickerThreshMs, targetMinMs int64) int {
	fixed := 0
	for i := range cues {
		origDur := cues[i].endMs - cues[i].startMs
		if origDur >= flickerThreshMs {
			continue
		}
		desiredEnd := cues[i].startMs + targetMinMs
		if i == len(cues)-1 {
			cues[i].endMs = desiredEnd
		} else {
			nextStart := cues[i+1].startMs
			if desiredEnd <= nextStart {
				cues[i].endMs = desiredEnd
			} else {
				if nextStart > cues[i].endMs {
					cues[i].endMs = nextStart
				}
				// If still below targetMinMs, gently borrow from preceding silence gap without overlapping cues[i-1]
				if curDur := cues[i].endMs - cues[i].startMs; curDur < targetMinMs {
					prevEnd := int64(0)
					if i > 0 {
						prevEnd = cues[i-1].endMs
					}
					availBefore := cues[i].startMs - prevEnd
					if availBefore > 0 {
						shift := minInt64(targetMinMs-curDur, availBefore)
						cues[i].startMs -= shift
					}
				}
			}
		}
		if cues[i].endMs-cues[i].startMs > origDur {
			fixed++
		}
	}
	return fixed
}

// splitLongZhLine breaks a long Chinese subtitle into balanced lines each <= maxChars runes,
// strongly preferring natural Chinese punctuation boundaries ([，。！？；：、]) and respecting
// CJK kinsoku rules and intact ASCII/decimal tokens.
// When allowStripTrailingWeak is true, a piece of maxChars readable runes plus one trailing
// weak punctuation rune (。，、,；;) is allowed because that trailing punctuation will be stripped.
func splitLongZhLine(text string, maxChars int, allowStripTrailingWeak bool) []string {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return nil
	}
	if maxChars <= 0 {
		return []string{clean}
	}
	runes := []rune(clean)
	n := len(runes)
	if n <= maxChars {
		return []string{clean}
	}

	minChunks := (n + maxChars - 1) / maxChars
	idealLen := float64(n) / float64(minChunks)

	const inf = 1e18
	dp := make([]float64, n+1)
	prev := make([]int, n+1)
	for i := 1; i <= n; i++ {
		dp[i] = inf
		prev[i] = -1
	}

	for i := 0; i < n; i++ {
		if dp[i] >= inf {
			continue
		}
		if unicode.IsSpace(runes[i]) {
			if dp[i] < dp[i+1] {
				dp[i+1] = dp[i]
				prev[i+1] = i
			}
			continue
		}
		maxSpan := maxChars
		if allowStripTrailingWeak {
			maxSpan = maxChars + 1
		}
		maxJ := alignMinInt(n, i+maxSpan)
		for j := i + 1; j <= maxJ; j++ {
			end := j
			for end > i && unicode.IsSpace(runes[end-1]) {
				end--
			}
			segLen := end - i
			if segLen <= 0 {
				continue
			}
			if segLen > maxChars {
				// Only permit maxChars+1 when the final rune is weak punctuation that will be stripped
				if !allowStripTrailingWeak || segLen != maxChars+1 || !isWeakStripPunct(runes[end-1]) {
					continue
				}
			}

			boundCost := 0.0
			if j < n {
				nextIdx := j
				for nextIdx < n && unicode.IsSpace(runes[nextIdx]) {
					nextIdx++
				}
				if nextIdx < n && isLeadingForbiddenPunct(runes[nextIdx]) {
					boundCost += 10000.0
				}
				if isTrailingForbiddenPunct(runes[end-1]) {
					boundCost += 250.0
				}
				if isInsideToken(runes, j) {
					boundCost += 1000.0
				}
				if unicode.IsSpace(runes[j-1]) || unicode.IsSpace(runes[j]) {
					if isStrongZhPunct(runes[end-1]) {
						boundCost += 0.0
					} else if isPauseZhPunct(runes[end-1]) {
						boundCost += 5.0
					} else {
						boundCost += 15.0
					}
				} else {
					boundCost += zhBoundaryPenalty(runes, i, end)
				}
			}

			shortPen := 0.0
			if maxChars >= 6 {
				if segLen < 3 {
					shortPen = 500.0
				} else if segLen < 5 {
					shortPen = 40.0
				}
			}

			dev := float64(segLen) - idealLen
			balanceCost := dev * dev * 0.8
			stepCost := 30.0 + boundCost + shortPen + balanceCost

			if dp[i]+stepCost < dp[j] {
				dp[j] = dp[i] + stepCost
				prev[j] = i
			}
		}
	}

	if prev[n] < 0 {
		var out []string
		for pos := 0; pos < n; pos += maxChars {
			e := alignMinInt(n, pos+maxChars)
			if s := strings.TrimSpace(string(runes[pos:e])); s != "" {
				out = append(out, s)
			}
		}
		return out
	}

	var rev []string
	for cur := n; cur > 0; {
		p := prev[cur]
		if p < 0 {
			break
		}
		if s := strings.TrimSpace(string(runes[p:cur])); s != "" {
			rev = append(rev, s)
		}
		cur = p
	}
	for l, r := 0, len(rev)-1; l < r; l, r = l+1, r-1 {
		rev[l], rev[r] = rev[r], rev[l]
	}
	return rev
}

func zhBoundaryPenalty(runes []rune, start, end int) float64 {
	if end <= start {
		return 160.0
	}
	last := runes[end-1]
	if isStrongZhPunct(last) {
		return 0.0
	}
	if isPauseZhPunct(last) {
		return 5.0
	}
	if isClosingQuoteOrBracket(last) && end-2 >= start {
		if isStrongZhPunct(runes[end-2]) {
			return 0.0
		}
		if isPauseZhPunct(runes[end-2]) {
			return 5.0
		}
		return 25.0
	}
	return 160.0
}

func isStrongZhPunct(r rune) bool {
	switch r {
	case '。', '！', '？', '；', '!', '?', ';':
		return true
	}
	return false
}

func isPauseZhPunct(r rune) bool {
	switch r {
	case '，', '、', '：', ',', ':', '—', '…':
		return true
	}
	return false
}

func isWeakStripPunct(r rune) bool {
	switch r {
	case '。', '，', '、', ',', '；', ';':
		return true
	}
	return false
}

func isClosingQuoteOrBracket(r rune) bool {
	switch r {
	case '”', '’', '）', '】', '》', '」', '』', ')', ']', '>':
		return true
	}
	return false
}

func isLeadingForbiddenPunct(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '；', '：', '、', ',', '.', '!', '?', ';', ':',
		'”', '’', '）', '】', '》', '」', '』', ')', ']', '>', '…', '—', '%', '％':
		return true
	}
	return false
}

func isTrailingForbiddenPunct(r rune) bool {
	switch r {
	case '“', '‘', '（', '【', '《', '「', '『', '(', '[', '<':
		return true
	}
	return false
}

func isInsideToken(runes []rune, pos int) bool {
	if pos <= 0 || pos >= len(runes) {
		return false
	}
	prevR, curR := runes[pos-1], runes[pos]
	if isLatinOrDigit(prevR) && isLatinOrDigit(curR) {
		return true
	}
	if (prevR == '.' || prevR == '．') && unicode.IsDigit(curR) && pos >= 2 && unicode.IsDigit(runes[pos-2]) {
		return true
	}
	if unicode.IsDigit(prevR) && (curR == '.' || curR == '．') && pos+1 < len(runes) && unicode.IsDigit(runes[pos+1]) {
		return true
	}
	if unicode.IsDigit(prevR) && (curR == '%' || curR == '％') {
		return true
	}
	return false
}

// distributeProportionalTimestamps linearly partitions [startMs, endMs] across pieces
// according to each piece's readable character count with seamless zero-gap boundaries.
func distributeProportionalTimestamps(startMs, endMs int64, pieces []string, isZh bool) [][2]int64 {
	m := len(pieces)
	out := make([][2]int64, m)
	if m == 0 {
		return out
	}
	if m == 1 {
		out[0] = [2]int64{startMs, endMs}
		return out
	}

	weights := make([]int, m)
	totalW := 0
	for k, p := range pieces {
		w := 0
		if isZh {
			w = countReadableZhChars(p)
		} else {
			w = countReadableEnChars(p)
		}
		if w <= 0 {
			w = len([]rune(strings.TrimSpace(p)))
		}
		if w <= 0 {
			w = 1
		}
		weights[k] = w
		totalW += w
	}

	totalDur := endMs - startMs
	if totalDur < int64(m) {
		totalDur = int64(m)
		endMs = startMs + totalDur
	}

	accW := 0
	cursor := startMs
	for k := 0; k < m; k++ {
		pStart := cursor
		accW += weights[k]
		var pEnd int64
		if k == m-1 {
			pEnd = endMs
		} else {
			pEnd = startMs + int64(math.Round(float64(totalDur)*float64(accW)/float64(totalW)))
			minEnd := pStart + 1
			maxEnd := endMs - int64(m-1-k)
			if pEnd < minEnd {
				pEnd = minEnd
			}
			if pEnd > maxEnd {
				pEnd = maxEnd
			}
		}
		out[k] = [2]int64{pStart, pEnd}
		cursor = pEnd
	}
	return out
}

// stripTrailingWeakPunctuation removes trailing weak punctuation (。，、,; and single ASCII .)
// at the end of each line while preserving expressive punctuation (？！?!… and ...).
func stripTrailingWeakPunctuation(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		runes := []rune(trimmed)
	trimLoop:
		for len(runes) > 0 {
			last := runes[len(runes)-1]
			switch last {
			case '。', '，', '、', ',', '；', ';':
				runes = runes[:len(runes)-1]
				for len(runes) > 0 && unicode.IsSpace(runes[len(runes)-1]) {
					runes = runes[:len(runes)-1]
				}
			case '.':
				// Preserve ellipsis ("...") while stripping single trailing period
				if len(runes) >= 2 && runes[len(runes)-2] == '.' {
					break trimLoop
				}
				runes = runes[:len(runes)-1]
				for len(runes) > 0 && unicode.IsSpace(runes[len(runes)-1]) {
					runes = runes[:len(runes)-1]
				}
			default:
				break trimLoop
			}
		}
		cleaned := strings.TrimSpace(string(runes))
		if cleaned == "" {
			cleaned = trimmed
		}
		out = append(out, cleaned)
	}
	return strings.Join(out, "\n")
}

// AlignBilingualSubtitles runs seamless auto-detected or explicit monolingual (zh_only / en_only)
// normalization OR full bilingual multi-format parsing, global/segmented drift calibration,
// IoU overlap + many-to-one merge / one-to-many split alignment, confidence & CPS quality checks,
// and exports bilingual/zh/en SRT plus Jianying 6.0.1 subtitle tracks!
func AlignBilingualSubtitles(req BilingualAlignRequest) BilingualAlignResult {
	anchor := strings.ToLower(strings.TrimSpace(req.AnchorMode))
	if anchor == "" {
		anchor = "zh"
	}
	if anchor != "zh" && anchor != "en" && anchor != "union" {
		return BilingualAlignResult{
			OK:         false,
			Error:      fmt.Sprintf("不支持的时间轴基准模式 %q（仅支持 zh | en | union）", req.AnchorMode),
			AnchorMode: anchor,
		}
	}

	modeReq, modeErr := normalizeSubtitleMode(req.SubtitleMode)
	if modeErr != nil {
		return BilingualAlignResult{
			OK:         false,
			Error:      modeErr.Error(),
			AnchorMode: anchor,
		}
	}

	// Explicit monolingual mode immediately routes to ProcessMonolingualSubtitles
	if modeReq == "zh_only" || modeReq == "en_only" {
		reqCopy := req
		reqCopy.SubtitleMode = modeReq
		return ProcessMonolingualSubtitles(reqCopy)
	}

	maxDrift := req.MaxSearchDriftMs
	if maxDrift <= 0 {
		maxDrift = 5000
	}
	maxZhCPS := req.MaxZhCPS
	if maxZhCPS <= 0 {
		maxZhCPS = 16.0
	}
	maxEnCPS := req.MaxEnCPS
	if maxEnCPS <= 0 {
		maxEnCPS = 24.0
	}
	minConf := req.MinConfidence
	if minConf <= 0 {
		minConf = 0.65
	}

	var zhCues, enCues []SubtitleCue
	var zhFmt, enFmt string
	var splitFromSingle bool
	var err error

	mergedSrc := strings.TrimSpace(req.MergedContent)
	zhSrc := strings.TrimSpace(req.ZhContent)
	enSrc := strings.TrimSpace(req.EnContent)

	if mergedSrc != "" {
		allCues, fmtDet, pErr := ParseSubtitleContent(mergedSrc, req.ZhFormat)
		if pErr != nil {
			return BilingualAlignResult{OK: false, Error: "解析双语合并字幕失败: " + pErr.Error(), AnchorMode: anchor}
		}
		if len(allCues) == 0 {
			return BilingualAlignResult{
				OK:         false,
				Error:      "未解析到任何有效字幕条目，请检查 SRT / ASS / VTT 内容格式",
				AnchorMode: anchor,
			}
		}
		zSplit, eSplit, did := SplitBilingualSingleTrack(allCues)
		if did && isGenuineBilingualSingleTrack(allCues, zSplit, eSplit) {
			zhFmt, enFmt = fmtDet, fmtDet
			zhCues, enCues = zSplit, eSplit
			splitFromSingle = true
		} else if modeReq == "auto" {
			return processMonolingualCues(allCues, fmtDet, detectDominantMonoMode(allCues), req)
		} else {
			zhFmt, enFmt = fmtDet, fmtDet
			zhCues, enCues, splitFromSingle = zSplit, eSplit, did
		}
	} else {
		if zhSrc != "" {
			zhCues, zhFmt, err = ParseSubtitleContent(zhSrc, req.ZhFormat)
			if err != nil {
				return BilingualAlignResult{OK: false, Error: "解析中文字幕失败: " + err.Error(), AnchorMode: anchor}
			}
		}
		if enSrc != "" {
			enCues, enFmt, err = ParseSubtitleContent(enSrc, req.EnFormat)
			if err != nil {
				return BilingualAlignResult{OK: false, Error: "解析英文字幕失败: " + err.Error(), AnchorMode: anchor}
			}
		}
		// Auto-detect merged bilingual single file vs pure monolingual file passed into ZhContent alone (or EnContent alone)
		if len(zhCues) > 0 && len(enCues) == 0 {
			zSplit, eSplit, did := SplitBilingualSingleTrack(zhCues)
			if did && isGenuineBilingualSingleTrack(zhCues, zSplit, eSplit) {
				zhCues, enCues = zSplit, eSplit
				enFmt = zhFmt
				splitFromSingle = true
			} else if modeReq == "auto" {
				return processMonolingualCues(zhCues, zhFmt, "zh_only", req)
			}
		} else if len(enCues) > 0 && len(zhCues) == 0 {
			zSplit, eSplit, did := SplitBilingualSingleTrack(enCues)
			if did && isGenuineBilingualSingleTrack(enCues, zSplit, eSplit) {
				zhCues, enCues = zSplit, eSplit
				zhFmt = enFmt
				splitFromSingle = true
			} else if modeReq == "auto" {
				return processMonolingualCues(enCues, enFmt, "en_only", req)
			}
		}
	}

	if len(zhCues) == 0 && len(enCues) == 0 {
		return BilingualAlignResult{
			OK:         false,
			Error:      "未解析到任何有效字幕条目，请检查 SRT / ASS / VTT 内容格式",
			AnchorMode: anchor,
		}
	}

	// Step 1: Global & Segmented Drift Calibration (applied to EN timestamps relative to ZH)
	calibrationMode := "none"
	var globalOffsetMs int64
	var segDrifts []DriftSegment

	enAdj := make([]SubtitleCue, len(enCues))
	copy(enAdj, enCues)

	if len(zhCues) > 0 && len(enCues) > 0 {
		if req.ManualOffsetMs != nil {
			calibrationMode = "manual"
			globalOffsetMs = *req.ManualOffsetMs
			applyUniformOffset(enAdj, globalOffsetMs)
		} else if !req.DisableAutoCalibrate && !splitFromSingle {
			calibrationMode = "auto"
			globalOffsetMs = estimateGlobalDriftOffset(zhCues, enCues, maxDrift)
			if !req.DisableSegmentDrift && len(enCues) >= 8 {
				segDrifts = calibrateSegmentedDrift(zhCues, enAdj, globalOffsetMs, maxDrift)
			}
			if len(segDrifts) == 0 {
				applyUniformOffset(enAdj, globalOffsetMs)
			}
		}
	}

	// Step 2: Time-Axis IoU + Many-to-One Merge / One-to-Many Smart Split Alignment
	items := alignCueTracks(zhCues, enAdj, anchor, req.SplitLongCues, maxZhCPS, maxEnCPS, minConf)

	// Optional trailing weak punctuation cleanup & flicker min-duration healing in bilingual mode when requested
	minDurFixed := 0
	if req.FixOverlapAndMinDuration && len(items) > 0 {
		work := make([]monoWorkingCue, len(items))
		for i, it := range items {
			work[i] = monoWorkingCue{startMs: it.StartMs, endMs: it.EndMs}
		}
		fixMonoCueOverlaps(work)
		minDurFixed = repairFlickerMinDurations(work, monoFlickerThresholdMs, monoTargetMinDurationMs)
		for i := range items {
			items[i].StartMs = work[i].startMs
			items[i].EndMs = work[i].endMs
		}
	}
	if req.StripTrailingPunctuation && !req.StripPunctuation {
		for i := range items {
			if items[i].ZhText != "" {
				items[i].ZhText = stripTrailingWeakPunctuation(items[i].ZhText)
			}
			if items[i].EnText != "" {
				items[i].EnText = stripTrailingWeakPunctuation(items[i].EnText)
			}
		}
	}

	// Step 3: Ensure monotonically non-overlapping output timestamps & compute summary stats
	stats := BilingualAlignStats{
		TotalZhInput:          len(zhCues),
		TotalEnInput:          len(enCues),
		AlignedPairs:          len(items),
		MinDurationFixedCount: minDurFixed,
	}
	var confSum, iouSum float64
	for i := range items {
		items[i].Index = i + 1
		if items[i].ZhText != "" && items[i].EnText != "" {
			stats.MatchedBothCount++
		} else {
			stats.MissingTranslationCount++
		}
		if items[i].MatchKind == "many_to_one" {
			stats.MergedManyToOneCount++
		}
		if items[i].MatchKind == "one_to_many" {
			stats.SplitOneToManyCount++
		}
		if items[i].NeedsReview {
			stats.NeedsReviewCount++
		}
		confSum += items[i].Confidence
		iouSum += items[i].IoU
	}
	if len(items) > 0 {
		stats.AvgConfidence = round3(confSum / float64(len(items)))
		stats.AvgIoU = round3(iouSum / float64(len(items)))
	}

	// Step 4: Render Bilingual SRT, Zh SRT, En SRT, styled ASS, and Jianying 6.0.1 Tracks
	styleCfg, explicitCanvas, explicitStyle := resolveRequestStyleConfig(req)
	for i := range items {
		items[i].Line1Text = items[i].ZhText
		items[i].Line2Text = items[i].EnText
	}
	bilingualSRT := renderAlignedSRT(items, "both", req.StripPunctuation)
	zhSRT := renderAlignedSRT(items, "zh", req.StripPunctuation)
	enSRT := renderAlignedSRT(items, "en", req.StripPunctuation)
	assContent := RenderAlignedASS(items, "bilingual", styleCfg, req.StripPunctuation, req.EnableAutoLineWrap && (req.MaxCharsPerLine > 0 || req.MaxZhCharsPerLine > 0))
	jyTracks := buildJianyingTracksForMode(items, "bilingual", req.StripPunctuation, styleCfg)

	return BilingualAlignResult{
		OK:                        true,
		ResolvedMode:              "bilingual",
		AnchorMode:                anchor,
		AspectRatio:               styleCfg.AspectRatio,
		ResolvedWidth:             styleCfg.CanvasWidth,
		ResolvedHeight:            styleCfg.CanvasHeight,
		StyleConfig:               styleCfg,
		DetectedZhFormat:          zhFmt,
		DetectedEnFormat:          enFmt,
		SplitFromSingleFile:       splitFromSingle,
		CalibrationMode:           calibrationMode,
		EstimatedOffsetMs:         globalOffsetMs,
		SegmentDrifts:             segDrifts,
		Items:                     items,
		Stats:                     stats,
		BilingualSRT:              bilingualSRT,
		ZhSRT:                     zhSRT,
		EnSRT:                     enSRT,
		ASSContent:                assContent,
		JianyingTracks:            jyTracks,
		appliedStripPunct:         req.StripPunctuation,
		appliedStripTrailingPunct: req.StripTrailingPunctuation,
		explicitCanvas:            explicitCanvas,
		explicitStyle:             explicitStyle,
	}
}

// estimateGlobalDriftOffset performs coarse-to-fine time-anchor cross-correlation search over [-maxDrift, +maxDrift]
// to find the optimal shift (in ms) added to EN timestamps so EN maximally aligns with ZH.
func estimateGlobalDriftOffset(zh, en []SubtitleCue, maxDrift int64) int64 {
	if len(zh) == 0 || len(en) == 0 || maxDrift <= 0 {
		return 0
	}
	baseScore := scoreTrackAlignment(zh, en, 0)

	// Coarse grid search (step 100ms)
	const coarseStep int64 = 100
	type candScore struct {
		offset int64
		score  float64
	}
	var coarse []candScore
	for off := -maxDrift; off <= maxDrift; off += coarseStep {
		sc := scoreTrackAlignment(zh, en, off)
		coarse = append(coarse, candScore{offset: off, score: sc})
	}
	sort.Slice(coarse, func(i, j int) bool {
		if coarse[i].score != coarse[j].score {
			return coarse[i].score > coarse[j].score
		}
		return absInt64(coarse[i].offset) < absInt64(coarse[j].offset)
	})

	// Fine search (step 10ms) around top-3 coarse peaks
	bestOffset := int64(0)
	bestScore := baseScore
	topK := 3
	if len(coarse) < topK {
		topK = len(coarse)
	}
	seen := make(map[int64]bool)
	for k := 0; k < topK; k++ {
		center := coarse[k].offset
		for off := center - 120; off <= center+120; off += 10 {
			if off < -maxDrift || off > maxDrift || seen[off] {
				continue
			}
			seen[off] = true
			sc := scoreTrackAlignment(zh, en, off)
			// Tiny regularization against unnecessary shift when scores tie
			adjScore := sc - float64(absInt64(off))*1e-7
			bestAdj := bestScore - float64(absInt64(bestOffset))*1e-7
			if adjScore > bestAdj {
				bestScore = sc
				bestOffset = off
			}
		}
	}

	// Only accept non-zero shift if it yields meaningful alignment gain (>= 5% over 0ms or baseScore near zero)
	if absInt64(bestOffset) < 20 {
		return 0
	}
	if baseScore > 0 && bestScore < baseScore*1.05 {
		return 0
	}
	return bestOffset
}

func scoreTrackAlignment(zh, en []SubtitleCue, offsetMs int64) float64 {
	var total float64
	jStart := 0
	for _, z := range zh {
		for jStart < len(en) && en[jStart].EndMs+offsetMs < z.StartMs-500 {
			jStart++
		}
		bestPair := 0.0
		for j := jStart; j < len(en); j++ {
			eStart := en[j].StartMs + offsetMs
			eEnd := en[j].EndMs + offsetMs
			if eStart > z.EndMs+500 {
				break
			}
			iou := computeTimeIoU(z.StartMs, z.EndMs, eStart, eEnd)
			// Start-anchor Gaussian proximity bonus sharpens the correlation peak
			startDiff := float64(absInt64(z.StartMs - eStart))
			anchorBonus := 0.25 * math.Exp(-(startDiff*startDiff)/(2.0*250.0*250.0))
			pairScore := iou + anchorBonus
			if pairScore > bestPair {
				bestPair = pairScore
			}
		}
		total += bestPair
	}
	return total
}

// calibrateSegmentedDrift detects piecewise drift shifts across long subtitle files (e.g. ad cuts or NTSC/PAL drift).
// If distinct segments exhibit >= 180ms different optimal offsets with clear IoU improvement, applies piecewise offsets cleanly.
func calibrateSegmentedDrift(zh, enAdj []SubtitleCue, globalOffset, maxDrift int64) []DriftSegment {
	n := len(enAdj)
	if n < 8 || len(zh) < 8 {
		return nil
	}
	spanMs := enAdj[n-1].EndMs - enAdj[0].StartMs
	if spanMs < 20_000 {
		return nil
	}

	segCount := n / 6
	if segCount < 2 {
		segCount = 2
	}
	if segCount > 8 {
		segCount = 8
	}
	chunkSize := (n + segCount - 1) / segCount

	type segProposal struct {
		idx      int
		from     int
		to       int
		offsetMs int64
		gain     float64
	}
	var props []segProposal
	minOff := int64(math.MaxInt64)
	maxOff := int64(math.MinInt64)

	for s := 0; s < segCount; s++ {
		from := s * chunkSize
		if from >= n {
			break
		}
		to := from + chunkSize
		if to > n {
			to = n
		}
		subEn := enAdj[from:to]
		// Search around globalOffset within ±min(2500, maxDrift)
		localRadius := int64(2500)
		if maxDrift < localRadius {
			localRadius = maxDrift
		}
		bestOff := globalOffset
		baseLocal := scoreTrackAlignment(zh, subEn, globalOffset)
		bestLocal := baseLocal

		for off := globalOffset - localRadius; off <= globalOffset+localRadius; off += 50 {
			sc := scoreTrackAlignment(zh, subEn, off)
			if sc > bestLocal {
				bestLocal = sc
				bestOff = off
			}
		}
		for off := bestOff - 60; off <= bestOff+60; off += 10 {
			sc := scoreTrackAlignment(zh, subEn, off)
			if sc > bestLocal {
				bestLocal = sc
				bestOff = off
			}
		}
		gain := 0.0
		if baseLocal > 0 {
			gain = (bestLocal - baseLocal) / baseLocal
		} else if bestLocal > 0.3 {
			gain = 1.0
		}
		if gain < 0.08 {
			bestOff = globalOffset
		}
		if bestOff < minOff {
			minOff = bestOff
		}
		if bestOff > maxOff {
			maxOff = bestOff
		}
		props = append(props, segProposal{idx: s, from: from, to: to, offsetMs: bestOff, gain: gain})
	}

	// Only activate segmented drift when segments genuinely diverge by >= 180ms
	if maxOff-minOff < 180 {
		return nil
	}

	var result []DriftSegment
	for _, p := range props {
		for k := p.from; k < p.to; k++ {
			enAdj[k].StartMs += p.offsetMs
			enAdj[k].EndMs += p.offsetMs
			if enAdj[k].StartMs < 0 {
				dur := enAdj[k].EndMs - enAdj[k].StartMs
				enAdj[k].StartMs = 0
				if dur < 100 {
					dur = 100
				}
				enAdj[k].EndMs = dur
			}
		}
		result = append(result, DriftSegment{
			SegmentIndex: p.idx + 1,
			StartMs:      enAdj[p.from].StartMs,
			EndMs:        enAdj[p.to-1].EndMs,
			OffsetMs:     p.offsetMs,
			CueCount:     p.to - p.from,
		})
	}
	return result
}

func applyUniformOffset(cues []SubtitleCue, offsetMs int64) {
	if offsetMs == 0 {
		return
	}
	for i := range cues {
		dur := cues[i].EndMs - cues[i].StartMs
		cues[i].StartMs += offsetMs
		cues[i].EndMs += offsetMs
		if cues[i].StartMs < 0 {
			cues[i].StartMs = 0
			cues[i].EndMs = dur
		}
	}
}

func alignCueTracks(zh, en []SubtitleCue, anchorMode string, splitLong bool, maxZhCPS, maxEnCPS, minConf float64) []AlignedBilingualCue {
	nZh, nEn := len(zh), len(en)
	if nZh == 0 {
		out := make([]AlignedBilingualCue, 0, nEn)
		for j, e := range en {
			out = append(out, buildSingleLangCue(e, false, j+1, maxZhCPS, maxEnCPS))
		}
		return out
	}
	if nEn == 0 {
		out := make([]AlignedBilingualCue, 0, nZh)
		for i, z := range zh {
			out = append(out, buildSingleLangCue(z, true, i+1, maxZhCPS, maxEnCPS))
		}
		return out
	}

	// Build primary assignment links using IoU + directional coverage + near-center fallback
	// zhToEn[i] = EN indices whose best matching ZH is i
	// enToZh[j] = ZH indices whose best matching EN is j
	bestZhForEn := make([]int, nEn)
	bestZhScoreForEn := make([]float64, nEn)
	for j := range bestZhForEn {
		bestZhForEn[j] = -1
	}
	bestEnForZh := make([]int, nZh)
	bestEnScoreForZh := make([]float64, nZh)
	for i := range bestEnForZh {
		bestEnForZh[i] = -1
	}

	for i, z := range zh {
		for j, e := range en {
			if e.EndMs < z.StartMs-600 || e.StartMs > z.EndMs+600 {
				continue
			}
			iou, covZ, covE, centerDiff := pairMetrics(z.StartMs, z.EndMs, e.StartMs, e.EndMs)
			if iou < 0.08 && covZ < 0.30 && covE < 0.30 && centerDiff > 450 {
				continue
			}
			// Score for assigning EN j to ZH i favors EN coverage + IoU
			scoreEtoZ := iou*0.6 + covE*0.35 + centerScore(centerDiff)*0.05
			if scoreEtoZ > bestZhScoreForEn[j] {
				bestZhScoreForEn[j] = scoreEtoZ
				bestZhForEn[j] = i
			}
			// Score for assigning ZH i to EN j favors ZH coverage + IoU
			scoreZtoE := iou*0.6 + covZ*0.35 + centerScore(centerDiff)*0.05
			if scoreZtoE > bestEnScoreForZh[i] {
				bestEnScoreForZh[i] = scoreZtoE
				bestEnForZh[i] = j
			}
		}
	}

	// Build connected components via Union-Find on bipartite graph (0..nZh-1 for ZH, nZh..nZh+nEn-1 for EN)
	// Only add edges that are genuinely strong (mutual best, or strong containment >= 0.35 for many-to-one)
	totalNodes := nZh + nEn
	parent := make([]int, totalNodes)
	for k := range parent {
		parent[k] = k
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}

	// Guard against giant runaway chains by capping component size at 4 cues per side
	compSize := func(root int) (zc, ec int) {
		for i := 0; i < nZh; i++ {
			if find(i) == root {
				zc++
			}
		}
		for j := 0; j < nEn; j++ {
			if find(nZh+j) == root {
				ec++
			}
		}
		return zc, ec
	}
	safeUnion := func(zi, ej int) {
		rz, re := find(zi), find(nZh+ej)
		if rz == re {
			return
		}
		z1, e1 := compSize(rz)
		z2, e2 := compSize(re)
		if z1+z2 > 4 || e1+e2 > 4 {
			return
		}
		union(zi, nZh+ej)
	}

	// Pass 1: Mutual best matches
	for i := 0; i < nZh; i++ {
		j := bestEnForZh[i]
		if j >= 0 && bestZhForEn[j] == i {
			safeUnion(i, j)
		}
	}
	// Pass 2: Many-to-one containment edges (e.g. 2 short EN inside 1 long ZH, or 2 short ZH inside 1 long EN)
	for j := 0; j < nEn; j++ {
		i := bestZhForEn[j]
		if i >= 0 {
			iou, _, covE, centerDiff := pairMetrics(zh[i].StartMs, zh[i].EndMs, en[j].StartMs, en[j].EndMs)
			if covE >= 0.35 || iou >= 0.20 || (bestEnForZh[i] == j && centerDiff <= 450) {
				safeUnion(i, j)
			}
		}
	}
	for i := 0; i < nZh; i++ {
		j := bestEnForZh[i]
		if j >= 0 {
			iou, covZ, _, centerDiff := pairMetrics(zh[i].StartMs, zh[i].EndMs, en[j].StartMs, en[j].EndMs)
			if covZ >= 0.35 || iou >= 0.20 || (bestZhForEn[j] == i && centerDiff <= 450) {
				safeUnion(i, j)
			}
		}
	}

	type component struct {
		zhIdx []int
		enIdx []int
	}
	compMap := make(map[int]*component)
	for i := 0; i < nZh; i++ {
		r := find(i)
		if compMap[r] == nil {
			compMap[r] = &component{}
		}
		compMap[r].zhIdx = append(compMap[r].zhIdx, i)
	}
	for j := 0; j < nEn; j++ {
		r := find(nZh + j)
		if compMap[r] == nil {
			compMap[r] = &component{}
		}
		compMap[r].enIdx = append(compMap[r].enIdx, j)
	}

	var results []AlignedBilingualCue
	for _, comp := range compMap {
		sort.Ints(comp.zhIdx)
		sort.Ints(comp.enIdx)

		switch {
		case len(comp.zhIdx) > 0 && len(comp.enIdx) == 0:
			for _, i := range comp.zhIdx {
				results = append(results, buildSingleLangCue(zh[i], true, zh[i].Index, maxZhCPS, maxEnCPS))
			}

		case len(comp.enIdx) > 0 && len(comp.zhIdx) == 0:
			for _, j := range comp.enIdx {
				results = append(results, buildSingleLangCue(en[j], false, en[j].Index, maxZhCPS, maxEnCPS))
			}

		case len(comp.zhIdx) == 1 && len(comp.enIdx) == 1:
			z := zh[comp.zhIdx[0]]
			e := en[comp.enIdx[0]]
			results = append(results, buildAlignedPair([]SubtitleCue{z}, []SubtitleCue{e}, anchorMode, "one_to_one", maxZhCPS, maxEnCPS, minConf))

		case len(comp.zhIdx) == 1 && len(comp.enIdx) > 1:
			z := zh[comp.zhIdx[0]]
			ens := gatherCues(en, comp.enIdx)
			if splitLong && anchorMode == "en" {
				// Smart-split long Chinese cue to match N English anchors
				zhPieces := smartSplitTextByDurations(z.Text, ens, true)
				for k, e := range ens {
					subZ := SubtitleCue{Index: z.Index, StartMs: e.StartMs, EndMs: e.EndMs, Text: zhPieces[k]}
					item := buildAlignedPair([]SubtitleCue{subZ}, []SubtitleCue{e}, "en", "one_to_many", maxZhCPS, maxEnCPS, minConf)
					item.ZhSourceIndices = []int{z.Index}
					results = append(results, item)
				}
			} else {
				results = append(results, buildAlignedPair([]SubtitleCue{z}, ens, anchorMode, "many_to_one", maxZhCPS, maxEnCPS, minConf))
			}

		case len(comp.zhIdx) > 1 && len(comp.enIdx) == 1:
			zhs := gatherCues(zh, comp.zhIdx)
			e := en[comp.enIdx[0]]
			if splitLong && anchorMode == "zh" {
				enPieces := smartSplitTextByDurations(e.Text, zhs, false)
				for k, z := range zhs {
					subE := SubtitleCue{Index: e.Index, StartMs: z.StartMs, EndMs: z.EndMs, Text: enPieces[k]}
					item := buildAlignedPair([]SubtitleCue{z}, []SubtitleCue{subE}, "zh", "one_to_many", maxZhCPS, maxEnCPS, minConf)
					item.EnSourceIndices = []int{e.Index}
					results = append(results, item)
				}
			} else {
				results = append(results, buildAlignedPair(zhs, []SubtitleCue{e}, anchorMode, "many_to_one", maxZhCPS, maxEnCPS, minConf))
			}

		default:
			// N:M component (e.g. 2:2 slightly shifted block): merge cleanly into aligned bilingual block
			zhs := gatherCues(zh, comp.zhIdx)
			ens := gatherCues(en, comp.enIdx)
			results = append(results, buildAlignedPair(zhs, ens, anchorMode, "many_to_one", maxZhCPS, maxEnCPS, minConf))
		}
	}

	// Sort chronologically and eliminate any minor overlap introduced by union mode
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].StartMs != results[j].StartMs {
			return results[i].StartMs < results[j].StartMs
		}
		return results[i].EndMs < results[j].EndMs
	})
	for i := 1; i < len(results); i++ {
		if results[i].StartMs < results[i-1].EndMs {
			mid := (results[i-1].EndMs + results[i].StartMs) / 2
			if mid > results[i-1].StartMs+100 && mid < results[i].EndMs-100 {
				results[i-1].EndMs = mid
				results[i].StartMs = mid
			} else if results[i].StartMs > results[i-1].StartMs+100 {
				results[i-1].EndMs = results[i].StartMs
			} else {
				results[i].StartMs = results[i-1].EndMs
				if results[i].EndMs <= results[i].StartMs {
					results[i].EndMs = results[i].StartMs + 200
				}
			}
		}
	}
	return results
}

func buildAlignedPair(zhs, ens []SubtitleCue, anchorMode, matchKind string, maxZhCPS, maxEnCPS, minConf float64) AlignedBilingualCue {
	zStart, zEnd := zhs[0].StartMs, zhs[len(zhs)-1].EndMs
	eStart, eEnd := ens[0].StartMs, ens[len(ens)-1].EndMs

	var zhTexts, enTexts []string
	var zIndices, eIndices []int
	for _, z := range zhs {
		var t string
		if len(zhs) == 1 {
			t = preserveLineBreaks(z.Text)
		} else {
			t = strings.TrimSpace(strings.ReplaceAll(z.Text, "\n", " "))
		}
		if t != "" {
			zhTexts = append(zhTexts, t)
		}
		zIndices = append(zIndices, z.Index)
	}
	for _, e := range ens {
		var t string
		if len(ens) == 1 {
			t = preserveLineBreaks(e.Text)
		} else {
			t = strings.TrimSpace(strings.ReplaceAll(e.Text, "\n", " "))
		}
		if t != "" {
			enTexts = append(enTexts, t)
		}
		eIndices = append(eIndices, e.Index)
	}

	zhMerged := strings.Join(zhTexts, " ")
	enMerged := strings.Join(enTexts, " ")

	var outStart, outEnd int64
	switch anchorMode {
	case "en":
		outStart, outEnd = eStart, eEnd
	case "union":
		outStart = minInt64(zStart, eStart)
		outEnd = maxInt64(zEnd, eEnd)
	default: // "zh"
		outStart, outEnd = zStart, zEnd
	}
	if outEnd <= outStart {
		outEnd = outStart + 300
	}

	iou := computeTimeIoU(zStart, zEnd, eStart, eEnd)
	zCenter := (zStart + zEnd) / 2
	eCenter := (eStart + eEnd) / 2
	driftMs := eCenter - zCenter

	durSec := float64(outEnd-outStart) / 1000.0
	if durSec <= 0.05 {
		durSec = 0.05
	}
	zhCPS := round2(float64(countReadableZhChars(zhMerged)) / durSec)
	enCPS := round2(float64(countReadableEnChars(enMerged)) / durSec)

	// Confidence formula: IoU (0.60) + drift smoothness (0.25) + cross-language length plausibility (0.15)
	driftPenalty := math.Exp(-float64(absInt64(driftMs)) / 700.0)
	lenPlausibility := computeBilingualLengthPlausibility(zhMerged, enMerged)
	conf := iou*0.60 + driftPenalty*0.25 + lenPlausibility*0.15
	if matchKind == "many_to_one" {
		conf *= 0.96
	}
	if conf > 1.0 {
		conf = 1.0
	}
	if conf < 0 {
		conf = 0
	}
	conf = round3(conf)

	var reasons []string
	needsReview := false
	if zhMerged == "" || enMerged == "" {
		reasons = append(reasons, "missing_translation")
		needsReview = true
		conf = 0
	}
	if absInt64(driftMs) > 350 {
		reasons = append(reasons, "time_drift")
		if absInt64(driftMs) > 550 || iou < 0.55 {
			needsReview = true
		}
	}
	if matchKind == "many_to_one" {
		reasons = append(reasons, "many_to_one_merged")
		// Flag for quick human glance when merged span still has modest IoU or >2 pieces
		if len(zhs) > 2 || len(ens) > 2 || conf < minConf {
			needsReview = true
		}
	}
	if zhCPS > maxZhCPS || enCPS > maxEnCPS {
		reasons = append(reasons, "cps_too_fast")
		needsReview = true
	}
	if conf < minConf {
		needsReview = true
		if len(reasons) == 0 {
			reasons = append(reasons, "low_confidence")
		}
	}

	return AlignedBilingualCue{
		StartMs:         outStart,
		EndMs:           outEnd,
		ZhText:          zhMerged,
		EnText:          enMerged,
		ZhSourceIndices: zIndices,
		EnSourceIndices: eIndices,
		IoU:             round3(iou),
		DriftMs:         driftMs,
		Confidence:      conf,
		ZhCPS:           zhCPS,
		EnCPS:           enCPS,
		MatchKind:       matchKind,
		NeedsReview:     needsReview,
		ReviewReasons:   reasons,
	}
}

func buildSingleLangCue(c SubtitleCue, isZh bool, srcIdx int, maxZhCPS, maxEnCPS float64) AlignedBilingualCue {
	durSec := float64(c.EndMs-c.StartMs) / 1000.0
	if durSec <= 0.05 {
		durSec = 0.05
	}
	text := preserveLineBreaks(c.Text)
	item := AlignedBilingualCue{
		StartMs:       c.StartMs,
		EndMs:         c.EndMs,
		Confidence:    0,
		NeedsReview:   true,
		ReviewReasons: []string{"missing_translation"},
	}
	if isZh {
		item.ZhText = text
		item.ZhSourceIndices = []int{srcIdx}
		item.MatchKind = "zh_only"
		item.ZhCPS = round2(float64(countReadableZhChars(text)) / durSec)
		if item.ZhCPS > maxZhCPS {
			item.ReviewReasons = append(item.ReviewReasons, "cps_too_fast")
		}
	} else {
		item.EnText = text
		item.EnSourceIndices = []int{srcIdx}
		item.MatchKind = "en_only"
		item.EnCPS = round2(float64(countReadableEnChars(text)) / durSec)
		if item.EnCPS > maxEnCPS {
			item.ReviewReasons = append(item.ReviewReasons, "cps_too_fast")
		}
	}
	return item
}

// smartSplitTextByDurations splits a long text into len(targets) balanced pieces along natural punctuation/word boundaries
// proportional to target cue durations.
func smartSplitTextByDurations(text string, targets []SubtitleCue, isZh bool) []string {
	n := len(targets)
	out := make([]string, n)
	clean := strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if n == 0 {
		return out
	}
	if n == 1 || clean == "" {
		out[0] = clean
		return out
	}

	var totalDur int64
	for _, t := range targets {
		d := t.EndMs - t.StartMs
		if d < 100 {
			d = 100
		}
		totalDur += d
	}

	runes := []rune(clean)
	totalLen := len(runes)
	if totalLen <= n {
		out[0] = clean
		return out
	}

	// Candidate split points: strong punctuation > weak punctuation > space
	isPunct := func(r rune) int {
		switch r {
		case '。', '？', '！', '.', '?', '!', '；', ';':
			return 3
		case '，', ',', '、', '：', ':', '—':
			return 2
		case ' ':
			return 1
		}
		return 0
	}

	curPos := 0
	var accDur int64
	for k := 0; k < n-1; k++ {
		d := targets[k].EndMs - targets[k].StartMs
		if d < 100 {
			d = 100
		}
		accDur += d
		idealPos := int(math.Round(float64(totalLen) * float64(accDur) / float64(totalDur)))
		if idealPos <= curPos+1 {
			idealPos = curPos + 1
		}
		if idealPos >= totalLen-(n-1-k) {
			idealPos = totalLen - (n - 1 - k)
		}

		// Search window ±25% around idealPos for best punctuation/space boundary
		win := totalLen / 4
		if win < 4 {
			win = 4
		}
		bestPos := idealPos
		bestScore := -1e9
		for p := maxInt(curPos+1, idealPos-win); p <= alignMinInt(totalLen-(n-1-k), idealPos+win); p++ {
			bWeight := 0.0
			if p > 0 {
				bWeight = float64(isPunct(runes[p-1])) * 10.0
			}
			// Never cut inside an ASCII word when splitting English
			if !isZh && p > 0 && p < totalLen && isLatinOrDigit(runes[p-1]) && isLatinOrDigit(runes[p]) {
				bWeight -= 50.0
			}
			distPenalty := math.Abs(float64(p-idealPos)) * 0.8
			sc := bWeight - distPenalty
			if sc > bestScore {
				bestScore = sc
				bestPos = p
			}
		}
		out[k] = strings.TrimSpace(string(runes[curPos:bestPos]))
		curPos = bestPos
	}
	out[n-1] = strings.TrimSpace(string(runes[curPos:]))
	return out
}

func isLatinOrDigit(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func gatherCues(all []SubtitleCue, idxs []int) []SubtitleCue {
	out := make([]SubtitleCue, 0, len(idxs))
	for _, i := range idxs {
		out = append(out, all[i])
	}
	return out
}

func pairMetrics(s1, e1, s2, e2 int64) (iou, cov1, cov2 float64, centerDiff int64) {
	interStart := maxInt64(s1, s2)
	interEnd := minInt64(e1, e2)
	var inter int64
	if interEnd > interStart {
		inter = interEnd - interStart
	}
	unionStart := minInt64(s1, s2)
	unionEnd := maxInt64(e1, e2)
	union := unionEnd - unionStart
	if union > 0 {
		iou = float64(inter) / float64(union)
	}
	if e1 > s1 {
		cov1 = float64(inter) / float64(e1-s1)
	}
	if e2 > s2 {
		cov2 = float64(inter) / float64(e2-s2)
	}
	c1 := (s1 + e1) / 2
	c2 := (s2 + e2) / 2
	centerDiff = absInt64(c1 - c2)
	return
}

func computeTimeIoU(s1, e1, s2, e2 int64) float64 {
	iou, _, _, _ := pairMetrics(s1, e1, s2, e2)
	return iou
}

func centerScore(diffMs int64) float64 {
	return math.Exp(-float64(diffMs) / 400.0)
}

func countReadableZhChars(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		n++
	}
	return n
}

func countReadableEnChars(s string) int {
	return len([]rune(strings.TrimSpace(s)))
}

// computeBilingualLengthPlausibility estimates whether Chinese character count and English character count
// are in a reasonable translation length ratio (typically 1 Chinese char ~ 2.2..6.5 English chars).
func computeBilingualLengthPlausibility(zh, en string) float64 {
	zLen := float64(countReadableZhChars(zh))
	eLen := float64(countReadableEnChars(en))
	if zLen <= 0 || eLen <= 0 {
		return 0
	}
	ratio := eLen / zLen
	if ratio >= 1.5 && ratio <= 8.0 {
		return 1.0
	}
	if ratio < 1.5 {
		return math.Max(0.2, ratio/1.5)
	}
	return math.Max(0.2, 8.0/ratio)
}

func renderAlignedSRT(items []AlignedBilingualCue, mode string, stripPunct bool) string {
	var b strings.Builder
	seq := 0
	for _, it := range items {
		zh := strings.TrimSpace(it.ZhText)
		en := strings.TrimSpace(it.EnText)
		if stripPunct {
			if f := timeline.FormatSubtitleLine(zh, true); f != "" {
				zh = f
			}
			if f := timeline.FormatSubtitleLine(en, true); f != "" {
				en = f
			}
		}
		var body string
		switch mode {
		case "zh":
			body = zh
		case "en":
			body = en
		default: // "both"
			if zh != "" && en != "" {
				body = zh + "\n" + en
			} else if zh != "" {
				body = zh
			} else {
				body = en
			}
		}
		if body == "" {
			continue
		}
		seq++
		if seq > 1 {
			b.WriteString("\n")
		}
		b.WriteString(strconv.Itoa(seq))
		b.WriteString("\n")
		b.WriteString(FormatSRTTimestamp(it.StartMs))
		b.WriteString(" --> ")
		b.WriteString(FormatSRTTimestamp(it.EndMs))
		b.WriteString("\n")
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}

// FormatSRTTimestamp converts milliseconds to standard SRT timestamp "HH:MM:SS,mmm".
func FormatSRTTimestamp(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3_600_000
	ms %= 3_600_000
	m := ms / 60_000
	ms %= 60_000
	s := ms / 1_000
	rem := ms % 1_000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, rem)
}

// FormatASSTimestamp converts milliseconds to ASS v4+ timestamp "H:MM:SS.cc".
func FormatASSTimestamp(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	csTotal := (ms + 5) / 10
	h := csTotal / 360_000
	csTotal %= 360_000
	m := csTotal / 6_000
	csTotal %= 6_000
	s := csTotal / 100
	cs := csTotal % 100
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

func hexColorToASS(hexStr string, opacity float64) string {
	norm := timeline.NormalizeHexColor(hexStr, "#FFFFFF")
	r, _ := strconv.ParseUint(norm[1:3], 16, 8)
	g, _ := strconv.ParseUint(norm[3:5], 16, 8)
	b, _ := strconv.ParseUint(norm[5:7], 16, 8)
	if opacity < 0 {
		opacity = 0
	}
	if opacity > 1 {
		opacity = 1
	}
	alpha := int(math.Round((1.0 - opacity) * 255.0))
	return fmt.Sprintf("&H%02X%02X%02X%02X", alpha, b, g, r)
}

func computeASSFontSize(fontSize float64, playResX, playResY int) int {
	shortEdge := playResX
	if playResY < shortEdge {
		shortEdge = playResY
	}
	if shortEdge <= 0 {
		shortEdge = 1080
	}
	px := int(math.Round(fontSize * float64(shortEdge) / 240.0))
	if px < 12 {
		px = 12
	}
	return px
}

func computeASSMarginV(posY float64, playResY int) int {
	if playResY <= 0 {
		playResY = 1920
	}
	mv := int(math.Round(((posY + 1.0) / 2.0) * float64(playResY)))
	if mv < 0 {
		mv = 0
	}
	if mv > playResY {
		mv = playResY
	}
	return mv
}

func sanitizeASSStyleFont(font string) string {
	s := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(font), ",", " "), "\n", " ")
	if s == "" {
		return "Arial"
	}
	return s
}

func escapeASSText(text string) string {
	s := strings.ReplaceAll(text, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\n", `\N`)
	return s
}

func formatASSStyleLine(name string, st SubtitleLineStyle, playResX, playResY int) string {
	fontName := sanitizeASSStyleFont(st.FontFamily)
	fontPx := computeASSFontSize(st.FontSize, playResX, playResY)
	primary := hexColorToASS(st.TextColor, 1.0)
	outlineCol := hexColorToASS(st.StrokeColor, 1.0)
	borderStyle := 1
	backCol := "&H80000000"
	shadow := 1
	if st.BackgroundAlpha > 0 {
		borderStyle = 3
		backCol = hexColorToASS(st.BackgroundColor, st.BackgroundAlpha)
		shadow = 0
	}
	bold := 0
	if st.Bold {
		bold = -1
	}
	italic := 0
	if st.Italic {
		italic = -1
	}
	marginV := computeASSMarginV(st.PosY, playResY)
	return fmt.Sprintf("Style: %s,%s,%d,%s,%s,%s,%s,%d,%d,0,0,100,100,%.2f,0,%d,%.2f,%d,2,20,20,%d,1",
		name, fontName, fontPx, primary, primary, outlineCol, backCol,
		bold, italic, st.LetterSpacing, borderStyle, st.StrokeWidth, shadow, marginV)
}

// RenderAlignedASS renders complete ASS v4+ subtitle text with PlayResX/PlayResY matching the
// chosen aspect ratio / custom canvas and independent [V4+ Styles] definitions for Line1 and Line2.
func RenderAlignedASS(items []AlignedBilingualCue, resolvedMode string, styleCfg SubtitleStyleConfig, stripPunct bool, enableAutoWrap bool) string {
	normCfg := timeline.NormalizeSubtitleStyleConfig(&styleCfg, styleCfg.AspectRatio, styleCfg.CanvasWidth, styleCfg.CanvasHeight)
	wrapStyle := 2 // 2 = no automatic line wrapping, honor explicit \N only
	if enableAutoWrap {
		wrapStyle = 0
	}

	var b strings.Builder
	b.WriteString("[Script Info]\n")
	b.WriteString("; Generated by Huahua Toolbox 6.0 Subtitle Engine\n")
	b.WriteString("ScriptType: v4.00+\n")
	b.WriteString(fmt.Sprintf("WrapStyle: %d\n", wrapStyle))
	b.WriteString("ScaledBorderAndShadow: yes\n")
	b.WriteString(fmt.Sprintf("PlayResX: %d\n", normCfg.CanvasWidth))
	b.WriteString(fmt.Sprintf("PlayResY: %d\n", normCfg.CanvasHeight))
	b.WriteString("\n[V4+ Styles]\n")
	b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString(formatASSStyleLine("Line1", normCfg.Line1, normCfg.CanvasWidth, normCfg.CanvasHeight))
	b.WriteString("\n")
	b.WriteString(formatASSStyleLine("Line2", normCfg.Line2, normCfg.CanvasWidth, normCfg.CanvasHeight))
	b.WriteString("\n\n[Events]\n")
	b.WriteString("Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")

	emitDialogue := func(layer int, startMs, endMs int64, styleName string, st SubtitleLineStyle, txt string) {
		txt = strings.TrimSpace(txt)
		if txt == "" {
			return
		}
		if stripPunct {
			if f := timeline.FormatSubtitleLine(txt, true); f != "" {
				txt = f
			}
		}
		prefix := ""
		if math.Abs(st.PosX) > 1e-4 {
			px := int(math.Round(((st.PosX + 1.0) / 2.0) * float64(normCfg.CanvasWidth)))
			py := normCfg.CanvasHeight - computeASSMarginV(st.PosY, normCfg.CanvasHeight)
			prefix = fmt.Sprintf(`{\an2\pos(%d,%d)}`, px, py)
		}
		b.WriteString(fmt.Sprintf("Dialogue: %d,%s,%s,%s,,0,0,0,,%s%s\n",
			layer, FormatASSTimestamp(startMs), FormatASSTimestamp(endMs), styleName, prefix, escapeASSText(txt)))
	}

	for _, it := range items {
		switch resolvedMode {
		case "zh_only":
			l1, l2 := timeline.SplitDualSubtitleLines(it.ZhText)
			emitDialogue(0, it.StartMs, it.EndMs, "Line1", normCfg.Line1, l1)
			if l2 != "" {
				emitDialogue(1, it.StartMs, it.EndMs, "Line2", normCfg.Line2, l2)
			}
		case "en_only":
			l1, l2 := timeline.SplitDualSubtitleLines(it.EnText)
			emitDialogue(0, it.StartMs, it.EndMs, "Line1", normCfg.Line1, l1)
			if l2 != "" {
				emitDialogue(1, it.StartMs, it.EndMs, "Line2", normCfg.Line2, l2)
			}
		default: // "bilingual"
			emitDialogue(0, it.StartMs, it.EndMs, "Line1", normCfg.Line1, it.ZhText)
			emitDialogue(1, it.StartMs, it.EndMs, "Line2", normCfg.Line2, it.EnText)
		}
	}
	return b.String()
}

func buildJianyingBilingualTracks(items []AlignedBilingualCue, stripPunct bool) JianyingBilingualTracks {
	return buildJianyingTracksForMode(items, "bilingual", stripPunct, timeline.DefaultSubtitleStyleConfig())
}

func buildJianyingTracksForMode(items []AlignedBilingualCue, resolvedMode string, stripPunct bool, styleCfg SubtitleStyleConfig) JianyingBilingualTracks {
	normStyle := timeline.NormalizeSubtitleStyleConfig(&styleCfg, styleCfg.AspectRatio, styleCfg.CanvasWidth, styleCfg.CanvasHeight)
	out := JianyingBilingualTracks{
		CanvasConfig: timeline.JianyingCanvasConfig{
			Width:  normStyle.CanvasWidth,
			Height: normStyle.CanvasHeight,
			Ratio:  normStyle.AspectRatio,
		},
		CombinedClips: make([]timeline.Clip, 0, len(items)),
		ZhClips:       make([]timeline.Clip, 0),
		EnClips:       make([]timeline.Clip, 0),
		Tracks:        make([]timeline.JianyingTrack, 0, 2),
		TextMaterials: make([]timeline.JianyingTextMaterial, 0, len(items)),
	}

	tmpTL := timeline.NewTimeline("subtitle_export", "字幕轨导出", normStyle.AspectRatio, 30)
	_ = tmpTL.SetCanvas(normStyle.AspectRatio, normStyle.CanvasWidth, normStyle.CanvasHeight)
	_ = tmpTL.SetSubtitleStyle(normStyle)
	tmpTL.StripPunctuation = stripPunct

	switch resolvedMode {
	case "zh_only":
		tmpTL.Language = "zh"
		tmpTL.SeparateBilingualTracks = false
		for i, it := range items {
			zhTxt := strings.TrimSpace(it.ZhText)
			if zhTxt == "" {
				continue
			}
			startRt := timeline.RationalTime{Value: it.StartMs, Rate: 1000}
			durRt := timeline.RationalTime{Value: maxInt64(1, it.EndMs-it.StartMs), Rate: 1000}
			zeroRt := timeline.RationalTime{Value: 0, Rate: 1000}
			idx := i + 1

			l1Txt, l2Txt := timeline.SplitDualSubtitleLines(zhTxt)
			zhClip := timeline.Clip{
				ID:         fmt.Sprintf("cap_zh_%04d", idx),
				AssetID:    "caption_zh",
				Name:       fmt.Sprintf("中文字幕 #%02d", idx),
				Track:      timeline.TrackCaption,
				Unlinked:   true,
				TimelineIn: startRt,
				SourceIn:   zeroRt,
				Duration:   durRt,
				Text:       zhTxt,
				TextStyle:  timeline.CloneSubtitleLineStylePtr(&normStyle.Line1),
			}
			if l2Txt != "" {
				zhClip.TextStyleL2 = timeline.CloneSubtitleLineStylePtr(&normStyle.Line2)
				out.Line1Clips = append(out.Line1Clips, timeline.Clip{
					ID: fmt.Sprintf("cap_l1_%04d", idx), AssetID: "caption_line1", Name: fmt.Sprintf("第一行字幕 #%02d", idx),
					Track: timeline.TrackCaption, Unlinked: true, TimelineIn: startRt, SourceIn: zeroRt, Duration: durRt,
					Text: l1Txt, TextStyle: timeline.CloneSubtitleLineStylePtr(&normStyle.Line1),
				})
				out.Line2Clips = append(out.Line2Clips, timeline.Clip{
					ID: fmt.Sprintf("cap_l2_%04d", idx), AssetID: "caption_line2", Name: fmt.Sprintf("第二行字幕 #%02d", idx),
					Track: timeline.TrackCaption, Unlinked: true, TimelineIn: startRt, SourceIn: zeroRt, Duration: durRt,
					Text: l2Txt, TextStyle: timeline.CloneSubtitleLineStylePtr(&normStyle.Line2),
				})
			} else {
				out.Line1Clips = append(out.Line1Clips, zhClip)
			}
			out.ZhClips = append(out.ZhClips, zhClip)
			out.CombinedClips = append(out.CombinedClips, zhClip)
			_, _ = tmpTL.PlaceClip(zhClip, timeline.OverlapOverwrite)
		}
		if draft, _, err := timeline.BuildJianyingDraft(tmpTL, nil, "纯中文字幕草稿", ""); err == nil {
			out.CanvasConfig = draft.CanvasConfig
			out.TextMaterials = draft.Materials.Texts
			for _, trk := range draft.Tracks {
				if trk.Type != "text" || len(trk.Segments) == 0 {
					continue
				}
				switch trk.ID {
				case "trk_text_caption", "trk_text_caption_zh":
					out.ZhTrack = trk
					out.Line1Track = trk
					out.Tracks = append(out.Tracks, trk)
				case "trk_text_caption_line2":
					out.Line2Track = trk
					out.Tracks = append(out.Tracks, trk)
				}
			}
		}
		return out

	case "en_only":
		tmpTL.Language = "en"
		tmpTL.SeparateBilingualTracks = false
		for i, it := range items {
			enTxt := strings.TrimSpace(it.EnText)
			if enTxt == "" {
				continue
			}
			startRt := timeline.RationalTime{Value: it.StartMs, Rate: 1000}
			durRt := timeline.RationalTime{Value: maxInt64(1, it.EndMs-it.StartMs), Rate: 1000}
			zeroRt := timeline.RationalTime{Value: 0, Rate: 1000}
			idx := i + 1

			l1Txt, l2Txt := timeline.SplitDualSubtitleLines(enTxt)
			enClip := timeline.Clip{
				ID:         fmt.Sprintf("cap_en_%04d", idx),
				AssetID:    "caption_en",
				Name:       fmt.Sprintf("英文字幕 #%02d", idx),
				Track:      timeline.TrackCaption,
				Unlinked:   true,
				TimelineIn: startRt,
				SourceIn:   zeroRt,
				Duration:   durRt,
				TextEn:     enTxt,
				TextStyle:  timeline.CloneSubtitleLineStylePtr(&normStyle.Line1),
			}
			if l2Txt != "" {
				enClip.TextStyleL2 = timeline.CloneSubtitleLineStylePtr(&normStyle.Line2)
				out.Line1Clips = append(out.Line1Clips, timeline.Clip{
					ID: fmt.Sprintf("cap_l1_%04d", idx), AssetID: "caption_line1", Name: fmt.Sprintf("第一行字幕 #%02d", idx),
					Track: timeline.TrackCaption, Unlinked: true, TimelineIn: startRt, SourceIn: zeroRt, Duration: durRt,
					TextEn: l1Txt, TextStyle: timeline.CloneSubtitleLineStylePtr(&normStyle.Line1),
				})
				out.Line2Clips = append(out.Line2Clips, timeline.Clip{
					ID: fmt.Sprintf("cap_l2_%04d", idx), AssetID: "caption_line2", Name: fmt.Sprintf("第二行字幕 #%02d", idx),
					Track: timeline.TrackCaption, Unlinked: true, TimelineIn: startRt, SourceIn: zeroRt, Duration: durRt,
					TextEn: l2Txt, TextStyle: timeline.CloneSubtitleLineStylePtr(&normStyle.Line2),
				})
			} else {
				out.Line1Clips = append(out.Line1Clips, enClip)
			}
			out.EnClips = append(out.EnClips, enClip)
			out.CombinedClips = append(out.CombinedClips, enClip)
			_, _ = tmpTL.PlaceClip(enClip, timeline.OverlapOverwrite)
		}
		if draft, _, err := timeline.BuildJianyingDraft(tmpTL, nil, "纯英文字幕草稿", ""); err == nil {
			out.CanvasConfig = draft.CanvasConfig
			out.TextMaterials = draft.Materials.Texts
			for _, trk := range draft.Tracks {
				if trk.Type != "text" || len(trk.Segments) == 0 {
					continue
				}
				switch trk.ID {
				case "trk_text_caption", "trk_text_caption_en":
					out.EnTrack = trk
					out.Line1Track = trk
					out.Tracks = append(out.Tracks, trk)
				case "trk_text_caption_line2":
					out.Line2Track = trk
					out.Tracks = append(out.Tracks, trk)
				}
			}
		}
		return out

	default: // "bilingual"
		tmpTL.Language = "both"
		tmpTL.SeparateBilingualTracks = true
		for i, it := range items {
			startRt := timeline.RationalTime{Value: it.StartMs, Rate: 1000}
			durRt := timeline.RationalTime{Value: maxInt64(1, it.EndMs-it.StartMs), Rate: 1000}
			zeroRt := timeline.RationalTime{Value: 0, Rate: 1000}
			idx := i + 1

			out.CombinedClips = append(out.CombinedClips, timeline.Clip{
				ID:          fmt.Sprintf("cap_bi_%04d", idx),
				AssetID:     "caption_bilingual",
				Name:        fmt.Sprintf("双语字幕 #%02d", idx),
				Track:       timeline.TrackCaption,
				Unlinked:    true,
				TimelineIn:  startRt,
				SourceIn:    zeroRt,
				Duration:    durRt,
				Text:        it.ZhText,
				TextEn:      it.EnText,
				TextStyle:   timeline.CloneSubtitleLineStylePtr(&normStyle.Line1),
				TextStyleL2: timeline.CloneSubtitleLineStylePtr(&normStyle.Line2),
			})
			if strings.TrimSpace(it.ZhText) != "" {
				zhClip := timeline.Clip{
					ID:         fmt.Sprintf("cap_zh_%04d", idx),
					AssetID:    "caption_zh",
					Name:       fmt.Sprintf("中文字幕 #%02d", idx),
					Track:      timeline.TrackCaption,
					Unlinked:   true,
					TimelineIn: startRt,
					SourceIn:   zeroRt,
					Duration:   durRt,
					Text:       it.ZhText,
					TextStyle:  timeline.CloneSubtitleLineStylePtr(&normStyle.Line1),
				}
				out.ZhClips = append(out.ZhClips, zhClip)
				out.Line1Clips = append(out.Line1Clips, zhClip)
				_, _ = tmpTL.PlaceClip(zhClip, timeline.OverlapOverwrite)
			}
			if strings.TrimSpace(it.EnText) != "" {
				enClip := timeline.Clip{
					ID:         fmt.Sprintf("cap_en_%04d", idx),
					AssetID:    "caption_en",
					Name:       fmt.Sprintf("英文字幕 #%02d", idx),
					Track:      timeline.TrackCaptionEn,
					Unlinked:   true,
					TimelineIn: startRt,
					SourceIn:   zeroRt,
					Duration:   durRt,
					TextEn:     it.EnText,
					TextStyle:  timeline.CloneSubtitleLineStylePtr(&normStyle.Line2),
				}
				out.EnClips = append(out.EnClips, enClip)
				out.Line2Clips = append(out.Line2Clips, enClip)
				_, _ = tmpTL.PlaceClip(enClip, timeline.OverlapOverwrite)
			}
		}

		if draft, _, err := timeline.BuildJianyingDraft(tmpTL, nil, "双语字幕草稿", ""); err == nil {
			out.CanvasConfig = draft.CanvasConfig
			out.TextMaterials = draft.Materials.Texts
			for _, trk := range draft.Tracks {
				if trk.Type != "text" || len(trk.Segments) == 0 {
					continue
				}
				switch trk.ID {
				case "trk_text_caption_zh", "trk_text_caption":
					out.ZhTrack = trk
					out.Line1Track = trk
					out.Tracks = append(out.Tracks, trk)
				case "trk_text_caption_en":
					out.EnTrack = trk
					out.Line2Track = trk
					out.Tracks = append(out.Tracks, trk)
				}
			}
		}
		return out
	}
}

// ApplyBilingualAlignmentToTimeline replaces caption tracks on tl with aligned bilingual or
// monolingual (zh_only / en_only) subtitle clips atomically (Undo-safe!).
// When res.ResolvedMode == "zh_only", ONLY TrackCaption (pure Chinese) is written and any
// legacy/empty TrackCaptionEn track is completely purged.
func ApplyBilingualAlignmentToTimeline(tl *timeline.CanonicalTimeline, res BilingualAlignResult, separateTracks bool) error {
	if tl == nil {
		return errors.New("timeline is nil")
	}
	if !res.OK || len(res.Items) == 0 {
		return errors.New("没有可写入时间线的对齐字幕数据")
	}

	resolved := strings.ToLower(strings.TrimSpace(res.ResolvedMode))
	if resolved == "" {
		hasZh, hasEn := false, false
		for _, it := range res.Items {
			if strings.TrimSpace(it.ZhText) != "" {
				hasZh = true
			}
			if strings.TrimSpace(it.EnText) != "" {
				hasEn = true
			}
		}
		switch {
		case hasZh && !hasEn:
			resolved = "zh_only"
		case hasEn && !hasZh:
			resolved = "en_only"
		default:
			resolved = "bilingual"
		}
	}

	return tl.UpdateSettings(func(t *timeline.CanonicalTimeline) error {
		kept := make([]timeline.Clip, 0, len(t.Clips))
		for _, c := range t.Clips {
			if c.Track == timeline.TrackCaption || c.Track == timeline.TrackCaptionEn {
				continue
			}
			kept = append(kept, c)
		}
		t.Clips = kept

		switch resolved {
		case "zh_only":
			t.Language = "zh"
			t.SeparateBilingualTracks = false
			clipsToAdd := res.JianyingTracks.ZhClips
			if len(clipsToAdd) == 0 {
				clipsToAdd = res.JianyingTracks.CombinedClips
			}
			for _, c := range clipsToAdd {
				if strings.TrimSpace(c.Text) == "" {
					continue
				}
				c.Track = timeline.TrackCaption
				c.TextEn = ""
				t.Clips = append(t.Clips, c)
			}
		case "en_only":
			t.Language = "en"
			t.SeparateBilingualTracks = false
			clipsToAdd := res.JianyingTracks.EnClips
			if len(clipsToAdd) == 0 {
				clipsToAdd = res.JianyingTracks.CombinedClips
			}
			for _, c := range clipsToAdd {
				enTxt := strings.TrimSpace(c.TextEn)
				if enTxt == "" {
					enTxt = strings.TrimSpace(c.Text)
				}
				if enTxt == "" {
					continue
				}
				c.Track = timeline.TrackCaption
				c.Text = ""
				c.TextEn = enTxt
				t.Clips = append(t.Clips, c)
			}
		default: // "bilingual"
			t.Language = "both"
			t.SeparateBilingualTracks = separateTracks
			if separateTracks {
				t.Clips = append(t.Clips, res.JianyingTracks.ZhClips...)
				t.Clips = append(t.Clips, res.JianyingTracks.EnClips...)
			} else {
				t.Clips = append(t.Clips, res.JianyingTracks.CombinedClips...)
			}
		}

		if res.explicitCanvas && res.ResolvedWidth > 0 && res.ResolvedHeight > 0 {
			t.Ratio = res.AspectRatio
			t.AspectRatio = res.AspectRatio
			t.CanvasWidth = res.ResolvedWidth
			t.CanvasHeight = res.ResolvedHeight
		}
		if res.explicitStyle || (res.StyleConfig.CanvasWidth > 0 && t.SubtitleStyle == nil) {
			sc := res.StyleConfig
			if !res.explicitCanvas {
				w, h, r := t.EffectiveCanvasDimensions()
				sc.AspectRatio = r
				sc.CanvasWidth = w
				sc.CanvasHeight = h
			}
			t.SubtitleStyle = &sc
		}

		if res.appliedStripTrailingPunct && !res.appliedStripPunct {
			t.StripPunctuation = false
		} else if res.appliedStripPunct {
			t.StripPunctuation = true
		}

		return t.ValidateInvariants()
	})
}

// AlignBilingualSubtitles is the sandbox-aware Service method supporting file paths & optional project application.
func (s *Service) AlignBilingualSubtitles(userID string, req BilingualAlignRequest) (*BilingualAlignResult, error) {
	if _, err := s.sandbox.UserRoot(userID); err != nil {
		return nil, err
	}
	absZh, err := s.sandbox.ValidateOptionalPath(userID, req.ZhPath, true)
	if err != nil {
		return nil, err
	}
	absEn, err := s.sandbox.ValidateOptionalPath(userID, req.EnPath, true)
	if err != nil {
		return nil, err
	}
	absMerged, err := s.sandbox.ValidateOptionalPath(userID, req.MergedPath, true)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(req.MergedContent) == "" && absMerged != "" {
		b, rErr := os.ReadFile(absMerged)
		if rErr != nil {
			return nil, fmt.Errorf("无法读取合并双语字幕文件: %w", rErr)
		}
		req.MergedContent = string(b)
	}
	if strings.TrimSpace(req.ZhContent) == "" && absZh != "" {
		b, rErr := os.ReadFile(absZh)
		if rErr != nil {
			return nil, fmt.Errorf("无法读取中文字幕文件: %w", rErr)
		}
		req.ZhContent = string(b)
	}
	if strings.TrimSpace(req.EnContent) == "" && absEn != "" {
		b, rErr := os.ReadFile(absEn)
		if rErr != nil {
			return nil, fmt.Errorf("无法读取英文字幕文件: %w", rErr)
		}
		req.EnContent = string(b)
	}

	res := AlignBilingualSubtitles(req)
	if !res.OK {
		return &res, errors.New(res.Error)
	}

	if req.ApplyToProject {
		s.mu.Lock()
		proj, pErr := s.requireOwnedProjectLocked(userID, req.ProjectID)
		if pErr != nil {
			s.mu.Unlock()
			return nil, pErr
		}
		if aErr := ApplyBilingualAlignmentToTimeline(proj.Timeline, res, req.SeparateJianyingTracks); aErr != nil {
			s.mu.Unlock()
			return nil, aErr
		}
		switch res.ResolvedMode {
		case "zh_only":
			proj.LastActionLabel = fmt.Sprintf("纯中文字幕智能规范化 (%d条, 单轨输出)", len(res.Items))
		case "en_only":
			proj.LastActionLabel = fmt.Sprintf("纯英文字幕智能规范化 (%d条, 单轨输出)", len(res.Items))
		default:
			proj.LastActionLabel = fmt.Sprintf("中英双语字幕精准对齐 (%d条, 漂移校准 %dms)", len(res.Items), res.EstimatedOffsetMs)
		}
		_ = s.saveLocked()
		s.mu.Unlock()
	}

	return &res, nil
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func alignMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
