package main

import (
	"os"
	"path/filepath"
	"testing"

	"huahua-toolbox/core-engine/internal/cutgw"
)

func TestSFXRoutes(t *testing.T) {
	dir := t.TempDir()
	st, err := cutgw.NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	g := cutgw.New(st, cutgw.RouteOptions{})
	defer g.Close()
	path := filepath.Join(dir, "config.json")
	const config = `{"providers":[{"name":"fixture","baseUrl":"https://ark.cn-beijing.volces.com/api/v3","apiKey":"fixture","services":{"sfx.text":"seed","sfx.video":"seed","sfx.separate":"seed"},"prices":{"sfx.text":1,"sfx.video":2,"sfx.separate":3}}]}`
	if err = os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err = loadMyAPI(g, path); err != nil {
		t.Fatal(err)
	}
	for i, mode := range []string{"text", "video", "separate"} {
		rt, key, err := st.Resolve(cutgw.KindSFX, "test.sfx."+mode)
		if err != nil || key != "fixture" || rt.Mode != mode || rt.Price != float64(i+1) || rt.Unit != cutgw.UnitMinute || rt.Capability != "sfx" || rt.Default != (i == 0) {
			t.Fatalf("route %s %v %v", mode, rt, err)
		}
	}
	for _, id := range []string{"", "seed", "wrong"} {
		if _, _, err := st.Resolve(cutgw.KindSFX, id); err == nil {
			t.Fatal("fallback", id)
		}
	}
}
