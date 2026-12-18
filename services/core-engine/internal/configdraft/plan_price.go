package configdraft

import (
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/planquote"
	"slices"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

// Apply one retail price to the whole workflow. Provider quantities and
// service identities remain bound for execution, never for a second charge.
func planLine(rate catalog.PlanPricing, in TaskInput) (TaskLine, error) {
	return planquote.Base(rate, planquote.Dimensions{SourceDurationUs: in.SourceDurationUs, TimelineDurationUs: in.TimelineDurationUs})
}

func (q *TaskQuote) bundle(feature, plan string, rate catalog.PlanPricing, in TaskInput, steps []pricing.Quote) error {
	line, err := planLine(rate, in)
	if err != nil {
		return err
	}
	line.FeatureID, line.SkillID = feature, plan
	q.Final = line.Final
	for i := range steps {
		steps[i].Final = 0
		steps[i].Steps = nil
		q.Lines[i].Kind = "included"
		q.Lines[i].Final = 0
		if pts := rate.ExtraPoints(q.Lines[i].FeatureID); pts > 0 {
			fee := pts * membership.MicrocreditScale
			if fee > 9007199254740991-q.Final {
				return ErrQuoteInput
			}
			q.Lines[i].Kind = "extra"
			q.Lines[i].Unit = "call"
			q.Lines[i].Units = 1
			q.Lines[i].Final = fee
			steps[i].Final = fee
			q.Final += fee
		}
	}
	steps[0].Final = line.Final
	q.Lines = append([]TaskLine{line}, q.Lines...)
	return nil
}

// RoughSoundInput submits one cue of at most a minute. Narration only
// sends the saved script, excluding the user's editing advice.
func (in TaskInput) stepDimensions(feature, step string) (int64, int64) {
	duration, chars := in.DurationUs, in.Characters
	if feature == "cut.copywrite" {
		switch step {
		case "cut.sfx.text":
			duration = min(duration, 60000000)
		case "cut.tts":
			if in.NarrationCharacters != nil {
				chars = *in.NarrationCharacters
			}
		}
	}
	return duration, chars
}

func selectQuotedSteps(d *Document, selected []string) bool {
	ids := make([]string, len(d.Workflow.Steps))
	for i, s := range d.Workflow.Steps {
		ids[i] = s.FeatureID
	}
	active, err := d.Workflow.Pricing.SelectSteps(d.Feature.ID, ids, selected)
	if err != nil {
		return false
	}
	if len(active) != len(ids) {
		d.Workflow.Steps = slices.DeleteFunc(slices.Clone(d.Workflow.Steps), func(s cutgw.FrozenStep) bool { return !slices.Contains(active, s.FeatureID) })
	}
	return len(d.Workflow.Steps) > 0
}
