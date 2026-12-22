package cutgw

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestFix17Binding(t *testing.T) {
	e := newEnv(t)
	e.gw.opt.Locked = true
	e.gw.client = &http.Client{Transport: connectorRT(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected upstream")
		return nil, errors.New("no network")
	})}
	before := e.balance()
	type fields = map[string]any
	const path = "/admin/model-binding"
	const base = "https://fixture.invalid/v1"
	c := fields{"id": "model-fixture", "name": "fixture", "baseUrl": base, "directory": "manual", "credential": "fixture-target-key", "models": []fields{
		{"id": "model-a", "kind": "text", "capability": "title", "protocol": "chat", "basePrice": 1, "multiplier": 2},
		{"id": "model-b", "kind": "text", "capability": "title", "protocol": "chat", "basePrice": 1, "multiplier": 2},
		{"id": "model-tts", "kind": "audio", "capability": "tts", "protocol": "speech", "basePrice": 1, "multiplier": 1},
		{"id": "unavailable", "kind": "text", "capability": "agent", "protocol": "chat", "basePrice": 1, "multiplier": 1, "disabled": true},
	}}
	e.admin("PUT", "/admin/channels", c, 200)
	type reply struct {
		Target    StepTarget
		Route     Route
		FeatureID string
		Locked    bool
	}
	bind := func(req fields) reply {
		t.Helper()
		b := e.admin("PUT", path, req, 200)
		var res reply
		if json.Unmarshal(b, &res) != nil || res.Target.RouteID == "" || res.Target.RouteID != res.Route.ID || res.Route.APIKey != "" || !res.Locked || res.FeatureID != req["featureId"] || strings.Contains(string(b), "fixture-target-key") || strings.Contains(string(b), "enc:") {
			t.Fatal("binding response")
		}
		return res
	}
	ids := map[string]bool{}
	for _, feature := range []string{"cut.copywrite", "cut.agent", "cut.title", "cut.translate", "cut.vision"} {
		req := fields{"channelId": c["id"], "modelId": "model-a", "featureId": feature, "channelRev": 1}
		a := bind(req)
		if !a.Route.Enabled || ids[a.Route.ID] || a.Target.AccountID != "channel:model-fixture" || a.Target.SupplierID != base || a.Route.Price != 2 || bind(req).Target != a.Target {
			t.Fatal(feature)
		}
		ids[a.Route.ID] = true
		if bind(fields{"featureId": feature, "routeId": a.Route.ID, "enabled": false}).Route.Enabled || !bind(req).Route.Enabled {
			t.Fatal("reactivation")
		}
	}
	original := fields{"featureId": "cut.title", "channelId": c["id"], "modelId": "model-a"}
	first := bind(original)
	moved := bind(fields{"featureId": "cut.title", "channelId": c["id"], "modelId": "model-b", "routeId": first.Route.ID})
	again := bind(original)
	if moved.Route.ID != first.Route.ID || moved.Route.Model != "model-b" || again.Route.ID == moved.Route.ID || bind(original).Target != again.Target {
		t.Fatal("reselect original after rebind")
	}
	bad := fields{"channelId": c["id"], "modelId": "model-a", "featureId": "cut.asr"}
	e.admin("PUT", path, bad, 400)
	bad["featureId"] = "cut.agent"
	bad["modelId"] = "unavailable"
	e.admin("PUT", path, bad, 400)
	bad["modelId"] = "model-a"
	bad["channelRev"] = 2
	e.admin("PUT", path, bad, 409)
	bad["channelRev"] = 1
	bad["baseUrl"] = "https://wrong.invalid"
	e.admin("PUT", path, bad, 400)
	legacy := Route{ID: "legacy-disabled", BaseURL: "https://old.invalid/v1", APIKey: "fixture-old-key", Model: "legacy", Kind: KindChat, Capability: "agent", Unit: UnitCall, Price: 1}
	e.admin("PUT", "/admin/routes", legacy, 200)
	if !bind(fields{"routeId": legacy.ID, "featureId": "cut.agent"}).Route.Enabled {
		t.Fatal("enable")
	}
	e.admin("PUT", path, fields{"featureId": "cut.title", "routeId": legacy.ID}, 400)
	rebound := bind(fields{"featureId": "cut.agent", "routeId": legacy.ID, "channelId": c["id"], "modelId": "model-a"})
	if !rebound.Route.UseChannelKey || rebound.Route.BaseURL != base || rebound.Route.ManagedBinding {
		t.Fatal("rebind")
	}
	st, err := NewStore(e.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range st.routes {
		if r.ID == legacy.ID && r.APIKey != "" {
			t.Fatal("private key was copied")
		}
	}
	if _, key, err := st.Resolve(KindChat, legacy.ID); err != nil || key != "fixture-target-key" {
		t.Fatal("target credential")
	}
	var voices []StepTarget
	for i, voice := range []string{"nova", "onyx"} {
		req := fields{"featureId": "cut.tts", "channelId": c["id"], "modelId": "model-tts", "voice": voice}
		res := bind(req)
		if res.Route.Voice != voice || bind(req).Target != res.Target {
			t.Fatal("voice reuse")
		}
		voices = append(voices, res.Target)
		e.scopedSkill(i, voice, "cut.tts", layerPlan)
		step := WorkflowStep{ID: "speak", FeatureID: "cut.tts", Primary: res.Target, OnFailure: "stop"}
		f := Workflow{FeatureID: "cut.tts", PlanID: voice, Steps: []WorkflowStep{step}}
		e.admin("PUT", "/admin/workflows", f, 200)
		if i > 0 {
			if voices[0] == voices[1] {
				t.Fatal("collapsed voice routes")
			}
			f.Revision = 1
			f.Steps[0].Backup = &voices[0]
			f.Steps[0].OnFailure = "fallback"
			e.admin("PUT", "/admin/workflows", f, 400)
		}
	}
	for _, voice := range []string{"nova", "onyx"} {
		w, err := e.gw.FreezeWorkflow("cut.tts", voice)
		if err != nil || w.Steps[0].Primary.Route.Voice != voice {
			t.Fatal("voice snapshot", err)
		}
		if key, err := e.gw.frozenKey(w.Steps[0].Primary.Route); key != "" || err == nil {
			t.Fatal("execution unlocked")
		}
	}
	if e.balance() != before {
		t.Fatal("balance changed")
	}
}
