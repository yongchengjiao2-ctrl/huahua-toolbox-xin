package cut

import (
	"fmt"
	"sort"
	"strings"
)

func existingMusic(p *Project, start, end int64) bool {
	for _, t := range p.Tracks {
		if t.Kind != TrackAudio {
			continue
		}
		for _, c := range t.Clips {
			if c.EndUs() <= start || c.StartUs >= end {
				continue
			}
			if t.AudioRole == "music" || containsSound(strings.ToLower(t.Name+" "+c.Name), []string{"音乐", "配乐", "bgm", "music", "伴奏"}) {
				return true
			}
		}
	}
	return false
}

// Keep score changes on cuts, biasing the switch away from spoken phrases.
func (e *Engine) planScore(p *Project, start, end int64, fx []autoSoundEvent, limit int) ([]autoSoundEvent, string) {
	if existingMusic(p, start, end) {
		return nil, "选区已有配乐，已保留原轨。可改选未配乐的区间。"
	}
	if end-start < 4*Second {
		return nil, "选区短于 4 秒，仅匹配音效。"
	}
	var shots, speech []*Clip
	for _, t := range p.Tracks {
		if t.Hidden {
			continue
		}
		for _, c := range t.Clips {
			if c.StartUs >= end || c.EndUs() <= start {
				continue
			}
			if t.Main && (c.Kind == "video" || c.Kind == "image") {
				shots = append(shots, c)
			}
			if c.Kind == "caption" || c.Kind == "text" {
				speech = append(speech, c)
			}
		}
	}
	if len(shots) == 0 {
		return nil, "主轨没有可配乐画面。"
	}
	sort.SliceStable(shots, func(i, j int) bool { return shots[i].StartUs < shots[j].StartUs })
	start = max(start, shots[0].StartUs)
	end = min(end, shots[len(shots)-1].EndUs())
	if end-start < 4*Second {
		return nil, "画面不足 4 秒，仅匹配音效。"
	}
	// Follow emotional changes first. Fill long undifferentiated spans near shot cuts.
	bounds := []int64{start}
	moodBefore := ""
	for _, shot := range shots {
		x := max(start, shot.StartUs)
		mood := scoreMood(shots, speech, fx, x, min(end, shot.EndUs()))
		if mood != "氛围" && moodBefore != "" && mood != moodBefore && x-bounds[len(bounds)-1] >= 4*Second && end-x >= 4*Second {
			bounds = append(bounds, x)
		}
		if mood != "氛围" {
			moodBefore = mood
		}
	}
	bounds = append(bounds, end)
	anchors := bounds
	bounds = []int64{start}
	for i, b := range anchors[1:] {
		a := anchors[i]
		n := int((b - a + 15*Second - 1) / (15 * Second))
		if len(anchors) == 2 && b-a >= 10*Second {
			n = max(n, 2)
		}
		for j := 1; j < n && len(bounds) < autoSoundLimit; j++ {
			target := a + (b-a)*int64(j)/int64(n)
			best, dist := target, int64(4*Second)
			for _, c := range shots {
				x := c.StartUs
				if x-bounds[len(bounds)-1] < 4*Second || b-x < 4*Second {
					continue
				}
				delta := max(x, target) - min(x, target)
				for _, s := range speech {
					if s.StartUs < x && s.EndUs() > x {
						delta += 3 * Second
						break
					}
				}
				if delta < dist {
					best, dist = x, delta
				}
			}
			if best-bounds[len(bounds)-1] >= 4*Second && b-best >= 4*Second {
				bounds = append(bounds, best)
			}
		}
		bounds = append(bounds, b)
		if len(bounds) > autoSoundLimit {
			break
		}
	}
	used := map[string]bool{}
	cache := map[string][]MusicItem{}
	var out []autoSoundEvent
	for i, a := range bounds[:len(bounds)-1] {
		if len(out) >= limit {
			break
		}
		b := bounds[i+1]
		mood := scoreMood(shots, speech, fx, a, b)
		cuts, spoken := 0, false
		for _, c := range shots {
			if c.StartUs >= a && c.StartUs < b {
				cuts++
			}
		}
		for _, c := range speech {
			if c.StartUs < b && c.EndUs() > a {
				spoken = true
				break
			}
		}
		for _, query := range []string{mood} {
			if _, ok := cache[query]; !ok {
				cache[query] = e.Music.Search(query, "音乐", 1, 60).Items
			}
			for _, it := range cache[query] {
				if used[it.ID] || used[it.Name] || it.Name == "" || it.DurationSec > 0 && int64(it.DurationSec*1e6) < b-a {
					continue
				}
				used[it.ID] = true
				used[it.Name] = true
				out = append(out, autoSoundEvent{Music: true, soundEvent: soundEvent{fmt.Sprintf("music_%d", a), a, "配乐 · " + mood, "分段配乐 · 低音量淡入淡出"}, Confidence: .55, Volume: .10, DurationUs: b - a - min(600000, (b-a)/10), LibraryID: it.ID, Name: it.Name})
				break
			}
			if len(out) > 0 && out[len(out)-1].TargetUs == a {
				break
			}
		}
		if len(out) > 0 && out[len(out)-1].TargetUs == a {
			continue
		}
		off := min(800000, (b-a)/10)
		if mood == "悲伤" || mood == "悬疑" {
			off = min(1500000, (b-a)/6)
		}
		if b-a > 30*Second || i >= 128 {
			break
		}
		tempo := palettes[mood].tempo + min(18, int(int64(cuts)*10*Second/(b-a))*2)
		level := .23
		if spoken {
			level = .14
			tempo -= 4
		}
		cue := scoreCue{mood, tempo, i}
		reason := fmt.Sprintf("本机作曲 · %d 个镜头起点 · 尾部留白 %.1f 秒", cuts, float64(off)/1e6)
		if spoken {
			reason += " · 对白降音量"
		}
		out = append(out, autoSoundEvent{Music: true, Score: &cue, soundEvent: soundEvent{fmt.Sprintf("music_%d", a), a, "配乐 · " + mood, reason}, Confidence: .55, Volume: level, DurationUs: b - a - off, Name: cue.name()})
	}
	if len(out) < len(bounds)-1 || bounds[len(bounds)-1] != end {
		return out, "部分段落超过本次上限，建议分区间处理。"
	}
	return out, ""
}

func scoreMood(shots, speech []*Clip, fx []autoSoundEvent, a, b int64) string {
	var scene strings.Builder
	for _, group := range [][]*Clip{shots, speech} {
		for _, c := range group {
			if c.StartUs < b && c.EndUs() > a {
				scene.WriteString(" " + c.Name + " " + c.Text)
			}
		}
	}
	for _, v := range fx {
		if v.TargetUs >= a && v.TargetUs < b {
			scene.WriteString(" " + v.Query)
		}
	}
	text := strings.ToLower(scene.String())
	for _, g := range [][]string{
		{"紧张", "追逐", "打斗", "心跳", "危机", "快跑", "逃", "危险", "run!", "fight", "danger", "chase"},
		{"悲伤", "离别", "哭泣", "伤感", "眼泪", "再见", "失去", "goodbye", "tears", "miss you", "sorry"},
		{"温馨", "拥抱", "微笑", "幸福", "我爱你", "love you", "smile", "hug", "thank you"},
		{"悬疑", "疑惑", "黑夜", "秘密", "恐怖", "是谁", "secret", "who's there", "mystery"},
	} {
		if containsSound(text, g) {
			return g[0]
		}
	}
	return "氛围"
}
