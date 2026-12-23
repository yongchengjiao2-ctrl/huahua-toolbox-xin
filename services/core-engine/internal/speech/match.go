package speech

import (
	_ "embed"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// 剧本台词和听到的话在本机对齐：字用剧本的，时间用声音的。
// 念错、漏掉、多说的单独标出来；没说过的话不会写进字幕。

// Diff 是一处不同。Want 是剧本，Heard 是听到的；一边为空就是漏了或多说了。
type Diff struct {
	Want  string `json:"want,omitempty"`
	Heard string `json:"heard,omitempty"`
}

// Matched 是一句听到的话和它对应的剧本台词。
type Matched struct {
	S, E    int64
	Script  string // 剧本原句；剧本里没有这句时为空
	Speaker string
	Line    int // 剧本第几句台词，从 0 起；没有对上是 -1
	Diffs   []Diff
	Partial bool   // 只说了这句台词的一部分
	Words   []Word // 实际说了什么：对得上的用剧本的字，其余用听到的
}

func (m Matched) Text() string { return Join(m.Words) }

// ScriptLine 是剧本里的一句台词。
type ScriptLine struct {
	Speaker, Text string
}

var (
	sceneHead = regexp.MustCompile(`(?i)^(第?\s*[0-9一二三四五六七八九十百]+\s*[场集幕章]|场景|场次|scene\b|int\.|ext\.|内景|外景|episode\b)`)
	metaLine  = regexp.MustCompile(`^(人物|角色|出场人物|时间|地点|道具|备注|字幕|音效|配乐|音乐|画面|镜头|景别|标题|剧名|片名|类型|梗概|简介|characters?|location|time|sfx|bgm|music|props?|title)\s*[：:]`)
	aside     = regexp.MustCompile(`（[^（）]*）|\([^()]*\)|【[^【】]*】|\[[^\[\]]*\]`)
	speaker   = regexp.MustCompile(`^\s*([^：:，。！？,.!?“”"]{1,24})[：:]\s*(.+)$`)
)

// ParseScript 取出剧本里的台词。有「角色：台词」写法时只认这种行；没有时除场次标题和动作外都算。
func ParseScript(text string) []ScriptLine {
	var said, plain []ScriptLine
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(raw), "#*->·•"))
		line = strings.TrimSpace(strings.ReplaceAll(line, "**", ""))
		if line == "" || strings.HasPrefix(line, "△") || strings.HasPrefix(line, "▲") || sceneHead.MatchString(line) || metaLine.MatchString(strings.ToLower(line)) {
			continue
		}
		line = strings.TrimSpace(aside.ReplaceAllString(line, ""))
		if len(tokens(line)) == 0 {
			continue
		}
		if m := speaker.FindStringSubmatch(line); m != nil && !digitsOnly(m[1]) {
			if t := strings.Trim(strings.TrimSpace(m[2]), "“”\""); len(tokens(t)) > 0 {
				said = append(said, ScriptLine{strings.TrimSpace(m[1]), t})
			}
			continue
		}
		plain = append(plain, ScriptLine{"", line})
	}
	if len(said) > 0 {
		return said
	}
	return plain
}

func digitsOnly(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) && r != ' ' }) < 0
}

// token 是比对的单位：中文一个字，英文一个词，数字一个数。
type token struct {
	norm string
	a, b int  // 在原文里的字节范围，带上后面的标点；同一个词拆成两个时，后一个为空
	name bool // 句子中间的大写词，多半是人名
}

var contractions = map[string][]string{
	"i'm": {"i", "am"}, "can't": {"can", "not"}, "won't": {"will", "not"}, "cannot": {"can", "not"}, "let's": {"let", "us"},
}
var alias = map[string]string{"okay": "ok", "mum": "mom", "grey": "gray", "alright": "all right", "gonna": "going to", "wanna": "want to", "gotta": "got to"}

var numberWords = map[string]int64{"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19,
	"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90}

const hanDigits = "零一二三四五六七八九"

func hanNumber(r rune) bool {
	return strings.ContainsRune("零〇一二两三四五六七八九十百千万亿", r)
}

func hanValue(s string) string {
	s = strings.NewReplacer("〇", "零", "两", "二").Replace(s)
	digit := func(r rune) int64 { return int64(strings.Index(hanDigits, string(r)) / 3) }
	if !strings.ContainsAny(s, "十百千万亿") {
		out := ""
		for _, r := range s {
			out += strconv.FormatInt(digit(r), 10)
		}
		return out
	}
	var total, part, cur int64
	for _, r := range s {
		switch r {
		case '十', '百', '千':
			unit := map[rune]int64{'十': 10, '百': 100, '千': 1000}[r]
			part += max(cur, 1) * unit
			cur = 0
		case '万', '亿':
			unit := int64(10000)
			if r == '亿' {
				unit = 100000000
			}
			total = (total + max(part+cur, 1)) * unit
			part, cur = 0, 0
		default:
			cur = digit(r)
		}
	}
	return strconv.FormatInt(total+part+cur, 10)
}

func latin(r rune) bool {
	return (unicode.IsLetter(r) || unicode.IsDigit(r)) && !wide(r)
}

func tokens(s string) []token {
	var out []token
	add := func(norm string, a, b int) { out = append(out, token{norm: norm, a: a, b: b}) }
	start := true // 句首
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case strings.HasPrefix(s[i:], "百分之"):
			add("%", i, i+len("百分之"))
			i += len("百分之")
		case hanNumber(r):
			j := i
			for j < len(s) {
				q, k := utf8.DecodeRuneInString(s[j:])
				if !hanNumber(q) || strings.HasPrefix(s[j:], "百分之") {
					break
				}
				j += k
			}
			add("#"+hanValue(s[i:j]), i, j)
			i = j
		case unicode.IsDigit(r):
			j := i
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ',' && j+3 < len(s) && digitsOnly(s[j+1:j+4])) {
				j++
			}
			if j == i { // 全角数字之类
				add(strings.ToLower(string(r)), i, i+n)
				i += n
				break
			}
			value := strings.TrimLeft(strings.ReplaceAll(s[i:j], ",", ""), "0")
			if value == "" {
				value = "0"
			}
			if j < len(s) && s[j] == '%' {
				j++
				add("%", i, j)
				add("#"+value, j, j)
			} else {
				add("#"+value, i, j)
			}
			if j+1 < len(s) && (s[j] == '.' || s[j] == ':') && s[j+1] >= '0' && s[j+1] <= '9' { // 3.5 和 三点五，9:30 和 九点三十
				add("点", j, j+1)
				j++
			}
			i = j
		case wide(r):
			add(string(r), i, i+n)
			i += n
		case latin(r):
			j := i
			for j < len(s) {
				q, k := utf8.DecodeRuneInString(s[j:])
				if !(latin(q) && !unicode.IsDigit(q)) && !(q == '\'' || q == '’') {
					break
				}
				j += k
			}
			word := strings.Trim(strings.ReplaceAll(strings.ToLower(s[i:j]), "’", "'"), "'")
			named := unicode.IsUpper(r) && !start && word != "i" && !strings.HasPrefix(word, "i'")
			at := len(out)
			for k, part := range expand(word) {
				if k == 0 {
					add(part, i, j)
				} else {
					add(part, j, j)
				}
			}
			for k := at; k < len(out); k++ {
				out[k].name = named
			}
			i = j
		default:
			if strings.ContainsRune(".!?。！？", r) {
				start = true
			}
			i += n
			continue
		}
		start = false
	}
	out = joinNumbers(out)
	for i := range out { // 标点跟着前一个词
		if out[i].a == out[i].b {
			continue
		}
		next := len(s)
		for _, t := range out[i+1:] {
			if t.a != t.b {
				next = t.a
				break
			}
		}
		out[i].b = next
	}
	return out
}

func expand(w string) []string {
	if v, ok := contractions[w]; ok {
		return v
	}
	if v, ok := alias[w]; ok {
		return strings.Fields(v)
	}
	for _, v := range [][2]string{{"n't", "not"}, {"'re", "are"}, {"'ll", "will"}, {"'ve", "have"}} {
		if head, ok := strings.CutSuffix(w, v[0]); ok && head != "" {
			return []string{head, v[1]}
		}
	}
	return []string{w}
}

// joinNumbers 把 twenty five、three hundred 合成一个数。
func joinNumbers(in []token) []token {
	var out []token
	for i := 0; i < len(in); {
		v, ok := numberWords[in[i].norm]
		if !ok {
			out = append(out, in[i])
			i++
			continue
		}
		total, cur, j := int64(0), v, i+1
	loop:
		for j < len(in) {
			next, isNumber := numberWords[in[j].norm]
			switch {
			case isNumber && cur%100 >= 20 && cur%10 == 0 && next > 0 && next < 10:
				cur += next
			case isNumber && cur > 0 && cur%100 == 0 && next > 0 && next < 100:
				cur += next
			case in[j].norm == "hundred" && cur > 0 && cur < 100:
				cur *= 100
			case in[j].norm == "thousand" && cur > 0 && cur < 1000:
				total, cur = (total+cur)*1000, 0
			case in[j].norm == "million" && cur > 0 && cur < 1000:
				total, cur = (total+cur)*1000000, 0
			case in[j].norm == "and" && j+1 < len(in) && (cur%100 == 0 && cur > 0 || cur == 0 && total > 0):
				if _, more := numberWords[in[j+1].norm]; !more {
					break loop
				}
			default:
				break loop
			}
			j++
		}
		out = append(out, token{norm: "#" + strconv.FormatInt(total+cur, 10), a: in[i].a, b: in[j-1].b})
		i = j
	}
	return out
}

//go:embed pinyin.txt
var pinyinText string

var pinyin = sync.OnceValue(func() map[rune][]int16 {
	out := map[rune][]int16{}
	for i, line := range strings.Split(strings.TrimSpace(pinyinText), "\n") {
		_, chars, _ := strings.Cut(line, " ")
		for _, r := range chars {
			out[r] = append(out[r], int16(i))
		}
	}
	return out
})

// same 判断两个词算不算说对了。同音字是识别的写法不同，不是念错；声调不同仍然算不同。
func same(script, heard token) bool {
	if script.norm == heard.norm {
		return true
	}
	a, n := utf8.DecodeRuneInString(script.norm)
	b, m := utf8.DecodeRuneInString(heard.norm)
	if n == len(script.norm) && m == len(heard.norm) && cjk(a) && cjk(b) {
		p := pinyin()
		return slices.ContainsFunc(p[a], func(v int16) bool { return slices.Contains(p[b], v) })
	}
	// 人名识别常写成别的拼法
	return script.name && len(script.norm) > 2 && len(heard.norm) > 2 && close2(script.norm, heard.norm)
}

func close2(a, b string) bool {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		prev := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := prev
			if a[i-1] != b[j-1] {
				cost++
			}
			prev = row[j]
			row[j] = min(cost, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(b)]*2 <= max(len(a), len(b)) && a[0] == b[0]
}

type scriptToken struct {
	token
	line int
}
type heardToken struct {
	token
	word int // 第几个词；拆开或合并时取第一个
	to   int // 最后一个词
}

func hearTokens(words []Word) []heardToken {
	// 整句一起切，twenty five 这样跨词的数字才合得起来
	var b strings.Builder
	at := make([]int, 0, len(words))
	for _, w := range words {
		if first, _ := utf8.DecodeRuneInString(w.T); b.Len() > 0 && !(wide(first) && wide(lastRune(b.String()))) {
			b.WriteByte(' ')
		}
		at = append(at, b.Len())
		b.WriteString(w.T)
	}
	find := func(pos int) int {
		i, ok := slices.BinarySearch(at, pos)
		if !ok {
			i--
		}
		return max(0, i)
	}
	var out []heardToken
	for _, t := range tokens(b.String()) {
		first := find(t.a)
		if t.a == t.b && t.a > 0 { // 同一个词拆出来的后半
			first = find(t.a - 1)
		}
		out = append(out, heardToken{t, first, max(first, find(max(t.a, t.b-1)))})
	}
	return out
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

type step struct{ s, h int } // -1 表示一边没有

const none = -1

// align 把一句听到的话放进剧本的一小段里，剧本两头可以空着。
func align(script []scriptToken, heard []heardToken) (score float64, steps []step) {
	n, m := len(heard), len(script)
	cost := make([]float64, (n+1)*(m+1))
	at := func(i, j int) *float64 { return &cost[i*(m+1)+j] }
	for i := 1; i <= n; i++ {
		*at(i, 0) = -float64(i)
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			hit := -1.2
			if same(script[j-1].token, heard[i-1].token) {
				hit = 2
			}
			*at(i, j) = max(*at(i-1, j-1)+hit, *at(i-1, j)-1, *at(i, j-1)-1)
		}
	}
	end := 0
	for j := 0; j <= m; j++ {
		if *at(n, j) > *at(n, end) {
			end = j
		}
	}
	score = *at(n, end)
	for i, j := n, end; i > 0; {
		switch {
		case j > 0 && near(*at(i, j), *at(i-1, j-1)+2) && same(script[j-1].token, heard[i-1].token),
			j > 0 && near(*at(i, j), *at(i-1, j-1)-1.2) && !same(script[j-1].token, heard[i-1].token):
			i, j = i-1, j-1
			steps = append(steps, step{j, i})
		case j > 0 && near(*at(i, j), *at(i, j-1)-1):
			j--
			steps = append(steps, step{j, none})
		default:
			i--
			steps = append(steps, step{none, i})
		}
	}
	slices.Reverse(steps)
	return
}

func near(a, b float64) bool { return abs(a-b) < 1e-6 }

type placed struct {
	from, to int // 剧本的哪一段（词序号），to 不含
	steps    []step
}

// Match 把听到的句子逐句对到剧本。重拍会把同一句说很多遍，所以每句各自找位置，不要求按剧本顺序。
func Match(script []ScriptLine, lines []Line) []Matched {
	var st []scriptToken
	starts := make([]int, len(script)+1)
	for i, l := range script {
		starts[i] = len(st)
		for _, t := range tokens(l.Text) {
			st = append(st, scriptToken{t, i})
		}
	}
	starts[len(script)] = len(st)
	index := map[string][]int{}
	key := func(t token) string { // 同音字放在一起找
		if r, n := utf8.DecodeRuneInString(t.norm); n == len(t.norm) && cjk(r) {
			if p := pinyin()[r]; len(p) > 0 {
				return "~" + strconv.Itoa(int(p[0]))
			}
		}
		return t.norm
	}
	for i, t := range st {
		index[key(t.token)] = append(index[key(t.token)], i)
	}
	var out []Matched
	prev := none // 上一句停在剧本哪里
	type group struct {
		words []Word
		p     []placed
	}
	var open *group
	flush := func() {
		if open != nil {
			out = append(out, finish(script, st, starts, open.p, open.words))
			open = nil
		}
	}
	for _, l := range lines {
		heard := hearTokens(l.Words)
		if len(heard) == 0 {
			continue
		}
		best, ok := locate(st, index, key, heard, prev)
		if !ok {
			flush()
			out = append(out, Matched{S: l.S, E: l.E, Line: none, Words: l.Words})
			prev = none
			continue
		}
		// 一句台词中间停顿，识别会分成两句；接得上就合起来看
		if open != nil && best.from >= open.p[len(open.p)-1].to && best.from-open.p[len(open.p)-1].to <= 3 &&
			best.from > starts[st[best.from].line] && st[best.from].line == st[open.p[len(open.p)-1].to-1].line && l.S-open.words[len(open.words)-1].E < 4000000 {
			before, last := len(hearTokens(open.words)), &open.p[len(open.p)-1]
			for i := range best.steps {
				if best.steps[i].h != none {
					best.steps[i].h += before
				}
			}
			for s := last.to; s < best.from; s++ {
				last.steps = append(last.steps, step{s, none})
			}
			open.words = append(slices.Clone(open.words), l.Words...)
			open.p = append(open.p, best)
		} else {
			flush()
			open = &group{l.Words, []placed{best}}
		}
		prev = best.to
	}
	flush()
	return out
}

func locate(st []scriptToken, index map[string][]int, key func(token) string, heard []heardToken, prev int) (placed, bool) {
	votes := map[int]float64{}
	const bucket = 6
	for h, t := range heard {
		at := index[key(t.token)]
		weight := 1 / float64(1+len(at)/8) // 到处都有的字不算数
		for _, s := range at {
			votes[(s-h+1<<20)/bucket] += weight
		}
	}
	if prev != none {
		votes[(prev+1<<20)/bucket] += 0.5
	}
	type spot struct {
		at int
		v  float64
	}
	var spots []spot
	for k, v := range votes {
		spots = append(spots, spot{k*bucket - 1<<20, v + votes[k+1]})
	}
	slices.SortFunc(spots, func(a, b spot) int {
		switch {
		case a.v != b.v && a.v > b.v:
			return -1
		case a.v != b.v:
			return 1
		}
		return a.at - b.at
	})
	n := len(heard)
	bestScore := 0.0
	var best placed
	for _, p := range spots[:min(len(spots), 6)] {
		lo, hi := max(0, p.at-4-n/4), min(len(st), p.at+bucket*2+n+n/3+4)
		if lo >= hi {
			continue
		}
		score, steps := align(st[lo:hi], heard)
		from, to, hits := none, none, 0
		for i := range steps {
			if steps[i].s == none {
				continue
			}
			steps[i].s += lo
			if steps[i].h == none {
				continue
			}
			if from == none {
				from = steps[i].s
			}
			to = steps[i].s + 1
			if same(st[steps[i].s].token, heard[steps[i].h].token) {
				hits++
			}
		}
		if from == none || hits*2 < n || hits < 2 && hits < n {
			continue
		}
		if from == 0 || st[from-1].line != st[from].line {
			score += 0.6 // 从一句开头说起更合理
		}
		if prev != none && from >= prev && from-prev <= 3 {
			score += 0.8
		}
		if best.steps == nil || score > bestScore+1e-9 {
			bestScore, best = score, placed{from: from, to: to, steps: steps}
		}
	}
	return best, best.steps != nil
}

// finish 比出不同的地方，并把实际说的话写成带时间的词。
func finish(script []ScriptLine, st []scriptToken, starts []int, parts []placed, words []Word) Matched {
	heard := hearTokens(words)
	from, to := parts[0].from, parts[len(parts)-1].to
	first, last := st[from].line, st[to-1].line
	out := Matched{S: words[0].S, E: words[len(words)-1].E, Line: first, Speaker: script[first].Speaker}
	var texts []string
	for i := first; i <= last; i++ {
		texts = append(texts, script[i].Text)
	}
	out.Script = strings.Join(texts, " ")
	want := func(a, b int) string { // 剧本原文，跨行时空一格
		var s []string
		for i := a; i < b; i++ {
			if t := st[i]; t.a != t.b {
				s = append(s, strings.TrimSpace(script[t.line].Text[t.a:t.b]))
			}
		}
		return Join(wordsOf(s))
	}
	var steps []step
	for s := starts[first]; s < from; s++ {
		steps = append(steps, step{s, none})
	}
	head := len(steps)
	for _, p := range parts {
		steps = append(steps, p.steps...)
	}
	// 去掉句尾没对上的剧本，再补到这句结束
	for len(steps) > head && steps[len(steps)-1].h == none {
		steps = steps[:len(steps)-1]
	}
	// 句首、句尾说错的字，对齐时会变成「多说一个、漏掉一个」，配成一对
	if tail := starts[last+1] - to; tail > 0 && tail <= 3 {
		i := len(steps)
		for i > head && steps[i-1].s == none {
			i--
		}
		for ; i < len(steps) && to < starts[last+1]; i++ {
			steps[i].s = to
			to++
		}
	}
	if head > 0 && head <= 3 {
		n := head
		for n < len(steps) && steps[n].s == none {
			n++
		}
		for n--; n >= head && head > 0; n-- {
			steps[n].s = steps[head-1].s
			steps = slices.Delete(steps, head-1, head)
			head--
			n--
		}
	}
	body := len(steps)
	for s := to; s < starts[last+1]; s++ {
		steps = append(steps, step{s, none})
	}
	whole := starts[last+1] - starts[first]
	out.Partial = (head+len(steps)-body)*2 > whole
	emit := func(text string, a, b int) { // a、b 是词的范围
		if text = strings.TrimSpace(text); text != "" {
			out.Words = append(out.Words, Word{words[a].S, words[b].E, text})
		}
	}
	used := none // 听到的词写到哪了，一个词拆成两个时只写一次
	surface := func(h heardToken) {
		for w := max(h.word, used+1); w <= h.to; w++ {
			emit(words[w].T, w, w)
			used = w
		}
	}
	for i := 0; i < len(steps); {
		v := steps[i]
		if v.s != none && v.h != none && same(st[v.s].token, heard[v.h].token) {
			t, h := st[v.s], heard[v.h]
			if t.a != t.b {
				emit(script[t.line].Text[t.a:t.b], h.word, h.to)
			}
			used = max(used, h.to)
			i++
			continue
		}
		var a, b, ha, hb = none, none, none, none
		edge := i < head || i >= body
		for i < len(steps) && (i < head || i >= body) == edge {
			v := steps[i]
			if v.s != none && v.h != none && same(st[v.s].token, heard[v.h].token) {
				break
			}
			if v.s != none {
				if a == none {
					a = v.s
				}
				b = v.s + 1
			}
			if v.h != none {
				if ha == none {
					ha = v.h
				}
				hb = v.h
				surface(heard[v.h])
			}
			i++
		}
		if edge && out.Partial {
			continue // 只说了一小半，不逐字列漏掉的
		}
		d := Diff{}
		if a != none {
			d.Want = trimMarks(want(a, b))
		}
		if ha != none {
			d.Heard = trimMarks(Join(words[heard[ha].word : heard[hb].to+1]))
		}
		if d != (Diff{}) {
			out.Diffs = append(out.Diffs, d)
		}
	}
	return out
}

func wordsOf(s []string) []Word {
	out := make([]Word, len(s))
	for i, t := range s {
		out[i].T = t
	}
	return out
}

func trimMarks(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return !spoken(r) && r != '%' })
}

// Issue 用一句话说清楚哪里和剧本不同，没有不同返回空。
func (m Matched) Issue() string {
	if m.Line == none {
		return "剧本里没有这句"
	}
	var wrong, less, more []string
	for _, d := range m.Diffs {
		switch {
		case d.Want != "" && d.Heard != "":
			wrong = append(wrong, "「"+d.Want+"」说成「"+d.Heard+"」")
		case d.Want != "":
			less = append(less, "「"+d.Want+"」")
		default:
			more = append(more, "「"+d.Heard+"」")
		}
	}
	var out []string
	if len(wrong) > 0 {
		out = append(out, strings.Join(wrong, "，"))
	}
	if len(less) > 0 {
		out = append(out, "漏了"+strings.Join(less, "、"))
	}
	if len(more) > 0 {
		out = append(out, "多了"+strings.Join(more, "、"))
	}
	if m.Partial {
		out = append(out, "这句台词没有说完")
	}
	return strings.Join(out, "；")
}

// Subtitles 把对好的句子写成字幕，太长的分开。
func Subtitles(list []Matched) []Line {
	var out []Line
	for _, m := range list {
		if len(m.Words) > 0 {
			out = append(out, sentences(m.Words)...)
		}
	}
	return out
}
