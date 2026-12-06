package assistant831

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// DocxChapter represents one chapter exported into Microsoft Word (.docx).
type DocxChapter struct {
	Title   string
	Content string
}

// BuildScriptDocx generates a standard OpenXML Word .docx document with:
// - Heading1 SimHei (黑体) chapter titles
// - 12pt SimHei (黑体) body text
// - Standard A4 page layout & margins (1440 twips)
func BuildScriptDocx(docTitle string, chapters []DocxChapter) ([]byte, error) {
	if len(chapters) == 0 {
		return nil, fmt.Errorf("%w: 导出 Word 的章节列表不能为空", ErrInvalidInput)
	}

	const contentTypesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
</Types>`

	const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

	const docRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

	const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:docDefaults>
    <w:rPrDefault>
      <w:rPr>
        <w:rFonts w:ascii="SimHei" w:eastAsia="SimHei" w:hAnsi="SimHei" w:cs="SimHei"/>
        <w:sz w:val="24"/>
        <w:szCs w:val="24"/>
      </w:rPr>
    </w:rPrDefault>
    <w:pPrDefault>
      <w:pPr>
        <w:spacing w:after="120" w:line="360" w:lineRule="auto"/>
      </w:pPr>
    </w:pPrDefault>
  </w:docDefaults>
  <w:style w:type="paragraph" w:default="1" w:styleId="Normal">
    <w:name w:val="Normal"/>
    <w:qFormat/>
    <w:rPr>
      <w:rFonts w:ascii="SimHei" w:eastAsia="SimHei" w:hAnsi="SimHei" w:cs="SimHei"/>
      <w:sz w:val="24"/>
      <w:szCs w:val="24"/>
    </w:rPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="Heading1">
    <w:name w:val="heading 1"/>
    <w:basedOn w:val="Normal"/>
    <w:next w:val="Normal"/>
    <w:qFormat/>
    <w:pPr>
      <w:keepNext/>
      <w:spacing w:before="240" w:after="140"/>
      <w:outlineLvl w:val="0"/>
    </w:pPr>
    <w:rPr>
      <w:rFonts w:ascii="SimHei" w:eastAsia="SimHei" w:hAnsi="SimHei" w:cs="SimHei"/>
      <w:b/>
      <w:sz w:val="32"/>
      <w:szCs w:val="32"/>
    </w:rPr>
  </w:style>
</w:styles>`

	var doc strings.Builder
	doc.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	doc.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)

	if cleanDocTitle := strings.TrimSpace(docTitle); cleanDocTitle != "" {
		doc.WriteString(`<w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="240"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="SimHei" w:eastAsia="SimHei" w:hAnsi="SimHei"/><w:b/><w:sz w:val="36"/><w:szCs w:val="36"/></w:rPr><w:t xml:space="preserve">`)
		doc.WriteString(xmlEscapeText(cleanDocTitle))
		doc.WriteString(`</w:t></w:r></w:p>`)
	}

	for _, ch := range chapters {
		title := strings.TrimSpace(ch.Title)
		if title == "" {
			title = "未命名章节"
		}
		doc.WriteString(`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="SimHei" w:eastAsia="SimHei" w:hAnsi="SimHei"/><w:b/><w:sz w:val="32"/><w:szCs w:val="32"/></w:rPr><w:t xml:space="preserve">`)
		doc.WriteString(xmlEscapeText(title))
		doc.WriteString(`</w:t></w:r></w:p>`)

		normalized := strings.ReplaceAll(strings.ReplaceAll(ch.Content, "\r\n", "\n"), "\r", "\n")
		for _, line := range strings.Split(normalized, "\n") {
			doc.WriteString(`<w:p><w:pPr><w:pStyle w:val="Normal"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="SimHei" w:eastAsia="SimHei" w:hAnsi="SimHei"/><w:sz w:val="24"/><w:szCs w:val="24"/></w:rPr><w:t xml:space="preserve">`)
			doc.WriteString(xmlEscapeText(line))
			doc.WriteString(`</w:t></w:r></w:p>`)
		}
	}

	// Standard A4 page size (210mm x 297mm = 11906 x 16838 twips) and 1 inch (1440 twips) margins
	doc.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>`)
	doc.WriteString(`</w:body></w:document>`)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := []struct {
		name string
		body string
	}{
		{"[Content_Types].xml", contentTypesXML},
		{"_rels/.rels", rootRelsXML},
		{"word/_rels/document.xml.rels", docRelsXML},
		{"word/styles.xml", stylesXML},
		{"word/document.xml", doc.String()},
	}
	for _, entry := range entries {
		w, err := zw.Create(entry.name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := io.WriteString(w, entry.body); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func xmlEscapeText(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 16)
	for _, r := range s {
		// Strip invalid XML 1.0 control chars
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			continue
		}
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ExtractTextFromDocx parses a Word .docx ZIP archive (word/document.xml) while STRICTLY skipping:
// - <w:del> (tracked deletions)
// - <w:moveFrom> (moved-out blocks)
// - <w:vanish/> / <w:webHidden/> runs (hidden Word text that causes ghost scenes!)
// - <w:instrText> / <w:delText>
func ExtractTextFromDocx(raw []byte) (string, error) {
	if len(raw) < 4 {
		return "", fmt.Errorf("%w: Word 文件为空或已损坏", ErrInvalidInput)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("%w: 无法解压 .docx 文件（仅支持标准 .docx，旧版二进制 .doc 请另存为 .docx）: %v", ErrInvalidInput, err)
	}

	var docFile *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "word/document.xml") {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", fmt.Errorf("%w: .docx 缺少 word/document.xml 正文", ErrInvalidInput)
	}

	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, 64<<20))
	var out strings.Builder

	skipSubtreeDepth := 0
	inRun := false
	inRunProps := false
	runHidden := false
	inText := false
	var runBuf strings.Builder

	isHiddenAttrEnabled := func(attrs []xml.Attr) bool {
		for _, a := range attrs {
			if strings.EqualFold(a.Name.Local, "val") {
				v := strings.ToLower(strings.TrimSpace(a.Value))
				if v == "0" || v == "false" || v == "off" || v == "none" {
					return false
				}
			}
		}
		return true
	}

	for {
		tok, tErr := dec.Token()
		if tErr == io.EOF {
			break
		}
		if tErr != nil {
			return "", fmt.Errorf("%w: 解析 word/document.xml 失败: %v", ErrInvalidInput, tErr)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			local := t.Name.Local
			if skipSubtreeDepth > 0 {
				skipSubtreeDepth++
				continue
			}
			switch local {
			case "del", "moveFrom", "instrText", "delText", "fldData", "proofErr":
				skipSubtreeDepth = 1
				continue
			case "r":
				inRun = true
				runHidden = false
				runBuf.Reset()
			case "rPr":
				if inRun {
					inRunProps = true
				}
			case "vanish", "webHidden":
				if inRunProps && isHiddenAttrEnabled(t.Attr) {
					runHidden = true
				}
			case "t":
				if inRun {
					inText = true
				}
			case "tab":
				if inRun {
					runBuf.WriteByte('\t')
				}
			case "br", "cr":
				if inRun {
					runBuf.WriteByte('\n')
				} else {
					out.WriteByte('\n')
				}
			}

		case xml.CharData:
			if skipSubtreeDepth == 0 && inRun && inText && !runHidden {
				runBuf.Write(t)
			}

		case xml.EndElement:
			local := t.Name.Local
			if skipSubtreeDepth > 0 {
				skipSubtreeDepth--
				continue
			}
			switch local {
			case "t":
				inText = false
			case "rPr":
				inRunProps = false
			case "r":
				if inRun && !runHidden && runBuf.Len() > 0 {
					out.WriteString(runBuf.String())
				}
				inRun = false
				inRunProps = false
				runHidden = false
				inText = false
				runBuf.Reset()
			case "p":
				out.WriteByte('\n')
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

var (
	reRTFUnicode = regexp.MustCompile(`\\u(-?\d+)\??`)
	reRTFHex     = regexp.MustCompile(`\\'([0-9a-fA-F]{2})`)
	reRTFLine    = regexp.MustCompile(`\\(?:par|line)\b`)
	reRTFTab     = regexp.MustCompile(`\\tab\b`)
	reRTFCtrl    = regexp.MustCompile(`\\[a-zA-Z]+-?\d* ?`)
	reHTMLScript = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reHTMLBlockE = regexp.MustCompile(`(?i)</?(?:p|div|br|li|tr|h[1-6]|section|article)[^>]*>`)
	reHTMLStrip  = regexp.MustCompile(`<[^>]*>`)
)

// DecodeScriptFileBytes decodes .docx, .rtf, .html/.htm, .txt/.md with automatic UTF-8 / UTF-16 / GB18030 detection.
func DecodeScriptFileBytes(filename string, raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("%w: 剧本文件内容为空", ErrInvalidInput)
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	// Auto-detect ZIP (.docx) magic PK\x03\x04 even if extension is missing
	if ext == ".docx" || (len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 0x03 && raw[3] == 0x04) {
		return ExtractTextFromDocx(raw)
	}
	if ext == ".doc" {
		return "", fmt.Errorf("%w: 不支持旧版二进制 .doc 格式，请先在 Word/WPS 中另存为 .docx 或 .txt", ErrInvalidInput)
	}
	if ext == ".rtf" {
		s := string(raw)
		s = reRTFUnicode.ReplaceAllStringFunc(s, func(m string) string {
			sub := reRTFUnicode.FindStringSubmatch(m)
			if len(sub) != 2 {
				return ""
			}
			v, _ := strconv.Atoi(sub[1])
			if v < 0 {
				v += 65536
			}
			return string(rune(v))
		})
		s = reRTFHex.ReplaceAllStringFunc(s, func(m string) string {
			sub := reRTFHex.FindStringSubmatch(m)
			if len(sub) != 2 {
				return ""
			}
			v, _ := strconv.ParseUint(sub[1], 16, 8)
			return string(byte(v))
		})
		s = reRTFLine.ReplaceAllString(s, "\n")
		s = reRTFTab.ReplaceAllString(s, "\t")
		s = reRTFCtrl.ReplaceAllString(s, "")
		s = strings.NewReplacer("{", "", "}", "").Replace(s)
		return strings.TrimSpace(s), nil
	}

	text := decodeTextAutoEncoding(raw)
	if ext == ".html" || ext == ".htm" {
		text = reHTMLScript.ReplaceAllString(text, "")
		text = reHTMLBlockE.ReplaceAllString(text, "\n")
		text = reHTMLStrip.ReplaceAllString(text, "")
		text = html.UnescapeString(text)
	}
	return strings.TrimSpace(text), nil
}

func decodeTextAutoEncoding(raw []byte) string {
	// UTF-8 BOM
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return string(raw[3:])
	}
	// UTF-16 LE BOM
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		u16 := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			u16 = append(u16, binary.LittleEndian.Uint16(raw[i:i+2]))
		}
		return string(utf16.Decode(u16))
	}
	// UTF-16 BE BOM
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		u16 := make([]uint16, 0, (len(raw)-2)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			u16 = append(u16, binary.BigEndian.Uint16(raw[i:i+2]))
		}
		return string(utf16.Decode(u16))
	}
	// Valid UTF-8
	if utf8.Valid(raw) {
		return string(raw)
	}
	// GB18030 / GBK (native Windows code page 54936 / 936)
	if decoded, ok := decodeGB18030Bytes(raw); ok && decoded != "" {
		return decoded
	}
	return string(raw)
}

// --- Exact 831 Word Count & Balanced Chapter Splitter (1:1 with tools/831-extension/script-parser.js) ---

// Count831PageWords implements the exact 831 web editor formula:
// floor((utf8Bytes - compactRunes) / 2), where compact strips ' ', '\n', and '**'.
func Count831PageWords(text string) int {
	source := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	compact := strings.NewReplacer(" ", "", "\n", "", "**", "").Replace(source)
	utf8Bytes := len(source)
	compactRunes := utf8.RuneCountInString(compact)
	diff := utf8Bytes - compactRunes
	if diff <= 0 {
		return 0
	}
	return diff / 2
}

type ScriptParseOptions struct {
	PreserveChapters bool `json:"preserveChapters"`
	MaximumCount     int  `json:"maximumCount"` // default 1500 (or 2000 advisory when PreserveChapters)
}

type OversizedUnitInfo struct {
	Title     string `json:"title"`
	WordCount int    `json:"wordCount"`
	Parts     int    `json:"parts"`
}

type SceneMappingInfo struct {
	SourceMarker string `json:"sourceMarker"`
	Title        string `json:"title"`
}

type ParsedUploadChapter struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	WordCount int    `json:"wordCount"`
	Episode   int    `json:"episode"`
	Scene     int    `json:"scene"`
	Part      int    `json:"part"`
	Parts     int    `json:"parts"`
}

type ParsedUploadScript struct {
	Chapters []ParsedUploadChapter `json:"chapters"`
	Stats    struct {
		SourceUnits      int                 `json:"sourceUnits"`
		OutputChapters   int                 `json:"outputChapters"`
		SplitUnits       int                 `json:"splitUnits"`
		TotalWordCount   int                 `json:"totalWordCount"`
		MaximumCount     int                 `json:"maximumCount"`
		PreserveChapters bool                `json:"preserveChapters"`
		OversizedUnits   []OversizedUnitInfo `json:"oversizedUnits"`
		SceneMappings    []SceneMappingInfo  `json:"sceneMappings"`
	} `json:"stats"`
}

var (
	reDashAll          = regexp.MustCompile(`[‐‑‒–—―﹘﹣－−]`)
	reEpisodeLine      = regexp.MustCompile(`^[\s\-_=~*#·•:：|｜─━┄┅┈┉…⋯【】\[\]()（）<>《》]*第\s*[《〈<【\[(（]?\s*([0-9零〇一二两兩三四五六七八九十百千万萬]+)\s*[》〉>】\])）]?\s*集(?:$|[\s：:._\-（(【\[].*)`)
	reCompactEpTitle   = regexp.MustCompile(`^\s*(0*[1-9]\d{1,2})\s+[\p{Han}《〈【]`)
	reStrictSceneLine  = regexp.MustCompile(`^[\s\-_=~*#·•:：|｜─━┄┅┈┉…⋯【】\[\]()（）<>《》]*(?:场次|場次)\s*[：:]?\s*([0-9零〇一二两兩三四五六七八九十百千万萬]+)\s*-\s*0*([0-9零〇一二两兩三四五六七八九十百千万萬]+)(?:\s|$|[*：:._\-（）()【】\[\]])`)
	reCutPunctuation   = regexp.MustCompile(`[\n。！？!?；;，,、：:）)】》]$`)
	reScenePairExtract = regexp.MustCompile(`(?:场次|場次|场景)?\s*[：:]?\s*0*([1-9]\d*)\s*[-–—－]\s*0*([1-9]\d*)(?:\s*[-–—－]\s*0*([1-9]\d*))?`)
)

func chineseNumeralToInt(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, n > 0
	}
	digits := map[rune]int{
		'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '兩': 2,
		'三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
	}
	units := map[rune]int{'十': 10, '百': 100, '千': 1000, '万': 10000, '萬': 10000}
	total, section, digit := 0, 0, 0
	for _, r := range s {
		if d, ok := digits[r]; ok {
			digit = d
			continue
		}
		u, ok := units[r]
		if !ok {
			return 0, false
		}
		if u == 10000 {
			section += digit
			if section == 0 {
				section = 1
			}
			total += section * u
			section = 0
		} else {
			if digit == 0 {
				digit = 1
			}
			section += digit * u
		}
		digit = 0
	}
	val := total + section + digit
	return val, val > 0
}

func normalizeUploadText(raw string) string {
	s := sanitizeManuscriptText(raw)
	s = reDashAll.ReplaceAllString(s, "-")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == 0 || (r >= 0x01 && r <= 0x08) || r == 0x0b || r == 0x0c || (r >= 0x0e && r <= 0x1f) || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	lines := strings.Split(b.String(), "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(ln, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func parseUploadEpisodeLine(line string) (int, bool) {
	norm := reDashAll.ReplaceAllString(sanitizeManuscriptText(line), "-")
	if m := reEpisodeLine.FindStringSubmatch(norm); len(m) == 2 {
		return chineseNumeralToInt(m[1])
	}
	if m := reCompactEpTitle.FindStringSubmatch(norm); len(m) == 2 {
		v, err := strconv.Atoi(m[1])
		return v, err == nil && v > 0
	}
	return 0, false
}

func parseUploadSceneLine(line string) (ep, sc int, ok bool) {
	norm := reDashAll.ReplaceAllString(sanitizeManuscriptText(line), "-")
	norm = strings.NewReplacer("**", "", "__", "").Replace(norm)
	m := reStrictSceneLine.FindStringSubmatch(norm)
	if len(m) != 3 {
		return 0, 0, false
	}
	e, ok1 := chineseNumeralToInt(m[1])
	s, ok2 := chineseNumeralToInt(m[2])
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return e, s, true
}

func splitBalancedText(text string, maxWords int) ([]string, error) {
	source := strings.TrimSpace(text)
	total := Count831PageWords(source)
	if total <= 0 {
		return nil, nil
	}
	if total <= maxWords {
		return []string{source}, nil
	}
	runes := []rune(source)
	partCount := int(math.Ceil(float64(total) / float64(maxWords)))
	var parts []string
	start := 0
	remainingWords := total

	countSlice := func(a, b int) int {
		return Count831PageWords(string(runes[a:b]))
	}
	binaryCut := func(fromIdx, targetWords int) int {
		low := fromIdx + 1
		high := len(runes)
		best := low
		for low <= high {
			mid := (low + high) / 2
			if countSlice(fromIdx, mid) <= targetWords {
				best = mid
				low = mid + 1
			} else {
				high = mid - 1
			}
		}
		return best
	}

	for p := 0; p < partCount-1 && start < len(runes); p++ {
		remParts := partCount - p
		desired := int(math.Ceil(float64(remainingWords) / float64(remParts)))
		hard := binaryCut(start, maxWords)
		desIdx := binaryCut(start, desired)
		if desIdx > hard {
			desIdx = hard
		}
		fromSearch := desIdx - 220
		if fromSearch < start+1 {
			fromSearch = start + 1
		}
		toSearch := desIdx + 220
		if toSearch > hard {
			toSearch = hard
		}
		bestBoundary := -1
		bestDist := math.MaxInt32
		for idx := fromSearch; idx <= toSearch; idx++ {
			prevChar := string(runes[idx-1 : idx])
			if !reCutPunctuation.MatchString(prevChar) {
				continue
			}
			c := countSlice(start, idx)
			if c <= 0 || c > maxWords {
				continue
			}
			d := c - desired
			if d < 0 {
				d = -d
			}
			if d < bestDist {
				bestDist = d
				bestBoundary = idx
			}
		}
		cut := bestBoundary
		if cut <= start {
			cut = desIdx
			if cut <= start {
				cut = start + 1
			}
		}
		part := strings.TrimSpace(string(runes[start:cut]))
		if part != "" && Count831PageWords(part) > 0 {
			parts = append(parts, part)
		}
		start = cut
		remainingWords = countSlice(start, len(runes))
		if remainingWords <= maxWords {
			break
		}
	}
	if start < len(runes) {
		tail := strings.TrimSpace(string(runes[start:]))
		if tail != "" && Count831PageWords(tail) > 0 {
			parts = append(parts, tail)
		}
	}
	for _, pt := range parts {
		if Count831PageWords(pt) > maxWords {
			return nil, fmt.Errorf("%w: 正文分段失败，存在超过 %d 字的分段", ErrInvalidInput, maxWords)
		}
	}
	return parts, nil
}

// Parse831ScriptForUpload strictly implements script-parser.js:
// - Requires 场次：X-Y headings (prevents merging entire episodes into one chapter)
// - Blocks duplicate scene markers
// - Splits >1500-word scenes at balanced punctuation boundaries (unless preserveChapters=true)
func Parse831ScriptForUpload(rawText string, opts ScriptParseOptions) (*ParsedUploadScript, error) {
	maxCount := opts.MaximumCount
	if opts.PreserveChapters {
		maxCount = 2000
	} else if maxCount <= 0 {
		maxCount = 1500
	}
	normalized := normalizeUploadText(rawText)
	if normalized == "" {
		return nil, fmt.Errorf("%w: 剧本文件没有可识别的正文", ErrInvalidInput)
	}
	lines := strings.Split(normalized, "\n")

	type rawUnit struct {
		episode      int
		scene        int
		sourceMarker string
		baseTitle    string
		content      string
	}
	var units []rawUnit
	curEp, curSc := 0, 0
	curMarker := ""
	var curLines, pendingLines []string
	hasAnyScene := false

	flush := func() {
		if curEp > 0 && curSc > 0 {
			content := strings.TrimSpace(strings.Join(curLines, "\n"))
			if content != "" {
				units = append(units, rawUnit{
					episode:      curEp,
					scene:        curSc,
					sourceMarker: curMarker,
					baseTitle:    fmt.Sprintf("%d-%d", curEp, curSc),
					content:      content,
				})
			}
		}
		curSc = 0
		curMarker = ""
		curLines = nil
	}

	for _, ln := range lines {
		if _, isEp := parseUploadEpisodeLine(ln); isEp {
			flush()
			pendingLines = []string{ln}
			continue
		}
		if ep, sc, isSc := parseUploadSceneLine(ln); isSc {
			hasAnyScene = true
			flush()
			curEp, curSc = ep, sc
			if idx := strings.Index(ln, "场次"); idx >= 0 {
				curMarker = strings.TrimSpace(ln[idx:])
			} else if idx := strings.Index(ln, "場次"); idx >= 0 {
				curMarker = strings.TrimSpace(ln[idx:])
			} else {
				curMarker = strings.TrimSpace(ln)
			}
			curLines = append([]string{}, pendingLines...)
			curLines = append(curLines, ln)
			pendingLines = nil
			continue
		}
		if curSc > 0 {
			curLines = append(curLines, ln)
		} else {
			pendingLines = append(pendingLines, ln)
		}
	}
	flush()

	if !hasAnyScene {
		return nil, fmt.Errorf("%w: 没有识别到“场次：1-01”格式。为避免整集误并为一章，已停止；请检查场次标题", ErrInvalidInput)
	}
	if len(units) == 0 {
		return nil, fmt.Errorf("%w: 已识别场次标题，但没有得到可上传的场次正文", ErrInvalidInput)
	}

	seenTitles := make(map[string]string, len(units))
	for _, u := range units {
		if prev, exists := seenTitles[u.baseTitle]; exists {
			return nil, fmt.Errorf("%w: 发现重复场次标注：%s（原文分别为“%s”和“%s”）。已停止，未自动改号", ErrInvalidInput, u.baseTitle, prev, u.sourceMarker)
		}
		seenTitles[u.baseTitle] = u.sourceMarker
	}

	res := &ParsedUploadScript{}
	res.Stats.SourceUnits = len(units)
	res.Stats.MaximumCount = maxCount
	res.Stats.PreserveChapters = opts.PreserveChapters
	res.Stats.OversizedUnits = []OversizedUnitInfo{}
	res.Stats.SceneMappings = []SceneMappingInfo{}

	for _, u := range units {
		origWC := Count831PageWords(u.content)
		var parts []string
		var err error
		if opts.PreserveChapters {
			parts = []string{u.content}
		} else {
			parts, err = splitBalancedText(u.content, maxCount)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", u.baseTitle, err)
			}
		}
		if len(parts) == 0 {
			return nil, fmt.Errorf("%w: %s 正文字数为 0，已停止", ErrInvalidInput, u.baseTitle)
		}
		if origWC > maxCount {
			res.Stats.OversizedUnits = append(res.Stats.OversizedUnits, OversizedUnitInfo{
				Title:     u.baseTitle,
				WordCount: origWC,
				Parts:     len(parts),
			})
		}
		if len(parts) > 1 {
			res.Stats.SplitUnits++
		}
		res.Stats.SceneMappings = append(res.Stats.SceneMappings, SceneMappingInfo{
			SourceMarker: u.sourceMarker,
			Title:        u.baseTitle,
		})
		for idx, pt := range parts {
			title := u.baseTitle
			if len(parts) > 1 {
				title = fmt.Sprintf("%s-%d", u.baseTitle, idx+1)
			}
			wc := Count831PageWords(pt)
			if title == "" || reDefaultNumericChapterName.MatchString(title) || wc <= 0 || (!opts.PreserveChapters && wc > maxCount) {
				return nil, fmt.Errorf("%w: %s 校验失败：标题或正文不合格（%d 字）", ErrInvalidInput, title, wc)
			}
			res.Chapters = append(res.Chapters, ParsedUploadChapter{
				Title:     title,
				Content:   pt,
				WordCount: wc,
				Episode:   u.episode,
				Scene:     u.scene,
				Part:      idx + 1,
				Parts:     len(parts),
			})
			res.Stats.TotalWordCount += wc
		}
	}
	res.Stats.OutputChapters = len(res.Chapters)
	return res, nil
}

type ContinuationPlan struct {
	LatestTitle string                `json:"latestTitle"`
	Skipped     []ParsedUploadChapter `json:"skipped"`
	Pending     []ParsedUploadChapter `json:"pending"`
}

func extractEpSceneTuple(title string) (ep, sc, part int, ok bool) {
	m := reScenePairExtract.FindStringSubmatch(strings.TrimSpace(title))
	if len(m) < 3 {
		return 0, 0, 0, false
	}
	e, _ := strconv.Atoi(m[1])
	s, _ := strconv.Atoi(m[2])
	p := 0
	if len(m) >= 4 && m[3] != "" {
		p, _ = strconv.Atoi(m[3])
	}
	return e, s, p, e > 0 && s > 0
}

// PlanScriptContinuation skips all chapters <= highest existing (episode, scene) on 831.
func PlanScriptContinuation(chapters []ParsedUploadChapter, existing []RemoteChapter) ContinuationPlan {
	maxEp, maxSc := 0, 0
	latestTitle := ""
	for _, ex := range existing {
		ep, sc, _, ok := extractEpSceneTuple(ex.Name)
		if !ok {
			continue
		}
		if ep > maxEp || (ep == maxEp && sc > maxSc) {
			maxEp, maxSc = ep, sc
			latestTitle = strings.TrimSpace(ex.Name)
		}
	}

	plan := ContinuationPlan{
		LatestTitle: latestTitle,
		Skipped:     []ParsedUploadChapter{},
		Pending:     []ParsedUploadChapter{},
	}
	for _, ch := range chapters {
		if maxEp > 0 && (ch.Episode < maxEp || (ch.Episode == maxEp && ch.Scene <= maxSc)) {
			plan.Skipped = append(plan.Skipped, ch)
		} else {
			plan.Pending = append(plan.Pending, ch)
		}
	}
	return plan
}

// NaturalSortChapters sorts remote chapters cleanly by numeric tokens (e.g. 1-1, 1-2, 1-10, 2-1).
func NaturalSortChapters(chapters []RemoteChapter) []RemoteChapter {
	out := make([]RemoteChapter, len(chapters))
	copy(out, chapters)
	sort.SliceStable(out, func(i, j int) bool {
		return naturalLess(out[i].Name, out[j].Name)
	})
	return out
}

func naturalLess(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da := a[ia] >= '0' && a[ia] <= '9'
		db := b[ib] >= '0' && b[ib] <= '9'
		if da && db {
			ja := ia
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			jb := ib
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			va, _ := strconv.Atoi(a[ia:ja])
			vb, _ := strconv.Atoi(b[ib:jb])
			if va != vb {
				return va < vb
			}
			ia, ib = ja, jb
			continue
		}
		if a[ia] != b[ib] {
			return a[ia] < b[ib]
		}
		ia++
		ib++
	}
	return len(a) < len(b)
}
