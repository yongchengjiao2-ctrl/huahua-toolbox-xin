package membership

import (
	"testing"
	"time"
)

func TestHH08Snapshot(t *testing.T) {
	dir := t.TempDir()
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	contact := "test@example.invalid"
	if _, err = e.UpdateCatalogConfig(CatalogUpdateInput{ManualEnabled: &enabled}, "staff"); err == nil {
		t.Fatal("missing contact")
	}
	if _, err = e.CreateRechargeOrder("u", "pack_30", "manual"); err == nil {
		t.Fatal("manual on by default")
	}
	pack := e.products["pack_30"]
	pack.DurationDays = 7
	pack.Points, pack.BonusPoints, pack.AmountFen = 50, 6, 1234
	sub := e.products["sub_pro_m"]
	sub.DurationDays = 17
	input := CatalogUpdateInput{AdminContact: &contact, ManualEnabled: &enabled, Products: []TopupProduct{pack, sub}}
	if _, err = e.UpdateCatalogConfig(input, "staff"); err != nil {
		t.Fatal(err)
	}
	o, err := e.CreateRechargeOrder("u", pack.ID, "local_sandbox")
	if err != nil || o.PayCodeURL != "" || o.AdminContact != contact {
		t.Fatal(o, err)
	}
	subOrder, err := e.CreateRechargeOrder("u", sub.ID, "local_sandbox")
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, orders := e.GetState("u")
	for _, row := range orders {
		row.ProductSnapshot.DurationDays = 999
		row.AmountFen = 1
	}
	input.Products[0].AmountFen = 4321
	input.Products[1].DurationDays = -1
	enabled = false
	if _, err = e.UpdateCatalogConfig(input, "staff"); err == nil || !e.CatalogSettingsSnapshot().ManualEnabled || e.products[pack.ID] != pack {
		t.Fatal("partial update")
	}
	input.Products[1].DurationDays = 90
	input.Products[0].DurationDays = 0
	input.Products[0].Enabled = false
	contact = "new@example.invalid"
	if _, err = e.UpdateCatalogConfig(input, "staff"); err != nil {
		t.Fatal(err)
	}
	e, err = NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.CreateRechargeOrder("u", sub.ID, "manual"); err == nil {
		t.Fatal("disabled method")
	}
	if _, err = e.CreateRechargeOrder("u", pack.ID, "local_sandbox"); err == nil {
		t.Fatal("disabled pack")
	}
	for _, p := range e.Products() {
		if p.ID == pack.ID {
			t.Fatal("disabled product visible")
		}
	}
	if e.GetCatalogConfig().Settings.AdminContact != contact {
		t.Fatal("contact not persisted")
	}
	got, ok := e.GetOrder(o.ID)
	if !ok || got.AdminContact != "test@example.invalid" || *got.ProductSnapshot != pack || got.AmountFen != 1234 || got.GrantMicros != 56*MicrocreditScale || got.GiftMicros != 6*MicrocreditScale {
		t.Fatalf("%+v", got)
	}
	now := time.Now()
	e.now = func() time.Time { return now }
	for _, order := range []*RechargeOrder{o, subOrder} {
		_, u, err := e.ConfirmPaymentCallback(order.ID, order.ID)
		if err != nil {
			t.Fatal(err)
		}
		lot := u.Lots[len(u.Lots)-1]
		if lot.ExpiresAt == nil || !lot.ExpiresAt.Equal(now.Add(time.Duration(order.ProductSnapshot.DurationDays)*24*time.Hour)) {
			t.Fatalf("expiry %+v", lot)
		}
	}
}
