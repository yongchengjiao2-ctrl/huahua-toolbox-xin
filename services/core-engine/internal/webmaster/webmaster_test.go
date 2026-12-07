package webmaster

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func makeUnitPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 217, G: 119, B: 87, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func boolPtr(v bool) *bool { return &v }

func TestServicePersistenceAnnouncementsContactSupportAndRadar(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. Publish announcement and verify dual-surface active posts & history
	post, err := svc.PublishAnnouncement("花花站长", PublishAnnouncementInput{
		Title:         "v7.1 站长总控升级公告",
		MarqueeText:   "站长后台与实时客服全面上线",
		Content:       "欢迎体验全新站长总控台、Bug 反馈与在线客服。",
		Level:         "important",
		Category:      "version",
		PopupOnBoot:   boolPtr(true),
		ShowOnWebsite: boolPtr(true),
		Pinned:        boolPtr(true),
		Published:     boolPtr(true),
	}, 2)
	if err != nil {
		t.Fatalf("PublishAnnouncement: %v", err)
	}
	if post.Version != 2 {
		t.Fatalf("expected forced version 2, got %d", post.Version)
	}
	webAnn, cliAnn, hist := svc.GetPublicAnnouncements()
	if webAnn == nil || webAnn.Title != "v7.1 站长总控升级公告" {
		t.Fatalf("expected active website announcement, got %+v", webAnn)
	}
	if cliAnn == nil || cliAnn.Title != "v7.1 站长总控升级公告" {
		t.Fatalf("expected active client announcement, got %+v", cliAnn)
	}
	if len(hist) < 2 {
		t.Fatalf("expected >= 2 announcements in history, got %d", len(hist))
	}

	// 2. Contact profile & visitor ticket lifecycle
	cfg, err := svc.UpdateContactProfile("花花站长", ContactProfile{
		BrandTitle:         "花花工具箱官方支持",
		SupportWeChat:      "huahua_official_01",
		SupportEmail:       "hi@huahua.studio",
		BusinessEmail:      "bd@huahua.studio",
		OfficialQQGroup:    "888666999",
		WorkingHours:       "每日 09:30 - 22:30",
		AutoWelcomeMessage: "你好，站长在线为您解答！",
		CannedReplies:      []string{"收到，马上处理！"},
	})
	if err != nil {
		t.Fatalf("UpdateContactProfile: %v", err)
	}
	if cfg.SupportWeChat != "huahua_official_01" {
		t.Fatalf("unexpected supportWeChat: %q", cfg.SupportWeChat)
	}

	tk, err := svc.SubmitContactTicket("", "", "vis_zhou_001", "203.0.113.10", SubmitContactTicketInput{
		AuthorName:    "漫剧制片人老周",
		Category:      "business",
		ContactWay:    "13800138000",
		Subject:       "50人团队私有化与旗舰版采购咨询",
		Content:       "希望了解年度团队旗舰席位折扣与发票开具流程。",
		ClientSurface: SurfaceWebsite,
	})
	if err != nil {
		t.Fatalf("SubmitContactTicket: %v", err)
	}
	if tk.Status != "open" {
		t.Fatalf("expected open ticket, got %q", tk.Status)
	}

	// 3. Support media magic-byte validation & real-time support session
	if _, err := svc.UploadSupportMedia("v:vis_zhou_001", "fake.png", bytes.NewReader([]byte("not-an-image-payload"))); err == nil {
		t.Fatalf("expected fake image bytes to be rejected")
	}
	media, err := svc.UploadSupportMedia("v:vis_zhou_001", "shot.png", bytes.NewReader(makeUnitPNG(t)))
	if err != nil {
		t.Fatalf("UploadSupportMedia valid PNG: %v", err)
	}

	sess, msgs, err := svc.EnsureSupportSession(StartSessionInput{
		VisitorID:     "vis_zhou_001",
		DisplayName:   "老周",
		ContactHint:   "微信 zhou_producer",
		ClientSurface: SurfaceWebsite,
		ClientIP:      "203.0.113.10",
	})
	if err != nil {
		t.Fatalf("EnsureSupportSession: %v", err)
	}
	if len(msgs) == 0 {
		t.Fatalf("expected auto-welcome message on new session")
	}

	updatedSess, _, err := svc.SendSupportMessage(
		sess.ID, "user", "vis_zhou_001", "老周",
		"请问现在购买团队版可以立刻开通吗？", media.URL,
		false, "", "vis_zhou_001",
	)
	if err != nil {
		t.Fatalf("SendSupportMessage: %v", err)
	}
	if updatedSess.UnreadForAdmin != 1 || updatedSess.Status != "waiting_admin" {
		t.Fatalf("expected unreadForAdmin=1 waiting_admin, got unread=%d status=%s", updatedSess.UnreadForAdmin, updatedSess.Status)
	}

	// Ownership check: a different visitor cannot hijack sess.ID
	if _, _, err := svc.SendSupportMessage(
		sess.ID, "user", "vis_attacker_999", "Attacker",
		"hijack", "", false, "", "vis_attacker_999",
	); err == nil {
		t.Fatalf("expected ErrForbidden when another visitor posts to session")
	}

	// 4. Maintenance Radar should flag sandbox in server mode, waiting support session, and open contact ticket
	dash := svc.BuildDashboard(ExternalTelemetry{
		RuntimeMode:           "server",
		ServerVersion:         "7.0.0",
		TotalUsers:            12,
		ActiveUsers:           11,
		PaymentSandboxEnabled: true,
		TotalPayProviders:     5,
		TotalTools:            45,
		FreeForeverTools:      20,
		TrialTools:            15,
		PaidOnlyTools:         10,
		YingceTotalPlugins:    108,
	})
	if dash.KPIs.WaitingSupportSessions != 1 {
		t.Fatalf("expected WaitingSupportSessions=1, got %d", dash.KPIs.WaitingSupportSessions)
	}
	if dash.KPIs.OpenContactTickets != 1 {
		t.Fatalf("expected OpenContactTickets=1, got %d", dash.KPIs.OpenContactTickets)
	}
	foundUrgentSupport := false
	foundSandboxWarn := false
	for _, m := range dash.MaintenanceItems {
		if m.TargetTab == "support" && m.Severity == SeverityUrgent {
			foundUrgentSupport = true
		}
		if m.Category == "payment_billing" && (m.Severity == SeverityUrgent || m.Severity == SeverityWarning) {
			foundSandboxWarn = true
		}
	}
	if !foundUrgentSupport || !foundSandboxWarn {
		t.Fatalf("expected maintenance radar to flag unread support & payment sandbox, got %+v", dash.MaintenanceItems)
	}

	// 5. Reload from disk and verify durable state
	svcReloaded, err := NewService(Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewService reload: %v", err)
	}
	if len(svcReloaded.ListAnnouncements(false)) < 2 {
		t.Fatalf("expected persisted announcement history after reload")
	}
	if len(svcReloaded.ListContactTickets(true, "", "", "")) != 1 {
		t.Fatalf("expected persisted contact ticket after reload")
	}
	if len(svcReloaded.ListSupportSessions("", "")) != 1 {
		t.Fatalf("expected persisted support session after reload")
	}
}
