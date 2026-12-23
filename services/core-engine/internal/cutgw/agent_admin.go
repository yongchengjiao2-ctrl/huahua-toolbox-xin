package cutgw

import (
	"path/filepath"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
)

// AgentDraft is the operator's working copy of one cut.agent Skill together
// with the model it is bound to. Prompt and credentials stay in the gateway.
type AgentDraft struct {
	ID      string               `json:"id"`
	Name    string               `json:"name"`
	Summary string               `json:"summary"`
	Version int64                `json:"version"`
	Sort    int                  `json:"sort"`
	Enabled bool                 `json:"enabled"`
	Preset  bool                 `json:"preset"`
	Tools   []string             `json:"tools"`
	Legacy  bool                 `json:"legacyTools"`
	License string               `json:"license,omitempty"`
	Source  *skillSource         `json:"source,omitempty"`
	Pricing *catalog.PlanPricing `json:"pricing,omitempty"`
	// Suggested fills the form of a preset which has no price yet.
	Suggested *catalog.PlanPricing `json:"suggested,omitempty"`
	Bound     bool                 `json:"bound"`
	Model     string               `json:"model,omitempty"`
	Label     string               `json:"modelName,omitempty"`
	Channel   string               `json:"channel,omitempty"`
	Points    float64              `json:"servicePoints,omitempty"`
	Priced    bool                 `json:"costKnown"`
}

// NewPresets names the built-in Skills an upgraded installation can add.
func (g *Gateway) NewPresets() ([]string, error) {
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
	names := []string{}
	for _, v := range set.newPresets() {
		names = append(names, v.Name)
	}
	return names, nil
}

func (g *Gateway) AgentDrafts() ([]AgentDraft, error) {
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
	presets, err := agentPresets()
	if err != nil {
		return nil, err
	}
	routes := g.store.Routes()
	out := []AgentDraft{}
	for _, v := range set.Skills {
		if v.FeatureID != agentFeature {
			continue
		}
		item := AgentDraft{
			ID: v.ID, Name: v.Name, Summary: v.Summary, Version: v.Version, Sort: v.Sort, Enabled: v.Enabled,
			Preset: slices.ContainsFunc(presets, func(p editSkill) bool { return p.ID == v.ID }),
			Tools:  FrozenStep{FeatureID: agentFeature, Tools: v.Tools}.AgentTools(), Legacy: len(v.Tools) == 0,
			License: v.License, Source: v.Source, Pricing: v.Pricing, Suggested: agentPrice(v.ID),
		}
		if n := d.workflowIndex(agentFeature, v.ID); n >= 0 {
			for _, step := range d.Workflows[n].activeSteps() {
				if step.FeatureID != agentFeature {
					continue
				}
				item.Bound, item.Model = true, step.Primary.Model
				for _, r := range routes {
					if r.ID == step.Primary.RouteID {
						item.Points = r.Price
						item.Channel = r.ChannelID
						_, item.Priced = d.costRate(r.ChannelID, r.Model)
					}
				}
				for _, c := range d.Items {
					if c.ID == item.Channel {
						item.Channel = c.Name
						for _, m := range c.Models {
							if m.ID == item.Model {
								item.Label = m.DisplayName
							}
						}
						break
					}
				}
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// SimulatedSupplier marks attempts of the development stub.
func SimulatedSupplier(url string) bool {
	return strings.EqualFold(strings.TrimRight(url, "/"), mockURL)
}

// costRate is the supplier price the operator entered, in millionths of CNY
// per unit. It is never derived from the points charged to users.
func (d channelFile) costRate(channel, model string) (int64, bool) {
	for _, c := range d.Items {
		if c.ID != channel {
			continue
		}
		for _, m := range c.Models {
			if m.ID == model && m.CostMicros != nil {
				return *m.CostMicros, true
			}
		}
	}
	return 0, false
}

// AttemptCosts returns the provider cost of one stored attempt in millionths
// of CNY. A reconciled bill wins over the estimate. ok is false when no cost
// price has been entered: the caller must report that, never zero.
func (g *Gateway) AttemptCosts() (func(task string, a catalog.Attempt) (micros int64, ok bool), error) {
	g.reportMu.Lock()
	bills, err := readMoney(filepath.Join(filepath.Dir(g.store.path), "reconciled.jsonl"))
	g.reportMu.Unlock()
	if err != nil {
		return nil, err
	}
	channelMu.Lock()
	d, err := readChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"))
	channelMu.Unlock()
	if err != nil {
		return nil, err
	}
	return func(task string, a catalog.Attempt) (int64, bool) {
		if bill, ok := bills[catalog.AttemptReceipt(task, a.Number)]; ok {
			return bill.Cost * 10000, true
		}
		if a.HTTP >= 400 {
			return 0, true // refused by the provider, nothing was produced
		}
		rate, ok := d.costRate(a.Channel, a.Model)
		if !ok {
			return 0, false
		}
		switch a.Unit {
		case "", UnitCall:
			if a.Unit == "" && a.Feature != agentFeature {
				return 0, false
			}
			return rate, true
		case UnitImage:
			return rate * int64(a.Images), true
		}
		// Minutes and thousands of characters were quoted in millionths.
		return int64(float64(rate) * float64(a.Quantity) / 1e6), a.Quantity > 0
	}, nil
}
