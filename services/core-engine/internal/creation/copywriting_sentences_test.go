package creation

import (
	"reflect"
	"testing"
)

func TestCopywritingWholeSentencesAndBilingualPairs(t *testing.T) {
	src := `第1集
林晚：你终于来了，我等你很久了。今天的事情，我们必须说清楚！
Lisa: I have been waiting for you. We need to talk, right now!
Mark: Fine. But first, tell me who wrote the letter? Mr. Smith didn't.
林晚：我不会放过你的。I will never let you go.
陈默：Who are you？你到底是谁？`
	res, err := ExtractCopywritingFull("测试", src)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"林晚_0": {"你终于来了 我等你很久了", "今天的事情 我们必须说清楚"},
		"Lisa":  {"I have been waiting for you", "We need to talk, right now!"},
		"Mark":  {"Fine", "But first, tell me who wrote the letter?", "Mr. Smith didn't"},
		"林晚_1": {"我不会放过你的\nI will never let you go"},
		"陈默":    {"你到底是谁\nWho are you?"},
	}
	seen := map[string]int{}
	for _, it := range res.Items {
		key := it.Speaker
		if it.Speaker == "林晚" {
			key = "林晚_" + string(rune('0'+seen["林晚"]))
			seen["林晚"]++
		}
		if w, ok := want[key]; ok {
			if !reflect.DeepEqual(it.Segments, w) {
				t.Errorf("%s: got %q want %q", key, it.Segments, w)
			}
			if !it.IsComplete {
				t.Errorf("%s: verification failed: %s", key, it.Note)
			}
			delete(want, key)
		}
	}
	if len(want) > 0 {
		t.Errorf("missing items: %v", want)
	}
}
