package planquote

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"strings"
	"testing"
)

func TestR17ExtraContract(t *testing.T) {
	p := &catalog.PlanPricing{Unit: "free", Basis: "input", Rounding: "ceil"}
	old, _ := json.Marshal(p)
	if strings.Contains(string(old), "ExtraPoints") {
		t.Fatal(string(old))
	}
	steps := []string{"cut.copywrite", "cut.tts", "cut.sfx.text"}
	if _, err := p.SelectSteps("cut.copywrite", steps, []string{"cut.tts"}); err == nil {
		t.Fatal("included is not optional")
	}
	p.TTSExtraPoints = 3
	p.SFXExtraPoints = 4
	for _, v := range [][]string{{"cut.copywrite"}, {"cut.tts", "cut.copywrite", "cut.sfx.text"}, {"cut.copywrite", "cut.tts", "cut.tts", "cut.sfx.text"}} {
		if _, err := p.SelectSteps("cut.copywrite", v, nil); err == nil {
			t.Fatal("invalid layout", v)
		}
	}
	plan := catalog.ClientPlan{FeatureID: steps[0], PlanID: "free", Pricing: p}
	for _, id := range steps {
		plan.Rates = append(plan.Rates, catalog.PublicRate{FeatureID: id})
	}
	q := TaskQuote{QuoteID: "offer", RequestDigest: strings.Repeat("b", 64), Lines: []TaskLine{
		{FeatureID: steps[0], Kind: "plan", SkillID: plan.PlanID, Pricing: p, Unit: "free", Units: 1},
		{FeatureID: steps[0], Kind: "included", Unit: "次", Units: 1},
	}}
	if err := Validate(plan, Dimensions{}, q); err != nil {
		t.Fatal(err)
	}
	q.Final = 3000000
	q.Lines = append(q.Lines, TaskLine{Kind: "extra", FeatureID: "cut.tts", Unit: "call", Units: 1, Final: q.Final})
	if Validate(plan, Dimensions{}, q) == nil {
		t.Fatal("unselected fee accepted")
	}
	if err := Validate(plan, Dimensions{SelectedExtras: []string{"cut.tts"}}, q); err != nil {
		t.Fatal(err)
	}
	if Validate(plan, Dimensions{SelectedExtras: []string{"cut.sfx.text"}}, q) == nil {
		t.Fatal("wrong option")
	}
	p.SFXExtraPoints = -1
	if p.Validate() == nil {
		t.Fatal("negative price")
	}
}
