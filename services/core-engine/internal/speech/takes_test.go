package speech

import (
	"strings"
	"testing"
)

func saidOf(lines []string, heard ...string) (out []string, all []Said, words []Word) {
	at := 0.0
	for _, h := range heard {
		l := say(at, h)
		words = append(words, l.Words...)
		at = float64(l.E)/1e6 + 1
	}
	all = Takes(lines, words)
	for _, s := range all {
		mark := ""
		if !s.Usable() {
			mark = "×"
		}
		out = append(out, mark+string(rune('A'+s.Line))+":"+Join(words[s.From:s.To]))
	}
	return
}

func TestTakesFindEveryReading(t *testing.T) {
	lines := []string{"你怎么现在才来？", "快跑！", "这三年我一直在等你的消息。", "我不知道。"}
	for _, c := range []struct {
		name  string
		heard []string
		want  string
	}{
		{"连说三遍不断句", []string{"你怎么现在才来你怎么现在才来你怎么现在才来"}, "A:你怎么现在才来|A:你怎么现在才来|A:你怎么现在才来"},
		{"说一半重来", []string{"这三年我一直 呃 重来这三年我一直在等你的消息"}, "×C:这三年我一直|C:这三年我一直在等你的消息"},
		{"一遍盖几句", []string{"你怎么现在才来快跑"}, "A:你怎么现在才来|B:快跑"},
		{"识别写错同音字", []string{"你怎么现在才莱", "这三年我一直再等你的消息"}, "A:你怎么现在才莱|C:这三年我一直再等你的消息"},
		{"意思相反的短句不能顶替", []string{"我知道了"}, "×D:我知道"},
		{"说错一大半", []string{"这三年我一直在上班"}, "×C:这三年我一直在"},
		{"无关的话", []string{"不好意思忘词了", "今天天气不错"}, ""},
	} {
		got, _, _ := saidOf(lines, c.heard...)
		if s := strings.Join(got, "|"); s != c.want {
			t.Errorf("%s: 得到 %q，想要 %q", c.name, s, c.want)
		}
	}
	// 剧本里出现两次的同一句，两处都能拿到
	got, _, _ := saidOf([]string{"快跑！", "等等我。", "快跑！"}, "快跑", "快跑")
	if strings.Join(got, "|") != "A:快跑|C:快跑|A:快跑|C:快跑" {
		t.Errorf("重复台词 %v", got)
	}
	// 短句是长句的一部分时归长句
	got, _, _ = saidOf([]string{"我知道了", "我知道了你的秘密"}, "我知道了你的秘密", "我知道了")
	if strings.Join(got, "|") != "B:我知道了你的秘密|A:我知道了" {
		t.Errorf("包含关系 %v", got)
	}
}

func TestParseScenesKeepsSilentScenes(t *testing.T) {
	s := ParseScenes("第一场 车站 夜\n△ 大雨。\n小美：你来了？\n第二场 街道 日\n△ 车流不息。\n第三场 内景 家\n阿杰（低声）：坐吧。")
	if len(s) != 3 || len(s[0].Lines) != 1 || len(s[1].Lines) != 0 || !strings.Contains(s[1].Text, "车流") || s[2].Lines[0].Speaker != "阿杰" {
		t.Fatalf("%+v", s)
	}
	if s := ParseScenes("第一集\n第一场\n内景 家\n你来了"); len(s) != 1 || s[0].Title != "第一集 第一场 内景 家" {
		t.Fatalf("%+v", s)
	}
	if got := ParseScript("你来了。\n坐吧。"); len(got) != 2 {
		t.Fatal(got)
	}
}
