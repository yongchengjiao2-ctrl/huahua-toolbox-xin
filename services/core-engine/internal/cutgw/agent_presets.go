package cutgw

import (
	"embed"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"huahua-toolbox/core-engine/internal/catalog"
)

// Adapted from AIYOUMOVIE and video-editing-skills, both MIT. The embedded
// license texts travel with every binary that contains the prompts.
//
//go:embed agentskills
var agentSkillFiles embed.FS

const (
	agentSeedVersion = 2
	maxSkills        = 256
	maxAgentSkills   = 32
	filmSkill        = "agent-film-bilingual"
)

func agentPresets() ([]editSkill, error) {
	raw, err := agentSkillFiles.ReadFile("agentskills/presets.json")
	if err != nil {
		return nil, err
	}
	var items []editSkill
	return items, json.Unmarshal(raw, &items)
}

// agentPrice is only a suggestion for the operator. It never applies itself
// and it is not part of the preset, so saved catalogues compare as before.
func agentPrice(id string) *catalog.PlanPricing {
	switch id {
	case "agent-auto-cut", "agent-captions", "agent-audio-polish", "agent-render-qc":
		return &catalog.PlanPricing{Unit: "minute", Points: 2, Basis: "output", Rounding: "ceil"}
	case filmSkill: // captions 2 + music and effects 2
		return &catalog.PlanPricing{Unit: "minute", Points: 4, Basis: "input", Rounding: "ceil"}
	}
	return nil
}

// AgentLicenses returns the notices of the adapted text.
func AgentLicenses() map[string]string {
	out := map[string]string{}
	for _, name := range []string{"LICENSE-AIYOUMOVIE", "LICENSE-video-editing-skills"} {
		raw, _ := agentSkillFiles.ReadFile("agentskills/" + name)
		out[name] = string(raw)
	}
	return out
}

// newPresets lists the presets a catalogue saved by an earlier version does not
// have yet. They are offered in the console and added only on request.
func (set *editSkillSet) newPresets() []editSkill {
	if set.AgentSeed == 0 || set.AgentSeed >= agentSeedVersion {
		return nil
	}
	items, _ := agentPresets()
	used := set.all()
	return slices.DeleteFunc(items, func(v editSkill) bool {
		// The first generation had four; one missing now was deleted.
		return v.ID != filmSkill || slices.ContainsFunc(used, func(u editSkill) bool { return u.ID == v.ID || u.SkillID == v.ID })
	})
}

// addPresets puts them next to the operator's own Skills, which stay as they are.
func (set *editSkillSet) addPresets(old *editSkillSet) error {
	items := old.newPresets()
	if len(items) == 0 {
		return errors.New("自带的 Skill 已经齐了，请刷新")
	}
	set.Skills = append(slices.Clone(old.Skills), items...)
	set.AgentSeed = agentSeedVersion
	return nil
}

// seedAgents offers the presets once. The marker is stored with the first
// save, so a preset the operator deleted never comes back by itself.
func (set *editSkillSet) seedAgents() error {
	if set.AgentSeed > 0 {
		return nil
	}
	items, err := agentPresets()
	if err != nil {
		return err
	}
	if len(set.Skills)+len(items) > maxSkills {
		return nil
	}
	used := set.all()
	set.Skills = slices.Clone(set.Skills)
	for _, v := range items {
		if !slices.ContainsFunc(used, func(u editSkill) bool { return u.ID == v.ID || u.SkillID == v.ID }) {
			set.Skills = append(set.Skills, v)
		}
	}
	set.AgentSeed = agentSeedVersion
	return nil
}

// untouchedPreset keeps older integrations on their own catalogue: receiving
// the presets is not the same as starting to edit another feature.
func untouchedPreset(v editSkill, presets []editSkill) bool {
	v.Selected = nil
	return slices.ContainsFunc(presets, func(p editSkill) bool { return reflect.DeepEqual(p, v) })
}

func countAgents(items []editSkill) (n int) {
	for _, v := range items {
		if v.FeatureID == agentFeature {
			n++
		}
	}
	return n
}

// checkAgentLimit never blocks an installation that already has more.
func (s *editSkillSet) checkAgentLimit(old *editSkillSet) error {
	if n := countAgents(s.Skills); n > maxAgentSkills && n > countAgents(old.Skills) {
		return errors.New("Agent Skill 最多 32 个，请先删除不用的")
	}
	return nil
}
