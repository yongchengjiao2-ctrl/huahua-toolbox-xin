package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestHH09ManualWallet(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir(), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if _, err = app.Auth.EnsureBootstrapAdmin("testroot", "Test#2026!"); err != nil {
		t.Fatal(err)
	}
	u, token, err := app.Auth.Register("manual_client", "Test#2026!", "A")
	if err != nil {
		t.Fatal(err)
	}
	v, other, err := app.Auth.Register("manual_other", "Test#2026!", "B")
	if err != nil {
		t.Fatal(err)
	}
	enabled, contact := true, "staff@example.invalid"
	if _, err = app.Membership.UpdateCatalogConfig(membership.CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, "test"); err != nil {
		t.Fatal(err)
	}
	app.Membership.EnsureUserAccount(u.ID, "A")
	before := app.Membership.AdminWallet(u.ID)
	_, _, entries, _ := app.Membership.GetState(u.ID)
	call := func(tok, path, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: want %d got %d %s", path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const web = "/api/v1/portal/pay/"
	const desktop = "/api/v1/membership/order/"
	body := fmt.Sprintf(`{"channel":"manual","provider":"manual","productId":"pack_30","requestId":"key1","amountFen":1,"userId":%q}`, v.ID)
	call("", web+"create", body, 401)
	parse := func(raw string) membership.RechargeOrder {
		t.Helper()
		var response struct {
			Order membership.RechargeOrder `json:"order"`
		}
		if err := json.Unmarshal([]byte(raw), &response); err != nil {
			t.Fatal(err)
		}
		o := response.Order
		if o.UserID != u.ID || o.ID == "" || o.MerchantOrderNo == "" || o.AdminContact != contact || o.AmountFen != 3000 || o.PayCodeURL != "" {
			t.Fatalf("%+v", o)
		}
		return o
	}
	o := parse(call(token, web+"create", body, 200))
	if o.Status != "pending" || parse(call(token, desktop+"create", body, 200)).ID != o.ID {
		t.Fatal("create replay")
	}
	action := func(o membership.RechargeOrder, name string) string {
		return fmt.Sprintf(`{"userId":%q,"orderId":%q,"action":%q}`, u.ID, o.ID, name)
	}
	query := web + "order?orderNo=" + o.MerchantOrderNo
	call(other, query, "", 404)
	call(other, web+"order", action(o, "report"), 404)
	call(other, desktop+"manual", action(o, "cancel"), 404)
	call(other, "/api/v1/payment/orders/"+o.ID, "", 404)
	call("", "/api/v1/payment/go/"+o.MerchantOrderNo+"?format=json", "", 404)
	if strings.Contains(call(other, "/api/v1/membership/state?userId="+u.ID, "", 200), o.ID) {
		t.Fatal("foreign order in wallet")
	}
	if _, _, err = app.Membership.ConfirmPaymentCallback(o.ID, "not-a-payment"); err == nil {
		t.Fatal("manual gateway credit")
	}
	reported := parse(call(token, desktop+"manual", action(o, "report"), 200))
	replay := parse(call(token, web+"order", action(o, "report"), 200))
	if reported.Status != "pending_review" || reported.ReportedAt == nil || !reported.ReportedAt.Equal(*replay.ReportedAt) {
		t.Fatal("report replay")
	}
	call(token, web+"order", action(o, "cancel"), 409)
	if !strings.Contains(call(token, query, "", 200), "pending_review") {
		t.Fatal("portal status")
	}
	second := parse(call(token, desktop+"create", strings.Replace(body, "key1", "key2", 1), 200))
	if second.ID == o.ID || second.MerchantOrderNo == o.MerchantOrderNo {
		t.Fatal("duplicate order")
	}
	for _, path := range []string{web + "order", desktop + "manual"} {
		cancelled := parse(call(token, path, action(second, "cancel"), 200))
		if cancelled.Status != "cancelled" || cancelled.CancelledAt == nil {
			t.Fatal("not cancelled")
		}
	}
	call(token, web+"order", action(second, "report"), 409)
	for _, path := range []string{"/api/v1/portal/billing/statement", "/api/v1/membership/state"} {
		raw := call(token, path, "", 200)
		if !strings.Contains(raw, o.ID) || !strings.Contains(raw, second.ID) || !strings.Contains(raw, "cancelled") {
			t.Fatal(path)
		}
	}
	after := app.Membership.AdminWallet(u.ID)
	_, _, current, _ := app.Membership.GetState(u.ID)
	if before.Reconciliation.Closing != after.Reconciliation.Closing || after.Reconciliation.ReceivedFen != 0 || len(entries) != len(current) {
		t.Fatal("manual balance changed")
	}
}
