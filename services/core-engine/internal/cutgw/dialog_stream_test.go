package cutgw

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestR185StreamBeforeUpstreamDone(t *testing.T) {
	e := newEnv(t)
	first := make(chan struct{})
	upstreamDone := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"stream":true`) {
			t.Error("no stream request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		write := func(name, fragment, finish string) {
			f := map[string]string{"name": name, "arguments": fragment}
			call := map[string]any{"index": 0, "function": f, "type": "function"}
			d := map[string]any{"tool_calls": []any{call}}
			v, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": d, "finish_reason": finish}}})
			fmt.Fprintf(w, "data: %s\n\n", v)
			w.(http.Flusher).Flush()
		}
		write("edit_time", `{"actions":[{"kind":"volume",`, "")
		write("line", `"clipId":"clip","volume":0.5},`, "")
		select {
		case <-first:
		case <-time.After(3 * time.Second):
			t.Error("first action buffered until upstream completed")
			return
		}
		time.Sleep(200 * time.Millisecond)
		write("", `{"kind":"split","atUs":50000,"clipId":"clip"}]}`, "tool_calls")
		close(upstreamDone)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	e.gw.client = srv.Client()
	route, err := e.gw.store.Upsert(Route{ID: "test.agent", Kind: KindChat, Capability: "agent", BaseURL: srv.URL, Model: "agent-model", Unit: UnitCall, Price: 1, Enabled: true, APIKey: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	step := FrozenStep{FeatureID: "cut.agent", Primary: FrozenTarget{Protocol: "chat", Route: route}, Prompt: "fixture-prompt"}
	in := cutjob.Input{Script: "调整音量再分割", Clips: []cutjob.Clip{{ID: "clip", Duration: 1000000}}}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, s := cutjob.NewStream(r.Context(), w, "task")
		result, err := e.gw.InvokeFrozen(ctx, "task", step, step.Primary, in, nil, &catalog.Attempt{})
		if err != nil {
			t.Error(err)
		}
		s.End(cutjob.Output{Task: "task", Result: result}, err)
	}))
	defer proxy.Close()
	start := time.Now()
	resp, err := http.Get(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	scan := bufio.NewScanner(resp.Body)
	if !scan.Scan() || !strings.Contains(scan.Text(), `"kind":"volume"`) {
		t.Fatal("first step", scan.Text())
	}
	select {
	case <-upstreamDone:
		t.Fatal("late")
	default:
	}
	elapsed := time.Since(start)
	close(first)
	if !scan.Scan() || !strings.Contains(scan.Text(), `"kind":"split"`) || !scan.Scan() || !strings.Contains(scan.Text(), `"final"`) {
		t.Fatal("missing final", scan.Text())
	}
	t.Logf("first validated action %v, final %v", elapsed, time.Since(start))
}

func TestR185Truncated(t *testing.T) {
	ctx, s := cutjob.NewStream(context.Background(), httptest.NewRecorder(), "job")
	in := cutjob.Input{Clips: []cutjob.Clip{{ID: "a", Duration: 1000000}}}
	partial := `data: {"choices":[{"delta":{"content":"{\"actions\":[{\"kind\":\"delete\",\"clipId\":\"a\"},"}}]}`
	if _, err := readAgentStream(ctx, strings.NewReader(partial), in, "", ""); err != ErrFrozenResponse {
		t.Fatal("truncated SSE accepted")
	}
	if _, err := s.Receive(strings.NewReader("")); err != cutjob.ErrStream {
		t.Fatal("truncated task stream accepted")
	}
}
