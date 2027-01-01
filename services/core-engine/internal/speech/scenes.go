package speech

import "strings"

// ScriptScene 是剧本里的一场戏。没有场次标题时，整份剧本算一场。
type ScriptScene struct {
	Title string       // 场次标题原文，可能为空
	Text  string       // 这一场的全文，含标题和动作描写
	Lines []ScriptLine // 这一场的台词，可能一句都没有
}

// ParseScenes 按场次拆剧本，台词的认法和 ParseScript 相同。
func ParseScenes(text string) []ScriptScene {
	type scene struct {
		ScriptScene
		said, plain []ScriptLine
		body        []string
	}
	scenes := []*scene{{}}
	any := false
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(raw), "#*->·•"))
		line = strings.TrimSpace(strings.ReplaceAll(line, "**", ""))
		if line == "" {
			continue
		}
		cur := scenes[len(scenes)-1]
		if sceneHead.MatchString(line) {
			// 「第一集」「第一场」「内景 …」连着写时是同一场的标题
			if cur.Title != "" && len(cur.body) == 1 && len(cur.said)+len(cur.plain) == 0 {
				cur.Title += " " + line
				cur.body[0] = cur.Title
				continue
			}
			cur = &scene{}
			cur.Title = line
			cur.body = []string{line}
			scenes = append(scenes, cur)
			continue
		}
		cur.body = append(cur.body, line)
		if strings.HasPrefix(line, "△") || strings.HasPrefix(line, "▲") || metaLine.MatchString(strings.ToLower(line)) {
			continue
		}
		line = strings.TrimSpace(aside.ReplaceAllString(line, ""))
		if len(tokens(line)) == 0 {
			continue
		}
		if m := speaker.FindStringSubmatch(line); m != nil && !digitsOnly(m[1]) {
			if t := strings.Trim(strings.TrimSpace(m[2]), "“”\""); len(tokens(t)) > 0 {
				cur.said = append(cur.said, ScriptLine{strings.TrimSpace(m[1]), t})
				any = true
			}
			continue
		}
		cur.plain = append(cur.plain, ScriptLine{"", line})
	}
	var out []ScriptScene
	for _, s := range scenes {
		if len(s.body) == 0 {
			continue
		}
		s.Lines = s.plain
		if any {
			s.Lines = s.said
		}
		s.Text = strings.Join(s.body, "\n")
		out = append(out, s.ScriptScene)
	}
	return out
}
