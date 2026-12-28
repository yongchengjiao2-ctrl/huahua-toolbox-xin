package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/pricing"
)

// agentUpstream answers every chat call with one caption, or blocks until the
// request is aborted.
type agentUpstream struct {
	calls   int
	bodies  []string
	started chan struct{}
	aborted chan struct{}
}

func (s *agentUpstream) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	s.calls++
	s.bodies = append(s.bodies, string(b))
	if s.started != nil {
		close(s.started)
		<-r.Context().Done()
		close(s.aborted)
		return nil, r.Context().Err()
	}
	out := `{"choices":[{"message":{"content":"{\"actions\":[{\"kind\":\"caption\",\"text\":\"你好\",\"atUs\":0,\"durationUs\":500000}]}"}}]}`
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(out))}, nil
}

func TestAgentSkillsLifecycle(t *testing.T) {
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir := t.TempDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir()}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	admin, uid := bootstrapAdminHelper(t, app, srv.URL, "agent_admin", "Test#2026!")
	member, memberID := seedSiteMember(t, app, "agent_member", "Test#2026!", "会员")
	other, otherID := seedSiteMember(t, app, "agent_other", "Test#2026!", "别人")
	wallet := app.Membership
	wallet.SetFirstMonthFreeNoPoints(false)
	for _, id := range []string{memberID, otherID} {
		if _, err = wallet.AdminGrantUserCredits(id, 100, 0, "fixture", "fixture"); err != nil {
			t.Fatal(err)
		}
		if _, err = wallet.AdminGiftMonth(id, "fixture", "fixture", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	staff, staffID := seedSiteMember(t, app, "agent_staff", "Test#2026!", "岗位")
	type object = map[string]any
	handler := app.Handler
	raw := func(h http.Handler, who, method, path string, body any, want int) string {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, path, &b)
		r.Header.Set("Authorization", "Bearer "+who)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Admin-Reason", "configuration")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d %.300s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	call := func(who, method, path string, body any, want int) object {
		t.Helper()
		var v object
		_ = json.Unmarshal([]byte(raw(handler, who, method, path, body, want)), &v)
		return v
	}
	const gw = "/api/v1/cut"
	const skills = gw + "/admin/edit-skills"
	type page struct {
		Items []configdraft.AgentSkill
		Tasks []configdraft.AgentTask
		Tools []cutjob.Tool
	}
	list := func(h http.Handler, who string) page {
		t.Helper()
		var p page
		if err := json.Unmarshal([]byte(raw(h, who, "GET", adminaccess.AgentSkills, nil, 200)), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	status := func(want string) {
		t.Helper()
		p := list(handler, admin)
		if len(p.Items) != 5 || len(p.Tools) != 35 {
			t.Fatal(len(p.Items), len(p.Tools))
		}
		for _, v := range p.Items {
			if v.Status != want {
				t.Fatalf("%s is %s (%s), want %s", v.ID, v.Status, v.Issue, want)
			}
		}
	}

	// Empty data: five drafts, each saying what is missing.
	status("draft")
	if p := list(handler, admin); p.Items[0].Issue != "还没有选模型" || !p.Items[0].Preset || p.Items[0].License != "MIT" {
		t.Fatalf("%+v", p.Items[0])
	}
	raw(handler, member, "GET", adminaccess.AgentSkills, nil, 403)
	raw(handler, member, "POST", adminaccess.AgentStop, object{"taskId": "x"}, 403)

	// Tools outside the table and an empty grant are refused by the server.
	catalogue := func() (rev any, byID map[string]object) {
		v := call(admin, "GET", skills, nil, 200)
		byID = map[string]object{}
		for _, s := range v["skills"].([]any) {
			byID[s.(object)["id"].(string)] = s.(object)
		}
		return v["rev"], byID
	}
	rev, saved := catalogue()
	bad := saved["agent-captions"]
	granted := bad["tools"]
	bad["tools"] = []string{"get_project", "approve_plan"}
	if msg := raw(handler, admin, "PUT", skills+"?draft=1", object{"rev": rev, "skill": bad}, 400); !strings.Contains(msg, "approve_plan") {
		t.Fatal(msg)
	}
	bad["tools"] = []string{}
	raw(handler, admin, "PUT", skills+"?draft=1", object{"rev": rev, "skill": bad}, 400)
	bad["tools"] = granted

	const cost = 20000 // 0.02 CNY per call
	put := func(p string, b object) object { t.Helper(); return call(admin, "PUT", gw+"/admin"+p, b, 200) }
	put("/channels", object{"id": "agents", "name": "测试渠道", "directory": "manual", "baseUrl": "https://mock.invalid/v1", "credential": "fixture-secret", "models": []object{{"id": "see-and-call", "kind": "text", "protocol": "chat", "capability": "title", "basePrice": 1, "multiplier": 1}}})
	target := put("/model-binding", object{"featureId": "cut.agent", "channelId": "agents", "modelId": "see-and-call"})["target"]
	var plans []object
	for i, id := range []string{"agent-auto-cut", "agent-captions", "agent-audio-polish", "agent-render-qc", "agent-film-bilingual"} {
		rev, saved = catalogue()
		s := saved[id]
		s["pricing"] = object{"unit": "call", "points": i + 1, "basis": "input", "rounding": "ceil"}
		s["selected"] = true
		if out := put("/edit-skills?draft=1", object{"rev": rev, "skill": s}); !strings.Contains(out["notice"].(string), "还没发布") {
			t.Fatal(out["notice"])
		}
		out := put("/workflows", object{"featureId": "cut.agent", "planId": id, "steps": []object{{"id": "main", "featureId": "cut.agent", "primary": target, "onFailure": "stop"}}})
		if !strings.Contains(out["notice"].(string), "剪辑端仍是旧版") {
			t.Fatal(out["notice"])
		}
		plans = append(plans, object{"FeatureID": "cut.agent", "PlanID": id})
	}
	status("draft")

	// Publishing keeps every review step.
	const release = "/api/v1/webmaster/config-release"
	act := func(action string, want int) {
		t.Helper()
		v := call(admin, "GET", release+"?featureId=cut.agent", nil, 200)
		body := object{"Action": action, "FeatureID": "cut.agent", "Tester": uid, "Revision": v["Live"].(object)["Revision"], "Seq": v["Seq"]}
		if action == "preview" {
			body["Plans"], body["RequireReceipt"] = plans, true
		}
		call(admin, "POST", release, body, want)
	}
	version, features := cut.ClientProfile()
	query := gw + "/client-config?appId=cut&schema=1&version=" + version + "&feature=" + strings.Join(features, "&feature=")
	act("full", 400)
	act("preview", 200)
	act("pilot", 200)
	status("pilot")
	act("pass", 400) // nobody synchronized yet
	cfg := call(admin, "GET", query, nil, 200)
	call(admin, "POST", gw+"/client-config/receipt", object{"device": strings.Repeat("a", 32), "client": version, "version": cfg["version"], "revision": cfg["revision"]}, 204)
	if len(call(member, "GET", query, nil, 200)["plans"].([]any)) != 0 {
		t.Fatal("pilot visible to everyone")
	}
	act("pass", 200)
	act("full", 200)
	status("published")
	public := raw(handler, member, "GET", query, nil, 200)
	var release4 struct{ Plans []catalog.ClientPlan }
	if json.Unmarshal([]byte(public), &release4) != nil || len(release4.Plans) != 5 {
		t.Fatal(public)
	}
	for _, private := range []string{"submit_plan", "工作流程", "see-and-call", "mock.invalid"} {
		if strings.Contains(public, private) {
			t.Fatal("client sees " + private)
		}
	}
	// Editing a published Skill is visible at once and changes nothing live.
	rev, saved = catalogue()
	edit := saved["agent-captions"]
	edit["prompt"] = edit["prompt"].(string) + "\n补充一条"
	put("/edit-skills?draft=1", object{"rev": rev, "skill": edit})
	for _, v := range list(handler, admin).Items {
		if want := map[bool]string{true: "changed", false: "published"}[v.ID == "agent-captions"]; v.Status != want {
			t.Fatalf("%s %s", v.ID, v.Status)
		}
	}
	// The offline check covers any Skill without calling a provider.
	check := raw(handler, admin, "GET", skills+"?check=agent-captions", nil, 200)
	if strings.Contains(check, `"fail"`) || !strings.Contains(check, "地址和密钥齐全") {
		t.Fatal(check)
	}
	if check = raw(handler, admin, "GET", skills+"?check=talk-clear", nil, 200); !strings.Contains(check, "还没有选模型") {
		t.Fatal(check)
	}

	// Execute against a stub provider with the released snapshots.
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	stub := &agentUpstream{}
	gateway := cutgw.New(app.CutGateway.Store(), cutgw.RouteOptions{AllowMockSFX: true, Client: &http.Client{Transport: stub}, Billing: cutgw.MembershipBilling{E: wallet},
		ResolveUser: func(r *http.Request) (string, bool, bool) {
			u, e := app.Auth.AuthenticateRequest(r)
			if e != nil {
				return "", false, false
			}
			return u.ID, u.Role == "admin", true
		}})
	mux := http.NewServeMux()
	gateway.RegisterRoutes(mux)
	svc := registerTaskQuotes(mux, pricing.Service{Users: app.Auth, Gateway: gateway, Members: wallet, Access: app.Entitlement, Registry: reg})
	registerAgentSkills(mux, svc.Service)
	gateway.UserTasks = func(id string) []json.RawMessage { return userTaskReceipts(svc.Service, id) }
	live := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, e := app.Auth.AuthenticateRequest(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalCtxKey, u)))
	})
	hash := map[string]string{}
	for _, p := range release4.Plans {
		hash[p.PlanID] = p.Hash
	}
	confirm := func(owner, plan, project string) cutjob.Request {
		t.Helper()
		in := cutjob.Input{Project: project, Script: "在开头写一行问候语", Sources: []cutjob.Source{{ID: "src", Kind: "video", Duration: 1000000}}, Clips: []cutjob.Clip{{ID: "piece", MediaID: "src", Kind: "video", Duration: 1000000}}}
		q, e := svc.Quote(owner, configdraft.TaskInput{ProjectID: project, InputHash: cutjob.Hash(in), Hash: hash[plan], DurationUs: in.Duration(), SourceDurationUs: in.Duration(), TimelineDurationUs: in.Duration(), Characters: int64(len([]rune(in.Script))), Client: configdraft.Client{Schema: 1, Version: version, Features: features}})
		if e != nil {
			t.Fatal(e)
		}
		hold, e := svc.Confirm(owner, configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "request_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final})
		if e != nil {
			t.Fatal(e)
		}
		return cutjob.Request{Task: hold.TaskID, Input: in}
	}
	done := confirm(memberID, "agent-captions", "draft-1")
	out, err := svc.Execute(context.Background(), memberID, done)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stub.bodies[0], `"enum":["subtitle","caption"]`) || !strings.Contains(stub.bodies[0], "字幕") {
		t.Fatal("released tools not enforced: " + stub.bodies[0])
	}
	if err = svc.Acknowledge(memberID, cutjob.Ack{Task: done.Task, Project: "draft-1", Rev: 1, Digest: cutjob.Hash(out)}); err != nil {
		t.Fatal(err)
	}
	// The model asks for a caption, which 自动切点 was never granted. The user
	// gets the points back, the site still paid for the call.
	denied := confirm(memberID, "agent-auto-cut", "draft-2")
	if _, err = svc.Execute(context.Background(), memberID, denied); err != cutgw.ErrAgentTools {
		t.Fatalf("tool outside the released whitelist: %v", err)
	}
	// A review-only Skill cannot do anything in the single-call dialog. It
	// must not spend an upstream call.
	before := stub.calls
	idle := confirm(memberID, "agent-render-qc", "draft-3")
	if _, err = svc.Execute(context.Background(), memberID, idle); err != cutgw.ErrAgentTools || stub.calls != before {
		t.Fatalf("%v, %d calls", err, stub.calls-before)
	}

	usage := func(id string) configdraft.AgentUsage {
		t.Helper()
		p := list(live, admin)
		i := slices.IndexFunc(p.Items, func(v configdraft.AgentSkill) bool { return v.ID == id })
		return p.Items[i].Usage
	}
	if u := usage("agent-captions"); u.Tasks != 1 || u.Applied != 1 || u.Calls != 1 || u.Unpriced != 1 || u.CostMicros != 0 {
		t.Fatalf("missing cost must be reported as missing: %+v", u)
	}
	// Enter the supplier price: the same history becomes an amount.
	channel := call(admin, "GET", gw+"/admin/channels", nil, 200)["items"].([]any)[0].(object)
	model := channel["models"].([]any)[0].(object)
	model["costMicros"] = cost
	put("/channels", object{"id": "agents", "rev": channel["rev"], "name": "测试渠道", "directory": "manual", "baseUrl": "https://mock.invalid/v1", "models": []object{model}})
	if u := usage("agent-captions"); u.Unpriced != 0 || u.CostMicros != cost {
		t.Fatalf("%+v", u)
	}
	for _, v := range list(handler, admin).Items {
		if v.ID != "agent-captions" && v.Status != "published" {
			t.Fatalf("a cost price marks %s as %s", v.ID, v.Status)
		}
	}
	if u := usage("agent-auto-cut"); u.WastedTasks != 1 || u.WastedCost != cost {
		t.Fatalf("%+v", u)
	}
	if u := usage("agent-render-qc"); u.Calls != 0 || u.Tasks != 0 {
		t.Fatalf("%+v", u)
	}

	// Stop a running task from the console: provider aborted, hold returned.
	balance := func() int64 { v, _ := (cutgw.MembershipBilling{E: wallet}).Balance(memberID); return v }
	start := balance()
	stub.started, stub.aborted = make(chan struct{}), make(chan struct{})
	running := confirm(memberID, "agent-captions", "draft-4")
	finished := make(chan error, 1)
	go func() { _, e := svc.Execute(context.Background(), memberID, running); finished <- e }()
	select {
	case <-stub.started:
	case <-time.After(5 * time.Second):
		t.Fatal("not running")
	}
	if balance() >= start {
		t.Fatal("no hold")
	}
	p := list(live, admin)
	if !p.Tasks[0].Stoppable || p.Tasks[0].Task != running.Task || p.Tasks[0].User != memberID || p.Tasks[0].Calls != 1 {
		t.Fatalf("%+v", p.Tasks[0])
	}
	raw(live, member, "POST", adminaccess.AgentStop, object{"taskId": running.Task}, 403)
	stopped := raw(live, admin, "POST", adminaccess.AgentStop, object{"taskId": running.Task}, 200)
	if !strings.Contains(stopped, `"settled":true`) || !strings.Contains(stopped, `"releasedMicros":2000000`) {
		t.Fatal(stopped)
	}
	select {
	case <-stub.aborted:
	case <-time.After(5 * time.Second):
		t.Fatal("provider call not aborted")
	}
	if e := <-finished; e != configdraft.ErrStopped {
		t.Fatal("stopped task:", e)
	}
	if balance() != start {
		t.Fatalf("balance %d want %d", balance(), start)
	}
	raw(live, admin, "POST", adminaccess.AgentStop, object{"taskId": running.Task}, 409)
	raw(live, admin, "POST", adminaccess.AgentStop, object{"taskId": done.Task}, 409)

	// Receipts name the Skill and only ever contain the caller's own tasks.
	mine := raw(live, member, "GET", gw+"/v1/receipts", nil, 200)
	for _, want := range []string{`"skillName":"字幕制作"`, `"skillName":"自动切点"`, `"projectId":"draft-1"`, `"receiptId":"task:` + done.Task, `"micros":2000000`, `"billingStatus":"refunded"`} {
		if !strings.Contains(mine, want) {
			t.Fatal(want, mine)
		}
	}
	if strings.Contains(mine, memberID) || strings.Contains(mine, "see-and-call") {
		t.Fatal("private field in receipts")
	}
	if theirs := raw(live, other, "GET", gw+"/v1/receipts", nil, 200); !strings.Contains(theirs, `"items":[]`) {
		t.Fatal(theirs)
	}
	// Asking for somebody else's wallet returns one's own.
	for _, q := range []string{"", "&userId=" + memberID} {
		state := call(other, "GET", "/api/v1/membership/state?history=1"+q, nil, 200)
		if state["user"].(object)["userId"] != otherID || strings.Contains(fmt.Sprint(state["ledgers"]), memberID) {
			t.Fatal("foreign wallet")
		}
	}
	// A delegated AI role sees costs and may stop tasks, without accounts.
	call(admin, "PUT", adminaccess.Roles, object{"userId": staffID, "role": "ai", "reason": "onboarding"}, 200)
	if text := raw(handler, staff, "GET", adminaccess.AgentSkills, nil, 200); strings.Contains(text, memberID) || !strings.Contains(text, running.Task) {
		t.Fatal(text)
	}
}
