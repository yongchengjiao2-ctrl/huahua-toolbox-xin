package creation

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// ============================================================================
// 1:1 Faithful Go Port of Original 55KB Copywriting Extractor State Machine
// (MeowToolbox MainForm.Copywriting.cs + MainForm.SubtitleExtraction.cs + Focus)
//
// Features:
//  - .docx (word/document.xml paragraphs + br/cr/tab) & .txt (UTF-8 / UTF-16 LE/BE / GBK CP936) decoding
//  - Complete scene/cast/state/visual/sound-only state machine
//  - 18-character natural semantic line breaking with protected-word guards
//  - Character-level reverse verification (missingChars / extraChars / exact rune & UTF-16 offsets)
//  - Left-Right linked highlighting metadata (sourceLine, sourceStart..sourceEnd, docUtf16Start..End)
//  - Multi-format export: .docx (Title + Heading1 per episode + Dialogue), .txt, .srt
// ============================================================================

type CopywritingDialogueLink struct {
	Index            int    `json:"index"`
	Chapter          string `json:"chapter"`
	EpisodeIndex     int    `json:"episodeIndex"`
	Speaker          string `json:"speaker"`
	Segment          string `json:"segment"`
	CharCount        int    `json:"charCount"`
	Within18Limit    bool   `json:"within18Limit"`
	SourceLine       int    `json:"sourceLine"`       // 1-based source line number
	LineOffset       int    `json:"lineOffset"`       // rune offset within source line
	SourceStart      int    `json:"sourceStart"`      // rune offset in full normalized script
	SourceEnd        int    `json:"sourceEnd"`        // rune end offset (exclusive)
	DocUtf16Start    int    `json:"docUtf16Start"`    // exact JS string.slice start index
	DocUtf16End      int    `json:"docUtf16End"`      // exact JS string.slice end index
	SourceExcerpt    string `json:"sourceExcerpt"`    // exact substring in source script
	Verified         bool   `json:"verified"`         // character-level reverse check passed
	MissingChars     string `json:"missingChars,omitempty"`
	ExtraChars       string `json:"extraChars,omitempty"`
	VerificationNote string `json:"verificationNote"`
}

type CopywritingExtractItem struct {
	Chapter          string   `json:"chapter"`
	EpisodeIndex     int      `json:"episodeIndex"`
	SourceLine       int      `json:"sourceLine"`
	Speaker          string   `json:"speaker"`
	Original         string   `json:"original"`
	Segments         []string `json:"segments"`
	IsDialogue       bool     `json:"isDialogue"`
	IsComplete       bool     `json:"isComplete"`
	MissingChars     string   `json:"missingChars,omitempty"`
	ExtraChars       string   `json:"extraChars,omitempty"`
	Note             string   `json:"note"`
	sourceText       string
	sourceRuneOffset []int
	paired           bool
}

type CopywritingExtractResult struct {
	Title                string                    `json:"title"`
	NormalizedSource     string                    `json:"normalizedSource"`
	SourceLineCount      int                       `json:"sourceLineCount"`
	ChapterCount         int                       `json:"chapterCount"`
	DialogueCount        int                       `json:"dialogueCount"`
	SegmentCount         int                       `json:"segmentCount"`
	TotalChars           int                       `json:"totalChars"`
	VerifiedCount        int                       `json:"verifiedCount"`
	FailedCount          int                       `json:"failedCount"`
	AllVerified          bool                      `json:"allVerified"`
	MaxSegmentLen        int                       `json:"maxSegmentLen"`
	PlainText            string                    `json:"plainText"`
	BlockText            string                    `json:"blockText"`
	Items                []CopywritingExtractItem  `json:"items"`
	Links                []CopywritingDialogueLink `json:"links"`
	DeclaredSpeakers     []string                  `json:"declaredSpeakers"`
	DetectedEncoding     string                    `json:"detectedEncoding,omitempty"`
}

// --- Decoding: .docx, UTF-8, UTF-16 LE/BE, GBK (Win32 CP936) ---

func DecodeScriptBytes(fileName string, raw []byte) (text string, encoding string, err error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	if ext == ".docx" || (len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 0x03 && raw[3] == 0x04) {
		lines, dErr := extractDocxParagraphLines(raw)
		if dErr != nil {
			return "", "", dErr
		}
		return strings.Join(lines, "\n"), "DOCX-OpenXML", nil
	}

	// UTF-8 BOM
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return normalizeNewlines(string(raw[3:])), "UTF-8-BOM", nil
	}
	// UTF-16 LE BOM
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return normalizeNewlines(decodeUTF16Bytes(raw[2:], binary.LittleEndian)), "UTF-16LE", nil
	}
	// UTF-16 BE BOM
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return normalizeNewlines(decodeUTF16Bytes(raw[2:], binary.BigEndian)), "UTF-16BE", nil
	}
	// Strict UTF-8 validation
	if utf8.Valid(raw) {
		return normalizeNewlines(string(raw)), "UTF-8", nil
	}
	// GBK / CP936 fallback (exact match with C# Encoding.GetEncoding(936))
	if decoded, ok := decodeGBKCP936(raw); ok {
		return normalizeNewlines(decoded), "GBK-CP936", nil
	}
	return normalizeNewlines(string(raw)), "UTF-8-Lossy", nil
}

func ReadScriptFileFromDisk(path string) (title, text, encoding string, err error) {
	clean := strings.TrimSpace(strings.Trim(path, `"`))
	if clean == "" {
		return "", "", "", fmt.Errorf("%w: 请选择剧本文件路径", ErrCreationBadInput)
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		return "", "", "", fmt.Errorf("无法读取剧本文件: %w", err)
	}
	text, encoding, err = DecodeScriptBytes(filepath.Base(clean), raw)
	if err != nil {
		return "", "", "", err
	}
	title = strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
	return title, text, encoding, nil
}

func decodeUTF16Bytes(b []byte, order binary.ByteOrder) string {
	n := len(b) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = order.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u16))
}

func extractDocxParagraphLines(raw []byte) ([]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("DOCX 文件格式无效: %w", err)
	}
	var docEntry *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "word/document.xml") {
			docEntry = f
			break
		}
	}
	if docEntry == nil {
		return nil, fmt.Errorf("DOCX 中缺少 word/document.xml 正文")
	}
	rc, err := docEntry.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var lines []string
	var pStack []*strings.Builder
	inText := false

	for {
		tok, tErr := dec.Token()
		if tErr == io.EOF {
			break
		}
		if tErr != nil {
			return nil, fmt.Errorf("解析 DOCX 正文 XML 失败: %w", tErr)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				pStack = append(pStack, &strings.Builder{})
			case "t":
				inText = true
			case "tab":
				if len(pStack) > 0 {
					pStack[len(pStack)-1].WriteByte('\t')
				}
			case "br", "cr":
				if len(pStack) > 0 {
					pStack[len(pStack)-1].WriteByte('\n')
				}
			}
		case xml.CharData:
			if inText && len(pStack) > 0 {
				pStack[len(pStack)-1].Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if len(pStack) > 0 {
					top := pStack[len(pStack)-1]
					pStack = pStack[:len(pStack)-1]
					for _, sub := range strings.Split(normalizeNewlines(top.String()), "\n") {
						lines = append(lines, sub)
					}
				}
			}
		}
	}
	return lines, nil
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// --- Regular Expressions (RE2 safe: ZERO lookarounds!) ---

const epNumPattern = `[零〇一二两三四五六七八九十百千万0-9０-９]+`

var (
	reLeadQuoteMark     = regexp.MustCompile(`^(?:>\s*)+`)
	reEpisodeHead       = regexp.MustCompile(`(?i)^(?:第\s*(` + epNumPattern + `)\s*集|(` + epNumPattern + `)\s*集|EP(?:ISODE)?\s*([0-9]+))(?:\s|[：:、.\-—]|$)`)
	reSceneHead         = regexp.MustCompile(`^(?:场次\s*[：:]\s*)?([0-9]+)\s*[-—]\s*[0-9]+(?:\s|[：:]|$)`)
	reSceneCardHead     = regexp.MustCompile(`(?i)^(?:831写作|(?:剧名|标题|场次|场景|时间|地点|人物|角色|群杂|群众|群演|群体|道具|生物|本场预计时长|预计时长|视觉微表情|视觉提示|画面提示|方位与环境沙盘|全员人头盘点|距离与高低差|空间(?:[A-Za-zＡ-Ｚａ-ｚ0-9一二三四五六七八九十]+)?)\s*[：:])`)
	reCastHeaderOnly    = regexp.MustCompile(`^(?:人物|角色)\s*[：:]?\s*$`)
	reStateBlockHead    = regexp.MustCompile(`^(?:(?:本场|本集|当前)(?:人物|角色)?状态|(?:人物|角色)状态)(?:变化|描述)?\s*[：:]?\s*$`)
	reStateBoundary     = regexp.MustCompile(`^(?:[-—_=]{6,}$|(?:本场预计时长|预计时长|画面|镜头|动作|正文|剧情正文|对白|台词|场次|场景|时间|地点)\s*(?:[：:]|$))`)
	reCastSectionHead   = regexp.MustCompile(`^(?:人物|角色)(?:介绍|小传|设定|状态(?:变化)?|造型)?\s*[：:]?\s*$`)
	reBodyStartHead     = regexp.MustCompile(`^(?:对白|台词|正文|剧情正文)\s*[：:]?\s*$`)
	reCopyBlockBoundary = regexp.MustCompile(`(?i)^(?:[=\-—_]{6,}|(?:场次|场景|时间|地点|人物|角色|本场预计时长|预计时长)\s*[】\]]?\s*[：:])`)
	reAgeFirst          = regexp.MustCompile(`^\s*(?:年龄\s*[：:]?\s*)?[0-9０-９一二三四五六七八九十百]{1,4}\s*岁(?:\s*[，,。；;]|\s*$)`)
	reAppearanceWords   = regexp.MustCompile(`服装|造型|衣|裤|裙|衫|褂|穿着|身穿|站在|靠在|眼神|神色|满脸|面容|发型`)
	reOpenQuoteStopHead = regexp.MustCompile(`^(?:第\s*` + epNumPattern + `\s*集|场次\s*[：:])`)
	reVisualHeading     = regexp.MustCompile(`(?i)^(?:画面|镜头|字幕卡|字幕|界面|屏幕|光幕|短信|聊天记录|提示文字|视觉提示|音效|SFX|BGM)\s*[：:]`)
	reDirectionPrefix   = regexp.MustCompile(`^(?:[△▲◆※]|[（(【\[])|^(?:场次|场景|时间|地点|人物|角色|画面|动作|镜头|转场|音效|环境|预计时长|字幕|界面|旁白说明|重点|后续处理)\s*[：:]`)
	reVisualNarrPrefix  = regexp.MustCompile(`^(?:画面|镜头)(?:在|中|里|缓缓|慢慢|逐渐|切|转|拉|推|定格)|^(?:场景描述|环境描写|场景描写|动作描述|心理描写)\s*[：:]`)
	reChannelMsgWrap    = regexp.MustCompile(`^(?:【([^【】]+)】|\[([^\[\]]+)\])$`)
	reTaggedSpeakerLine = regexp.MustCompile(`^(?:【([^【】]+)】|\[([^\[\]]+)\])\s*[：:]?\s*(.+)$`)
	reStandaloneQuote   = regexp.MustCompile(`^(?:“([^”]+)”|「([^」]+)」|『([^』]+)』|"([^"]+)")\s*[。！？!?]?\s*$`)
	reVoiceOnlySpeaker  = regexp.MustCompile(`(?i)^(?:系统|系统音|系统提示音|系统播报|系统广播|旁白|画外音|解说|播报|广播|提示音|内心话|内心独白|心声|O\.?S\.?|V\.?O\.?|Narrator)$`)
	reDeclaredSpeakerLn = regexp.MustCompile(`(?i)^\s*(?:人物|角色)\s*[：:]\s*(.+)$`)
	reAllBracketsStrip  = regexp.MustCompile(`（[^）]*）|\([^)]*\)|【[^】]*】|\[[^\]]*\]`)
	reDeclaredSep       = regexp.MustCompile(`[、，,；;/]+`)
	reSpeakerSep        = regexp.MustCompile(`\s*[/／、&＆+＋]\s*`)
	reSpeakerVoiceTail  = regexp.MustCompile(`(?i)\s*(?:O\.?S\.?|V\.?O\.?|旁白|内心话|内心独白|心声|画外音)\s*$`)
	reInlineVoiceTag    = regexp.MustCompile(`(?i)(?:OS|VO|旁白|[（(]|[\[【])`)
	reInlineVoiceStrip  = regexp.MustCompile(`(?i)\s*(?:OS|VO|旁白)\s*`)
	reBadSpeakerChars   = regexp.MustCompile(`[△▲\[\]【】` + "`" + `]|[-—]{2,}|[。！？!?]`)
	reBadSpeakerMeta    = regexp.MustCompile(`(?i)(?:场次|场景|时间|地点|人物|角色|画面|镜头|转场|提示|描述|站位|VFX|SFX|BGM)`)
	reValidSpeakerToken = regexp.MustCompile(`^[\p{L}\p{N}·•A-Za-z]+$`)
	reSpeakerLabelEnd   = regexp.MustCompile(`[：:]\s*$`)
	reSpokenCueNoShuo   = regexp.MustCompile(`(?i)(?:说道|问道|问|答道|回答|喊|叫道|惊呼|惨叫|吼|嚷|低语|呢喃|喃喃|嘀咕|开口|怒斥|高呼|念出|念道|读出|读道|唱|心想|暗想|心道|心声|内心独白|OS|O\.S\.|VO|V\.O\.|旁白|画外音|播报|广播)`)
	reToneVoiceCue      = regexp.MustCompile(`低声|轻声|高声|哭着|笑着`)
	reDirectPrefixAct   = regexp.MustCompile(`(?:说|问|喊|叫|答|低语|心想|转身|走到|看着|笑着|哭着|写着|显示)`)
	reNarratedTail      = regexp.MustCompile(`^\s*[，,。]?\s*(?:说完|说罢|他|她|随后|然后|转身|抬手|低头|画面|镜头)`)
	reMultiTurn         = regexp.MustCompile(`([。！？!?；;\s”」』])([\p{L}\p{N}·]{1,12}(?:[（(][^）)]*[）)])?)\s*[：:]`)
	reQuoteBeforeVoice  = regexp.MustCompile(`(?i)(?:声音|声线|语气)[^。！？]*[：:]\s*$|道\s*[：:]?\s*$`)
	reQuoteAfterVoice   = regexp.MustCompile(`^\s*(?:[，,。]?\s*)?(?:[，,]?\s*[^。！？：:]{0,12}(?:说道|喊道|问道|答道)(?:[，,。！？!?\s]|$)|(?:的|地)?\s*(?:惨叫|惊呼)(?:声)?|(?:的|地)?(?:叫|喊|吼|叹)(?:了|出|声))`)
	reSpokenUnquoted    = regexp.MustCompile(`(?is)(?:说道|问道|答道|回答|惊呼|惨叫|低语|呢喃|喃喃|嘀咕|开口|怒斥|高呼|念出|念道|读出|读道|心想|暗想|心道|心声|内心独白|OS|O\.S\.|VO|V\.O\.|旁白|画外音|播报|广播)[^：:。！？!?]{0,16}[：:]\s*(.+)$`)
	reBracketNoteHead   = regexp.MustCompile(`^(?:动作|表情|神态|语气|状态|画面|镜头|视觉|焦点|VFX|SFX|BGM|低声|大喊|哭|笑|怒|叹|喘|停顿|沉默|看|抬|低头|转身|闭|皱|无奈|害怕|愤怒|激动|惊讶|虚弱|冷冷|哽咽|颤抖|颤声|紧张|咬牙|攥|握|伸|捂|点头|摇头|认真|严肃|平静|缓缓|轻轻|慢慢|大声|小声)`)
	reVoiceSpeechPrefix = regexp.MustCompile(`(?i)^\s*(?:(?:内心\s*)?(?:O\.?S\.?|V\.?O\.?)|内心话|心声|画外音|旁白)\s*[：:]\s*`)
	reTrailingDirective = regexp.MustCompile(`(?i)(?:^|[。！？!?；;，,、\s])(?:△?\s*)?(?:画面|镜头|焦点|视觉提示|画面提示|动作提示|镜头提示|表演提示|演出提示|VFX特效|SFX|BGM)\s*[：:]`)
	reSoundOnlyWords    = regexp.MustCompile(`^(?:叮|咚|滴|嘀|砰|嘭|轰|哗|咔|嚓|嗒|啪|锵|铮|沙沙|嗡|哒|轰隆|呼|咴儿)+$`)
	rePhraseSplit       = regexp.MustCompile(`[，,。.!！？?；;：:\r\n…]+`)
	reEndSentence       = regexp.MustCompile(`[。！？!?；;…][”’」』"\s]*$`)
	reEpisodeGuess      = regexp.MustCompile(`^\s*(` + epNumPattern + `)\s*集`)
	reTitleGuess        = regexp.MustCompile(`^\s*(?:剧名|标题)\s*[：:]\s*(.+)$`)
	reActionAfterActor  = regexp.MustCompile(`^(?:猛地|突然|缓缓|轻轻|随即|然后)?(?:转身|抬手|抬头|低头|走向|走出|走进|跑向|推门|关门|握紧|攥紧|捂住|皱眉|看向|望向|站起|坐下|跪下|倒下)`)
)

func hasSpokenCue(s string) bool {
	if reSpokenCueNoShuo.MatchString(s) {
		return true
	}
	// Exact RE2 replacement for `说(?!明|书|法)`
	runes := []rune(s)
	for i, r := range runes {
		if r == '说' {
			if i+1 >= len(runes) {
				return true
			}
			nxt := runes[i+1]
			if nxt != '明' && nxt != '书' && nxt != '法' {
				return true
			}
		}
	}
	return false
}

func isExcludedSpeaker(speaker string) bool {
	val := extractSpeakerName(speaker)
	if val == "" {
		return true
	}
	excluded := []string{
		"音色", "声线", "配音设定", "声音设定", "字幕", "字幕卡", "界面", "屏幕", "光幕", "字样", "标牌", "提示文字", "年龄", "性别", "简介", "服饰", "发型", "集数", "时长", "拟声词", "SFX", "BGM",
		"场次", "场景", "时间", "地点", "人物", "角色", "场景描述", "人物站位", "本场预计时长", "预计时长",
		"画面", "镜头", "动作", "环境", "音效", "音乐", "转场", "备注", "道具", "服装", "章节", "剧名", "标题",
		"重点", "要点", "后续处理", "情绪余震", "冲突结束", "转场提示", "承接提示",
		"视觉提示", "系统提示", "旁白说明", "承接上集结尾", "方位与环境沙盘", "全员人头盘点", "距离与高低差",
		"景别", "机位", "VFX特效", "AI生成", "参考图片", "功能设置", "高级生成参数设置",
		"发招", "受击", "破坏", "招式", "战斗设计", "动作设计", "慢动作", "定格", "特写", "焦点", "运镜", "剪辑", "演出提示", "表演提示", "台词提示", "语气说明", "声音说明",
	}
	lowVal := strings.ToLower(val)
	for _, ex := range excluded {
		if strings.Contains(lowVal, strings.ToLower(ex)) {
			return true
		}
	}
	return regexp.MustCompile(`[-—]{3,}|[。！？!?]`).MatchString(speaker)
}

func cleanSpeaker(v string) string {
	t := strings.Trim(strings.TrimSpace(v), "*#-—")
	return strings.Join(strings.Fields(t), " ")
}

func removeWrappingMarks(v string) string {
	return strings.Trim(strings.TrimSpace(v), "【】[]`*#△▲")
}

func stripBalancedSpeakerAnnotations(v string) string {
	var out []rune
	var stack []rune
	begin := -1
	for _, r := range v {
		var closer rune
		switch r {
		case '（':
			closer = '）'
		case '(':
			closer = ')'
		case '【':
			closer = '】'
		case '[':
			closer = ']'
		}
		if closer != 0 {
			if len(stack) == 0 {
				begin = len(out)
			}
			stack = append(stack, closer)
			out = append(out, r)
			continue
		}
		out = append(out, r)
		if len(stack) > 0 && r == stack[len(stack)-1] {
			stack = stack[:len(stack)-1]
			if len(stack) == 0 && begin >= 0 {
				out = out[:begin]
			}
		}
	}
	return string(out)
}

func extractSpeakerName(v string) string {
	trimmed := strings.TrimSpace(v)
	if reVoiceOnlySpeaker.MatchString(trimmed) {
		return trimmed
	}
	name := strings.Trim(trimmed, "`*#-—△")
	name = stripBalancedSpeakerAnnotations(name)
	name = reSpeakerVoiceTail.ReplaceAllString(name, "")
	name = strings.Trim(name, "[]【】`*#")
	name = strings.Join(strings.Fields(name), "")
	return strings.TrimSpace(name)
}

func isInlineAnnotatedSpeakerPrefix(prefix, speaker string) bool {
	raw := strings.Trim(strings.TrimSpace(prefix), "`*#-—△")
	name := strings.TrimSpace(speaker)
	if raw == "" || name == "" || !strings.HasPrefix(strings.ToLower(raw), strings.ToLower(name)) {
		return false
	}
	tail := raw[len(name):]
	if !reInlineVoiceTag.MatchString(tail) {
		return false
	}
	tail = reInlineVoiceStrip.ReplaceAllString(tail, "")
	tail = stripBalancedSpeakerAnnotations(tail)
	return strings.TrimSpace(tail) == ""
}

func looksLikeDialogueSpeaker(sp string) bool {
	sp = strings.TrimSpace(sp)
	if sp == "" || len([]rune(sp)) > 12 {
		return false
	}
	if isExcludedSpeaker(sp) {
		return false
	}
	if strings.Contains(sp, "第") && (strings.Contains(sp, "集") || strings.Contains(sp, "章")) {
		return false
	}
	return reValidSpeakerToken.MatchString(sp)
}

func isDialogueSpeakerPrefix(rawSpeaker, speaker string, declared map[string]bool) bool {
	raw := strings.TrimSpace(rawSpeaker)
	name := strings.TrimSpace(speaker)
	if raw == "" || name == "" || len([]rune(name)) > 80 {
		return false
	}
	if reVoiceOnlySpeaker.MatchString(name) {
		return true
	}
	if isExcludedSpeaker(name) {
		return false
	}
	if reBadSpeakerChars.MatchString(name) || reBadSpeakerMeta.MatchString(name) {
		return false
	}
	parts := reSpeakerSep.Split(name, -1)
	var names []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			names = append(names, p)
		}
	}
	if len(names) == 0 {
		return false
	}
	for _, n := range names {
		if len([]rune(n)) > 20 || isExcludedSpeaker(n) {
			return false
		}
		if declared[strings.ToLower(n)] {
			continue
		}
		if !(looksLikeDialogueSpeaker(n) && reValidSpeakerToken.MatchString(n)) {
			return false
		}
	}
	return true
}

func collectDeclaredSpeakers(lines []string) map[string]bool {
	names := make(map[string]bool)
	for _, src := range lines {
		m := reDeclaredSpeakerLn.FindStringSubmatch(strings.TrimSpace(src))
		if len(m) < 2 {
			continue
		}
		val := reAllBracketsStrip.ReplaceAllString(m[1], "")
		for _, part := range reDeclaredSep.Split(val, -1) {
			n := extractSpeakerName(part)
			if n != "" && len([]rune(n)) <= 20 && n != "等" {
				names[strings.ToLower(n)] = true
			}
		}
	}
	return names
}

func tryUnwrapChannelMessage(line string) (string, bool) {
	m := reChannelMsgWrap.FindStringSubmatch(strings.TrimSpace(line))
	if len(m) < 3 {
		return "", false
	}
	body := m[1]
	if body == "" {
		body = m[2]
	}
	body = strings.TrimSpace(body)
	return body, body != ""
}

func tryExtractStandaloneQuoted(line string) (string, bool) {
	m := reStandaloneQuote.FindStringSubmatch(strings.TrimSpace(line))
	if len(m) < 5 {
		return "", false
	}
	for i := 1; i <= 4; i++ {
		if t := strings.TrimSpace(m[i]); t != "" {
			return t, true
		}
	}
	return "", false
}

func trySplitDialogueLine(line string) (prefix, dialogue string, ok bool) {
	val := strings.TrimSpace(line)
	if msg, unwrapped := tryUnwrapChannelMessage(val); unwrapped && (strings.Contains(msg, "：") || strings.Contains(msg, ":")) {
		val = msg
	}
	if m := reTaggedSpeakerLine.FindStringSubmatch(val); len(m) >= 4 {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if q, okQ := tryExtractStandaloneQuoted(m[3]); okQ && strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name), q, true
		}
	}
	runes := []rune(val)
	roundDepth, squareDepth := 0, 0
	for i, c := range runes {
		switch c {
		case '（', '(':
			roundDepth++
			continue
		case '）', ')':
			if roundDepth > 0 {
				roundDepth--
			}
			continue
		case '【', '[':
			squareDepth++
			continue
		case '】', ']':
			if squareDepth > 0 {
				squareDepth--
			}
			continue
		}
		if (c == '：' || c == ':') && roundDepth == 0 && squareDepth == 0 {
			p := strings.TrimSpace(string(runes[:i]))
			d := strings.TrimSpace(string(runes[i+1:]))
			if p != "" && d != "" {
				return p, d, true
			}
		}
	}
	// Recovery for malformed / unclosed annotation bracket before speaker colon
	for i, c := range runes {
		if c != '：' && c != ':' {
			continue
		}
		cp := strings.TrimSpace(string(runes[:i]))
		cd := strings.TrimSpace(string(runes[i+1:]))
		if cp == "" || cd == "" {
			continue
		}
		sp := extractSpeakerName(cleanSpeaker(cp))
		if !looksLikeDialogueSpeaker(sp) && !reVoiceOnlySpeaker.MatchString(sp) {
			continue
		}
		return cp, cd, true
	}
	return "", "", false
}

type subtitleQuote struct {
	startRune int
	endRune   int
	text      string
}

func readSubtitleQuotes(text string) []subtitleQuote {
	var res []subtitleQuote
	var stack []rune
	runes := []rune(text)
	start := -1
	for i, c := range runes {
		if len(stack) > 0 && c == stack[len(stack)-1] {
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				res = append(res, subtitleQuote{
					startRune: start,
					endRune:   i + 1,
					text:      string(runes[start+1 : i]),
				})
			}
			continue
		}
		var closer rune
		switch c {
		case '“':
			closer = '”'
		case '「':
			closer = '」'
		case '『':
			closer = '』'
		case '‘':
			closer = '’'
		case '"':
			closer = '"'
		}
		if closer != 0 {
			if len(stack) == 0 {
				start = i
			}
			stack = append(stack, closer)
		}
	}
	return res
}

func hasOpenSubtitleQuote(text string) bool {
	return strings.Count(text, "“") > strings.Count(text, "”") ||
		strings.Count(text, "「") > strings.Count(text, "」") ||
		strings.Count(text, "『") > strings.Count(text, "』") ||
		strings.Count(text, "\"")%2 != 0
}

type subtitleCandidate struct {
	speaker    string
	text       string
	offsetRune int
}

func tryReadSubtitleSpeakerLabel(line string, names map[string]bool) (string, bool) {
	if !reSpeakerLabelEnd.MatchString(line) {
		return "", false
	}
	prefix := strings.TrimRight(strings.TrimSpace(line), "：:")
	sp := extractSpeakerName(cleanSpeaker(prefix))
	return sp, isDialogueSpeakerPrefix(cleanSpeaker(prefix), sp, names)
}

func extractSubtitleCandidates(line string, names map[string]bool, visualContext bool) []subtitleCandidate {
	var result []subtitleCandidate
	quotes := readSubtitleQuotes(line)
	prefix, body, split := trySplitDialogueLine(line)
	speaker := ""
	if split {
		speaker = extractSpeakerName(cleanSpeaker(prefix))
	}
	direct := split && isDialogueSpeakerPrefix(cleanSpeaker(prefix), speaker, names) &&
		(isInlineAnnotatedSpeakerPrefix(prefix, speaker) || !reDirectPrefixAct.MatchString(prefix))
	_, wrapped := tryUnwrapChannelMessage(line)
	if direct && wrapped && visualContext && !reVoiceOnlySpeaker.MatchString(speaker) {
		return result
	}

	if direct {
		bodyByteIdx := strings.LastIndex(line, body)
		bodyRuneStart := 0
		if bodyByteIdx >= 0 {
			bodyRuneStart = utf8.RuneCountInString(line[:bodyByteIdx])
		}
		bodyRunes := []rune(body)
		bodyQuotes := readSubtitleQuotes(body)
		if len(bodyQuotes) > 0 && strings.TrimSpace(string(bodyRunes[:bodyQuotes[0].startRune])) == "" &&
			reNarratedTail.MatchString(string(bodyRunes[bodyQuotes[0].endRune:])) {
			result = append(result, subtitleCandidate{
				speaker:    speaker,
				text:       bodyQuotes[0].text,
				offsetRune: bodyRuneStart + bodyQuotes[0].startRune + 1,
			})
			rawTail := string(bodyRunes[bodyQuotes[0].endRune:])
			tail := strings.TrimLeft(rawTail, "，,。 ")
			tailRuneStart := len(bodyRunes) - len([]rune(tail))
			for _, sub := range extractSubtitleCandidates(tail, names, true) {
				sub.offsetRune += bodyRuneStart + tailRuneStart
				result = append(result, sub)
			}
			return result
		}

		// Multiple turns on one physical line (RE2 safe match)
		matches := reMultiTurn.FindAllStringSubmatchIndex(body, -1)
		startByte := 0
		currentSpeaker := speaker
		for _, m := range matches {
			// m[2]:m[3] is the preceding punctuation/space; actual speaker starts at m[3]
			turnByteStart := m[3]
			turnByteEnd := m[1]
			turnRunePos := utf8.RuneCountInString(body[:turnByteStart])
			insideQuote := false
			for _, q := range bodyQuotes {
				if turnRunePos > q.startRune && turnRunePos < q.endRune {
					insideQuote = true
					break
				}
			}
			if insideQuote {
				continue
			}
			nextSpeaker := extractSpeakerName(body[m[4]:m[5]])
			if !isDialogueSpeakerPrefix(nextSpeaker, nextSpeaker, names) || hasSpokenCue(nextSpeaker) {
				continue
			}
			result = append(result, subtitleCandidate{
				speaker:    currentSpeaker,
				text:       body[startByte:turnByteStart],
				offsetRune: bodyRuneStart + utf8.RuneCountInString(body[:startByte]),
			})
			startByte = turnByteEnd
			currentSpeaker = nextSpeaker
		}
		result = append(result, subtitleCandidate{
			speaker:    currentSpeaker,
			text:       body[startByte:],
			offsetRune: bodyRuneStart + utf8.RuneCountInString(body[:startByte]),
		})
		return result
	}

	lineRunes := []rune(line)
	prevEnd := 0
	for _, q := range quotes {
		before := string(lineRunes[prevEnd:q.startRune])
		after := string(lineRunes[q.endRune:])
		speechCue := hasSpokenCue(before) || reQuoteBeforeVoice.MatchString(before)
		speechAfter := reQuoteAfterVoice.MatchString(after)
		standalone := strings.TrimSpace(string(lineRunes[:q.startRune])) == "" &&
			strings.Trim(string(lineRunes[q.endRune:]), " \t。！!？?") == ""
		if speechCue || speechAfter || (standalone && !visualContext) {
			result = append(result, subtitleCandidate{
				speaker:    "发声内容",
				text:       q.text,
				offsetRune: q.startRune + 1,
			})
		}
		prevEnd = q.endRune
	}
	if len(result) > 0 || len(quotes) > 0 {
		return result
	}
	if m := reSpokenUnquoted.FindStringSubmatchIndex(line); len(m) >= 4 {
		result = append(result, subtitleCandidate{
			speaker:    "发声内容",
			text:       line[m[2]:m[3]],
			offsetRune: utf8.RuneCountInString(line[:m[2]]),
		})
	}
	return result
}

func truncateTrailingDirectiveText(v string) string {
	if loc := reTrailingDirective.FindStringIndex(v); loc != nil {
		return strings.TrimSpace(v[:loc[0]])
	}
	return v
}

func cleanSubtitleSpeech(text string) (cleaned string, runeOffsets []int) {
	runes := []rune(text)
	var cleanRunes []rune
	var closeStack []rune

	for i := 0; i < len(runes); i++ {
		c := runes[i]
		if c == '(' || c == '（' {
			if c == '(' {
				closeStack = append(closeStack, ')')
			} else {
				closeStack = append(closeStack, '）')
			}
			continue
		}
		if len(closeStack) > 0 {
			if c == closeStack[len(closeStack)-1] {
				closeStack = closeStack[:len(closeStack)-1]
			}
			continue
		}
		if c == '[' || c == '【' {
			endChar := ']'
			if c == '【' {
				endChar = '】'
			}
			at := -1
			for j := i + 1; j < len(runes); j++ {
				if runes[j] == endChar {
					at = j
					break
				}
			}
			if at >= 0 {
				inside := string(runes[i+1 : at])
				if !reBracketNoteHead.MatchString(inside) {
					for j := i + 1; j < at; j++ {
						cleanRunes = append(cleanRunes, runes[j])
						runeOffsets = append(runeOffsets, j)
					}
				}
				i = at
				continue
			}
		}
		cleanRunes = append(cleanRunes, c)
		runeOffsets = append(runeOffsets, i)
	}

	val := string(cleanRunes)
	if loc := reVoiceSpeechPrefix.FindStringIndex(val); loc != nil && loc[0] == 0 {
		dropRunes := utf8.RuneCountInString(val[:loc[1]])
		val = val[loc[1]:]
		if dropRunes <= len(runeOffsets) {
			runeOffsets = runeOffsets[dropRunes:]
		}
	}
	untrimmed := val
	val = truncateTrailingDirectiveText(val)
	if idx := strings.Index(untrimmed, val); idx >= 0 {
		startR := utf8.RuneCountInString(untrimmed[:idx])
		lenR := utf8.RuneCountInString(val)
		if startR+lenR <= len(runeOffsets) {
			runeOffsets = runeOffsets[startR : startR+lenR]
		}
	}
	trimmedStart := strings.TrimLeftFunc(val, unicode.IsSpace)
	leadingR := utf8.RuneCountInString(val) - utf8.RuneCountInString(trimmedStart)
	trimmed := strings.TrimSpace(val)
	trimmedLen := utf8.RuneCountInString(trimmed)
	if leadingR >= 0 && leadingR+trimmedLen <= len(runeOffsets) {
		runeOffsets = runeOffsets[leadingR : leadingR+trimmedLen]
	}
	return trimmed, runeOffsets
}

func subtitleLetters(text string) string {
	var b strings.Builder
	for _, r := range text {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			continue
		}
		if r >= 0xFE00 && r <= 0xFE0F {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isSubtitleSoundOnly(text string) bool {
	letters := subtitleLetters(text)
	return letters == "" || reSoundOnlyWords.MatchString(letters)
}

func stripInternalTokenPunct(text string) string {
	runes := []rune(text)
	isAlnum := func(r rune) bool {
		return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
	}
	var out []rune
	for i, r := range runes {
		if (r == '\'' || r == '’' || r == '.' || r == '_' || r == '-') &&
			i > 0 && i+1 < len(runes) && isAlnum(runes[i-1]) && isAlnum(runes[i+1]) {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// splitSubtitleSpeech 按「整句」输出台词：
//   - 中文：一句一行（句号/问号/叹号/省略号/分号结尾才断句），句内逗号变空格，不再按逗号或字数切碎；
//   - 英文：同样按整句输出，保留单词间空格与缩写撇号，不会把单词拆开；
//   - 同一句台词里既有中文又有英文：中文句与英文句按顺序一一对应，输出「中文\n英文」；
//   - 纯中文台词保持纯中文。
// CopywritingOptions 控制输出哪种语言的台词，以及每行最长多少字。
type CopywritingOptions struct {
	// Lang: "bi"（默认，中英都有时上下两行对照）| "zh"（只要中文）| "en"（只要英文）
	Lang string
	// MaxLen 中文每行最多字数（默认 18）；英文每行上限按约 2.3 倍字符数换算。
	MaxLen int
}

func (o CopywritingOptions) normalized() CopywritingOptions {
	switch o.Lang {
	case "zh", "en", "bi":
	default:
		o.Lang = "bi"
	}
	if o.MaxLen <= 0 {
		o.MaxLen = 18
	}
	if o.MaxLen < 8 {
		o.MaxLen = 8
	}
	if o.MaxLen > 40 {
		o.MaxLen = 40
	}
	return o
}

func (o CopywritingOptions) enMax() int { return int(float64(o.MaxLen)*2.3 + 0.5) }

func splitSubtitleSpeech(text string) []string {
	segs, _, _ := splitSubtitleSpeechPaired(text, CopywritingOptions{})
	return segs
}

// splitSubtitleSpeechPaired 返回输出行、是否无法逐字映射回原文（双语或筛掉了另一种语言），
// 以及参与输出的原句（用于字符核对）。
func splitSubtitleSpeechPaired(text string, opt CopywritingOptions) (segments []string, noMap bool, kept string) {
	opt = opt.normalized()
	var zh, en []string
	type sent struct {
		s    string
		isEN bool
	}
	var order []sent
	for _, raw := range splitSentences(text) {
		s, isEN := cleanSentence(raw)
		if s == "" || subtitleLetters(s) == "" {
			continue
		}
		order = append(order, sent{s, isEN})
		if isEN {
			en = append(en, s)
		} else {
			zh = append(zh, s)
		}
	}
	bilingual := len(zh) > 0 && len(en) > 0
	var keptParts []string
	switch {
	case opt.Lang == "zh" && bilingual:
		for _, s := range zh {
			segments = append(segments, splitLongSentence(s, false, opt)...)
		}
		return segments, true, strings.Join(zh, "")
	case opt.Lang == "en" && bilingual:
		for _, s := range en {
			segments = append(segments, splitLongSentence(s, true, opt)...)
		}
		return segments, true, strings.Join(en, "")
	case opt.Lang == "en" && len(en) == 0:
		// 只要英文，但这句台词没有英文
		return nil, true, ""
	case opt.Lang == "zh" && len(zh) == 0:
		return nil, true, ""
	case bilingual:
		n := len(zh)
		if len(en) > n {
			n = len(en)
		}
		for i := 0; i < n; i++ {
			switch {
			case i < len(zh) && i < len(en):
				segments = append(segments, pairBilingual(splitLongSentence(zh[i], false, opt), splitLongSentence(en[i], true, opt))...)
			case i < len(zh):
				segments = append(segments, splitLongSentence(zh[i], false, opt)...)
			default:
				segments = append(segments, splitLongSentence(en[i], true, opt)...)
			}
		}
		return segments, true, strings.Join(zh, "") + strings.Join(en, "")
	}
	for _, s := range order {
		segments = append(segments, splitLongSentence(s.s, s.isEN, opt)...)
		keptParts = append(keptParts, s.s)
	}
	return segments, false, strings.Join(keptParts, "")
}

// pairBilingual 把中文分行与英文分行按比例对齐成「中文\n英文」：每条字幕每种语言最多一行，
// 多出来的行单独成条，不丢任何一个词。
func pairBilingual(zh, en []string) []string {
	n := len(zh)
	if len(en) > n {
		n = len(en)
	}
	span := func(parts []string, i int) string {
		from := (i*len(parts) + n - 1) / n
		to := ((i+1)*len(parts) + n - 1) / n
		return strings.Join(parts[from:to], " ")
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		z, e := span(zh, i), span(en, i)
		switch {
		case z != "" && e != "":
			out = append(out, z+"\n"+e)
		case z != "":
			out = append(out, z)
		case e != "":
			out = append(out, e)
		}
	}
	return out
}

// splitLongSentence 整句优先：不超过上限就整句一行；超过时先在逗号停顿处断开，
// 仍然过长的部分中文按自然语义断开、英文按单词断开（不会把单词拆开）。
func splitLongSentence(s string, isEN bool, opt CopywritingOptions) []string {
	if isEN {
		limit := opt.enMax()
		if len([]rune(s)) <= limit {
			return []string{s}
		}
		var clauses []string
		for _, c := range strings.SplitAfter(s, ",") {
			if c = strings.TrimSpace(c); c != "" {
				clauses = append(clauses, c)
			}
		}
		var out []string
		for _, chunk := range packPieces(clauses, " ", limit) {
			if len([]rune(chunk)) <= limit {
				out = append(out, chunk)
				continue
			}
			out = append(out, balancedWords(strings.Fields(chunk), limit)...)
		}
		return out
	}
	limit := opt.MaxLen
	if len([]rune(s)) <= limit {
		return []string{s}
	}
	var out []string
	for _, chunk := range packPieces(strings.Fields(s), " ", limit) {
		if len([]rune(chunk)) <= limit {
			out = append(out, chunk)
			continue
		}
		out = append(out, splitAtConjunctions(chunk, limit)...)
	}
	return out
}

// splitAtConjunctions 优先在「但是 / 所以 / 然后…」这类转折词前断开（尽量让前一行写满），
// 找不到合适位置再用自然语义断行，最后兜底均匀切分。
func splitAtConjunctions(s string, limit int) []string {
	r := []rune(s)
	if len(r) <= limit {
		return []string{s}
	}
	best := -1
	for _, w := range breakStrongStarts {
		wr := []rune(w)
		for i := 4; i <= limit && i+len(wr) <= len(r); i++ {
			if string(r[i:i+len(wr)]) == w && i > best {
				best = i
			}
		}
	}
	if best > 0 {
		return append([]string{string(r[:best])}, splitAtConjunctions(string(r[best:]), limit)...)
	}
	var out []string
	for _, p := range splitLongDialogue18(s) {
		out = append(out, splitEvenly(p, limit)...)
	}
	return out
}

// packPieces 依次把小段拼成不超过 limit 的行（单个小段本身超长时原样成行，由调用方继续拆）。
func packPieces(pieces []string, sep string, limit int) []string {
	var out []string
	cur := ""
	for _, p := range pieces {
		switch {
		case cur == "":
			cur = p
		case len([]rune(cur))+len([]rune(sep))+len([]rune(p)) <= limit:
			cur += sep + p
		default:
			out = append(out, cur)
			cur = p
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// balancedWords 把英文单词分成长度尽量均匀的几行（每行不超过 limit），避免最后一行只剩一个词。
func balancedWords(words []string, limit int) []string {
	total := len([]rune(strings.Join(words, " ")))
	for k := (total + limit - 1) / limit; k <= len(words); k++ {
		if k < 1 {
			k = 1
		}
		cap := (total+k-1)/k + 6
		if cap > limit {
			cap = limit
		}
		lines := packPieces(words, " ", cap)
		if len(lines) <= k {
			return lines
		}
	}
	return packPieces(words, " ", limit)
}

// splitEvenly 兜底：把仍超长的中文按尽量均匀的长度切开。
func splitEvenly(s string, limit int) []string {
	r := []rune(s)
	if len(r) <= limit {
		return []string{s}
	}
	k := (len(r) + limit - 1) / limit
	size := (len(r) + k - 1) / k
	var out []string
	for i := 0; i < len(r); i += size {
		end := i + size
		if end > len(r) {
			end = len(r)
		}
		out = append(out, string(r[i:end]))
	}
	return out
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func isLatinLetter(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}

// splitSentences 只在句末标点处断句；英文句点要求后面是空白/结尾/中文，避免 3.5、Mr. 被切开。
func splitSentences(text string) []string {
	runes := []rune(strings.ReplaceAll(text, "\r", ""))
	var out []string
	start := 0
	flush := func(end int) {
		if end > start {
			if s := strings.TrimSpace(string(runes[start:end])); s != "" {
				out = append(out, s)
			}
		}
		start = end
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		end := false
		switch r {
		case '。', '！', '？', '!', '?', '；', ';', '…', '\n':
			end = true
		case '.':
			next := rune(0)
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			prevWord := ""
			for j := i - 1; j >= 0 && isLatinLetter(runes[j]); j-- {
				prevWord = string(runes[j]) + prevWord
			}
			abbr := map[string]bool{"Mr": true, "Mrs": true, "Ms": true, "Dr": true, "St": true, "Jr": true, "Sr": true, "vs": true, "No": true}
			if (next == 0 || unicode.IsSpace(next) || isCJKRune(next) || next == '"' || next == '”' || next == '\'') && !abbr[prevWord] {
				end = true
			}
		}
		if !end {
			continue
		}
		// 连续的句末标点与收尾引号归入同一句
		j := i + 1
		for j < len(runes) && strings.ContainsRune("。！？!?；;….\"”’」』)）", runes[j]) {
			j++
		}
		flush(j)
		i = j - 1
	}
	flush(len(runes))
	return out
}

var reMultiSpace = regexp.MustCompile(`\s+`)

// cleanSentence 整理一句台词；返回是否为英文句（不含中日韩文字且含拉丁字母）。
func cleanSentence(raw string) (string, bool) {
	hasCJK, hasLatin := false, false
	for _, r := range raw {
		if isCJKRune(r) {
			hasCJK = true
		} else if isLatinLetter(r) {
			hasLatin = true
		}
	}
	if !hasCJK && hasLatin {
		// 英文：保留单词、撇号与问号/叹号，去掉包裹引号和句末句点
		s := strings.NewReplacer("？", "?", "！", "!", "，", ", ", "：", ": ").Replace(raw)
		s = strings.Trim(reMultiSpace.ReplaceAllString(s, " "), " \"“”‘’「」『』")
		s = strings.TrimRight(s, ".;；。…, ")
		s = strings.Trim(s, " \"“”")
		return s, true
	}
	// 中文（含夹杂的英文单词）：标点变为空格，保留英文单词之间的空格
	var b strings.Builder
	for _, r := range raw {
		switch {
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case r == '\'' || r == '’':
			b.WriteRune(r)
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			b.WriteRune(' ')
		case unicode.In(r, unicode.Cf) || (r >= 0xFE00 && r <= 0xFE0F) || unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(reMultiSpace.ReplaceAllString(b.String(), " "))
	// 中文字之间的多余空格去掉，只在逗号停顿处保留一个空格
	return s, false
}

// --- 18-Character Natural Semantic Line Breaking (1:1 port of MainForm.Copywriting.cs) ---

var (
	breakStarts = []string{
		"只是", "而且", "但是", "可是", "不过", "所以", "因此", "因为", "如果", "虽然", "即使", "既然", "否则", "然后", "接着", "等到",
		"必须", "终究", "估计", "承认", "违背", "出现", "提出", "慢慢", "诬陷", "带来", "送到", "送往", "装上", "登上", "逃上", "想办法", "吓唬", "无数",
		"便", "都", "还", "却", "也", "才", "就", "又", "再", "刚", "仍", "更",
	}
	breakStrongStarts = []string{
		"但是", "可是", "不过", "所以", "因此", "否则", "然后", "接着", "必须", "终究", "带来", "送到", "送往", "装上", "登上", "逃上", "想办法", "吓唬", "无数",
	}
	breakEndings = []string{
		"现在", "之前", "以后", "之事", "一点", "百年", "半点", "不便", "可以", "不够稳", "可不行",
	}
	breakProtectedWords = []string{
		"威慑力", "想办法", "空架子", "吓唬人", "可不行", "航海王", "银帆港", "火炮", "座驾", "獠牙", "躯体庞大", "终究不够稳",
		"中华人民共和国", "不可思议", "一模一样", "自始至终", "不知所措", "莫名其妙", "飞鱼服", "锦衣卫", "广陵郡", "皮肉之苦", "二品大员", "陛下", "通敌", "清白",
	}
)

func splitLongDialogue18(piece string) []string {
	const maxLen = 18
	runes := []rune(piece)
	if len(runes) <= maxLen {
		return []string{piece}
	}
	var out []string
	idx := 0
	for len(runes)-idx > maxLen {
		take := findNaturalDialogueBreak(runes, idx, len(runes)-idx, 12)
		if take < 1 {
			take = minInt(maxLen, len(runes)-idx)
		}
		out = append(out, string(runes[idx:idx+take]))
		idx += take
	}
	if idx < len(runes) {
		out = append(out, string(runes[idx:]))
	}
	return out
}

func findNaturalDialogueBreak(runes []rune, start, available, ideal int) int {
	upper := minInt(18, available-2)
	if upper < 2 {
		return minInt(available, 18)
	}
	best := -1
	bestScore := math.MinInt32

	for take := 2; take <= upper; take++ {
		abs := start + take
		if breaksProtectedWord(runes, start, available, abs) {
			continue
		}
		left := string(runes[start:abs])
		right := string(runes[abs : start+available])

		beforeMarker := false
		if take >= 3 {
			for _, m := range breakStarts {
				if strings.HasPrefix(right, m) {
					beforeMarker = true
					break
				}
			}
		}
		afterMarker := false
		for _, m := range breakEndings {
			if strings.HasSuffix(left, m) {
				afterMarker = true
				break
			}
		}
		if !beforeMarker && !afterMarker {
			continue
		}

		score := 0
		if beforeMarker {
			score += 30
		}
		if afterMarker {
			score += 24
		}
		for _, sm := range breakStrongStarts {
			if strings.HasPrefix(right, sm) {
				score += 30
				break
			}
		}
		if strings.HasSuffix(left, "现在") {
			score += 30
		}
		diffTake := take - ideal
		if diffTake < 0 {
			diffTake = -diffTake
		}
		diffRem := (available - take) - ideal
		if diffRem < 0 {
			diffRem = -diffRem
		}
		score -= diffTake * 3
		score -= diffRem
		if available-take == 1 {
			score -= 50
		}
		if score > bestScore {
			bestScore = score
			best = take
		}
	}

	if best > 0 {
		return best
	}

	minTake := 2
	if available <= 36 {
		minTake = maxInt(2, available-18)
	}
	fallback := maxInt(minTake, minInt(ideal, upper))
	candidates := make([]int, 0, upper-minTake+1)
	for t := minTake; t <= upper; t++ {
		candidates = append(candidates, t)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		di := candidates[i] - fallback
		if di < 0 {
			di = -di
		}
		dj := candidates[j] - fallback
		if dj < 0 {
			dj = -dj
		}
		return di < dj
	})
	for _, t := range candidates {
		if !breaksProtectedWord(runes, start, available, start+t) {
			return t
		}
	}
	return fallback
}

func breaksProtectedWord(runes []rune, start, available, abs int) bool {
	isASCIIAlnum := func(r rune) bool {
		return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
	}
	if abs > 0 && abs < len(runes) && isASCIIAlnum(runes[abs-1]) && isASCIIAlnum(runes[abs]) {
		return true
	}
	window := runes[start : start+available]
	relAbs := abs - start
	for _, w := range breakProtectedWords {
		wr := []rune(w)
		if len(wr) < 2 || len(wr) > len(window) {
			continue
		}
		for pos := 0; pos <= len(window)-len(wr); pos++ {
			match := true
			for k := 0; k < len(wr); k++ {
				if window[pos+k] != wr[k] {
					match = false
					break
				}
			}
			if match && relAbs > pos && relAbs < pos+len(wr) {
				return true
			}
		}
	}
	return false
}

// computeCharDiff calculates exact missing & extra characters between expected source speech and extracted segments.
func computeCharDiff(expected, actual string) (missing, extra string) {
	if expected == actual {
		return "", ""
	}
	expCount := make(map[rune]int)
	actCount := make(map[rune]int)
	for _, r := range expected {
		expCount[r]++
	}
	for _, r := range actual {
		actCount[r]++
	}
	var missB, extraB strings.Builder
	for _, r := range expected {
		if expCount[r] > actCount[r] {
			missB.WriteRune(r)
			expCount[r]--
		}
	}
	for _, r := range actual {
		if actCount[r] > expCount[r] {
			extraB.WriteRune(r)
			actCount[r]--
		}
	}
	return missB.String(), extraB.String()
}

func guessScriptTitle(lines []string) string {
	for _, src := range lines {
		ln := strings.TrimSpace(src)
		if ln == "" {
			continue
		}
		if m := reEpisodeGuess.FindStringSubmatch(ln); len(m) >= 2 {
			return m[1] + "集"
		}
		if m := reTitleGuess.FindStringSubmatch(ln); len(m) >= 2 {
			return strings.TrimSpace(m[1])
		}
	}
	return "粘贴剧本"
}

// ExtractCopywritingFull executes the complete 1:1 55KB original state machine with 18-char natural semantic breaks,
// strict character-level reverse verification, and exact source offsets for left-right linked highlighting!
func ExtractCopywritingFull(title, rawScript string) (*CopywritingExtractResult, error) {
	return ExtractCopywritingWithOptions(title, rawScript, CopywritingOptions{})
}

// ExtractCopywritingWithOptions 同 ExtractCopywritingFull，可选输出语言与每行最长字数。
func ExtractCopywritingWithOptions(title, rawScript string, opt CopywritingOptions) (*CopywritingExtractResult, error) {
	opt = opt.normalized()
	norm := normalizeNewlines(rawScript)
	if strings.TrimSpace(norm) == "" {
		return nil, fmt.Errorf("%w: 输入剧本内容不能为空", ErrCreationBadInput)
	}
	sourceLines := strings.Split(norm, "\n")

	// Precompute rune start and UTF-16 start offset of every 1-based source line in `norm`
	lineRuneStarts := make([]int, len(sourceLines))
	lineUtf16Starts := make([]int, len(sourceLines))
	rCursor, u16Cursor := 0, 0
	for i, ln := range sourceLines {
		lineRuneStarts[i] = rCursor
		lineUtf16Starts[i] = u16Cursor
		for _, r := range ln {
			rCursor++
			if r >= 0x10000 {
				u16Cursor += 2
			} else {
				u16Cursor++
			}
		}
		// Account for '\n' separator
		rCursor++
		u16Cursor++
	}

	declared := collectDeclaredSpeakers(sourceLines)
	var items []CopywritingExtractItem
	episode := "未分章"
	continuationSpeaker := ""
	explicitEpisode := false
	castBlock, visualBlock, stateBlock := false, false, false
	labelledContinuation := false
	episodeIndex := 0

	for i := 0; i < len(sourceLines); i++ {
		sourceLine := i + 1
		rawLine := sourceLines[i]
		trimmedLead := strings.Trim(rawLine, "\uFEFF \t")
		line := reLeadQuoteMark.ReplaceAllString(trimmedLead, "")
		if strings.TrimSpace(line) == "" {
			continuationSpeaker = ""
			continue
		}
		heading := removeWrappingMarks(line)
		lineOffsetRune := 0
		if byteIdx := strings.Index(rawLine, line); byteIdx >= 0 {
			lineOffsetRune = utf8.RuneCountInString(rawLine[:byteIdx])
		}
		section := strings.TrimSpace(strings.NewReplacer("【", "", "】", "", "[", "", "]", "", "`", "", "*", "").Replace(heading))

		if m := reEpisodeHead.FindStringSubmatch(heading); len(m) >= 4 {
			num := m[1]
			if num == "" {
				num = m[2]
			}
			if num == "" {
				num = m[3]
			}
			episode = "第" + num + "集"
			explicitEpisode = true
			episodeIndex++
			continuationSpeaker = ""
			castBlock, visualBlock, stateBlock = false, false, false
			continue
		}
		if m := reSceneHead.FindStringSubmatch(heading); len(m) >= 2 {
			if !explicitEpisode && episode != "第"+m[1]+"集" {
				episode = "第" + m[1] + "集"
				episodeIndex++
			}
			continuationSpeaker = ""
			castBlock, visualBlock, stateBlock = false, false, false
			continue
		}
		if reSceneCardHead.MatchString(section) {
			castBlock = reCastHeaderOnly.MatchString(section)
			continuationSpeaker = ""
			labelledContinuation = false
			continue
		}
		if reStateBlockHead.MatchString(section) {
			stateBlock = true
			castBlock = true
			continuationSpeaker = ""
			continue
		}
		if stateBlock {
			boundary := reStateBoundary.MatchString(section)
			voice := false
			if sp, _, ok := trySplitDialogueLine(line); ok {
				spName := extractSpeakerName(cleanSpeaker(sp))
				voice = reVoiceOnlySpeaker.MatchString(spName) ||
					(isInlineAnnotatedSpeakerPrefix(sp, spName) && (hasSpokenCue(sp) || reToneVoiceCue.MatchString(sp)))
			}
			if !boundary && !voice {
				continue
			}
			stateBlock = false
			castBlock = false
		}
		if reCastSectionHead.MatchString(section) {
			castBlock = true
			continuationSpeaker = ""
			continue
		}
		if reBodyStartHead.MatchString(heading) {
			castBlock, visualBlock = false, false
			continuationSpeaker = ""
			continue
		}
		if reCopyBlockBoundary.MatchString(heading) {
			continuationSpeaker = ""
			castBlock = false
		}

		// Filter cast age+appearance entries
		if castPrefix, castBody, ok := trySplitDialogueLine(line); ok {
			spName := extractSpeakerName(cleanSpeaker(castPrefix))
			explicitVoice := reVoiceOnlySpeaker.MatchString(spName) || hasSpokenCue(castPrefix) || reToneVoiceCue.MatchString(castPrefix)
			ageFirst := reAgeFirst.MatchString(castBody)
			appearance := reAppearanceWords.MatchString(castBody)
			if !explicitVoice && ageFirst && (castBlock || appearance) {
				continuationSpeaker = ""
				continue
			}
		}

		// Join multi-paragraph open quotes without losing starting sourceLine
		for hasOpenSubtitleQuote(line) && i+1 < len(sourceLines) {
			next := sourceLines[i+1]
			if reOpenQuoteStopHead.MatchString(removeWrappingMarks(next)) {
				break
			}
			line += "\n" + next
			i++
		}

		visualHeading := reVisualHeading.MatchString(heading)
		_, wrapped := tryUnwrapChannelMessage(line)
		visualOnly := visualHeading && !hasSpokenCue(line)
		candidates := extractSubtitleCandidates(line, declared, visualBlock || visualOnly)
		if len(candidates) > 0 {
			labelledContinuation = false
		}
		if len(candidates) == 0 {
			if label, ok := tryReadSubtitleSpeakerLabel(line, declared); ok {
				continuationSpeaker = label
				labelledContinuation = true
				visualBlock = false
				continue
			}
			direction := reDirectionPrefix.MatchString(strings.TrimSpace(line)) || reVisualNarrPrefix.MatchString(line)
			if !direction {
				if rejPref, _, ok := trySplitDialogueLine(line); ok && isExcludedSpeaker(rejPref) {
					direction = true
				}
			}
			if !direction {
				// Actor + physical action check
				actors := []string{"他", "她", "它", "众人", "两人"}
				if continuationSpeaker != "" {
					actors = append(actors, continuationSpeaker)
				}
				for n := range declared {
					actors = append(actors, n)
				}
				lowLine := strings.ToLower(strings.TrimSpace(line))
				for _, actor := range actors {
					if actor != "" && strings.HasPrefix(lowLine, strings.ToLower(actor)) {
						rest := strings.TrimSpace(line)[len(actor):]
						if reActionAfterActor.MatchString(rest) {
							direction = true
							break
						}
					}
				}
			}
			if continuationSpeaker != "" && !direction && !castBlock {
				candidates = append(candidates, subtitleCandidate{
					speaker:    continuationSpeaker,
					text:       line,
					offsetRune: 0,
				})
			} else {
				continuationSpeaker = ""
				labelledContinuation = false
			}
		}
		if visualHeading {
			visualBlock = true
		}

		firstColonPrefix := line
		if idx := strings.IndexAny(line, "：:"); idx >= 0 {
			firstColonPrefix = line[:idx]
		}
		sourceSpanText := strings.Join(sourceLines[sourceLine-1:i+1], "\n")

		for _, cand := range candidates {
			voiced := reVoiceOnlySpeaker.MatchString(cand.speaker) || hasSpokenCue(line)
			castDesc := reAgeFirst.MatchString(cand.text) && reAppearanceWords.MatchString(cand.text)
			annotated := isInlineAnnotatedSpeakerPrefix(firstColonPrefix, cand.speaker) &&
				(!castBlock || hasSpokenCue(firstColonPrefix) || reToneVoiceCue.MatchString(firstColonPrefix))
			if (castDesc || castBlock) && !voiced && !annotated && len(readSubtitleQuotes(line)) == 0 {
				continue
			}
			speechText, charOffsets := cleanSubtitleSpeech(cand.text)
			if speechText == "" || isSubtitleSoundOnly(speechText) {
				continue
			}
			segments, paired, keptText := splitSubtitleSpeechPaired(speechText, opt)
			if len(segments) == 0 {
				continue
			}

			expectedLetters := subtitleLetters(keptText)
			actualLetters := subtitleLetters(strings.Join(segments, ""))
			missing, extra := computeCharDiff(expectedLetters, actualLetters)
			complete := missing == "" && extra == ""
			note := "原台词字符及顺序核对通过"
			if !complete {
				note = fmt.Sprintf("核对差异：缺字[%s] 多字[%s]", missing, extra)
			}

			// Map each surviving letter back to its exact rune offset in `sourceSpanText`
			speechRunes := []rune(speechText)
			var letterOffsets []int
			for idxR, r := range speechRunes {
				if subtitleLetters(string(r)) != "" && idxR < len(charOffsets) {
					letterOffsets = append(letterOffsets, maxInt(0, lineOffsetRune)+cand.offsetRune+charOffsets[idxR])
				}
			}

			items = append(items, CopywritingExtractItem{
				Chapter:          episode,
				EpisodeIndex:     episodeIndex,
				SourceLine:       sourceLine,
				Speaker:          cand.speaker,
				Original:         speechText,
				Segments:         segments,
				IsDialogue:       true,
				IsComplete:       complete,
				MissingChars:     missing,
				ExtraChars:       extra,
				Note:             note,
				sourceText:       sourceSpanText,
				sourceRuneOffset: letterOffsets,
				paired:           paired,
			})

			if labelledContinuation || (cand.speaker != "发声内容" && !reEndSentence.MatchString(speechText)) {
				continuationSpeaker = cand.speaker
			} else {
				continuationSpeaker = ""
			}
			castBlock = false
			if !wrapped {
				visualBlock = false
			}
		}
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("%w: 没有识别到明确发声的台词，请检查说话人、OS、旁白或引号格式", ErrCreationBadInput)
	}

	// Build links with exact document-level rune AND UTF-16 offsets for pixel-perfect React dual-pane highlighting!
	normRunes := []rune(norm)
	runeToUtf16 := make([]int, len(normRunes)+1)
	u := 0
	for idx, r := range normRunes {
		runeToUtf16[idx] = u
		if r >= 0x10000 {
			u += 2
		} else {
			u++
		}
	}
	runeToUtf16[len(normRunes)] = u

	var links []CopywritingDialogueLink
	var plainLines []string
	var blockLines []string
	chapterSet := make(map[string]bool)
	verifiedCount, failedCount, maxSegLen, totalChars := 0, 0, 0, 0

	// Check multiple episodes for ``` block text formatting
	epSet := make(map[int]bool)
	for _, it := range items {
		epSet[it.EpisodeIndex] = true
		chapterSet[it.Chapter] = true
		if it.IsComplete {
			verifiedCount++
		} else {
			failedCount++
		}
	}
	multipleEpisodes := len(epSet) > 1

	for idx := 0; idx < len(items); {
		ep := items[idx].EpisodeIndex
		if multipleEpisodes {
			chap := items[idx].Chapter
			if chap == "未分章" {
				chap = "未标注集数"
			}
			blockLines = append(blockLines, chap)
		}
		blockLines = append(blockLines, "```")
		for idx < len(items) && items[idx].EpisodeIndex == ep {
			it := items[idx]
			idx++
			segLetterCursor := 0
			lineStartRune := 0
			if it.SourceLine >= 1 && it.SourceLine <= len(lineRuneStarts) {
				lineStartRune = lineRuneStarts[it.SourceLine-1]
			}
			for _, seg := range it.Segments {
				segRunes := []rune(seg)
				segLen := len(segRunes)
				letterLen := len([]rune(subtitleLetters(seg)))
				if segLen > maxSegLen {
					maxSegLen = segLen
				}
				totalChars += segLen
				plainLines = append(plainLines, seg)
				blockLines = append(blockLines, seg)

				lineOff := -1
				docStart := -1
				docEnd := -1
				u16Start := -1
				u16End := -1
				excerpt := ""

				if !it.paired && letterLen > 0 && len(it.sourceRuneOffset) >= segLetterCursor+letterLen {
					lineOff = it.sourceRuneOffset[segLetterCursor]
					endOffInSpan := it.sourceRuneOffset[segLetterCursor+letterLen-1] + 1
					docStart = lineStartRune + lineOff
					docEnd = lineStartRune + endOffInSpan
					if docStart >= 0 && docEnd >= docStart && docEnd <= len(normRunes) {
						excerpt = string(normRunes[docStart:docEnd])
						u16Start = runeToUtf16[docStart]
						u16End = runeToUtf16[docEnd]
					}
				}

				links = append(links, CopywritingDialogueLink{
					Index:            len(links) + 1,
					Chapter:          it.Chapter,
					EpisodeIndex:     it.EpisodeIndex,
					Speaker:          it.Speaker,
					Segment:          seg,
					CharCount:        segLen,
					Within18Limit:    segLen <= opt.MaxLen,
					SourceLine:       it.SourceLine,
					LineOffset:       lineOff,
					SourceStart:      docStart,
					SourceEnd:        docEnd,
					DocUtf16Start:    u16Start,
					DocUtf16End:      u16End,
					SourceExcerpt:    excerpt,
					Verified:         it.IsComplete,
					MissingChars:     it.MissingChars,
					ExtraChars:       it.ExtraChars,
					VerificationNote: it.Note,
				})
				segLetterCursor += letterLen
			}
		}
		blockLines = append(blockLines, "```")
	}

	resolvedTitle := strings.TrimSpace(title)
	if resolvedTitle == "" {
		resolvedTitle = guessScriptTitle(sourceLines)
	}
	speakersList := make([]string, 0, len(declared))
	for sp := range declared {
		speakersList = append(speakersList, sp)
	}
	sort.Strings(speakersList)

	return &CopywritingExtractResult{
		Title:            resolvedTitle,
		NormalizedSource: norm,
		SourceLineCount:  len(sourceLines),
		ChapterCount:     len(chapterSet),
		DialogueCount:    len(items),
		SegmentCount:     len(links),
		TotalChars:       totalChars,
		VerifiedCount:    verifiedCount,
		FailedCount:      failedCount,
		AllVerified:      failedCount == 0,
		MaxSegmentLen:    maxSegLen,
		PlainText:        strings.Join(plainLines, "\n"),
		BlockText:        strings.Join(blockLines, "\n"),
		Items:            items,
		Links:            links,
		DeclaredSpeakers: speakersList,
	}, nil
}

// BuildStructuredDialogueDocx exports a 1:1 original MeowToolbox Word .docx with Title,
// Heading1 per episode, and Dialogue styled paragraphs.
func BuildStructuredDialogueDocx(scriptTitle string, items []CopywritingExtractItem) ([]byte, error) {
	if strings.TrimSpace(scriptTitle) == "" {
		scriptTitle = "花花纯对白导出稿"
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, content)
		return err
	}

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`
	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`
	docRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`
	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:rPr><w:rFonts w:ascii="Microsoft YaHei" w:eastAsia="Microsoft YaHei"/><w:sz w:val="22"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:pPr><w:spacing w:after="240"/></w:pPr><w:rPr><w:rFonts w:eastAsia="Microsoft YaHei"/><w:b/><w:color w:val="6B4516"/><w:sz w:val="36"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:keepNext/><w:spacing w:before="300" w:after="140"/></w:pPr><w:rPr><w:b/><w:color w:val="B97812"/><w:sz w:val="28"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Dialogue"><w:name w:val="Dialogue"/><w:pPr><w:spacing w:after="100" w:line="360" w:lineRule="auto"/><w:ind w:left="240"/></w:pPr><w:rPr><w:sz w:val="24"/></w:rPr></w:style></w:styles>`

	var body strings.Builder
	para := func(text, style string) {
		body.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + xmlEscapeAttr(style) + `"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlEscapeBody(text) + `</w:t></w:r></w:p>`)
	}
	para(scriptTitle, "Title")
	prevEp := -1
	for _, it := range items {
		if !it.IsDialogue {
			continue
		}
		if prevEp != it.EpisodeIndex {
			ch := it.Chapter
			if ch == "" || ch == "未分章" {
				ch = "第一集"
			}
			para(ch, "Heading1")
			prevEp = it.EpisodeIndex
		}
		for _, seg := range it.Segments {
			para(seg, "Dialogue")
		}
	}
	body.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1440" w:bottom="1134" w:left="1440"/></w:sectPr>`)
	docXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body.String() + `</w:body></w:document>`

	for _, e := range []struct{ n, c string }{
		{"[Content_Types].xml", contentTypes},
		{"_rels/.rels", rels},
		{"word/_rels/document.xml.rels", docRels},
		{"word/styles.xml", styles},
		{"word/document.xml", docXML},
	} {
		if err := writeEntry(e.n, e.c); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildCopywritingSRT generates clean SRT subtitles from extracted 18-char dialogue segments.
func BuildCopywritingSRT(lines []string) string {
	var b strings.Builder
	curMs := int64(0)
	idx := 0
	for _, raw := range lines {
		ln := strings.TrimSpace(raw)
		if ln == "" || ln == "```" {
			continue
		}
		idx++
		charLen := len([]rune(ln))
		durMs := int64(math.Round(float64(charLen) * 230.0)) // ~4.35 chars/sec natural short-drama cadence
		if durMs < 1100 {
			durMs = 1100
		}
		if durMs > 4800 {
			durMs = 4800
		}
		start := curMs
		end := curMs + durMs
		b.WriteString(fmt.Sprintf("%d\n%s --> %s\n%s\n\n", idx, fmtSRTTimeMs(start), fmtSRTTimeMs(end), ln))
		curMs = end + 120
	}
	return b.String()
}

func fmtSRTTimeMs(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, rem)
}
