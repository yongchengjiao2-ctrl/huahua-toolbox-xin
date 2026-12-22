package cutgw

import (
	"errors"
	"math"
	"path/filepath"

	"huahua-toolbox/core-engine/internal/catalog"
)

type PriceSource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Unit    string `json:"unit"`
	Micros  int64  `json:"micros"`
	Enabled bool   `json:"enabled"`
}
type PriceScheme struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ServiceIDs []string `json:"serviceIds"`
	Enabled    bool     `json:"enabled"`
}

// PriceSources exposes route IDs (not upstream model names or credentials).
// Disabled routes remain selectable for draft simulation only.
func (g *Gateway) PriceSources(featureID string) ([]PriceSource, []PriceScheme, error) {
	if g == nil {
		return nil, nil, nil
	}
	routes := g.store.Routes()
	var models []PriceSource
	var schemes []PriceScheme
	for _, r := range routes {
		if catalog.CutFeatureID(defaultStr(r.Capability, defaultCap(r.Kind)), r.Mode) != featureID {
			continue
		}
		if math.IsNaN(r.Price) || r.Price < 0 || r.Price > 1000000 {
			return nil, nil, errors.New("模型单价超出范围")
		}
		models = append(models, PriceSource{r.ID, r.Name, r.Unit, r.priceMicros(), r.Enabled && !r.CredentialBlocked})
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	data, err := readChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"))
	if err != nil {
		return nil, nil, err
	}
	set, err := data.editCatalog()
	if err != nil {
		return nil, nil, err
	}
	for _, s := range set.all() {
		if s.FeatureID != featureID {
			continue
		}
		var ids []string
		bound := map[string]bool{}
		for _, id := range s.ServiceIDs {
			bound[id] = true
		}
		for _, flow := range data.Workflows {
			if flow.FeatureID == featureID && flow.PlanID != s.ID {
				continue
			}
			for _, step := range flow.Steps {
				if step.FeatureID != featureID || flow.FeatureID != featureID && step.SkillID != s.ID {
					continue
				}
				bound[step.Primary.RouteID] = true
				if step.Backup != nil {
					bound[step.Backup.RouteID] = true
				}
			}
		}
		for _, m := range models {
			if bound[m.ID] {
				ids = append(ids, m.ID)
			}
		}
		if len(ids) > 0 {
			schemes = append(schemes, PriceScheme{s.ID, s.Name, ids, s.Enabled})
		}
	}
	return models, schemes, nil
}
