package cutgw

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestHH48DraftIsolation(t *testing.T) {
	e := newEnv(t)
	pub := func() string { return string(e.admin("GET", "/edit-skills", nil, 200)) }
	before := pub()
	var set editSkillSet
	if json.Unmarshal(e.admin("GET", "/admin/edit-skills", nil, 200), &set) != nil {
		t.Fatal("catalog")
	}
	v := set.Skills[0]
	v.Prompt = "draft-only-prompt"
	v.Name = "draft-only-name"
	e.admin("PUT", "/admin/edit-skills?draft=1", map[string]any{"rev": set.Rev, "skill": v}, 200)
	if !strings.Contains(string(e.admin("GET", "/admin/edit-skills", nil, 200)), v.Name) || pub() != before {
		t.Fatal("public skill changed on save")
	}
	r, err := e.gw.store.Upsert(Route{ID: "writer", Kind: KindChat, Capability: "copywrite", BaseURL: "https://example.invalid/v1", Model: "model-a", Unit: UnitCall, Price: 1, Enabled: true, APIKey: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	flow := Workflow{FeatureID: "cut.copywrite", PlanID: v.ID, Steps: []WorkflowStep{{ID: "write", FeatureID: "cut.copywrite", SkillID: v.ID, Primary: StepTarget{r.ID, r.AccountID, r.Model, r.BaseURL}, OnFailure: "stop"}}}
	e.admin("PUT", "/admin/workflows", flow, 200)
	frozen, err := e.gw.FreezeWorkflow(flow.FeatureID, v.ID)
	if err != nil || !strings.Contains(frozen.Steps[0].Prompt, v.Prompt) || frozen.Plan.Name != v.Name {
		t.Fatal("draft not compiled", err)
	}
	v.Prompt = "replacement"
	e.admin("PUT", "/admin/edit-skills", map[string]any{"rev": set.Rev + 1, "skill": v}, 200)
	next, err := e.gw.FreezeWorkflow(flow.FeatureID, v.ID)
	if err != nil || !strings.Contains(next.Steps[0].Prompt, v.Prompt) || strings.Contains(frozen.Steps[0].Prompt, v.Prompt) || pub() != before {
		t.Fatal("snapshot drift", err)
	}
	// A new model directory can veto future publication without changing
	// the previously reviewed workflow. Explicit service shutdown wins.
	e.admin("PUT", "/admin/channels", map[string]any{
		"id": "metadata", "name": "test", "baseUrl": r.BaseURL, "directory": "manual",
		"models": []any{map[string]any{"id": r.Model, "source": "manual", "kind": "text", "protocol": "chat", "capability": "copywrite", "basePrice": 1, "multiplier": 1, "disabled": true}},
	}, 200)
	if _, err = e.gw.FreezeWorkflow(flow.FeatureID, v.ID); err == nil {
		t.Fatal("disabled model compiled")
	}
	old := frozen.Steps[0].Primary.Route
	if _, err = e.gw.frozenKey(old); err != nil {
		t.Fatal("model draft blocked existing release", err)
	}
	r.Enabled = false
	if _, err = e.gw.store.Upsert(r); err != nil {
		t.Fatal(err)
	}
	if _, err = e.gw.frozenKey(old); err != ErrFrozenUnavailable {
		t.Fatal("revoked service still available")
	}

}

func TestHH52ToolsAndRough(t *testing.T) {
	e := newEnv(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/audio/transcriptions" {
			if r.FormValue("response_format") != "verbose_json" || len(r.MultipartForm.Value["timestamp_granularities[]"]) != 2 {
				t.Error("timestamps")
			}
			io.WriteString(w, `{"text":"voice-marker"}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		if r.URL.Path != "/chat/completions" || !strings.Contains(body, "snapshot-instruction") {
			t.Error("wrong endpoint or skill")
		}
		msg := map[string]any{}
		switch {
		case strings.Contains(body, "agent-model"):
			if !strings.Contains(body, `"tools":[`) || !strings.Contains(body, `"tool_choice":`) {
				t.Error("no tools")
			}
			name := "trim_clip"
			if strings.Contains(body, "bad-tool") {
				name = "other"
			}
			msg["tool_calls"] = []any{map[string]any{"type": "function", "function": map[string]string{"name": name, "arguments": `{"clipId":"clip","toUs":500000}`}}}
		case strings.Contains(body, "vision-model"):
			if !strings.Contains(body, "data:image/jpeg;base64,") {
				t.Error("no frame")
			}
			msg["content"] = "visual-marker"
		case strings.Contains(body, "copywrite-model"):
			if !strings.Contains(body, "voice-marker") || !strings.Contains(body, "visual-marker") {
				t.Error("missing prior analysis")
			}
			msg["content"] = `{"cuts":[{"mediaId":"src","inUs":0,"durationUs":500000}]}`
		default:
			t.Error("wrong model")
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": msg}}})
	}))
	defer srv.Close()
	e.gw.client = srv.Client()
	in := cutjob.Input{Script: "test", Clips: []cutjob.Clip{{ID: "clip", Duration: 1000000}}, Sources: []cutjob.Source{{ID: "src", Kind: "video", Duration: 1000000}}, Frames: [][]byte{{1, 2}}, Audio: []byte("synthetic")}
	var prior []string
	for _, cap := range []string{"vision", "asr", "copywrite", "agent"} {
		kind, protocol, unit := KindChat, "chat", UnitCall
		if cap == "asr" {
			kind, protocol, unit = KindTranscription, "transcriptions", UnitMinute
		}
		if cap == "vision" {
			unit = UnitImage
		}
		r, err := e.gw.store.Upsert(Route{ID: "test." + cap, Kind: kind, Capability: cap, BaseURL: srv.URL, Model: cap + "-model", Unit: unit, Price: 1, Enabled: true, APIKey: "fixture-only"})
		if err != nil {
			t.Fatal(err)
		}
		step := FrozenStep{FeatureID: "cut." + cap, Primary: FrozenTarget{Protocol: protocol, Route: r}, Prompt: "snapshot-instruction"}
		run := func() (cutjob.Result, error) {
			return e.gw.InvokeFrozen(context.Background(), "test", step, step.Primary, in, prior, &catalog.Attempt{})
		}
		result, err := run()
		if err != nil {
			t.Fatal(cap, err)
		}
		switch cap {
		case "agent":
			if result.Edit == nil || result.Edit.To != 500000 {
				t.Fatal("edit")
			}
			in.Script = "bad-tool"
			if _, err = run(); err != ErrFrozenResponse {
				t.Fatal("accepted unexpected tool")
			}
			in.Script = "test"
			in.Clips[0].Duration = 200000
			if _, err = run(); err != ErrFrozenResponse {
				t.Fatal("accepted invalid interval")
			}
		case "copywrite":
			if result.Edit == nil || len(result.Edit.Cuts) != 1 {
				t.Fatal("no cut")
			}
		default:
			prior = append(prior, result.Text)
		}
	}
}
