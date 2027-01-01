package cut

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/speech"
)

// 一键成片的选片：把每条素材里说的每一遍对到剧本的每一句，挑最好的。
// 这里只做判断，不读文件、不改时间线。

// filmUnit 是要选片的最小单位：剧本里的一句台词；没有剧本时是素材里说过的一句话。
type filmUnit struct {
	Scene         int
	Speaker, Text string
	Key           string // 文字相同的句子 Key 相同
	Size          int
}

// filmTake 是某句台词的一遍。时间是素材内的时间。
type filmTake struct {
	ID       string
	Media    *Media
	Order    int // 素材的导入顺序
	InUs     int64
	OutUs    int64
	PrevUs   int64 // 前一个字说完的时间，没有是 0
	NextUs   int64 // 后一个字开始的时间，没有是素材结尾
	Words    []speech.Word
	Said     speech.Said
	Score    float64
	OK       bool // 说得够全，能自动选用
	Issues   []string
	from, to int // 在这条素材全部词里的位置
}

func (t *filmTake) heard() string { return speech.Join(t.Words) }

// filmSource 是一条听过的素材。
type filmSource struct {
	Media *Media
	Order int
	Words []speech.Word
	Err   error // 没听成
	Scan  *filmScan
}

var (
	latinEnd = regexp.MustCompile(`([.!?]+["”’]?)\s+`)
	redoCall = regexp.MustCompile(`(?i)重来|重新来|再来一|再来吧|忘词|忘了词|说错|念错|不好意思|对不起.{0,3}(重|再)|卡了|咔|停一下|\bcut\b|\bng\b|one more|again|sorry`)
	longBeat = regexp.MustCompile(`…|——|\.\.\.|停顿|沉默`)
)

// filmUnits 把剧本拆成一句一句，太短的并到相邻的话里：单独一个「好」没法可靠地对上。
func filmUnits(scenes []speech.ScriptScene) []filmUnit {
	var out []filmUnit
	for i, s := range scenes {
		for _, l := range s.Lines {
			marked := reSentenceEnd.ReplaceAllString(l.Text, "$1\x00")
			marked = latinEnd.ReplaceAllString(marked, "$1 \x00")
			var parts []string
			for _, p := range strings.Split(marked, "\x00") {
				if strings.TrimSpace(p) == "" {
					continue
				}
				n := len(parts)
				switch {
				case speech.Size(p) == 0 && n > 0: // 只剩引号之类
					parts[n-1] += p
				case n > 0 && (speech.Size(parts[n-1]) < 4 || speech.Size(p) < 4):
					parts[n-1] += p
				default:
					parts = append(parts, p)
				}
			}
			for _, p := range parts {
				if p = strings.TrimSpace(p); speech.Size(p) > 0 {
					out = append(out, filmUnit{Scene: i, Speaker: l.Speaker, Text: p, Key: speech.Key(p), Size: speech.Size(p)})
				}
			}
		}
	}
	return out
}

func filmTakeID(m *Media, at int64) string { return fmt.Sprintf("%s@%d", m.ID, at) }

// filmTakes 找出每句台词的每一遍，返回值和 units 一一对应。
func filmTakes(units []filmUnit, sources []*filmSource) [][]*filmTake {
	out := make([][]*filmTake, len(units))
	lines := make([]string, len(units))
	for i, u := range units {
		lines[i] = u.Text
	}
	for _, src := range sources {
		all := speech.Takes(lines, src.Words)
		made := map[int]*filmTake{}
		for i, s := range all {
			t := made[s.From]
			if t == nil {
				next := len(src.Words)
				for _, v := range all[i:] {
					if v.From > s.From {
						next = v.From
						break
					}
				}
				t = newFilmTake(src, s, units[s.Line].Text, next)
				made[s.From] = t
			}
			out[s.Line] = append(out[s.Line], t)
		}
	}
	for i := range out {
		rankTakes(out[i])
	}
	return out
}

// newFilmTake 给一遍打分：说得全、没说错、没有长停顿、声音够大、没有黑场。next 是下一遍的开头。
func newFilmTake(src *filmSource, s speech.Said, text string, next int) *filmTake {
	words := src.Words[s.From:s.To]
	t := &filmTake{Media: src.Media, Order: src.Order, InUs: words[0].S, OutUs: words[len(words)-1].E, NextUs: src.Media.DurationUs, Words: words, Said: s, OK: s.Usable(), from: s.From, to: s.To}
	t.ID = filmTakeID(src.Media, t.InUs)
	if s.From > 0 {
		t.PrevUs = src.Words[s.From-1].E
	}
	if s.To < len(src.Words) {
		t.NextUs = src.Words[s.To].S
	}
	t.Score = 60*(float64(s.Hits)+0.9*float64(s.Near))/float64(max(1, s.Total)) + 40
	note := func(cost float64, text string) { t.Score -= cost; t.Issues = append(t.Issues, text) }
	if s.Wrong > 0 {
		note(float64(4*s.Wrong), fmt.Sprintf("说错或漏了 %d 个字", s.Wrong))
	}
	if s.Extra > 0 {
		note(min(16, float64(4*s.Extra)), fmt.Sprintf("多说了 %d 个字", s.Extra))
	}
	var gap int64
	for i := 1; i < len(words); i++ {
		gap = max(gap, words[i].S-words[i-1].E)
	}
	if gap > 800_000 && !longBeat.MatchString(text) {
		note(min(18, 5+sec(gap-800_000)*6), fmt.Sprintf("中间停了 %.1f 秒", sec(gap)))
	}
	if s.To < next {
		after := src.Words[s.To:next]
		n := 0
		for n < len(after) && n < 14 && after[n].S-t.OutUs < 4*Second {
			n++
		}
		if redoCall.MatchString(speech.Join(after[:n])) {
			note(15, "说完喊了重来")
		}
	}
	if scan := src.Scan; scan != nil {
		if db := scan.loudness(t.InUs, t.OutUs); db < -46 {
			note(15, "声音太小")
		} else if db < -36 {
			note(6, "声音偏小")
		} else {
			t.Score += min(0, (db+24)/6) // 差不多时选声音大一点的
		}
		if span := max(1, t.OutUs-t.InUs); overlapUs(scan.black, t.InUs, t.OutUs)*5 > span {
			note(30, "画面是黑的")
		} else if overlapUs(scan.freeze, t.InUs, t.OutUs)*10 > span*8 {
			note(5, "画面几乎不动")
		}
	}
	return t
}

func overlapUs(list []takeRange, a, b int64) (n int64) {
	for _, r := range list {
		n += max(0, min(b, r.Out)-max(a, r.In))
	}
	return n
}

// rankTakes 好的在前。一样好时同一条素材里取后说的：重拍一般说到满意为止。
func rankTakes(list []*filmTake) {
	slices.SortStableFunc(list, func(a, b *filmTake) int {
		if a.OK != b.OK {
			if a.OK {
				return -1
			}
			return 1
		}
		if d := a.Score - b.Score; math.Abs(d) > 0.5 {
			return cmp.Compare(b.Score, a.Score)
		}
		if a.Order == b.Order {
			return cmp.Compare(b.InUs, a.InUs)
		}
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Order, b.Order))
	})
}

const filmSkip = "-" // 用户选了「不用这句」

// chooseTakes 每句选一遍。picks 是用户换过的：句子序号 → 哪一遍。
func chooseTakes(units []filmUnit, takes [][]*filmTake, picks map[int]string) []*filmTake {
	options := make([][]*filmTake, len(units))
	groups := map[string][]int{}
	for i, u := range units {
		for _, t := range takes[i] {
			if t.OK {
				options[i] = append(options[i], t)
			}
		}
		groups[u.Key] = append(groups[u.Key], i)
	}
	forced := map[int]bool{}
	for i, id := range picks {
		if i < 0 || i >= len(units) {
			continue
		}
		if id == filmSkip {
			options[i], forced[i] = nil, true
			continue
		}
		for _, t := range takes[i] {
			if t.ID == id {
				options[i], forced[i] = []*filmTake{t}, true
			}
		}
	}
	// 剧本里出现几次的同一句，每次用不同的一遍，不能当成重复删掉
	for _, same := range groups {
		if len(same) > 1 {
			shareTakes(units, takes, options, same, forced)
		}
	}
	return smoothTakes(options)
}

// shareTakes 把几遍分给剧本里文字相同的几句：先看前后文对不对得上，再按先后。
func shareTakes(units []filmUnit, takes, options [][]*filmTake, same []int, forced map[int]bool) {
	used := map[string]bool{}
	var open []int
	for _, i := range same {
		if !forced[i] {
			open = append(open, i)
		} else if len(options[i]) > 0 {
			used[options[i][0].ID] = true
		}
	}
	if len(open) == 0 {
		return
	}
	free := slices.DeleteFunc(slices.Clone(options[open[0]]), func(t *filmTake) bool { return used[t.ID] })
	near := func(i int, t *filmTake) int { // 同一条素材里，前一句、后一句是不是剧本里的上下句
		n := 0
		for _, d := range []int{-1, 1} {
			if j := i + d; j >= 0 && j < len(units) && units[j].Key != units[i].Key {
				for _, o := range takes[j] {
					if o.Media == t.Media && (d < 0 && o.to <= t.from && t.InUs-o.OutUs < 6*Second || d > 0 && o.from >= t.to && o.InUs-t.OutUs < 6*Second) {
						n++
						break
					}
				}
			}
		}
		return n
	}
	got := map[int]*filmTake{}
	for want := 2; want > 0; want-- {
		for _, i := range open {
			if got[i] != nil {
				continue
			}
			for _, t := range free {
				if !used[t.ID] && near(i, t) >= want {
					got[i], used[t.ID] = t, true
					break
				}
			}
		}
	}
	// 剩下的没有前后文可依，最好的几遍按拍摄先后对到剧本先后
	var rest []int
	for _, i := range open {
		if got[i] == nil {
			rest = append(rest, i)
		}
	}
	var left []*filmTake
	for _, t := range free {
		if !used[t.ID] && len(left) < len(rest) {
			left = append(left, t)
		}
	}
	slices.SortStableFunc(left, func(a, b *filmTake) int { return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.InUs, b.InUs)) })
	for k, t := range left {
		got[rest[k]] = t
	}
	for _, i := range open {
		options[i] = nil
		if t := got[i]; t != nil {
			options[i] = []*filmTake{t}
		}
	}
}

// smoothTakes 在分数差不多时，优先用和上一句连着说的那遍，少跳切。
func smoothTakes(options [][]*filmTake) []*filmTake {
	type state struct {
		v    float64
		back int
	}
	score := make([][]state, len(options))
	prev := -1
	var order []int
	for i, list := range options {
		if len(list) == 0 {
			continue
		}
		score[i] = make([]state, len(list))
		for k, t := range list {
			best := state{0, -1}
			if prev >= 0 {
				best.v = math.Inf(-1)
				for j, p := range options[prev] {
					v := score[prev][j].v
					if p.Media == t.Media && t.from >= p.to {
						if t.from-p.to <= 2 && t.InUs-p.OutUs < 4*Second {
							v += 6
						} else {
							v += 1
						}
					}
					if v > best.v {
						best = state{v, j}
					}
				}
			}
			score[i][k] = state{best.v + t.Score, best.back}
		}
		prev = i
		order = append(order, i)
	}
	out := make([]*filmTake, len(options))
	at := -1
	for n := len(order) - 1; n >= 0; n-- {
		i := order[n]
		if at < 0 {
			at = 0
			for k := range score[i] {
				if score[i][k].v > score[i][at].v+1e-9 {
					at = k
				}
			}
		}
		out[i] = options[i][at]
		at = score[i][at].back
	}
	return out
}

// takeReason 用一句话说明为什么选这一遍。
func takeReason(chosen *filmTake, all []*filmTake, byUser bool) string {
	usable := 0
	for _, t := range all {
		if t.OK {
			usable++
		}
	}
	state := "说得完整"
	if len(chosen.Issues) > 0 {
		state = strings.Join(chosen.Issues, "、")
	}
	switch {
	case byUser:
		return "你换成了这一遍。" + state
	case len(all) == 1 && len(chosen.Issues) > 0:
		return "只有这一遍，" + state + "，请核对"
	case len(all) == 1:
		return "只有这一遍，" + state
	case len(chosen.Issues) > 0:
		return fmt.Sprintf("共 %d 遍，这遍最好：%s", len(all), state)
	case usable == 1:
		return fmt.Sprintf("共 %d 遍，只有这遍说完整了", len(all))
	}
	for _, t := range all {
		if t != chosen && t.OK && len(t.Issues) == 0 {
			return fmt.Sprintf("共 %d 遍，这遍说得完整，接得也顺", len(all))
		}
	}
	return fmt.Sprintf("共 %d 遍，这遍说得完整，没有别的遍那些问题", len(all))
}

// ---------- 没有剧本 ----------

// filmUtterances 没有剧本时把说过的话当成台词：同样的话算同一句的几遍，按第一次出现的先后排。
func filmUtterances(sources []*filmSource, dedupe bool) ([]filmUnit, [][]*filmTake) {
	type utter struct {
		src      *filmSource
		from, to int
		text     string
		size     int
		drop     bool
	}
	var list []*utter
	for _, src := range sources {
		for a := 0; a < len(src.Words); {
			b := a + 1
			for b < len(src.Words) && src.Words[b].S-src.Words[b-1].E < 700_000 && !strings.ContainsAny(src.Words[b-1].T, "。！？!?") {
				b++
			}
			text := speech.Join(src.Words[a:b])
			if n := speech.Size(text); n > 0 {
				list = append(list, &utter{src: src, from: a, to: b, text: text, size: n, drop: n <= 16 && redoCall.MatchString(text)})
			}
			a = b
		}
	}
	// 同一句话有的遍一口气说完，有的遍中间停了一下被分成几段：停开的几段按说完整的那遍合起来
	if dedupe {
		seen := map[string]bool{}
		for _, full := range slices.Clone(list) {
			if full.drop || full.size < 4 || seen[full.text] {
				continue
			}
			seen[full.text] = true
			for _, src := range sources {
				for _, s := range speech.Takes([]string{full.text}, src.Words) {
					if !s.Usable() {
						continue
					}
					a := slices.IndexFunc(list, func(u *utter) bool { return u.src == src && u.from == s.From })
					if a < 0 || list[a].to >= s.To {
						continue
					}
					b := a + 1
					for b < len(list) && list[b].src == src && list[b].to <= s.To {
						b++
					}
					if list[b-1].to != s.To || src.Words[s.To-1].E-src.Words[s.From].S > 15*Second {
						continue
					}
					text := speech.Join(src.Words[s.From:s.To])
					list = slices.Replace(list, a, b, &utter{src: src, from: s.From, to: s.To, text: text, size: speech.Size(text)})
				}
			}
		}
	}
	covers := func(a, b *utter) (speech.Said, bool) { // b 里有没有完整说过 a
		best, ok := speech.Said{}, false
		for _, s := range speech.Takes([]string{a.text}, b.src.Words[b.from:b.to]) {
			if s.Usable() && (!ok || s.Score > best.Score) {
				best, ok = s, true
			}
		}
		return best, ok
	}
	type group struct {
		head    *utter
		members []*utter
		last    int
	}
	var groups []*group
	for i, u := range list {
		if u.drop {
			continue
		}
		// 说到一半又从头说：后面紧跟着更完整的一遍
		for _, v := range list[i+1 : min(len(list), i+4)] {
			if dedupe && !v.drop && v.src == u.src && v.size > u.size && sharedHead(u.text, v.text)*10 >= min(u.size, v.size)*7 && sharedHead(u.text, v.text) >= 2 {
				u.drop = true
				break
			}
		}
		if u.drop {
			continue
		}
		var home *group
		if dedupe {
			for _, g := range groups {
				// 「好的」这样的短句到处都会说，只有挨着说才算重拍
				if u.size < 4 && i-g.last > 2 {
					continue
				}
				if min(u.size, g.head.size)*10 < max(u.size, g.head.size)*7 {
					continue
				}
				if _, ok := covers(g.head, u); ok {
					home = g
					break
				}
				if _, ok := covers(u, g.head); ok {
					home = g
					break
				}
			}
		}
		if home == nil {
			home = &group{head: u}
			groups = append(groups, home)
		}
		home.members = append(home.members, u)
		home.last = i
	}
	units := make([]filmUnit, len(groups))
	takes := make([][]*filmTake, len(groups))
	for i, g := range groups {
		// 说得最长的一遍当标准，其余按它比
		full := slices.MaxFunc(g.members, func(a, b *utter) int { return cmp.Compare(a.size, b.size) })
		units[i] = filmUnit{Text: full.text, Key: fmt.Sprint("u", i), Size: full.size}
		for _, u := range g.members {
			s := speech.Said{Line: i, From: u.from, To: u.to, Total: full.size, Hits: u.size}
			if v, ok := covers(full, u); ok && u != full {
				s.Hits, s.Near, s.Wrong, s.Extra = v.Hits, v.Near, v.Wrong, v.Extra
			} else if u != full {
				s.Hits, s.Wrong = min(u.size, full.size), max(1, full.size-u.size)
			}
			next := len(u.src.Words)
			for _, v := range list {
				if v.src == u.src && v.from >= u.to && !v.drop {
					next = v.from
					break
				}
			}
			t := newFilmTake(u.src, s, full.text, next)
			t.OK = true
			takes[i] = append(takes[i], t)
		}
		rankTakes(takes[i])
	}
	return units, takes
}

// sharedHead 两句话开头有几个字相同。
func sharedHead(a, b string) int {
	x, y := strings.Fields(speech.Key(a)), strings.Fields(speech.Key(b))
	n := 0
	for n < len(x) && n < len(y) && x[n] == y[n] {
		n++
	}
	return n
}

// ---------- 空镜 ----------

// 这些字到处都有，文件名里出现不算对得上
var emptyWords = strings.NewReplacer("空镜头", " ", "空镜", " ", "镜头", " ", "素材", " ", "视频", " ", "画面", " ", "场景", " ", "片段", " ", "拍摄", " ", "内景", " ", "外景", " ", "转场", " ", "最终", " ", "版本", " ")
var sceneNumber = regexp.MustCompile(`第?\s*([0-9一二三四五六七八九十百]+)\s*场`)

// brollScore 说明这条素材和这场戏对得上多少，不到 1 不用。
func brollScore(scene speech.ScriptScene, m *Media, an *MediaAnalysis) float64 {
	name := strings.TrimSuffix(m.Name, filepath.Ext(m.Name))
	score := 0.0
	if a, b := sceneNumber.FindStringSubmatch(scene.Title), sceneNumber.FindStringSubmatch(name); a != nil && b != nil {
		if speech.Key(a[1]) != speech.Key(b[1]) {
			return 0 // 文件名写明是别的场
		}
		score += 2
	}
	clean := func(s string) string {
		return emptyWords.Replace(sceneNumber.ReplaceAllString(strings.ToLower(s), " "))
	}
	want := map[string]bool{}
	for _, part := range strings.Fields(clean(scene.Text)) {
		for g := range bigrams(part) {
			if len([]rune(g)) > 1 {
				want[g] = true
			}
		}
	}
	hit := func(text string) (n float64) {
		seen := map[string]bool{}
		for _, part := range strings.FieldsFunc(clean(text), func(r rune) bool { return strings.ContainsRune(" _-·.,，。、；;()（）", r) }) {
			for g := range bigrams(part) {
				if want[g] && !seen[g] {
					seen[g] = true
					n++
				}
			}
		}
		return n
	}
	score += hit(name) + hit(m.Note)
	if an != nil {
		desc := 0.0
		for _, s := range an.Shots {
			desc = max(desc, hit(s.Desc)*0.5+hit(strings.Join(s.Tags, " ")))
		}
		score += desc
	}
	return score
}

// matchBroll 给没有台词的场次配空镜，一条只用一次。返回 场次 → 素材。
func matchBroll(scenes []speech.ScriptScene, clips []*filmSource, analysis func(*Media) *MediaAnalysis) map[int]*filmSource {
	type pair struct {
		scene int
		src   *filmSource
		v     float64
	}
	var all []pair
	for i, s := range scenes {
		if len(s.Lines) > 0 {
			continue
		}
		for _, src := range clips {
			if v := brollScore(s, src.Media, analysis(src.Media)); v >= 1 {
				all = append(all, pair{i, src, v})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b pair) int { return cmp.Compare(b.v, a.v) })
	out := map[int]*filmSource{}
	used := map[*filmSource]bool{}
	for _, p := range all {
		if out[p.scene] == nil && !used[p.src] {
			out[p.scene], used[p.src] = p.src, true
		}
	}
	return out
}

// filmMark 是片段上的标记：一键成片放的，属于哪句台词。再做一次时据此只换自己的。
func filmMark(kind, key string) string {
	sum := sha256.Sum256([]byte(key))
	return kind + ":" + hex.EncodeToString(sum[:4])
}
