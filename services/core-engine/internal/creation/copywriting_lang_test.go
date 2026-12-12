package creation

import (
	"strings"
	"testing"
)

func TestCopywritingLanguageModesAndLongLines(t *testing.T) {
	src := `第1集
林晚：我不会放过你的。I will never let you go.
Mark: I have been waiting for you all night long, and you still have not told me who wrote the letter.
陈默：今天的事情我们必须说清楚否则谁也别想离开这间屋子`

	run := func(lang string) *CopywritingExtractResult {
		res, err := ExtractCopywritingWithOptions("t", src, CopywritingOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	zh := run("zh")
	if strings.Contains(zh.PlainText, "I will never") || !strings.Contains(zh.PlainText, "我不会放过你的") {
		t.Fatalf("zh mode should keep only Chinese in bilingual lines:\n%s", zh.PlainText)
	}
	en := run("en")
	if strings.Contains(en.PlainText, "我不会放过你的") || !strings.Contains(en.PlainText, "I will never let you go") {
		t.Fatalf("en mode should keep only English:\n%s", en.PlainText)
	}
	if strings.Contains(en.PlainText, "今天的事情") {
		t.Fatalf("en mode should drop Chinese-only dialogue:\n%s", en.PlainText)
	}
	bi := run("bi")
	if !strings.Contains(bi.PlainText, "我不会放过你的\nI will never let you go") {
		t.Fatalf("bi mode should pair zh/en:\n%s", bi.PlainText)
	}
	for _, r := range []*CopywritingExtractResult{zh, en, bi} {
		if !r.AllVerified {
			t.Fatalf("verification should pass (failed=%d)", r.FailedCount)
		}
	}

	// 英文长句按单词断开，每行不超过上限，且不拆单词
	limit := CopywritingOptions{}.normalized().enMax()
	for _, ln := range en.Links {
		for _, part := range strings.Split(ln.Segment, "\n") {
			if len([]rune(part)) > limit {
				t.Fatalf("english line too long (%d > %d): %q", len([]rune(part)), limit, part)
			}
		}
	}
	for _, ln := range strings.Split(en.PlainText, "\n") {
		if !strings.Contains(strings.TrimSpace(ln), " ") && len(ln) > 0 && ln != "I will never let you go" {
			t.Fatalf("orphan single-word english line %q in:\n%s", ln, en.PlainText)
		}
	}
	if !strings.Contains(en.PlainText, "and you still have not told me who wrote") && !strings.Contains(en.PlainText, "and you still have not told me") {
		t.Fatalf("english should break at the comma:\n%s", en.PlainText)
	}
	// 中文长句在「否则」前断开
	if !strings.Contains(zh.PlainText, "今天的事情我们必须说清楚\n否则谁也别想离开这间屋子") {
		t.Fatalf("chinese long sentence should break before 否则:\n%s", zh.PlainText)
	}
}
