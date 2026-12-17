package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/membership"
)

func TestHH11WalletAudit(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "adjust_root", "Root#2026!")
	staff, id := seedSiteMember(t, app, "adjust_staff", "Staff#2026!", "Staff")
	user, uid := seedSiteMember(t, app, "adjust_user", "User#2026!", "User")
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Admin-Reason", "billing")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s want %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	assign := func(role string) {
		call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"reassignment"}`, id, role), 200)
	}
	const path = adminaccess.WalletChanges
	grant := fmt.Sprintf(`{"userId":%q,"kind":"support_compensation","micros":1234567,"note":"PRIVATE-note","requestId":"unique"}`, uid)
	call(user, "POST", path, grant, 403)
	assign("support")
	call(staff, "POST", path, grant, 403)
	assign("finance")
	for _, old := range []string{"/api/v1/admin/membership/grant", "/api/v1/portal/admin/membership/grant"} {
		call(staff, "POST", old, `{"userId":"unknown","points":9}`, 400)
		call(staff, "POST", old, fmt.Sprintf(`{"userId":%q,"points":9,"kind":"cash_refund"}`, uid), 400)
		call(staff, "POST", old, fmt.Sprintf(`{"userId":%q,"points":9}`, uid), 200)
	}
	call(staff, "POST", path, grant, 200)
	if !strings.Contains(call(staff, "POST", path, grant, 200), `"replay":true`) {
		t.Fatal("grant replay")
	}
	enabled, contact := true, "sample"
	if _, err = app.Membership.UpdateCatalogConfig(membership.CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, "test"); err != nil {
		t.Fatal(err)
	}
	item, err := app.Membership.ReviewManual(id, membership.ReviewRequest{Action: "direct", UserID: uid, ProductID: "pack_30", ReceivedFen: 3000, Channel: "bank_transfer", TradeNo: "fixture-in", ReceivedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Sources []membership.RefundSource `json:"sources"`
	}
	if err = json.Unmarshal([]byte(call(staff, "GET", path+"?userId="+uid, "", 200)), &data); err != nil || len(data.Sources) != 1 || data.Sources[0].CashFen != 3000 {
		t.Fatal(data, err)
	}
	refund := fmt.Sprintf(`{"userId":%q,"kind":"cash_refund","refundFen":101,"refundNo":"PRIVATE-refund","sourceLedgerId":%q,"requestId":"cash1","note":"PRIVATE-note"}`, uid, data.Sources[0].LedgerID)
	call(staff, "POST", path, refund, 200)
	call(staff, "POST", path, refund, 200)
	if app.Membership.AdminWallet(uid).Reconciliation.NetReceivedFen != 2899 {
		t.Fatal("refund replay")
	}
	audit := call(root, "GET", adminaccess.Audit+"?pageSize=100", "", 200)
	if strings.Contains(audit, "PRIVATE") || strings.Count(audit, `"refundFen":101`) != 1 || strings.Count(audit, `"pointsDelta":9`) != 2 || !strings.Contains(audit, item.Order.ID) || !strings.Contains(audit, `"deltaMicros":1234567`) {
		t.Fatal("incomplete or unredacted audit")
	}
	ledger := call(staff, "GET", "/api/v1/webmaster/users/workspace?section=ledger&userId="+uid, "", 200)
	if !strings.Contains(ledger, `"before":`) || !strings.Contains(ledger, `"after":`) || !strings.Contains(ledger, `"refundFen":101`) || strings.Contains(ledger, "PRIVATE") {
		t.Fatal("ledger projection")
	}
}
