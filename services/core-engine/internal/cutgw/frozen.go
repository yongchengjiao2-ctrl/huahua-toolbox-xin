package cutgw

import (
	"errors"
	"fmt"
	goversion "go/version"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

// Server-only copies. No sealed credential or plaintext key enters a snapshot.
type FrozenTarget struct {
	Route           Route              `json:"route"`
	Protocol        string             `json:"protocol"`
	ChannelRevision int64              `json:"channelRevision"`
	Parameters      map[string]float64 `json:"parameters"`
}
type SkillRef struct {
	FeatureID string `json:"featureId,omitempty"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Version   int64  `json:"version"`
}
type FrozenStep struct {
	InheritFrom *ModelSource  `json:"inheritFrom,omitempty"`
	DependsOn   []string      `json:"dependsOn,omitempty"`
	ID          string        `json:"id"`
	FeatureID   string        `json:"featureId"`
	Primary     FrozenTarget  `json:"primary"`
	Backup      *FrozenTarget `json:"backup,omitempty"`
	OnFailure   string        `json:"onFailure"`
	Skills      []SkillRef    `json:"skills"`
	Prompt      string        `json:"prompt"`
	// Tools stays absent for Skills without the field, which also keeps the
	// hash of everything published earlier. Read it through AgentTools.
	Tools []string `json:"tools,omitempty"`
}

// AgentTools is the whitelist frozen with the release. Prompt text, the client
// and later edits of the working copy cannot extend it.
func (step FrozenStep) AgentTools() []string {
	if step.FeatureID != agentFeature {
		return nil
	}
	return cutjob.EffectiveTools(step.Tools)
}

type FrozenWorkflow struct {
	SkillID     string               `json:"skillId,omitempty"`
	Category    string               `json:"category,omitempty"`
	Description string               `json:"description,omitempty"`
	Selected    *bool                `json:"selected,omitempty"`
	Inputs      *catalog.PlanInputs  `json:"inputs,omitempty"`
	Pricing     *catalog.PlanPricing `json:"pricing,omitempty"`

	Plan             SkillRef     `json:"plan"`
	Sort             int          `json:"sort"`
	Summary          string       `json:"summary"`
	MinClientVersion string       `json:"minClientVersion"`
	Revision         int64        `json:"revision"`
	Steps            []FrozenStep `json:"steps"`
}

// Legacy snapshots were priced entirely under the parent plan. Preserve
// that selection for confirmed tasks and rollbacks without a feature marker.
func (step FrozenStep) PriceScheme(plan SkillRef) string {
	if plan.FeatureID != "" && step.FeatureID != plan.FeatureID && len(step.Skills) > 0 {
		return step.Skills[len(step.Skills)-1].ID
	}
	return plan.ID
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
	f.Steps = f.activeSteps()
	last := f.Steps[len(f.Steps)-1].FeatureID
	if last != feature && !(feature == "cut.copywrite" && (last == "cut.tts" || last == "cut.sfx.text")) {
		return FrozenWorkflow{}, errors.New("请把生成最终结果的功能步骤放在最后")
	}
	if err := p.Pricing.Validate(); err != nil {
		return FrozenWorkflow{}, err
	}
	if err := p.Inputs.Validate(); err != nil {
		return FrozenWorkflow{}, err
	}
	if !p.Enabled || p.Selected != nil && !*p.Selected {
		return FrozenWorkflow{}, errors.New("用户方案已停用")
	}
	out := FrozenWorkflow{SkillID: p.ID, Description: p.Summary, Category: p.Category, Selected: p.Selected, Inputs: p.Inputs, Pricing: p.Pricing, Plan: SkillRef{p.FeatureID, p.ID, p.Name, p.Version}, Sort: p.Sort, Summary: p.Summary, Revision: f.Revision, MinClientVersion: defaultStr(f.MinClientVersion, "0.1.0")}
	// Earlier clients do not understand approved embedded WAV tracks.
	if last != feature && goversion.IsValid("go"+out.MinClientVersion) && goversion.Compare("go"+out.MinClientVersion, "go6.9.17") < 0 {
		out.MinClientVersion = "6.9.17"
	}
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
			if c.Disabled || c.BaseURL != r.BaseURL {
				return FrozenTarget{}, errors.New("服务所属渠道已停用或地址不一致")
			}
			target.ChannelRevision = c.Rev
			for _, m := range c.Models {
				if m.ID == r.Model {
					if !m.matchesRoute(r) {
						return FrozenTarget{}, errors.New("协议与能力冲突")
					}
					target.Protocol = m.Protocol
					// Tested and found not to call tools: describe them in words.
					if probe, ok := d.probeOf(c.ID, m.ID); ok && step.FeatureID == agentFeature && m.Protocol == "chat" && probe.Tools.Known && !probe.Tools.OK {
						target.Protocol = "json"
					}
				}
			}
		}
		return target, nil
	}
	for _, step := range f.Steps {
		item := FrozenStep{DependsOn: step.DependsOn, InheritFrom: step.InheritFrom, ID: step.ID, FeatureID: step.FeatureID, OnFailure: step.OnFailure}
		if item.Primary, err = freeze(step, step.Primary); err != nil {
			return FrozenWorkflow{}, err
		}
		if step.Backup != nil {
			b, err := freeze(step, *step.Backup)
			if err != nil {
				return FrozenWorkflow{}, err
			}
			chat := []string{"chat", "json"} // the agent speaks both
			sameKind := b.Protocol == item.Primary.Protocol || step.FeatureID == agentFeature && slices.Contains(chat, b.Protocol) && slices.Contains(chat, item.Primary.Protocol)
			if !sameKind || b.Route.Unit != item.Primary.Route.Unit {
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
			if !v.Enabled {
				return FrozenWorkflow{}, fmt.Errorf("Skill %s 已停用", v.ID)
			}
			item.Skills = append(item.Skills, SkillRef{v.FeatureID, v.ID, v.Name, v.Version})
			if placeholder.MatchString(v.Prompt) {
				return FrozenWorkflow{}, fmt.Errorf("Skill %s 存在未绑定变量", v.ID)
			}
			prompts = append(prompts, v.Prompt)
		}
		if step.Prompt != "" {
			prompts = append(prompts, step.Prompt)
		}
		item.Prompt = strings.Join(prompts, "\n\n")
		if step.FeatureID == agentFeature {
			item.Tools = slices.Clone(p.Tools)
		}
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

// SelectedPlans follows the editor's legacy rule: missing selected means
// selected only if the feature has already been bound to a workflow.
// 本机模式没有剪辑网关（g 为 nil），也就没有流程配置，返回空。
func (g *Gateway) SelectedPlans(feature string) ([]string, error) {
	if g == nil {
		return nil, nil
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	d, err := readChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"))
	if err != nil {
		return nil, errors.New("无法读取流程")
	}
	set, err := d.editCatalog()
	if err != nil {
		return nil, errors.New("无法读取方案")
	}
	var ids []string
	for _, p := range set.Skills {
		if p.FeatureID == feature && p.Enabled && (p.Selected != nil && *p.Selected || p.Selected == nil && d.workflowIndex(feature, p.ID) >= 0) {
			ids = append(ids, p.ID)
		}
	}
	return ids, nil
}
