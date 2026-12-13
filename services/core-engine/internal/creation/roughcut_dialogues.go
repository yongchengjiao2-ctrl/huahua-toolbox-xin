package creation

import (
	"huahua-toolbox/core-engine/internal/editing"
	"regexp"
	"strings"
)

var rcTranslation = regexp.MustCompile(`^(?:中文对照|中文翻译|中文译文|中文|中译|译文|翻译)\s*[:：]\s*(.+)$`)

// Locate only a top-level speaker separator, even inside nested stage directions.
func roughSpeaker(line string) (string, string) {
	depth := 0
	var name strings.Builder
	for i, c := range line {
		switch c {
		case '（', '(', '【', '[':
			depth++
		case '）', ')', '】', ']':
			if depth > 0 {
				depth--
			}
		case ':', '：':
			if depth != 0 {
				continue
			}
			n := strings.TrimSpace(strings.SplitN(name.String(), "_", 2)[0])
			if n == "" || len([]rune(n)) > 32 || strings.ContainsAny(n, "。！？,，") {
				return "", line
			}
			return n, strings.TrimSpace(line[i+len(string(c)):])
		default:
			if depth == 0 {
				name.WriteRune(c)
			}
		}
	}
	return "", line
}

var rcMeta = regexp.MustCompile(`^(?:场次|场景|时间|地点|天气(?:/环境)?|环境|人物|角色|道具|生物|群众|景别|转场|画面|镜号|动作|音效|运镜|时长|字幕|屏幕字|花字|配乐|提示词)\s*[:：]`)

// Translation rows must never consume a second audio interval.
func RoughCutDialogues(raw, mode string) []editing.ExtractedDialogueLine {
	var out []editing.ExtractedDialogueLine
	add := func(speaker, zh, en, src string) {
		if zh == "" && en == "" {
			return
		}
		out = append(out, editing.ExtractedDialogueLine{Index: len(out) + 1, Speaker: speaker, TextZh: zh, TextEn: en, RawSource: src})
	}
	var lines []string
	translated := map[int][]string{}
	structured := false
	for _, line := range strings.Split(normalizeNewlines(raw), "\n") {
		line = strings.TrimSpace(strings.ReplaceAll(line, "**", ""))
		if line == "" {
			continue
		}
		if rcMeta.MatchString(strings.TrimLeft(line, "△▲▷ ")) {
			structured = true
			continue
		}
		if m := rcTranslation.FindStringSubmatch(line); m != nil {
			if len(lines) > 0 {
				translated[len(lines)] = append(translated[len(lines)], m[1])
			}
			continue
		}
		if name, body := roughSpeaker(line); name != "" {
			line = name + "：" + body
			structured = true
		}
		lines = append(lines, line)
	}
	text := strings.Join(lines, "\n")
	res, err := ExtractCopywritingFull("剧集粗剪", text)
	// Explicit translated rows take precedence over inferred dialogue boundaries.
	byLine := map[int][]editing.ExtractedDialogueLine{}
	if err == nil {
		for _, item := range res.Items {
			if !item.IsDialogue || item.SourceLine < 1 || item.SourceLine > len(lines) {
				continue
			}
			src := lines[item.SourceLine-1]
			if structured && item.Speaker == "" && !strings.ContainsAny(src, "“「\"：:") {
				continue
			}
			if len(translated[item.SourceLine]) > 0 {
				continue
			}
			for _, seg := range item.Segments {
				var zh, en string
				for _, part := range strings.Split(seg, "\n") {
					if _, isEN := cleanSentence(part); isEN {
						en = part
					} else {
						zh = part
					}
				}
				byLine[item.SourceLine] = append(byLine[item.SourceLine], editing.ExtractedDialogueLine{Speaker: item.Speaker, TextZh: zh, TextEn: en})
			}
		}
	}
	for i, src := range lines {
		name, body := roughSpeaker(src)
		if pairs := translated[i+1]; len(pairs) > 0 {
			parts := splitSentences(body)
			if len(pairs) == 1 {
				if clauses := splitSentences(pairs[0]); len(clauses) > 1 && len(clauses) <= len(parts) {
					pairs = clauses
				}
			}
			if len(parts) < len(pairs) {
				add(name, strings.Join(pairs, ""), body, src)
				continue
			}
			for j, z := range pairs {
				a, b := j*len(parts)/len(pairs), (j+1)*len(parts)/len(pairs)
				add(name, z, strings.Join(parts[a:b], " "), src)
			}
			continue
		}
		for _, v := range byLine[i+1] {
			add(v.Speaker, v.TextZh, v.TextEn, src)
		}
	}
	if len(out) == 0 && !structured {
		return editing.Extract72Dialogues(text, mode)
	}
	return out
}
