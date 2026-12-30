package yingce

import (
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
)

func catalogByKey(t *testing.T, cat []CanvasCatalogModel, key string) CanvasCatalogModel {
	t.Helper()
	m, ok := findCatalogModel(cat, key)
	if !ok {
		t.Fatalf("catalog missing %s", key)
	}
	return m
}

func defaultsOf(cat []CanvasCatalogModel) map[string]int {
	n := map[string]int{}
	for _, m := range cat {
		if m.IsDefault {
			n[m.Capability]++
		}
	}
	return n
}

func TestHC07CanvasCatalogListingDefaultsAndPrice(t *testing.T) {
	dir := t.TempDir()
	ps, err := NewPricingStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	cat := BuildCanvasModelCatalog(ps, nil, nil)
	if len(cat) == 0 {
		t.Fatal("empty catalog")
	}
	// 四种能力各有且只有一个默认模型
	for _, c := range CanvasCapabilities {
		if defaultsOf(cat)[c] != 1 {
			t.Fatalf("capability %s should have exactly one default: %+v", c, defaultsOf(cat))
		}
	}
	// 售价取价格规则：Seedance 2.0 规则是 15 分，内置兜底是 5 分
	sd := catalogByKey(t, cat, "doubao-seedance-2.0")
	if sd.BasePoints != 15 || sd.PriceSource != "pricing_rule" || sd.BillingMode != "fixed_request" || sd.PriceUnit != CanvasPerCall || sd.UnitPriceMicrocredits != 15*membership.MicrocreditScale {
		t.Fatalf("seedance price not from pricing rule: %+v", sd)
	}
	// 文本始终按次计价，不再以输出 token 翻倍。
	gpt := catalogByKey(t, cat, "gpt-4.1")
	if gpt.BillingMode != "fixed_request" || gpt.PriceUnit != CanvasPerCall || gpt.OutputTokenPriceMicrocredits != 0 || gpt.InputTokenPriceMicrocredits != 0 || gpt.UnitPriceMicrocredits != int64(gpt.BasePoints*float64(membership.MicrocreditScale)) {
		t.Fatalf("text billing wrong: %+v", gpt)
	}
	// 内置兜底里没有价格规则的模型沿用来源价
	if ds := catalogByKey(t, cat, "deepseek-v3"); ds.PriceSource != "source_default" || ds.BasePoints != 1 || ds.Source != "builtin" {
		t.Fatalf("builtin model wrong: %+v", ds)
	}

	// 指定视频默认模型
	if err := ps.SetCanvasDefaultModel(cat, "video", "kling-v2-master", "root"); err != nil {
		t.Fatal(err)
	}
	cat = BuildCanvasModelCatalog(ps, nil, nil)
	if k := catalogByKey(t, cat, "kling-v2-master"); !k.IsDefault || !k.DefaultPinned {
		t.Fatalf("pinned default not applied: %+v", k)
	}
	if CanvasDefaultModelMap(cat)["video"] != "kling-v2-master" {
		t.Fatalf("default map wrong: %v", CanvasDefaultModelMap(cat))
	}
	// 能力不对、能力不存在、模型不存在都要拒绝
	if err := ps.SetCanvasDefaultModel(cat, "image", "kling-v2-master", "root"); err == nil {
		t.Fatal("expected capability mismatch error")
	}
	if err := ps.SetCanvasDefaultModel(cat, "3d", "kling-v2-master", "root"); err == nil {
		t.Fatal("expected unknown capability error")
	}
	if err := ps.SetCanvasDefaultModel(cat, "video", "no-such-model", "root"); err != ErrCanvasModelNotFound {
		t.Fatalf("expected not found, got %v", err)
	}

	// 下架默认模型：同步列表里没有它，默认回到自动且仍唯一
	if err := ps.SetCanvasModelListed(cat, "kling-v2-master", false, "root"); err != nil {
		t.Fatal(err)
	}
	cat = BuildCanvasModelCatalog(ps, nil, nil)
	if k := catalogByKey(t, cat, "kling-v2-master"); k.Listed || k.IsDefault {
		t.Fatalf("delisted model still listed/default: %+v", k)
	}
	if defaultsOf(cat)["video"] != 1 || CanvasDefaultModelMap(cat)["video"] == "kling-v2-master" {
		t.Fatalf("video default not recomputed: %v", CanvasDefaultModelMap(cat))
	}
	if ps.GetConfig().CanvasDefaultModels["video"] != "" {
		t.Fatal("pinned default should be cleared when delisted")
	}
	for _, m := range CanvasSyncedModels(cat) {
		if m["modelKey"] == "kling-v2-master" {
			t.Fatal("delisted model must not be synced")
		}
		if _, ok := m["isDefault"]; !ok {
			t.Fatalf("synced model missing isDefault: %v", m)
		}
	}
	// 已下架的模型不能设为默认
	if err := ps.SetCanvasDefaultModel(cat, "video", "kling-v2-master", "root"); err == nil || !strings.Contains(err.Error(), "已下架") {
		t.Fatalf("expected delisted error, got %v", err)
	}

	// 改价：有规则改规则，没规则新建
	if err := ps.SetCanvasModelPrice(cat, "doubao-seedance-2.0", 20, "root"); err != nil {
		t.Fatal(err)
	}
	if err := ps.SetCanvasModelPrice(cat, "deepseek-v3", 1.5, "root"); err != nil {
		t.Fatal(err)
	}
	if err := ps.SetCanvasModelPrice(cat, "deepseek-v3", -1, "root"); err == nil {
		t.Fatal("expected negative price error")
	}

	// 重新加载后设置仍在；恢复默认售价也保留上下架
	reloaded, err := NewPricingStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cat = BuildCanvasModelCatalog(reloaded, nil, nil)
	if catalogByKey(t, cat, "kling-v2-master").Listed {
		t.Fatal("delisting not persisted")
	}
	if m := catalogByKey(t, cat, "doubao-seedance-2.0"); m.BasePoints != 20 {
		t.Fatalf("price not persisted: %+v", m)
	}
	if m := catalogByKey(t, cat, "deepseek-v3"); m.BasePoints != 1.5 || m.PriceSource != "pricing_rule" {
		t.Fatalf("new rule not persisted: %+v", m)
	}
	if _, err := reloaded.UpdateConfig(UpdatePricingInput{ResetDefaults: true}, "root"); err != nil {
		t.Fatal(err)
	}
	if catalogByKey(t, BuildCanvasModelCatalog(reloaded, nil, nil), "kling-v2-master").Listed {
		t.Fatal("reset defaults should keep canvas delisting")
	}

	// 重新上架
	if err := reloaded.SetCanvasModelListed(cat, "kling-v2-master", true, "root"); err != nil {
		t.Fatal(err)
	}
	if !catalogByKey(t, BuildCanvasModelCatalog(reloaded, nil, nil), "kling-v2-master").Listed {
		t.Fatal("relist failed")
	}
}

func TestHC07CanvasCatalogAllDelistedHasNoDefault(t *testing.T) {
	ps, err := NewPricingStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cat := BuildCanvasModelCatalog(ps, nil, nil)
	for _, m := range cat {
		if m.Capability == "audio" {
			if err := ps.SetCanvasModelListed(cat, m.ModelKey, false, "root"); err != nil {
				t.Fatal(err)
			}
		}
	}
	cat = BuildCanvasModelCatalog(ps, nil, nil)
	if _, ok := CanvasDefaultModelMap(cat)["audio"]; ok {
		t.Fatal("no listed audio model → no audio default")
	}
	for _, m := range CanvasSyncedModels(cat) {
		if m["capability"] == "audio" {
			t.Fatal("delisted audio synced")
		}
	}
}
