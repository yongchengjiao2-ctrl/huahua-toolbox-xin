package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/licensing"
)

func TestTeamGovernanceOfficialGatewayAndYingceHostAuditFixes(t *testing.T) {
	// -------------------------------------------------------------------------
	// Part A: Local Mode Escalation Block (unauthenticated local-admin CANNOT add/probe channels!)
	// -------------------------------------------------------------------------
	localApp, err := BuildApp(AppConfig{
		Mode:      "local",
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildApp(local): %v", err)
	}
	defer localApp.Shutdown()
	localSrv := httptest.NewServer(localApp.Handler)
	defer localSrv.Close()

	// Unauthenticated client desktop request to /api/v1/yingce/channels MUST return 403!
	respLocalSave, _ := http.Post(localSrv.URL+"/api/v1/yingce/channels", "application/json", strings.NewReader(`{
		"scope": "system",
		"providerId": "openai-chat-completions",
		"name": "Client Hack Channel",
		"baseUrl": "https://evil.example.com",
		"apiKey": "sk-hack"
	}`))
	if respLocalSave.StatusCode != http.StatusForbidden {
		t.Fatalf("SECURITY FAILURE: unauthenticated local desktop mode allowed channel creation! status=%d", respLocalSave.StatusCode)
	}
	_ = respLocalSave.Body.Close()

	// -------------------------------------------------------------------------
	// Part B: Cloud Server End-to-End Team Pool + Leader Quotas + Official API Gateway (SSE & JSON)
	// -------------------------------------------------------------------------
	mockUpstreamLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-official-huahua-master-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"missing official master key"}}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)

		switch r.URL.Path {
		case "/v1/chat/completions":
			if promptStr, _ := json.Marshal(body["messages"]); strings.Contains(string(promptStr), "TRIGGER_UPSTREAM_500") {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"message":"simulated upstream crash"}}`))
				return
			}
			if stream, _ := body["stream"].(bool); stream {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("data: {\"id\":\"chatcmpl_1\",\"choices\":[{\"delta\":{\"content\":\"第一幕：\"}}]}\n\n"))
				if fl, ok := w.(http.Flusher); ok {
					fl.Flush()
				}
				_, _ = w.Write([]byte("data: {\"id\":\"chatcmpl_1\",\"choices\":[{\"delta\":{\"content\":\"风雪夜归人\"}}]}\n\n"))
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"chatcmpl_sync","model":"deepseek-chat","choices":[{"index":0,"message":{"role":"assistant","content":"官方算力同步剧本输出"}}]}`))
			return
		case "/v1/images/generations":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"created":1730000000,"data":[{"url":"https://cdn.huahua.official/storyboard_01.png"}]}`))
			return
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockUpstreamLLM.Close()

	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		AnchorDir: t.TempDir(),
		PublicURL: "https://cloud.huahua.official",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	doJSON := func(method, path, token string, extraHeaders map[string]string, payload any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set(licensing.HeaderMachineID, "MACH-TEAM-E2E-01")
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

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "hq_admin", "Admin#2026!Safe")
	leaderTok, leaderID := registerHelper(t, srv.URL, "studio_leader", "Leader#2026!Safe", "总制片老周")
	memberTok, memberID := registerHelper(t, srv.URL, "studio_editor", "Member#2026!Safe", "主笔阿宁")

	// 1. Admin configures Official System Channels (chat + image)
	allowLocal := true
	rChChat, chChatRaw := doJSON(http.MethodPost, "/api/v1/yingce/channels", adminTok, nil, map[string]any{
		"scope":              "system",
		"providerId":         "deepseek-chat",
		"name":               "花花官方 DeepSeek 主力通道",
		"baseUrl":            mockUpstreamLLM.URL,
		"defaultModel":       "deepseek-chat",
		"allowLocalEndpoint": allowLocal,
		"apiKey":             "sk-official-huahua-master-key",
	})
	if rChChat.StatusCode != http.StatusOK {
		t.Fatalf("admin create official chat channel failed: status=%d body=%s", rChChat.StatusCode, string(chChatRaw))
	}

	rChImg, chImgRaw := doJSON(http.MethodPost, "/api/v1/yingce/channels", adminTok, nil, map[string]any{
		"scope":              "system",
		"providerId":         "openai-image",
		"name":               "花花官方分镜绘图通道",
		"baseUrl":            mockUpstreamLLM.URL,
		"defaultModel":       "gpt-image-1",
		"allowLocalEndpoint": allowLocal,
		"apiKey":             "sk-official-huahua-master-key",
	})
	if rChImg.StatusCode != http.StatusOK {
		t.Fatalf("admin create official image channel failed: status=%d body=%s", rChImg.StatusCode, string(chImgRaw))
	}

	// 2. Verify regular user / leader CANNOT create custom channel, enable BYOK, or see upstream BaseURL!
	rLeaderHack, _ := doJSON(http.MethodPost, "/api/v1/yingce/channels", leaderTok, nil, map[string]any{
		"scope":      "user",
		"providerId": "deepseek-chat",
		"name":       "私接第三方API",
		"baseUrl":    "https://thirdparty.example.com",
		"apiKey":     "sk-private",
	})
	if rLeaderHack.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when leader tries to add custom API key, got %d", rLeaderHack.StatusCode)
	}
	rByokHack, _ := doJSON(http.MethodPost, "/api/v1/membership/byok", memberTok, nil, map[string]any{"enabled": true})
	if rByokHack.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when member tries to enable BYOK, got %d", rByokHack.StatusCode)
	}
	rListMasked, listMaskedRaw := doJSON(http.MethodGet, "/api/v1/yingce/channels", memberTok, nil, nil)
	if rListMasked.StatusCode != http.StatusOK || strings.Contains(string(listMaskedRaw), mockUpstreamLLM.URL) || !strings.Contains(string(listMaskedRaw), "official://huahua-gateway") {
		t.Fatalf("expected upstream BaseURL to be masked as official://huahua-gateway for non-admin, got: %s", string(listMaskedRaw))
	}

	// 3. Admin creates Team OR Leader self-creates Team; test Admin create + grant + Leader invite & quota governance
	rAdminTeam, adminTeamRaw := doJSON(http.MethodPost, "/api/v1/admin/teams/create", adminTok, nil, map[string]any{
		"name":               "影策核心制作一组",
		"description":        "短剧分镜与剧本统一算力池",
		"leaderUserId":       leaderID,
		"adminGrantPoints":   500,
		"adminGrantBonusFen": 8800,
		"discountBps":        8000, // 8折团队折扣
	})
	if rAdminTeam.StatusCode != http.StatusOK {
		t.Fatalf("admin create team failed: status=%d body=%s", rAdminTeam.StatusCode, string(adminTeamRaw))
	}
	var createdTeamResp struct {
		Team struct {
			ID         string `json:"id"`
			InviteCode string `json:"inviteCode"`
		} `json:"team"`
	}
	_ = json.Unmarshal(adminTeamRaw, &createdTeamResp)
	teamID := createdTeamResp.Team.ID
	if teamID == "" || createdTeamResp.Team.InviteCode == "" {
		t.Fatalf("missing teamId or inviteCode: %s", string(adminTeamRaw))
	}

	// Member joins via invite code
	rJoin, joinRaw := doJSON(http.MethodPost, "/api/v1/teams/join", memberTok, nil, map[string]any{
		"inviteCode": createdTeamResp.Team.InviteCode,
	})
	if rJoin.StatusCode != http.StatusOK {
		t.Fatalf("member join team failed: status=%d body=%s", rJoin.StatusCode, string(joinRaw))
	}

	// Leader sets member daily quota = 30 pts, billing preference = team_only
	rQuota, quotaRaw := doJSON(http.MethodPost, "/api/v1/teams/members/quota", leaderTok, nil, map[string]any{
		"teamId":           teamID,
		"memberUserId":     memberID,
		"enabled":          true,
		"dailyLimitPoints": 30,
	})
	if rQuota.StatusCode != http.StatusOK {
		t.Fatalf("leader set quota failed: status=%d body=%s", rQuota.StatusCode, string(quotaRaw))
	}
	_, _ = doJSON(http.MethodPost, "/api/v1/teams/billing-preference", memberTok, nil, map[string]any{
		"activeTeamId":      teamID,
		"billingPreference": "team_only",
	})

	// 4. Embedded Yingce Canvas Bridge Context (/api/v1/yingce/bridge/context) returns live team & personal state
	rBridge, bridgeRaw := doJSON(http.MethodGet, "/api/v1/yingce/bridge/context", memberTok, nil, nil)
	if rBridge.StatusCode != http.StatusOK || !strings.Contains(string(bridgeRaw), `"officialApiOnly":true`) || !strings.Contains(string(bridgeRaw), teamID) {
		t.Fatalf("bridge context missing officialApiOnly or activeTeam: status=%d body=%s", rBridge.StatusCode, string(bridgeRaw))
	}

	// 5. Official Gateway SSE Streaming Chat (/api/v1/yingce/official-gateway/v1/chat/completions)
	rSSE, sseRaw := doJSON(http.MethodPost, "/api/v1/yingce/official-gateway/v1/chat/completions", memberTok, map[string]string{
		"X-Huahua-Team-Id": teamID,
	}, map[string]any{
		"model":  "deepseek-chat",
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": "请生成第一幕分镜脚本"},
		},
	})
	if rSSE.StatusCode != http.StatusOK || !strings.Contains(string(sseRaw), "风雪夜归人") {
		t.Fatalf("official gateway SSE chat failed: status=%d body=%s", rSSE.StatusCode, string(sseRaw))
	}

	// 6. Official Gateway Image Generation (/api/v1/yingce/official-gateway/v1/images/generations)
	rImgGen, imgGenRaw := doJSON(http.MethodPost, "/api/v1/yingce/official-gateway/v1/images/generations", memberTok, map[string]string{
		"X-Huahua-Team-Id": teamID,
	}, map[string]any{
		"model":  "gpt-image-1",
		"prompt": "古风侠客立于断桥风雪之中",
		"size":   "1024x1024",
	})
	if rImgGen.StatusCode != http.StatusOK || !strings.Contains(string(imgGenRaw), "storyboard_01.png") {
		t.Fatalf("official gateway image gen failed: status=%d body=%s", rImgGen.StatusCode, string(imgGenRaw))
	}

	// Check team detail: pool was deducted (with 80% team discount!) while member's personal 100 welcome points remain untouched!
	rMemState, memStateRaw := doJSON(http.MethodGet, "/api/v1/membership/state", memberTok, nil, nil)
	if rMemState.StatusCode != http.StatusOK || !strings.Contains(string(memStateRaw), `"subAvailableMicros":100000000`) {
		t.Fatalf("expected member personal welcome 100 pts untouched when spending from team pool, got: %s", string(memStateRaw))
	}

	// 7. Simulated upstream 500 -> Official Gateway MUST refund 100% of reserved team credits!
	rTeamBeforeFail, rawBeforeFail := doJSON(http.MethodGet, "/api/v1/teams/detail?teamId="+teamID, leaderTok, nil, nil)
	if rTeamBeforeFail.StatusCode != http.StatusOK {
		t.Fatalf("get team detail before fail: %d", rTeamBeforeFail.StatusCode)
	}
	var tdBefore struct {
		Team struct {
			PoolAvailableMicros int64 `json:"poolAvailableMicros"`
		} `json:"team"`
	}
	_ = json.Unmarshal(rawBeforeFail, &tdBefore)

	rFail500, _ := doJSON(http.MethodPost, "/api/v1/yingce/official-gateway/v1/chat/completions", memberTok, map[string]string{
		"X-Huahua-Team-Id": teamID,
	}, map[string]any{
		"model": "deepseek-chat",
		"messages": []map[string]string{
			{"role": "user", "content": "TRIGGER_UPSTREAM_500"},
		},
	})
	if rFail500.StatusCode < 500 {
		t.Fatalf("expected >=500 status on upstream failure, got %d", rFail500.StatusCode)
	}

	_, rawAfterFail := doJSON(http.MethodGet, "/api/v1/teams/detail?teamId="+teamID, leaderTok, nil, nil)
	var tdAfter struct {
		Team struct {
			PoolAvailableMicros int64 `json:"poolAvailableMicros"`
			PoolReservedMicros  int64 `json:"poolReservedMicros"`
		} `json:"team"`
	}
	_ = json.Unmarshal(rawAfterFail, &tdAfter)
	if tdAfter.Team.PoolAvailableMicros != tdBefore.Team.PoolAvailableMicros || tdAfter.Team.PoolReservedMicros != 0 {
		t.Fatalf("expected 100%% automatic refund to team pool on upstream 500: before=%d after=%d reserved=%d",
			tdBefore.Team.PoolAvailableMicros, tdAfter.Team.PoolAvailableMicros, tdAfter.Team.PoolReservedMicros)
	}

	// -------------------------------------------------------------------------
	// Part C: Verify Synced Yingce v1.3.23 agent-continuation.js Bug Fix via Node
	// -------------------------------------------------------------------------
	if _, lookErr := exec.LookPath("node"); lookErr == nil {
		contFile, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "tools", "yingce-host", "yingce-v1.3.23", "web", "dist", "assets", "agent-continuation.js"))
		nodeCheckScript := `
import { pathToFileURL } from 'node:url';
const mod = await import(pathToFileURL(process.argv[1]).href);
const out = mod.appendContinuation('第一集正文', '[[YINGCE_CONTINUATION_COMPLETE]]\n\n');
if (out !== '第一集正文') {
  console.error('SENTINEL LEAK BUG:', out);
  process.exit(1);
}
`
		cmd := exec.Command("node", "--input-type=module", "-e", nodeCheckScript, contFile)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("agent-continuation.js trailing-newline fix check failed: %v (%s)", err, string(out))
		}
	}
}
