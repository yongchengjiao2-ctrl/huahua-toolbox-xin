package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/webmaster"
)

func TestHH34Ops(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	t.Setenv("HUAHUA_INSTALLER_PATH", filepath.Join(t.TempDir(), "missing.exe"))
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
	const pass = "Test#2026!"
	root, actor := bootstrapAdminHelper(t, app, srv.URL, "ops_root", pass)
	user, uid := seedSiteMember(t, app, "ops_owner", pass, "林晓")
	call := func(token, method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Reason", "maintenance")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const path = adminaccess.OpsBoard
	call(user, "GET", path+"?role=super", "", 403)
	roles := map[string]string{"finance": "users members active cash issues pending", "support": "users members active support", "ai": "tasks failed", "content": "news", "release": "downloads releases"}
	tokens := map[string]string{}
	for _, role := range []string{"support", "finance", "content", "ai", "release"} {
		token, id := seedSiteMember(t, app, "ops_"+role, pass, "测试岗位")
		call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"onboarding"}`, id, role), 200)
		tokens[role] = token
	}
	now := time.Now()
	w := app.Membership
	_, err = w.AdminGiftMonth(uid, "fixture", actor, now)
	must(err)
	enabled, contact := true, "fixture@example.invalid"
	_, err = w.UpdateCatalogConfig(membership.CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, actor)
	must(err)
	create := func() *membership.RechargeOrder {
		o, err := w.CreateManualOrder(uid, "pack_30", "web", "")
		must(err)
		_, err = w.ApplyManualAction(uid, o.ID, "report")
		must(err)
		return o
	}
	paid := create()
	_, err = w.ReviewManual(actor, membership.ReviewRequest{Action: "confirm", OrderID: paid.ID, Channel: "wechat_native", TradeNo: "PRIVATE-test", ReceivedFen: paid.AmountFen, ReceivedAt: now})
	must(err)
	pending := create()
	for i := 0; i < 2; i++ {
		_, err = app.SiteAdmin.RecordLoginEvent(siteadmin.LoginAuditEvent{UserID: uid, Username: "ops_owner", Method: "password", Success: true, ClientSurface: "website"})
		must(err)
		_, err = app.SiteAdmin.RecordDownload(siteadmin.DownloadLog{Version: "7.2.3", FileName: "setup.exe", ClientSurface: "website", CreatedAt: now.AddDate(0, 0, -i)})
		must(err)
	}
	_, err = app.Webmaster.PublishAnnouncement("测试站", webmaster.PublishAnnouncementInput{Title: "服务维护安排", Content: "PRIVATE", Published: &enabled}, 0)
	must(err)
	session, _, err := app.Webmaster.EnsureSupportSession(webmaster.StartSessionInput{UserID: uid, DisplayName: "林晓", ClientSurface: "website"})
	must(err)
	_, _, err = app.Webmaster.SendSupportMessage(session.ID, "user", uid, "林晓", "PRIVATE", "", false, uid, "")
	must(err)
	reg := app.applications
	must(reg.RegisterCut("task-ops", uid, "PRIVATE", "cut.title", "fixture", 0))
	must(reg.QueueCut("task-ops", uid, 1))
	must(reg.FinishCut("task-ops", uid, "failed", "PRIVATE", "", nil))
	board := func(token string) map[string]opsCard {
		t.Helper()
		raw := call(token, "GET", path+"?role=super", "", 200)
		var response struct {
			At    time.Time
			Cards []opsCard
		}
		must(json.Unmarshal([]byte(raw), &response))
		if response.At.IsZero() || strings.Contains(raw, "PRIVATE") {
			t.Fatal(raw)
		}
		out := map[string]opsCard{}
		for _, c := range response.Cards {
			var sum int64
			for _, r := range c.Rows {
				sum += r.Fen
				if r.At.IsZero() || r.Action == "" {
					t.Fatal(r)
				}
			}
			if c.Period == "" || c.Total != len(c.Rows) || c.Fen != sum {
				t.Fatal(c)
			}
			out[c.Key] = c
		}
		return out
	}
	for role, keys := range roles {
		data := board(tokens[role])
		if len(data) != len(strings.Fields(keys)) {
			t.Fatal(role, data)
		}
		for _, key := range strings.Fields(keys) {
			if data[key].Key == "" {
				t.Fatal(role, key)
			}
		}
	}
	all := board(root)
	if len(all) != 12 || all["cash"].Fen != 3000 || all["pending"].Total != 1 || all["pending"].Rows[0].ID != pending.ID || all["downloads"].Total != 1 || all["tasks"].Total != 1 || all["failed"].Total != 1 || all["support"].Total != 1 || all["members"].Total < 1 || all["news"].Total < 1 || all["active"].Total < 1 {
		t.Fatal(all)
	}
	if os.Getenv("HH34_BROWSER") == "1" {
		output := filepath.Join("..", "..", "..", "..", "docs", "webmaster-admin", "evidence", "HH-34")
		if os.Getenv("HH35_RUN") == "1" {
			output = t.TempDir()
		}
		cmd := exec.Command("python", "testdata/hh34/board.py", srv.URL, pending.MerchantOrderNo, output)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		must(cmd.Run())
		if w.PendingReviewCount() != 0 || board(root)["cash"].Fen != 3000 {
			t.Fatal("pending or cash mismatch")
		}
	}
}
