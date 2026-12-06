package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestWave2IntegrationLocalAllRouteGroups(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")

	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(local) failed: %v", err)
	}
	defer app.Shutdown()

	ts := httptest.NewServer(app.Handler)
	defer ts.Close()

	// =========================================================================
	// Group R5: Editing 10-Tool Wave 2 Routes
	// =========================================================================
	resp, raw := doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/editing/tools/env", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("R5 GET /api/v1/editing/tools/env failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R5 editing/tools/env: %s", truncateForLog(string(raw), 320))

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/editing/jobs", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("R5 GET /api/v1/editing/jobs failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/editing/jianying/codec", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"codec"`) {
		t.Fatalf("R5 GET /api/v1/editing/jianying/codec failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// Generate and fetch a real border detector HTML report
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/editing/border-detector/report", map[string]any{
		"scanTarget": "Wave2集成冒烟目录",
		"results": []map[string]any{
			{
				"fileName":  "ep01.mp4",
				"width":     1080,
				"height":    1920,
				"hasBorder": true,
				"top":       120,
				"bottom":    120,
				"status":    "border_detected",
			},
		},
	}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"reportId"`) {
		t.Fatalf("R5 POST /api/v1/editing/border-detector/report failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	var reportOut struct {
		ReportID string `json:"reportId"`
	}
	_ = json.Unmarshal(raw, &reportOut)
	if reportOut.ReportID != "" {
		resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/editing/border-detector/report?id="+url.QueryEscape(reportOut.ReportID), nil, nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(strings.ToLower(string(raw)), "<html") {
			t.Fatalf("R5 GET /api/v1/editing/border-detector/report failed: status=%d", resp.StatusCode)
		}
	}

	// =========================================================================
	// Group R6: AI Creation 6-Tool Wave 2 Routes
	// =========================================================================
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/vsr/probe", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("R6 GET /api/v1/creation/vsr/probe failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R6 vsr/probe: %s", truncateForLog(string(raw), 260))

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/audio-library/v2?page=1&pageSize=10", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"items"`) {
		t.Fatalf("R6 GET /api/v1/creation/audio-library/v2 failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	var audioV2 struct {
		Total int `json:"total"`
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(raw, &audioV2)
	t.Logf("R6 audio-library/v2: total=%d pageItems=%d", audioV2.Total, len(audioV2.Items))
	if len(audioV2.Items) > 0 && audioV2.Items[0].ID != "" {
		rangeReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/creation/audio-library/stream-v2/"+url.PathEscape(audioV2.Items[0].ID), nil)
		rangeReq.Header.Set("Range", "bytes=0-63")
		rangeResp, rErr := http.DefaultClient.Do(rangeReq)
		if rErr != nil {
			t.Fatalf("R6 stream-v2 range req error: %v", rErr)
		}
		_, _ = io.ReadAll(rangeResp.Body)
		_ = rangeResp.Body.Close()
		if rangeResp.StatusCode != http.StatusPartialContent && rangeResp.StatusCode != http.StatusOK {
			t.Fatalf("R6 stream-v2 expected 206/200, got %d", rangeResp.StatusCode)
		}
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/skills/combat/library", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"fileCount"`) {
		t.Fatalf("R6 GET /api/v1/creation/skills/combat/library failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R6 combat/library: %s", truncateForLog(string(raw), 220))

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/skills/bgm/library", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"fileCount"`) {
		t.Fatalf("R6 GET /api/v1/creation/skills/bgm/library failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R6 bgm/library: %s", truncateForLog(string(raw), 220))

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/manga/extension-status", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"available":true`) {
		t.Fatalf("R6 GET /api/v1/creation/manga/extension-status failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R6 manga/extension-status: %s", truncateForLog(string(raw), 260))

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/covers/photoshop/probe", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("R6 GET /api/v1/creation/covers/photoshop/probe failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R6 photoshop/probe: %s", truncateForLog(string(raw), 240))

	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/creation/copywriting/extract", map[string]any{
		"title":     "第1集测试剧本",
		"inputText": "第1集\n林风：拔剑吧！\n沈青衣：这把剑，我等了三年。\n旁白：风雪夜，寒光初现。",
	}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"items"`) {
		t.Fatalf("R6 POST /api/v1/creation/copywriting/extract failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// =========================================================================
	// Group R7: Studio Management 7-Tool Wave 2 Routes
	// =========================================================================
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/studio/nas/v2/mounts", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"dualActive"`) {
		t.Fatalf("R7 GET /api/v1/studio/nas/v2/mounts failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/studio/nas/v2/dual-active", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"dualActive"`) {
		t.Fatalf("R7 GET /api/v1/studio/nas/v2/dual-active failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/studio/drama-metrics/v2/renewal-alerts?days=30", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"windowDays":30`) {
		t.Fatalf("R7 GET /api/v1/studio/drama-metrics/v2/renewal-alerts failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/studio/daily-work/v2/templates", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"templates"`) {
		t.Fatalf("R7 GET /api/v1/studio/daily-work/v2/templates failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/studio/daily-work/v2/receipt", map[string]any{
		"phase":      "morning",
		"resultText": "第01-05集已完成精剪交付",
		"episodes":   "5",
	}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"receipt"`) {
		t.Fatalf("R7 POST /api/v1/studio/daily-work/v2/receipt failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	var recOut struct {
		Receipt struct {
			ID     string `json:"id"`
			UserID string `json:"userId"`
		} `json:"receipt"`
	}
	_ = json.Unmarshal(raw, &recOut)
	if recOut.Receipt.ID == "" {
		t.Fatalf("R7 receipt missing ID: %s", string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/studio/daily-work/v2/receipt/ack", map[string]any{
		"receiptId": recOut.Receipt.ID,
	}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"readByAdmin":true`) {
		t.Fatalf("R7 POST /api/v1/studio/daily-work/v2/receipt/ack failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/studio/leave-reminder", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"autoShutdown":false`) {
		t.Fatalf("R7 GET /api/v1/studio/leave-reminder failed or violated autoShutdown=false safety red-line: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/studio/memos/v2/save", map[string]any{
		"title":   "Wave2 集成备忘录",
		"content": "验证原子写入与 TXT/DOCX/PDF 导出",
	}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"memo"`) {
		t.Fatalf("R7 POST /api/v1/studio/memos/v2/save failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	var memoOut struct {
		Memo struct {
			ID string `json:"id"`
		} `json:"memo"`
	}
	_ = json.Unmarshal(raw, &memoOut)
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/studio/memos/v2/export?format=txt&id="+url.QueryEscape(memoOut.Memo.ID), nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "Wave2") {
		t.Fatalf("R7 GET /api/v1/studio/memos/v2/export failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// =========================================================================
	// Group R8: Ecosystem 7-Tool Wave 2 Routes
	// =========================================================================
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/pets/library?limit=10", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"characters"`) {
		t.Fatalf("R8 GET /api/v1/ecosystem/pets/library failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R8 pets/library: %s", truncateForLog(string(raw), 260))

	// Verify sprite preview PNG stream for bundled default pet
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/pets/preview?id=dsh-default&mode=frame", nil, nil)
	if resp.StatusCode == http.StatusOK && len(raw) >= 8 {
		if raw[0] != 0x89 || raw[1] != 0x50 || raw[2] != 0x4E || raw[3] != 0x47 {
			t.Fatalf("R8 pets/preview did not return valid PNG bytes")
		}
		t.Logf("R8 pets/preview PNG stream ok: %d bytes", len(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/arcade/catalog", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"games"`) {
		t.Fatalf("R8 GET /api/v1/ecosystem/arcade/catalog failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/arcade/fc/roms?limit=10", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"roms"`) {
		t.Fatalf("R8 GET /api/v1/ecosystem/arcade/fc/roms failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R8 arcade/fc/roms: %s", truncateForLog(string(raw), 260))

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/arcade/republic/status", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"republic"`) {
		t.Fatalf("R8 GET /api/v1/ecosystem/arcade/republic/status failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/piik/lan/status", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"piik"`) {
		t.Fatalf("R8 GET /api/v1/ecosystem/piik/lan/status failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	t.Logf("R8 piik/lan/status: %s", truncateForLog(string(raw), 260))

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/piik/lan/qr?url="+url.QueryEscape("http://192.168.1.88:9527"), nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "<svg") {
		t.Fatalf("R8 GET /api/v1/ecosystem/piik/lan/qr failed: status=%d body=%s", resp.StatusCode, truncateForLog(string(raw), 200))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/lx-music/status", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"status"`) {
		t.Fatalf("R8 GET /api/v1/ecosystem/lx-music/status failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/film/status", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"status"`) {
		t.Fatalf("R8 GET /api/v1/ecosystem/film/status failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
}

func TestWave2IntegrationServerModeJWTQueryTokenAndStudioActorACL(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")

	app, err := BuildApp(AppConfig{
		Mode:    "server",
		DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(server) failed: %v", err)
	}
	defer app.Shutdown()

	ts := httptest.NewServer(app.Handler)
	defer ts.Close()

	// 1. All Wave 2 endpoints MUST reject anonymous requests in server mode with 401
	anonChecks := []string{
		"/api/v1/editing/tools/env",
		"/api/v1/editing/jobs",
		"/api/v1/editing/jianying/codec",
		"/api/v1/creation/vsr/probe",
		"/api/v1/creation/audio-library/v2",
		"/api/v1/creation/skills/combat/library",
		"/api/v1/creation/skills/bgm/library",
		"/api/v1/creation/manga/extension-status",
		"/api/v1/creation/covers/photoshop/probe",
		"/api/v1/studio/nas/v2/mounts",
		"/api/v1/studio/drama-metrics/v2/renewal-alerts",
		"/api/v1/studio/daily-work/v2/templates",
		"/api/v1/studio/leave-reminder",
		"/api/v1/ecosystem/pets/library",
		"/api/v1/ecosystem/arcade/catalog",
		"/api/v1/ecosystem/arcade/fc/roms",
		"/api/v1/ecosystem/piik/lan/status",
		"/api/v1/ecosystem/lx-music/status",
		"/api/v1/ecosystem/film/status",
	}
	for _, ep := range anonChecks {
		resp, _ := doJSONReq(t, ts.URL, http.MethodGet, ep, nil, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for anonymous server-mode GET %s, got %d", ep, resp.StatusCode)
		}
	}

	// 2. Register two regular members: Alice and Bob
	registerUser := func(username, password, machineID string) (string, string) {
		resp, raw := doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/auth/register", map[string]any{
			"username":    username,
			"password":    password,
			"displayName": username,
			"machineId":   machineID,
		}, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("register %s failed: status=%d body=%s", username, resp.StatusCode, string(raw))
		}
		var out struct {
			Token string `json:"token"`
			User  struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		_ = json.Unmarshal(raw, &out)
		if out.Token == "" || out.User.ID == "" {
			t.Fatalf("register %s returned empty token/id: %s", username, string(raw))
		}
		return out.User.ID, out.Token
	}

	aliceID, aliceTok := registerUser("wave2alice", "AlicePass!2026", "HHM-W2A1-B2C3-D4E5-0001")
	_, bobTok := registerUser("wave2bob", "BobPass!2026", "HHM-W2B1-B2C3-D4E5-0002")
	aliceAuth := map[string]string{"Authorization": "Bearer " + aliceTok}
	bobAuth := map[string]string{"Authorization": "Bearer " + bobTok}

	// 3. Authenticated Bearer requests succeed across all 4 Wave 2 route groups
	for _, ep := range anonChecks {
		resp, raw := doJSONReq(t, ts.URL, http.MethodGet, ep, nil, aliceAuth)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for server-mode Bearer GET %s, got %d body=%s", ep, resp.StatusCode, string(raw))
		}
	}

	// 4. Verify studioMediaAuthWrap injects exact studio.Actor via studio.WithActorContext:
	//    - Alice creates a DailyWork receipt -> attributed to Alice
	//    - Non-admin Alice CANNOT ack a receipt (403)
	//    - Bob CANNOT view Alice's receipt
	resp, raw := doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/studio/daily-work/v2/receipt", map[string]any{
		"phase":      "morning",
		"resultText": "Alice云端上午交付回执",
	}, aliceAuth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Alice POST daily-work/v2/receipt failed: %d %s", resp.StatusCode, string(raw))
	}
	var aliceRec struct {
		Receipt struct {
			ID     string `json:"id"`
			UserID string `json:"userId"`
		} `json:"receipt"`
	}
	_ = json.Unmarshal(raw, &aliceRec)
	if aliceRec.Receipt.UserID != aliceID {
		t.Fatalf("studioMediaAuthWrap failed to inject Alice actor: want userId=%s got=%s", aliceID, aliceRec.Receipt.UserID)
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/studio/daily-work/v2/receipt/ack", map[string]any{
		"receiptId": aliceRec.Receipt.ID,
	}, aliceAuth)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when non-admin Alice tries to ack daily receipt, got %d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/studio/daily-work/v2/receipt", nil, bobAuth)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(raw), aliceRec.Receipt.ID) {
		t.Fatalf("Bob should not see Alice's private receipt: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// 5. Verify ?token= query authentication on R5 border report, R7 review snapshot media, and R8 QR SVG
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/editing/border-detector/report", map[string]any{
		"scanTarget": "Alice云端黑边检测",
		"results": []map[string]any{
			{
				"fileName":  "alice_ep01.mp4",
				"width":     1080,
				"height":    1920,
				"hasBorder": false,
				"status":    "clean",
			},
		},
	}, aliceAuth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Alice border report create failed: %d %s", resp.StatusCode, string(raw))
	}
	var rep struct {
		ReportID string `json:"reportId"`
	}
	_ = json.Unmarshal(raw, &rep)
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, fmt.Sprintf("/api/v1/editing/border-detector/report?id=%s&token=%s", url.QueryEscape(rep.ReportID), url.QueryEscape(aliceTok)), nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Alice ?token= border report fetch failed: %d %s", resp.StatusCode, string(raw))
	}

	// Upload a tiny PNG review snapshot as Alice, then fetch /snapshot-media/{id}?token=aliceTok
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/studio/reviews", map[string]any{
		"dramaTitle":  "Alice云端审片",
		"episodeCode": "EP01",
	}, aliceAuth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Alice create review session failed: %d %s", resp.StatusCode, string(raw))
	}
	var revSess struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	_ = json.Unmarshal(raw, &revSess)

	tinyPNG := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
		0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
		0x42, 0x60, 0x82,
	}
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	_ = mw.WriteField("sessionId", revSess.Session.ID)
	_ = mw.WriteField("timestampMs", "1234")
	_ = mw.WriteField("note", "画面对齐核验")
	fw, _ := mw.CreateFormFile("file", "snap.png")
	_, _ = fw.Write(tinyPNG)
	_ = mw.Close()

	snapReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/studio/reviews/snapshot", &form)
	snapReq.Header.Set("Content-Type", mw.FormDataContentType())
	snapReq.Header.Set("Authorization", "Bearer "+aliceTok)
	snapResp, err := http.DefaultClient.Do(snapReq)
	if err != nil {
		t.Fatalf("upload snapshot error: %v", err)
	}
	snapRaw, _ := io.ReadAll(snapResp.Body)
	_ = snapResp.Body.Close()
	if snapResp.StatusCode != http.StatusOK {
		t.Fatalf("upload snapshot failed: %d %s", snapResp.StatusCode, string(snapRaw))
	}
	var snapOut struct {
		Snapshot struct {
			URL string `json:"url"`
		} `json:"snapshot"`
	}
	_ = json.Unmarshal(snapRaw, &snapOut)
	if snapOut.Snapshot.URL == "" {
		t.Fatalf("snapshot response missing url: %s", string(snapRaw))
	}
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, snapOut.Snapshot.URL+"?token="+url.QueryEscape(aliceTok), nil, nil)
	if resp.StatusCode != http.StatusOK || len(raw) < 20 {
		t.Fatalf("snapshot-media ?token= fetch failed: %d len=%d", resp.StatusCode, len(raw))
	}

	// Query token works on Piik QR SVG
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/ecosystem/piik/lan/qr?url="+url.QueryEscape("http://10.0.0.8:8080")+"&token="+url.QueryEscape(aliceTok), nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "<svg") {
		t.Fatalf("piik/lan/qr ?token= failed: %d", resp.StatusCode)
	}

	// Legacy /api/v1/creation/audio-library/launch-lxmusic MUST stay forbidden in server mode
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/creation/audio-library/launch-lxmusic", map[string]any{}, aliceAuth)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for server-mode launch-lxmusic, got %d body=%s", resp.StatusCode, string(raw))
	}
}

func truncateForLog(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func buildValidTestWAV(sampleRate int, numSamples int, seed byte) []byte {
	dataSize := uint32(numSamples * 2) // 16-bit mono PCM
	buf := bytes.NewBuffer(make([]byte, 0, 44+int(dataSize)))
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36)+dataSize)
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))           // PCM chunk size
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))            // PCM format
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))            // mono
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))   // sample rate
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*2)) // byte rate
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))            // block align
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))           // bits per sample
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, dataSize)
	pcm := make([]byte, dataSize)
	for i := 0; i < numSamples; i++ {
		val := int16((i*37 + int(seed)*131) % 6000)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(val))
	}
	buf.Write(pcm)
	return buf.Bytes()
}

func TestWave2IntegrationCloudAudioACLJianyingAnd831Chapters(t *testing.T) {
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")

	// =========================================================================
	// Part A: Local mode smoke (cloud query, jianying/drafts 200, 831/chapters reachable, CORS DELETE)
	// =========================================================================
	localApp, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(local) failed: %v", err)
	}
	defer localApp.Shutdown()

	localTS := httptest.NewServer(localApp.Handler)
	defer localTS.Close()

	resp, raw := doJSONReq(t, localTS.URL, http.MethodGet, "/api/v1/creation/audio-library/cloud", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"items"`) {
		t.Fatalf("local GET /api/v1/creation/audio-library/cloud failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, localTS.URL, http.MethodGet, "/api/v1/creation/audio-library/jianying/drafts", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("local GET /api/v1/creation/audio-library/jianying/drafts failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSONReq(t, localTS.URL, http.MethodPost, "/api/v1/831/remote/episodes/chapters", map[string]any{
		"creationId": "cr_demo_001",
	}, nil)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		t.Fatalf("local POST /api/v1/831/remote/episodes/chapters should be mounted (not 404/405), got %d body=%s", resp.StatusCode, string(raw))
	}

	// Verify CORS preflight allows DELETE method
	optReq, _ := http.NewRequest(http.MethodOptions, localTS.URL+"/api/v1/creation/audio-library/cloud/cld_check", nil)
	optReq.Header.Set("Origin", "http://127.0.0.1:18660")
	optReq.Header.Set("Access-Control-Request-Method", "DELETE")
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil {
		t.Fatalf("CORS OPTIONS request failed: %v", err)
	}
	_ = optResp.Body.Close()
	allowMethods := optResp.Header.Get("Access-Control-Allow-Methods")
	if optResp.StatusCode != http.StatusNoContent || !strings.Contains(allowMethods, "DELETE") {
		t.Fatalf("expected CORS OPTIONS 204 with DELETE in Allow-Methods, got status=%d methods=%q", optResp.StatusCode, allowMethods)
	}

	// =========================================================================
	// Part B: Server mode multi-tenant ACL, anti-spoofing, HTTP 206 & ?token=
	// =========================================================================
	srvApp, err := BuildApp(AppConfig{
		Mode:    "server",
		DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(server) failed: %v", err)
	}
	defer srvApp.Shutdown()

	if _, err := srvApp.Auth.EnsureBootstrapAdmin("cloudadmin", "AdminPass!2026"); err != nil {
		t.Fatalf("EnsureBootstrapAdmin failed: %v", err)
	}

	ts := httptest.NewServer(srvApp.Handler)
	defer ts.Close()

	// Anonymous requests MUST be rejected with 401
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/creation/audio-library/cloud"},
		{http.MethodGet, "/api/v1/creation/audio-library/jianying/drafts"},
		{http.MethodPost, "/api/v1/831/remote/episodes/chapters"},
	} {
		r, _ := doJSONReq(t, ts.URL, tc.method, tc.path, map[string]any{}, nil)
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for anonymous server %s %s, got %d", tc.method, tc.path, r.StatusCode)
		}
	}

	// Login Admin + Register Alice & Bob
	loginResp, loginRaw := doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username":  "cloudadmin",
		"password":  "AdminPass!2026",
		"machineId": "HHM-CLDA-0001-0001-0001",
	}, nil)
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("admin login failed: status=%d body=%s", loginResp.StatusCode, string(loginRaw))
	}
	var adminLogin struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginRaw, &adminLogin)
	if adminLogin.Token == "" {
		t.Fatalf("admin login returned empty token: %s", string(loginRaw))
	}

	registerMember := func(username, displayName, machineID string) (string, string) {
		r, b := doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/auth/register", map[string]any{
			"username":    username,
			"password":    "MemberPass!2026",
			"displayName": displayName,
			"machineId":   machineID,
		}, nil)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("register %s failed: status=%d body=%s", username, r.StatusCode, string(b))
		}
		var out struct {
			Token string `json:"token"`
			User  struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		_ = json.Unmarshal(b, &out)
		if out.Token == "" || out.User.ID == "" {
			t.Fatalf("register %s empty token/id: %s", username, string(b))
		}
		return out.User.ID, out.Token
	}

	aliceID, aliceTok := registerMember("cloudaudio_alice", "爱丽丝剪辑师", "HHM-CLDA-0002-0002-0002")
	_, bobTok := registerMember("cloudaudio_bob", "鲍勃剪辑师", "HHM-CLDA-0003-0003-0003")
	adminAuth := map[string]string{"Authorization": "Bearer " + adminLogin.Token}
	aliceAuth := map[string]string{"Authorization": "Bearer " + aliceTok}
	bobAuth := map[string]string{"Authorization": "Bearer " + bobTok}

	// Verify GET /api/v1/creation/audio-library/jianying/drafts returns 200 OK in server mode
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/audio-library/jianying/drafts", nil, aliceAuth)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("server GET /api/v1/creation/audio-library/jianying/drafts failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// Verify POST /api/v1/831/remote/episodes/chapters is reachable (not 404/405) with JWT
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/831/remote/episodes/chapters", map[string]any{
		"creationId": "cr_demo_001",
	}, aliceAuth)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		t.Fatalf("server POST /api/v1/831/remote/episodes/chapters returned %d body=%s", resp.StatusCode, string(raw))
	}

	uploadWAV := func(token, filename, title string, wav []byte, extraHeaders map[string]string, extraForm map[string]string) (int, []byte) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(wav)
		_ = mw.WriteField("title", title)
		_ = mw.WriteField("kind", "音乐")
		_ = mw.WriteField("category", "逆袭高燃")
		_ = mw.WriteField("market", "domestic")
		for k, v := range extraForm {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()

		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/creation/audio-library/cloud/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("upload %s error: %v", filename, err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, b
	}

	// 1. Alice uploads WAV #1 while attempting to spoof identity headers & uploadedByName form field
	wav1 := buildValidTestWAV(24000, 12000, 1) // 0.5s PCM WAV
	status, upRaw1 := uploadWAV(aliceTok, "alice_epic_1.wav", "逆袭战鼓测试曲1", wav1, map[string]string{
		"X-Huahua-User-Id":   "spoofed_admin_id",
		"X-Huahua-Username":  "伪造管理员名称",
		"X-Huahua-User-Role": "admin",
	}, map[string]string{
		"uploadedByName": "伪造表单上传者",
	})
	if status != http.StatusOK {
		t.Fatalf("Alice upload #1 failed: status=%d body=%s", status, string(upRaw1))
	}
	var upOut1 struct {
		OK    bool `json:"ok"`
		Track struct {
			ID             string `json:"id"`
			UploadedBy     string `json:"uploadedBy"`
			UploadedByName string `json:"uploadedByName"`
			StreamURL      string `json:"streamUrl"`
			DownloadURL    string `json:"downloadUrl"`
		} `json:"track"`
	}
	_ = json.Unmarshal(upRaw1, &upOut1)
	if !upOut1.OK || upOut1.Track.ID == "" {
		t.Fatalf("Alice upload #1 invalid payload: %s", string(upRaw1))
	}
	if upOut1.Track.UploadedBy != aliceID {
		t.Fatalf("mediaAuthWrap failed anti-spoof UploadedBy: want %q, got %q", aliceID, upOut1.Track.UploadedBy)
	}
	if upOut1.Track.UploadedByName != "爱丽丝剪辑师" {
		t.Fatalf("mediaAuthWrap failed to pass real displayName: want %q, got %q", "爱丽丝剪辑师", upOut1.Track.UploadedByName)
	}

	// 2. Bob lists cloud library and sees Alice's shared audio
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/creation/audio-library/cloud?q="+url.QueryEscape("逆袭战鼓测试曲1"), nil, bobAuth)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), upOut1.Track.ID) {
		t.Fatalf("Bob GET /cloud failed to list Alice's track: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// 3. Stream via ?token= with Range header -> MUST return HTTP 206 Partial Content
	streamReq, _ := http.NewRequest(http.MethodGet, ts.URL+upOut1.Track.StreamURL+"?token="+url.QueryEscape(bobTok), nil)
	streamReq.Header.Set("Range", "bytes=0-63")
	streamResp, err := http.DefaultClient.Do(streamReq)
	if err != nil {
		t.Fatalf("cloud stream request error: %v", err)
	}
	streamBytes, _ := io.ReadAll(streamResp.Body)
	_ = streamResp.Body.Close()
	if streamResp.StatusCode != http.StatusPartialContent || len(streamBytes) != 64 || !strings.HasPrefix(streamResp.Header.Get("Content-Range"), "bytes 0-63/") {
		t.Fatalf("expected HTTP 206 with 64 bytes for ?token= cloud stream, got status=%d len=%d content-range=%q",
			streamResp.StatusCode, len(streamBytes), streamResp.Header.Get("Content-Range"))
	}

	// 4. Download via ?token= -> MUST return HTTP 200 attachment matching original WAV bytes
	dlResp, dlRaw := doJSONReq(t, ts.URL, http.MethodGet, upOut1.Track.DownloadURL+"?token="+url.QueryEscape(bobTok), nil, nil)
	if dlResp.StatusCode != http.StatusOK || !strings.Contains(dlResp.Header.Get("Content-Disposition"), "attachment") || !bytes.Equal(dlRaw, wav1) {
		t.Fatalf("expected HTTP 200 attachment matching WAV bytes for ?token= download, got status=%d disp=%q len=%d want=%d",
			dlResp.StatusCode, dlResp.Header.Get("Content-Disposition"), len(dlRaw), len(wav1))
	}

	// 5. Multi-tenant Delete ACL:
	//    5a. Bob tries to delete Alice's track while spoofing X-Huahua-User-Role: admin & X-Huahua-User-Id: aliceID -> MUST be 403!
	bobDelHeaders := map[string]string{
		"Authorization":      "Bearer " + bobTok,
		"X-Huahua-User-Id":   aliceID,
		"X-Huahua-User-Role": "admin",
	}
	resp, raw = doJSONReq(t, ts.URL, http.MethodDelete, "/api/v1/creation/audio-library/cloud/"+url.PathEscape(upOut1.Track.ID), nil, bobDelHeaders)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when non-owner Bob (even with forged admin header) deletes Alice's cloud audio, got %d body=%s", resp.StatusCode, string(raw))
	}

	//    5b. Alice uploads WAV #2 and deletes her own track -> MUST be 200!
	wav2 := buildValidTestWAV(24000, 14000, 7)
	status, upRaw2 := uploadWAV(aliceTok, "alice_epic_2.wav", "爱丽丝自删测试曲2", wav2, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("Alice upload #2 failed: status=%d body=%s", status, string(upRaw2))
	}
	var upOut2 struct {
		Track struct {
			ID string `json:"id"`
		} `json:"track"`
	}
	_ = json.Unmarshal(upRaw2, &upOut2)
	resp, raw = doJSONReq(t, ts.URL, http.MethodDelete, "/api/v1/creation/audio-library/cloud/"+url.PathEscape(upOut2.Track.ID), nil, aliceAuth)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("expected 200 when uploader Alice deletes her own cloud audio, got %d body=%s", resp.StatusCode, string(raw))
	}

	//    5c. Admin deletes Alice's track #1 -> MUST be 200!
	resp, raw = doJSONReq(t, ts.URL, http.MethodDelete, "/api/v1/creation/audio-library/cloud/"+url.PathEscape(upOut1.Track.ID), nil, adminAuth)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("expected 200 when admin deletes Alice's cloud audio, got %d body=%s", resp.StatusCode, string(raw))
	}

	//    5d. Deleted track #1 is no longer streamable -> 404
	resp, _ = doJSONReq(t, ts.URL, http.MethodGet, upOut1.Track.StreamURL+"?token="+url.QueryEscape(adminLogin.Token), nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after admin deleted cloud track #1, got %d", resp.StatusCode)
	}
}
