package pricing

import (
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/entitlement"
	"huahua-toolbox/core-engine/internal/membership"
)

func TestHH16Rules(t *testing.T) {
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	plan := membership.MembershipPlan{ID: membership.TierProMonth, DiscountBps: 9000}
	a := membership.PricingAccount{Plan: plan}
	sel := Selection{AppID: "cut", FeatureID: "cut.tts", Quantity: scale}
	access := entitlement.AccessDecision{Allowed: true, FeatureID: "huahua-edit"}
	base, promo := int64(10*scale), int64(8*scale)
	rule := catalog.PriceRule{AppID: "cut", FeatureID: "cut.tts", Base: &base, Unit: cutgw.UnitKChars}
	c := Config{Plans: []membership.MembershipPlan{plan}, ToolID: "huahua-edit"}
	check := func(want int64) {
		t.Helper()
		c.Rule = rule
		got, err := Calculate(c, sel, a, access, "member", now)
		if err != nil || got.Final != want {
			t.Fatalf("want %d, got %+v, %v", want, got, err)
		}
	}
	check(9 * scale)
	rule.Promo = &catalog.Promotion{Price: &promo, Start: now, End: now.Add(time.Hour)}
	check(8 * scale)
	rule.Members = catalog.PriceAmounts{"pro_monthly": 7500000}
	check(7500000)
	promo = 5 * scale
	check(5 * scale)
	now = rule.Promo.End
	check(7500000)
	now = rule.Promo.Start.Add(-time.Nanosecond)
	check(7500000)
	a.NoPoints = true
	check(0)
	a.NoPoints = false
	rule.Members = nil
	base = 0
	check(0)
	base = maxPrice
	sel.Quantity = 1000 * scale
	check(900000000000000)
	sel.Quantity = scale / 2
	base = 3
	check(1)
	rule.Unit = cutgw.UnitCall
	c.Rule = rule
	if _, err := Calculate(c, sel, a, access, "member", now); err == nil {
		t.Fatal("partial call")
	}
}
