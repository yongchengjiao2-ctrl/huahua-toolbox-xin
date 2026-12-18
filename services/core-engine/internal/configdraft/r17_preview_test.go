package configdraft

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"strings"
	"testing"
)

func TestR17PlanPreview(t *testing.T) {
	yes := true
	d := Document{
		Feature:  catalog.FeatureDraft{Feature: catalog.Feature{AppID: "cut", ID: "cut.copywrite", Name: "粗剪"}},
		Requires: Requirement{Schema: 1, MinVersion: "6.9.17"},
		Workflow: cutgw.FrozenWorkflow{Plan: cutgw.SkillRef{ID: "demo", Name: "编辑方案"}, SkillID: "demo", Selected: &yes, Summary: "公开介绍", Description: "公开介绍", Category: "访谈", Inputs: &catalog.PlanInputs{Script: "required"}, Pricing: &catalog.PlanPricing{Unit: "call", Basis: "input", Points: 1, Rounding: "exact"}, Steps: []cutgw.FrozenStep{{ID: "s", Prompt: "PRIVATE", Primary: cutgw.FrozenTarget{Route: cutgw.Route{ID: "PRIVATE"}}}}},
	}
	snapshot := func() Snapshot {
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		return Snapshot{string(b)}
	}
	old := snapshot()
	d.Workflow.Pricing.Points = 2
	d.Workflow.Pricing.Unit = "minute"
	after := snapshot()
	if old.Hash() == after.Hash() {
		t.Fatal("price change missing")
	}
	c := Client{Schema: 1, Version: "6.9.16"}
	if _, err := after.ClientView(c); err == nil {
		t.Fatal("old version accepted")
	}
	c.Version = "6.9.17"
	v, err := after.ClientView(c)
	b, _ := json.Marshal(v)
	if err != nil || strings.Contains(string(b), "PRIVATE") || v.Pricing.Points != 2 || v.SkillID != v.PlanID || v.Description != v.Summary || v.Inputs.Script != "required" || v.Selected == nil || !*v.Selected {
		t.Fatal("unsafe preview", err)
	}
	before, _ := old.Internal()
	if !strings.Contains(fields(before)["方案定价"], "call") || !strings.Contains(fields(d)["方案定价"], "minute") || before.Workflow.Pricing.Points != 1 {
		t.Fatal("diff")
	}
}
