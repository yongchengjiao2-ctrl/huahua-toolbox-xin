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
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/ttsruntime"
)

func makeValidTinyWAV(sampleCount int) []byte {
	dataSize := sampleCount * 2
	buf := new(bytes.Buffer)
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))     // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))     // mono
	_ = binary.Write(buf, binary.LittleEndian, uint32(16000)) // 16kHz
	_ = binary.Write(buf, binary.LittleEndian, uint32(32000)) // byte rate
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))     // block align
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))    // bits per sample
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))
	for i := 0; i < sampleCount; i++ {
		val := int16((i % 64) * 200)
		_ = binary.Write(buf, binary.LittleEndian, val)
	}
	return buf.Bytes()
}

func doJSONReq(t *testing.T, srvURL, method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, srvURL+path, rdr)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body %s %s: %v", method, path, err)
	}
	return resp, data
}

func uploadWAVToSandbox(t *testing.T, srvURL, token string, wavBytes []byte) string {
	t.Helper()
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	_ = mw.WriteField("subdir", "audio")
	fw, err := mw.CreateFormFile("file", "wave1_probe.wav")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(wavBytes)
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, srvURL+"/api/v1/editing/sandbox/upload", &form)
	if err != nil {
		t.Fatalf("new upload req: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload sandbox file: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload sandbox status=%d body=%s", resp.StatusCode, string(raw))
	}
	var out struct {
		OK          bool   `json:"ok"`
		DisplayPath string `json:"displayPath"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || !out.OK || out.DisplayPath == "" {
		t.Fatalf("unexpected upload response: %s", string(raw))
	}
	return out.DisplayPath
}

func TestWave1IntegrationLocalRoutesAndRangeStreaming(t *testing.T) {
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

	if app.TTSRuntime == nil || ttsruntime.DefaultManager() != app.TTSRuntime {
		t.Fatalf("expected ttsruntime.DefaultManager() to be wired to app.TTSRuntime")
	}

	ts := httptest.NewServer(app.Handler)
	defer ts.Close()

	// 1. R2: 831 real session routes + legacy /api/v1/831/meta coexistence
	resp, raw := doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/831/session/status", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("GET /api/v1/831/session/status failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/831/session/sync", map[string]any{
		"baseUrl": "https://w2.831xz.com",
		"token":   "test-wave1-token",
		"source":  "integration_test",
	}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"connected":true`) {
		t.Fatalf("POST /api/v1/831/session/sync failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/831/session/clear", map[string]any{}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/831/session/clear failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/831/meta", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"defaultGateway"`) {
		t.Fatalf("GET /api/v1/831/meta regressed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// 2. R3: TTS runtime routes (/api/v1/tts/status & /api/v1/tts/tts1/output-dir)
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/tts/status", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"tts1"`) || !strings.Contains(string(raw), `"tts2"`) {
		t.Fatalf("GET /api/v1/tts/status failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/tts/tts1/output-dir", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"outputDir"`) {
		t.Fatalf("GET /api/v1/tts/tts1/output-dir failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// 3. R4: Jianying env + exact editing routes + subtree media HTTP 206 Range + Codex MCP tools/list
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/editing/jianying/env", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("GET /api/v1/editing/jianying/env failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// Create project via existing route
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/editing/projects", map[string]any{
		"name":        "Wave1联调测试工程",
		"aspectRatio": "9:16",
		"fps":         "30",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create editing project failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	var createOut struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	if err := json.Unmarshal(raw, &createOut); err != nil || createOut.Project.ID == "" {
		t.Fatalf("invalid create project payload: %s", string(raw))
	}
	projID := createOut.Project.ID

	// Verify existing exact /api/v1/editing/projects/detail is NOT shadowed by /api/v1/editing/projects/
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/editing/projects/detail?projectId="+projID, nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), projID) {
		t.Fatalf("GET /api/v1/editing/projects/detail shadowed/failed: status=%d body=%s", resp.StatusCode, string(raw))
	}

	// Upload real WAV asset & import into project
	wavBytes := makeValidTinyWAV(1600)
	dispPath := uploadWAVToSandbox(t, ts.URL, "", wavBytes)
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/editing/projects/import-media", map[string]any{
		"projectId":        projID,
		"paths":            []string{dispPath},
		"appendToTimeline": true,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import-media failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
	var importOut struct {
		Imported []struct {
			ID string `json:"id"`
		} `json:"imported"`
	}
	if err := json.Unmarshal(raw, &importOut); err != nil || len(importOut.Imported) == 0 {
		t.Fatalf("unexpected import-media response: %s", string(raw))
	}
	assetID := importOut.Imported[0].ID

	// Verify HTTP 206 Range streaming + CORS headers on /api/v1/editing/projects/{id}/media/{assetId}
	mediaReq, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/editing/projects/%s/media/%s", ts.URL, projID, assetID), nil)
	if err != nil {
		t.Fatalf("new media req: %v", err)
	}
	mediaReq.Header.Set("Range", "bytes=0-31")
	mediaReq.Header.Set("Origin", "http://127.0.0.1:5173")
	mediaResp, err := http.DefaultClient.Do(mediaReq)
	if err != nil {
		t.Fatalf("GET project media failed: %v", err)
	}
	defer mediaResp.Body.Close()
	chunk, _ := io.ReadAll(mediaResp.Body)
	if mediaResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content for media Range request, got %d body=%s", mediaResp.StatusCode, string(chunk))
	}
	if len(chunk) != 32 {
		t.Fatalf("expected 32 bytes for Range bytes=0-31, got %d", len(chunk))
	}
	if mediaResp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("missing Accept-Ranges: bytes header, got %q", mediaResp.Header.Get("Accept-Ranges"))
	}
	if !strings.HasPrefix(mediaResp.Header.Get("Content-Range"), "bytes 0-31/") {
		t.Fatalf("unexpected Content-Range: %q", mediaResp.Header.Get("Content-Range"))
	}
	expose := mediaResp.Header.Get("Access-Control-Expose-Headers")
	for _, wantHdr := range []string{"Accept-Ranges", "Content-Range", "Content-Length"} {
		if !strings.Contains(expose, wantHdr) {
			t.Fatalf("CORS Access-Control-Expose-Headers missing %s: %q", wantHdr, expose)
		}
	}

	// Verify Codex MCP JSON-RPC endpoint
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/editing/codex/mcp?projectId="+projID, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
	}, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"tools"`) {
		t.Fatalf("POST /api/v1/editing/codex/mcp tools/list failed: status=%d body=%s", resp.StatusCode, string(raw))
	}
}

func TestWave1IntegrationServerModeJWTAndQueryTokenAuth(t *testing.T) {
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

	// 1. All new Wave-1 routes MUST reject anonymous requests in server mode with 401
	for _, ep := range []string{
		"/api/v1/831/session/status",
		"/api/v1/tts/status",
		"/api/v1/editing/jianying/env",
		"/api/v1/editing/projects/nonexistent/media/a1",
	} {
		resp, _ := doJSONReq(t, ts.URL, http.MethodGet, ep, nil, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for anonymous server-mode GET %s, got %d", ep, resp.StatusCode)
		}
	}

	// 2. Register Alice & Bob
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

	aliceID, aliceTok := registerUser("wave1alice", "AlicePass!2026", "HHM-A1B2-C3D4-E5F6-0001")
	_, bobTok := registerUser("wave1bob", "BobPass!2026", "HHM-A1B2-C3D4-E5F6-0002")

	// 3. Bearer auth works on 831 session & TTS status
	resp, raw := doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/831/session/status", nil, map[string]string{
		"Authorization": "Bearer " + aliceTok,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("server-mode Bearer /api/v1/831/session/status failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSONReq(t, ts.URL, http.MethodGet, "/api/v1/tts/status", nil, map[string]string{
		"Authorization": "Bearer " + aliceTok,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("server-mode Bearer /api/v1/tts/status failed: %d %s", resp.StatusCode, string(raw))
	}

	// 4. Create Alice's project + upload WAV + test ?token= query auth + anti-spoof isolation against Bob
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/editing/projects", map[string]any{
		"name":        "Alice云端工程",
		"aspectRatio": "9:16",
		"fps":         "30",
	}, map[string]string{"Authorization": "Bearer " + aliceTok})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Alice create project failed: %d %s", resp.StatusCode, string(raw))
	}
	var cOut struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	_ = json.Unmarshal(raw, &cOut)
	projID := cOut.Project.ID

	dispPath := uploadWAVToSandbox(t, ts.URL, aliceTok, makeValidTinyWAV(1200))
	resp, raw = doJSONReq(t, ts.URL, http.MethodPost, "/api/v1/editing/projects/import-media", map[string]any{
		"projectId":        projID,
		"paths":            []string{dispPath},
		"appendToTimeline": true,
	}, map[string]string{"Authorization": "Bearer " + aliceTok})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Alice import-media failed: %d %s", resp.StatusCode, string(raw))
	}
	var iOut struct {
		Imported []struct {
			ID string `json:"id"`
		} `json:"imported"`
	}
	_ = json.Unmarshal(raw, &iOut)
	assetID := iOut.Imported[0].ID

	// Alice fetches via ?token=... (HTML5 <video>/<audio> query auth path) with Range header
	qReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/editing/projects/%s/media/%s?token=%s", ts.URL, projID, assetID, aliceTok), nil)
	qReq.Header.Set("Range", "bytes=0-15")
	qResp, err := http.DefaultClient.Do(qReq)
	if err != nil {
		t.Fatalf("Alice query-token media req failed: %v", err)
	}
	qBody, _ := io.ReadAll(qResp.Body)
	_ = qResp.Body.Close()
	if qResp.StatusCode != http.StatusPartialContent || len(qBody) != 16 {
		t.Fatalf("expected 206 with 16 bytes for Alice ?token= auth, got %d len=%d body=%s", qResp.StatusCode, len(qBody), string(qBody))
	}

	// Bob tries to access Alice's media while spoofing X-Huahua-User-Id -> MUST be rejected (403 or 404)!
	spoofReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/editing/projects/%s/media/%s?token=%s", ts.URL, projID, assetID, bobTok), nil)
	spoofReq.Header.Set("X-Huahua-User-Id", aliceID)
	spoofResp, err := http.DefaultClient.Do(spoofReq)
	if err != nil {
		t.Fatalf("Bob spoof req failed: %v", err)
	}
	_ = spoofResp.Body.Close()
	if spoofResp.StatusCode != http.StatusForbidden && spoofResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 403/404 when Bob spoofs X-Huahua-User-Id for Alice's media, got %d", spoofResp.StatusCode)
	}
}
