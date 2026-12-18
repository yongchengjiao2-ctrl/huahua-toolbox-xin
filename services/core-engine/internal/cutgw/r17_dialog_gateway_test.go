package cutgw

import (
	"context"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestR17DialogTool(t *testing.T) {
	e := newEnv(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "edit_timeline") || !strings.Contains(string(raw), "把选中的镜头音量调低") {
			t.Error("missing user instruction or tool")
		}
		args := `{"actions":[{"kind":"volume","clipId":"clip","volume":0.25},{"kind":"split","clipId":"clip","atUs":500000}]}`
		if strings.Contains(string(raw), "invalid-action") {
			args = `{"actions":[{"kind":"delete","clipId":"clip","path":"forbidden"}]}`
		}
		call := map[string]any{"type": "function", "function": map[string]any{"name": "edit_timeline", "arguments": args}}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"tool_calls": []any{call}}}}})
	}))
	defer srv.Close()
	e.gw.client = srv.Client()
	route, err := e.gw.store.Upsert(Route{ID: "test.agent", Kind: KindChat, Capability: "agent", BaseURL: srv.URL, Model: "agent-model", Unit: UnitCall, Price: 1, Enabled: true, APIKey: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	step := FrozenStep{FeatureID: "cut.agent", Primary: FrozenTarget{Protocol: "chat", Route: route}, Prompt: "fixture-prompt"}
	in := cutjob.Input{Script: "把选中的镜头音量调低，然后从中间分割", Clips: []cutjob.Clip{{ID: "clip", Duration: 1000000}}}
	run := func() (cutjob.Result, error) {
		return e.gw.InvokeFrozen(context.Background(), "test", step, step.Primary, in, nil, &catalog.Attempt{})
	}
	result, err := run()
	if err != nil || result.Edit == nil || len(result.Edit.Actions) != 2 {
		t.Fatal("invalid tool response", err)
	}
	in.Script += "invalid-action"
	if _, err = run(); err != ErrFrozenResponse {
		t.Fatal("unexpected field allowed")
	}
}
