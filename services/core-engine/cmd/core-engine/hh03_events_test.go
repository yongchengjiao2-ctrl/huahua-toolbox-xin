package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ac "huahua-toolbox/core-engine/internal/admincontract"
	"huahua-toolbox/core-engine/internal/siteadmin"
)

func TestHH03EventLinks(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	must(os.WriteFile(filepath.Join(dir, "yingce_tasks_v6.json"), []byte(`[{"id":"old-task","channelId":"ch-1","selectedModel":"PRIVATE-label","prompt":"PRIVATE-prompt","mediaUrl":"PRIVATE-url","status":"failed"}]`), 0600))
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), PublicURL: "https://test.invalid"})
	must(err)
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	admin, _ := bootstrapAdminHelper(t, app, srv.URL, "events_root", "Root#2026!")
	member, uid := seedSiteMember(t, app, "events_user", "Test#2026!", "Before")
	_, err = app.Membership.AdminGrantUserCredits(uid, 7, 0, "PRIVATE-note", "test")
	must(err)
	order, err := app.Membership.CreateRechargeOrder(uid, "pack_30", "local_sandbox")
	must(err)
	rel, err := app.SiteAdmin.UpsertSoftwareRelease(siteadmin.SoftwareRelease{Version: "7.0.12", FileName: "PRIVATE-old.exe", IsActive: true})
	must(err)
	dl, err := app.SiteAdmin.RecordDownload(siteadmin.DownloadLog{UserID: uid, ReleaseID: rel.ID, FileName: "PRIVATE-old.exe", IP: "192.0.2.8"})
	must(err)
	request := func(token, method, q string, status int, code string) ac.Page {
		t.Helper()
		req := httptest.NewRequest(method, adminEventsPath+"?"+q, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", q, w.Code, status)
		}
		for _, marker := range []string{"PRIVATE", "192.0.2.8", order.MerchantOrderNo, "passwordHash", "avatarUrl", "payCodeUrl"} {
			if strings.Contains(w.Body.String(), marker) {
				t.Fatal("non-contract data in response")
			}
		}
		var p ac.Page
		if status == 200 {
			must(json.Unmarshal(w.Body.Bytes(), &p))
			if p.MissingLabel != "未记录" || p.Items == nil || !strings.Contains(w.Body.String(), `"callId":null`) && len(p.Items) > 0 {
				t.Fatal("missing history not explicit")
			}
		} else {
			var problem struct{ Error ac.Problem }
			must(json.Unmarshal(w.Body.Bytes(), &problem))
			if problem.Error.Code != code || problem.Error.Message == "" {
				t.Fatalf("wrong error %+v", problem)
			}
		}
		return p
	}
	get := func(q string) ac.Page { return request(admin, "GET", q, 200, "") }
	q := "userId=" + uid
	request("", "GET", q, 401, "unauthorized")
	request(member, "GET", q, 403, "forbidden")
	request(admin, "POST", q, 405, "method_not_allowed")
	for _, bad := range []string{"", q + "&pageSize=101", q + "&page=0", q + "&page=1&page=2", q + "&taskId=x", q + "&" + q, "name=Before"} {
		request(admin, "GET", bad, 400, "invalid_query")
	}
	request(admin, "GET", "userId=events_user", 404, "not_found")
	before := get(q)
	if before.Total < 4 || before.Page != 1 || before.PageSize != 20 {
		t.Fatal("incomplete user history")
	}
	_, err = app.Auth.UpdateProfile(uid, "After", "", "", "")
	must(err)
	renamed := *rel
	renamed.FileName = "PRIVATE-new.exe"
	updated, err := app.SiteAdmin.UpsertSoftwareRelease(renamed)
	must(err)
	if updated.ID != rel.ID || updated.FileName != renamed.FileName {
		t.Fatal("release rename failed")
	}
	after := get(q)
	if after.Total != before.Total {
		t.Fatal("rename changed event count")
	}
	found := map[string]bool{}
	for i, e := range after.Items {
		if e.EventID != before.Items[i].EventID || string(e.Links.UserID) != uid {
			t.Fatal("unstable user links")
		}
		found[e.Kind] = true
		switch e.Kind {
		case "ledger.posted":
			if get("ledgerId=" + string(e.Links.LedgerID)).Items[0].EventID != e.EventID {
				t.Fatal("ledger link")
			}
		case "order.created":
			if get("orderId=" + order.ID).Items[0].EventID != e.EventID {
				t.Fatal("order link")
			}
		case "download.recorded":
			if string(e.Links.ReleaseID) != rel.ID || string(e.EventID) != "download.recorded:"+dl.ID || get("releaseId="+rel.ID).Total != 2 {
				t.Fatal("release link")
			}
		}
	}
	for _, k := range []string{"user.created", "ledger.posted", "order.created", "download.recorded"} {
		if !found[k] {
			t.Fatal(k)
		}
	}
	if get(q + "&page=2&pageSize=1").Items[0].EventID != after.Items[1].EventID || len(get(q+"&page=999").Items) != 0 {
		t.Fatal("pagination")
	}
	task := get("taskId=old-task").Items[0]
	if task.Links.ChannelID != "ch-1" || task.Links.ModelID != "" || task.Links.UserID != "" || task.OccurredAt != nil || task.Status != "failed" {
		t.Fatal("invented task history")
	}
}
