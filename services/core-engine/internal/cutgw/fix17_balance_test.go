package cutgw

import (
	"huahua-toolbox/core-engine/internal/membership"
	"testing"
)

func TestFix17BalanceReadOnly(t *testing.T) {
	e, err := membership.NewEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pts := int64(100)
	if _, err = e.UpdateCatalogConfig(membership.CatalogUpdateInput{WelcomePoints: &pts}, "fixture"); err != nil {
		t.Fatal(err)
	}
	b := MembershipBilling{E: e}
	if _, err = b.Balance("fresh"); err == nil {
		t.Fatal("invented zero")
	}
	if u, _, _, _ := e.ExistingState("fresh"); u != nil {
		t.Fatal("wallet created by read")
	}
	e.EnsureUserAccount("fresh", "Alice")
	if n, err := b.Balance("fresh"); err != nil || n != 100000000 {
		t.Fatal(n, err)
	}
	pts = 0
	if _, err = e.UpdateCatalogConfig(membership.CatalogUpdateInput{WelcomePoints: &pts}, "fixture"); err != nil {
		t.Fatal(err)
	}
	e.EnsureUserAccount("zero", "Bob")
	if n, err := b.Balance("zero"); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
