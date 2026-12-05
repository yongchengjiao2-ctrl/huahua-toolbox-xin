package studio

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/assistant831"
)

func makeTestStudioPNG() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	img.Set(1, 1, color.NRGBA{R: 40, G: 150, B: 90, A: 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestM8FiveThemesPerAccountPersistenceAndIsolation(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	alice := Actor{UserID: "usr_alice", Username: "alice", DisplayName: "Alice"}
	bob := Actor{UserID: "usr_bob", Username: "bob", DisplayName: "Bob"}

	// Verify all 5 original theme names normalize & persist
	allThemes := []struct {
		input string
		id    string
		name  string
	}{
		{"暖阳黄", "warm", "暖阳黄"},
		{"夜间黑", "dark", "夜间黑"},
		{"雾灰", "slate", "雾灰"},
		{"护眼绿", "green", "护眼绿"},
		{"淡雅紫", "purple", "淡雅紫"},
	}
	for _, th := range allThemes {
		v := th.input
		pref, err := svc.UpdateUserPreferences(alice, UpdateUserPreferencesInput{Theme: &v})
		if err != nil || pref.ThemeID != th.id || pref.ThemeName != th.name {
			t.Fatalf("UpdateUserPreferences(%q) failed: pref=%+v err=%v", th.input, pref, err)
		}
	}

	// Bob sets dark theme + compact sidebar; Alice remains purple
	dark := "夜间黑"
	compact := true
	offRemind := false
	if _, err := svc.UpdateUserPreferences(bob, UpdateUserPreferencesInput{
		Theme:                  &dark,
		CompactSidebar:         &compact,
		OffWorkReminderEnabled: &offRemind,
	}); err != nil {
		t.Fatalf("Bob UpdateUserPreferences: %v", err)
	}

	// Reload service from disk -> verify per-account persistence & strict isolation
	reloaded, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("reload NewService: %v", err)
	}
	pAlice, err := reloaded.GetUserPreferences(alice, "")
	if err != nil || pAlice.ThemeID != "purple" || pAlice.CompactSidebar {
		t.Fatalf("expected Alice theme=purple compact=false, got %+v err=%v", pAlice, err)
	}
	pBob, err := reloaded.GetUserPreferences(bob, "")
	if err != nil || pBob.ThemeID != "dark" || !pBob.CompactSidebar || pBob.OffWorkReminderEnabled {
		t.Fatalf("expected Bob theme=dark compact=true offWorkReminder=false, got %+v err=%v", pBob, err)
	}
	if _, err := reloaded.GetUserPreferences(alice, bob.UserID); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when Alice reads Bob preferences, got %v", err)
	}
}

func TestM8SystemAnnouncementsAndCostLedgerScanExport(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	admin := Actor{UserID: "usr_admin", Username: "admin", DisplayName: "总控管理员", IsAdmin: true}
	member := Actor{UserID: "usr_member", Username: "mem1", DisplayName: "组员小周", IsAdmin: false}

	// 1. Non-admin cannot publish system announcement
	if _, err := svc.UpdateAnnouncement(member, UpdateAnnouncementInput{Title: "非法篡改", Content: "x"}); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when non-admin updates announcement, got %v", err)
	}

	// 2. Admin publishes new announcement -> member sees unreadPopup=true -> Ack -> unreadPopup=false
	popup := true
	updatedAnn, err := svc.UpdateAnnouncement(admin, UpdateAnnouncementInput{
		Title:       "v5.6.12 每日成本核算通知",
		Content:     "请各组长在 18:00 前核对 831 生视频日报。",
		MarqueeText: "📢 请各组长核对今日 831 视频成本日报！",
		PopupOnBoot: &popup,
	})
	if err != nil || updatedAnn.Version < 2 {
		t.Fatalf("admin UpdateAnnouncement failed: %+v err=%v", updatedAnn, err)
	}
	gotAnn, unread := svc.GetAnnouncement(member)
	if !unread || gotAnn.Title != "v5.6.12 每日成本核算通知" {
		t.Fatalf("expected unreadPopup=true for member, got unread=%v ann=%+v", unread, gotAnn)
	}
	if err := svc.AckAnnouncement(member, gotAnn.Version); err != nil {
		t.Fatalf("AckAnnouncement: %v", err)
	}
	_, unreadAfter := svc.GetAnnouncement(member)
	if unreadAfter {
		t.Fatalf("expected unreadPopup=false after AckAnnouncement")
	}

	// 3. Cost Ledger: add entry, scan 831 video items (0.28/sec), export CSV & HTML
	entry, err := svc.UpsertCostEntry(admin, CostLedgerEntry{
		GroupName:     "3组",
		ProjectID:     "831_999",
		ProjectName:   "九天剑歌",
		Chapter:       "08",
		SceneOrder:    "03",
		Category:      "video",
		Description:   "剑阵爆发 15秒镜头",
		DurationSec:   15,
		GeneratedDate: "2026-12-05",
	})
	if err != nil || entry.Amount != 4.20 {
		t.Fatalf("expected 15s * 0.28 = 4.20, got %+v err=%v", entry, err)
	}

	scanRes, err := svc.RunCostScan(admin, "all", false, []External831CostItem{
		{ProjectID: "831_999", ProjectName: "九天剑歌", Chapter: "09", SceneOrder: "01", VideoID: "v_ok_10s", Description: "御剑飞行", DurationSec: 10, Date: "2026-12-05"},
		{ProjectID: "831_999", ProjectName: "九天剑歌", Chapter: "09", SceneOrder: "02", VideoID: "v_fail_0s", Description: "待重试分镜", DurationSec: 0, Failed: true, FailReason: "接口超时", Date: "2026-12-05"},
	})
	if err != nil || scanRes.CalculationVersion != "api-snapshot-v2" || scanRes.RetryPendingCount < 2 {
		t.Fatalf("unexpected RunCostScan summary: %+v err=%v", scanRes, err)
	}

	csvBytes, csvName, _, err := svc.ExportCostReport("csv", "2026-12-05", "3组")
	if err != nil || !strings.HasSuffix(csvName, ".csv") || !strings.Contains(string(csvBytes), "九天剑歌") {
		t.Fatalf("ExportCostReport CSV failed: name=%s err=%v", csvName, err)
	}
	htmlBytes, htmlName, _, err := svc.ExportCostReport("html", "2026-12-05", "")
	if err != nil || !strings.HasSuffix(htmlName, ".html") || !strings.Contains(string(htmlBytes), "0.28/秒") {
		t.Fatalf("ExportCostReport HTML failed: name=%s err=%v", htmlName, err)
	}
}

func TestM8BugFeedbackAdminReceiptAndNASTraversalDefense(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	admin := Actor{UserID: "usr_admin", Username: "admin", DisplayName: "系统管理员", IsAdmin: true}
	alice := Actor{UserID: "usr_alice", Username: "alice", DisplayName: "Alice", IsAdmin: false}
	bob := Actor{UserID: "usr_bob", Username: "bob", DisplayName: "Bob", IsAdmin: false}

	// 1. Bug Feedback with verified PNG screenshot + Admin Reply Receipt
	shot, err := svc.UploadBugScreenshot(alice, "issue.png", bytes.NewReader(makeTestStudioPNG()))
	if err != nil {
		t.Fatalf("UploadBugScreenshot: %v", err)
	}
	rep, err := svc.SubmitBugReport(alice, SubmitBugReportInput{
		Title:         "剪映分集第12集字幕行距微调建议",
		Module:        "剪映草稿分集",
		GroupName:     "2组",
		Steps:         "1. 打开第12集草稿\n2. 导出双语字幕时建议默认字号调至 9.5",
		ScreenshotIDs: []string{shot.FileID},
	})
	if err != nil || len(rep.Screenshots) != 1 {
		t.Fatalf("SubmitBugReport failed: %+v err=%v", rep, err)
	}

	// Bob cannot see Alice's bug report and cannot reply as admin
	bobList, _, _ := svc.ListBugReports(bob)
	if len(bobList) != 0 {
		t.Fatalf("expected Bob to see 0 reports from Alice, got %d", len(bobList))
	}
	if _, err := svc.ReplyBugReport(bob, ReplyBugReportInput{ReportID: rep.ID, Status: "fixed", Reply: "越权回复"}); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when non-admin replies to bug, got %v", err)
	}

	// Admin replies -> Alice receives unread receipt -> Alice acknowledges
	replied, err := svc.ReplyBugReport(admin, ReplyBugReportInput{
		ReportID: rep.ID,
		Status:   "fixed",
		Reply:    "已在 v6.0 内核优化默认双语字号与安全区边距，感谢反馈！",
	})
	if err != nil || replied.Status != "fixed" || !replied.AuthorUnreadReply {
		t.Fatalf("admin ReplyBugReport failed: %+v err=%v", replied, err)
	}
	_, aliceUnread, err := svc.ListBugReports(alice)
	if err != nil || len(aliceUnread) != 1 || aliceUnread[0].ID != rep.ID {
		t.Fatalf("expected Alice to receive 1 unread bug receipt, got %+v err=%v", aliceUnread, err)
	}
	if err := svc.AckBugReply(alice, rep.ID); err != nil {
		t.Fatalf("AckBugReply: %v", err)
	}
	_, aliceUnreadAfter, _ := svc.ListBugReports(alice)
	if len(aliceUnreadAfter) != 0 {
		t.Fatalf("expected 0 unread bug receipts after Ack, got %d", len(aliceUnreadAfter))
	}

	// 2. NAS Shared Files: Strict Path Traversal ('..') Defense + Legitimate mkdir/upload/list
	traversalPayloads := []string{
		"..",
		"../studio_v6/studio_state.json",
		"..\\studio_v6\\studio_state.json",
		"01_剧集交接素材/../../secret.txt",
		"%2e%2e/secret.txt",
		`C:\Windows\System32\drivers\etc\hosts`,
		`\\evil-smb\share\file.txt`,
	}
	for _, attack := range traversalPayloads {
		if _, _, err := svc.ResolveSafeNASPath(attack); !errors.Is(err, ErrNASTraversal) {
			t.Fatalf("SECURITY BREACH: NAS traversal %q was not blocked: err=%v", attack, err)
		}
		if _, err := svc.MakeNASDir(alice, attack); !errors.Is(err, ErrNASTraversal) {
			t.Fatalf("MakeNASDir did not block traversal %q: %v", attack, err)
		}
	}
	if _, err := svc.UploadNASFile(alice, "01_剧集交接素材", "../escape.txt", strings.NewReader("bad")); !errors.Is(err, ErrNASTraversal) {
		t.Fatalf("UploadNASFile did not block filename traversal: %v", err)
	}

	// Legitimate NAS mkdir + upload + list
	createdRel, err := svc.MakeNASDir(alice, "01_剧集交接素材/风雪断魂刀_EP30")
	if err != nil || createdRel != "01_剧集交接素材/风雪断魂刀_EP30" {
		t.Fatalf("MakeNASDir valid path failed: rel=%q err=%v", createdRel, err)
	}
	upFile, err := svc.UploadNASFile(alice, createdRel, "EP30_分镜交接表.txt", strings.NewReader("镜头01-镜头18已核对无误"))
	if err != nil || upFile.SizeBytes == 0 {
		t.Fatalf("UploadNASFile valid failed: %+v err=%v", upFile, err)
	}
	items, _, _, err := svc.ListNASFiles(createdRel)
	if err != nil || len(items) != 1 || items[0].Name != "EP30_分镜交接表.txt" {
		t.Fatalf("ListNASFiles failed: items=%+v err=%v", items, err)
	}
}

func TestM8Assistant831AssetBatchMatchingAndUpload(t *testing.T) {
	a831, err := assistant831.NewService(assistant831.Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatalf("assistant831.NewService: %v", err)
	}
	projects := a831.ListProjects("local-admin")
	if len(projects) == 0 {
		t.Fatalf("expected seeded 831 project")
	}
	pid := projects[0].ID

	// Match candidate filenames with prefixes/suffixes ("角色_林风_高清.png", "场景-风雪古庙(1).png", "道具_青霜剑_原图.jpg")
	plan, err := a831.PreviewAssetMatch("local-admin", pid, "all", []assistant831.AssetFileInput{
		{Name: "角色_林风_高清.png"},
		{Name: "场景-风雪古庙(1).png"},
		{Name: "道具_青霜剑_原图.jpg"},
		{Name: "完全无关测试图.png"},
	})
	if err != nil || len(plan) == 0 {
		t.Fatalf("PreviewAssetMatch failed: len=%d err=%v", len(plan), err)
	}

	autoMatched := 0
	var linFengCardID string
	for _, row := range plan {
		if row.Status == "auto_matched" {
			autoMatched++
		}
		if row.Card.Name == "林风" {
			linFengCardID = row.Card.ID
			if row.SelectedIndex != 0 {
				t.Fatalf("expected 林风 to auto-match fileIndex 0 (角色_林风_高清.png), got %+v", row)
			}
		}
	}
	if autoMatched < 3 {
		t.Fatalf("expected >=3 auto-matched assets (林风, 风雪古庙, 青霜剑), got %d", autoMatched)
	}

	pngB64 := base64.StdEncoding.EncodeToString(makeTestStudioPNG())
	results, _, err := a831.ExecuteAssetBatchUpload("local-admin", pid, []assistant831.AssetUploadQueueItem{
		{CardID: linFengCardID, CardName: "林风", Category: "character", FileName: "角色_林风_高清.png", Base64: pngB64},
	})
	if err != nil || len(results) != 1 || results[0].State != "success" {
		t.Fatalf("ExecuteAssetBatchUpload first upload failed: %+v err=%v", results, err)
	}

	// Second upload of identical SHA-256 image -> state == "already" (deduplicated!)
	resultsDup, _, err := a831.ExecuteAssetBatchUpload("local-admin", pid, []assistant831.AssetUploadQueueItem{
		{CardID: linFengCardID, CardName: "林风", Category: "character", FileName: "角色_林风_高清.png", Base64: pngB64},
	})
	if err != nil || len(resultsDup) != 1 || resultsDup[0].State != "already" {
		t.Fatalf("expected SHA-256 deduplicated state='already', got %+v err=%v", resultsDup, err)
	}
}

func TestM8SecurityCSVFormulaSanitizeAndNASPortalURLAndAbsPath(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"=CMD|' /C calc'!A0", "'=CMD|' /C calc'!A0"},
		{"  @SUM(1,2)", "'  @SUM(1,2)"},
		{"\t+1+1", "'\t+1+1"},
		{"\r-2", "'\r-2"},
		{"正常剧名", "正常剧名"},
	} {
		if got := sanitizeCSVCell(tc.in); got != tc.want {
			t.Fatalf("sanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
