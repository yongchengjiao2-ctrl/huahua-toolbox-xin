package payment

import (
	"huahua-toolbox/core-engine/internal/membership"
	"testing"
)

func TestToolboxDirectProviders(t *testing.T) {
	dir := t.TempDir()
	e, err := membership.NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewToolboxGateway(dir, "server", e, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.ListProvidersAdmin()) != 2 || len(g.ListProvidersPublic()) != 2 {
		t.Fatal("wrong provider count")
	}
	for _, id := range []string{ProviderEpay, ProviderXunHuPay, ProviderZhiFuFM} {
		if _, ok := g.Provider(id); ok {
			t.Fatal(id)
		}
	}
}
