package catalog

import (
	"errors"
	"slices"
)

func (p *PlanPricing) ExtraPoints(id string) int64 {
	if p != nil {
		switch id {
		case "cut.tts":
			return p.TTSExtraPoints
		case "cut.sfx.text":
			return p.SFXExtraPoints
		}
	}
	return 0
}

// SelectSteps preserves the frozen order. Only explicitly priced optional
// sound steps may be omitted. A malformed selection never changes a price.
func (p *PlanPricing) SelectSteps(feature string, steps, selected []string) ([]string, error) {
	bad := errors.New("加价项与已发布方案不一致，请重新选择")
	if p.Validate() != nil || len(selected) > 2 {
		return nil, bad
	}
	for i, id := range selected {
		if p.ExtraPoints(id) == 0 || slices.Contains(selected[:i], id) {
			return nil, bad
		}
	}
	if p != nil && p.Unit == "second" && (len(steps) != 1 || steps[0] != feature || (feature != "cut.tts" && feature != "cut.sfx.text" && feature != "cut.sfx.video")) {
		return nil, bad
	}
	if p == nil || (p.TTSExtraPoints == 0 && p.SFXExtraPoints == 0) {
		return steps, nil
	}
	if feature != "cut.copywrite" {
		return nil, bad
	}
	parent := slices.Index(steps, feature)
	if parent < 0 {
		return nil, bad
	}
	for _, id := range []string{"cut.tts", "cut.sfx.text"} {
		if p.ExtraPoints(id) == 0 {
			continue
		}
		i := slices.Index(steps, id)
		if i <= parent || slices.Contains(steps[i+1:], id) {
			return nil, bad
		}
	}
	return slices.DeleteFunc(slices.Clone(steps), func(id string) bool { return p.ExtraPoints(id) > 0 && !slices.Contains(selected, id) }), nil
}
