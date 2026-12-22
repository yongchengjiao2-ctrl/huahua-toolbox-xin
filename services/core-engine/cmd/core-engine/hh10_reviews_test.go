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

func TestHH10ReviewPermissions(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "finance_root", "Root#2026!")
	actor, id := seedSiteMember(t, app, "finance_staff", "Staff#2026!", "Staff")
	user, uid := seedSiteMember(t, app, "finance_client", "Client#2026!", "Client")
	enabled, contact := true, "private-contact"
	if _, err = app.Membership.UpdateCatalogConfig(membership.CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, "test"); err != nil {
		t.Fatal(err)
	}
	o, err := app.Membership.CreateManualOrder(uid, "pack_30", "web", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = app.Membership.ApplyManualAction(uid, o.ID, "report"); err != nil {
		t.Fatal(err)
	}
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
	readWallet := func() membership.UserMembershipState {
		t.Helper()
		raw := call(user, "GET", "/api/v1/membership/state?history=1", "", 200)
		var state struct {
			User membership.UserMembershipState
		}
		if json.Unmarshal([]byte(raw), &state) != nil || state.User.UserID != uid {
			t.Fatal("wallet owner")
		}
		return state.User
	}
	before := readWallet()
	const path = adminaccess.ManualReviews
	input := fmt.Sprintf(`{"action":"confirm","orderId":%q,"channel":"alipay","receivedAt":%q,"tradeNo":"PRIVATE-reference","receivedFen":3000}`, o.ID, time.Now().UTC().Format(time.RFC3339))
	call(user, "GET", path, "", 403)
	assign("support")
	call(actor, "POST", path, input, 403)
	assign("finance")
	if raw := call(actor, "GET", path, "", 200); !strings.Contains(raw, o.ID) || !strings.Contains(raw, `"pending":1`) {
		t.Fatal("missing queue")
	}
	call(actor, "POST", path, `{"action":"confirm","screenshot":"test"}`, 400)
	call(actor, "POST", path, strings.Replace(input, "3000}", "30.01}", 1), 400)
	call(actor, "POST", path, strings.Replace(input, "3000}", "30}", 1), 409)
	call(actor, "POST", path, `{"action":"direct","userId":"nonexistent"}`, 400)
	result := call(actor, "POST", path, input, 200)
	if !strings.Contains(result, `"actorId":"`+id+`"`) || !strings.Contains(result, `"status":"credited"`) {
		t.Fatal(result)
	}
	if !strings.Contains(call(actor, "POST", path, input, 200), `"replay":true`) {
		t.Fatal("retry")
	}
	if !strings.Contains(call(actor, "GET", path+"?count=1", "", 200), `"pending":0`) {
		t.Fatal("still pending")
	}
	after := readWallet()
	wallet := app.Membership.AdminWallet(uid)
	credited := after.TopupAvailableMicros - before.TopupAvailableMicros
	gift := after.GiftBalanceFen - before.GiftBalanceFen
	if credited != 330*membership.MicrocreditScale || gift != 300 || after.TopupAvailableMicros != wallet.Topup || wallet.Reconciliation.ReceivedFen != 3000 || len(wallet.Reconciliation.Issues) != 0 {
		t.Fatal("manual wallet mismatch", credited, gift)
	}
	t.Logf("receivedFen=%d giftFen=%d creditedMicros=%d after replay", wallet.Reconciliation.ReceivedFen, gift, credited)
	audit := call(root, "GET", adminaccess.Audit, "", 200)
	if !strings.Contains(audit, o.ID) || !strings.Contains(audit, `"receivedFen":3000`) || strings.Contains(audit, "PRIVATE-reference") || strings.Contains(audit, contact) {
		t.Fatal("audit diff unsafe or absent")
	}
}
