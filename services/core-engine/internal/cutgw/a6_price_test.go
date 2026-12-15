package cutgw

import (
	"math"
	"testing"
)

func TestA6Price(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	r := Route{ID: "public", Kind: KindChat, Model: "private", Provider: "a6", Price: 999, Enabled: true, Default: true}
	for _, tc := range []struct{ base, mult, want float64 }{
		{0.0000005, 1, 0.000001}, {50000, 2, 100000}, {0.1234564, 1, 0.123456}, {0.1234565, 1, 0.123457}, {1.25, 1.5, 1.875},
	} {
		r.BasePrice, r.Multiplier = tc.base, tc.mult
		got, err := s.Upsert(r)
		if err != nil || got.Price != tc.want || got.BaseURL != "https://a6api.vip/v1" || got.HasKey {
			t.Fatalf("%+v got %+v, %v", tc, got, err)
		}
	}
	for _, pair := range [][2]float64{{0, 1}, {1, 0}, {-1, -1}, {math.NaN(), 1}, {1, math.NaN()}, {math.Inf(1), 1}, {1, math.Inf(1)}, {math.MaxFloat64, 2}, {0.00000049, 1}, {100000.0000005, 1}} {
		r.BasePrice, r.Multiplier = pair[0], pair[1]
		if _, err := s.Upsert(r); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
	reloaded, err := NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []*Store{s, reloaded} {
		got, _, err := store.Resolve(KindChat, "public")
		if err != nil || got.Provider != "a6" || got.BasePrice != 1.25 || got.Multiplier != 1.5 || got.priceMicros() != 1875000 {
			t.Fatalf("wrong persisted price %+v %v", got, err)
		}
	}
}

func TestA6RouteIsolation(t *testing.T) {
	s, err := NewStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	legacy := Route{ID: "legacy", Kind: KindChat, BaseURL: "https://example.test", Model: "public", Enabled: true, Price: 4}
	if _, err := s.Upsert(legacy); err != nil {
		t.Fatal(err)
	}
	r := Route{ID: "public", Kind: KindChat, BaseURL: "https://example.test", Provider: "a6", BasePrice: 2, Multiplier: 3, Model: "private", Enabled: true, Default: true, APIKey: "fixture"}
	got, err := s.Upsert(r)
	if err != nil || got.BaseURL != "https://a6api.vip/v1" {
		t.Fatalf("endpoint %q %v", got.BaseURL, err)
	}
	legacy.ID, r.ID = r.ID, legacy.ID
	for _, change := range []Route{legacy, r} {
		if _, err := s.Upsert(change); err == nil {
			t.Error("accepted provider change")
		}
	}
	for _, model := range []string{"public", ""} {
		rt, key, err := s.Resolve(KindChat, model)
		if err != nil || rt.ID != "public" || key != "fixture" || rt.Price != 6 {
			t.Errorf("resolve %q: %+v %v", model, rt, err)
		}
	}
	if _, _, err := s.Resolve(KindChat, "private"); err == nil {
		t.Error("accepted upstream model alias")
	}
}
