package cutgw

import (
	"slices"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestSkillToolGrant(t *testing.T) {
	v := editSkill{FeatureID: agentFeature, skillMetadata: skillMetadata{Layer: layerPlan}, Tools: []string{"set_captions", "get_project"}}
	if err := v.validGrant(); err != nil || !slices.Equal(v.Tools, []string{"get_project", "set_captions", "submit_plan"}) {
		t.Fatalf("%v %v", v.Tools, err)
	}
	v.Tools = []string{"get_project", "approve_plan"}
	if err := v.validGrant(); err == nil || !strings.Contains(err.Error(), "approve_plan") {
		t.Fatalf("unknown tool saved: %v", err)
	}
	v = editSkill{FeatureID: roughFeature, skillMetadata: skillMetadata{Layer: layerPlan}, Tools: []string{"get_project"}}
	if v.validGrant() == nil {
		t.Fatal("tools accepted on another feature")
	}
}

// The prompt can ask for anything. Only the frozen whitelist decides.
func TestFrozenToolsLimitActions(t *testing.T) {
	in := cutjob.Input{Script: "删掉第一段", Clips: []cutjob.Clip{{ID: "a", Kind: "video", Duration: 9000000}}}
	del := `{"actions":[{"kind":"delete","clipId":"a"}]}`
	if _, err := agentEdit(del, "edit_timeline", in, "", ""); err != nil {
		t.Fatalf("legacy Skill lost an action: %v", err)
	}
	if _, err := agentEdit(del, "edit_timeline", in, "", "", "get_project", "set_captions"); err != ErrAgentTools {
		t.Fatalf("delete outside whitelist: %v", err)
	}
	if _, err := agentEdit(`{"clipId":"a","toUs":4000000}`, "trim_clip", in, "", "", "get_project"); err != ErrAgentTools {
		t.Fatalf("trim outside whitelist: %v", err)
	}
	step := FrozenStep{FeatureID: agentFeature, Tools: []string{"set_captions"}}
	body := string(frozenChat(step, FrozenTarget{Protocol: "chat"}, in, nil))
	if !strings.Contains(body, `"enum":["subtitle","caption"]`) {
		t.Fatal("schema offers other actions: " + body)
	}
	if (FrozenStep{FeatureID: "cut.vision", Tools: []string{"export"}}).AgentTools() != nil {
		t.Fatal("tools leaked to another feature")
	}
}
