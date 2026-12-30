package main

import (
	"context"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/cutjob"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCutDialogProgressBeforeCompletion(t *testing.T) {
	turn := cutjob.DialogTurn{EditVersion: 2, Instruction: "全片自动调色", Main: []string{"v"}, Clips: []cutjob.Clip{{ID: "v", Kind: "video", Duration: 2000000}}}
	for _, revoke := range []bool{false, true} {
		w := httptest.NewRecorder()
		active := true
		serveDialogStream(context.Background(), w, turn, func() bool { return active }, func(yield func(string, func(string) bool) error) (string, error) {
			if !w.Flushed {
				t.Fatal("response buffered until completion")
			}
			if err := yield(`{"summary":"即将分析`, func(s string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(w.Body.String(), "即将分析") || strings.Contains(w.Body.String(), `"result"`) {
				t.Fatal("wrong partial message")
			}
			active = !revoke
			return `{"summary":"即将分析画面。","actions":[{"kind":"grade","scope":"main"}]}`, nil
		})
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatal("stream required")
		}
		var last cutjob.DialogEvent
		for i, line := range strings.Split(strings.TrimSpace(w.Body.String()), "\n\n") {
			last = cutjob.DialogEvent{}
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &last) != nil || last.Seq != i+1 {
				t.Fatal("broken event frame")
			}
		}
		if revoke && (last.Type != "error" || last.Result != nil) {
			t.Fatal("revoked result released")
		}
		if !revoke && (last.Type != "done" || last.Result == nil || len(last.Result.Actions) != 1) {
			t.Fatal("terminal result missing")
		}
	}
}
