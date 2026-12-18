package configdraft

import (
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/pricing"
	"testing"
)

func TestR17PlanPrice(t *testing.T) {
	in := TaskInput{SourceDurationUs: 90000000, TimelineDurationUs: 20000000}
	for _, v := range []struct {
		unit, basis, round string
		points, want       int64
	}{
		{"free", "input", "ceil", 0, 0}, {"call", "input", "ceil", 30, 30000000},
		{"minute", "input", "exact", 3, 4500000}, {"minute", "input", "ceil", 3, 6000000},
		{"minute", "output", "exact", 1, 333333}, {"minute", "output", "ceil", 3, 3000000},
		{"minute", "output", "exact", 2, 666667},
	} {
		rate := catalog.PlanPricing{Unit: v.unit, Points: v.points, Basis: v.basis, Rounding: v.round}
		q := TaskQuote{Lines: []TaskLine{{Final: 111}, {Final: 222}}}
		steps := []pricing.Quote{{Final: 111}, {Final: 222}}
		if err := q.bundle("cut.copywrite", "comic", rate, in, steps); err != nil || q.Final != v.want || steps[0].Final != v.want || steps[1].Final != 0 || q.Lines[0].SkillID != "comic" || q.Lines[1].Kind != "included" || q.Lines[2].Final != 0 {
			t.Fatal(v, q, err)
		}
	}
	rate := catalog.PlanPricing{Unit: "minute", Points: 1000000, Basis: "input", Rounding: "exact"}
	for _, us := range []int64{-1, 0, 86400000000000} {
		if _, err := planLine(rate, TaskInput{SourceDurationUs: us}, "cut.copywrite"); err == nil {
			t.Fatal(us)
		}
	}
	rate.Points = -1
	if _, err := planLine(rate, in, "cut.copywrite"); err == nil {
		t.Fatal("negative")
	}
}

func TestR17SoundDimensions(t *testing.T) {
	saved := int64(900)
	in := TaskInput{Characters: 1200, NarrationCharacters: &saved, DurationUs: 120000000}
	if _, n := in.stepDimensions("cut.copywrite", "cut.tts"); n != 900 {
		t.Fatal(n)
	}
	if us, _ := in.stepDimensions("cut.copywrite", "cut.sfx.text"); us != 60000000 {
		t.Fatal(us)
	}
	if us, n := in.stepDimensions("cut.sfx.text", "cut.sfx.text"); us != in.DurationUs || n != in.Characters {
		t.Fatal(us, n)
	}
}
