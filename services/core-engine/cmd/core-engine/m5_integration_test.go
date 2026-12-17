package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
)

func TestM5Catalog37ZeroPlaceholderAudit(t *testing.T) {
	tools := catalog.AllTools()
	if len(tools) != 45 {
		t.Fatalf("expected exactly 45 registered tools in catalog.AllTools(), got %d", len(tools))
	}
	hasOverseas := false
	hasSkillHub := false
	for _, tool := range tools {
		if tool.ID == "overseas-drama-ranking" {
			hasOverseas = true
		}
		if tool.ID == "skill-hub" {
			hasSkillHub = true
		}
	}
	if !hasOverseas {
		t.Fatalf("expected catalog.AllTools() to include overseas-drama-ranking")
	}
	if !hasSkillHub {
		t.Fatalf("expected catalog.AllTools() to include skill-hub")
	}

	appJSPath := filepath.Join(resolveCanonicalWebDir(), "app.js")
	rawJS, err := os.ReadFile(appJSPath)
	if err != nil {
		t.Fatalf("read app.js failed: %v", err)
	}
	jsText := string(rawJS)

	if strings.Contains(jsText, "renderModuleBridgeCard") {
		t.Fatalf("ZERO-PLACEHOLDER VIOLATION: renderModuleBridgeCard still exists in apps/workspace-web/app.js!")
	}

	for _, tool := range tools {
		quoted := `"` + tool.ID + `"`
		if !strings.Contains(jsText, quoted) && !strings.Contains(jsText, "`"+tool.ID+"`") {
			t.Fatalf("tool ID %q (%s) is missing explicit routing in apps/workspace-web/app.js!", tool.ID, tool.Name)
		}
	}
}

func TestM5ServerModeMultiTenantSecurity831DocxAndSandbox(t *testing.T) {
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dir,
		PublicURL: "https://studio.test",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// User 1 = Bootstrapped Admin, User 2 = Member Alice, User 3 = Member Bob
	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "m5_admin", "Admin#2026!")
	aliceTok, aliceID := registerHelper(t, srv.URL, "m5_alice", "Alice#2026!", "编剧Alice")
	bobTok, _ := registerHelper(t, srv.URL, "m5_bob", "Bob#2026!", "剪辑Bob")

	doReq := func(method, path, token string, body any) (*http.Response, []byte) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, raw
	}

	// 1. Private Memo 403 Isolation + Share + One-Click Revoke Share
	rCreate, rawCreate := doReq(http.MethodPost, "/api/v1/studio/memos", aliceTok, map[string]any{
		"title":   "Alice 绝密大纲",
		"content": "第80集大结局反转手稿",
		"tags":    []string{"核心机密"},
	})
	if rCreate.StatusCode != http.StatusOK {
		t.Fatalf("Alice create memo failed (%d): %s", rCreate.StatusCode, string(rawCreate))
	}
	var memoWrap struct {
		Memo struct {
			ID string `json:"id"`
		} `json:"memo"`
	}
	_ = json.Unmarshal(rawCreate, &memoWrap)
	memoID := memoWrap.Memo.ID

	// Bob & Admin reading/modifying/deleting Alice's unshared private memo -> MUST be 403 Forbidden!
	for _, attackerTok := range []string{bobTok, adminTok} {
		rGet, _ := doReq(http.MethodGet, "/api/v1/studio/memos?id="+memoID, attackerTok, nil)
		if rGet.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden reading private memo, got %d", rGet.StatusCode)
		}
		rEdit, _ := doReq(http.MethodPost, "/api/v1/studio/memos", attackerTok, map[string]any{
			"id": memoID, "title": "Tampered", "content": "Hacked",
		})
		if rEdit.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden editing private memo, got %d", rEdit.StatusCode)
		}
		rDel, _ := doReq(http.MethodPost, "/api/v1/studio/memos/delete", attackerTok, map[string]any{"memoId": memoID})
		if rDel.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden deleting private memo, got %d", rDel.StatusCode)
		}
	}

	// Alice shares memo -> Bob can read (200 OK), then Alice revokes share -> Bob immediately gets 403 Forbidden!
	rShare, _ := doReq(http.MethodPost, "/api/v1/studio/memos/share", aliceTok, map[string]any{"memoId": memoID, "shared": true})
	if rShare.StatusCode != http.StatusOK {
		t.Fatalf("share memo failed: %d", rShare.StatusCode)
	}
	rBobReadShared, _ := doReq(http.MethodGet, "/api/v1/studio/memos?id="+memoID, bobTok, nil)
	if rBobReadShared.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for Bob on shared memo, got %d", rBobReadShared.StatusCode)
	}
	rRevoke, _ := doReq(http.MethodPost, "/api/v1/studio/memos/share", aliceTok, map[string]any{"memoId": memoID, "shared": false})
	if rRevoke.StatusCode != http.StatusOK {
		t.Fatalf("revoke share failed: %d", rRevoke.StatusCode)
	}
	rBobAfterRevoke, _ := doReq(http.MethodGet, "/api/v1/studio/memos?id="+memoID, bobTok, nil)
	if rBobAfterRevoke.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden after revoking memo share, got %d", rBobAfterRevoke.StatusCode)
	}

	// 2. Personal Salary & Pet State Cross-User 403 Isolation
	rSalCross, _ := doReq(http.MethodGet, "/api/v1/studio/home?userId="+aliceID, bobTok, nil)
	if rSalCross.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on cross-user salary read, got %d", rSalCross.StatusCode)
	}
	rPetCross, _ := doReq(http.MethodGet, "/api/v1/ecosystem/pets/state?userId="+aliceID, bobTok, nil)
	if rPetCross.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on cross-user pet state read, got %d", rPetCross.StatusCode)
	}

	// 3. Daily Work RBAC (Member vs Admin Afternoon Verification)
	rTask, rawTask := doReq(http.MethodPost, "/api/v1/studio/daily-work", aliceTok, map[string]any{
		"date":  "2026-12-05",
		"title": "第30集831台词复核",
	})
	if rTask.StatusCode != http.StatusOK {
		t.Fatalf("Alice create daily task failed: %d", rTask.StatusCode)
	}
	var taskWrap struct {
		Task struct {
			ID string `json:"id"`
		} `json:"task"`
	}
	_ = json.Unmarshal(rawTask, &taskWrap)

	rBobTamperTask, _ := doReq(http.MethodPost, "/api/v1/studio/daily-work/stage", bobTok, map[string]any{
		"taskId": taskWrap.Task.ID, "stage": "morning_submit",
	})
	if rBobTamperTask.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Bob modifies Alice's daily task, got %d", rBobTamperTask.StatusCode)
	}
	rAdminVerify, _ := doReq(http.MethodPost, "/api/v1/studio/daily-work/stage", adminTok, map[string]any{
		"taskId": taskWrap.Task.ID, "stage": "afternoon_verify",
	})
	if rAdminVerify.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK when Admin verifies daily task, got %d", rAdminVerify.StatusCode)
	}

	// 4. 831 Template Guard over HTTP
	rBadTpl, rawBadTpl := doReq(http.MethodPost, "/api/v1/831/analysis/run", aliceTok, map[string]any{
		"projectId":  "scp_seed_831",
		"templateId": "831-no-music-7.2",
	})
	if rBadTpl.StatusCode != http.StatusBadRequest || !strings.Contains(string(rawBadTpl), "请联系管理员增加时长规则") {
		t.Fatalf("expected 400 with template rule hint, got %d: %s", rBadTpl.StatusCode, string(rawBadTpl))
	}
	rGoodTpl, _ := doReq(http.MethodPost, "/api/v1/831/analysis/run", aliceTok, map[string]any{
		"projectId":        "scp_seed_831",
		"templateId":       "831-general-7.2",
		"minutesPerPerson": 35,
	})
	if rGoodTpl.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for 831-general-7.2 analysis, got %d", rGoodTpl.StatusCode)
	}

	// 4b. 831 HTML Report 404 & Cross-User 403 Regression (zero RWMutex fatal crash!)
	rMissingRep, _ := doReq(http.MethodGet, "/api/v1/831/batches/report.html?batchId=b831_missing", aliceTok, nil)
	if rMissingRep.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on missing 831 batch report, got %d", rMissingRep.StatusCode)
	}
	rSchedBatch, rawSchedBatch := doReq(http.MethodPost, "/api/v1/831/batches", aliceTok, map[string]any{
		"projectId":    "scp_seed_831",
		"templateId":   "831-general-7.2",
		"startChapter": "40-3",
		"endChapter":   "40-3",
		"scheduledAt":  time.Now().Add(2 * time.Hour).Format(time.RFC3339),
	})
	if rSchedBatch.StatusCode != http.StatusOK {
		t.Fatalf("create scheduled 831 batch failed: %d", rSchedBatch.StatusCode)
	}
	var bWrap struct {
		Batch struct {
			ID string `json:"id"`
		} `json:"batch"`
	}
	_ = json.Unmarshal(rawSchedBatch, &bWrap)
	rBobStealRep, _ := doReq(http.MethodGet, "/api/v1/831/batches/report.html?batchId="+bWrap.Batch.ID, bobTok, nil)
	if rBobStealRep.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when Bob requests Alice's 831 report, got %d", rBobStealRep.StatusCode)
	}

	// 5. Real .docx HTTP Export Verification
	rDocx, rawDocx := doReq(http.MethodPost, "/api/v1/creation/copywriting/export.docx", aliceTok, map[string]any{
		"title": "推剧定稿测试",
		"text":  "第一行台词\n第二行台词",
	})
	if rDocx.StatusCode != http.StatusOK {
		t.Fatalf("export.docx failed: %d", rDocx.StatusCode)
	}
	if _, zErr := zip.NewReader(bytes.NewReader(rawDocx), int64(len(rawDocx))); zErr != nil {
		t.Fatalf("HTTP exported .docx is not a valid ZIP OpenXML archive: %v", zErr)
	}

	// 6. Subtitle Removal Host Path Escape Blocked with 403 Forbidden
	rSubEscape, _ := doReq(http.MethodPost, "/api/v1/creation/subtitle-removal", bobTok, map[string]any{
		"inputVideoPath": `C:\Windows\win.ini`,
		"x":              10, "y": 75, "width": 80, "height": 15,
	})
	if rSubEscape.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on host path in subtitle-removal, got %d", rSubEscape.StatusCode)
	}

	// 7. Piik Real-Time WebSocket Screen Share Signaling & Frame Relay between Alice and Bob
	cAlice, rAlice := dialRawWebSocket(t, srv.Listener.Addr().String(), "/ws/piik?roomId=piik-studio-main&token="+url.QueryEscape(aliceTok))
	defer cAlice.Close()
	cBob, rBob := dialRawWebSocket(t, srv.Listener.Addr().String(), "/ws/piik?roomId=piik-studio-main&token="+url.QueryEscape(bobTok))
	defer cBob.Close()

	_ = cAlice.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = readServerWSFrame(rAlice) // welcome

	sendMaskedTextWSFrame(t, cAlice, `{"type":"screen_frame","dataUrl":"data:image/jpeg;base64,/9j/4AAQSkZJRg=="}`)
	_ = cBob.SetReadDeadline(time.Now().Add(2 * time.Second))
	gotScreen := false
	for i := 0; i < 5; i++ {
		fr, rErr := readServerWSFrame(rBob)
		if rErr != nil {
			break
		}
		if strings.Contains(string(fr), `"screen_frame"`) && strings.Contains(string(fr), "编剧Alice") {
			gotScreen = true
			break
		}
	}
	if !gotScreen {
		t.Fatalf("expected Bob to receive Alice's live Piik screen_frame over WebSocket")
	}
}

func sendMaskedTextWSFrame(t *testing.T, conn net.Conn, text string) {
	t.Helper()
	payload := []byte(text)
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	var buf bytes.Buffer
	buf.WriteByte(0x81) // FIN + Text
	n := len(payload)
	if n < 126 {
		buf.WriteByte(0x80 | byte(n))
	} else {
		buf.WriteByte(0x80 | 126)
		_ = binary.Write(&buf, binary.BigEndian, uint16(n))
	}
	buf.Write(mask[:])
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}
	buf.Write(masked)
	if _, err := conn.Write(buf.Bytes()); err != nil {
		t.Fatalf("write masked WS frame failed: %v", err)
	}
}
