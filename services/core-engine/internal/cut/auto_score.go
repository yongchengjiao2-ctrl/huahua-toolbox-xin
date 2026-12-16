package cut

import (
	"fmt"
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
	start = max(start, shots[0].StartUs)
	end = min(end, shots[len(shots)-1].EndUs())
	if end-start < 4*Second {
		return nil, "画面不足 4 秒，仅匹配音效。"
	}
	n := min(int((end-start+25*Second-1)/(25*Second)), 12)
	if end-start >= 12*Second && len(shots) > 1 {
		n = max(n, 2)
	}
	bounds := []int64{start}
	for i := 1; i < n; i++ {
		target := start + (end-start)*int64(i)/int64(n)
		best, distance := target, end-start
		for _, c := range shots {
			x := c.StartUs
			if x-bounds[len(bounds)-1] < 4*Second || end-x < 4*Second {
				continue
			}
			delta := max(x, target) - min(x, target)
			if delta > (end-start)/int64(n)/2 {
				continue
			}
			for _, s := range speech {
				if s.StartUs < x && s.EndUs() > x {
					delta += 3 * Second
					break
				}
			}
			if delta < distance {
				best, distance = x, delta
			}
		}
		if best-bounds[len(bounds)-1] >= 4*Second {
			bounds = append(bounds, best)
		}
	}
	bounds = append(bounds, end)
	used := map[string]bool{}
	cache := map[string][]MusicItem{}
	var out []autoSoundEvent
	for i, a := range bounds[:len(bounds)-1] {
		if len(out) >= limit {
			break
		}
		b := bounds[i+1]
		var scene strings.Builder
		for _, group := range [][]*Clip{shots, speech} {
			for _, c := range group {
				if c.StartUs < b && c.EndUs() > a {
					scene.WriteString(c.Name + " " + c.Text)
				}
			}
		}
		for _, v := range fx {
			if v.TargetUs >= a && v.TargetUs < b && v.Query != "转场" {
				scene.WriteString(v.Query)
			}
		}
		mood := "氛围"
		for _, g := range [][]string{{"紧张", "追逐", "打斗", "心跳", "危机", "逃", "危险"}, {"悲伤", "悲伤", "离别", "哭泣", "伤感", "眼泪"}, {"温馨", "拥抱", "微笑", "温馨", "幸福"}, {"悬疑", "疑惑", "黑夜", "秘密", "恐怖"}} {
			if containsSound(scene.String(), g[1:]) {
				mood = g[0]
				break
			}
		}
		for _, query := range []string{mood, "纯音乐", ""} {
			if _, ok := cache[query]; !ok {
				cache[query] = e.Music.Search(query, "音乐", 1, 60).Items
			}
			for _, it := range cache[query] {
				if used[it.ID] || used[it.Name] || it.Name == "" || int64(it.DurationSec*1e6) < b-a {
					continue
				}
				used[it.ID] = true
				used[it.Name] = true
				out = append(out, autoSoundEvent{Music: true, soundEvent: soundEvent{fmt.Sprintf("music_%d", a), a, "配乐 · " + mood, "分段配乐 · 低音量淡入淡出"}, Confidence: .55, Volume: .10, DurationUs: b - a, LibraryID: it.ID, Name: it.Name})
				break
			}
			if len(out) > 0 && out[len(out)-1].TargetUs == a {
				break
			}
		}
	}
	if len(out) < len(bounds)-1 {
		return out, "部分段落缺少足够长的不同音乐，已留白。"
	}
	return out, ""
}
