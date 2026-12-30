package yingce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCutDialogSSERequiresCompleteStream(t *testing.T) {
	event := func(s, reason string) string {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]string{"content": s}, "finish_reason": reason}}})
		return fmt.Sprintf("data: %s\r\n\r\n", b)
	}
	body := event(`{"reply":"今天`, "") + event(`很好"}`, "stop")
	done := "data: [DONE]\n\n"
	ctx := context.Background()
	var shown []string
	full, err := readCutDialogSSE(ctx, strings.NewReader(": keep-alive\n\n"+body+done), "secret-token", "private-guide", func(s string, show func(string) bool) error {
		if show("my secret-to") || show("private-guide") || show("secret-token") {
			t.Error("secrets displayed")
		}
		shown = append(shown, s)
		return nil
	})
	if err != nil || full != `{"reply":"今天很好"}` || len(shown) != 2 || shown[0] == full {
		t.Fatal("did not stream", err)
	}
	for _, s := range []string{
		"", `{"choices":[]}`, done, body, event("x", "") + done, event("x", "length") + done,
		body + event("extra", "stop") + done, event(`{"reply":"secret-token"}`, "stop") + done,
		event(`{"reply":"secret-\u0074oken"}`, "stop") + done, event(strings.Repeat("x", 65537), "stop") + done,
		"data: {\"error\":{\"message\":\"x\"}}\n\n" + done,
		"data: {\"choices\":[{\"index\":1,\"delta\":{\"content\":\"x\"},\"finish_reason\":\"stop\"}]}\n\n" + done,
	} {
		if _, err := readCutDialogSSE(ctx, strings.NewReader(s), "secret-token", "private-guide", nil); err == nil {
			t.Errorf("bad packet stream accepted, size=%d", len(s))
		}
	}
	closed := errors.New("client closed")
	if _, err := readCutDialogSSE(ctx, strings.NewReader(body+done), "a", "private-guide", func(string, func(string) bool) error { return closed }); !errors.Is(err, closed) {
		t.Fatal("read after disconnect")
	}
}
