package cutgw

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestAgentPresetsKeepProvenance(t *testing.T) {
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	read := func(name string) []byte {
		b, err := agentSkillFiles.ReadFile("agentskills/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	original := read("DefaultEditingSkills.json")
	notes := string(read("UPSTREAM.md"))
	if hash(original) != "163951005e5e731acf6b1decd89e5f2069bcaebd1a5f9436273d7989f175501b" || !strings.Contains(notes, hash(original)) {
		t.Fatal("original catalogue was modified")
	}
	var catalog struct {
		Revision, LicenseSha256 string
		Skills                  []struct{ Upstream, Title, Sha256 string }
	}
	if err := json.Unmarshal(original, &catalog); err != nil {
		t.Fatal(err)
	}
	if hash(read("LICENSE-video-editing-skills")) != catalog.LicenseSha256 {
		t.Fatal("license differs from upstream")
	}
	if texts := AgentLicenses(); !strings.Contains(texts["LICENSE-AIYOUMOVIE"], "Wonder Assembly LLC") || !strings.Contains(texts["LICENSE-video-editing-skills"], "zaddy99999") {
		t.Fatal("copyright notices missing")
	}
	presets, err := agentPresets()
	if err != nil || len(presets) != 5 || len(catalog.Skills) != 4 {
		t.Fatal(len(presets), err)
	}
	for i, p := range presets {
		if p.ID == filmSkill { // written for this editor, nothing upstream
			if p.License != "" || p.Source != nil {
				t.Error("成片 Skill 不是改写来的")
			}
			checkPreset(t, p)
			continue
		}
		up := catalog.Skills[i]
		if p.ID != "agent-"+up.Upstream || p.Name != up.Title || p.License != "MIT" || p.Source == nil || p.Source.SHA256 != up.Sha256 || p.Source.Revision != catalog.Revision || !strings.Contains(notes, up.Sha256) {
			t.Errorf("provenance of %s", p.ID)
		}
		vendored, err := os.ReadFile("../cut/skillpack/huahua-cut/modules/" + up.Upstream + "/SKILL.md")
		if err != nil || hash(vendored) != up.Sha256 {
			t.Errorf("upstream copy of %s: %v", up.Upstream, err)
		}
		checkPreset(t, p)
	}
}

func checkPreset(t *testing.T, p editSkill) {
	t.Helper()
	if !slices.Equal(p.Tools, cutjob.EffectiveTools(p.Tools)) {
		t.Errorf("%s: saving would reorder tools and look like an edit", p.ID)
	}
	if err := p.validGrant(); err != nil || len(p.Tools) == 0 || placeholder.MatchString(p.Prompt) {
		t.Errorf("%s: %v", p.ID, err)
	}
	// Every tool named in the text must exist and be granted.
	for j, word := range strings.Split(p.Prompt, "`") {
		if j%2 == 1 && !slices.Contains(p.Tools, word) {
			t.Errorf("%s mentions %s without the grant", p.ID, word)
		}
	}
	if len(cutjob.UnknownTools(p.Tools)) != 0 {
		t.Errorf("%s has unknown tools", p.ID)
	}
	if len([]rune(p.Prompt)) > 8000 {
		t.Errorf("%s 正文太长", p.ID)
	}
}

func TestAgentPresetsSeedOnce(t *testing.T) {
	set, err := (channelFile{}).editCatalog()
	if err != nil || countAgents(set.Skills) != 5 {
		t.Fatal(err)
	}
	// An existing installation receives them next to its own Skills.
	own := editSkill{ID: "agent-captions", FeatureID: agentFeature, skillMetadata: skillMetadata{Layer: layerPlan}, Name: "自己的字幕", Prompt: "x"}
	draft := &editSkillSet{Rev: 7, Rules: []editSkill{}, Skills: []editSkill{own}}
	set, err = (channelFile{SkillDraft: draft}).editCatalog()
	if err != nil || countAgents(set.Skills) != 5 || set.Skills[0].Name != "自己的字幕" {
		t.Fatalf("%v %v", err, set.Skills)
	}
	// Deleted presets stay deleted.
	set.Skills = set.Skills[:1]
	again, err := (channelFile{SkillDraft: set}).editCatalog()
	if err != nil || len(again.Skills) != 1 {
		t.Fatal("deleted preset came back")
	}
}

// 从只有 4 个的旧版升级：先提示，点了才补上；改过、删掉的都不动。
func TestAgentPresetsUpgrade(t *testing.T) {
	set, err := (channelFile{}).editCatalog()
	if err != nil {
		t.Fatal(err)
	}
	set.AgentSeed = 1
	set.Skills = slices.DeleteFunc(set.Skills, func(v editSkill) bool { return v.ID == filmSkill || v.ID == "agent-render-qc" })
	i := slices.IndexFunc(set.Skills, func(v editSkill) bool { return v.ID == "agent-captions" })
	set.Skills[i].Prompt = "站长改过的正文"
	n := len(set.Skills)
	old, err := (channelFile{SkillDraft: set}).editCatalog()
	if err != nil || len(old.Skills) != n || len(old.newPresets()) != 1 || old.newPresets()[0].ID != filmSkill {
		t.Fatal("升级后自己变了，或没有提示", err)
	}
	var next editSkillSet
	if err := next.addPresets(old); err != nil || len(next.Skills) != n+1 || next.Skills[i].Prompt != "站长改过的正文" || slices.ContainsFunc(next.Skills, func(v editSkill) bool { return v.ID == "agent-render-qc" }) {
		t.Fatal(err, len(next.Skills))
	}
	if len(next.newPresets()) != 0 || new(editSkillSet).addPresets(&next) == nil {
		t.Fatal("补过还在提示")
	}
	next.Skills = next.Skills[:n] // 补上以后又删掉
	if again, err := (channelFile{SkillDraft: &next}).editCatalog(); err != nil || len(again.Skills) != n || len(again.newPresets()) != 0 {
		t.Fatal("删掉的又回来了")
	}
}
