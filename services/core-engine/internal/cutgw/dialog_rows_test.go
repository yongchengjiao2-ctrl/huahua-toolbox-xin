package cutgw

import "testing"

func TestDialogTranslatedRows(t *testing.T) {
	src := []string{"我来。", "Please wait!"}
	got, err := parseTranslatedRows(`{"lines":[{"index":0,"translation":"Let me."},{"translation":"请稍等！","index":1}]}`, src)
	if err != nil || len(got.Lines) != 2 || got.Lines[0].ZH != src[0] || got.Lines[0].EN != "Let me." || got.Lines[1].EN != src[1] || got.Lines[1].ZH != "请稍等！" {
		t.Fatalf("lost source %v %v", got, err)
	}
	for _, s := range []string{
		`{"lines":[{"index":0,"translation":"Hi","en":"Hi"}]}`,
		`{"lines":[{"index":0,"index":0,"translation":"Hi"}]}`,
		`{"lines":[{"index":0,"translation":"Hi","translation":"No"}]}`,
		`{"lines":[{"index":1,"translation":"Hi"}]}`,
		`{"lines":[{"index":0,"translation":"Hi"}`,
		`{"lines":[{"index":0,"translation":""}]}`,
		`{"lines":[{"index":0,"translation":"OK"}],"actions":[]}`,
		`{"lines":[{"index":0,"translation":"OK"}]}{}`,
		`{"lines":[{"index":0,"translation":"OK"},{"index":1,"translation":"extra"}]}`,
	} {
		if got, err := parseTranslatedRows(s, src[:1]); err == nil || len(got.Lines) != 0 {
			t.Errorf("accepted %s", s)
		}
	}
}
