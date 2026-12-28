package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

func TestHH33BusinessReport(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	web := resolveCanonicalWebDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, false, false)
	must(err)
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, actor := bootstrapAdminHelper(t, app, srv.URL, "report_root", "Test#2026!")
	user, uid := seedSiteMember(t, app, "report_user", "Test#2026!", "Member")
	finance, fid := seedSiteMember(t, app, "report_finance", "Test#2026!", "Finance")
	call := func(token, method, path, body string, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Admin-Reason", "billing")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"finance","reason":"onboarding"}`, fid), 200)
	call(user, "GET", adminaccess.BusinessReport, "", 403)
	call(finance, "GET", adminaccess.BusinessReport+"?from=2026-02-01&to=2026-01-30", "", 400)
	today := time.Now().In(time.FixedZone("CST", 8*3600)).Format(time.DateOnly)
	path := adminaccess.BusinessReport + "?userId=" + url.QueryEscape(uid) + "&from=" + today + "&to=" + today
	report := func(extra string) businessSummary {
		t.Helper()
		raw := call(finance, "GET", path+extra, "", 200)
		if strings.Contains(raw, "PRIVATE") {
			t.Fatal("private data leaked")
		}
		var v businessSummary
		must(json.Unmarshal([]byte(raw), &v))
		return v
	}
	w := app.Membership
	enabled, contact := true, "test@example.invalid"
	_, err = w.UpdateCatalogConfig(membership.CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, actor)
	must(err)
	order, err := w.CreateManualOrder(uid, "pack_30", "web", "")
	must(err)
	_, err = w.ApplyManualAction(uid, order.ID, "report")
	must(err)
	_, err = w.ReviewManual(actor, membership.ReviewRequest{Action: "confirm", OrderID: order.ID, Channel: "wechat_native", TradeNo: "PRIVATE-demo", ReceivedFen: order.AmountFen, ReceivedAt: time.Now().UTC()})
	must(err)
	_, _, err = w.ChangeWallet(actor, membership.WalletChange{RequestID: "cash", UserID: uid, Kind: "cash_refund", SourceID: w.RefundSources(uid)[0].LedgerID, RefundFen: 101, RefundNo: "mock", Note: "PRIVATE"})
	must(err)
	_, _, err = w.ChangeWallet(actor, membership.WalletChange{RequestID: "gift", UserID: uid, Kind: "promotion", Micros: 2000001, Note: "PRIVATE"})
	must(err)
	before := report("")
	if before.ReceivedFen != 3000 || before.RefundFen != 101 || before.GiftMicros < 2000001 || before.Charged != 0 || before.IncomeFen == nil || *before.IncomeFen != 0 {
		t.Fatal(before)
	}
	task, err := w.ConfirmCut(uid, "request", "quote", "digest", 7000000, func(membership.PricingAccount, time.Time) (membership.CutTaskBinding, error) {
		return membership.CutTaskBinding{RequestDigest: "digest", FeatureID: "cut.title", ConfigHash: "archive", PriceJSON: "{}", Final: 7000000}, nil
	})
	must(err)
	if v := report(""); v.Charged != 0 || v.Frozen != 7000000 {
		t.Fatal(v)
	}
	now := time.Now().UTC()
	must(app.applications.SaveAttempt(task.TaskID, catalog.Attempt{Number: 1, Model: "model-a", Status: "success", Started: now, Finished: &now, Account: "PRIVATE"}))
	done, err := w.FinalizeCut(uid, task.TaskID, "applied")
	must(err)
	const filter = "&appId=cut&model=model-a"
	v := report(filter)
	if v.Total != 2 || v.Calls != 1 || v.CostFen != nil || v.GrossFen != nil || v.Charged != 7000000 || v.ReceivedFen != 0 || v.WalletIncluded {
		t.Fatal(v)
	}
	if report("&appId=canvas").Total != 0 || report("&model=other").Total != 0 {
		t.Fatal("scope leak")
	}
	reconcile := func(rev, net int) {
		body := fmt.Sprintf(`{"receiptId":"task:%s:1","costFen":75,"netFen":%d,"reference":"test","rev":%d}`, task.TaskID, net, rev)
		call(root, "PUT", "/api/v1/cut/admin/operations?date="+today, body, 200)
	}
	reconcile(0, 250)
	if v := report(filter); v.GrossFen == nil || *v.GrossFen != 175 || *v.CostFen != 75 {
		t.Fatal(v)
	}
	_, _, err = w.ChangeWallet(actor, membership.WalletChange{RequestID: "return", UserID: uid, Kind: "points_refund", Micros: 1000000, SourceID: done.LedgerID, Note: "PRIVATE"})
	must(err)
	if v := report(filter); v.GrossFen != nil || v.NetMicros != 6000000 || v.Returned != 1000000 {
		t.Fatal(v)
	}
	reconcile(1, 211)
	v = report("")
	if v.GrossFen == nil || *v.GrossFen != 136 || *v.IncomeFen != 211 || v.Available != before.Available-6000000 || v.Frozen != 0 {
		t.Fatal(v)
	}
	price := configdraft.TaskPrice{Input: configdraft.TaskInput{Hash: "mixed"}, Steps: []pricing.Quote{
		{Selection: pricing.Selection{AppID: "cut", FeatureID: "cut.title"}, UserID: uid, Final: 2000000},
		{Selection: pricing.Selection{AppID: "cut", FeatureID: "cut.vision"}, UserID: uid, Final: 3000000},
	}}
	raw, err := json.Marshal(price)
	must(err)
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	second, err := w.ConfirmCut(uid, "request2", "quote2", digest, 5000000, func(membership.PricingAccount, time.Time) (membership.CutTaskBinding, error) {
		return membership.CutTaskBinding{RequestDigest: digest, FeatureID: "cut.title", ConfigHash: "mixed", PriceJSON: string(raw), Final: 5000000}, nil
	})
	must(err)
	for i, model := range []string{"failed", "model-b", "model-c"} {
		a := catalog.Attempt{Number: i + 1, Model: model, Status: "success", Feature: "cut.title", Started: now, Finished: &now}
		if i == 0 {
			a.Status = "failed"
		}
		if i == 2 {
			a.Feature = "cut.vision"
		}
		must(app.applications.SaveAttempt(second.TaskID, a))
	}
	_, err = w.FinalizeCut(uid, second.TaskID, "applied")
	must(err)
	for model, amount := range map[string]int64{"failed": 0, "model-b": 2000000, "model-c": 3000000} {
		if row := report("&appId=cut&model=" + model); row.Calls != 1 || row.Charged != amount || row.CostFen != nil {
			t.Fatal(model, row)
		}
	}
	if all := report("&appId=cut"); all.NetMicros != 11000000 || all.KnownCostFen != 75 || all.CostFen != nil || all.GrossFen != nil {
		t.Fatal(all)
	}
	path = strings.ReplaceAll(path, today, "2001-01-01")
	if report(filter).Total != 0 {
		t.Fatal("out of range")
	}
}
