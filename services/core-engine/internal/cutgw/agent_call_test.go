package cutgw

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestAgentReplyFormats(t *testing.T) {
	read := func(ctype, body string) (agentReply, string, error) {
		shown := ""
		v, err := readAgentReply(context.Background(), strings.NewReader(body), ctype, "sk-private", "这是一段超过四十个字节的内部正文，不应该出现在回答里", func(d cutjob.AgentDelta) { shown += d.Text })
		return v, shown, err
	}
	sse := func(lines ...string) string { return "data: " + strings.Join(lines, "\n\ndata: ") + "\n\n" }
	const stream = "text/event-stream; charset=utf-8"
	// Parallel calls: fragments by index, or a new id without an index, or a
	// whole object instead of a string.
	v, shown, err := read(stream, ": ping\n\n"+sse(
		`{"choices":[{"delta":{"content":"我先"}}]}`,
		`{"choices":[{"delta":{"content":"看看","reasoning_content":"想一想"}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"get_project","arguments":""}},{"index":1,"id":"b","function":{"name":"list_media","arguments":"{"}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"}"}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"id":"c","extra_content":{"signature":"x"},"function":{"name":"get_frame","arguments":{"at":1}}}]},"finish_reason":"tool_calls"}]}`,
		`{"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3}}`, `[DONE]`))
	if err != nil || len(v.calls) != 3 || v.calls[1].args.String() != "{}" || v.calls[2].args.String() != `{"at":1}` || string(v.calls[2].extra) != `{"signature":"x"}` {
		t.Fatalf("%+v %v", v, err)
	}
	if v.text != "我先看看" || shown != v.text || v.reasoning != "想一想" || v.usage.Prompt != 7 || v.usage.Completion != 3 {
		t.Fatalf("%+v", v)
	}
	// A service that ignores stream=true.
	if v, _, err = read("application/json", `{"model":"m","choices":[{"message":{"content":null,"tool_calls":[{"id":"a","type":"function","function":{"name":"submit_plan","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`); err != nil || len(v.calls) != 1 || v.calls[0].name != "submit_plan" {
		t.Fatalf("%+v %v", v, err)
	}
	for name, c := range map[string]struct {
		body string
		want error
	}{
		"half a stream":  {sse(`{"choices":[{"delta":{"content":"半"}}]}`), ErrAgentStream},
		"provider error": {sse(`{"error":{"message":"x"}}`), ErrAgentStream},
		"credential":     {sse(`{"choices":[{"delta":{"content":"sk-pri"}}]}`, `{"choices":[{"delta":{"content":"vate"}}]}`, `[DONE]`), ErrFrozenResponse},
		"skill text":     {sse(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"note_media","arguments":"{\"text\":\"这是一段超过四十个字节的内部正文，不应该出现在回答里\"}"}}]},"finish_reason":"tool_calls"}]}`, `[DONE]`), ErrFrozenResponse},
	} {
		if _, _, err = read(stream, c.body); !errors.Is(err, c.want) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestAgentRefusalText(t *testing.T) {
	for _, c := range []struct {
		status   int
		text     string
		pictures bool
		want     error
	}{
		{400, "image_url is only supported by certain models", true, ErrAgentVision},
		{422, "Unknown field: tools", true, ErrAgentNoTools},
		{400, "This model's maximum context length is 8192 tokens", true, ErrAgentContext},
		{413, "", false, ErrAgentContext},
		{413, "", true, ErrAgentPictures},
		{400, "At most 4 images are allowed per request", true, ErrAgentPictures},
		{400, "image exceeds 5 MB maximum", true, ErrAgentPictures},
		{400, "一次最多上传 1 张图片", true, ErrAgentPictures},
		{400, "bad request", true, ErrAgentRefused},
		{404, "model not found", false, ErrFrozenRejected},
		{401, "invalid tool key", false, ErrFrozenRejected},
		{429, "slow down", true, ErrFrozenRejected},
		{503, "image worker busy", true, ErrFrozenResponse},
	} {
		if got := agentRefusal(c.status, c.text, c.pictures); got != c.want {
			t.Fatalf("%d %s: %v", c.status, c.text, got)
		}
	}
}

// What a provider needs back is echoed, and an unknown option is dropped once.
func TestAgentRequestBody(t *testing.T) {
	e := newEnv(t)
	var bodies []string
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if strings.Contains(string(b), "stream_options") {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":"unknown parameter stream_options"}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"好"}}]}`)
	}))
	defer up.Close()
	e.gw.client = up.Client()
	route, err := e.gw.store.Upsert(Route{ID: "agent", Kind: KindChat, Capability: "agent", BaseURL: up.URL, Model: "m", Unit: UnitCall, Price: 1, Enabled: true, APIKey: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	step := FrozenStep{FeatureID: agentFeature, Prompt: "正文", Tools: []string{"get_project", "look_at_media"}}
	target := FrozenTarget{Protocol: "chat", Route: route, Parameters: map[string]float64{"temperature": .2}}
	grant, err := step.AgentGrant(cutjob.AgentToolNames())
	if err != nil || strings.Join(grant, " ") != "get_project look_at_media submit_plan" {
		t.Fatal(grant, err)
	}
	if _, err = step.AgentGrant([]string{"get_project"}); err != ErrAgentUpdate {
		t.Fatal("a client that cannot submit", err)
	}
	req := cutjob.AgentRequest{Task: "task", Seq: 2, Tools: grant, Input: cutjob.Input{Script: `{"已保存剧本":"第一幕","本轮改片指令":"剪短"}`},
		Rounds: []cutjob.AgentRound{{Calls: []cutjob.AgentCall{{ID: "c1_0", Name: "get_project", Args: json.RawMessage(`{}`)}}, Results: []cutjob.AgentResult{{Call: "c1_0", Text: "ok"}}}}}
	memory := map[string]AgentMemory{"1": {Reasoning: "之前的思考", Extra: map[string]json.RawMessage{"c1_0": json.RawMessage(`{"signature":"s"}`)}, Names: map[string]string{"c1_0": "get_project"}}}
	if !KnownCalls(req, memory) || KnownCalls(req, nil) {
		t.Fatal("history check")
	}
	none := func(cutjob.AgentDelta) {}
	if _, _, next, retry, err := e.gw.InvokeAgent(context.Background(), step, target, req, grant, memory, AgentMode{Usage: true}, &catalog.Attempt{}, none); !retry || next.Usage || err == nil {
		t.Fatal("unknown option", retry, err)
	}
	out, _, _, _, err := e.gw.InvokeAgent(context.Background(), step, target, req, grant, memory, AgentMode{}, &catalog.Attempt{}, none)
	if err != nil || out.Text != "好" {
		t.Fatal(out, err)
	}
	for _, want := range []string{`"reasoning_content":"之前的思考"`, `"extra_content":{"signature":"s"}`, `"temperature":0.2`, `\"instruction\":\"剪短\"`, `\"script\":\"第一幕\"`} {
		if !strings.Contains(bodies[1], want) {
			t.Fatal(want, bodies[1])
		}
	}
	target.Protocol = "json"
	if out, m, _, _, err := e.gw.InvokeAgent(context.Background(), step, target, req, grant, memory, AgentMode{}, &catalog.Attempt{}, none); err != nil || out.Text != "好" || !m.Plain {
		t.Fatal(out, m, err)
	}
	if last := bodies[len(bodies)-1]; strings.Contains(last, `"tools":`) || strings.Contains(last, `"role":"tool"`) || !strings.Contains(last, "look_at_media") {
		t.Fatal("不支持工具调用的模型收到了工具定义", last)
	}
}
