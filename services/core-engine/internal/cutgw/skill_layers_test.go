package cutgw

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSkillLayers(t *testing.T) {
	g := draftGateway(t)
	call := func(admin bool, path string, body any, want int) string {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "PUT"
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		g.editSkills(w, httptest.NewRequest(method, path, strings.NewReader(string(raw))), admin)
		if w.Code != want {
			t.Fatalf("got %d want %d: %.300s", w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	read := func() editSkillSet {
		t.Helper()
		var s editSkillSet
		if err := json.Unmarshal([]byte(call(true, "/", nil, 200)), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	save := func(rev int64, v editSkill, status int) {
		t.Helper()
		call(true, "/", map[string]any{"rev": rev, "skill": v}, status)
	}
	original := read()
	if len(original.Skills) != 18+5 || countAgents(original.Skills) != 5 || len(original.Rules) != 2 {
		t.Fatal("migration")
	}
	var defaults editSkillSet
	if err := json.Unmarshal(defaultEditSkills, &defaults); err != nil {
		t.Fatal(err)
	}
	var offline editSkillSet
	raw, err := os.ReadFile("../cut/edit_skills.json")
	if err != nil || json.Unmarshal(raw, &offline) != nil || len(offline.Skills) != 18 || len(offline.Rules) != 0 {
		t.Fatal("offline catalogue")
	}
	for i, v := range original.Skills[:18] {
		if offline.Skills[i].ID != v.ID || offline.Skills[i].Prompt != v.Prompt {
			t.Fatal("offline plan differs", v.ID)
		}
		steps, err := original.preview(v.ID)
		if err != nil || len(steps) != 3 || steps[0].Layer != "common" || steps[1].Layer != "software" || steps[2].Layer != "plan" || v.Prompt+steps[0].Prompt+steps[1].Prompt != defaults.Skills[i].Prompt {
			t.Fatal(v.ID)
		}
	}
	if draftRequest(g, "PUT", "/channels", draftJSON).Code != 200 {
		t.Fatal("channel")
	}
	if _, err := g.store.Upsert(Route{ID: "svc", Kind: KindChat, BaseURL: a6Base}); err != nil {
		t.Fatal(err)
	}
	rule := original.Rules[0]
	rule.Prompt = "private-marker {{语气}}"
	rule.Variables = map[string]string{"语气": "默认"}
	save(0, rule, 200)
	save(0, rule, 409)
	v := original.Skills[1]
	v.Name = "自定义教学"
	v.Prompt = "  本人方案 {{语气}}\n"
	v.Sort = 1
	v.ChannelID = "demo"
	v.ServiceIDs = []string{"svc"}
	v.Variables = map[string]string{"语气": "private-variable"}
	save(1, v, 200)
	after := read()
	got := after.Skills[0]
	if got.ID != v.ID || got.Prompt != v.Prompt || got.Sort != 1 || got.Name != v.Name || got.ChannelID != "demo" || got.ChannelName != "测试" || got.Version != 2 || after.Rules[0].Version != 2 || !reflect.DeepEqual(got.Variables, v.Variables) || !reflect.DeepEqual(got.Refs, v.Refs) || !reflect.DeepEqual(got.ServiceIDs, v.ServiceIDs) || !reflect.DeepEqual(original.Skills[0], after.Skills[1]) {
		t.Fatalf("round trip: %+v", got)
	}
	preview := call(true, "/?preview="+v.ID, nil, 200)
	if !strings.Contains(preview, "private-marker private-variable") || !strings.Contains(preview, "本人方案 private-variable") {
		t.Fatal("preview")
	}
	clone := got
	clone.ID = "copy"
	clone.Name = "副本"
	clone.Enabled = false
	after.Skills = append(after.Skills, clone)
	call(true, "/", after, 200)
	copied := read()
	if len(copied.Skills) != 19+5 || copied.Skills[1].Version != 1 || copied.Skills[1].ID != "copy" || !reflect.DeepEqual(copied.Skills[0], got) || !reflect.DeepEqual(copied.Rules, after.Rules) {
		t.Fatal("bulk editor dropped fields")
	}
	self := copied.Rules[0]
	self.Refs = []string{self.ID}
	save(3, self, 400)
	other := self
	other.ID = "other"
	other.Refs = []string{self.ID}
	save(3, other, 200)
	self.Refs = []string{other.ID}
	save(4, self, 400)
	self.Refs = []string{"missing"}
	save(4, self, 400)
	self.Layer = "plan"
	self.Refs = nil
	save(4, self, 400)
	if read().Rev != 4 {
		t.Fatal("failed edits persisted")
	}
	pub := call(false, "/?preview="+v.ID, nil, 200)
	for _, key := range []string{"private-marker", "private-variable", draftRule, "rule.cut", "serviceIds", "variables", "refs", "rules", "副本", "steps"} {
		if strings.Contains(pub, key) {
			t.Fatal("leaked " + key)
		}
	}
	if !strings.Contains(pub, "本人方案") {
		t.Fatal("public plan missing")
	}
	refs, err := g.ResourceSkills()
	if err != nil || len(refs) != 19+5 {
		t.Fatal("internal rules in resource list")
	}
}
