package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/studio"
	"huahua-toolbox/core-engine/internal/webmaster"
)

func TestHH06Workspace(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	users, err := auth.NewService(dir, "server")
	must(err)
	user, _, err := users.Register("trace_client", "Test#2026!", "青竹用户")
	must(err)
	id := user.ID
	raw := fmt.Sprintf(`[{"id":"task-006","userId":%q,"channelId":"demo-ch","status":"succeeded","createdAt":"2026-12-01T00:00:00Z","prompt":"PRIVATE-prompt","mediaUrl":"PRIVATE-url"},{"id":"task-lost","status":"failed"}]`, id)
	must(os.WriteFile(filepath.Join(dir, "yingce_tasks_v6.json"), []byte(raw), 0600))
	web := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"})
	must(err)
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "nav_root", "Test#2026!")
	support, sid := seedSiteMember(t, app, "nav_support", "Test#2026!", "客服")
	finance, fid := seedSiteMember(t, app, "nav_finance", "Test#2026!", "财务")
	other, member, err := app.Auth.Register("empty_user", "Test#2026!", "空白用户")
	must(err)
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", path, w.Code, status)
		}
		if strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatal("raw data leaked")
		}
		return w.Body.String()
	}
	for actor, role := range map[string]string{sid: "support", fid: "finance"} {
		call(root, "PUT", "/api/v1/webmaster/roles", fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"onboarding"}`, actor, role), 200)
	}
	_, err = app.Membership.AdminGrantUserCredits(id, 36, 200, "PRIVATE-note", "test")
	must(err)
	order, err := app.Membership.CreateRechargeOrder(id, "pack_30", "local_sandbox")
	must(err)
	_, err = app.SiteAdmin.RecordLoginEvent(siteadmin.LoginAuditEvent{UserID: id, MachineID: "device-006", ClientSurface: "desktop_app", FailureReason: "PRIVATE-error"})
	must(err)
	_, _, err = app.Webmaster.EnsureSupportSession(webmaster.StartSessionInput{UserID: id, Username: user.Username, DisplayName: user.DisplayName})
	must(err)
	_, err = app.Studio.SubmitBugReport(studio.Actor{UserID: id, Username: user.Username}, studio.SubmitBugReportInput{Title: "反馈样本", Steps: "PRIVATE-steps"})
	must(err)
	_, err = app.Webmaster.PublishAnnouncement("test", webmaster.PublishAnnouncementInput{Title: "公开公告样本", Content: "本地演练"}, 0)
	must(err)
	get := func(token, q string) string { return call(token, "GET", workspacePath+"?"+q, "", 200) }
	for _, number := range []string{order.ID, order.MerchantOrderNo, "task-006"} {
		var result struct{ Owners map[string]bool }
		must(json.Unmarshal([]byte(get(support, "lookup="+url.QueryEscape(number))), &result))
		if len(result.Owners) != 1 || !result.Owners[id] {
			t.Fatal("owner mismatch")
		}
	}
	if !strings.Contains(get(root, "lookup=task-lost"), `"unlinked":true`) {
		t.Fatal("missing owner")
	}
	for section, expected := range map[string]string{"orders": order.MerchantOrderNo, "logins": "device-006", "tasks": "task-006", "wallet": "giftFen", "ledger": "admin_grant"} {
		q := "userId=" + id + "&section=" + section
		if !strings.Contains(get(finance, q), expected) {
			t.Fatal(section)
		}
		call(member, "GET", workspacePath+"?"+q, "", 403)
	}
	call(root, "GET", workspacePath+"?userId="+id+"&section=ledger&pageSize=101", "", 400)
	call(root, "GET", workspacePath+"?userId=trace_client&section=tasks", "", 404)
	call(root, "GET", "/api/v1/webmaster/users/board", "", 200)
	call(root, "GET", "/api/v1/webmaster/dashboard", "", 200)
	if !strings.Contains(get(root, "userId="+other.ID+"&section=wallet"), `"wallet":null`) {
		t.Fatal("read created wallet")
	}
	_, err = app.Webmaster.SubmitContactTicket(id, user.Username, "", "192.0.2.2", webmaster.SubmitContactTicketInput{Subject: "工单样本", ContactWay: "PRIVATE-contact", Content: "测试工单内容"})
	must(err)
	for _, path := range []string{"support/sessions", "bugs", "contact/tickets"} {
		base := "/api/v1/webmaster/" + path + "?summaryUserId="
		if strings.Contains(call(support, "GET", base+id, "", 200), `"items":[]`) {
			t.Fatal(path)
		}
		if !strings.Contains(call(support, "GET", base+other.ID, "", 200), `"items":[]`) {
			t.Fatal("wrong owner")
		}
		call(finance, "GET", base+id, "", 403)
	}
	if os.Getenv("HH06_BROWSER") == "1" {
		out := os.Getenv("HH06_SCREENSHOTS")
		if out == "" {
			out = t.TempDir()
		}
		cmd := exec.Command("python", "-B", "testdata/hh05/navigation.py", srv.URL, out, id, order.ID, order.MerchantOrderNo)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		must(cmd.Run())
	}
}
