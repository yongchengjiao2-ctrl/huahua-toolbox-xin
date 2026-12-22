package cutgw

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHH22Workflow(t *testing.T) {
	e := newEnv(t)
	balance := e.balance()
	const path = "/admin/workflows"
	// Same feature, two plans, two non-default providers and different credentials.
	mk := func(id, cap, kind, unit string) StepTarget {
		t.Helper()
		r := Route{ID: id, Name: id, Kind: kind, Capability: cap, Model: "model-" + id, BaseURL: "https://" + id + ".invalid/v1", Price: 1, Unit: unit, Enabled: true, APIKey: "fixture-" + id}
		saved, err := e.gw.store.Upsert(r)
		if err != nil {
			t.Fatal(err)
		}
		return StepTarget{id, saved.AccountID, r.Model, r.BaseURL}
	}
	a := mk("first", "copywrite", KindChat, UnitCall)
	b := mk("second", "copywrite", KindChat, UnitCall)
	asr := mk("listen", "asr", KindTranscription, UnitMinute)
	vision := mk("frames", "vision", KindChat, UnitImage)
	const feature = "cut.copywrite"
	e.scopedSkill(0, "listen-rule", "cut.asr", layerSoftware)
	e.scopedSkill(1, "frames-rule", "cut.vision", layerSoftware)
	flow := Workflow{FeatureID: feature, PlanID: "talk-clear", Steps: []WorkflowStep{
		{ID: "audio", FeatureID: "cut.asr", SkillID: "listen-rule", Primary: asr, OnFailure: "stop"},
		{ID: "image", FeatureID: "cut.vision", SkillID: "frames-rule", Primary: vision, OnFailure: "stop"},
		{ID: "script", FeatureID: feature, SkillID: "talk-clear", Primary: a, Backup: &b, Parameters: map[string]float64{"temperature": 0.4}, OnFailure: "fallback"},
	}}
	e.admin("PUT", path, flow, 200)
	e.admin("PUT", path, flow, 409)
	second := Workflow{FeatureID: feature, PlanID: "talk-tutorial", Steps: []WorkflowStep{
		{ID: "script", FeatureID: feature, SkillID: "talk-tutorial", Primary: b, OnFailure: "stop"},
	}}
	e.admin("PUT", path, second, 200)
	raw := e.admin("GET", path+"?featureId="+feature, nil, 200)
	var list struct {
		Items  []Workflow
		Issues map[string]string
	}
	if json.Unmarshal(raw, &list) != nil || len(list.Items) != 2 || len(list.Items[0].Steps) != 3 || list.Items[0].Revision != 1 || list.Items[0].Steps[1].ID != "image" || len(list.Issues) > 0 || strings.Contains(string(raw), "fixture-") {
		t.Fatal(string(raw))
	}
	st, err := NewStore(e.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	g := New(st, e.gw.opt)
	check := func(plan, id, failed, want string) {
		t.Helper()
		result, key, err := g.ResolveWorkflowStep(feature, plan, id, failed)
		if want == "" {
			if err == nil || key != "" {
				t.Fatal("unexpected fallback", result)
			}
			return
		}
		if err != nil || result.Route.ID != want || result.Route.Model != "model-"+want || key != "fixture-"+want || result.Route.APIKey != "" || result.Revision != 1 || result.Prompt == "" {
			t.Fatal(result, err)
		}
		if id == "script" && plan == flow.PlanID && (result.Parameters["temperature"] != 0.4 || !strings.Contains(result.Prompt, subtitleRule)) {
			t.Fatal("missing skill or parameters")
		}
	}
	check(flow.PlanID, "audio", "", "listen")
	check(flow.PlanID, "image", "", "frames")
	check(flow.PlanID, "script", "", "first")
	check(second.PlanID, "script", "", "second")
	check(flow.PlanID, "script", "first", "second")
	check(flow.PlanID, "script", "second", "")
	check(second.PlanID, "script", "second", "")
	check(flow.PlanID, "unbound", "", "")
	check("unknown", "script", "", "")
	g.opt.Locked = true
	check(flow.PlanID, "script", "", "")
	g.opt.Locked = false
	for _, change := range []func(*WorkflowStep){
		func(s *WorkflowStep) { s.Primary = asr },
		func(s *WorkflowStep) { s.Primary.AccountID = "route:other" },
		func(s *WorkflowStep) { s.Primary.Model = "other" },
		func(s *WorkflowStep) { s.SkillID = "unknown" },
		func(s *WorkflowStep) { s.Parameters = map[string]float64{"max_tokens": 0.5} },
		func(s *WorkflowStep) { s.OnFailure = "fallback"; s.Backup = &s.Primary },
	} {
		step := second.Steps[0]
		change(&step)
		bad := Workflow{FeatureID: feature, PlanID: second.PlanID, Revision: 1, Steps: []WorkflowStep{step}}
		e.admin("PUT", path, bad, 400)
	}
	if err := st.Delete("first"); err != nil {
		t.Fatal(err)
	}
	check(flow.PlanID, "script", "", "")
	check(flow.PlanID, "script", "first", "second")
	if balance != e.balance() {
		t.Fatal("unexpected charge")
	}
}

func TestHH22Locked(t *testing.T) {
	e := newEnv(t)
	e.gw.opt.Locked = true
	r := Route{ID: "tts", Kind: KindSpeech, Capability: "tts", Model: "voice", BaseURL: "https://mock.invalid/v1", Unit: UnitKChars, Price: 1}
	saved, err := e.gw.store.Upsert(r)
	if err != nil {
		t.Fatal(err)
	}
	e.scopedSkill(0, "voice-plan", "cut.tts", layerPlan)
	flow := Workflow{FeatureID: "cut.tts", PlanID: "voice-plan", Steps: []WorkflowStep{{ID: "voice", FeatureID: "cut.tts", SkillID: "voice-plan", Primary: StepTarget{r.ID, saved.AccountID, r.Model, r.BaseURL}, OnFailure: "stop"}}}
	e.admin("PUT", "/admin/workflows", flow, 200)
	if _, k, err := e.gw.ResolveWorkflowStep(flow.FeatureID, flow.PlanID, "voice", ""); err == nil || k != "" {
		t.Fatal("locked resolution")
	}
	for _, path := range []string{"/admin/workflows?featureId=cut.tts", "/v1/audio/speech"} {
		req := httptest.NewRequest("POST", Prefix+path, nil)
		req.Header.Set("Authorization", "Bearer alice")
		w := httptest.NewRecorder()
		e.gw.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}

func TestHH22SharedAccount(t *testing.T) {
	e := newEnv(t)
	channel := map[string]any{"id": "shared", "baseUrl": a6Base, "name": "Shared", "directory": "openai", "credential": "fixture-one", "models": []any{
		map[string]any{"id": "script", "kind": "text", "protocol": "chat", "capability": "copywrite", "basePrice": 1, "multiplier": 1, "source": "manual", "ranges": map[string]ParameterRange{"temperature": {0.2, 0.6}}, "parameters": map[string]float64{"max_tokens": 400}},
	}}
	e.admin("PUT", "/admin/channels", channel, 200)
	rt := Route{ID: "shared.service", Kind: KindChat, Model: "script", Price: 1, BaseURL: a6Base, Capability: "copywrite", ChannelID: "shared", UseChannelKey: true, Enabled: true}
	e.admin("PUT", "/admin/routes", rt, 200)
	f := Workflow{FeatureID: "cut.copywrite", PlanID: "talk-clear", Steps: []WorkflowStep{{ID: "write", FeatureID: "cut.copywrite", SkillID: "talk-clear", OnFailure: "stop", Primary: StepTarget{rt.ID, "channel:shared", "script", a6Base}, Parameters: map[string]float64{"temperature": 1}}}}
	e.admin("PUT", "/admin/workflows", f, 400)
	f.Steps[0].Parameters["temperature"] = 0.3
	e.admin("PUT", "/admin/workflows", f, 200)
	if snapshot, err := e.gw.WorkflowDraft(f.FeatureID, f.PlanID); err != nil || snapshot.Steps[0].Primary.RouteID != rt.ID {
		t.Fatal(snapshot, err)
	}
	channel["rev"] = 1
	channel["credential"] = "fixture-two"
	e.admin("PUT", "/admin/channels", channel, 200)
	got, key, err := e.gw.ResolveWorkflowStep(f.FeatureID, f.PlanID, "write", "")
	if err != nil || key != "fixture-two" || got.Route.CredentialVersion != 2 || got.Parameters["max_tokens"] != 400 || got.Parameters["temperature"] != 0.3 {
		t.Fatal(got, err)
	}
	delete(channel, "credential")
	channel["rev"] = 2
	channel["disabled"] = true
	e.admin("PUT", "/admin/channels", channel, 200)
	if _, key, err := e.gw.ResolveWorkflowStep(f.FeatureID, f.PlanID, "write", ""); err == nil || key != "" {
		t.Fatal("disabled account used")
	}
}
