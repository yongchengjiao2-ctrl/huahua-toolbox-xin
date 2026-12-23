package cutgw

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestR17PlanDraft(t *testing.T) {
	e := newEnv(t)
	const path = "/admin/edit-skills"
	read := func() editSkillSet {
		var s editSkillSet
		if json.Unmarshal(e.admin("GET", path, nil, 200), &s) != nil {
			t.Fatal("catalog")
		}
		return s
	}
	legacy := string(e.admin("GET", "/edit-skills", nil, 200))
	s := read()
	first := s.Skills[0]
	orig := first
	yes, no := true, false
	first.Category = "访谈"
	first.Name = "访谈精简"
	first.Description = "去除重复的提问"
	first.Selected = &yes
	first.Sort = 9
	first.Inputs = &catalog.PlanInputs{Script: "required", Suggestion: "optional", Duration: "hidden", Voice: "optional", Sound: "optional", Subtitle: "required"}
	first.Pricing = &catalog.PlanPricing{Unit: "minute", Basis: "output", Points: 5, Rounding: "exact"}
	save := func(v editSkill, want int) {
		t.Helper()
		e.admin("PUT", path+"?draft=1", map[string]any{"rev": s.Rev, "skill": v, "categories": s.Categories}, want)
		s = read()
	}
	s.Categories = map[string][]string{roughFeature: {"访谈", "其他"}}
	save(first, 200)
	p := s.Skills[0]
	if p.Summary != first.Description || p.Description != first.Description || p.Name != first.Name || p.Version != orig.Version+1 || p.Sort != 9 || p.Inputs == nil || *p.Inputs != *first.Inputs || p.Pricing == nil || *p.Pricing != *first.Pricing || p.Selected == nil || !*p.Selected {
		t.Fatal("roundtrip")
	}
	clone := p
	clone.ID = "copy-test"
	clone.Sort = 9999 // after the presets
	clone.Name = "复制"
	clone.Category = "其他"
	save(clone, 200)
	if s.Skills[len(s.Skills)-1].SkillID != clone.ID {
		t.Fatal("copy")
	}
	s.Categories[roughFeature] = []string{"其他"}
	save(first, 400)
	first = p
	first.Category = "问答"
	s.Categories[roughFeature] = []string{"其他", "问答"}
	save(first, 200)
	if !slices.Equal(s.Categories[roughFeature], []string{"其他", "问答"}) {
		t.Fatal("category order")
	}
	s.Skills = s.Skills[:len(s.Skills)-1]
	s.Categories[roughFeature] = []string{"问答"}
	e.admin("PUT", path+"?draft=1", s, 200)
	s = read()
	if len(s.Skills) != 18+5 || // 18 rough-cut plans and 5 Agent presets
		s.Skills[0].Category != "问答" {
		t.Fatal("delete")
	}
	bad := first
	bad.Pricing = &catalog.PlanPricing{Unit: "free", Points: 1, Basis: "input", Rounding: "exact"}
	save(bad, 400)
	bad = first
	bad.Inputs = &catalog.PlanInputs{Script: "maybe"}
	save(bad, 400)
	rt, err := e.gw.store.Upsert(Route{ID: "r17", Kind: KindChat, Capability: "copywrite", BaseURL: "https://fixture.invalid/v1", Model: "r17", Unit: UnitCall, Price: 1, Enabled: true, APIKey: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	one := WorkflowStep{ID: "analyze", FeatureID: roughFeature, SkillID: p.ID, Primary: StepTarget{rt.ID, rt.AccountID, rt.Model, rt.BaseURL}, OnFailure: "stop", Prompt: "分析文案", Parameters: map[string]float64{"temperature": 0.2}}
	two := one
	two.ID = "plan"
	two.DependsOn = []string{"analyze"}
	two.Prompt = "匹配镜头并检查"
	f := Workflow{FeatureID: roughFeature, PlanID: p.ID, Steps: []WorkflowStep{one, two, {ID: "unused", Enabled: &no}}}
	put := func(want int) { t.Helper(); e.admin("PUT", "/admin/workflows", f, want) }
	f.Steps[0].Enabled = &no
	put(400)
	f.Steps[0].Enabled = &yes
	f.Steps[1].DependsOn = []string{"plan"}
	put(400)
	f.Steps[1] = two
	put(200)
	freeze := func() (FrozenWorkflow, error) { return e.gw.FreezeWorkflow(roughFeature, p.ID) }
	snap, err := freeze()
	if err != nil || len(snap.Steps) != 2 || snap.SkillID != p.ID || snap.Category != "问答" || snap.Description != p.Description || snap.Pricing == nil || *snap.Pricing != *first.Pricing || snap.Inputs == nil || *snap.Inputs != *first.Inputs || !strings.HasSuffix(snap.Steps[1].Prompt, two.Prompt) || snap.Steps[1].Primary.Parameters["temperature"] != 0.2 {
		t.Fatal("freeze", err)
	}
	for i := 1; i <= 3; i++ {
		alt := s.Skills[i]
		alt.Selected = &yes
		alt.Pricing = &catalog.PlanPricing{Unit: "call", Points: int64(10 + i), Basis: "input", Rounding: "ceil"}
		save(alt, 200)
		step := WorkflowStep{ID: "use", FeatureID: roughFeature, SkillID: alt.ID, OnFailure: "stop", InheritFrom: &ModelSource{FeatureID: roughFeature, PlanID: p.ID, StepID: one.ID, Revision: 1}}
		flow := Workflow{FeatureID: roughFeature, PlanID: alt.ID, Steps: []WorkflowStep{step}}
		e.admin("PUT", "/admin/workflows", flow, 200)
		inherited, err := e.gw.FreezeWorkflow(roughFeature, alt.ID)
		if err != nil || len(inherited.Steps) != 1 || inherited.Steps[0].Primary.Route.ID != rt.ID || inherited.Steps[0].Primary.Parameters["temperature"] != 0.2 || inherited.Steps[0].InheritFrom.PlanID != p.ID || inherited.Pricing.Points != int64(10+i) || strings.Contains(inherited.Steps[0].Prompt, one.Prompt) {
			t.Fatal("inherit", err)
		}
		flow.Revision = 1
		step.InheritFrom.Revision = 2
		e.admin("PUT", "/admin/workflows", flow, 400)
	}
	for _, u := range []string{"free", "call"} {
		first.Pricing = &catalog.PlanPricing{Unit: u, Basis: "input", Rounding: "ceil"}
		if u == "call" {
			first.Pricing.Points = 2
		}
		save(first, 200)
		x, err := freeze()
		if err != nil || x.Pricing.Unit != u || snap.Pricing.Unit != "minute" {
			t.Fatal("price", err)
		}
	}
	first.Selected = &no
	save(first, 200)
	if _, err = freeze(); err == nil {
		t.Fatal("unchecked plan published")
	}
	first.Selected = &yes
	first.Enabled = false
	save(first, 200)
	if _, err = freeze(); err == nil || legacy != string(e.admin("GET", "/edit-skills", nil, 200)) {
		t.Fatal("archived plan leaked")
	}
}

func TestR17ProtocolDefaults(t *testing.T) {
	e := newEnv(t)
	for _, host := range []string{"localhost", "127.0.0.1", "192.168.0.1", "[::1]", "[::ffff:10.1.2.3]", "169.254.169.254", "100.64.0.1", "internal.local", "127.1", "example.com:65536"} {
		e.admin("PUT", "/admin/channels", Channel{ID: "blocked", Name: "private", BaseURL: "https://" + host + "/v1", Directory: "manual"}, 400)
	}
	c := Channel{ID: "manual-r17", BaseURL: " https://example.invalid/v1/ ", Directory: "manual", Name: "自定义接口"}
	for _, id := range []string{"chat-a", "model-vl", "image-example", "sora", "whisper-v2", "tts-1", "foley"} {
		c.Models = append(c.Models, ChannelModel{ID: id, BasePrice: 1, Multiplier: 1})
	}
	raw := e.admin("PUT", "/admin/channels", c, 200)
	if json.Unmarshal(raw, &c) != nil || c.BaseURL != "https://example.invalid/v1" {
		t.Fatal("custom url")
	}
	for i, cap := range []string{"copywrite", "vision", "cover", "video", "asr", "tts", "sfx"} {
		if c.Models[i].Capability != cap || c.Models[i].Status != "manual" {
			t.Fatal(cap)
		}
	}
	c.Name = "已修改名称"
	if json.Unmarshal(e.admin("PUT", "/admin/channels", c, 200), &c) != nil || c.ID != "manual-r17" || c.Rev != 2 || c.Name != "已修改名称" || len(c.Models) != 7 {
		t.Fatal("rename")
	}
	c.Models = append(c.Models, ChannelModel{ID: "unknown-r17", BasePrice: 1, Multiplier: 1})
	if !strings.Contains(string(e.admin("PUT", "/admin/channels", c, 400)), "确认模型协议") {
		t.Fatal("unknown protocol")
	}
	if !c.Models[0].Reusable || probeHost(c.BaseURL) {
		t.Fatal("manual or reusable")
	}
}

func TestR17FixedDirectories(t *testing.T) {
	for _, f := range []struct{ kind, base, payload string }{
		{"gemini", "https://generativelanguage.googleapis.com/v1beta", `{"models":[{"name":"models/gemini-a"}]}`},
		{"openai", "https://api.openai.com/v1", `{"data":[{"id":"chat-a"},{"id":"chat-a"}]}`},
	} {
		g := draftGateway(t)
		c := Channel{ID: "fixed", Name: "mock", BaseURL: f.base, Directory: f.kind}
		b, _ := json.Marshal(c)
		if w := draftRequest(g, "PUT", "/channels", string(b)); w.Code != 200 {
			t.Fatal(w.Body)
		}
		calls := 0
		client := http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.String() != f.base+"/models" || r.Method != "GET" || r.Header.Get("Authorization") != "" {
				t.Fatal("unsafe request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f.payload))}, nil
		})}
		w := httptest.NewRecorder()
		g.testChannel(w, httptest.NewRequest("POST", "/", nil), "fixed", client)
		var check channelCheck
		if calls != 1 || w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &check) != nil || len(check.DirectoryIDs) != 1 || check.Authenticated || check.InferenceTested {
			t.Fatal(w.Body)
		}
		// A later failed refresh must leave this channel's previous directory intact.
		rejected := http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("private-upstream-body"))}, nil
		})}
		denied := httptest.NewRecorder()
		g.testChannel(denied, httptest.NewRequest("POST", "/", nil), "fixed", rejected)
		if denied.Code != 502 || !strings.Contains(denied.Body.String(), "401") || strings.Contains(denied.Body.String(), "private-upstream-body") {
			t.Fatal("auth diagnostic")
		}
		listing := draftRequest(g, "GET", "/channels", "")
		if !strings.Contains(listing.Body.String(), check.DirectoryIDs[0]) {
			t.Fatal("lost last directory")
		}
		c.BaseURL += ".evil.invalid"
		if c.validate() == nil || providerDirectory(c) != "" {
			t.Fatal("bad domain")
		}
	}
}
