package speech

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// 在一条素材听到的全部词里找某句台词说了几遍。和 Match 不同：不看识别怎么断句，
// 一口气连说三遍也能分开；每一遍都给出说对了多少。

// Said 是某句台词的一遍。From、To 是 words 的下标，To 不含。
type Said struct {
	Line     int
	From, To int
	Total    int     // 这句台词有几个字（英文按词）
	Hits     int     // 说对的
	Near     int     // 读音很近、多半是识别写错的
	Wrong    int     // 说成了别的，或者漏掉的
	Extra    int     // 中间多说的
	Score    float64 // 越高越像，满分是 Total 的两倍
}

// Usable 说明这一遍能当这句台词用。短句错一个字意思就变了，所以要求更严。
func (s Said) Usable() bool {
	if s.Extra > max(2, s.Total/2) {
		return false
	}
	if s.Total < 6 {
		return s.Wrong == 0 && s.Hits > 0 && s.Near*2 <= s.Total
	}
	return s.Wrong*4 <= s.Total && s.Hits*2 > s.Total
}

// Size 一句话有几个字（英文按词），标点不算。
func Size(text string) int { return len(tokens(text)) }

// Key 是比对用的写法：去掉标点、大小写和数字写法的差别。
func Key(text string) string {
	var b strings.Builder
	for _, t := range tokens(text) {
		b.WriteString(t.norm)
		b.WriteByte(' ')
	}
	return b.String()
}

var toneless = strings.NewReplacer("ā", "a", "á", "a", "ǎ", "a", "à", "a", "ē", "e", "é", "e", "ě", "e", "è", "e", "ī", "i", "í", "i", "ǐ", "i", "ì", "i",
	"ō", "o", "ó", "o", "ǒ", "o", "ò", "o", "ū", "u", "ú", "u", "ǔ", "u", "ù", "u", "ǖ", "v", "ǘ", "v", "ǚ", "v", "ǜ", "v", "ü", "v")

// syllables 每个读音去掉声调，平翘舌、前后鼻音、n 和 l 这些容易听混的并在一起。
var syllables = sync.OnceValue(func() []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(pinyinText), "\n") {
		s, _, _ := strings.Cut(line, " ")
		s = toneless.Replace(s)
		for _, v := range [][2]string{{"zh", "z"}, {"ch", "c"}, {"sh", "s"}, {"l", "n"}} {
			if rest, ok := strings.CutPrefix(s, v[0]); ok {
				s = v[1] + rest
				break
			}
		}
		for _, v := range []string{"ang", "eng", "ing"} {
			if strings.HasSuffix(s, v) {
				s = strings.TrimSuffix(s, "g")
			}
		}
		out = append(out, s)
	}
	return out
})

const (
	hitFar  = iota // 不是一个字
	hitNear        // 读音很近
	hitSame
)

func likeness(script, heard token, syl []string) uint8 {
	if same(script, heard) {
		return hitSame
	}
	a, n := utf8.DecodeRuneInString(script.norm)
	b, m := utf8.DecodeRuneInString(heard.norm)
	if n == len(script.norm) && m == len(heard.norm) {
		if !cjk(a) || !cjk(b) {
			return hitFar
		}
		p := pinyin()
		for _, x := range p[a] {
			for _, y := range p[b] {
				if syl[x] == syl[y] {
					return hitNear
				}
			}
		}
		return hitFar
	}
	if len(script.norm) > 3 && len(heard.norm) > 3 && script.norm[0] != '#' && heard.norm[0] != '#' && close2(script.norm, heard.norm) {
		return hitNear
	}
	return hitFar
}

// Takes 找出每句台词在这段话里的每一遍。同一段话只归给最像的那句；
// 文字相同的台词会各自得到同样的结果，由调用方分配。说得不全、说错的也会列出来，用 Usable 区分。
func Takes(lines []string, words []Word) []Said {
	heard := hearTokens(words)
	if len(heard) == 0 {
		return nil
	}
	syl := syllables()
	vocab := map[string]int{}
	ids := make([]int, len(heard))
	var kinds []token
	for i, h := range heard {
		id, ok := vocab[h.norm]
		if !ok {
			id = len(kinds)
			vocab[h.norm] = id
			kinds = append(kinds, h.token)
		}
		ids[i] = id
	}
	rows := map[string][]uint8{}
	row := func(t token) []uint8 {
		key := t.norm
		if t.name {
			key = "^" + key
		}
		if v, ok := rows[key]; ok {
			return v
		}
		v := make([]uint8, len(kinds))
		for i, k := range kinds {
			v[i] = likeness(t, k, syl)
		}
		rows[key] = v
		return v
	}
	type found struct {
		Said
		a, b int // 词块下标
	}
	var all []found
	seen := map[string]int{}
	twins := map[int][]int{}
	for i, text := range lines {
		script := tokens(text)
		if len(script) == 0 {
			continue
		}
		key := Key(text)
		if first, ok := seen[key]; ok {
			twins[first] = append(twins[first], i)
			continue
		}
		seen[key] = i
		like := make([][]uint8, len(script))
		for k, t := range script {
			like[k] = row(t)
		}
		for _, s := range spots(like, ids) {
			s.Line = i
			all = append(all, found{s, s.From, s.To})
		}
	}
	// 一段话只归给一句：总分最高的不重叠组合。短句常常是长句的一部分，长句分高，自然胜出
	slices.SortStableFunc(all, func(x, y found) int { return cmp.Or(x.b-y.b, x.a-y.a) })
	best := make([]float64, len(all)+1)
	from := make([]int, len(all))
	take := make([]bool, len(all))
	for i, f := range all {
		k, _ := slices.BinarySearchFunc(all[:i], f.a+1, func(x found, v int) int { return x.b - v })
		from[i] = k
		best[i+1] = best[i]
		if v := best[k] + f.Score; v > best[i]+1e-9 {
			best[i+1], take[i] = v, true
		}
	}
	var out []Said
	for i := len(all); i > 0; {
		if !take[i-1] {
			i--
			continue
		}
		f := all[i-1]
		s := f.Said
		s.From, s.To = heard[f.a].word, heard[f.b-1].to+1
		out = append(out, s)
		for _, twin := range twins[s.Line] {
			s.Line = twin
			out = append(out, s)
		}
		i = from[i-1]
	}
	slices.SortStableFunc(out, func(x, y Said) int { return cmp.Or(x.From-y.From, x.Line-y.Line) })
	return out
}

// spots 找出一句台词的每一遍，互不重叠。
func spots(like [][]uint8, heard []int) []Said {
	m, n := len(like), len(heard)
	type cell struct {
		v     float64
		start int32
		hit   int16
		near  int16
		wrong int16
		extra int16
	}
	prev, cur := make([]cell, n+1), make([]cell, n+1)
	for j := range prev {
		prev[j].start = int32(j)
	}
	for i := 1; i <= m; i++ {
		cur[0] = cell{v: -float64(i), wrong: int16(i)}
		for j := 1; j <= n; j++ {
			c := prev[j-1]
			switch like[i-1][heard[j-1]] {
			case hitSame:
				c.v += 2
				c.hit++
			case hitNear:
				c.v += 1.2
				c.near++
			default:
				c.v -= 1.2
				c.wrong++
			}
			if d := prev[j]; d.v-1 > c.v { // 漏了一个字
				c = d
				c.v--
				c.wrong++
			}
			if d := cur[j-1]; d.v-0.8 > c.v { // 多说一个字
				c = d
				c.v -= 0.8
				c.extra++
			}
			cur[j] = c
		}
		prev, cur = cur, prev
	}
	type end struct {
		cell
		at int
	}
	var ends []end
	for j := 1; j <= n; j++ {
		c := prev[j]
		got := int(c.hit) + int(c.near)
		if c.v > 0 && got*2 >= m && (got > 1 || m == 1) && int(c.start) < j {
			ends = append(ends, end{c, j})
		}
	}
	// 分一样时留后面那遍的写法：开头更靠近结尾，少带多余的话
	slices.SortStableFunc(ends, func(a, b end) int {
		return cmp.Or(cmp.Compare(b.v, a.v), (a.at-int(a.start))-(b.at-int(b.start)), a.at-b.at)
	})
	var out []Said
	busy := make([]bool, n+1)
	for _, e := range ends {
		a, b := int(e.start), e.at
		free := true
		for j := a; j < b; j++ {
			if busy[j] {
				free = false
				break
			}
		}
		if !free {
			continue
		}
		for j := a; j < b; j++ {
			busy[j] = true
		}
		out = append(out, Said{From: a, To: b, Total: m, Hits: int(e.hit), Near: int(e.near), Wrong: int(e.wrong), Extra: int(e.extra), Score: e.v})
	}
	return out
}
