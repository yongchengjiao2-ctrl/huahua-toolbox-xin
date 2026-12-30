package cutgw

import (
	"huahua-toolbox/core-engine/internal/cutjob"
	"strings"
	"testing"
)

func TestDialogPreviewProgress(t *testing.T) {
	s := `{"summary":"试试\u8c03色和\uD83C\uDF1F","actions":[{"kind":"grade","scope":"main"},{"kind":"beauty","scope":"main"}]}`
	var p DialogPreview
	var text string
	var ops []string
	for i := range s {
		if err := p.Push(s[:i], func(x string) bool { return true }, func(ev cutjob.DialogEvent) error {
			if ev.Result != nil {
				t.Fatal("progress must not be executable")
			}
			text += ev.Delta
			if ev.Kind != "" {
				ops = append(ops, ev.Kind)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if text != "试试调色和🌟" || strings.Join(ops, ",") != "grade,beauty" {
		t.Fatalf("preview %q %v", text, ops)
	}
	res, err := ParseDialogResult(s, nativeTestTurn("主轨自动调色美颜"))
	if err != nil || len(res.Actions) != 2 {
		t.Fatal(res, err)
	}
	for _, v := range []string{s + s, strings.Replace(s, `"actions"`, `"summary":"two","actions"`, 1), `{"summary":"hi","reply":"hi"}`, s[:len(s)-1]} {
		if _, err := ParseDialogResult(v, nativeTestTurn("主轨自动调色美颜")); err == nil {
			t.Fatal("accepted invalid display envelope")
		}
	}
}
