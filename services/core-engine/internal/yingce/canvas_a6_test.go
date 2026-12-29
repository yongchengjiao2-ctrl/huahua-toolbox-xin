package yingce

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCanvasA6Streams(t *testing.T) {
	const key = "test-token-must-be-private"
	const role = "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n"
	const text = "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"
	const tools = "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{}]}}]}\n\n"
	const failure = "data: {\"error\":{\"message\":\"" + key + "\"}}\n\n"
	const end = "data: [DONE]\n\n"
	for _, tc := range []struct {
		stream           string
		started, success bool
	}{
		{role + text + end, true, true}, {tools + end, true, true}, {text, true, false},
		{role + end, true, false}, {end, false, false}, {failure, false, false},
		{text + failure + end, true, false}, {"{\"error\":{}}", false, false},
	} {
		w := httptest.NewRecorder()
		started, ok := streamCanvasA6(w, strings.NewReader(tc.stream), key)
		if started != tc.started || ok != tc.success || strings.Contains(w.Body.String(), key) {
			t.Fatalf("unexpected stream handling %v %v", started, ok)
		}
	}
}
