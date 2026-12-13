package editing

import (
	"strings"
	"testing"
)

func TestRoughCutShortCaptions(t *testing.T) {
	a := AlignedDialogueItem{ID: "a", LineIndex: 1, TextZh: "我叫索菲亚，我的父亲是外务大臣弗雷德。", TextEn: "My name is Sophia. My father is Fred, the minister of foreign affairs.", StartMs: 2000, EndMs: 7600}
	times := []int64{2000, 2200, 2500, 2700, 3500, 3800, 4100, 4500, 4800, 5000, 5400, 6000, 6700}
	out := shortCaptions([]AlignedDialogueItem{a}, []ASRCue{{Index: 1, WordStarts: times}})
	if len(out) < 2 || out[0].StartMs != 2000 || out[len(out)-1].EndMs != 7600 {
		t.Fatal(out)
	}
	var zh, en string
	for i, v := range out {
		if i > 0 && (v.ID == out[i-1].ID || v.StartMs != out[i-1].EndMs || v.StartMs != times[len(strings.Fields(en))]) {
			t.Fatal(out)
		}
		zh += v.TextZh
		en += " " + v.TextEn
	}
	if zh != "我叫索菲亚我的父亲是外务大臣弗雷德" || strings.TrimSpace(en) != "My name is Sophia My father is Fred the minister of foreign affairs" {
		t.Fatal(out)
	}
}

func TestRoughCutWordBoundary(t *testing.T) {
	chars, pauses := captionWords("我的父亲是外务大臣弗雷德", false)
	parts, _ := captionParts(chars, pauses, 2, false, strings.Fields("我 的 父亲 是 外务 大臣 弗雷德"))
	if strings.HasSuffix(parts[0], "外") {
		t.Fatal(parts)
	}
}
