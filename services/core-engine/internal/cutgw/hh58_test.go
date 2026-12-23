package cutgw

import (
	"encoding/json"
	"strings"
	"testing"
)

func (e *env) scopedSkill(rev int, id, feature, layer string) {
	e.t.Helper()
	e.admin("PUT", "/admin/edit-skills?draft=1", map[string]any{"rev": rev, "skill": map[string]any{"skillId": id, "featureId": feature, "layer": layer, "enabled": true, "category": "自由", "name": id, "prompt": "prompt-" + id}}, 200)
}

func TestHH58SkillOwnership(t *testing.T) {
	e := newEnv(t)
	var set editSkillSet
	get := func() {
		if err := json.Unmarshal(e.admin("GET", "/admin/edit-skills", nil, 200), &set); err != nil {
			t.Fatal(err)
		}
	}
	get()
	presets, _ := agentPresets()
	for _, v := range set.all() {
		if untouchedPreset(v, presets) {
			continue
		}
		if v.FeatureID != roughFeature || v.SkillID != v.ID {
			t.Fatal("legacy scope", v.ID)
		}
	}
	for i, id := range []string{"agent", "vision", "sfx.text", "asr"} {
		e.scopedSkill(i, id, "cut."+id, layerPlan)
	}
	e.scopedSkill(4, "agent-rule", "cut.agent", layerCommon)
	get()
	save := func(id, feature, ref, svc string, status int) {
		v := map[string]any{"id": id, "featureId": feature, "name": "test", "prompt": "private", "category": "自由", "enabled": true}
		if ref != "" {
			v["refs"] = []string{ref}
		}
		if svc != "" {
			v["serviceIds"] = []string{svc}
		}
		e.admin("PUT", "/admin/edit-skills?draft=1", map[string]any{"rev": set.Rev, "skill": v}, status)
	}
	save("cross", "cut.vision", "agent-rule", "", 400)
	save("agent", "cut.vision", "", "", 400)
	save("cross", "cut.agent", "", "asr.pro", 400)
	save("bad", "cut.invalid", "", "", 400)
	save("agent", "cut.agent", "agent-rule", "", 200)
	if strings.Contains(string(e.admin("GET", "/edit-skills", nil, 200)), "private") {
		t.Fatal("draft in legacy output")
	}
	get()
	if set.Rev != 6 {
		t.Fatal(set.Rev)
	}
	mk := func(id string) StepTarget {
		r, err := e.gw.store.Upsert(Route{ID: id, Name: id, Kind: KindChat, Capability: id, BaseURL: "https://test.invalid", APIKey: "fixture-only", Unit: map[string]string{"agent": UnitCall, "vision": UnitImage, "copywrite": UnitCall}[id], Enabled: true, Model: id, Price: 1})
		if err != nil {
			t.Fatal(err)
		}
		return StepTarget{r.ID, r.AccountID, r.Model, r.BaseURL}
	}
	step := WorkflowStep{ID: "trim", FeatureID: "cut.agent", SkillID: "agent", Primary: mk("agent"), OnFailure: "stop"}
	f := Workflow{FeatureID: "cut.agent", PlanID: "talk-clear", Steps: []WorkflowStep{step}}
	put := func(status int) { e.admin("PUT", "/admin/workflows", f, status) }
	put(400)
	f.PlanID = "agent"
	f.Steps[0].SkillID = "rule.cut"
	put(400)
	f.Steps[0] = step
	put(200)
	frozen, err := e.gw.FreezeWorkflow("cut.agent", "agent")
	if err != nil || frozen.Plan.FeatureID != "cut.agent" || len(frozen.Steps[0].Skills) != 2 {
		t.Fatal(err)
	}
	f = Workflow{FeatureID: roughFeature, PlanID: "talk-clear", Steps: []WorkflowStep{
		{ID: "image", FeatureID: "cut.vision", SkillID: "talk-clear", Primary: mk("vision"), OnFailure: "stop"},
		{ID: "write", FeatureID: roughFeature, SkillID: "talk-clear", Primary: mk("copywrite"), OnFailure: "stop"}}}
	put(400)
	f.Steps[0].SkillID = "vision"
	put(200)
	frozen, err = e.gw.FreezeWorkflow(f.FeatureID, f.PlanID)
	if err != nil || frozen.Steps[0].PriceScheme(frozen.Plan) != "vision" {
		t.Fatal(err)
	}
	_, schemes, err := e.gw.PriceSources("cut.vision")
	if err != nil || len(schemes) != 1 || schemes[0].ID != "vision" {
		t.Fatal(schemes, err)
	}
}
