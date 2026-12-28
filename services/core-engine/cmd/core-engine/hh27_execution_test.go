package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"

	"huahua-toolbox/core-engine/internal/pricing"
)

func TestHH27Execution(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	base := httptest.NewServer(app.Handler)
	defer base.Close()
	root, uid := bootstrapAdminHelper(t, app, base.URL, "quote_root", "Test#2026!")
	other, _ := seedSiteMember(t, app, "quote_other", "Staff#2026!", "Other")
	wallet := app.Membership
	wallet.SetFirstMonthFreeNoPoints(false)
	if _, err = wallet.AdminGrantUserCredits(uid, 10, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	stub := &hh27Transport{}
	gateway := cutgw.New(app.CutGateway.Store(), cutgw.RouteOptions{AllowMockSFX: true, Client: &http.Client{Transport: stub}, Billing: cutgw.MembershipBilling{E: wallet}})
	mux := http.NewServeMux()
	svc := registerTaskQuotes(mux, pricing.Service{Users: app.Auth, Gateway: gateway, Members: wallet, Access: app.Entitlement, Registry: reg})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, e := app.Auth.AuthenticateRequest(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalCtxKey, u)))
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	call := func(h http.Handler, token, url string, value any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(value)
		r := httptest.NewRequest("POST", url, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	want := func(w *httptest.ResponseRecorder, status int) string {
		t.Helper()
		if w.Code != status || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatalf("expected %d got %d %s", status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	step := func(cap, host, kind, protocol, unit string) cutgw.FrozenStep {
		id := "cut." + cap
		route := cutgw.Route{ID: cap + "." + host, BaseURL: "https://" + host + ".invalid", Model: cap + "-old", Kind: kind, Unit: unit, Capability: cap, Price: 1, Enabled: true, APIKey: "synthetic-test-only"}
		if cap == "sfx" {
			id += ".text"
			route.Model = "mock-sfx"
			route.Mode = "text"
		}
		saved, e := gateway.Store().Upsert(route)
		if e != nil {
			t.Fatal(e)
		}
		return cutgw.FrozenStep{ID: cap, FeatureID: id, Primary: cutgw.FrozenTarget{Route: saved, Protocol: protocol, Parameters: map[string]float64{"temperature": 0.4}}, Skills: []cutgw.SkillRef{{ID: "fixture", Version: 7}}, Prompt: "PRIVATE EDIT RULE", OnFailure: "stop"}
	}
	vision := step("vision", "alpha", "chat", "chat", "张")
	asr := step("asr", "beta", "transcription", "transcriptions", "分钟")
	rough := step("copywrite", "beta", "chat", "chat", "次")
	agent := step("agent", "alpha", "chat", "chat", "次")
	speech := step("tts", "beta", "speech", "speech", "千字")
	sound := step("sfx", "mock", "sfx", "sfx", "分钟")
	title := step("title", "alpha", "chat", "chat", "次")
	backup := step("title", "beta", "chat", "chat", "次")
	title.Backup = &backup.Primary
	title.OnFailure = "fallback"
	var rev int64
	publish := func(steps ...cutgw.FrozenStep) string {
		id := steps[len(steps)-1].FeatureID
		for _, st := range steps {
			if st.FeatureID == "cut.copywrite" {
				id = st.FeatureID
			}
		}
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)[0]
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: f}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "0.1.0"}, Workflow: cutgw.FrozenWorkflow{Plan: cutgw.SkillRef{ID: "talk-clear", Version: 7}, Steps: steps}, Prices: map[string]configdraft.Price{}}
		for _, st := range steps {
			d.Requires.Features = append(d.Requires.Features, st.FeatureID)
			for _, target := range []*cutgw.FrozenTarget{&st.Primary, st.Backup} {
				if target == nil {
					continue
				}
				r := target.Route
				price := int64(1000000)
				cfg := pricing.Config{ToolID: "huahua-edit", Rule: catalog.PriceRule{AppID: "cut", FeatureID: st.FeatureID, Unit: r.Unit, Base: &price}, Models: []cutgw.PriceSource{{ID: r.ID, Unit: r.Unit, Micros: price, Enabled: true}}, Schemes: []cutgw.PriceScheme{{ID: "talk-clear", Enabled: true, ServiceIDs: []string{r.ID}}}}
				d.Prices[r.ID] = configdraft.Price{Rate: price, Config: cfg}
			}
		}
		b, _ := json.Marshal(d)
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		if err := reg.StoreCompiled("cut", id, "talk-clear", hash, b); err != nil {
			t.Fatal(err)
		}
		if err := svc.Activate("cut", rev, []string{hash}); err != nil {
			t.Fatal(err)
		}
		rev++
		return hash
	}
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil)
	input := cutjob.Input{Project: "draft", Script: "剪掉最后一秒", Sources: []cutjob.Source{{ID: "src", Kind: "video", Duration: 1000000}}, Clips: []cutjob.Clip{{ID: "piece", MediaID: "src", Duration: 1000000}}, Frames: [][]byte{jpg.Bytes()}, Audio: hh27WAV()}
	order := func(in cutjob.Input, hash string) cutjob.Request {
		t.Helper()
		q, e := svc.Quote(uid, configdraft.TaskInput{ProjectID: in.Project, ProjectRev: in.Rev, InputHash: cutjob.Hash(in), Hash: hash, Images: int64(len(in.Frames)), DurationUs: in.Duration(), Characters: int64(len([]rune(in.Script))), Client: configdraft.Client{Schema: 1, Version: "0.1.0", Features: []string{"cut.asr", "cut.vision", "cut.copywrite", "cut.agent", "cut.tts", "cut.sfx.text", "cut.title"}}})
		if e != nil {
			t.Fatal(e)
		}
		hold, e := svc.Confirm(uid, configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "request_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final})
		if e != nil {
			t.Fatal(e)
		}
		return cutjob.Request{Task: hold.TaskID, Input: in}
	}
	req := order(input, publish(vision, asr, rough))
	bad := req
	bad.Input.Script += "x"
	if _, e := svc.Execute(context.Background(), uid, bad); e == nil {
		t.Fatal("changed input")
	}
	want(call(handler, other, "/api/v1/cut/task-run", req), 409)
	want(call(app.Handler, root, "/api/v1/cut/task-run", req), 423)
	if len(stub.calls) != 0 {
		t.Fatal("unexpected call")
	}
	var nextHash string
	stub.replace = func() {
		changed := rough
		changed.Primary.Route.Model = "copywrite-new"
		changed.Prompt = "NEW RULE"
		if _, e := gateway.Store().Upsert(changed.Primary.Route); e != nil {
			t.Fatal(e)
		}
		nextHash = publish(changed)
	}
	out, err := svc.Execute(context.Background(), uid, req)
	if err != nil || out.Result.Edit == nil || len(out.Result.Edit.Cuts) != 1 {
		t.Fatal(err, stub.calls)
	}
	if _, err = svc.Execute(context.Background(), uid, req); err != nil {
		t.Fatal(err)
	}
	attempts, err := reg.CutAttempts(req.Task)
	if err != nil || len(attempts) != 3 || len(stub.calls) != 3 || attempts[0].Supplier != "https://alpha.invalid" || attempts[2].Model != "copywrite-old" || attempts[2].ProviderID != "receipt-3" || !strings.Contains(string(attempts[2].Skills), `"version":7`) {
		t.Fatal(err, attempts)
	}
	if !strings.Contains(stub.calls[2], "PRIVATE EDIT RULE") || !strings.Contains(stub.calls[2], "transcribed") || !strings.Contains(stub.calls[2], "seen") || !strings.Contains(stub.calls[2], "copywrite-old") || !strings.Contains(stub.calls[2], `"temperature":0.4`) {
		t.Fatal(stub.calls[2])
	}
	if svc.Acknowledge(uid, cutjob.Ack{Task: req.Task, Project: "draft", Rev: 1, Digest: "wrong"}) == nil {
		t.Fatal("accepted wrong ack")
	}
	nextInput := input
	nextInput.Project = "new-draft"
	next := order(nextInput, nextHash)
	newer, err := svc.Execute(context.Background(), uid, next)
	if err != nil || newer.Result.Edit == nil || len(stub.calls) != 4 || !strings.Contains(stub.calls[3], "copywrite-new") || !strings.Contains(stub.calls[3], "NEW RULE") {
		t.Fatal("new model binding", err)
	}
	if err = svc.Acknowledge(uid, cutjob.Ack{Task: next.Task, Project: nextInput.Project, Rev: 1, Digest: cutjob.Hash(newer)}); err != nil {
		t.Fatal(err)
	}
	t.Log("in-flight copywrite-old, new task copywrite-new")
	for _, st := range []cutgw.FrozenStep{agent, vision, asr, speech, sound} {
		r := order(input, publish(st))
		result, e := svc.Execute(context.Background(), uid, r)
		if e != nil {
			t.Fatal(st.ID, e)
		}
		switch st.ID {
		case "tts", "sfx":
			if cutjob.WAVDuration(result.Result.Audio) != 1000000 {
				t.Fatal(st.ID)
			}
		case "agent":
			if result.Result.Edit == nil || result.Result.Edit.ClipID != "piece" {
				t.Fatal("agent")
			}
		default:
			if result.Result.Text == "" {
				t.Fatal(st.ID)
			}
		}
	}
	// Real authenticated desktop bridge: quote, hold, rejected primary, backup,
	// preview, explicit timeline commit and repeat application acknowledgement.
	hash := publish(title)
	e, err := openCutEngine(t.TempDir(), "test", true)
	if err != nil {
		t.Fatal(err)
	}
	e.AI.CloudURL, e.AI.CloudTok = srv.URL, root
	p, err := e.CreateProjectWith(cut.ProjectOptions{Name: "fixture", Script: "test"})
	if err != nil {
		t.Fatal(err)
	}
	local := cut.NewServer(e, "desktop", "").Handler()
	post := func(path string, value any) string { return want(call(local, "desktop", "/api/cut/"+path, value), 200) }
	var q configdraft.TaskQuote
	if json.Unmarshal([]byte(post("task-quotes", map[string]string{"projectId": p.ID, "hash": hash})), &q) != nil {
		t.Fatal("quote")
	}
	var id struct {
		Task string `json:"taskId"`
	}
	raw := post("task-confirmations", configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "desktop_request", RequestDigest: q.RequestDigest, Accepted: &q.Final})
	if json.Unmarshal([]byte(raw), &id) != nil {
		t.Fatal(raw)
	}
	body := map[string]string{"projectId": p.ID, "taskId": id.Task}
	// Simulate a refresh while the upstream is blocked. Both views must
	// already report the step, and a lost response must not restart the job.
	started, release := make(chan struct{}), make(chan struct{})
	stub.replace = func() {
		close(started)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	}
	disconnected, disconnect := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/cut/task-run", bytes.NewReader(b)).WithContext(disconnected)
		r.Header.Set("Authorization", "Bearer desktop")
		local.ServeHTTP(httptest.NewRecorder(), r)
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("not executing")
	}
	disconnect()
	<-finished
	feed := func(h http.Handler, token, path string, code int) []catalog.CutEvent {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		raw := want(w, code)
		if code != 200 {
			return nil
		}
		var page struct{ Events []catalog.CutEvent }
		if json.Unmarshal([]byte(raw), &page) != nil || strings.Contains(raw, "synthetic-test-only") {
			t.Fatal(raw)
		}
		return page.Events
	}
	const admin = "/api/v1/webmaster/cut-progress"
	clientPath := "/api/cut/task-progress?projectId=" + p.ID
	cloudPath := "/api/v1/cut/task-progress?projectId=" + p.ID
	feed(app.Handler, other, admin, 403)
	if len(feed(app.Handler, other, cloudPath, 200)) != 0 {
		t.Fatal("cross-user progress")
	}
	live := feed(local, "desktop", clientPath, 200)
	board := feed(app.Handler, root, admin, 200)
	if len(live) != 4 || live[0].Total != 0 || live[1].Phase != "queued" || live[2].Phase != "running" || live[3].Phase != "step_started" || live[3].Total != 1 || live[3].Done != 0 || len(board) == 0 || board[len(board)-1].Seq != live[3].Seq {
		t.Fatal("live progress", live, board)
	}
	cursor := live[3].Seq
	if len(feed(local, "desktop", fmt.Sprintf("%s&after=%d", clientPath, cursor), 200)) != 0 {
		t.Fatal("duplicate page")
	}
	close(release)
	var events []catalog.CutEvent
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		events = feed(local, "desktop", fmt.Sprintf("%s&after=%d", clientPath, cursor), 200)
		if len(events) > 0 && events[len(events)-1].State == "ready" {
			break
		}
	}
	if len(events) != 4 || events[0].Phase != "attempt_failed" || events[0].Error == "" || events[1].Phase != "retry" || events[2].Phase != "step_done" || events[3].State != "ready" || events[3].Retries != 1 || events[3].Done != 1 {
		t.Fatal(events)
	}
	for _, ev := range events {
		if ev.Seq <= cursor {
			t.Fatal("out-of-order events")
		}
		cursor = ev.Seq
	}
	_, sealed, err := reg.CutResult(id.Task, uid)
	if err != nil || len(sealed) == 0 || bytes.Contains(sealed, []byte("ready")) || json.Valid(sealed) {
		t.Fatal("unencrypted cache")
	}
	body["digest"] = events[3].Digest
	preview := post("task-preview", body)
	var v struct{ Digest, Text string }
	if json.Unmarshal([]byte(preview), &v) != nil || v.Text != "ready" {
		t.Fatal(preview)
	}
	if before, _ := e.GetProject(p.ID); before.Rev != p.Rev {
		t.Fatal("premature changes")
	}
	body["digest"] = v.Digest
	post("task-apply", body)
	post("task-apply", body)
	applied, _ := e.GetProject(p.ID)
	if applied.Rev != p.Rev+1 || applied.AppliedTasks[id.Task] != v.Digest {
		t.Fatal("apply")
	}
	state, cached, _ := reg.CutResult(id.Task, uid)
	appliedEvents := feed(local, "desktop", fmt.Sprintf("%s&after=%d", clientPath, cursor), 200)
	if len(cached) != 0 || len(appliedEvents) != 2 || appliedEvents[1].Bill == nil || appliedEvents[1].Bill.Net != 1000000 || appliedEvents[0].Phase != "applied" || appliedEvents[0].Applied != applied.Rev {
		t.Fatal("application replay/cleanup", appliedEvents)
	}
	rows, _ := reg.CutAttempts(id.Task)
	if state != "applied" || len(rows) != 2 || rows[0].HTTP != 429 || rows[1].HTTP != 200 || rows[1].Supplier != "https://beta.invalid" {
		t.Fatal(state, rows)
	}
	// A rotated credential cannot silently execute a confirmed task.
	blocked := order(input, publish(speech))
	rotated := speech.Primary.Route
	rotated.APIKey = "synthetic-rotated"
	if _, err = gateway.Store().Upsert(rotated); err != nil {
		t.Fatal(err)
	}
	n := len(stub.calls)
	if _, err = svc.Execute(context.Background(), uid, blocked); err == nil || len(stub.calls) != n {
		t.Fatal("rotated credential")
	}
	failed, _ := reg.CutEvents(uid, input.Project, 0)
	if last := failed[len(failed)-1]; last.State != "failed" || last.Error == "" {
		t.Fatal(last)
	}
	user, _, _, _, report := wallet.BillingState(uid)
	if user.ReservedMicros != 8000000 || len(report.Issues) != 0 {
		t.Fatal("second charge", user.ReservedMicros, report.Issues)
	}
	cancelReq := order(input, publish(agent))
	cancelBody := map[string]string{"taskId": cancelReq.Task}
	want(call(handler, other, "/api/v1/cut/task-cancel", cancelBody), 409)
	stub.replace = func() {
		postCancel := call(local, "desktop", "/api/cut/task-cancel", cancelBody)
		want(postCancel, 200)
	}
	if _, err = svc.Execute(context.Background(), uid, cancelReq); err == nil {
		t.Fatal("late result after cancel")
	}
	if st, b, _ := reg.CutResult(cancelReq.Task, uid); st != "cancelled" || len(b) != 0 {
		t.Fatal(st)
	}
	attemptsBefore := len(stub.calls)
	_, _ = svc.Execute(context.Background(), uid, cancelReq)
	if attemptsBefore != len(stub.calls) {
		t.Fatal("cancel replay")
	}
	const bills = "/api/v1/webmaster/cut-billing"
	feed(app.Handler, other, bills, 403)
	feed(app.Handler, root, bills, 200)
	reviews, err := reg.CutReviews()
	if err != nil || len(reviews[cancelReq.Task]) < 2 {
		t.Fatal("missing late receipt", reviews, err)
	}
	// 用户取消、积分已退：只算模型费用，不报异常。对不上账的必须两处都报。
	get := func(url string) []byte {
		req := httptest.NewRequest("GET", url, nil)
		req.Header.Set("Authorization", "Bearer "+root)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		return []byte(want(w, 200))
	}
	issueOf := func() (issue string, board bool) {
		var page struct{ Rows []struct{ TaskID, Issue string } }
		if err := json.Unmarshal(get(bills), &page); err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Rows {
			if r.TaskID == cancelReq.Task {
				issue = r.Issue
			}
		}
		var ops struct {
			Cards []struct {
				Key  string
				Rows []struct{ ID string }
			}
		}
		if err := json.Unmarshal(get("/api/v1/webmaster/ops-board"), &ops); err != nil {
			t.Fatal(err)
		}
		for _, c := range ops.Cards {
			for _, r := range c.Rows {
				board = board || c.Key == "issues" && r.ID == cancelReq.Task
			}
		}
		return
	}
	if issue, board := issueOf(); issue != configdraft.CutIssueCost || board {
		t.Fatal("正常取消被算成异常", issue, board)
	}
	const broken = "结算或流水同步异常"
	if err := reg.FlagCut(cancelReq.Task, uid, broken); err != nil {
		t.Fatal(err)
	}
	if issue, board := issueOf(); issue != configdraft.CutIssueAnomaly || !board {
		t.Fatal("真异常没有报出来", issue, board)
	}
	if err := reg.ResolveCut(cancelReq.Task, uid, broken, uid, "测试"); err != nil {
		t.Fatal(err)
	}
	row := reviews[cancelReq.Task][0]
	action := map[string]string{"taskId": cancelReq.Task, "userId": uid, "reason": row.Reason, "action": "retry"}
	want(call(app.Handler, other, bills, action), 403)
	want(call(app.Handler, root, bills, action), 200)
	action["action"] = "resolve"
	action["note"] = "已核实渠道"
	want(call(app.Handler, root, bills, action), 200)
	want(call(app.Handler, root, bills, action), 409)
	reviews, _ = reg.CutReviews()
	found := false
	for _, a := range reviews[cancelReq.Task] {
		if a.Reason == row.Reason && a.Actor == uid && a.Handled > 0 {
			found = true
		}
	}
	user, _, _, _, report = wallet.BillingState(uid)
	if !found || user.ReservedMicros != 8000000 || len(report.Issues) != 0 {
		t.Fatal("review", reviews, user.ReservedMicros, report.Issues)
	}
	// Unknown delivery must neither trigger the backup supplier nor charge twice.
	before := user.TotalAvailableMicros()
	for _, fault := range []error{io.ErrUnexpectedEOF, context.DeadlineExceeded} {
		stub.fault = fault
		interrupted := order(input, publish(title))
		calls := len(stub.calls)
		for i := 0; i < 2; i++ {
			if _, err = svc.Execute(context.Background(), uid, interrupted); err == nil {
				t.Fatal("accepted lost reply", fault)
			}
		}
		after, _, _, _, audit := wallet.BillingState(uid)
		if len(stub.calls) != calls+1 || after.ReservedMicros != user.ReservedMicros || after.TotalAvailableMicros() != before || len(audit.Issues) != 0 {
			t.Fatal(fault, len(stub.calls)-calls, after.ReservedMicros, after.TotalAvailableMicros()-before, audit.Issues)
		}
		t.Logf("%v: one attempt, balance and frozen deltas zero", fault)
	}
	// A combined rough-cut quote must cover the two frozen audio calls.
	t.Run("R17RoughAudio", func(t *testing.T) {
		stub.fault = nil
		if _, err := wallet.AdminGrantUserCredits(uid, 5, 0, "fixture", "fixture"); err != nil {
			t.Fatal(err)
		}
		speech = step("tts", "speech", "speech", "speech", "千字")
		hash := publish(rough, speech, sound)
		in := input
		in.Project = "combined"
		in.Script = `{"已保存剧本":"对白","本轮粗剪建议":"` + strings.Repeat("慢", 1024) + `"}`
		count := int64(2)
		calls := len(stub.calls)
		q, err := svc.Quote(uid, configdraft.TaskInput{ProjectID: in.Project, InputHash: cutjob.Hash(in), Hash: hash, Images: 1, DurationUs: in.Duration(), Characters: int64(len([]rune(in.Script))), NarrationCharacters: &count, Client: configdraft.Client{Schema: 1, Version: "6.9.17", Features: []string{"cut.copywrite", "cut.tts", "cut.sfx.text"}}})
		if err != nil || q.Final != 3000000 || len(q.Lines) != 3 || len(stub.calls) != calls {
			t.Fatal("quote", err, q.Final, q.Lines)
		}
		conf := configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "combo_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final}
		hold, err := svc.Confirm(uid, conf)
		if err != nil {
			t.Fatal(err)
		}
		request := cutjob.Request{Task: hold.TaskID, Input: in}
		want(call(app.Handler, root, "/api/v1/cut/task-run", request), 423)
		if len(stub.calls) != calls {
			t.Fatal("locked call")
		}
		for i := 0; i < 2; i++ {
			result, err := svc.Execute(context.Background(), uid, request)
			if err != nil || len(result.Result.AudioTracks) != 2 || result.Result.Edit == nil || len(stub.calls) != calls+2 {
				t.Fatal("combined execution", err)
			}
			if !strings.Contains(stub.calls[calls+1], "对白") || strings.Contains(stub.calls[calls+1], "慢") {
				t.Fatal("narrated instructions")
			}
		}
		attempts, err := reg.CutAttempts(hold.TaskID)
		if err != nil || len(attempts) != 3 {
			t.Fatal("replayed audio", err)
		}
	})
}

type hh27Transport struct {
	calls   []string
	replace func()
	fault   error
}

func (s *hh27Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	if r.Header.Get("Authorization") != "Bearer synthetic-test-only" || !strings.HasSuffix(r.URL.Host, ".invalid") {
		return nil, fmt.Errorf("unexpected target")
	}
	s.calls = append(s.calls, r.URL.Host+" "+string(b))
	if s.fault != nil {
		return nil, s.fault
	}
	if s.replace != nil {
		fn := s.replace
		s.replace = nil
		fn()
	}
	code := 200
	var out []byte
	switch r.URL.Path {
	case "/audio/transcriptions":
		out = []byte(`{"text":"transcribed"}`)
	case "/audio/speech":
		out = hh27WAV()
	case "/chat/completions":
		text := "ready"
		switch {
		case bytes.Contains(b, []byte("vision-old")):
			text = "seen"
		case bytes.Contains(b, []byte("copywrite-old")), bytes.Contains(b, []byte("copywrite-new")):
			text = `{"cuts":[{"mediaId":"src","durationUs":1000000}]}`
		case bytes.Contains(b, []byte("agent-old")):
			text = `{"clipId":"piece","toUs":500000}`
		case r.URL.Host == "alpha.invalid":
			code = 429
		}
		out, _ = json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}}})
	default:
		return nil, fmt.Errorf("unexpected protocol")
	}
	return &http.Response{StatusCode: code, Header: http.Header{"X-Request-Id": {fmt.Sprintf("receipt-%d", len(s.calls))}}, Body: io.NopCloser(bytes.NewReader(out))}, nil
}
func hh27WAV() []byte {
	b := make([]byte, 32044)
	copy(b, "RIFF0000WAVEfmt ")
	copy(b[36:], "data")
	for pos, v := range map[int]uint32{4: 32036, 16: 16, 20: 65537, 24: 16000, 28: 32000, 32: 16<<16 | 2, 40: 32000} {
		binary.LittleEndian.PutUint32(b[pos:], v)
	}
	b[44] = 120
	return b
}
