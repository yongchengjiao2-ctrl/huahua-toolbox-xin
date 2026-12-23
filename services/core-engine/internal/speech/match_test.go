package speech

import (
	"strings"
	"testing"
)

// say 造一句听到的话：中文按字、英文按词，每个 0.3 秒。
func say(at float64, text string) Line {
	var words []Word
	t := int64(at * 1e6)
	put := func(s string) { words = append(words, Word{t, t + 300000, s}); t += 300000 }
	cur := ""
	for _, r := range text {
		switch {
		case r == ' ':
			if cur != "" {
				put(cur)
			}
			cur = ""
		case wide(r):
			if cur != "" {
				put(cur)
			}
			cur = string(r)
			put(cur)
			cur = ""
		case !spoken(r) && r != '\'' && cur == "" && len(words) > 0:
			words[len(words)-1].T += string(r)
		default:
			cur += string(r)
		}
	}
	if cur != "" {
		put(cur)
	}
	return Line{S: words[0].S, E: words[len(words)-1].E, Words: words}
}

func TestMatchScript(t *testing.T) {
	script := ParseScript("第一场 车站 夜\n△ 大雨。\nMAYA: Three years. I'm finally free again.\n李雷（低声）：这三年，我一直在等你的消息。\n韩梅梅：他把窗户关好了，一共五十扇！\nLEO: We leave at 9:30 with twenty-five people, okay?\n李雷：明天早上九点，我们在车站见面。")
	if len(script) != 5 || script[1].Speaker != "李雷" || script[0].Text != "Three years. I'm finally free again." {
		t.Fatalf("%+v", script)
	}
	for _, c := range []struct{ heard, text, issue string }{
		{"three years i'm finally free again", "Three years. I'm finally free again.", ""},
		{"Three years, I am finally free again.", "Three years. I'm finally free again.", ""},
		{"Three years, I'm finally, sorry again.", "Three years. I'm finally sorry again.", "「free」说成「sorry」"},
		{"这3年我一直在等你的消息", "这三年，我一直在等你的消息。", ""},
		{"这三年我一直等你的消息。", "这三年，我一直等你的消息。", "漏了「在」"},
		{"这三年我真的一直在等你的消息。", "这三年，我真的一直在等你的消息。", "多了「真的」"},
		{"她把窗户关好了一共50扇", "他把窗户关好了，一共五十扇！", ""},
		{"他把窗户打开了，一共五十扇", "他把窗户打开了，一共五十扇！", "「关好」说成「打开」"},
		{"We leave at 9 30 with 25 people OK.", "", ""},
		{"明天早上10点我们在车站见面。", "明天早上10点，我们在车站见面。", "「九」说成「10」"},
		{"明天早上", "明天早上", "这句台词没有说完"},
		{"今天天气真不错啊", "今天天气真不错啊", "剧本里没有这句"},
	} {
		got := Match(script, []Line{say(3, c.heard)})
		if len(got) != 1 {
			t.Fatalf("%s: %d 句", c.heard, len(got))
		}
		if c.text != "" && strings.ReplaceAll(got[0].Text(), " ", "") != strings.ReplaceAll(c.text, " ", "") {
			t.Errorf("%s\n 写成 %s\n 应为 %s", c.heard, got[0].Text(), c.text)
		}
		if got[0].Issue() != c.issue && !(c.text == "" && !strings.Contains(got[0].Issue(), "说成")) {
			t.Errorf("%s\n 问题 %q\n 应为 %q", c.heard, got[0].Issue(), c.issue)
		}
		if got[0].S != 3000000 || got[0].Words[0].S != 3000000 || got[0].Words[len(got[0].Words)-1].E != got[0].E {
			t.Errorf("%s 时间不对 %+v", c.heard, got[0])
		}
	}
}

// 同一句说了三遍、中间停顿、顺序和剧本不同，都要各自对上。
func TestMatchRetakes(t *testing.T) {
	script := ParseScript("A：你要是现在走，就再也别回来。\nB：这件事情跟你一点关系都没有。\nA：请你告诉我，她到底去了哪里。")
	got := Match(script, []Line{
		say(1, "这件事情跟你一点关系都没有。"),
		say(8, "你要是现在走"), say(11, "就再也别回来"),
		say(20, "你要是现在走就再也别回头"),
		say(30, "你要是现在走就再也别回来"),
	})
	if len(got) != 4 || got[0].Line != 1 || got[1].Line != 0 || got[2].Line != 0 || got[3].Line != 0 {
		t.Fatalf("%+v", got)
	}
	if got[1].Issue() != "" || got[1].Text() != "你要是现在走，就再也别回来。" || got[2].Issue() != "「来」说成「头」" || got[3].Issue() != "" {
		t.Fatalf("%q %q %q %q", got[1].Text(), got[1].Issue(), got[2].Issue(), got[3].Issue())
	}
	if len(Subtitles(got[1:2])) != 2 { // 中间停了一秒多，字幕还是两条
		t.Fatalf("%+v", Subtitles(got[1:2]))
	}
}

func TestSentences(t *testing.T) {
	long := say(0, "我知道你一定会觉得这件事情非常奇怪，但是请你先听我把话说完然后再决定要不要相信我说的每一个字")
	for _, l := range sentences(long.Words) {
		if l.E-l.S > lineUs || width(l.Text()) > lineWidth {
			t.Fatalf("太长：%s", l.Text())
		}
	}
	if v := sentences(say(0, "Mr. Lee paid $3.5 today. Really?").Words); len(v) != 2 {
		t.Fatalf("%+v", v)
	}
}

func TestSilenceIsNotSpeech(t *testing.T) {
	for _, h := range []heard{
		{Lang: "<|nospeech|>", Event: "<|BGM|>", Token: []string{"我", "。"}},
		{Lang: "<|en|>", Event: "<|BGM|>", Token: []string{"Yeah", "."}},
		{Lang: "<|en|>", Event: "<|Speech|>", Token: []string{"."}},
	} {
		if h.speech() {
			t.Fatalf("%+v", h)
		}
	}
}
