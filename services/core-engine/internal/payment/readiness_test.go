package payment

import (
	"huahua-toolbox/core-engine/internal/membership"
	"testing"
)

func TestHH08MerchantReadiness(t *testing.T) {
	dir := t.TempDir()
	e, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewToolboxGateway(dir, "server", e, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range []*ProviderConfigRecord{nil, {ProviderID: ProviderAlipay, Version: 1, Enabled: true, ConfigCipher: "invalid"}} {
		if rec != nil {
			g.state.Configs = append(g.state.Configs, rec)
		}
		for _, p := range g.ListProvidersPublic() {
			if p.Enabled || p.Configured {
				t.Fatal("invalid merchant shown as ready")
			}
			if _, err := g.CreateOrder(t.Context(), "u", "pack_30", p.ID, "https://example.invalid"); err == nil {
				t.Fatal("unexpected checkout")
			}
		}
		if u, _, _, _ := e.ExistingState("u"); u != nil {
			t.Fatal("order created before validation")
		}
	}
}
