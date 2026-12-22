package cutgw

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestChat20Agent(t *testing.T) {
	e := newEnv(t)
	var response, ct string
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "花花工具箱字幕") || strings.Contains(string(raw), "HISTORY_DELETE") || !strings.Contains(string(raw), "selected") {
			t.Error("instruction or history isolation")
		}
		w.Header().Set("Content-Type", ct)
		io.WriteString(w, response)
	}))
	defer srv.Close()
	e.gw.client = srv.Client()
	route, err := e.gw.store.Upsert(Route{ID: "test.agent", Kind: KindChat, Capability: "agent", BaseURL: srv.URL, Model: "agent-model", Unit: UnitCall, Price: 1, Enabled: true, APIKey: "synthetic-only"})
	if err != nil {
		t.Fatal(err)
	}
	step := FrozenStep{FeatureID: "cut.agent", Primary: FrozenTarget{Protocol: "chat", Route: route}, Prompt: "fixture-prompt"}
	input := cutjob.Input{Clips: []cutjob.Clip{{ID: "c1", Kind: "video", Duration: 4000000}}}
	run := func(cmd string, want error) string {
		t.Helper()
		b, _ := json.Marshal(agentTurn{Instruction: cmd, Script: "HISTORY_DELETE", Selected: []string{"c1"}})
		input.Script = string(b)
		w := httptest.NewRecorder()
		ctx, s := cutjob.NewStream(context.Background(), w, "task")
		before := calls
		v, err := e.gw.InvokeFrozen(ctx, "task", step, step.Primary, input, []string{"HISTORY_DELETE"}, &catalog.Attempt{})
		if err != want {
			t.Fatalf("wanted %v got %v", want, err)
		}
		if calls-before != 1 && want != ErrAgentScenes {
			t.Fatal("wrong call count")
		}
		if err == nil {
			if v.Edit == nil || len(v.Edit.Actions) != 1 || v.Edit.Actions[0].Kind != "caption" || v.Edit.Actions[0].Duration != 3000000 || v.Edit.Actions[0].Text != "花花工具箱" {
				t.Fatal("wrong caption")
			}
		}
		s.End(cutjob.Output{Task: "task", Result: v}, err)
		return w.Body.String()
	}
	for _, cmd := range []string{"为我智能分割镜头", "为我智能分割镜头 按照切镜头"} {
		run(cmd, ErrAgentScenes)
	}
	if calls != 0 {
		t.Fatal("fabricated scene boundary")
	}
	const cmd = "为我增加一个花花工具箱字幕"
	const args = `{"actions":[{"kind":"subtitle","text":"花花工具箱"}]}`
	ct = "application/json"
	run(cmd, ErrAgentBody)
	response = `{"choices":[{"message":{"content":"{\"actions\":[]}"}}]}`
	run(cmd, ErrAgentEmpty)
	ct = "text/event-stream; charset=utf-8"
	response = ""
	run(cmd, ErrAgentBody)
	chunk := func(id, name, fragment, finish string) string {
		call := map[string]any{"id": id, "type": "function", "index": 0, "function": map[string]string{"name": name, "arguments": fragment}}
		b, _ := json.Marshal(map[string]any{"error": nil, "choices": []any{map[string]any{"finish_reason": finish, "delta": map[string]any{"tool_calls": []any{call}}}}})
		return fmt.Sprintf("data: %s\n\n", b)
	}
	const done = "data: [DONE]\n\n"
	prefix := `data: {"choices":[{"delta":{"content":"准备添加字幕"}}]}` + "\n\n"
	response = prefix + chunk("t", "edit_time", args[:8], "") + chunk("t", "line", args[8:], "tool_calls") + done
	text := run(cmd, nil)
	if strings.Contains(text, "准备添加") || !strings.Contains(text, `"final"`) {
		t.Fatal("mixed commentary leaked or missing final")
	}
	response = chunk("t", "edit_timeline", args, "tool_calls")
	if body := run(cmd, ErrAgentStream); strings.Contains(body, `"final"`) {
		t.Fatal("truncated stream committed")
	}
	response = chunk("t", "edit_timeline", args[:8], "") + chunk("another", "", args[8:], "tool_calls") + done
	run(cmd, ErrAgentTool)
	response = chunk("t", "edit_timeline", `{"actions":[{"kind":"delete","clipId":"c1"}]}`, "tool_calls") + done
	run(cmd, ErrAgentAction)
}

func TestChat20StrictActions(t *testing.T) {
	in := cutjob.Input{Script: "为我增加一个花花工具箱字幕", Clips: []cutjob.Clip{{ID: "c", Kind: "video", Duration: 4000000}}}
	for _, body := range []string{
		`{"actions":[{"kind":"caption","text":"错误字幕"}]}`,
		`{"actions":[{"kind":"caption","text":"花花工具箱","durationUs":0}]}`,
		`{"actions":[{"kind":"caption","text":"花花工具箱","durationUs":5000000}]}`,
		`{"actions":[{"kind":"caption","text":"花花工具箱"},{"kind":"delete","clipId":"c"}]}`,
		`{"actions":[{"kind":"caption","kind":"caption","text":"花花工具箱"}]}`,
		`{"actions":[{"kind":"caption","text":"花花工具箱","path":"/x"}]}`,
		`{"actions":[{"kind":"caption","text":"花花工具箱"}]}{}`,
	} {
		if _, err := agentEdit(body, "", in, "", ""); err == nil {
			t.Fatal("unsafe action accepted")
		}
	}
	if _, err := agentEdit("```json\n"+`{"actions":[{"kind":"caption","text":"花花工具箱"}]}`+"\n```", "", in, "", ""); err != nil {
		t.Fatal(err)
	}
	in.Script = "分割视频"
	for _, body := range []string{
		`{"actions":[{"kind":"split","clipId":"c","atUs":1000000},{"kind":"split","clipId":"c","atUs":2000000}]}`,
		`{"actions":[{"kind":"subtitle","clipId":"c","text":"a"}]}`,
		`{"actions":[{"kind":"delete","clipId":"c"}]}`,
	} {
		if _, err := agentEdit(body, "", in, "", ""); err == nil {
			t.Fatal("unsafe target accepted")
		}
	}
}
