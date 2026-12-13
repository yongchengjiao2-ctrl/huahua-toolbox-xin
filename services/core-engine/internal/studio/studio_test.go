package studio

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/editing"
)

func TestSalaryTimerLunchDeductionAndServerIsolation(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	alice := Actor{UserID: "u_alice", Username: "alice", DisplayName: "Alice"}
	bob := Actor{UserID: "u_bob", Username: "bob", DisplayName: "Bob"}

	view, err := svc.UpdateSalaryConfig(alice, UpdateSalaryRequest{
		MonthlySalary: 8800,
		WorkDays:      22,
		DailyHours:    8,
		StartMinute:   9 * 60,
		EndMinute:     18*60 + 30,
	})
	if err != nil {
		t.Fatalf("UpdateSalaryConfig: %v", err)
	}
	if view.DailySalary != 400 || view.HourlySalary != 50 {
		t.Fatalf("unexpected daily/hourly: %+v", view)
	}

	// Verify 12:30-14:00 (90 min = 5400s) lunch break is automatically deducted at 15:00
	cfg := view.Config
	at1500 := time.Date(time.Now().Year(), time.Now().Month(), time.Now().Day(), 15, 0, 0, 0, time.Local)
	cfg.Day = at1500.Format("2006-01-02")
	snap := computeSalaryView(&cfg, at1500)
	// 09:00 -> 15:00 is 6h, minus 1.5h lunch = 4.5h = 16200s
	if snap.WorkedSeconds != 16200 {
		t.Fatalf("expected 16200 worked seconds after lunch deduction, got %v", snap.WorkedSeconds)
	}

	// Bob attempting to read or modify Alice's salary config in server mode -> ErrStudioForbidden
	if _, _, err := svc.GetHomeState(bob, "u_alice"); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden on cross-user salary read, got %v", err)
	}
	if _, err := svc.ToggleFavoriteTool(bob, "u_alice", "combat-prompt"); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden on cross-user favorite toggle, got %v", err)
	}
}

func TestMemoPrivateIsolationShareRevokeAndMagicBytes(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	alice := Actor{UserID: "u_alice", Username: "alice", DisplayName: "Alice"}
	bob := Actor{UserID: "u_bob", Username: "bob", DisplayName: "Bob", IsAdmin: true}

	memo, err := svc.SaveMemo(alice, SaveMemoRequest{
		Title:   "Alice 私有分镜灵感",
		Content: "这是未共享的个人备忘录",
		Tags:    []string{"私有", "灵感"},
	})
	if err != nil {
		t.Fatalf("SaveMemo: %v", err)
	}

	// Private memo: Bob (even admin) MUST be blocked with ErrStudioForbidden!
	if _, err := svc.GetMemo(bob, memo.ID); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden reading private memo, got %v", err)
	}
	if _, err := svc.SaveMemo(bob, SaveMemoRequest{ID: memo.ID, Title: "Tamper", Content: "Hack"}); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden editing private memo, got %v", err)
	}
	if err := svc.DeleteMemo(bob, memo.ID); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden deleting private memo, got %v", err)
	}

	// Reject disguised XSS payload claiming to be .png
	if _, _, err := svc.UploadMemoAttachment(alice, memo.ID, "xss.png", bytes.NewReader([]byte("<script>alert(1)</script>"))); !errors.Is(err, ErrMediaInvalid) {
		t.Fatalf("expected ErrMediaInvalid for fake PNG header, got %v", err)
	}

	// Accept real PNG & real PDF headers
	validPNG := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}
	if _, _, err := svc.UploadMemoAttachment(alice, memo.ID, "shot.png", bytes.NewReader(validPNG)); err != nil {
		t.Fatalf("expected valid PNG upload to succeed: %v", err)
	}
	validPDF := []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n")
	if _, _, err := svc.UploadMemoAttachment(alice, memo.ID, "spec.pdf", bytes.NewReader(validPDF)); err != nil {
		t.Fatalf("expected valid PDF upload to succeed: %v", err)
	}

	// Share to Team Memo -> Bob can now read, but still cannot overwrite/delete Alice's memo
	if _, err := svc.SetMemoShared(alice, memo.ID, true, "共享给团队审阅"); err != nil {
		t.Fatalf("SetMemoShared(true): %v", err)
	}
	if _, err := svc.GetMemo(bob, memo.ID); err != nil {
		t.Fatalf("expected Bob to read shared memo, got %v", err)
	}

	// One-click Revoke Share -> immediately returns to 403 Forbidden for Bob!
	if _, err := svc.SetMemoShared(alice, memo.ID, false, ""); err != nil {
		t.Fatalf("SetMemoShared(false): %v", err)
	}
	if _, err := svc.GetMemo(bob, memo.ID); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden after revoking share, got %v", err)
	}
}

func TestDramaMetricsV4RulesDedupAndPlayCountHidden(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	batchRaw := strings.Join([]string{
		"2026-12-01 镇北王第二季 收藏1.2万 热度1850万",
		"2026-12-01 镇北王第二季 热度1920万", // Same day same drama+season -> merge & deduplicate!
		"2026-12-02 镇北王第二季 收藏1.5万 热度2100万",
		"2026-12-02 镇北王第三季 预约8.6万", // Different season -> distinct drama entry!
	}, "\n")

	res, err := svc.Reports("local-admin").ImportDramaMetricsBatch(batchRaw, "2026-12-02", "连载主力剧", true)
	if err != nil {
		t.Fatalf("ImportDramaMetricsBatch: %v", err)
	}
	if res.ImportedLines != 4 {
		t.Fatalf("expected 4 imported lines, got %d", res.ImportedLines)
	}

	list := svc.Reports("local-admin").ListDramaMetrics("", false)
	var s2, s3 *DramaEntry
	for _, d := range list {
		if d.Title == "镇北王" && d.Season == 2 {
			s2 = d
		}
		if d.Title == "镇北王" && d.Season == 3 {
			s3 = d
		}
		// V4.1: unverified PlayCount MUST be nil in view!
		for _, snap := range d.Snapshots {
			if snap.PlayCount != nil {
				t.Fatalf("expected unverified playCount to be hidden in view for %s", d.Key)
			}
		}
	}
	if s2 == nil || len(s2.Snapshots) != 2 {
		t.Fatalf("expected 镇北王#S2 to have exactly 2 deduplicated dates, got %+v", s2)
	}
	if *s2.Snapshots[0].Favorites != 12000 || *s2.Snapshots[0].Heat != 19200000 {
		t.Fatalf("expected merged day 1 fav=12000 heat=19200000, got fav=%v heat=%v", *s2.Snapshots[0].Favorites, *s2.Snapshots[0].Heat)
	}
	if *s2.Snapshots[0].Reservations != 0 || !s2.Snapshots[0].ReservationUnverified {
		t.Fatalf("expected missing reservation to be recorded as 0 + unverified")
	}
	if s3 == nil || len(s3.Snapshots) != 1 || *s3.Snapshots[0].Reservations != 86000 {
		t.Fatalf("expected distinct season S3 reservation=86000, got %+v", s3)
	}

	// Confirm historical PlayCount on seeded drama is still preserved on disk JSON!
	diskBytes, err := os.ReadFile(filepath.Join(dir, "studio_v6", "studio_state.json"))
	if err != nil || !strings.Contains(string(diskBytes), `"playCount": 98500000`) {
		t.Fatalf("expected historical playCount to remain intact on disk without deletion")
	}

	csvBytes, err := svc.Reports("local-admin").ExportDramaMetricsCSV()
	if err != nil || strings.Contains(string(csvBytes), "98500000") || !strings.Contains(string(csvBytes), "未核验(缺失记0)") {
		t.Fatalf("unexpected CSV content: %s", string(csvBytes))
	}
}

func TestDailyWorkStagesAndServerRBAC(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	memberA := Actor{UserID: "u_memA", Username: "memA", DisplayName: "成员A", IsAdmin: false}
	memberB := Actor{UserID: "u_memB", Username: "memB", DisplayName: "成员B", IsAdmin: false}
	leadAdmin := Actor{UserID: "u_lead", Username: "lead", DisplayName: "林组长", IsAdmin: true}

	task, err := svc.UpsertDailyTask(memberA, UpsertDailyTaskRequest{
		Date:  "2026-12-05",
		Title: "完成第36集双语粗剪",
	})
	if err != nil {
		t.Fatalf("UpsertDailyTask: %v", err)
	}
	if task.Approved {
		t.Fatalf("new task without submission should not be marked Approved yet")
	}

	// Member B cannot modify Member A's task
	if _, err := svc.RecordDailyStage(memberB, task.ID, "morning_submit", ""); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when memberB submits memberA task, got %v", err)
	}

	// Member A records check -> still not Approved; then morning_submit -> Approved!
	task, _ = svc.RecordDailyStage(memberA, task.ID, "check", "")
	if task.CheckedAt == nil || task.Approved {
		t.Fatalf("check alone must not mark Approved")
	}
	task, err = svc.RecordDailyStage(memberA, task.ID, "morning_submit", "")
	if err != nil || !task.Approved || task.MorningSubmittedAt == nil {
		t.Fatalf("expected Approved=true after morning_submit, got %+v err=%v", task, err)
	}

	// Member B still cannot afternoon_verify Member A's task (403); Member A & Lead/Admin can!
	if _, err := svc.RecordDailyStage(memberB, task.ID, "afternoon_verify", ""); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when memberB tries afternoon_verify on memberA task, got %v", err)
	}
	task, err = svc.RecordDailyStage(memberA, task.ID, "afternoon_verify", "")
	if err != nil || task.AfternoonVerifiedAt == nil || task.StatusLabel != "已通过" {
		t.Fatalf("expected memberA own afternoon_verify to succeed (fixed RBAC inversion), got %+v err=%v", task, err)
	}
	task, err = svc.RecordDailyStage(leadAdmin, task.ID, "afternoon_verify", "")
	if err != nil || task.AfternoonVerifiedAt == nil || task.StatusLabel != "已通过" {
		t.Fatalf("expected afternoon_verify by admin to succeed with 已通过, got %+v err=%v", task, err)
	}
}

func TestP119CloudReviewCrossMemberPlaybackSecurityAndApprovalGuard(t *testing.T) {
	dir := t.TempDir()
	sb, err := editing.NewSandboxResolver(dir, "server")
	if err != nil {
		t.Fatalf("NewSandboxResolver: %v", err)
	}
	svc, err := NewService(Config{DataDir: dir, Mode: "server", Sandbox: sb})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	alice := Actor{UserID: "u_alice", Username: "alice", DisplayName: "剪辑师Alice"}
	bob := Actor{UserID: "u_bob", Username: "bob", DisplayName: "导演Bob"}
	outsider := Actor{UserID: "u_charlie", Username: "charlie", DisplayName: "其他项目组Charlie"}
	admin := Actor{UserID: "u_admin", Username: "admin", DisplayName: "总控管理员", IsAdmin: true}
	anon := Actor{}

	// Prepare a mock MP4 file in Alice's sandbox and a non-video secret JSON file
	aliceVideoPath, err := sb.ResolveStrictChildPath(alice.UserID, "media/ep01_review.mp4", "")
	if err != nil {
		t.Fatalf("ResolveStrictChildPath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(aliceVideoPath), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	fakeMP4 := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}, []byte("HUAHUA_REVIEW_VIDEO_STREAM_PAYLOAD_EP01")...)
	if err := os.WriteFile(aliceVideoPath, fakeMP4, 0o600); err != nil {
		t.Fatalf("WriteFile video: %v", err)
	}
	aliceSecretPath, _ := sb.ResolveStrictChildPath(alice.UserID, "media/secret.json", "")
	_ = os.WriteFile(aliceSecretPath, []byte(`{"secret":"top"}`), 0o600)

	// 1. Security: block unauthenticated creation, directory traversal, and non-video files
	if _, err := svc.CreateReviewSession(anon, "未登录创建", "第01集", "media/ep01_review.mp4", 30); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden for unauthenticated CreateReviewSession, got %v", err)
	}
	for _, badPath := range []string{"../../outside.mp4", `C:\Windows\win.ini`, `\\evil\share\a.mp4`} {
		if _, err := svc.CreateReviewSession(alice, "越界测试", "第01集", badPath, 30); err == nil {
			t.Fatalf("expected sandbox rejection on path %q", badPath)
		}
	}
	if _, err := svc.CreateReviewSession(alice, "非视频测试", "第01集", "media/secret.json", 30); !errors.Is(err, ErrMediaInvalid) {
		t.Fatalf("expected ErrMediaInvalid for .json review video path, got %v", err)
	}

	// 2. Alice creates review session -> video archived into shared review vault
	sess, err := svc.CreateReviewSession(alice, "风雪断魂刀", "第01集", "media/ep01_review.mp4", 30)
	if err != nil {
		t.Fatalf("CreateReviewSession: %v", err)
	}
	if sess.MediaURL != "/api/v1/studio/reviews/media/"+sess.ID {
		t.Fatalf("expected canonical MediaURL, got %q", sess.MediaURL)
	}
	if sess.SharedMediaFile != "" {
		t.Fatalf("internal SharedMediaFile must not leak in API response, got %q", sess.SharedMediaFile)
	}

	// 3. Cross-member playback: Bob (same team member) lists sessions -> ZERO 404 on BOTH sandbox media path & ServeReviewMedia!
	bobSessions := svc.ListReviewSessions(bob)
	var bobView *ReviewSession
	for _, item := range bobSessions {
		if item.ID == sess.ID {
			bobView = item
			break
		}
	}
	if bobView == nil {
		t.Fatalf("expected Bob to see team review session %s", sess.ID)
	}
	if bobView.VideoPath == "" {
		t.Fatalf("expected non-empty VideoPath for Bob")
	}
	// Verify Bob's sandbox resolves bobView.VideoPath cleanly (simulating /api/v1/sandbox/media?path=...)
	bobAbsVideo, err := sb.ResolveStrictChildPath(bob.UserID, bobView.VideoPath, "")
	if err != nil {
		t.Fatalf("Bob sandbox failed to resolve mirrored review VideoPath %q: %v", bobView.VideoPath, err)
	}
	gotMirroredBytes, err := os.ReadFile(bobAbsVideo)
	if err != nil || !bytes.Equal(gotMirroredBytes, fakeMP4) {
		t.Fatalf("P1-19 REGRESSION: Bob sandbox review video unreadable or corrupted! err=%v len=%d", err, len(gotMirroredBytes))
	}

	// Verify ServeReviewMedia streams 200 OK AND HTTP Range 206 Partial Content for Bob
	rec200 := httptest.NewRecorder()
	req200 := httptest.NewRequest(http.MethodGet, "/api/v1/studio/reviews/media/"+sess.ID, nil)
	if err := svc.ServeReviewMedia(rec200, req200, bob, sess.ID); err != nil {
		t.Fatalf("ServeReviewMedia for Bob failed: %v", err)
	}
	if rec200.Code != http.StatusOK || rec200.Header().Get("Content-Type") != "video/mp4" || !bytes.Equal(rec200.Body.Bytes(), fakeMP4) {
		t.Fatalf("unexpected ServeReviewMedia response: code=%d ct=%q bodyLen=%d", rec200.Code, rec200.Header().Get("Content-Type"), rec200.Body.Len())
	}

	recRange := httptest.NewRecorder()
	reqRange := httptest.NewRequest(http.MethodGet, "/api/v1/studio/reviews/media/"+sess.ID, nil)
	reqRange.Header.Set("Range", "bytes=0-11")
	if err := svc.ServeReviewMedia(recRange, reqRange, bob, sess.ID); err != nil {
		t.Fatalf("ServeReviewMedia range request failed: %v", err)
	}
	if recRange.Code != http.StatusPartialContent || !bytes.Equal(recRange.Body.Bytes(), fakeMP4[:12]) {
		t.Fatalf("expected 206 Partial Content for video range scrub, got code=%d bytes=%x", recRange.Code, recRange.Body.Bytes())
	}

	// 4. Unauthenticated user & sessionId path traversal MUST be rejected!
	if list := svc.ListReviewSessions(anon); len(list) != 0 {
		t.Fatalf("unauthenticated caller must see 0 review sessions in server mode, got %d", len(list))
	}
	if err := svc.ServeReviewMedia(httptest.NewRecorder(), req200, anon, sess.ID); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden for unauthenticated ServeReviewMedia, got %v", err)
	}
	for _, badID := range []string{"../studio_state.json", "rev_../../evil", "rev_a/b", "invalid_id"} {
		if err := svc.ServeReviewMedia(httptest.NewRecorder(), req200, bob, badID); !errors.Is(err, ErrStudioBadInput) {
			t.Fatalf("expected ErrStudioBadInput for traversal sessionID %q, got %v", badID, err)
		}
	}

	// 5. Explicit team project scoping: restrict session to Bob -> Charlie (outsider) MUST be blocked, Bob & Admin still allowed!
	if _, err := svc.SetReviewCollaborators(alice, sess.ID, []string{bob.UserID}); err != nil {
		t.Fatalf("SetReviewCollaborators: %v", err)
	}
	if err := svc.ServeReviewMedia(httptest.NewRecorder(), req200, outsider, sess.ID); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden for outsider outside review team, got %v", err)
	}
	if err := svc.ServeReviewMedia(httptest.NewRecorder(), req200, bob, sess.ID); err != nil {
		t.Fatalf("expected invited team collaborator Bob to keep video access, got %v", err)
	}
	if err := svc.ServeReviewMedia(httptest.NewRecorder(), req200, admin, sess.ID); err != nil {
		t.Fatalf("expected admin to keep review video access, got %v", err)
	}

	// 6. Annotation workflow guard: submitter Alice can mark fixed, CANNOT self-approve Bob's defect; Bob CAN approve!
	_, ann, err := svc.AddReviewAnnotation(bob, sess.ID, 1500, "画面细节", "此处刀光穿模需返修")
	if err != nil {
		t.Fatalf("AddReviewAnnotation by Bob: %v", err)
	}
	if _, err := svc.UpdateReviewAnnotationStatus(alice, sess.ID, ann.ID, "fixed", "已重渲修正"); err != nil {
		t.Fatalf("expected submitter Alice to mark fixed, got %v", err)
	}
	if _, err := svc.UpdateReviewAnnotationStatus(alice, sess.ID, ann.ID, "approved", "我自己通过"); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when submitter self-approves reviewer annotation, got %v", err)
	}
	updated, err := svc.UpdateReviewAnnotationStatus(bob, sess.ID, ann.ID, "approved", "复核无误通过")
	if err != nil || updated.Annotations[0].Status != "approved" {
		t.Fatalf("expected reviewer Bob to approve annotation, got err=%v", err)
	}
}
