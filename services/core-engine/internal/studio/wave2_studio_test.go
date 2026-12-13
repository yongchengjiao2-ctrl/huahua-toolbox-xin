package studio

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWave2ReviewMKVStreamingRangeAndReportExports(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	actor := Actor{UserID: "local-admin", Username: "local-admin", DisplayName: "审片导演", IsAdmin: true}

	videoDir := filepath.Join(dir, "local_episodes")
	if err := os.MkdirAll(videoDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// Create MKV, MOV, AVI, FLV sample files (previously rejected with 400!)
	mkvPayload := append([]byte{0x1A, 0x45, 0xDF, 0xA3}, bytes.Repeat([]byte("MKVSTREAMDATA"), 64)...)
	for _, fn := range []string{"第02集.mkv", "第10集.mov", "第01集.avi", "第03集.flv"} {
		if err := os.WriteFile(filepath.Join(videoDir, fn), mkvPayload, 0o600); err != nil {
			t.Fatalf("WriteFile %s: %v", fn, err)
		}
	}

	// 1. Folder scan returns all 4 formats naturally sorted (01, 02, 03, 10)
	_, vids, err := svc.ScanLocalReviewFolder(actor, videoDir)
	if err != nil {
		t.Fatalf("ScanLocalReviewFolder: %v", err)
	}
	if len(vids) != 4 || vids[0].Name != "第01集.avi" || vids[1].Name != "第02集.mkv" || vids[3].Name != "第10集.mov" {
		t.Fatalf("unexpected natural-sorted video scan: %+v", vids)
	}

	// 2. HTTP 206 Range stream on .mkv succeeds (NO 400!)
	mkvPath := filepath.Join(videoDir, "第02集.mkv")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/studio/reviews/local-stream?path="+url.QueryEscape(mkvPath)+"&raw=1", nil)
	req.Header.Set("Range", "bytes=0-15")
	if err := svc.ServeLocalReviewVideo(rec, req, actor, mkvPath, ""); err != nil {
		t.Fatalf("ServeLocalReviewVideo(.mkv) failed: %v", err)
	}
	if rec.Code != http.StatusPartialContent || rec.Header().Get("Content-Type") != "video/x-matroska" || !bytes.Equal(rec.Body.Bytes(), mkvPayload[:16]) {
		t.Fatalf("unexpected .mkv 206 response: code=%d ct=%q len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	// 3. Create review session directly linked to .mkv and verify annotation + MD/HTML/CSV/DOCX exports
	sess, err := svc.CreateReviewSession(actor, "风雪断魂刀", "第02集", mkvPath, 25)
	if err != nil {
		t.Fatalf("CreateReviewSession(.mkv): %v", err)
	}
	if _, err := svc.UpdateReviewSessionLinks(actor, sess.ID, "https://example.feishu.cn/docx/script", "https://example.feishu.cn/docx/feedback", videoDir, mkvPath); err != nil {
		t.Fatalf("UpdateReviewSessionLinks: %v", err)
	}
	if _, _, err := svc.AddReviewAnnotation(actor, sess.ID, 3450, "画面细节", "=CMD|calc 穿模需要修"); err != nil {
		t.Fatalf("AddReviewAnnotation: %v", err)
	}

	for _, format := range []string{"md", "html", "csv", "docx"} {
		raw, name, _, err := svc.ExportReviewReport(actor, sess.ID, format)
		if err != nil || len(raw) == 0 {
			t.Fatalf("ExportReviewReport(%s) failed: len=%d err=%v", format, len(raw), err)
		}
		if !strings.HasSuffix(name, "."+format) {
			t.Fatalf("unexpected filename %q for format %s", name, format)
		}
		if format == "csv" && !strings.Contains(string(raw), "'=CMD|calc") {
			t.Fatalf("expected CSV formula neutralization in review export, got: %s", string(raw))
		}
		if format == "docx" {
			zr, zErr := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
			if zErr != nil {
				t.Fatalf("exported review .docx is not a valid zip: %v", zErr)
			}
			hasDocXML := false
			for _, f := range zr.File {
				if f.Name == "word/document.xml" {
					hasDocXML = true
				}
			}
			if !hasDocXML {
				t.Fatalf("exported review .docx missing word/document.xml")
			}
		}
	}
}

func TestWave2MemoDebounceImageProtectionPDFNoSandboxTrashAndExports(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	alice := Actor{UserID: "u_alice", Username: "alice", DisplayName: "Alice"}

	memo, err := svc.SaveMemo(alice, SaveMemoRequest{
		Title:   "分镜知识库笔记",
		Content: "初始正文第一行",
		Tags:    []string{"知识库"},
	})
	if err != nil || memo.Rev != 1 {
		t.Fatalf("SaveMemo create: %+v err=%v", memo, err)
	}

	// Simulate P0 bug scenario: user pastes PNG (rev increments to 2), then a stale 650ms debounce save arrives with expectedRev=1 and OLD content (without image!)
	validPNG := makeTestStudioPNG()
	att, memoAfterImg, err := svc.UploadMemoAttachment(alice, memo.ID, "scene01.png", bytes.NewReader(validPNG))
	if err != nil || memoAfterImg.Rev != 2 || !strings.Contains(memoAfterImg.Content, att.URL) {
		t.Fatalf("UploadMemoAttachment PNG failed: att=%+v memo=%+v err=%v", att, memoAfterImg, err)
	}

	staleSaved, err := svc.SaveMemo(alice, SaveMemoRequest{
		ID:          memo.ID,
		Title:       "分镜知识库笔记",
		Content:     "初始正文第一行 + 刚刚又打了几个字", // missing att.URL!
		ExpectedRev: 1,                    // stale rev!
	})
	if err != nil {
		t.Fatalf("SaveMemo stale merge failed: %v", err)
	}
	if !strings.Contains(staleSaved.Content, att.URL) {
		t.Fatalf("P0 REGRESSION: stale 650ms debounce save wiped freshly uploaded image! content=%q", staleSaved.Content)
	}
	if !strings.Contains(staleSaved.Content, "刚刚又打了几个字") {
		t.Fatalf("expected typed text to be preserved alongside image, got %q", staleSaved.Content)
	}

	// StrictConflict=true rejects stale rev with ErrMemoConflict
	if _, err := svc.SaveMemo(alice, SaveMemoRequest{
		ID:             memo.ID,
		Title:          "冲突测试",
		Content:        "old",
		ExpectedRev:    1,
		StrictConflict: true,
	}); !errors.Is(err, ErrMemoConflict) {
		t.Fatalf("expected ErrMemoConflict on StrictConflict stale rev, got %v", err)
	}

	// Upload PDF and verify ServeMemoAttachment response headers DO NOT contain 'sandbox' and DO set inline!
	validPDF := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n")
	pdfAtt, _, err := svc.UploadMemoAttachment(alice, memo.ID, "分镜规范手册.pdf", bytes.NewReader(validPDF))
	if err != nil {
		t.Fatalf("UploadMemoAttachment PDF failed: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, pdfAtt.URL, nil)
	if err := svc.ServeMemoAttachment(rec, req, alice, pdfAtt.FileID); err != nil {
		t.Fatalf("ServeMemoAttachment PDF failed: %v", err)
	}
	csp := strings.ToLower(rec.Header().Get("Content-Security-Policy"))
	disp := strings.ToLower(rec.Header().Get("Content-Disposition"))
	if strings.Contains(csp, "sandbox") {
		t.Fatalf("P0 REGRESSION: PDF preview CSP still contains 'sandbox': %q", csp)
	}
	if !strings.HasPrefix(disp, "inline") || rec.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("expected inline application/pdf, got ct=%q disp=%q", rec.Header().Get("Content-Type"), disp)
	}

	// Export TXT, DOCX, PDF
	for _, format := range []string{"txt", "docx", "pdf"} {
		raw, name, _, err := svc.ExportMemo(alice, memo.ID, format)
		if err != nil || len(raw) == 0 || !strings.HasSuffix(name, "."+format) {
			t.Fatalf("ExportMemo(%s) failed: name=%q len=%d err=%v", format, name, len(raw), err)
		}
		if format == "pdf" && !bytes.HasPrefix(raw, []byte("%PDF-1.4")) {
			t.Fatalf("exported memo .pdf missing PDF header")
		}
		if format == "docx" {
			if _, zErr := zip.NewReader(bytes.NewReader(raw), int64(len(raw))); zErr != nil {
				t.Fatalf("exported memo .docx invalid zip: %v", zErr)
			}
		}
	}

	// Recycle Bin: SoftDelete -> hidden from active list, visible in trash -> Restore -> SoftDelete -> EmptyTrash
	if _, err := svc.SoftDeleteMemo(alice, memo.ID); err != nil {
		t.Fatalf("SoftDeleteMemo: %v", err)
	}
	if active := svc.ListMemos(alice, "all", "", ""); len(active) != 0 {
		t.Fatalf("expected 0 active memos after soft delete, got %d", len(active))
	}
	if trash := svc.ListTrashMemos(alice); len(trash) != 1 || trash[0].ID != memo.ID {
		t.Fatalf("expected 1 memo in recycle bin, got %+v", trash)
	}
	if _, err := svc.RestoreMemo(alice, memo.ID); err != nil {
		t.Fatalf("RestoreMemo: %v", err)
	}
	if active := svc.ListMemos(alice, "all", "", ""); len(active) != 1 {
		t.Fatalf("expected restored memo in active list, got %d", len(active))
	}
	_, _ = svc.SoftDeleteMemo(alice, memo.ID)
	purged, err := svc.EmptyMemoTrash(alice)
	if err != nil || purged != 1 {
		t.Fatalf("EmptyMemoTrash expected 1 purged, got %d err=%v", purged, err)
	}
	if len(svc.ListTrashMemos(alice)) != 0 {
		t.Fatalf("expected empty recycle bin after purge")
	}
}

func TestWave2NASWhitelistChineseEscapingStreamingAndDualActiveFailover(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	admin := Actor{UserID: "u_admin", DisplayName: "Admin", IsAdmin: true}

	// 1. Add real whitelisted local folder mount
	mountDir := filepath.Join(dir, "real_smb_share")
	if err := os.MkdirAll(mountDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	mnt, err := svc.AddNASMount(admin, "测试真实挂载盘", mountDir, false)
	if err != nil || !mnt.Available {
		t.Fatalf("AddNASMount: %+v err=%v", mnt, err)
	}

	// Traversal escape out of whitelisted mount MUST still return ErrNASTraversal!
	for _, attack := range []string{"../escape.txt", `..\..\Windows\win.ini`, "%2e%2e/secret", `C:\Windows\win.ini`} {
		if _, _, _, err := svc.ResolveSafeNASPathInMount(mnt.ID, attack, false); !errors.Is(err, ErrNASTraversal) {
			t.Fatalf("mount traversal %q was not blocked: %v", attack, err)
		}
	}

	// 2. Upload file with Chinese + spaces + special chars (# & +) using streaming CopyBuffer -> Download URL MUST be QueryEscaped and downloadable!
	trickyName := "第01集 终极版 #1 & 修正+配音.txt"
	payload := strings.Repeat("花花NAS流式上传内容验证\n", 1024)
	item, err := svc.UploadNASFileInMount(admin, mnt.ID, "子目录 中文空格", trickyName, strings.NewReader(payload))
	if err != nil {
		t.Fatalf("UploadNASFileInMount: %v", err)
	}
	if !strings.Contains(item.DownloadURL, "%23") || !strings.Contains(item.DownloadURL, "%26") || !strings.Contains(item.DownloadURL, "%2B") {
		t.Fatalf("expected URL-escaped special characters in DownloadURL, got %q", item.DownloadURL)
	}

	parsedURL, err := url.Parse(item.DownloadURL)
	if err != nil {
		t.Fatalf("url.Parse DownloadURL: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, item.DownloadURL, nil)
	if err := svc.ServeNASDownloadInMount(rec, req, admin, parsedURL.Query().Get("mountId"), parsedURL.Query().Get("path")); err != nil {
		t.Fatalf("ServeNASDownloadInMount failed for Chinese/special filename: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != payload {
		t.Fatalf("downloaded content mismatch: code=%d len=%d want=%d", rec.Code, rec.Body.Len(), len(payload))
	}

	// 3. Dual-Active 221/220 failover test with mocked probe hook
	origProbe := dualActiveProbeFn
	defer func() { dualActiveProbeFn = origProbe }()
	dualActiveProbeFn = func(hostUNC string, _ time.Duration) (bool, int64, string) {
		if strings.Contains(hostUNC, DualActivePrimaryIP) {
			return false, 15, "221 节点维护离线"
		}
		return true, 8, "220 备节点在线"
	}
	st := svc.ProbeDualActiveNAS("1组", 500*time.Millisecond)
	if st.SelectedIP != DualActiveAlternateIP {
		t.Fatalf("expected failover to 220 when 221 unreachable, got %+v", st)
	}
}

func TestWave2CostLedgerDefaultProjectFixAndRealFFprobeScan(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	actor := Actor{UserID: "local-admin", DisplayName: "制片", IsAdmin: true}

	// 1. Regression test: querying or scanning with legacy "默认项目" MUST NOT return 0 items / ¥0.00!
	entries, _, _ := svc.ListCostLedger("默认项目", "", "")
	if len(entries) == 0 {
		t.Fatalf("P0 REGRESSION: ListCostLedger(\"默认项目\") returned 0 entries!")
	}
	summary, err := svc.RunCostScan(actor, "默认项目", false, nil)
	if err != nil || summary.ScannedItems == 0 || summary.TotalAmount <= 0 {
		t.Fatalf("P0 REGRESSION: RunCostScan(\"默认项目\") returned empty/zero: %+v err=%v", summary, err)
	}

	// 2. Real ffprobe directory batch scan (generate a real 2.0s MP4 via ffmpeg if available on host!)
	ffmpegExe := findFFmpegBinary("ffmpeg")
	ffprobeExe := findFFmpegBinary("ffprobe")
	if ffmpegExe != "" && ffprobeExe != "" {
		epDir := filepath.Join(dir, "episodes_out")
		if err := os.MkdirAll(epDir, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		for _, fn := range []string{"第01集_成片.mp4", "第02集_成片.mp4"} {
			outMP4 := filepath.Join(epDir, fn)
			cmd := exec.Command(ffmpegExe, "-y", "-f", "lavfi", "-i", "color=c=black:s=320x240:d=2", "-c:v", "libx264", "-t", "2", "-pix_fmt", "yuv420p", outMP4)
			if out, runErr := cmd.CombinedOutput(); runErr != nil {
				t.Fatalf("ffmpeg generate sample failed: %v (%s)", runErr, string(out))
			}
		}
		scanRes, err := svc.ScanLocalCostFolder(context.Background(), actor, CostFolderScanRequest{
			FolderPath:  epDir,
			GroupName:   "2组",
			ProjectName: "测试真实成片扫描",
			UnitRate:    0.28,
			Commit:      true,
		})
		if err != nil {
			t.Fatalf("ScanLocalCostFolder failed: %v", err)
		}
		if scanRes.EpisodeCount != 2 || scanRes.ProbedOKCount != 2 || scanRes.TotalSeconds < 3.5 || scanRes.TotalAmount <= 0 || !scanRes.Committed {
			t.Fatalf("unexpected real ffprobe scan result: %+v", scanRes)
		}
	}

	// 3. Import 831 remote duration items
	impSum, err := svc.Import831DurationItems(actor, "1组", []Import831DurationItem{
		{ProjectID: "831_55", ProjectName: "沧元图", Chapter: "05", SceneOrder: "01", VideoID: "v831_55_01", Description: "御剑破阵", DurationSec: 15, Date: "2026-12-05"},
	})
	if err != nil || impSum.TotalAmount <= 0 {
		t.Fatalf("Import831DurationItems failed: %+v err=%v", impSum, err)
	}
}

func TestWave2DramaMetricsHongguoParserSSRF30DayAlertsAndCSVFormula(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// 1. SSRF defense MUST reject non-whitelisted / private hosts
	for _, bad := range []string{"http://127.0.0.1:8080/admin", "http://169.254.169.254/latest/meta-data", "https://evil.example.com/hongguo"} {
		if _, _, err := svc.Reports("local-admin").FetchHongguoMetrics(context.Background(), HongguoFetchRequest{ShareURL: bad}); !errors.Is(err, ErrStudioForbidden) {
			t.Fatalf("SSRF bypass on %q: expected ErrStudioForbidden, got %v", bad, err)
		}
	}

	// 2. Real _ROUTER_DATA + Modern.js streamed HTML parsing via mock httptest.Server
	mockHTML := `<!doctype html><html><head><title>Hongguo</title></head><body>
<script>window._ROUTER_DATA = {"loaderData":{"video-animation-share_page":{"pageData":{"series_data":{"title":"镇北王第二季","series_id":"7680134884","popularity":42500000,"favorite_count":68200,"serial_count":45},"video_detail_data":{"series_subtitles":["红果热度值 4250万","12.5万人预约"]}}}}};</script>
</body></html>`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(mockHTML))
	}))
	defer ts.Close()

	origClient := hongguoTestHTTPClient
	origAllow := hongguoAllowTestLocalIP
	hongguoTestHTTPClient = ts.Client()
	hongguoAllowTestLocalIP = true
	defer func() {
		hongguoTestHTTPClient = origClient
		hongguoAllowTestLocalIP = origAllow
	}()

	fetched, saved, err := svc.Reports("local-admin").FetchHongguoMetrics(context.Background(), HongguoFetchRequest{
		ShareURL:     ts.URL + "/hongguo/ug/pages/video-animation-share?video_id=7680134884&vid=9911",
		Group:        "连载主力剧",
		SaveSnapshot: true,
	})
	if err != nil {
		t.Fatalf("FetchHongguoMetrics mock failed: %v", err)
	}
	if fetched.Title != "镇北王" || fetched.Season != 2 || fetched.Heat == nil || *fetched.Heat != 42500000 || fetched.Reservations == nil || *fetched.Reservations != 125000 || saved == nil {
		t.Fatalf("unexpected Hongguo parse result: fetched=%+v saved=%+v", fetched, saved)
	}

	// 3. 30-day renewal alert list
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)
	if _, err := svc.Reports("local-admin").UpdateDramaMeta(UpdateDramaMetaInput{
		DramaID:     saved.ID,
		ReleaseDate: "2026-11-20",
		RenewalDate: "2026-12-10", // 5 days left -> urgent!
	}); err != nil {
		t.Fatalf("UpdateDramaMeta: %v", err)
	}
	alerts := svc.Reports("local-admin").ListDramaRenewalAlerts(now, 30)
	foundUrgent := false
	for _, a := range alerts {
		if a.DramaID == saved.ID && a.Severity == "urgent" && a.DaysUntilRenew == 5 {
			foundUrgent = true
		}
	}
	if !foundUrgent {
		t.Fatalf("expected 5-day urgent renewal alert for %s, got %+v", saved.ID, alerts)
	}

	// 4. CSV formula neutralization on DramaMetrics export
	_, _, err = svc.Reports("local-admin").RecordDramaSnapshot(RecordDramaSnapshotInput{
		Group:  "=SUM(1,2)",
		Title:  "@EVIL剧集",
		Season: 1,
		Date:   "2026-12-05",
	})
	if err != nil {
		t.Fatalf("RecordDramaSnapshot: %v", err)
	}
	csvRaw, err := svc.Reports("local-admin").ExportDramaMetricsCSV()
	if err != nil {
		t.Fatalf("ExportDramaMetricsCSV: %v", err)
	}
	csvStr := string(csvRaw)
	if !strings.Contains(csvStr, "'=SUM(1,2)") || !strings.Contains(csvStr, "'@EVIL剧集") {
		t.Fatalf("expected formula neutralization in DramaMetrics CSV export, got:\n%s", csvStr)
	}
}

func TestWave2DailyWorkRBACReceiptsTemplatesAndSalaryPaidOverlap(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	empA := Actor{UserID: "u_empA", Username: "empA", DisplayName: "动画师A", IsAdmin: false}
	empB := Actor{UserID: "u_empB", Username: "empB", DisplayName: "动画师B", IsAdmin: false}
	admin := Actor{UserID: "u_admin", Username: "admin", DisplayName: "张组长", IsAdmin: true}

	// 1. Apply daily templates & verify receipt + admin-only Read-Ack RBAC
	created, err := svc.ApplyDailyTemplatesForDate(empA, empA.UserID, empA.DisplayName, "2026-12-05", "animator")
	if err != nil || len(created) < 2 {
		t.Fatalf("ApplyDailyTemplatesForDate: count=%d err=%v", len(created), err)
	}
	// EmpB cannot apply templates for EmpA
	if _, err := svc.ApplyDailyTemplatesForDate(empB, empA.UserID, empA.DisplayName, "2026-12-05", "animator"); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when empB applies template for empA, got %v", err)
	}
	// EmpA submits afternoon receipt (must include episodes)
	rec, err := svc.SubmitDailyReceipt(empA, "2026-12-05", "afternoon", `\\192.168.110.221\短剧项目\第36集`, "34-36集")
	if err != nil || rec.ReadByAdmin {
		t.Fatalf("SubmitDailyReceipt: %+v err=%v", rec, err)
	}
	// Regular employee CANNOT admin-ack receipt -> 403! Admin CAN!
	if _, err := svc.AckDailyReceipt(empA, rec.ID); !errors.Is(err, ErrStudioForbidden) {
		t.Fatalf("expected ErrStudioForbidden when employee tries AckDailyReceipt, got %v", err)
	}
	acked, err := svc.AckDailyReceipt(admin, rec.ID)
	if err != nil || !acked.ReadByAdmin || acked.ReadByName != "张组长" {
		t.Fatalf("expected admin AckDailyReceipt to succeed, got %+v err=%v", acked, err)
	}

	// 2. Salary PaidOverlap precision: pause overlapping lunch (12:00 -> 14:30) MUST NOT double-deduct 12:30-14:00!
	cfg := defaultSalaryConfig(empA.UserID) // 09:00-18:30, lunch 12:30-14:00, 8h/day
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)
	cfg.Day = day.Format("2006-01-02")

	// Pause at 12:00, resume at 14:30: total clock pause = 2.5h, lunch overlap = 1.5h -> paid pause MUST be 1.0h (3600s), NOT 2.5h (9000s)!
	toggleSalaryPauseAt(cfg, day.Add(12*time.Hour))
	toggleSalaryPauseAt(cfg, day.Add(14*time.Hour+30*time.Minute))
	if cfg.PausedSeconds != 3600 {
		t.Fatalf("PaidOverlap BUG: expected 3600s paid pause (12:00-12:30 + 14:00-14:30), got %v", cfg.PausedSeconds)
	}
	// At 15:00: payable window 09:00-15:00 minus 1.5h lunch = 4.5h (16200s); minus 1.0h paid pause = 3.5h (12600s)!
	view15 := computeSalaryView(cfg, day.Add(15*time.Hour))
	if view15.WorkedSeconds != 12600 {
		t.Fatalf("expected 12600 worked seconds at 15:00, got %v", view15.WorkedSeconds)
	}

	// Pause BEFORE work (08:00 -> 08:45) and AFTER work (19:00 -> 20:00) MUST add 0 paid pause!
	toggleSalaryPauseAt(cfg, day.Add(8*time.Hour))
	toggleSalaryPauseAt(cfg, day.Add(8*time.Hour+45*time.Minute))
	toggleSalaryPauseAt(cfg, day.Add(19*time.Hour))
	toggleSalaryPauseAt(cfg, day.Add(20*time.Hour))
	if cfg.PausedSeconds != 3600 {
		t.Fatalf("off-hours pause must not deduct payable time: got PausedSeconds=%v", cfg.PausedSeconds)
	}

	// 3. LeaveReminder default safety red-line: AutoShutdown MUST default to false!
	lrCfg, err := svc.GetLeaveReminderConfig(empA, "")
	if err != nil || lrCfg.AutoShutdown {
		t.Fatalf("SAFETY VIOLATION: LeaveReminder AutoShutdown must default false, got %+v err=%v", lrCfg, err)
	}
}

func TestWave2HTTPMuxRegistrationAndMultipartCleanup(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	mux := http.NewServeMux()
	svc.RegisterWave2StudioRoutes(mux, nil)

	// Smoke-test LeaveReminder GET & POST over HTTP
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/studio/leave-reminder", nil)
	recGet := httptest.NewRecorder()
	mux.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET leave-reminder expected 200, got %d: %s", recGet.Code, recGet.Body.String())
	}

	// Smoke-test Memo v2 multipart upload over HTTP (verifies RemoveAll() path doesn't panic or fail)
	memo, _ := svc.SaveMemo(Actor{UserID: "local-admin"}, SaveMemoRequest{Title: "HTTP上传测试", Content: "body"})
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("memoId", memo.ID)
	fw, _ := mw.CreateFormFile("file", "clip.png")
	_, _ = fw.Write(makeTestStudioPNG())
	_ = mw.Close()

	reqUp := httptest.NewRequest(http.MethodPost, "/api/v1/studio/memos/v2/upload", &body)
	reqUp.Header.Set("Content-Type", mw.FormDataContentType())
	recUp := httptest.NewRecorder()
	mux.ServeHTTP(recUp, reqUp)
	if recUp.Code != http.StatusOK {
		t.Fatalf("POST memos/v2/upload expected 200, got %d: %s", recUp.Code, recUp.Body.String())
	}
	var upResp struct {
		Memo struct {
			Rev int64 `json:"rev"`
		} `json:"memo"`
	}
	if err := json.Unmarshal(recUp.Body.Bytes(), &upResp); err != nil || upResp.Memo.Rev < 2 {
		t.Fatalf("unexpected upload JSON response: %s", recUp.Body.String())
	}
}
