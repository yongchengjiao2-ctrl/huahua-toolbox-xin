package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/membership"
)

// UI-05: business-report groupBy=day is read-only and additive. Without the
// parameter the response keeps its old shape; with it, Days[] repeats the same
// totals per Beijing day and adds up to the range totals.
func TestUI05BusinessReportGroupByDay(t *testing.T) {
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
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	must(err)
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, actor := bootstrapAdminHelper(t, app, srv.URL, "ui05_root", "Test#2026!")
	_, uid := seedSiteMember(t, app, "ui05_user", "Test#2026!", "Member")
	call := func(path string, code int) string {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+root)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	w := app.Membership
	enabled, contact := true, "test@example.invalid"
	_, err = w.UpdateCatalogConfig(membership.CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, actor)
	must(err)
	order, err := w.CreateManualOrder(uid, "pack_30", "web", "")
	must(err)
	_, err = w.ApplyManualAction(uid, order.ID, "report")
	must(err)
	_, err = w.ReviewManual(actor, membership.ReviewRequest{Action: "confirm", OrderID: order.ID, Channel: "wechat_native", TradeNo: "ui05-demo", ReceivedFen: order.AmountFen, ReceivedAt: time.Now().UTC()})
	must(err)
	_, _, err = w.ChangeWallet(actor, membership.WalletChange{RequestID: "cash", UserID: uid, Kind: "cash_refund", SourceID: w.RefundSources(uid)[0].LedgerID, RefundFen: 500, RefundNo: "mock", Note: "ui05"})
	must(err)

	zone := time.FixedZone("CST", 8*3600)
	today := time.Now().In(zone).Format(time.DateOnly)
	from := time.Now().In(zone).AddDate(0, 0, -2).Format(time.DateOnly)
	base := adminaccess.BusinessReport + "?from=" + from + "&to=" + today

	plain := call(base, 200)
	if strings.Contains(plain, `"Days"`) {
		t.Fatal("old response must not change without groupBy", plain)
	}
	var total, grouped businessSummary
	must(json.Unmarshal([]byte(plain), &total))
	raw := call(base+"&groupBy=day", 200)
	must(json.Unmarshal([]byte(raw), &grouped))
	// Same totals, same rows: the grouped call only adds Days.
	grouped.Days, grouped.Rows, total.Rows = nil, nil, nil
	a, _ := json.Marshal(total)
	b, _ := json.Marshal(grouped)
	if string(a) != string(b) {
		t.Fatalf("totals differ:\n%s\n%s", a, b)
	}
	must(json.Unmarshal([]byte(raw), &grouped))
	if len(grouped.Days) != 3 || grouped.Days[0].Day != from || grouped.Days[2].Day != today {
		t.Fatalf("days = %+v", grouped.Days)
	}
	var recv, refund, charged int64
	calls := 0
	for _, d := range grouped.Days {
		recv += d.ReceivedFen
		refund += d.RefundFen
		charged += d.Charged
		calls += d.Calls
		if d.IncomeFen == nil || d.CostFen == nil || d.GrossFen == nil {
			t.Fatalf("day %s has unknown income/cost without calls: %+v", d.Day, d)
		}
	}
	if recv != total.ReceivedFen || refund != total.RefundFen || charged != total.Charged || calls != total.Calls || recv != 3000 || refund != 500 {
		t.Fatalf("days do not add up: recv %d refund %d, total %+v", recv, refund, total)
	}
	if grouped.Days[2].ReceivedFen != 3000 {
		t.Fatalf("today = %+v", grouped.Days[2])
	}
	for _, k := range []string{"ReceivedFen", "RefundFen", "Charged", "Returned", "Calls", "IncomeFen", "CostFen", "GrossFen"} {
		if !strings.Contains(raw, `"`+k+`"`) {
			t.Fatal("missing", k)
		}
	}
	// Wallet section adds the paid / gift split next to the two old buckets.
	var ws struct {
		Wallet map[string]int64 `json:"wallet"`
	}
	walletRaw := call(workspacePath+"?userId="+uid+"&section=wallet", 200)
	if err := json.Unmarshal([]byte(walletRaw), &ws); err != nil {
		// reconciliation is an object; decode the numbers only.
		var loose struct {
			Wallet map[string]json.RawMessage `json:"wallet"`
		}
		must(json.Unmarshal([]byte(walletRaw), &loose))
		ws.Wallet = map[string]int64{}
		for k, v := range loose.Wallet {
			var n int64
			if json.Unmarshal(v, &n) == nil {
				ws.Wallet[k] = n
			}
		}
	}
	wv := ws.Wallet
	// pack_30 = 300 paid + 30 bonus; ¥5 of ¥30 refunded leaves 300 × 25/30 = 250 cash-backed.
	if wv["paidMicros"] != 250*membership.MicrocreditScale || wv["paidMicros"]+wv["giftMicros"] != wv["subscriptionMicros"]+wv["topupMicros"] {
		t.Fatalf("wallet split = %s", walletRaw)
	}
	call(base+"&groupBy=week", 400)
	long := time.Now().In(zone).AddDate(-2, 0, 0).Format(time.DateOnly)
	call(adminaccess.BusinessReport+"?from="+long+"&to="+today+"&groupBy=day", 400)
	// The ledger CSV view ignores groupBy and keeps its format.
	r := httptest.NewRequest("GET", base+"&view=ledger&format=csv&groupBy=day", nil)
	r.Header.Set("Authorization", "Bearer "+root)
	rec := httptest.NewRecorder()
	app.Handler.ServeHTTP(rec, r)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatal("csv", rec.Code, rec.Header())
	}
}
