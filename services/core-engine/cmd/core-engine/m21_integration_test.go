package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/licensing"
	"huahua-toolbox/core-engine/internal/timeline"
)

func TestM21_UnifiedIntegration_AllNewEnginesAndSecurityGates(t *testing.T) {
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0") // 本用例验证首月免费期之外的付费门槛
	// Prepare a fake local installer file to verify siteadmin download center end-to-end
	fakeInstallerPath := filepath.Join(t.TempDir(), "HuahuaToolbox-Setup-6.0.0-x64.exe")
	fakeInstallerBytes := []byte("MZ\x90\x00HUAHUA_V6_INSTALLER_PAYLOAD_SENTINEL_2026")
	if err := os.WriteFile(fakeInstallerPath, fakeInstallerBytes, 0o644); err != nil {
		t.Fatalf("write fake installer: %v", err)
	}
	t.Setenv("HUAHUA_INSTALLER_PATH", fakeInstallerPath)
	t.Setenv("HUAHUA_ALLOWED_ORIGINS", "https://portal.huahua.example")

	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		PublicURL: "https://studio.huahua.example",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	doReq := func(method, path, token, machineID string, extraHeaders map[string]string, body any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest %s %s: %v", method, path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if machineID != "" {
			req.Header.Set(licensing.HeaderMachineID, machineID)
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res, raw
	}

	// =========================================================================
	// 1. P0-01 Strict CORS Guard (Reject evil Origin, allow loopback & allowlist)
	// =========================================================================
	rEvilOpts, _ := doReq(http.MethodOptions, "/api/v1/health", "", "", map[string]string{
		"Origin": "https://evil.example",
	}, nil)
	if rEvilOpts.StatusCode != http.StatusForbidden {
		t.Fatalf("P0-01 CORS: expected 403 on OPTIONS from evil Origin, got %d", rEvilOpts.StatusCode)
	}
	if acao := rEvilOpts.Header.Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("P0-01 CORS: evil Origin must never receive ACAO header, got %q", acao)
	}

	rEvilGet, _ := doReq(http.MethodGet, "/api/v1/health", "", "", map[string]string{
		"Origin": "https://evil.example",
	}, nil)
	if acao := rEvilGet.Header.Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("P0-01 CORS: GET from evil Origin must never receive ACAO header (no *!), got %q", acao)
	}

	// Verify loopback Origin and HUAHUA_ALLOWED_ORIGINS are echoed explicitly with Vary: Origin
	rLocalOrigin, _ := doReq(http.MethodGet, "/api/v1/health", "", "", map[string]string{
		"Origin": "http://127.0.0.1:18660",
	}, nil)
	if rLocalOrigin.Header.Get("Access-Control-Allow-Origin") != "http://127.0.0.1:18660" ||
		!strings.Contains(rLocalOrigin.Header.Get("Vary"), "Origin") {
		t.Fatalf("P0-01 CORS: expected exact loopback echo + Vary: Origin, got acao=%q vary=%q",
			rLocalOrigin.Header.Get("Access-Control-Allow-Origin"), rLocalOrigin.Header.Get("Vary"))
	}

	rAllowOrigin, _ := doReq(http.MethodGet, "/api/v1/health", "", "", map[string]string{
		"Origin": "https://portal.huahua.example",
	}, nil)
	if rAllowOrigin.Header.Get("Access-Control-Allow-Origin") != "https://portal.huahua.example" {
		t.Fatalf("P0-01 CORS: expected allowlisted origin echo, got %q", rAllowOrigin.Header.Get("Access-Control-Allow-Origin"))
	}

	// =========================================================================
	// 2. P0-12 Real ISO/IEC 18004 QR Code Endpoint (GET /api/v1/payment/qr)
	// =========================================================================
	rQR, qrRaw := doReq(http.MethodGet, "/api/v1/payment/qr?text=weixin%3A%2F%2Fwxpay%2Fbizpayurl%3Fpr%3DHUAHUA2026", "", "", nil, nil)
	if rQR.StatusCode != http.StatusOK {
		t.Fatalf("P0-12 QR endpoint status=%d, want 200", rQR.StatusCode)
	}
	if !strings.HasPrefix(rQR.Header.Get("Content-Type"), "image/svg+xml") ||
		rQR.Header.Get("X-Content-Type-Options") != "nosniff" ||
		rQR.Header.Get("Content-Security-Policy") != "default-src 'none'" {
		t.Fatalf("P0-12 QR headers invalid: ct=%q nosniff=%q csp=%q",
			rQR.Header.Get("Content-Type"), rQR.Header.Get("X-Content-Type-Options"), rQR.Header.Get("Content-Security-Policy"))
	}
	if !strings.Contains(string(qrRaw), "<svg") || !strings.Contains(string(qrRaw), "<path") {
		t.Fatalf("P0-12 QR body must be real SVG QR code, got: %s", string(qrRaw))
	}
	// Oversized payload (>420 bytes) rejected with 400
	rQRLong, _ := doReq(http.MethodGet, "/api/v1/payment/qr?text="+strings.Repeat("A", 430), "", "", nil, nil)
	if rQRLong.StatusCode != http.StatusBadRequest {
		t.Fatalf("P0-12 expected 400 on >420-byte QR text, got %d", rQRLong.StatusCode)
	}

	// =========================================================================
	// 3. Bootstrap Admin & Register Members + P0-09 Login Rate Limit (429)
	// =========================================================================
	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "m21_admin", "AdminPass#2026!")
	aliceTok, aliceID := seedSiteMember(t, app, "m21_alice", "AlicePass#2026!", "编剧Alice")
	bobTok, bobID := seedSiteMember(t, app, "m21_bob", "BobPass#2026!", "剪辑Bob")

	// Trigger P0-09 login brute-force protection via LoginWithIP -> HTTP 429
	got429 := false
	for i := 0; i < 12; i++ {
		rFail, _ := doReq(http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
			"X-Forwarded-For": "203.0.113.77",
		}, map[string]any{
			"username": "m21_bob",
			"password": "WrongPassword!999",
		})
		if rFail.StatusCode == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatalf("P0-09: expected HTTP 429 Too Many Requests after repeated failed logins")
	}

	// =========================================================================
	// 4. M13B SiteAdmin: Public Info, Anti-Bot, Download Center, Admin RBAC & User Action Sync
	// =========================================================================
	rPubSite, pubSiteRaw := doReq(http.MethodGet, "/api/v1/site/public-info", "", "", nil, nil)
	if rPubSite.StatusCode != http.StatusOK || !strings.Contains(string(pubSiteRaw), `"latestRelease"`) {
		t.Fatalf("M13B GET /api/v1/site/public-info failed: status=%d body=%s", rPubSite.StatusCode, string(pubSiteRaw))
	}
	rChal, chalRaw := doReq(http.MethodPost, "/api/v1/site/antibot/challenge", "", "", nil, map[string]any{"scene": "login"})
	if rChal.StatusCode != http.StatusOK || !strings.Contains(string(chalRaw), `"challengeId"`) {
		t.Fatalf("M13B POST /api/v1/site/antibot/challenge failed: status=%d body=%s", rChal.StatusCode, string(chalRaw))
	}

	// Download latest installer: default release allows public download; once admin toggles requireLoginToDownload=true, unauthenticated gets 401 and authenticated user gets 200
	rDlPub, dlPubBytes := doReq(http.MethodGet, "/api/v1/site/download/latest", "", "", nil, nil)
	if rDlPub.StatusCode != http.StatusOK || !bytes.Equal(dlPubBytes, fakeInstallerBytes) {
		t.Fatalf("M13B default public download/latest failed: status=%d len=%d", rDlPub.StatusCode, len(dlPubBytes))
	}
	// 官网入口（surface=website）无论开关如何都必须登录
	rDlWebUnauth, _ := doReq(http.MethodGet, "/api/v1/site/download/latest?surface=website", "", "", nil, nil)
	if rDlWebUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on website-surface download without login, got %d", rDlWebUnauth.StatusCode)
	}

	rRelLock, relLockRaw := doReq(http.MethodPost, "/api/v1/site-admin/releases", adminTok, "", nil, map[string]any{
		"version":                "6.0.0",
		"channel":                "stable",
		"fileName":               "HuahuaToolbox-Setup-6.0.0-x64.exe",
		"downloadMode":           "local_file",
		"requireLoginToDownload": true,
		"isActive":               true,
	})
	if rRelLock.StatusCode != http.StatusOK {
		t.Fatalf("M13B admin update release requireLoginToDownload=true failed: %d %s", rRelLock.StatusCode, string(relLockRaw))
	}
	rDlUnauth, _ := doReq(http.MethodGet, "/api/v1/site/download/latest", "", "", nil, nil)
	if rDlUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("M13B expected 401 on download/latest when requireLoginToDownload=true and unauthenticated, got %d", rDlUnauth.StatusCode)
	}
	rDlAuth, dlBytes := doReq(http.MethodGet, "/api/v1/site/download/latest?surface=website", aliceTok, "", nil, nil)
	if rDlAuth.StatusCode != http.StatusOK || !bytes.Equal(dlBytes, fakeInstallerBytes) {
		t.Fatalf("M13B authenticated download/latest failed: status=%d len=%d", rDlAuth.StatusCode, len(dlBytes))
	}
	rDlLogs, dlLogsRaw := doReq(http.MethodGet, "/api/v1/site-admin/download-logs", adminTok, "", nil, nil)
	if rDlLogs.StatusCode != http.StatusOK || !strings.Contains(string(dlLogsRaw), "m21_alice") {
		t.Fatalf("M13B expected download-logs to record m21_alice download, got status=%d body=%s", rDlLogs.StatusCode, string(dlLogsRaw))
	}

	// /api/v1/site-admin/* strictly enforces Admin JWT (401 unauth, 403 member, 200 admin)
	rSAUnauth, _ := doReq(http.MethodGet, "/api/v1/site-admin/overview", "", "", nil, nil)
	if rSAUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("M13B expected 401 on unauth /site-admin/overview, got %d", rSAUnauth.StatusCode)
	}
	rSAMember, _ := doReq(http.MethodGet, "/api/v1/site-admin/overview", aliceTok, "", nil, nil)
	if rSAMember.StatusCode != http.StatusForbidden {
		t.Fatalf("M13B expected 403 on member /site-admin/overview, got %d", rSAMember.StatusCode)
	}
	rSAAdmin, saOverviewRaw := doReq(http.MethodGet, "/api/v1/site-admin/overview", adminTok, "", nil, nil)
	if rSAAdmin.StatusCode != http.StatusOK || !strings.Contains(string(saOverviewRaw), `"totalRegisteredUsers"`) {
		t.Fatalf("M13B admin /site-admin/overview failed: status=%d body=%s", rSAAdmin.StatusCode, string(saOverviewRaw))
	}

	// Verify /api/v1/auth/login recorded audit logs into siteadmin!
	rLogs, logsRaw := doReq(http.MethodGet, "/api/v1/site-admin/login-logs", adminTok, "", nil, nil)
	if rLogs.StatusCode != http.StatusOK || !strings.Contains(string(logsRaw), "m21_admin") {
		t.Fatalf("M13B expected login audit logs to record m21_admin login, got status=%d body=%s", rLogs.StatusCode, string(logsRaw))
	}

	// Admin revokes bob's sessions via siteadmin -> OnUserAction MUST revoke bob's JWT in authSvc immediately!
	rKick, kickRaw := doReq(http.MethodPost, "/api/v1/site-admin/users/action", adminTok, "", nil, map[string]any{
		"userId":   bobID,
		"username": "m21_bob",
		"action":   "revoke_sessions",
		"reason":   "M21 联动撤销测试",
	})
	if rKick.StatusCode != http.StatusOK {
		t.Fatalf("M13B site-admin revoke_sessions failed: status=%d body=%s", rKick.StatusCode, string(kickRaw))
	}
	rBobAfterKick, _ := doReq(http.MethodGet, "/api/v1/auth/me", bobTok, "", nil, nil)
	if rBobAfterKick.StatusCode != http.StatusUnauthorized {
		t.Fatalf("M13B expected bob JWT immediately invalidated (401) after site-admin revoke_sessions, got %d", rBobAfterKick.StatusCode)
	}

	// =========================================================================
	// 5. M14 SkillHub + Live One-Click Import Into Real Yingce Collab Room
	// =========================================================================
	rRoomCreate, roomCreateRaw := doReq(http.MethodPost, "/api/v1/collab/rooms", aliceTok, "", nil, map[string]any{
		"name": "M21 Skill 导入目标无限画布",
	})
	if rRoomCreate.StatusCode != http.StatusOK {
		t.Fatalf("create collab room failed: %d %s", rRoomCreate.StatusCode, string(roomCreateRaw))
	}
	var roomCreated struct {
		Room struct {
			ID string `json:"id"`
		} `json:"room"`
	}
	_ = json.Unmarshal(roomCreateRaw, &roomCreated)
	roomID := roomCreated.Room.ID

	rCreateSkill, createSkillRaw := doReq(http.MethodPost, "/api/v1/skills", aliceTok, "", nil, map[string]any{
		"name":           "M21 仙侠高燃三镜头分镜 Skill",
		"kind":           "skill",
		"category":       "分镜剧本",
		"purpose":        "自动合成脚本->角色->分镜视频三节点链路并一键导入无限画布",
		"usageGuide":     "1. 准备角色卡\n2. 一键导入无限画布\n3. 点击生成分镜视频",
		"promptTemplate": "雪夜宗门大殿，白衣剑修凌空出剑，寒光破云",
		"tags":           []string{"仙侠", "分镜"},
		"visibility":     "public",
	})
	if rCreateSkill.StatusCode != http.StatusCreated {
		t.Fatalf("M14 create skill failed: %d %s", rCreateSkill.StatusCode, string(createSkillRaw))
	}
	var skillWrap struct {
		Skill struct {
			ID string `json:"id"`
		} `json:"skill"`
	}
	_ = json.Unmarshal(createSkillRaw, &skillWrap)
	skillID := skillWrap.Skill.ID

	// Download .zip package and inspect valid zip archive
	rZip, zipRaw := doReq(http.MethodGet, "/api/v1/skills/download?id="+skillID+"&format=zip", aliceTok, "", nil, nil)
	if rZip.StatusCode != http.StatusOK {
		t.Fatalf("M14 download skill zip failed: status=%d", rZip.StatusCode)
	}
	if _, zErr := zip.NewReader(bytes.NewReader(zipRaw), int64(len(zipRaw))); zErr != nil {
		t.Fatalf("M14 downloaded skill zip is invalid: %v", zErr)
	}

	// One-click import skill into live Yingce collab room!
	rImportSkill, importSkillRaw := doReq(http.MethodPost, "/api/v1/skills/import-canvas", aliceTok, "", nil, map[string]any{
		"skillId":      skillID,
		"targetRoomId": roomID,
		"anchorX":      200,
		"anchorY":      180,
	})
	if rImportSkill.StatusCode != http.StatusOK {
		t.Fatalf("M14 import-canvas failed: %d %s", rImportSkill.StatusCode, string(importSkillRaw))
	}
	var impResp struct {
		Import struct {
			ImportedToRoom bool `json:"importedToRoom"`
			Nodes          []struct {
				ID string `json:"id"`
			} `json:"nodes"`
		} `json:"import"`
	}
	_ = json.Unmarshal(importSkillRaw, &impResp)
	if !impResp.Import.ImportedToRoom || len(impResp.Import.Nodes) == 0 {
		t.Fatalf("M14 expected importedToRoom=true and >=1 nodes, got %s", string(importSkillRaw))
	}

	// Query live collab room to verify nodes are genuinely persisted in room state!
	rRoomDetail, roomDetailRaw := doReq(http.MethodGet, "/api/v1/collab/rooms/"+roomID, aliceTok, "", nil, nil)
	if rRoomDetail.StatusCode != http.StatusOK {
		t.Fatalf("GET collab room after skill import failed: %d", rRoomDetail.StatusCode)
	}
	if !strings.Contains(string(roomDetailRaw), impResp.Import.Nodes[0].ID) {
		t.Fatalf("M14 imported node %q not found in live collab room %s!", impResp.Import.Nodes[0].ID, roomID)
	}

	// =========================================================================
	// 6. M15 Yingce Channel Probe & Collab Room import-nodes
	// =========================================================================
	mockOpenAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-valid-m21-key" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid api key","code":"invalid_api_key"}}`))
			return
		}
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"deepseek-v3"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer mockOpenAI.Close()

	allowLocal := true
	// Non-admin user must be blocked from probing custom channels under Official-API-Only policy
	rProbeAliceBlocked, probeAliceRaw := doReq(http.MethodPost, "/api/v1/yingce/channels/probe", aliceTok, "", nil, map[string]any{
		"providerId":         "openai-chat-completions",
		"baseUrl":            mockOpenAI.URL,
		"apiKey":             "Bearer sk-valid-m21-key",
		"allowLocalEndpoint": allowLocal,
	})
	if rProbeAliceBlocked.StatusCode != http.StatusOK || !strings.Contains(string(probeAliceRaw), `"connected":false`) || !strings.Contains(string(probeAliceRaw), `"stage":"auth"`) {
		t.Fatalf("M15 expected non-admin probe blocked by Official-API-Only guard: status=%d body=%s", rProbeAliceBlocked.StatusCode, string(probeAliceRaw))
	}

	rProbeOK, probeOKRaw := doReq(http.MethodPost, "/api/v1/yingce/channels/probe", adminTok, "", nil, map[string]any{
		"providerId":         "openai-chat-completions",
		"baseUrl":            mockOpenAI.URL,
		"apiKey":             "Bearer sk-valid-m21-key",
		"allowLocalEndpoint": allowLocal,
	})
	if rProbeOK.StatusCode != http.StatusOK || !strings.Contains(string(probeOKRaw), `"connected":true`) || !strings.Contains(string(probeOKRaw), "deepseek-v3") {
		t.Fatalf("M15 channels/probe OK case failed: status=%d body=%s", rProbeOK.StatusCode, string(probeOKRaw))
	}

	rProbe401, probe401Raw := doReq(http.MethodPost, "/api/v1/yingce/channels/probe", adminTok, "", nil, map[string]any{
		"providerId":         "openai-chat-completions",
		"baseUrl":            mockOpenAI.URL,
		"apiKey":             "sk-wrong-key",
		"allowLocalEndpoint": allowLocal,
	})
	if rProbe401.StatusCode != http.StatusOK || !strings.Contains(string(probe401Raw), `"connected":false`) || !strings.Contains(string(probe401Raw), `"actionableHint"`) {
		t.Fatalf("M15 channels/probe 401 diagnostic failed: status=%d body=%s", rProbe401.StatusCode, string(probe401Raw))
	}

	// POST /api/v1/collab/rooms/{roomId}/import-nodes
	rImpNodes, impNodesRaw := doReq(http.MethodPost, "/api/v1/collab/rooms/"+roomID+"/import-nodes", aliceTok, "", nil, map[string]any{
		"nodes": []map[string]any{
			{"id": "m21_direct_node_1", "kind": "storyboard", "title": "直导镜头1", "prompt": "测试直导", "selectedModel": "doubao-seedance-2.0", "x": 420, "y": 240},
		},
		"edges": []map[string]any{},
	})
	if rImpNodes.StatusCode != http.StatusOK || !strings.Contains(string(impNodesRaw), `"ok":true`) {
		t.Fatalf("M15 collab import-nodes failed: status=%d body=%s", rImpNodes.StatusCode, string(impNodesRaw))
	}

	// =========================================================================
	// 7. M16 Editing Upgrades: Subtitles Align, Codex Status/Session, Flexible Split
	// =========================================================================
	zhSRT := "1\n00:00:01,000 --> 00:00:03,000\n你是谁，为何闯入禁地？\n\n2\n00:00:04,000 --> 00:00:06,500\n交出秘宝，饶你不死！\n"
	enSRT := "1\n00:00:01,800 --> 00:00:03,800\nWho are you? Why trespass here?\n\n2\n00:00:04,800 --> 00:00:07,300\nHand over the relic and live!\n"
	rAlign, alignRaw := doReq(http.MethodPost, "/api/v1/editing/subtitles/align", aliceTok, "", nil, map[string]any{
		"zhContent": zhSRT,
		"enContent": enSRT,
	})
	if rAlign.StatusCode != http.StatusOK || !strings.Contains(string(alignRaw), `"ok":true`) || !strings.Contains(string(alignRaw), `"bilingualSrt"`) {
		t.Fatalf("M16 subtitles/align failed: status=%d body=%s", rAlign.StatusCode, string(alignRaw))
	}

	rCodexSt, codexStRaw := doReq(http.MethodGet, "/api/v1/editing/codex/status", aliceTok, "", nil, nil)
	if rCodexSt.StatusCode != http.StatusOK || !strings.Contains(string(codexStRaw), `"builtinReady":true`) {
		t.Fatalf("M16 codex/status GET failed: status=%d body=%s", rCodexSt.StatusCode, string(codexStRaw))
	}

	demoTL := timeline.NewTimeline("tl_m21_codex", "M21测试时间线", "9:16", 30)
	_ = demoTL.AppendLinkedShot("s1", "第01镜 破门", 0, 90, "是谁在外面？")
	_ = demoTL.AppendLinkedShot("s2", "第02镜 对峙", 0, 120, "交出寒冰之冠！")
	_ = demoTL.AppendLinkedShot("s3", "第03镜 出剑", 0, 90, "接招吧！")

	rCodexSess, codexSessRaw := doReq(http.MethodPost, "/api/v1/editing/codex/session", aliceTok, "", nil, map[string]any{
		"timeline":    demoTL,
		"instruction": "把画面比例切换为 16:9",
		"bridge":      map[string]any{"driverMode": "builtin_nle"},
	})
	if rCodexSess.StatusCode != http.StatusOK || !strings.Contains(string(codexSessRaw), `"ok":true`) {
		t.Fatalf("M16 codex/session failed: status=%d body=%s", rCodexSess.StatusCode, string(codexSessRaw))
	}

	rFlexPlan, flexPlanRaw := doReq(http.MethodPost, "/api/v1/editing/flexible-split/plan", aliceTok, "", nil, map[string]any{
		"mode":        "by_count",
		"targetCount": 2,
		"dramaTitle":  "M21自由分集测试剧",
		"timeline":    demoTL,
	})
	if rFlexPlan.StatusCode != http.StatusOK || !strings.Contains(string(flexPlanRaw), `"episodes"`) {
		t.Fatalf("M16 flexible-split/plan failed: status=%d body=%s", rFlexPlan.StatusCode, string(flexPlanRaw))
	}

	rFlexExec, flexExecRaw := doReq(http.MethodPost, "/api/v1/editing/flexible-split/execute", aliceTok, "HHM-M21E-ALIC-0001-AAAA", nil, map[string]any{
		"mode":              "by_count",
		"targetCount":       2,
		"dramaTitle":        "M21自由分集测试剧",
		"timeline":          demoTL,
		"outputDir":         "flex_split_out",
		"allowWhileRunning": true,
	})
	if rFlexExec.StatusCode != http.StatusOK || !strings.Contains(string(flexExecRaw), `"ok":true`) {
		t.Fatalf("M16 flexible-split/execute failed: status=%d body=%s", rFlexExec.StatusCode, string(flexExecRaw))
	}

	// =========================================================================
	// 8. M17 Entitlement Matrix, Check, Rolling Session Token & CloudVault Exec
	// =========================================================================
	machAlice := "HHM-M21E-ALIC-0001-AAAA"
	rMatBefore, matBeforeRaw := doReq(http.MethodGet, "/api/v1/entitlement/matrix", aliceTok, machAlice, nil, nil)
	if rMatBefore.StatusCode != http.StatusOK || !strings.Contains(string(matBeforeRaw), `"antiCrackLevel"`) {
		t.Fatalf("M17 entitlement/matrix failed: status=%d body=%s", rMatBefore.StatusCode, string(matBeforeRaw))
	}

	// Non-admin member cannot mutate entitlement rules -> 403
	rRule403, _ := doReq(http.MethodGet, "/api/v1/admin/entitlement/rules", aliceTok, machAlice, nil, nil)
	if rRule403.StatusCode != http.StatusForbidden {
		t.Fatalf("M17 expected 403 on member GET /admin/entitlement/rules, got %d", rRule403.StatusCode)
	}
	rRuleAdmin, _ := doReq(http.MethodGet, "/api/v1/admin/entitlement/rules", adminTok, "", nil, nil)
	if rRuleAdmin.StatusCode != http.StatusOK {
		t.Fatalf("M17 admin GET /admin/entitlement/rules failed: %d", rRuleAdmin.StatusCode)
	}

	// Issue rolling session token and execute CloudVault asset (combat-seedance-v2-core)
	rTok, tokRaw := doReq(http.MethodPost, "/api/v1/entitlement/session-token", aliceTok, machAlice, nil, map[string]any{
		"machineId": machAlice,
		"scope":     "cloud_exec",
	})
	if rTok.StatusCode != http.StatusOK {
		t.Fatalf("M17 entitlement/session-token failed: status=%d body=%s", rTok.StatusCode, string(tokRaw))
	}
	var tokWrap struct {
		SessionToken struct {
			Token string `json:"token"`
			Nonce string `json:"nonce"`
		} `json:"sessionToken"`
	}
	_ = json.Unmarshal(tokRaw, &tokWrap)

	// Unpaid Alice calling paid_only CloudVault asset MUST be blocked with 402 FEATURE_LOCKED_PAID_ONLY
	rCloudLocked, cloudLockedRaw := doReq(http.MethodPost, "/api/v1/entitlement/cloud-exec", aliceTok, machAlice, nil, map[string]any{
		"assetId":      "combat-seedance-v2-core",
		"machineId":    machAlice,
		"sessionToken": tokWrap.SessionToken.Token,
		"nonce":        tokWrap.SessionToken.Nonce,
		"params": map[string]string{
			"story": "夜雨竹林双剑对决",
			"style": "wuxia_sword",
		},
	})
	if rCloudLocked.StatusCode != http.StatusPaymentRequired || !strings.Contains(string(cloudLockedRaw), "FEATURE_LOCKED_PAID_ONLY") {
		t.Fatalf("M17 expected 402 FEATURE_LOCKED_PAID_ONLY for unpaid Alice, got %d %s", rCloudLocked.StatusCode, string(cloudLockedRaw))
	}

	// Activate one-machine-one-code license for Alice's machine -> ResolveUserState unlocks paid_only cloud-exec!
	rGenLic, genLicRaw := doReq(http.MethodPost, "/api/v1/admin/licenses/generate", adminTok, "", nil, map[string]any{
		"count":    1,
		"planType": "perpetual",
		"note":     "M21 CloudVault 解锁验收",
	})
	if rGenLic.StatusCode != http.StatusOK {
		t.Fatalf("M17 generate license failed: %d %s", rGenLic.StatusCode, string(genLicRaw))
	}
	var licGenWrap struct {
		Codes []string `json:"codes"`
	}
	_ = json.Unmarshal(genLicRaw, &licGenWrap)
	rActLic, actLicRaw := doReq(http.MethodPost, "/api/v1/license/activate", aliceTok, machAlice, nil, map[string]any{
		"code": licGenWrap.Codes[0],
	})
	if rActLic.StatusCode != http.StatusOK {
		t.Fatalf("M17 activate license failed: %d %s", rActLic.StatusCode, string(actLicRaw))
	}

	// Re-issue fresh rolling nonce and execute CloudVault asset after activation -> 200 OK + cloud-only-no-disk
	rTok2, tokRaw2 := doReq(http.MethodPost, "/api/v1/entitlement/session-token", aliceTok, machAlice, nil, map[string]any{
		"machineId": machAlice,
		"scope":     "cloud_exec",
	})
	if rTok2.StatusCode != http.StatusOK {
		t.Fatalf("M17 session-token #2 failed: %d %s", rTok2.StatusCode, string(tokRaw2))
	}
	var tokWrap2 struct {
		SessionToken struct {
			Token string `json:"token"`
			Nonce string `json:"nonce"`
		} `json:"sessionToken"`
	}
	_ = json.Unmarshal(tokRaw2, &tokWrap2)

	rCloudExec, cloudExecRaw := doReq(http.MethodPost, "/api/v1/entitlement/cloud-exec", aliceTok, machAlice, nil, map[string]any{
		"assetId":      "combat-seedance-v2-core",
		"machineId":    machAlice,
		"sessionToken": tokWrap2.SessionToken.Token,
		"nonce":        tokWrap2.SessionToken.Nonce,
		"params": map[string]string{
			"story": "夜雨竹林双剑对决",
			"style": "wuxia_sword",
		},
	})
	if rCloudExec.StatusCode != http.StatusOK || !strings.Contains(string(cloudExecRaw), `"executionId"`) {
		t.Fatalf("M17 entitlement/cloud-exec after license activation failed: status=%d body=%s", rCloudExec.StatusCode, string(cloudExecRaw))
	}
	if rCloudExec.Header.Get("X-Huahua-Protection") != "cloud-only-no-disk" {
		t.Fatalf("M17 expected X-Huahua-Protection: cloud-only-no-disk, got %q", rCloudExec.Header.Get("X-Huahua-Protection"))
	}

	// =========================================================================
	// 9. M18 RuntimeHub Status & 831 Live Connectivity Probe
	// =========================================================================
	rRT, rtRaw := doReq(http.MethodGet, "/api/v1/runtimes/status", aliceTok, "", nil, nil)
	if rRT.StatusCode != http.StatusOK || !strings.Contains(string(rtRaw), `"runtimeRoot"`) {
		t.Fatalf("M18 GET /api/v1/runtimes/status failed: status=%d body=%s", rRT.StatusCode, string(rtRaw))
	}

	mock831 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/section":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><html><title>831</title></html>"))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"success":true,"data":{"username":"tester831"}}`))
		}
	}))
	defer mock831.Close()

	// Admin probes mock 831 server via POST /api/v1/831/probe
	r831, r831Raw := doReq(http.MethodPost, "/api/v1/831/probe", adminTok, "", nil, map[string]any{
		"baseUrl":       mock831.URL,
		"sessionCookie": "SESSION=valid_mock_cookie",
	})
	if r831.StatusCode != http.StatusOK || !strings.Contains(string(r831Raw), `"networkReachable":true`) || !strings.Contains(string(r831Raw), `"sessionValid":true`) {
		t.Fatalf("M18 POST /api/v1/831/probe failed: status=%d body=%s", r831.StatusCode, string(r831Raw))
	}

	// =========================================================================
	// 10. P1-19 Cloud Review Workspace Cross-Member Video Media Streaming
	// =========================================================================
	aliceRoot, err := app.Editing.Sandbox().UserRoot(aliceID)
	if err != nil {
		t.Fatalf("alice sandbox root: %v", err)
	}
	mediaDir := filepath.Join(aliceRoot, "media")
	_ = os.MkdirAll(mediaDir, 0o755)
	sampleMP4 := filepath.Join(mediaDir, "ep01_review.mp4")
	mp4Bytes := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00, 'i', 's', 'o', 'm', 'm', 'p', '4', '1'}
	if err := os.WriteFile(sampleMP4, mp4Bytes, 0o644); err != nil {
		t.Fatalf("write sample mp4: %v", err)
	}

	rRev, revRaw := doReq(http.MethodPost, "/api/v1/studio/reviews", aliceTok, "", nil, map[string]any{
		"dramaTitle":   "M21云端审片剧",
		"episodeLabel": "第01集",
		"videoPath":    "media/ep01_review.mp4",
		"fps":          30,
	})
	if rRev.StatusCode != http.StatusOK {
		t.Fatalf("P1-19 create review session failed: status=%d body=%s", rRev.StatusCode, string(revRaw))
	}
	var revWrap struct {
		Session struct {
			ID       string `json:"id"`
			MediaURL string `json:"mediaUrl"`
		} `json:"session"`
	}
	_ = json.Unmarshal(revRaw, &revWrap)
	if revWrap.Session.MediaURL == "" {
		t.Fatalf("P1-19 expected non-empty mediaUrl on created review session, got %s", string(revRaw))
	}

	// Register another team member Carol to stream Alice's review video cross-member!
	carolTok, _ := seedSiteMember(t, app, "m21_carol", "CarolPass#2026!", "审片Carol")
	rStream, streamBytes := doReq(http.MethodGet, revWrap.Session.MediaURL, carolTok, "", nil, nil)
	if rStream.StatusCode != http.StatusOK || !bytes.Equal(streamBytes, mp4Bytes) {
		t.Fatalf("P1-19 cross-member GET %s failed: status=%d len=%d", revWrap.Session.MediaURL, rStream.StatusCode, len(streamBytes))
	}
	if rStream.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("P1-19 expected nosniff header on review media stream")
	}
}

func seedSiteMember(t *testing.T, app *AppComponents, username, password, displayName string) (string, string) {
	t.Helper()
	u, token, err := app.Auth.Register(username, password, displayName)
	if err != nil {
		t.Fatal(err)
	}
	app.Membership.EnsureUserAccount(u.ID, u.DisplayName)
	return token, u.ID
}
