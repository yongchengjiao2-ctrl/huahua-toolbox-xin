package configdraft

import (
	"encoding/json"
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/pricing"
)

func TestHH58ManifestScopes(t *testing.T) {
	reg, err := catalog.OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	svc := Service{Prices: pricing.Service{Registry: reg}}
	d := Document{Feature: catalog.FeatureDraft{Feature: catalog.Feature{AppID: "cut", ID: "cut.copywrite"}}, Requires: Requirement{Schema: Schema}, Workflow: cutgw.FrozenWorkflow{
		Plan:  cutgw.SkillRef{ID: "rough"},
		Steps: []cutgw.FrozenStep{{FeatureID: "cut.vision", Skills: []cutgw.SkillRef{{ID: "frames"}}}, {FeatureID: "cut.copywrite", Skills: []cutgw.SkillRef{{ID: "rough"}}}},
	}}
	save := func() string {
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		hash := Snapshot{string(b)}.Hash()
		if err = reg.StoreCompiled("cut", "cut.copywrite", "rough", hash, b); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	legacy := save()
	check := func(hash string, valid bool, scheme string) {
		t.Helper()
		if err := svc.validateManifest("cut", 0, []string{hash}); (err == nil) != valid {
			t.Fatal("manifest", err)
		}
		snap, err := svc.Load(hash)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := snap.Internal()
		if err != nil || doc.Workflow.Steps[0].PriceScheme(doc.Workflow.Plan) != scheme {
			t.Fatal("changed pricing scheme", err)
		}
	}
	check(legacy, true, "rough")
	d.Workflow.Plan.FeatureID = "cut.copywrite"
	for _, step := range d.Workflow.Steps {
		step.Skills[0].FeatureID = step.FeatureID
	}
	check(save(), true, "frames")
	d.Workflow.Steps[0].Skills[0].FeatureID = "cut.agent"
	check(save(), false, "frames")
	check(legacy, true, "rough")
}
