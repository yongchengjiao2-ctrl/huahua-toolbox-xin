package cutgw

import (
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

const (
	layerCommon   = "common"
	layerSoftware = "software"
	layerPlan     = "plan"
	subtitleRule  = "字幕按时间和文本去重，保留不同语境的复述。"
	draftRule     = "只修改可编辑草稿，完成后报告待确认点，不自动导出。"
)

type skillMetadata struct {
	Layer     string            `json:"layer"`
	Version   int64             `json:"version"`
	Sort      int               `json:"sort"`
	Variables map[string]string `json:"variables,omitempty"`
	Refs      []string          `json:"refs,omitempty"`
}

// A missing rules array denotes the old single-layer format. Migrate on read,
// persisting with the next successful edit. Never reinsert deleted plans.
func (set *editSkillSet) migrate(defaults []editSkill) {
	if set.Rules != nil {
		return
	}
	used := map[string]bool{}
	for _, v := range set.Skills {
		used[v.ID] = true
	}
	id := func(key string) string {
		for used[key] {
			key += "1"
		}
		return key
	}
	common, software := id("rule.subtitle"), id("rule.cut")
	set.Rules = []editSkill{
		{skillMetadata: skillMetadata{Layer: layerCommon, Version: 1}, ID: common, Name: "字幕去重", Prompt: subtitleRule, Category: "自由", Enabled: true},
		{skillMetadata: skillMetadata{Layer: layerSoftware, Version: 1, Refs: []string{common}}, ID: software, Name: "花花剪辑草稿操作", Prompt: draftRule, Category: "自由", Enabled: true},
	}
	builtin := map[string]bool{}
	for _, v := range defaults {
		builtin[v.ID] = true
	}
	for i := range set.Skills {
		v := &set.Skills[i]
		v.Layer = layerPlan
		v.Version = 1
		v.Sort = (i + 1) * 10
		if builtin[v.ID] && strings.HasSuffix(v.Prompt, subtitleRule+draftRule) {
			v.Prompt = strings.TrimSuffix(v.Prompt, subtitleRule+draftRule)
			v.Refs = []string{software}
		}
	}
}

func (s editSkillSet) all() []editSkill { return slices.Concat(s.Rules, s.Skills) }

func (s *editSkillSet) upsert(old *editSkillSet, v editSkill) {
	s.Skills = slices.Clone(old.Skills)
	s.Rules = slices.Clone(old.Rules)
	items := &s.Skills
	if v.Layer == layerCommon || v.Layer == layerSoftware {
		items = &s.Rules
	}
	for i, item := range *items {
		if item.ID == v.ID {
			(*items)[i] = v
			return
		}
	}
	*items = append(*items, v)
}

var variableName = regexp.MustCompile(`^[\pL_][\pL0-9_]{0,63}$`)
var placeholder = regexp.MustCompile(`\{\{([\pL_][\pL0-9_]{0,63})\}\}`)

func (s *editSkillSet) validateLayers(old *editSkillSet) error {
	previous := map[string]editSkill{}
	for _, v := range old.all() {
		previous[v.ID] = v
	}
	nodes := map[string]editSkill{}
	for _, items := range [][]editSkill{s.Rules, s.Skills} {
		for i := range items {
			v := &items[i]
			if !workflowFeature(v.FeatureID) {
				return errors.New("Skill 必须归属已登记的剪辑 AI 功能")
			}
			if _, duplicate := nodes[v.ID]; duplicate {
				return errors.New("Skill ID 重复")
			}
			if len(v.Variables) > 64 || len(v.Refs) > 64 || v.Sort < 0 || v.Sort > 1000000 {
				return errors.New("请检查排序、变量和引用数量")
			}
			for k, val := range v.Variables {
				if !variableName.MatchString(k) || len(val) > 2048 {
					return errors.New("变量名须以文字或下划线开头，值不超过 2048 字节")
				}
			}
			if len(v.Variables) == 0 {
				v.Variables = nil
			}
			if len(v.Refs) == 0 {
				v.Refs = nil
			}
			if err := v.validGrant(); err != nil {
				return err
			}
			v.Version = 1
			if prior, ok := previous[v.ID]; ok {
				if prior.FeatureID != v.FeatureID {
					return errors.New("已有 Skill 不能变更所属功能，请复制为新的 Skill")
				}
				if prior.Layer != v.Layer {
					return errors.New("已有 Skill 不能更改层级")
				}
				v.Version = prior.Version
				if !reflect.DeepEqual(*v, prior) {
					v.Version++
				}
			}
			nodes[v.ID] = *v
		}
		slices.SortStableFunc(items, func(a, b editSkill) int { return a.Sort - b.Sort })
	}
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if state[id] == 1 {
			return errors.New("Skill 存在循环引用")
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		v := nodes[id]
		seen := map[string]bool{}
		for _, ref := range v.Refs {
			target, ok := nodes[ref]
			if !ok || target.FeatureID != v.FeatureID || seen[ref] || target.Layer == layerPlan || v.Layer == layerCommon && target.Layer != layerCommon {
				return errors.New("引用缺失、重复、跨功能或层级不允许")
			}
			seen[ref] = true
			if err := visit(ref); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for id := range nodes {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

// Expand only inside the admin boundary. Shared dependencies appear once;
// more specific variable values override earlier defaults.
func (s *editSkillSet) preview(id string) ([]editSkill, error) {
	nodes := map[string]editSkill{}
	for _, v := range s.all() {
		nodes[v.ID] = v
	}
	seen := map[string]bool{}
	vars := map[string]string{}
	var ordered []editSkill
	var add func(string) error
	add = func(key string) error {
		v, ok := nodes[key]
		if !ok || v.FeatureID != nodes[id].FeatureID {
			return errors.New("引用不存在或跨功能")
		}
		if seen[key] {
			return nil
		}
		seen[key] = true
		for _, ref := range v.Refs {
			if err := add(ref); err != nil {
				return err
			}
		}
		for k, val := range v.Variables {
			vars[k] = val
		}
		ordered = append(ordered, v)
		return nil
	}
	if err := add(id); err != nil {
		return nil, err
	}
	size := 0
	for i := range ordered {
		ordered[i].Prompt = placeholder.ReplaceAllStringFunc(ordered[i].Prompt, func(token string) string {
			if val, ok := vars[token[2:len(token)-2]]; ok {
				size += len(val)
				if size <= 1000000 {
					return val
				}
			}
			return token
		})
		if size > 1000000 {
			return nil, errors.New("变量展开后内容过长")
		}
	}
	return ordered, nil
}
