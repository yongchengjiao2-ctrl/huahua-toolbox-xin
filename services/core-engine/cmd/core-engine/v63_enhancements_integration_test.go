package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/petagent"
	"huahua-toolbox/core-engine/internal/runtimehub"
	"huahua-toolbox/core-engine/internal/team"
	"huahua-toolbox/core-engine/internal/timeline"
	"huahua-toolbox/core-engine/internal/ttsruntime"
	"huahua-toolbox/core-engine/internal/yingce"
)

func TestV63_TeamPersonalModeCleanSwitchingAndBillingPref(t *testing.T) {
	tmp := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "server",
		DataDir: filepath.Join(tmp, "data"),
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	_, _ = bootstrapAdminHelper(t, app, srv.URL, "v63_admin", "Admin#2026!")
	ownerTok, ownerUID := registerHelper(t, srv.URL, "v63_owner", "Owner#2026!", "导演老周")
	memberTok, memberUID := registerHelper(t, srv.URL, "v63_member", "Member#2026!", "剪辑小苏")

	doJSON := func(method, path, tok string, extraHeaders map[string]string, payload any) (int, map[string]any) {
		t.Helper()
		var body io.Reader
		if payload != nil {
			raw, _ := json.Marshal(payload)
			body = bytes.NewReader(raw)
		}
		req, err := http.NewRequest(method, srv.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		rawResp, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var out map[string]any
		_ = json.Unmarshal(rawResp, &out)
		return resp.StatusCode, out
	}

	// 1. Owner enables team mode
	code, enableRes := doJSON(http.MethodPost, "/api/v1/team/enable", ownerTok, map[string]string{"X-Huahua-Machine-Id": "mach-owner"}, map[string]any{
		"name":    "老周短剧组",
		"enabled": true,
	})
	if code != http.StatusOK {
		t.Fatalf("enable team failed (%d): %v", code, enableRes)
	}
	teamObj, _ := enableRes["team"].(map[string]any)
	inviteCode, _ := teamObj["inviteCode"].(string)
	if inviteCode == "" {
		t.Fatalf("expected non-empty inviteCode, got %v", teamObj)
	}

	// 2. Member joins team
	code, joinRes := doJSON(http.MethodPost, "/api/v1/team/join", memberTok, map[string]string{"X-Huahua-Machine-Id": "mach-member"}, map[string]any{
		"inviteCode":  inviteCode,
		"displayName": "剪辑小苏",
	})
	if code != http.StatusOK {
		t.Fatalf("join team failed (%d): %v", code, joinRes)
	}

	// Verify activeSeat is non-nil in team mode
	code, stTeam := doJSON(http.MethodGet, "/api/v1/team/state", memberTok, map[string]string{"X-Huahua-Machine-Id": "mach-member"}, nil)
	if code != http.StatusOK || stTeam["personalMode"] == true || stTeam["activeSeat"] == nil {
		t.Fatalf("expected team mode with activeSeat, got: %v", stTeam)
	}

	// Verify X-Huahua-Workspace-Mode: personal bypasses teamOperatorMiddleware (preserves memberUID instead of ownerUID)
	code, memPersonalHdr := doJSON(http.MethodGet, "/api/v1/membership/state", memberTok, map[string]string{
		"X-Huahua-Machine-Id":    "mach-member",
		team.HeaderWorkspaceMode: "personal",
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("membership state with personal header failed: %d", code)
	}
	stateObj, _ := memPersonalHdr["user"].(map[string]any)
	if stateObj["userId"] != memberUID || stateObj["userId"] == ownerUID {
		t.Fatalf("expected personal header to preserve memberUID=%s (not ownerUID=%s), got %v", memberUID, ownerUID, stateObj["userId"])
	}

	// 3. Persist personalMode=true via POST /api/v1/team/personal-mode -> activeSeat becomes nil & resolveUserID stays memberUID even without header
	code, pmRes := doJSON(http.MethodPost, "/api/v1/team/personal-mode", memberTok, nil, map[string]any{"personal": true})
	if code != http.StatusOK || pmRes["personalMode"] != true {
		t.Fatalf("POST /api/v1/team/personal-mode failed (%d): %v", code, pmRes)
	}
	code, stPersonal := doJSON(http.MethodGet, "/api/v1/team/state", memberTok, map[string]string{"X-Huahua-Machine-Id": "mach-member"}, nil)
	if code != http.StatusOK || stPersonal["personalMode"] != true || stPersonal["activeSeat"] != nil {
		t.Fatalf("expected personalMode=true and activeSeat=nil, got: %v", stPersonal)
	}
	code, memAfterPM := doJSON(http.MethodGet, "/api/v1/membership/state", memberTok, map[string]string{"X-Huahua-Machine-Id": "mach-member"}, nil)
	stateAfterPM, _ := memAfterPM["user"].(map[string]any)
	if code != http.StatusOK || stateAfterPM["userId"] != memberUID {
		t.Fatalf("expected persisted personalMode to preserve memberUID=%s, got %v", memberUID, stateAfterPM["userId"])
	}

	// 4. POST /api/v1/team/leave unbinds teammate cleanly
	code, leaveRes := doJSON(http.MethodPost, "/api/v1/team/leave", memberTok, nil, map[string]any{})
	if code != http.StatusOK || leaveRes["ok"] != true {
		t.Fatalf("POST /api/v1/team/leave failed (%d): %v", code, leaveRes)
	}
	code, stAfterLeave := doJSON(http.MethodGet, "/api/v1/team/state", memberTok, nil, nil)
	if code != http.StatusOK || stAfterLeave["enabled"] != false || stAfterLeave["personalMode"] != true {
		t.Fatalf("expected unbound personal state after leave, got: %v", stAfterLeave)
	}

	// 5. Membership TeamGroup BillingPrefPersonalOnly never gets overwritten back to teams[0].ID
	grp, err := app.Membership.CreateTeam(ownerUID, false, membership.CreateTeamInput{Name: "工作室账单组"})
	if err != nil {
		t.Fatalf("CreateTeam failed: %v", err)
	}
	if _, err := app.Membership.AddTeamMemberDirect(ownerUID, false, grp.ID, memberUID, "v63_member", "剪辑小苏", 0, 0, 0); err != nil {
		t.Fatalf("AddTeamMemberDirect failed: %v", err)
	}
	if _, _, err := app.Membership.SetUserTeamBillingPreference(memberUID, "", membership.BillingPrefPersonalOnly); err != nil {
		t.Fatalf("SetUserTeamBillingPreference(personal_only) failed: %v", err)
	}
	// Call ListUserTeams & GetState multiple times and ensure activeTeam stays nil / empty!
	for i := 0; i < 3; i++ {
		teams, active, _ := app.Membership.ListUserTeams(memberUID)
		memSt, _, _, _ := app.Membership.GetState(memberUID)
		if len(teams) != 1 || memSt.BillingPreference != membership.BillingPrefPersonalOnly || active != nil || memSt.ActiveTeamID != "" {
			t.Fatalf("iteration %d: expected 1 team, personal_only pref, and nil activeTeam, got teams=%d pref=%s active=%+v activeID=%q",
				i, len(teams), memSt.BillingPreference, active, memSt.ActiveTeamID)
		}
	}
}

func TestV63_SkillAndCloudAudioUploadVisibility(t *testing.T) {
	tmp := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "server",
		DataDir: filepath.Join(tmp, "data"),
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "vis_admin", "Admin#2026!")
	aliceTok, _ := registerHelper(t, srv.URL, "vis_alice", "Alice#2026!", "Alice")
	bobTok, _ := registerHelper(t, srv.URL, "vis_bob", "Bob#2026!", "Bob")

	// 1. Upload Skill package with visibility=local
	var skillBuf bytes.Buffer
	smw := multipart.NewWriter(&skillBuf)
	_ = smw.WriteField("visibility", "local")
	sfw, _ := smw.CreateFormFile("file", "private_hook.md")
	_, _ = sfw.Write([]byte("# 私密爆款钩子模板\n\n## 用途\n仅个人可见的高转化开篇钩子分镜提示词。\n\n## 提示词\n镜头1：暴雨夜特写主角眼神...\n"))
	_ = smw.Close()

	reqSkill, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/skills/upload-package", &skillBuf)
	reqSkill.Header.Set("Content-Type", smw.FormDataContentType())
	reqSkill.Header.Set("Authorization", "Bearer "+aliceTok)
	resSkill, err := http.DefaultClient.Do(reqSkill)
	if err != nil {
		t.Fatal(err)
	}
	rawSkill, _ := io.ReadAll(resSkill.Body)
	_ = resSkill.Body.Close()
	if resSkill.StatusCode != http.StatusCreated {
		t.Fatalf("skill upload failed (%d): %s", resSkill.StatusCode, string(rawSkill))
	}
	var skillOut struct {
		Skill struct {
			ID         string `json:"id"`
			Visibility string `json:"visibility"`
		} `json:"skill"`
	}
	_ = json.Unmarshal(rawSkill, &skillOut)
	if skillOut.Skill.Visibility != "local" {
		t.Fatalf("expected uploaded skill visibility='local', got %q", skillOut.Skill.Visibility)
	}

	// 2. Upload Cloud Audio with visibility=local as Alice
	wavBytes := petagent.WrapPCM16ToWAV(make([]byte, 16000*2), 16000)
	var audBuf bytes.Buffer
	amw := multipart.NewWriter(&audBuf)
	_ = amw.WriteField("title", "Alice专属私密音效")
	_ = amw.WriteField("category", "悬疑转场")
	_ = amw.WriteField("visibility", "local")
	afw, _ := amw.CreateFormFile("file", "alice_secret_sfx.wav")
	_, _ = afw.Write(wavBytes)
	_ = amw.Close()

	reqAud, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/creation/audio-library/cloud/upload", &audBuf)
	reqAud.Header.Set("Content-Type", amw.FormDataContentType())
	reqAud.Header.Set("Authorization", "Bearer "+aliceTok)
	resAud, err := http.DefaultClient.Do(reqAud)
	if err != nil {
		t.Fatal(err)
	}
	rawAud, _ := io.ReadAll(resAud.Body)
	_ = resAud.Body.Close()
	if resAud.StatusCode != http.StatusOK && resAud.StatusCode != http.StatusCreated {
		t.Fatalf("cloud audio upload failed (%d): %s", resAud.StatusCode, string(rawAud))
	}
	var audOut struct {
		Track struct {
			ID         string `json:"id"`
			Visibility string `json:"visibility"`
			UploaderID string `json:"uploaderId"`
		} `json:"track"`
	}
	_ = json.Unmarshal(rawAud, &audOut)
	if audOut.Track.Visibility != "local" || audOut.Track.UploaderID == "" {
		t.Fatalf("expected track visibility=local & non-empty uploaderId, got %+v", audOut.Track)
	}

	queryCloud := func(tok string) string {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/creation/audio-library/cloud?query=Alice专属私密音效", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return string(b)
	}

	if !strings.Contains(queryCloud(aliceTok), "Alice专属私密音效") {
		t.Fatalf("expected uploader Alice to see her local cloud audio track")
	}
	if strings.Contains(queryCloud(bobTok), "Alice专属私密音效") {
		t.Fatalf("expected Bob NOT to see Alice's local cloud audio track!")
	}
	if !strings.Contains(queryCloud(adminTok), "Alice专属私密音效") {
		t.Fatalf("expected Admin to see Alice's local cloud audio track")
	}
}

func TestV63_OfficialAdminAIGateway_ScenePricing_NonAdminLock_YingceFallback_AndNewSkills(t *testing.T) {
	var failUpstream atomic.Bool
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			http.Error(w, `{"error":"upstream overloaded"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"role":    "assistant",
					"content": "官方网关大模型回复成功！",
				},
			}},
		})
	}))
	defer mockLLM.Close()

	// Use local mode with real JWT users so mock 127.0.0.1 upstream passes server-mode SSRF check while testing full RBAC!
	tmp := t.TempDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: filepath.Join(tmp, "data"),
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "gw_admin", "Admin#2026!")
	memberTok, memberUID := registerHelper(t, srv.URL, "gw_member", "Member#2026!", "后期小美")

	doJSON := func(method, path, tok string, payload any) (int, map[string]any, []byte) {
		t.Helper()
		var body io.Reader
		if payload != nil {
			raw, _ := json.Marshal(payload)
			body = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return resp.StatusCode, m, b
	}

	// 1. RBAC on /api/v1/admin/membership/scene-pricing & /api/v1/admin/ai-gateway/config
	if code, _, _ := doJSON(http.MethodGet, "/api/v1/admin/membership/scene-pricing", memberTok, nil); code != http.StatusForbidden {
		t.Fatalf("expected 403 for member on scene-pricing, got %d", code)
	}
	if code, _, _ := doJSON(http.MethodGet, "/api/v1/admin/ai-gateway/config", memberTok, nil); code != http.StatusForbidden {
		t.Fatalf("expected 403 for member on ai-gateway/config, got %d", code)
	}

	// 2. Admin updates scene pricing (pet_llm_chat = 5)
	code, spRes, _ := doJSON(http.MethodPut, "/api/v1/admin/membership/scene-pricing", adminTok, map[string]any{
		"pricing": map[string]int64{
			"pet_llm_chat":  5,
			"canvas_ai_gen": 12,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("PUT scene-pricing failed (%d): %v", code, spRes)
	}
	if app.Membership.GetScenePrice("pet_llm_chat") != 5 || app.Membership.GetScenePrice("canvas_ai_gen") != 12 {
		t.Fatalf("unexpected updated scene prices: pet=%d canvas=%d", app.Membership.GetScenePrice("pet_llm_chat"), app.Membership.GetScenePrice("canvas_ai_gen"))
	}

	// 3. Admin configures Official AI Gateway & runs live probe
	code, gwRes, _ := doJSON(http.MethodPut, "/api/v1/admin/ai-gateway/config", adminTok, map[string]any{
		"brainMode":   "custom_llm",
		"llmProvider": "openai",
		"llmBaseUrl":  mockLLM.URL + "/v1",
		"llmModel":    "gpt-4o-mini",
		"llmApiKey":   "sk-official-gateway-secret-9999",
	})
	if code != http.StatusOK {
		t.Fatalf("PUT ai-gateway/config failed (%d): %v", code, gwRes)
	}
	code, probeRes, _ := doJSON(http.MethodPost, "/api/v1/admin/ai-gateway/probe", adminTok, map[string]any{})
	if code != http.StatusOK || probeRes["ok"] != true {
		t.Fatalf("POST ai-gateway/probe failed (%d): %v", code, probeRes)
	}

	// 4. Non-admin member calls POST /api/v1/pet-agent/config:
	//    UX preferences succeed, attempted llmBaseUrl/llmApiKey hijack is ignored, and upstream URLs/masked keys are stripped!
	code, memCfgRes, _ := doJSON(http.MethodPost, "/api/v1/pet-agent/config", memberTok, map[string]any{
		"personaName":      "小美专属花花",
		"systemPrompt":     "汇报精简到一句话",
		"autoJumpOnFinish": false,
		"llmBaseUrl":       "https://evil.attacker.example/v1",
		"llmApiKey":        "sk-evil-hijack-key",
		"voice": map[string]any{
			"autoSpeakReply": false,
			"ttsRate":        1.25,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("member POST /api/v1/pet-agent/config failed (%d): %v", code, memCfgRes)
	}
	cfgMap, _ := memCfgRes["config"].(map[string]any)
	if cfgMap["personaName"] != "小美专属花花" || cfgMap["systemPrompt"] != "汇报精简到一句话" || cfgMap["autoJumpOnFinish"] != false {
		t.Fatalf("expected member UX fields updated, got: %v", cfgMap)
	}
	if cfgMap["llmBaseUrl"] != nil && cfgMap["llmBaseUrl"] != "" {
		t.Fatalf("expected llmBaseUrl stripped for non-admin, got: %v", cfgMap["llmBaseUrl"])
	}
	if cfgMap["maskedLlmKey"] != nil && cfgMap["maskedLlmKey"] != "" {
		t.Fatalf("expected maskedLlmKey stripped for non-admin, got: %v", cfgMap["maskedLlmKey"])
	}
	// Verify system config was NOT hijacked
	sysView := app.PetAgent.GetSystemConfigView(true)
	if strings.Contains(sysView.LLMBaseURL, "evil.attacker") {
		t.Fatalf("system config was hijacked by non-admin! %+v", sysView)
	}

	// 5. Grant member 20 credits, run Pet LLM chat -> deducts 5 credits; then simulate upstream 500 -> refunds 5 credits!
	app.Membership.GrantLicenseBenefits(memberUID, "V63-TEST-20PTS", "V63-****-20PTS", "", 20, 0)
	stBefore, _, _, _ := app.Membership.GetState(memberUID)
	balBefore := stBefore.SubAvailableMicros + stBefore.TopupAvailableMicros

	code, chatOK, _ := doJSON(http.MethodPost, "/api/v1/pet-agent/chat", memberTok, map[string]any{
		"message": "你好花花，汇报当前状态",
	})
	if code != http.StatusOK || chatOK["activeBrain"] != "llm_api" {
		t.Fatalf("member LLM chat failed (%d): %v", code, chatOK)
	}
	stAfterOK, _, _, _ := app.Membership.GetState(memberUID)
	balAfterOK := stAfterOK.SubAvailableMicros + stAfterOK.TopupAvailableMicros
	if balBefore-balAfterOK != 5*membership.MicrocreditScale {
		t.Fatalf("expected 5 points (5_000_000 micros) deducted, before=%d after=%d", balBefore, balAfterOK)
	}

	// Simulate upstream failure -> reservation must be refunded (0 net deduction!)
	failUpstream.Store(true)
	code, _, _ = doJSON(http.MethodPost, "/api/v1/pet-agent/chat", memberTok, map[string]any{
		"message": "测试上游故障自动退款",
	})
	if code != http.StatusOK {
		t.Fatalf("fallback chat turn failed: %d", code)
	}
	stAfterFail, _, _, _ := app.Membership.GetState(memberUID)
	balAfterFail := stAfterFail.SubAvailableMicros + stAfterFail.TopupAvailableMicros
	if balAfterFail != balAfterOK {
		t.Fatalf("expected full credit refund on upstream LLM failure, before=%d after=%d", balAfterOK, balAfterFail)
	}
	failUpstream.Store(false)

	// 6. Verify Smart Yingce ScopeSystem Fallback when SystemConfig has empty custom LLM key
	_, _, _ = doJSON(http.MethodPut, "/api/v1/admin/ai-gateway/config", adminTok, map[string]any{
		"brainMode": "auto",
		"llmApiKey": "",
	})
	allowLocal := true
	_, err = app.YingceChannels.SaveChannel("admin", true, yingce.SaveChannelInput{
		Name:               "官方OpenAI兼容对话通道",
		Scope:              yingce.ScopeSystem,
		ProviderID:         "openai-chat-completions",
		ExecutionMode:      "upstream",
		BaseURL:            mockLLM.URL + "/v1",
		DefaultModel:       "gpt-4o-mini",
		Enabled:            true,
		AllowLocalEndpoint: &allowLocal,
		Credentials:        map[string]string{"apiKey": "sk-yingce-system-fallback-1234"},
	})
	if err != nil {
		t.Fatalf("SaveChannel ScopeSystem failed: %v", err)
	}
	code, chatYingce, _ := doJSON(http.MethodPost, "/api/v1/pet-agent/chat", memberTok, map[string]any{
		"message": "测试影策官方通道自动回退复用",
	})
	if code != http.StatusOK || chatYingce["activeBrain"] != "llm_api" {
		t.Fatalf("expected Smart Yingce ScopeSystem fallback to use llm_api, got (%d): %v", code, chatYingce)
	}

	// 7. Verify 5-stage workflowGroup categorization + 8 Featured tools + 2 new practical tools registered
	code, _, toolsRaw := doJSON(http.MethodGet, "/api/v1/pet-agent/tools", memberTok, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/v1/pet-agent/tools failed: %d", code)
	}
	var toolsPayload struct {
		Tools []petagent.AgentToolSpec `json:"tools"`
	}
	_ = json.Unmarshal(toolsRaw, &toolsPayload)
	groupsSeen := map[string]int{}
	featuredCount := 0
	hasReviewImport := false
	hasBatchMigrate := false
	for _, sp := range toolsPayload.Tools {
		if sp.WorkflowGroup == "" {
			t.Fatalf("tool %s missing workflowGroup", sp.Name)
		}
		groupsSeen[sp.WorkflowGroup]++
		if sp.Featured {
			featuredCount++
		}
		if sp.Name == "review_import_to_timeline" {
			hasReviewImport = true
		}
		if sp.Name == "jianying_batch_migrate" {
			hasBatchMigrate = true
		}
	}
	for _, expectedGrp := range []string{"script_preprod", "core_roughcut", "jianying_draft", "post_polish", "review_ops"} {
		if groupsSeen[expectedGrp] == 0 {
			t.Fatalf("expected workflowGroup %q to have tools, got %v", expectedGrp, groupsSeen)
		}
	}
	if featuredCount != 8 || !hasReviewImport || !hasBatchMigrate {
		t.Fatalf("expected 8 featured tools + review_import_to_timeline + jianying_batch_migrate, got featured=%d review=%v migrate=%v", featuredCount, hasReviewImport, hasBatchMigrate)
	}
}

func TestV63_ReviewPinsDocFaststartStreamExport_JianyingMigrateDeleteOpen_AndTTSAutostart(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}

	tmp := t.TempDir()
	// Set up a simulated Jianying custom globalSetting root before BuildApp
	fakeAppData := filepath.Join(tmp, "fake_localappdata")
	customDraftsRoot := filepath.Join(tmp, "CustomDriveD_JianyingDrafts")
	if err := os.MkdirAll(customDraftsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	jyCfgDir := filepath.Join(fakeAppData, "JianyingPro", "User Data", "Config")
	if err := os.MkdirAll(jyCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jyCfgDir, "globalSetting"), []byte("current_custom_draft_path="+customDraftsRoot+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", fakeAppData)

	discoveredRoots := timeline.DiscoverAllJianyingDraftRoots()
	foundCustomRoot := false
	for _, r := range discoveredRoots {
		if filepath.Clean(r) == filepath.Clean(customDraftsRoot) {
			foundCustomRoot = true
			break
		}
	}
	if !foundCustomRoot {
		t.Fatalf("expected DiscoverAllJianyingDraftRoots to discover custom root %s from globalSetting, got %v", customDraftsRoot, discoveredRoots)
	}

	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: filepath.Join(tmp, "data"),
		// The endpoint must not start installed models or reuse an unrelated
		// Windows service while its log directory belongs to t.TempDir().
		runtimeSetup: func(rt *runtimehub.ManagerOptions, tts *ttsruntime.Options) {
			rt.RuntimeRoot = filepath.Join(tmp, "runtimes")
			rt.DisableCommonDirs, rt.DisableSystemPathLookup, rt.DisableLocalPortProbe = true, true, true
			if exe, err := exec.LookPath("ffmpeg"); err == nil {
				rt.ExtraFFmpegDirs = []string{filepath.Dir(exe)}
			}
			tts.PortProbeFn = func(string) bool { return false }
		},
	})
	if err != nil {
		t.Fatalf("BuildApp failed: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	doJSON := func(method, path string, payload any) (int, map[string]any, []byte) {
		t.Helper()
		var body io.Reader
		if payload != nil {
			raw, _ := json.Marshal(payload)
			body = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return resp.StatusCode, m, b
	}

	// -------------------------------------------------------------------------
	// A. Review Workspace: MKV -> Cached Faststart MP4 HTTP 206, Doc, Pins, Delete & Export to Timeline
	// -------------------------------------------------------------------------
	mkvPath := filepath.Join(tmp, "review_ep01.mkv")
	genCmd := exec.Command("ffmpeg", "-y",
		"-f", "lavfi", "-i", "color=c=navy:s=320x240:d=1.2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1.2",
		"-c:v", "mpeg4", "-c:a", "aac", mkvPath,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("generate test mkv failed: %v (%s)", err, string(out))
	}

	// Stream .mkv via /api/v1/studio/reviews/local-stream with Range request -> expect HTTP 206 video/mp4 faststart transcode!
	streamReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/studio/reviews/local-stream?path="+mkvPath, nil)
	streamReq.Header.Set("Range", "bytes=0-63")
	streamResp, err := http.DefaultClient.Do(streamReq)
	if err != nil {
		t.Fatal(err)
	}
	rangeBytes, _ := io.ReadAll(streamResp.Body)
	_ = streamResp.Body.Close()
	if streamResp.StatusCode != http.StatusPartialContent || !strings.Contains(streamResp.Header.Get("Content-Type"), "video/mp4") || len(rangeBytes) != 64 {
		t.Fatalf("expected HTTP 206 video/mp4 64-byte slice for MKV review stream, got status=%d ct=%s len=%d",
			streamResp.StatusCode, streamResp.Header.Get("Content-Type"), len(rangeBytes))
	}

	// Create Review Session
	code, createSessRes, _ := doJSON(http.MethodPost, "/api/v1/studio/reviews", map[string]any{
		"dramaTitle":   "重生之短剧之王",
		"episodeLabel": "EP01",
		"videoUrl":     mkvPath,
		"fps":          25,
	})
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("create review session failed (%d): %v", code, createSessRes)
	}
	sessObj, _ := createSessRes["session"].(map[string]any)
	sessID, _ := sessObj["id"].(string)
	if sessID == "" {
		t.Fatalf("missing review session id: %v", createSessRes)
	}

	// Save side-by-side Script & Modification Doc
	code, docRes, _ := doJSON(http.MethodPost, "/api/v1/studio/reviews/doc", map[string]any{
		"sessionId":     sessID,
		"scriptText":    "第1场 夜 宴会厅：男主推门而入",
		"reviewDocText": "1. 00:01 字幕错别字需修正\n2. 00:02 BGM 卡点提前半拍",
	})
	if code != http.StatusOK || docRes["ok"] != true {
		t.Fatalf("POST /api/v1/studio/reviews/doc failed (%d): %v", code, docRes)
	}

	// Add 2 annotations with on-video PinX / PinY coordinates
	code, ann1Res, _ := doJSON(http.MethodPost, "/api/v1/studio/reviews/annotate", map[string]any{
		"sessionId":   sessID,
		"timestampMs": 480,
		"category":    "字幕问题",
		"content":     "右上角花字遮挡人脸",
		"pinX":        78.5,
		"pinY":        22.4,
	})
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("annotate 1 failed (%d): %v", code, ann1Res)
	}
	ann1Obj, _ := ann1Res["annotation"].(map[string]any)
	ann1ID, _ := ann1Obj["id"].(string)

	code, ann2Res, _ := doJSON(http.MethodPost, "/api/v1/studio/reviews/annotate", map[string]any{
		"sessionId":   sessID,
		"timestampMs": 800,
		"category":    "画面穿帮",
		"content":     "左下角威亚穿帮需裁切",
		"pinX":        18.0,
		"pinY":        84.0,
	})
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("annotate 2 failed (%d): %v", code, ann2Res)
	}
	ann2Obj, _ := ann2Res["annotation"].(map[string]any)
	ann2ID, _ := ann2Obj["id"].(string)
	if ann1ID == "" || ann2ID == "" {
		t.Fatalf("expected annotation IDs, got %q %q", ann1ID, ann2ID)
	}

	// Delete annotation 2 via POST /api/v1/studio/reviews/annotate/delete
	code, delAnnRes, _ := doJSON(http.MethodPost, "/api/v1/studio/reviews/annotate/delete", map[string]any{
		"sessionId":    sessID,
		"annotationId": ann2ID,
	})
	if code != http.StatusOK || delAnnRes["ok"] != true {
		t.Fatalf("delete annotation failed (%d): %v", code, delAnnRes)
	}

	// Export remaining annotation (with pin coordinates) to Huahua Edit timeline AND Jianying Draft
	code, expEditRes, _ := doJSON(http.MethodPost, "/api/v1/studio/reviews/export-timeline", map[string]any{
		"sessionId": sessID,
		"target":    "huahua_edit",
	})
	if code != http.StatusOK || expEditRes["projectId"] == "" {
		t.Fatalf("export review to huahua_edit failed (%d): %v", code, expEditRes)
	}

	code, expJyRes, _ := doJSON(http.MethodPost, "/api/v1/studio/reviews/export-timeline", map[string]any{
		"sessionId": sessID,
		"target":    "jianying_draft",
	})
	if code != http.StatusOK || expJyRes["draftDir"] == "" {
		t.Fatalf("export review to jianying_draft failed (%d): %v", code, expJyRes)
	}
	exportedDraftDir, _ := expJyRes["draftDir"].(string)
	rawDraftContent, err := os.ReadFile(filepath.Join(exportedDraftDir, "draft_content.json"))
	if err != nil || !strings.Contains(string(rawDraftContent), "右上角花字遮挡人脸") {
		t.Fatalf("expected exported Jianying draft_content.json to contain review annotation text, err=%v", err)
	}

	// Also verify PetAgent tool `review_import_to_timeline` executes end-to-end
	code, petRevRes, _ := doJSON(http.MethodPost, "/api/v1/pet-agent/tools/execute", map[string]any{
		"name":      "review_import_to_timeline",
		"arguments": map[string]any{"sessionId": sessID, "target": "huahua_edit"},
	})
	if code != http.StatusOK || petRevRes["ok"] != true {
		t.Fatalf("PetAgent review_import_to_timeline failed (%d): %v", code, petRevRes)
	}

	// -------------------------------------------------------------------------
	// B. Jianying Encrypted Meta Fallback, Junction Batch Migrate, Safe Junction Delete & Open in Jianying
	// -------------------------------------------------------------------------
	// 1. Create an encrypted-style Jianying 6+ draft (binary non-JSON draft_content.json + valid draft_meta_info.json)
	encDraftDir := filepath.Join(customDraftsRoot, "加密短剧第88集")
	if err := os.MkdirAll(encDraftDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(encDraftDir, "draft_content.json"), []byte("ENCRYPTED_JY6_BINARY_BLOB_NOT_JSON"), 0o644)
	_ = os.WriteFile(filepath.Join(encDraftDir, "draft_meta_info.json"), []byte(`{
		"draft_name": "加密短剧第88集",
		"tm_duration": 65000000,
		"draft_materials": [{"type": 0, "value": [{"file_Path": "`+strings.ReplaceAll(mkvPath, `\`, `\\`)+`"}]}]
	}`), 0o644)

	// Scan customDraftsRoot -> encrypted draft MUST be detected via fallbackInspectEncryptedOrMetaDraft without failing!
	code, scanRes, _ := doJSON(http.MethodGet, "/api/v1/editing/jianying-batch/scan?draftsRoot="+customDraftsRoot, nil)
	if code != http.StatusOK {
		t.Fatalf("scan customDraftsRoot failed (%d): %v", code, scanRes)
	}
	draftsArr, _ := scanRes["drafts"].([]any)
	foundEnc := false
	for _, rawIt := range draftsArr {
		if m, ok := rawIt.(map[string]any); ok && m["draftName"] == "加密短剧第88集" && m["encrypted"] == true {
			foundEnc = true
			break
		}
	}
	if !foundEnc {
		t.Fatalf("expected encrypted draft 加密短剧第88集 discovered via draft_meta_info.json, got %v", scanRes)
	}

	// 2. Batch-migrate encDraftDir to migratedTargetRoot with CreateJunction=true (via PetAgent tool!)
	migratedTargetRoot := filepath.Join(tmp, "DriveE_MigratedDrafts")
	code, migRes, _ := doJSON(http.MethodPost, "/api/v1/pet-agent/tools/execute", map[string]any{
		"name": "jianying_batch_migrate",
		"arguments": map[string]any{
			"draftPaths":     []string{encDraftDir},
			"targetRoot":     migratedTargetRoot,
			"createJunction": true,
		},
	})
	if code != http.StatusOK || migRes["ok"] != true {
		t.Fatalf("jianying_batch_migrate failed (%d): %v", code, migRes)
	}
	migratedRealPath := filepath.Join(migratedTargetRoot, "加密短剧第88集")
	if _, err := os.Stat(filepath.Join(migratedRealPath, "draft_meta_info.json")); err != nil {
		t.Fatalf("expected migrated draft files at %s: %v", migratedRealPath, err)
	}
	if _, err := os.Stat(filepath.Join(migratedTargetRoot, "huahua_migrated_index.json")); err != nil {
		t.Fatalf("expected huahua_migrated_index.json in targetRoot: %v", err)
	}
	// Verify original path is now a symlink/junction AND re-scanning still finds it with isJunction=true!
	lfi, err := os.Lstat(encDraftDir)
	// Windows reports NTFS junctions as ModeIrregular on recent Go versions.
	if err != nil || lfi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		t.Fatalf("expected original path %s to be replaced with junction/symlink, mode=%v err=%v", encDraftDir, lfi, err)
	}
	sourceInfo, sourceErr := os.Stat(encDraftDir)
	targetInfo, targetErr := os.Stat(migratedRealPath)
	if sourceErr != nil || targetErr != nil || !os.SameFile(sourceInfo, targetInfo) {
		t.Fatalf("junction must resolve to migrated draft: %v %v", sourceErr, targetErr)
	}
	code, rescanRes, _ := doJSON(http.MethodGet, "/api/v1/editing/jianying-batch/scan?draftsRoot="+customDraftsRoot, nil)
	rescanList, _ := rescanRes["drafts"].([]any)
	foundJunction := false
	for _, rawIt := range rescanList {
		if m, ok := rawIt.(map[string]any); ok && m["draftName"] == "加密短剧第88集" && m["isJunction"] == true {
			foundJunction = true
			break
		}
	}
	if code != http.StatusOK || !foundJunction {
		t.Fatalf("expected junction draft 加密短剧第88集 with isJunction=true on rescan, got %v", rescanRes)
	}

	// 3. Open in Jianying updates root_meta_info.json cleanly (gracefully reporting exe missing on headless Linux)
	code, openRes, _ := doJSON(http.MethodPost, "/api/v1/editing/draft-library/open-in-jianying", map[string]any{
		"draftPath": encDraftDir,
	})
	if code != http.StatusOK || openRes["ok"] != true {
		t.Fatalf("open-in-jianying failed (%d): %v", code, openRes)
	}
	if _, err := os.Stat(filepath.Join(customDraftsRoot, "root_meta_info.json")); err != nil {
		t.Fatalf("expected root_meta_info.json upserted in %s: %v", customDraftsRoot, err)
	}

	// 4. Batch-delete the junction at encDraftDir -> MUST remove ONLY the junction and NEVER delete migratedRealPath!
	code, delRes, _ := doJSON(http.MethodPost, "/api/v1/editing/draft-library/batch-delete", map[string]any{
		"draftPaths": []string{encDraftDir},
		"permanent":  true,
	})
	if code != http.StatusOK || delRes["ok"] != true {
		t.Fatalf("batch-delete junction failed (%d): %v", code, delRes)
	}
	if _, err := os.Lstat(encDraftDir); !os.IsNotExist(err) {
		t.Fatalf("expected junction %s removed, err=%v", encDraftDir, err)
	}
	if _, err := os.Stat(filepath.Join(migratedRealPath, "draft_meta_info.json")); err != nil {
		t.Fatalf("CRITICAL: deleting junction deleted migrated target files at %s! err=%v", migratedRealPath, err)
	}

	// -------------------------------------------------------------------------
	// C. TTS Auto-Start Both Models Endpoint
	// -------------------------------------------------------------------------
	code, ttsAutoRes, _ := doJSON(http.MethodPost, "/api/v1/tts/autostart-all", map[string]any{
		"sync": true,
	})
	if code != http.StatusOK || ttsAutoRes["ok"] != true {
		t.Fatalf("POST /api/v1/tts/autostart-all failed (%d): %v", code, ttsAutoRes)
	}
	results, _ := ttsAutoRes["results"].(map[string]any)
	for _, engine := range []string{ttsruntime.EngineTTS1, ttsruntime.EngineTTS2} {
		row, _ := results[engine].(map[string]any)
		if row["skipped"] != true || row["reason"] != "preflight_incomplete" {
			t.Fatalf("%s should stay stopped when no model is installed", engine)
		}
	}
}
