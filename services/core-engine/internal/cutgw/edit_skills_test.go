package cutgw

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEditSkills(t *testing.T) {
	g := draftGateway(t)
	call := func(admin bool, body string, want int) editSkillSet {
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		w := httptest.NewRecorder()
		g.editSkills(w, httptest.NewRequest(method, "/", strings.NewReader(body)), admin)
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var set editSkillSet
		json.Unmarshal(w.Body.Bytes(), &set)
		return set
	}
	def := call(false, "", 200)
	if len(def.Skills) != 18 {
		t.Fatal("missing skills")
	}
	if draftRequest(g, "PUT", "/channels", draftJSON).Code != 200 {
		t.Fatal("channel")
	}
	body := `{"rev":0,"skills":[{"id":"sale","channelId":"demo","name":"开箱","category":"带货","prompt":"说明","pointsPerMinute":4,"editPoints":0,"enabled":true},{"id":"hidden","name":"停用","prompt":"说明","category":"口播","enabled":false}]}`
	call(false, body, 405)
	call(true, strings.Replace(body, "demo", "missing", 1), 400)
	call(true, strings.Replace(body, ":4", ":-1", 1), 400)
	call(true, body, 200)
	call(true, body, 409)
	pub := call(false, "", 200)
	if len(pub.Skills) != 1 || pub.Skills[0].ChannelName != "测试" || *pub.Skills[0].Points != 4 || *pub.Skills[0].Edit != 0 {
		t.Fatal(pub)
	}
	if draftRequest(g, "DELETE", "/channels/demo", "").Code != 409 {
		t.Fatal("orphaned skill")
	}
}

func TestEditReadiness(t *testing.T) {
	n := 2.0
	v := editSkill{ChannelID: "one", Points: &n}
	rr := []Route{{Kind: KindChat, ChannelID: "one", Enabled: true, HasKey: true}, {Kind: KindChat, Capability: "vision", ChannelID: "one", Enabled: true, HasKey: true}, {Kind: KindTranscription, ChannelID: "one", Enabled: true, HasKey: true}}
	if editReadiness(v, rr, true) == "" || editReadiness(v, rr, false) != "" {
		t.Fatal("lock")
	}
	rr = append(rr, Route{Kind: KindChat, Capability: "agent", ChannelID: "two", Enabled: true, HasKey: true})
	if reason := editReadiness(v, rr, false); reason != "" {
		t.Fatal(reason)
	}
	rr[0].Capability = "title"
	if editReadiness(v, rr, false) == "" {
		t.Fatal("title model accepted for script")
	}
	rr[0].Capability = "copywrite"
	rr[1].ChannelID = "two"
	if editReadiness(v, rr, false) == "" {
		t.Fatal("wrong provider")
	}
}
