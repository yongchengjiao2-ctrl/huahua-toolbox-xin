package cutgw

import (
	"encoding/json"
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cut"
)

func TestHH14ServiceFeatureIDs(t *testing.T) {
	env := newEnv(t)
	response, raw := env.do("GET", "/ai/catalog", "", "", nil)
	var client cut.AICatalog
	if response.StatusCode != 200 || json.Unmarshal(raw, &client) != nil || len(client.Capabilities) != 4 {
		t.Fatal(string(raw))
	}
	for _, cap := range client.Capabilities {
		for _, svc := range cap.Services {
			if svc.FeatureID != "cut."+cap.ID {
				t.Fatal(cap.ID, svc.ID, svc.FeatureID)
			}
		}
	}
	for _, cap := range cut.BuiltinCatalog().Capabilities {
		for _, svc := range cap.Services {
			if catalog.CutServiceFeatureID(cap.ID, svc.Mode, svc.ID) == "" {
				t.Errorf("unmapped builtin %s %s", cap.ID, svc.ID)
			}
		}
	}
}
