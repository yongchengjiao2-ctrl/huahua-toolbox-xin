package cutgw

import (
	"embed"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

// Adapted from AIYOUMOVIE and video-editing-skills, both MIT. The embedded
// license texts travel with every binary that contains the prompts.
//
//go:embed agentskills
var agentSkillFiles embed.FS

const (
	agentSeedVersion = 1
	maxSkills        = 256
	maxAgentSkills   = 32
)

func agentPresets() ([]editSkill, error) {
	raw, err := agentSkillFiles.ReadFile("agentskills/presets.json")
	if err != nil {
		return nil, err
	}
	var items []editSkill
	return items, json.Unmarshal(raw, &items)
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

// seedAgents offers the presets once. The marker is stored with the first
// save, so a preset the operator deleted never comes back by itself.
func (set *editSkillSet) seedAgents() error {
	if set.AgentSeed >= agentSeedVersion {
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
