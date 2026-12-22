package planquote

import (
	"huahua-toolbox/core-engine/internal/catalog"
	"strings"
	"testing"
)

func TestFix17AudioPlans(t *testing.T) {
	for i, k := range []string{"特殊音效", "拟音", "环境声", "背景音乐", "人声"} {
		id := "cut.sfx.video"
		p := catalog.PlanPricing{Unit: "second", Basis: "output", Rounding: "exact", SecondMicros: 125000 * int64(i+1)}
		dims := Dimensions{FeatureID: id, DurationUs: 4500000}
		line, err := Base(p, dims)
		if err != nil || line.Final != 562500*int64(i+1) {
			t.Fatal(k, line, err)
		}
		line.FeatureID, line.SkillID, line.Category = id, k, k
		plan := catalog.ClientPlan{FeatureID: id, PlanID: k, Category: k, Pricing: &p, Rates: []catalog.PublicRate{{FeatureID: id}}}
		q := TaskQuote{QuoteID: "fixture", RequestDigest: strings.Repeat("e", 64), Final: line.Final, Lines: []TaskLine{line, {Kind: "included", FeatureID: id}}}
		if err = Validate(plan, dims, q); err != nil {
			t.Fatal(k, err)
		}
		q.Lines[0].Category = "another"
		if Validate(plan, dims, q) == nil {
			t.Fatal("cross-category quote accepted")
		}
		n, err := AudioCharge(p.SecondMicros, 1250000)
		if n != 156250*int64(i+1) || err != nil {
			t.Fatal(k, n, err)
		}
		t.Log(k, line.Final, n)
	}
	for _, n := range []int64{2, 7} {
		p := catalog.PlanPricing{Unit: "call", Basis: "input", Rounding: "ceil", Points: n}
		v, err := Base(p, Dimensions{FeatureID: "cut.agent", Characters: 5000})
		if err != nil || v.Final != n*1000000 {
			t.Fatal(v, err)
		}
	}
	p := catalog.PlanPricing{Unit: "second", Basis: "output", Rounding: "exact", SecondMicros: 100}
	if _, err := p.SelectSteps("cut.agent", []string{"cut.agent"}, nil); err == nil {
		t.Fatal("seconds accepted for chat")
	}
}
