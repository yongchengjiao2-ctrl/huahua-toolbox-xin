package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

func TestHH30Orders(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	must(err)
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, actor := bootstrapAdminHelper(t, app, srv.URL, "trace_root", "Test#2026!")
	member, uid := seedSiteMember(t, app, "trace_user_a", "Test#2026!", "用户A")
	finance, fid := seedSiteMember(t, app, "trace_finance", "Test#2026!", "财务")
	httpCall := func(token, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		raw := w.Body.String()
		if w.Code != status {
			t.Fatal(path, w.Code, status, raw)
		}
		if path == "/api/v1/cut/admin/channels" {
			return raw
		}
		for _, secret := range []string{"PRIVATE", "synthetic-test-only", "apiKey", "credentialVersion", "inputHash", "https://beta.invalid"} {
			if strings.Contains(raw, secret) {
				t.Fatal("leaked", secret)
			}
		}
		return raw
	}
	httpCall(root, "PUT", "/api/v1/webmaster/roles", fmt.Sprintf(`{"userId":%q,"role":"finance","reason":"onboarding"}`, fid), 200)
	httpCall(root, "PUT", "/api/v1/cut/admin/channels", `{"id":"channel-beta","name":"隔离渠道","directory":"manual","baseUrl":"https://beta.invalid","models":[],"rev":0}`, 200)
	w := app.Membership
	w.SetFirstMonthFreeNoPoints(false)
	_, err = w.AdminGrantUserCredits(uid, 100, 0, "fixture", actor)
	must(err)
	_, err = w.AdminGiftMonth(uid, "fixture", actor, time.Now())
	must(err)
	reg, err := catalog.OpenRegistry(dir)
	must(err)
	defer reg.Close()
	stub := &hh27Transport{}
	gateway := cutgw.New(app.CutGateway.Store(), cutgw.RouteOptions{Client: &http.Client{Transport: stub}, Billing: cutgw.MembershipBilling{E: w}})
	svc := &configdraft.TaskQuotes{Service: configdraft.Service{Prices: pricing.Service{Users: app.Auth, Gateway: gateway, Members: w, Access: app.Entitlement, Registry: reg}}}
	const feature = "cut.title"
	publish := func(rev, amount int64, name, model string) string {
		price := amount * 1000000
		r, err := gateway.Store().Upsert(cutgw.Route{ID: "title.beta", ChannelID: "channel-beta", BaseURL: "https://beta.invalid", Model: model, Kind: "chat", Unit: "次", Capability: "title", Price: float64(amount), Enabled: true, APIKey: "synthetic-test-only"})
		must(err)
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: feature}, false)[0]
		f.Name = name
		step := cutgw.FrozenStep{ID: "title-step", FeatureID: feature, Primary: cutgw.FrozenTarget{Route: r, Protocol: "chat"}, Skills: []cutgw.SkillRef{{ID: "write-title", Version: 2}}, Prompt: "PRIVATE", OnFailure: "stop"}
		cfg := pricing.Config{Plans: w.PricingPlans(), ToolID: "huahua-edit", Rule: catalog.PriceRule{AppID: "cut", FeatureID: feature, Unit: r.Unit, Base: &price, Members: catalog.PriceAmounts{string(w.PricingAccount(uid, time.Now()).Plan.ID): price}}, Models: []cutgw.PriceSource{{ID: r.ID, Unit: r.Unit, Micros: price, Enabled: true}}, Schemes: []cutgw.PriceScheme{{ID: "talk-clear", Enabled: true, ServiceIDs: []string{r.ID}}}}
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: f}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "0.1.0", Features: []string{feature}}, Workflow: cutgw.FrozenWorkflow{Plan: cutgw.SkillRef{ID: "talk-clear", Name: name + "方案", Version: rev + 1}, Steps: []cutgw.FrozenStep{step}}, Prices: map[string]configdraft.Price{r.ID: {Rate: price, Config: cfg}}}
		b, err := json.Marshal(d)
		must(err)
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		must(reg.StoreCompiled("cut", feature, "talk-clear", hash, b))
		must(svc.Activate("cut", rev, []string{hash}))
		return hash
	}
	var first membership.CutTaskBinding
	var tasks []string
	day := time.Now().In(time.FixedZone("CST", 8*3600)).Format(time.DateOnly)
	amounts := []int64{50, 20, 15, 15}
	for i, amount := range amounts {
		hash := publish(int64(i), amount, "原始标题", "title-old")
		in := cutjob.Input{Project: fmt.Sprintf("PRIVATE-project-%d", i), Script: "PRIVATE"}
		q, err := svc.Quote(uid, configdraft.TaskInput{ProjectID: in.Project, InputHash: cutjob.Hash(in), Hash: hash, Characters: 7, Client: configdraft.Client{Schema: 1, Version: "0.1.0", Features: []string{feature}}})
		must(err)
		if q.Final != amount*1000000 {
			t.Fatal(q.Final)
		}
		task, err := svc.Confirm(uid, configdraft.TaskConfirmation{QuoteID: q.QuoteID, RequestID: "request_" + q.QuoteID, RequestDigest: q.RequestDigest, Accepted: &q.Final})
		must(err)
		out, err := svc.Execute(context.Background(), uid, cutjob.Request{Task: task.TaskID, Input: in})
		must(err)
		must(svc.Acknowledge(uid, cutjob.Ack{Task: task.TaskID, Project: in.Project, Rev: 1, Digest: cutjob.Hash(out)}))
		tasks = append(tasks, task.TaskID)
		if i == 0 {
			first, _ = w.CutTask(uid, task.TaskID)
		}
	}
	publish(4, 99, "新标题", "title-new")
	const path = "/api/v1/webmaster/cut-orders?"
	httpCall(member, "GET", path+"userId="+uid, "", 403)
	httpCall(finance, "GET", path+"userId="+fid+"&id="+first.TaskID, "", 404)
	httpCall(root, "GET", path, "", 400)
	list := httpCall(finance, "GET", path+"userId="+uid, "", 200)
	var summary struct{ Total, Charged, Returned, Net int64 }
	must(json.Unmarshal([]byte(list), &summary))
	if summary.Total != 4 || summary.Net != 100000000 || summary.Charged != summary.Net || summary.Returned != 0 || len(stub.calls) != 4 {
		t.Fatal(summary)
	}
	for _, id := range []string{first.TaskID, first.ReservationID, first.Settlement.LedgerID} {
		trace := httpCall(finance, "GET", path+"id="+id, "", 200)
		for _, value := range []string{first.TaskID, first.ReservationID, first.ConfigHash, "原始标题方案", "title-old", "channel-beta", "receipt-1", "step_done", "applied", "settled", "50000000", "write-title", "reserve", "settle"} {
			if !strings.Contains(trace, value) {
				t.Fatal("missing", value, trace)
			}
		}
		if strings.Contains(trace, "title-new") || strings.Contains(trace, "新标题") {
			t.Fatal("mutable history")
		}
	}
	if os.Getenv("HH30_BROWSER") == "1" {
		cmd := exec.Command("python", "testdata/hh30/orders.py", srv.URL, uid, first.ReservationID, first.TaskID, first.ConfigHash)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		must(cmd.Run())
	}
	// Attach isolated cost receipts after the price change, then reconcile by date and model.
	for i, id := range tasks {
		body := fmt.Sprintf(`{"receiptId":"task:%s:1","costFen":%d,"netFen":20,"reference":"fixture","rev":0}`, id, i+1)
		httpCall(root, "PUT", "/api/v1/cut/admin/operations?date="+day, body, 200)
	}
	reportPath := "/api/v1/webmaster/business-report?userId=" + uid + "&from=" + day + "&to=" + day + "&appId=cut&model=title-old"
	var report businessSummary
	must(json.Unmarshal([]byte(httpCall(finance, "GET", reportPath, "", 200)), &report))
	if report.Calls != 4 || report.CostFen == nil || *report.CostFen != 10 || report.Charged != summary.Charged {
		t.Fatalf("calls=%d known cost=%d charged=%d", report.Calls, report.KnownCostFen, report.Charged)
	}
	for i, id := range tasks {
		var cost, charged int64
		for _, row := range report.Rows {
			if row.Task == id {
				charged += row.Charged
				if row.CostFen != nil {
					cost += *row.CostFen
				}
			}
		}
		if cost != int64(i+1) || charged != amounts[i]*1000000 {
			t.Fatal("task mismatch", i, cost, charged)
		}
	}
	t.Logf("historical charges=%d calls=%d costFen=%d", report.Charged, report.Calls, *report.CostFen)
	refund, _, err := w.ChangeWallet(actor, membership.WalletChange{RequestID: "test-refund", UserID: uid, Kind: "points_refund", SourceID: first.Settlement.LedgerID, Micros: 3000000, Note: "PRIVATE"})
	must(err)
	trace := httpCall(root, "GET", path+"id="+refund.LedgerID, "", 200)
	if !strings.Contains(trace, first.ReservationID) || !strings.Contains(trace, "points_refund") || !strings.Contains(trace, first.Settlement.LedgerID) {
		t.Fatal("refund linkage")
	}
	must(json.Unmarshal([]byte(httpCall(root, "GET", path+"userId="+uid, "", 200)), &summary))
	if summary.Charged != 100000000 || summary.Net != 97000000 || summary.Returned != 3000000 {
		t.Fatal(summary)
	}
}
