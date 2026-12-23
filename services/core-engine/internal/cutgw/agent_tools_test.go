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

// Cover images and stem separation can be drafted but never released. The
// console learns that while saving, and existing drafts stay intact.
func TestUnpublishableFeatureNotice(t *testing.T) {
	e := newEnv(t)
	save := func(rev int, id, feature string) string {
		return string(e.admin("PUT", "/admin/edit-skills?draft=1", map[string]any{"rev": rev, "skill": map[string]any{"id": id, "featureId": feature, "name": id, "prompt": "x", "category": "自由", "enabled": true}}, 200))
	}
	for i, feature := range []string{"cut.cover", "cut.sfx.separate"} {
		id := []string{"cover-a", "stems-a"}[i]
		if out := save(i, id, feature); !strings.Contains(out, "暂不支持发布") || !strings.Contains(out, id) {
			t.Fatal(out)
		}
		if out := string(e.admin("GET", "/admin/edit-skills?check="+id, nil, 200)); !strings.Contains(out, "暂不支持发布") {
			t.Fatal(out)
		}
	}
	if out := save(2, "title-a", "cut.title"); strings.Contains(out, "暂不支持发布") || !strings.Contains(out, "还没发布，剪辑端仍是旧版") {
		t.Fatal(out)
	}
}

func TestSkillCheckFindsProblems(t *testing.T) {
	e := newEnv(t)
	e.admin("PUT", "/admin/edit-skills?draft=1", map[string]any{"rev": 0, "skill": map[string]any{"id": "broken", "featureId": "cut.agent", "name": "broken", "category": "自由", "enabled": true,
		"prompt": "{{语气}} 用 export 导出", "variables": map[string]string{"没用到": "x"}, "tools": []string{"get_project"}}}, 200)
	out := string(e.admin("GET", "/admin/edit-skills?check=broken", nil, 200))
	for _, want := range []string{"没有填值：语气", "执行时用不了：导出成片", "还没有选模型"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "识别台词") {
		t.Error("没有勾选读取逐字稿，不该提示识别服务", out)
	}
	if out := string(e.admin("GET", "/admin/edit-skills?check=agent-captions", nil, 200)); !strings.Contains(out, "本机识别，免费") {
		t.Error("字幕制作没有提示识别服务", out)
	}
	e.admin("GET", "/admin/edit-skills?check=nothing", nil, 404)
}
