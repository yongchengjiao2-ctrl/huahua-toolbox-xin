package speech

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func cjk(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}
func wide(r rune) bool { return cjk(r) || unicode.Is(unicode.Hangul, r) }

func lastSpoken(s string) rune {
	for len(s) > 0 {
		r, n := utf8.DecodeLastRuneInString(s)
		if spoken(r) {
			return r
		}
		s = s[:len(s)-n]
	}
	return 0
}

// Join 把词拼成一句话：中文之间不空格，英文和数字之间空一格。
func Join(words []Word) string {
	var b strings.Builder
	for _, w := range words {
		first, _ := utf8.DecodeRuneInString(w.T)
		prev, _ := utf8.DecodeLastRuneInString(b.String())
		if b.Len() > 0 && !wide(first) && !wide(prev) && !strings.ContainsRune("，。！？；：、", prev) {
			b.WriteByte(' ')
		}
		b.WriteString(w.T)
	}
	return b.String()
}

// timed 把识别结果拼成词，并换算成这段声音（pcm）里的时间。
func (v heard) timed(pcm []int16, at span) []Word {
	pad := at.pad(len(pcm))
	origin := us(pad.a)
	var out []Word
	var ends []int64 // 模型给了时长时用
	closed := true   // 下一个标记要另起一个词
	for i, tok := range v.Token {
		if i >= len(v.Times) {
			break
		}
		text := strings.TrimSpace(strings.ReplaceAll(tok, "▁", " "))
		t := origin + int64(v.Times[i]*1e6)
		if text == "" {
			closed = true
			continue
		}
		first, _ := utf8.DecodeRuneInString(text)
		end := int64(0)
		if i < len(v.Lasts) {
			end = t + int64(v.Lasts[i]*1e6)
		}
		if !spoken(first) && first != '\'' && first != '’' {
			if n := len(out); n > 0 { // 标点跟着前一个词；它的时间不是说话时间
				if strings.IndexFunc(text, spoken) < 0 {
					out[n-1].T += text
					closed = text != "-" && text != "." && text != "%"
					continue
				}
			} else if strings.IndexFunc(text, spoken) < 0 {
				continue
			}
		}
		fresh := closed || len(out) == 0 || strings.HasPrefix(tok, " ") || strings.HasPrefix(tok, "▁") || wide(first)
		if !fresh {
			p, _ := utf8.DecodeLastRuneInString(out[len(out)-1].T)
			fresh = wide(p) || unicode.IsDigit(first) != unicode.IsDigit(p) && spoken(p)
		}
		closed = false
		if fresh {
			out, ends = append(out, Word{S: t, T: text}), append(ends, end)
		} else {
			out[len(out)-1].T += text
			ends[len(ends)-1] = end
		}
	}
	settle(pcm, at, out, ends)
	return out
}

// settle 补上每个词的结束时间，并用声音的起落校正句首、句尾和停顿两侧。
func settle(pcm []int16, at span, words []Word, ends []int64) {
	if len(words) == 0 {
		return
	}
	pad := at.pad(len(pcm))
	first := pad.a / hop
	loud := make([]float64, pad.b/hop-first+1)
	peak, floor := 0.0, 1.0
	for i := range loud {
		loud[i] = level(pcm, (first+i)*hop)
		peak, floor = max(peak, loud[i]), min(floor, loud[i])
	}
	limit := max(peak*0.05, min(floor*3, peak*0.3))
	idx := func(t int64) int { return min(len(loud)-1, max(0, int(t/10000)-first)) }
	when := func(i int) int64 { return int64(first+i) * 10000 }
	for i := range words {
		w := &words[i]
		next := us(pad.b)
		if i+1 < len(words) {
			next = max(words[i+1].S, w.S)
		}
		if i == 0 { // 句首：往前后各找一点，落在声音真正开始的地方
			for k := idx(w.S - 200000); k <= idx(w.S+350000); k++ {
				if loud[k] > limit && loud[min(k+2, len(loud)-1)] > limit {
					w.S = min(when(k), next)
					break
				}
			}
		}
		w.E = next
		if ends[i] > w.S {
			w.E = min(next, ends[i]+80000)
		}
		// 和下一个词之间有停顿：结束在声音落下去的地方，下一个词从声音起来的地方开始
		if next-w.S >= 280000 {
			a, b := idx(w.S+60000), idx(next+150000)
			if i+1 == len(words) {
				b = len(loud) - 1
			}
			from, to, run := 0, 0, 0
			for k := a; k <= b; k++ {
				if loud[k] <= limit {
					run++
					if run > to-from {
						from, to = k-run+1, k+1
					}
				} else {
					run = 0
				}
			}
			switch {
			case to-from >= 10 && i+1 < len(words):
				w.E = when(from)
				if to <= b && when(to) < wordAfter(words, i+1) {
					words[i+1].S = when(to)
				}
			case to-from >= 3 && i+1 == len(words):
				w.E = when(from)
			}
		}
		if most := w.S + longest(w.T); w.E > most && i+1 < len(words) {
			w.E = most
		}
		w.E = max(w.E, w.S+40000)
	}
}

func wordAfter(words []Word, i int) int64 {
	if i+1 < len(words) {
		return words[i+1].S
	}
	return 1 << 62
}

// longest 一个词最长能说多久，避免后面的停顿全算进来。
func longest(t string) int64 { return 600000 + 60000*int64(utf8.RuneCountInString(t)) }

const (
	pauseUs   = 550000  // 停这么久就算另一句
	lineUs    = 7000000 // 一条最长 7 秒
	lineWidth = 60      // 约 22 个汉字或 60 个字母
	wideWidth = 2.7
)

func width(s string) (n float64) {
	for _, r := range s {
		if wide(r) {
			n += wideWidth
		} else {
			n++
		}
	}
	return n
}

func stops(t string, marks string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimRight(t, "\"”’）)』」"))
	return strings.ContainsRune(marks, r)
}

// sentences 按句末标点和停顿分句，太长的再在逗号或最大的停顿处分开。
func sentences(words []Word) []Line {
	var out []Line
	from := 0
	for i := range words {
		last := i+1 == len(words)
		if !last && !stops(words[i].T, "。！？!?…") && !(stops(words[i].T, ".") && len(words[i].T) > 3) && words[i+1].S-words[i].E < pauseUs {
			continue
		}
		out = append(out, shorten(words[from:i+1])...)
		from = i + 1
	}
	return out
}

func shorten(words []Word) []Line {
	if len(words) == 0 {
		return nil
	}
	l := Line{S: words[0].S, E: words[len(words)-1].E, Words: words}
	if len(words) < 2 || l.E-l.S <= lineUs && width(l.Text()) <= lineWidth {
		return []Line{l}
	}
	best, at, all := -1.0, 0, float64(l.E-l.S)
	total := width(l.Text())
	left := 0.0
	for i := 0; i+1 < len(words); i++ {
		left += width(words[i].T)
		share := left / total
		if share < 0.2 || share > 0.8 {
			continue
		}
		score := min(1, float64(words[i+1].S-words[i].E)/300000) + 1 - 2*abs(float64(words[i].E-l.S)/all-0.5)
		if stops(words[i].T, "，,、；;：:") {
			score += 2
		}
		if score > best {
			best, at = score, i+1
		}
	}
	if at == 0 {
		at = len(words) / 2
	}
	return append(shorten(words[:at]), shorten(words[at:])...)
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// Spread 没有逐词时间时，把一句话按字数铺在起止时间里。
func Spread(text string, from, to int64) []Word {
	var out []Word
	total := 0
	for _, t := range tokens(text) {
		if s := strings.TrimSpace(text[t.a:t.b]); s != "" {
			out = append(out, Word{T: s})
			total += utf8.RuneCountInString(s)
		}
	}
	used := 0
	for i := range out {
		out[i].S = from + (to-from)*int64(used)/int64(total)
		used += utf8.RuneCountInString(out[i].T)
		out[i].E = from + (to-from)*int64(used)/int64(total)
	}
	return out
}
