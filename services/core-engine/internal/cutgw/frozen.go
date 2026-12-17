package cutgw

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
)

// Server-only copies. No sealed credential or plaintext key enters a snapshot.
type FrozenTarget struct {
	Route           Route              `json:"route"`
	Protocol        string             `json:"protocol"`
	ChannelRevision int64              `json:"channelRevision"`
	Parameters      map[string]float64 `json:"parameters"`
}
type SkillRef struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int64  `json:"version"`
}
type FrozenStep struct {
	ID        string        `json:"id"`
	FeatureID string        `json:"featureId"`
	Primary   FrozenTarget  `json:"primary"`
	Backup    *FrozenTarget `json:"backup,omitempty"`
	OnFailure string        `json:"onFailure"`
	Skills    []SkillRef    `json:"skills"`
	Prompt    string        `json:"prompt"`
}
type FrozenWorkflow struct {
	Plan             SkillRef     `json:"plan"`
	Sort             int          `json:"sort"`
	Summary          string       `json:"summary"`
	MinClientVersion string       `json:"minClientVersion"`
	Revision         int64        `json:"revision"`
	Steps            []FrozenStep `json:"steps"`
}

func (g *Gateway) FreezeWorkflow(feature, plan string) (FrozenWorkflow, error) {
	channelMu.Lock()
	defer channelMu.Unlock()
	d, err := readChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"))
	if err != nil {
		return FrozenWorkflow{}, errors.New("流程读取失败")
	}
	i := d.workflowIndex(feature, plan)
	if i < 0 {
		return FrozenWorkflow{}, errors.New("缺少功能方案步骤绑定")
	}
	f := d.Workflows[i]
	set, err := d.editCatalog()
	if err != nil {
		return FrozenWorkflow{}, err
	}
	g.store.mu.RLock()
	defer g.store.mu.RUnlock()
	if err = f.validate(g, d, set); err != nil {
		return FrozenWorkflow{}, err
	}
	p := set.Skills[slices.IndexFunc(set.Skills, func(s editSkill) bool { return s.ID == plan })]
	if !p.Enabled {
		return FrozenWorkflow{}, errors.New("用户方案已停用")
	}
	out := FrozenWorkflow{Plan: SkillRef{p.ID, p.Name, p.Version}, Sort: p.Sort, Summary: p.Summary, Revision: f.Revision, MinClientVersion: defaultStr(f.MinClientVersion, "0.1.0")}
	freeze := func(step WorkflowStep, t StepTarget) (FrozenTarget, error) {
		resolved, _, err := g.stepTarget(d, step, t, false)
		if err != nil {
			return FrozenTarget{}, err
		}
		r := resolved.Route
		endpoint, err := url.Parse(r.BaseURL)
		if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return FrozenTarget{}, errors.New("上游服务需使用无凭据参数的 HTTPS 地址")
		}
		if !r.Enabled {
			return FrozenTarget{}, fmt.Errorf("服务 %s 已停用", r.ID)
		}
		if !r.UseChannelKey && !slices.ContainsFunc(g.store.routes, func(x Route) bool { return x.ID == r.ID && strings.HasPrefix(x.APIKey, "enc:") }) {
			return FrozenTarget{}, fmt.Errorf("服务 %s 缺少账户凭据", r.ID)
		}
		if r.Kind == KindSFX && !g.availableSFX(r) {
			return FrozenTarget{}, errors.New("音效服务不可用")
		}
		protocol := map[string]string{KindChat: "chat", KindSpeech: "speech", KindTranscription: "transcriptions", KindImage: "images", KindSFX: "sfx"}[r.Kind]
		if protocol == "" {
			return FrozenTarget{}, errors.New("协议不受支持")
		}
		target := FrozenTarget{Route: r, Protocol: protocol, Parameters: resolved.Parameters}
		for _, c := range d.Items {
			if c.ID != r.ChannelID {
				continue
			}
			target.ChannelRevision = c.Rev
			for _, m := range c.Models {
				if m.ID == r.Model {
					if !m.matchesRoute(r) {
						return FrozenTarget{}, errors.New("协议与能力冲突")
					}
					target.Protocol = m.Protocol
				}
			}
		}
		return target, nil
	}
	for _, step := range f.Steps {
		item := FrozenStep{ID: step.ID, FeatureID: step.FeatureID, OnFailure: step.OnFailure}
		if item.Primary, err = freeze(step, step.Primary); err != nil {
			return FrozenWorkflow{}, err
		}
		if step.Backup != nil {
			b, err := freeze(step, *step.Backup)
			if err != nil {
				return FrozenWorkflow{}, err
			}
			if b.Protocol != item.Primary.Protocol || b.Route.Unit != item.Primary.Route.Unit {
				return FrozenWorkflow{}, errors.New("主备协议或计价单位冲突")
			}
			item.Backup = &b
		}
		chain, err := set.preview(step.SkillID)
		if err != nil {
			return FrozenWorkflow{}, err
		}
		var prompts []string
		for _, v := range chain {
			item.Skills = append(item.Skills, SkillRef{v.ID, v.Name, v.Version})
			if placeholder.MatchString(v.Prompt) {
				return FrozenWorkflow{}, fmt.Errorf("Skill %s 存在未绑定变量", v.ID)
			}
			prompts = append(prompts, v.Prompt)
		}
		item.Prompt = strings.Join(prompts, "\n\n")
		out.Steps = append(out.Steps, item)
	}
	return out, nil
}

type DraftReference struct {
	AppID     string   `json:"appId"`
	FeatureID string   `json:"featureId"`
	PlanID    string   `json:"planId"`
	StepID    string   `json:"stepId"`
	RouteID   string   `json:"routeId"`
	ChannelID string   `json:"channelId"`
	Model     string   `json:"model"`
	Skills    []string `json:"skills"`
	Backup    bool     `json:"backup"`
}

// Include disabled and incomplete drafts, even when compilation fails.
func (g *Gateway) DraftReferences() (refs []DraftReference, err error) {
	channelMu.Lock()
	defer channelMu.Unlock()
	d, err := readChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"))
	if err != nil {
		return nil, err
	}
	set, err := d.editCatalog()
	if err != nil {
		return nil, err
	}
	routes := map[string]Route{}
	for _, r := range g.store.Routes() {
		routes[r.ID] = r
	}
	for _, f := range d.Workflows {
		for _, step := range f.Steps {
			ids := []string{f.PlanID}
			chain, _ := set.preview(step.SkillID)
			for _, s := range chain {
				if !slices.Contains(ids, s.ID) {
					ids = append(ids, s.ID)
				}
			}
			if !slices.Contains(ids, step.SkillID) {
				ids = append(ids, step.SkillID)
			}
			for _, t := range []*StepTarget{&step.Primary, step.Backup} {
				if t == nil {
					continue
				}
				channel := routes[t.RouteID].ChannelID
				if strings.HasPrefix(t.AccountID, "channel:") {
					channel = strings.TrimPrefix(t.AccountID, "channel:")
				}
				refs = append(refs, DraftReference{"cut", f.FeatureID, f.PlanID, step.ID, t.RouteID, channel, t.Model, ids, t == step.Backup})
			}
		}
	}
	// Retain pre-workflow explicit service associations in impact reports.
	for _, p := range set.Skills {
		for _, id := range p.ServiceIDs {
			r, ok := routes[id]
			if !ok {
				continue
			}
			feature := catalog.CutFeatureID(defaultStr(r.Capability, defaultCap(r.Kind)), r.Mode)
			if slices.ContainsFunc(refs, func(v DraftReference) bool { return v.PlanID == p.ID && v.RouteID == id }) {
				continue
			}
			ids := []string{}
			chain, _ := set.preview(p.ID)
			for _, v := range chain {
				ids = append(ids, v.ID)
			}
			refs = append(refs, DraftReference{"cut", feature, p.ID, "", id, r.ChannelID, r.Model, ids, false})
		}
	}
	return refs, nil
}
