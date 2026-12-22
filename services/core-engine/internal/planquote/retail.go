// Package planquote shares immutable retail math between server and desktop.
package planquote

import (
	"errors"
	"math/bits"
	"regexp"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
)

var ErrQuoteInput = errors.New("项目、方案或计量范围无效")
var hashKey = regexp.MustCompile("^[0-9a-f]{64}$")

type Dimensions struct {
	FeatureID                            string
	Characters, DurationUs               int64
	SourceDurationUs, TimelineDurationUs int64
	SelectedExtras                       []string
}

type TaskLine struct {
	Category   string               `json:"category,omitempty"`
	VoiceID    string               `json:"voiceId,omitempty"`
	Kind       string               `json:"kind"`
	SkillID    string               `json:"skillId,omitempty"`
	Pricing    *catalog.PlanPricing `json:"pricing,omitempty"`
	DurationUs int64                `json:"durationUs,omitempty"`
	FeatureID  string               `json:"featureId"`
	Unit       string               `json:"unit"`
	Units      int64                `json:"units"`
	Final      int64                `json:"finalMicros"`
}

type TaskQuote struct {
	TestAccess    bool       `json:"testAccess,omitempty"`
	RuntimeRev    int64      `json:"runtimeRev,omitempty"`
	QuoteID       string     `json:"quoteId"`
	RequestDigest string     `json:"requestDigest"`
	ExpiresAt     time.Time  `json:"expiresAt"`
	Lines         []TaskLine `json:"lines"`
	Final         int64      `json:"finalMicros"`
}

func Base(rate catalog.PlanPricing, in Dimensions) (TaskLine, error) {
	line := TaskLine{Kind: "plan", Pricing: &rate, Unit: rate.Unit, Units: 1}
	const limit = 9007199254740991
	if rate.Validate() != nil {
		return TaskLine{}, ErrQuoteInput
	}
	line.Final = rate.Points * membership.MicrocreditScale
	switch rate.Unit {
	case "free", "call":
	case "second":
		us := in.DurationUs
		switch in.FeatureID {
		case "cut.tts":
			if in.Characters < 1 || in.Characters > 100000 {
				return TaskLine{}, ErrQuoteInput
			}
			us = max(2, min(600, in.Characters)) * 1000000
		case "cut.sfx.video", "cut.sfx.text":
			if us < 100000 || us > 60000000 {
				return TaskLine{}, ErrQuoteInput
			}
		default:
			return TaskLine{}, ErrQuoteInput
		}
		line.DurationUs = us
		line.Units = (us + 999999) / 1000000
		var err error
		line.Final, err = AudioCharge(rate.SecondMicros, us)
		if err != nil {
			return TaskLine{}, err
		}
	case "minute":
		us := in.SourceDurationUs
		if rate.Basis == "output" {
			us = in.TimelineDurationUs
		}
		if us <= 0 || us > 86400000000000 {
			return TaskLine{}, ErrQuoteInput
		}
		const minute = 60000000
		line.DurationUs = us
		line.Units = 1 + (us-1)/minute
		if rate.Rounding == "ceil" {
			us = line.Units * minute
		}
		hi, lo := bits.Mul64(uint64(line.Final), uint64(us))
		if hi >= minute {
			return TaskLine{}, ErrQuoteInput
		}
		v, r := bits.Div64(hi, lo, minute)
		if r >= minute/2 {
			v++
		}
		if v > limit || v == 0 {
			return TaskLine{}, ErrQuoteInput
		}
		line.Final = int64(v)
	default:
		return TaskLine{}, ErrQuoteInput
	}
	return line, nil
}

// Validate checks the desktop's published plan, dimensions and
// explicit selection against the exact lines returned before confirmation.
func Validate(plan catalog.ClientPlan, in Dimensions, q TaskQuote) error {
	ids := make([]string, len(plan.Rates))
	for i, r := range plan.Rates {
		ids[i] = r.FeatureID
	}
	active, err := plan.Pricing.SelectSteps(plan.FeatureID, ids, in.SelectedExtras)
	if err != nil || plan.Pricing == nil || len(q.Lines) != len(active)+1 || q.QuoteID == "" || !hashKey.MatchString(q.RequestDigest) {
		return ErrQuoteInput
	}
	in.FeatureID = plan.FeatureID
	base, err := Base(*plan.Pricing, in)
	if q.TestAccess {
		if q.RuntimeRev <= 0 {
			return ErrQuoteInput
		}
		base.Final = 0
	}
	v := q.Lines[0]
	if err != nil || (plan.Pricing.Unit == "second" && v.Category != plan.Category) || v.VoiceID != plan.VoiceID || v.Kind != "plan" || v.FeatureID != plan.FeatureID || v.SkillID != plan.PlanID || v.Pricing == nil || *v.Pricing != *plan.Pricing || base.Final != v.Final || base.Unit != v.Unit || base.Units != v.Units || base.DurationUs != v.DurationUs {
		return ErrQuoteInput
	}
	total := base.Final
	for i, id := range active {
		l := q.Lines[i+1]
		fee := plan.Pricing.ExtraPoints(id) * membership.MicrocreditScale
		expected := fee
		if q.TestAccess {
			expected = 0
		}
		if l.FeatureID != id || l.Final != expected || (fee == 0 && l.Kind != "included") || (fee > 0 && (l.Kind != "extra" || l.Unit != "call" || l.Units != 1)) {
			return ErrQuoteInput
		}
		total += expected
	}
	if total != q.Final || total > 9007199254740991 {
		return ErrQuoteInput
	}
	return nil
}

// Round once at the microcredit boundary. Split whole seconds before
// multiplication so the largest supported price cannot overflow int64.
func AudioCharge(rate, us int64) (int64, error) {
	if rate < 1 || rate > 1000000000000 || us <= 0 || us > 600000000 {
		return 0, ErrQuoteInput
	}
	return max(1, rate*(us/1000000)+(rate*(us%1000000)+500000)/1000000), nil
}
