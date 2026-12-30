package cut

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"huahua-toolbox/core-engine/internal/cutjob"
)

var (
	studioPunct         = regexp.MustCompile(`(?:不要有|不需要有?|不要|不留|不带有|需要没有|没有|去除掉?|清理掉?|去掉|去|删除掉?|删掉|移除掉?|取消|清除掉?|不带|无|不保留|不含|不用|清空|消除|抹掉)?(?:所有|一切|全部|中英文|中文和英文|中英|英文和中文|多余的|任何|的)*(?:标点(?:符号)?|标点符号|变电符号|标点付号|标点符好|标点符|标电符号)(?:都|全部|全都|通通)?(?:去掉|去除|删掉|删除|清掉|移除|不要|不留)?`)
	studioPunctVerb     = regexp.MustCompile(`不要|不需要|不用|没有|不带|不含|不留|不保留|去|删|消除|移除|取消|清|抹掉|无标点`)
	studioLang          = regexp.MustCompile(`^(?:只要|仅要|只|仅|只想要|只需|需要|要|只用|使用|只留|仅留|保留|保留下|留|留下|显示|用|做成|改成|换成|切换为|切换到|切换|改为|变成|设为|输出|出|给我|一份|一个|且|和|也|的|版|字幕|版本|看|语言|文字)*(纯?(?:中文|英文|汉语|英语|中英双语|双语))(?:字幕|版|版本|的|文字|内容|就行|即可)*$`)
	studioEither        = regexp.MustCompile(`纯?(?:中文|英文|汉语|英语)(?:版|字幕|版本)?(?:或(?:者是?)?|还是|/|二选一|和)纯?(?:中文|英文|汉语|英语)`)
	studioWords         = regexp.MustCompile(`(?:原有|已有|字幕|文字|台词|对白|文案|所有|全部|内容|里面|里|中|内|上|都|请|需要|的|行尾|一下|希望|让|给|做到|要求|不要有|不需要有?|不要|去掉|去除|删除|清空|清理)`)
	studioQuotedReplace = regexp.MustCompile(`^(?:请|帮我|为我|把|将|给|选中|的|所选|全部|所有|在|里|中|文字|字幕|内容|台词|批量|统一|替换|修改|查找|文本)*[“「"]([^”」"\n]+)[”」"](?:全部|都|统一)?(?:换成|改为|换为|改成|替换成|替换为|改写成)[“「"]([^”」"\n]+)[”」"][。！!]?$`)
	studioQuotedText    = regexp.MustCompile(`^(?:请|帮我|为我|把|将|给|选中|的|所选|当前|这个|在播放头|在这里|在当前位置)*(?:(添加|加上|加|新增|插入|新建)(?:一[条句个])?(?:字幕|文字|标题|文本|贴纸)|(?:字幕|文字|文本|标题)(?:内容)?(?:改成|改为|替换为|换成|设置为))[：:]?[“「"]([^”」"]+)[”」"][。！!]?$`)
)

// Scope comes from the request, never words inside a subtitle. A series
// of explicit corrections is previewed and undone as one local transaction.
func studioQuoted(text string) *studioCommand {
	i := strings.IndexAny(text, "“「\"")
	if i < 0 {
		return nil
	}
	s := &studioCommand{all: studioScopeAll.MatchString(text[:i]), selected: studioScopeSelected.MatchString(text[:i])}
	if s.selected {
		s.all = false
	}
	if strings.Count(text, "“")+strings.Count(text, "「")+strings.Count(text, "\"")/2 >= 2 {
		var quote rune
		start := 0
		var updates []string
		for offset, r := range text {
			if quote != 0 {
				if r == quote {
					quote = 0
				}
				continue
			}
			switch r {
			case '“':
				quote = '”'
			case '「':
				quote = '」'
			case '"':
				quote = '"'
			case '，', ',', '。', '；', ';', '\n':
				if part := strings.TrimSpace(text[start:offset]); part != "" {
					updates = append(updates, part)
				}
				start = offset + len(string(r))
			}
		}
		if part := strings.TrimSpace(text[start:]); part != "" {
			updates = append(updates, part)
		}
		if len(updates) > 24 {
			return &studioCommand{problem: "一轮最多校对 24 组文字，请分批发送。"}
		}
		for k, part := range updates {
			part = strings.TrimSpace(strings.TrimPrefix(part, "再"))
			m := studioQuotedReplace.FindStringSubmatch(part)
			if m == nil {
				if len(updates) == 1 {
					break
				}
				return &studioCommand{problem: "有一项没有写清原词或新词，请按「把“原词”替换成“新词”」分行填写，本轮未改动。"}
			}
			head := part[:strings.IndexAny(part, "“「\"")]
			if k > 0 && (studioScopeAll.MatchString(head) && !s.all || studioScopeSelected.MatchString(head) && !s.selected) {
				return &studioCommand{problem: "多组替换请使用同一选区，或分开发送。"}
			}
			s.edit("replaceText", "text", fmt.Sprintf("替换第 %d 组字幕文字", k+1), map[string]any{"old": m[1], "new": m[2]})
		}
		if len(s.edits) > 0 {
			return s
		}
	}
	if m := studioQuotedText.FindStringSubmatch(text); m != nil {
		if strings.TrimSpace(m[2]) == "" {
			return &studioCommand{problem: "请填写字幕文字。"}
		}
		if m[1] != "" {
			s.edit("add_text", "", "在播放头添加文字", map[string]any{"text": m[2], "sticker": strings.Contains(text[:strings.Index(text, m[2])], "贴纸")})
		} else {
			s.edit("setText", "text", "修改选中的字幕", map[string]any{"text": m[2]})
		}
		return s
	}
	return nil
}

func (s *studioCommand) caption(part string) bool {
	clean := studioPunct.MatchString(part) && studioPunctVerb.MatchString(part)
	left := part
	if clean {
		if strings.Contains(part, "不要去") || strings.Contains(part, "不要删") || strings.Contains(part, "不去") || strings.Contains(part, "保留标点") || strings.Contains(part, "不用去") {
			return false
		}
		left = studioPunct.ReplaceAllString(part, "")
		if studioWords.ReplaceAllString(left, "") == "" {
			s.clean = true
			return true
		}
	}
	lang := ""
	if strings.Contains(left, "或者") || strings.Contains(left, "或") || strings.Contains(left, "还是") || strings.Contains(left, "/") {
		if studioEither.MatchString(left) && studioLang.MatchString(studioEither.ReplaceAllString(left, "纯中文")) {
			lang = "ask"
		}
	} else if m := studioLang.FindStringSubmatch(left); m != nil {
		if (left == "中文字幕" || left == "英文字幕" || left == "双语字幕" || left == "中英双语字幕") && !clean {
			return false
		}
		switch {
		case strings.Contains(m[1], "双语"):
			lang = "both"
		case strings.Contains(m[1], "中文") || strings.Contains(m[1], "汉语"):
			lang = "zh"
		default:
			lang = "en"
		}
	}
	if lang == "" {
		return false
	}
	if s.language != "" && s.language != lang {
		lang = "ask"
	}
	s.language = lang
	s.clean = s.clean || clean
	return true
}

// A clarification is not an edit. Carry the original selection and revision
// across exactly one reply. Do not replay stale choices on another draft.
func (s *studioCommand) languageChoice(turn *cutjob.DialogTurn, h []*ChatMsg, msg *ChatMsg, rev int64) string {
	if s.language == "ask" {
		if len(s.edits) > 0 || len(s.audio) > 0 {
			return "请先确定字幕语言，再发送其余编辑要求，本轮未改动草稿。"
		}
		suffix := ""
		if s.clean {
			suffix = "，字幕去标点"
		}
		for _, name := range []string{"纯中文", "纯英文", "双语"} {
			prefix := "保留"
			if s.all {
				prefix = "全部字幕保留"
			}
			msg.Choices = append(msg.Choices, prefix+name+suffix)
		}
		msg.ChoiceRev = rev
		return "请选要保留的字幕语言。我会读取工程里已有的字幕，保留时间码，不需要粘贴原文。"
	}
	if s.language != "" && len(h) >= 2 {
		q, reply := h[len(h)-2], h[len(h)-1]
		if reply.Local && len(reply.Choices) > 0 && q.Role == "user" {
			if reply.ChoiceRev != rev {
				return "草稿已改变，请重新选中字幕并发送一次完整要求。"
			}
			if len(turn.Selected) > 0 && !slices.Equal(turn.Selected, q.Selection) && !s.all {
				return "选区已改变，请核对后重新发送字幕要求。"
			}
			turn.Selected = slices.Clone(q.Selection)
			if prior := parseStudio(q.Text); prior != nil && prior.language == "ask" {
				s.briefLanguage = false
				s.clean = s.clean || prior.clean
				s.all = prior.all
				s.selected = prior.selected
			}
		}
	}
	if s.briefLanguage {
		return "要保留已有字幕的一种语言，还是重新识别？可发送「只保留中文」或「识别原声字幕」。"
	}
	return ""
}

func cleanStudioText(text string) string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		var b strings.Builder
		gap := false
		var prev rune
		for _, r := range line {
			switch {
			case unicode.IsPunct(r) || strings.ContainsRune("～…‥·—〜﹏", r):
				if r != '\'' && r != '’' && r != '‘' {
					gap = true
				}
			case unicode.IsSpace(r):
				if prev != ' ' && b.Len() > 0 {
					b.WriteByte(' ')
				}
				prev = ' '
				gap = false
			default:
				// Do not join two English words when dropping a dash or comma.
				if gap && (unicode.Is(unicode.Latin, prev) || unicode.IsDigit(prev)) && (unicode.Is(unicode.Latin, r) || unicode.IsDigit(r)) {
					b.WriteByte(' ')
				}
				b.WriteRune(r)
				prev = r
				gap = false
			}
		}
		if l := strings.TrimSpace(b.String()); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func subtitleScript(text string) string {
	han, latin := false, false
	for _, r := range text {
		han = han || unicode.Is(unicode.Han, r)
		latin = latin || unicode.Is(unicode.Latin, r)
	}
	if han {
		return "zh"
	}
	if latin {
		return "en"
	}
	return ""
}

func (s *studioCommand) applyCaptions(d *dialogDraft, turn cutjob.DialogTurn) error {
	ids, err := s.targets(d, turn, "text")
	if err != nil {
		return err
	}
	filter := s.language == "zh" || s.language == "en"
	// An unselected title is not a subtitle. Without an explicit text
	// selection use the editor's subtitle tracks only.
	var byTrack = map[string][]*Clip{}
	for _, id := range ids {
		t, _, c := d.p.FindClip(id)
		if (s.all || len(turn.Selected) == 0) && c.Kind != "caption" && c.LinkedTo == "" && !subtitleTrackName.MatchString(t.Name) {
			continue
		}
		byTrack[t.ID] = append(byTrack[t.ID], c)
	}
	if len(byTrack) == 0 {
		return errors.New("请先选中要处理的文字或字幕，未改动其他标题")
	}
	changed, kept := 0, 0
	updates := map[string]string{}
	omit := map[string]bool{}
	var keep []*Clip
	for _, tr := range d.p.Tracks {
		for _, c := range byTrack[tr.ID] {
			var lines []string
			for _, line := range strings.Split(c.Text, "\n") {
				script := subtitleScript(line)
				if filter && script != "" && script != s.language {
					continue
				}
				if script != "" {
					kept++
				}
				lines = append(lines, line)
			}
			if len(lines) == 0 {
				omit[c.ID] = true
				continue
			}
			keep = append(keep, c)
			text := strings.Join(lines, "\n")
			if s.clean {
				text = cleanStudioText(text)
			}
			updates[c.ID] = text
		}
	}
	if filter && kept == 0 {
		return errors.New("选区没有所需语言的字幕。请同时选中中英文两轨，或先识别并翻译字幕；未删除任何文字")
	}
	hidden := 0
	var partial []string
	for _, tr := range d.p.Tracks {
		clips := byTrack[tr.ID]
		if len(clips) == 0 {
			continue
		}
		hide := len(clips) == len(tr.Clips) && slices.ContainsFunc(clips, func(c *Clip) bool { return omit[c.ID] })
		for _, c := range clips {
			hide = hide && omit[c.ID]
		}
		if s.language != "" && len(clips) == len(tr.Clips) && tr.Hidden != hide {
			label := "显示字幕轨"
			if hide {
				label = "隐藏另一语言字幕轨，保留原文"
				hidden += len(clips)
			}
			if err := d.add(mustOp("set_track", map[string]any{"trackId": tr.ID, "hidden": hide}), label); err != nil {
				return err
			}
			changed++
		}
		if hide {
			continue
		}
		for _, c := range clips {
			if omit[c.ID] {
				if !slices.ContainsFunc(keep, func(k *Clip) bool {
					return k.StartUs < c.EndUs() && c.StartUs < k.EndUs() && subtitleScript(updates[k.ID]) == s.language
				}) {
					return errors.New("部分字幕缺少对应语言，请选中成对字幕，原文已保留")
				}
				partial = append(partial, c.ID)
				continue
			}
			text := updates[c.ID]
			if c.Text == text {
				continue
			}
			if strings.TrimSpace(text) == "" {
				partial = append(partial, c.ID)
				continue
			}
			label := "保留所选语言"
			if s.clean {
				label = "字幕去标点"
			}
			if err := d.add(mustOp("set_clip", map[string]any{"clipId": c.ID, "patch": map[string]any{"text": text}}), secs(c.StartUs)+" "+label); err != nil {
				return err
			}
			changed++
		}
	}
	if len(partial) > 0 {
		if len(partial) == len(ids) {
			return errors.New("处理后所有字幕都会为空，原文已保留")
		}
		if err := d.add(mustOp("delete_clips", map[string]any{"clipIds": partial, "ripple": false}), fmt.Sprintf("仅移除选区内 %d 条另一语言或空白字幕，不移动其他片段", len(partial))); err != nil {
			return err
		}
		d.notes = append(d.notes, fmt.Sprintf("选区内移除 %d 条另一语言或空白字幕，可整组撤销。", len(partial)))
		changed++
	}
	if changed == 0 {
		d.notes = append(d.notes, "字幕已符合要求，没有重复修改。")
	} else {
		if hidden > 0 {
			d.notes = append(d.notes, fmt.Sprintf("已安排隐藏另一语言的 %d 条字幕，保留原轨。", hidden))
		}
		d.notes = append(d.notes, "保留原字幕时间和样式。")
	}
	return nil
}

var subtitleTrackName = regexp.MustCompile(`(?i)字幕|中文|英文|英语|english|chinese|subtitle|caption|双语|对白|台词|^zh\b|^en\b`)
