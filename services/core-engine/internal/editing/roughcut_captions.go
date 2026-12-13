package editing

import (
	"fmt"
	"math"
	"strings"
	"unicode"
)

// Prefer punctuation near a balanced cut. Keep English words intact.
func captionWords(s string, english bool) ([]string, []bool) {
	var words []string
	var breaks []bool
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			words = append(words, buf.String())
			breaks = append(breaks, false)
			buf.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			buf.WriteRune(r)
			if !english {
				flush()
			}
		} else if english && (r == '’' || r == '\'') {
			continue
		} else {
			flush()
			if len(words) > 0 && strings.ContainsRune("。！？；，、…—,.!?;:", r) {
				breaks[len(words)-1] = true
			}
		}
	}
	flush()
	return words, breaks
}

var captionTokens = func([]string) [][]string { return nil }

func captionParts(words []string, pauses []bool, n int, english bool, tokens []string) ([]string, []int) {
	parts := make([]string, n)
	starts := make([]int, n)
	sep := ""
	if english {
		sep = " "
	}
	if len(words) == 0 {
		return parts, starts
	}
	// Minimise uneven line lengths while preferring phrase boundaries.
	capWidth := 12
	if english {
		capWidth = 34
	}
	size := len(words)
	boundaries := make([]bool, size+1)
	offset := 0
	for _, token := range tokens {
		offset += len([]rune(token))
		if offset <= size {
			boundaries[offset] = true
		}
	}
	widths := make([]int, size+1)
	for j, w := range words {
		widths[j+1] = widths[j] + len([]rune(w)) + len(sep)
	}

	pos := 0
	for i := 0; i < n; i++ {
		starts[i] = pos
		end := size
		if left := n - i; left > 1 {
			target := float64(widths[size]-widths[pos]) / float64(left)
			best := math.Inf(1)
			for j := pos + 1; j <= size-left+1; j++ {
				width := widths[j] - widths[pos]
				if width > capWidth+len(sep) && j > pos+1 {
					break
				}
				penalty := math.Abs(float64(width) - target)
				if widths[size]-widths[j] > (capWidth+len(sep))*(left-1) {
					penalty += 1000
				}
				if len(tokens) > 0 && !boundaries[j] && !pauses[j-1] {
					penalty += 12
				}
				if pauses[j-1] {
					penalty -= target * .65
				}
				if !english {
					if strings.Contains("我你他她让要和在有去把从被将给与对向", words[j]) {
						penalty -= 1.8
					}
					if strings.Contains("的了过着们", words[j]) || strings.Contains("在把被和的向与", words[j-1]) {
						penalty += 3
					}
				}
				if penalty < best {
					best = penalty
					end = j
				}
			}
		}
		parts[i] = strings.Join(words[pos:end], sep)
		pos = end
	}
	return parts, starts
}

func shortCaptions(items []AlignedDialogueItem, cues []ASRCue) []AlignedDialogueItem {
	times := map[int][]int64{}
	for _, c := range cues {
		times[c.Index] = c.WordStarts
	}
	var out []AlignedDialogueItem
	lines := make([]string, len(items))
	needTokens := false
	for i, v := range items {
		chars, _ := captionWords(v.TextZh, false)
		lines[i] = strings.Join(chars, "")
		if len(chars) > 12 || len(chars) > 0 && len(v.TextEn) > 34 {
			needTokens = true
		}
	}
	var tokens [][]string
	if needTokens {
		tokens = captionTokens(lines)
	}
	for idx, item := range items {
		var boundaries []string
		if idx < len(tokens) {
			boundaries = tokens[idx]
		}
		zh, zp := captionWords(item.TextZh, false)
		en, ep := captionWords(item.TextEn, true)
		if len(zh)+len(en) == 0 {
			continue
		}
		n := max(1, (len(zh)+11)/12, (len(strings.Join(en, " "))+33)/34)
		limit := max(1, min(max(len(zh), len(en)), int((item.EndMs-item.StartMs)/350)))
		if len(zh) > 0 && len(en) > 0 {
			limit = min(limit, len(zh), len(en))
		}
		n = min(n, limit)
		var z, e []string
		var zi, ei []int
		for {
			z, zi = captionParts(zh, zp, n, false, boundaries)
			e, ei = captionParts(en, ep, n, true, nil)
			fits := true
			for i := range z {
				if len([]rune(z[i])) > 12 || len([]rune(e[i])) > 34 {
					fits = false
					break
				}
			}
			if fits || n >= limit {
				break
			}
			n++
		}
		starts, total := zi, len(zh)
		if len(en) > 0 {
			starts, total = ei, len(en)
		}
		anchors := times[item.LineIndex]
		start := item.StartMs
		for i := 0; i < n; i++ {
			part := item
			part.TextZh = z[i]
			part.TextEn = e[i]
			part.StartMs = start
			if n > 1 {
				part.ID = fmt.Sprintf("%s_%d", item.ID, i+1)
			}
			if i+1 < n {
				k := starts[i+1]
				end := item.StartMs + (item.EndMs-item.StartMs)*int64(k)/int64(total)
				if k < len(anchors) && anchors[k] > start && anchors[k] < item.EndMs {
					end = anchors[k]
				}
				part.EndMs = max(start+250, min(end, item.EndMs-int64(n-i-1)*250))
			}
			start = part.EndMs
			out = append(out, part)
		}
	}
	return out
}
