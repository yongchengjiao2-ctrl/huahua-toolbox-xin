package cutgw

import (
	"errors"
	"slices"
	"strings"
	"unicode"
)

func validCategory(s string) bool {
	return s != "" && len([]rune(s)) <= 48 && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Categories are ordered per feature. Omitted collections preserve legacy data.
// A removed category cannot orphan plans: move them in the same revision.
func (s *editSkillSet) syncOptions(old *editSkillSet) error {
	for feature, names := range s.Categories {
		if !workflowFeature(feature) || len(names) > 128 {
			return errors.New("分类必须按功能维护，最多 128 项")
		}
		seen := map[string]bool{}
		for _, name := range names {
			if !validCategory(name) || seen[name] {
				return errors.New("分类为空、重复或超过 48 字")
			}
			seen[name] = true
		}
	}
	previous := map[string]editSkill{}
	for _, p := range old.Skills {
		previous[p.ID] = p
	}
	for i := range s.Skills {
		v := &s.Skills[i]
		prior := previous[defaultStr(v.ID, v.SkillID)]
		if v.Description != prior.Description && v.Description != "" && (v.Summary == prior.Summary || v.Summary == "") {
			v.Summary = v.Description
		}
		v.Description = v.Summary
		if names, ok := s.Categories[defaultStr(v.FeatureID, roughFeature)]; ok && !slices.Contains(names, v.Category) && slices.Contains(old.Categories[defaultStr(v.FeatureID, roughFeature)], v.Category) {
			return errors.New("仍有方案使用该分类，请先移动方案")
		}
		legacy := v.Selected == nil
		if v.Selected == nil {
			v.Selected = prior.Selected
		}
		// An integration unaware of these fields must not turn a restricted
		// Skill into a legacy one. An explicit empty list is refused below.
		if v.Tools == nil {
			v.Tools = prior.Tools
		} else if len(v.Tools) == 0 && defaultStr(v.FeatureID, roughFeature) == agentFeature {
			return errors.New("请至少勾选一个可用工具")
		}
		if v.License == "" {
			v.License = prior.License
		}
		if v.Source == nil {
			v.Source = prior.Source
		}
		if v.Inputs == nil {
			v.Inputs = prior.Inputs
		}
		if legacy && v.Pricing == nil {
			v.Pricing = prior.Pricing
		}
		if err := v.Inputs.Validate(); err != nil {
			return err
		}
		if err := v.Pricing.Validate(); err != nil {
			return err
		}
	}
	return nil
}
