package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

func TestHH04ScopedAdmin(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	cfg := AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), PublicURL: "https://test.invalid"}
	app, err := BuildApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if app != nil {
			app.Shutdown()
		}
	}()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, rootID := bootstrapAdminHelper(t, app, srv.URL, "access_root", "Root#2026!")
	agent, id := seedSiteMember(t, app, "access_staff", "Staff#2026!", "PRIVATE-actor")
	_, target := seedSiteMember(t, app, "access_client", "Client#2026!", "PRIVATE-client")
	call := func(token, method, path, body, reason string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Reason", reason)
		req.Header.Set("X-Role", "super")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, status)
		}
		if path == adminaccess.Export && status == 200 && w.Header().Get("Content-Disposition") == "" {
			t.Fatal("not an attachment")
		}
		return w.Body.String()
	}
	assign := func(role string) {
		t.Helper()
		call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"reassignment"}`, id, role), "", 200)
	}
	call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"super","reason":"reassignment"}`, id), "", 400)
	call(agent, "GET", adminaccess.Self, "", "", 403)
	assign("support")
	const sessions = "/api/v1/webmaster/support/sessions"
	call(agent, "GET", sessions, "", "", 200)
	call(agent, "GET", "/api/v1/webmaster/users/board", "", "", 200)
	call(agent, "PUT", adminaccess.Roles, `{"role":"finance"}`, "billing", 403)
	const grant = "/api/v1/admin/membership/grant"
	const portal = "/api/v1/portal/admin/membership/grant"
	body := fmt.Sprintf(`{"userId":%q,"points":12,"note":"PRIVATE-note"}`, target)
	before, _, ledger, _ := app.Membership.GetState(target)
	for _, path := range []string{grant, portal, "/api/v1/membership/redeem/generate", "/api/v1/admin/teams/grant", "/api/v1/admin/users/create", "/api/v1/site-admin/users/action", "/api/v1/webmaster/announcements"} {
		call(agent, "POST", path, body, "billing", 403)
	}
	for _, path := range []string{"/api/v1/admin/ai-gateway/config", "/api/v1/portal/admin/oauth-config", "/api/v1/portal/admin/email-config", "/api/v1/site-admin/payment-destinations", "/api/v1/cut/admin/routes", "/api/v1/cut/admin/channels", "/api/v1/cut/admin/channels/PRIVATE-path", adminaccess.Audit, adminaccess.Export} {
		call(agent, "GET", path+"?extra=PRIVATE-query", "", "", 403)
	}
	after, _, rows, _ := app.Membership.GetState(target)
	if before.TotalAvailableMicros() != after.TotalAvailableMicros() || len(ledger) != len(rows) {
		t.Fatal("denied operation mutated balance")
	}
	assign("finance")
	call(agent, "GET", sessions, "", "", 403)
	call(agent, "POST", grant, body, "PRIVATE-reason", 400)
	call(agent, "POST", grant, body, "billing", 200)
	call(agent, "POST", portal, body, "correction", 200)
	after, _, rows, _ = app.Membership.GetState(target)
	if after.TotalAvailableMicros()-before.TotalAvailableMicros() != 24000000 || len(rows)-len(ledger) != 2 {
		t.Fatal("two recorded grants expected")
	}
	assign("ai")
	call(agent, "GET", "/api/v1/cut/admin/edit-skills", "", "", 200)
	call(agent, "GET", "/api/v1/cut/admin/channels", "", "", 200)
	call(agent, "POST", grant, body, "billing", 403)
	assign("release")
	call(agent, "GET", "/api/v1/site-admin/releases", "", "", 200)
	call(agent, "GET", "/api/v1/cut/admin/channels", "", "", 403)
	assign("content")
	call(agent, "POST", "/api/v1/webmaster/announcements", `{"title":"PRIVATE-title","content":"PRIVATE-body","published":false}`, "publishing", 200)
	call(root, "GET", "/api/v1/webmaster/dashboard", "", "", 200)
	for _, path := range []string{adminaccess.Audit, adminaccess.Export} {
		raw := call(root, "GET", path+"?pageSize=100", "", "", 200)
		if !strings.Contains(raw, `"after":"draft"`) {
			t.Fatal("missing announcement state")
		}
		if strings.Contains(raw, "PRIVATE") || strings.Contains(raw, agent) || strings.Contains(raw, root) {
			t.Fatal("audit contains private data")
		}
		var result struct{ Items []adminaccess.Entry }
		if err := json.Unmarshal([]byte(raw), &result); err != nil {
			t.Fatal(err)
		}
		var grants, denials, changes int
		for _, e := range result.Items {
			if e.Actor == id && e.Status == 403 {
				denials++
			}
			if e.Actor == id && e.Diff.TargetID == target && e.Diff.Points == 12 && e.Status == 200 {
				grants++
			}
			if e.Actor == rootID && e.Diff.Before == "support" && e.Diff.After == "finance" && e.Diff.TargetID == id && e.Reason == "reassignment" {
				changes++
			}
		}
		if grants != 2 || denials < 10 || changes != 1 {
			t.Fatalf("audit totals %d/%d/%d", grants, denials, changes)
		}
	}
	srv.Close()
	app.Shutdown()
	app, err = BuildApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, agent, err = app.Auth.Login("access_staff", "Staff#2026!")
	if err != nil {
		t.Fatal(err)
	}
	_, root, err = app.Auth.Login("access_root", "Root#2026!")
	if err != nil {
		t.Fatal(err)
	}
	call(agent, "GET", "/api/v1/webmaster/announcements", "", "", 200)
	if !strings.Contains(call(root, "GET", adminaccess.Audit+"?pageSize=100", "", "", 200), `"pointsDelta":12`) {
		t.Fatal("lost audit")
	}
	assign("none")
	call(agent, "GET", "/api/v1/webmaster/announcements", "", "", 403)
	if err := app.adminAccess.Close(); err != nil {
		t.Fatal(err)
	}
	call(root, "POST", grant, body, "billing", 503)
	final, _, _, _ := app.Membership.GetState(target)
	if final.TotalAvailableMicros() != after.TotalAvailableMicros() {
		t.Fatal("grant without audit")
	}
}
