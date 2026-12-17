package cutgw

import "path/filepath"

// ResourceSkill is a reference only. Script prompts and connection settings stay in the gateway.
type ResourceSkill struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Category  string `json:"category"`
	SoundMode string `json:"soundMode"`
}

func (g *Gateway) ResourceSkills() ([]ResourceSkill, error) {
	if g == nil {
		return nil, nil
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	data, err := readChannels(filepath.Join(filepath.Dir(g.store.path), "channels.json"))
	if err != nil {
		return nil, err
	}
	set, err := data.editCatalog()
	if err != nil {
		return nil, err
	}
	var out []ResourceSkill
	for _, s := range set.Skills {
		out = append(out, ResourceSkill{s.ID, s.Name, s.Enabled, s.Category, s.SoundMode})
	}
	return out, nil
}
