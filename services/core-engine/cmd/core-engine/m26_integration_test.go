package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestM26_UnifiedMergeIntegration_M22_M23_M24_M25_AndWebsiteHosting(t *testing.T) {
	webDir := resolveCanonicalWebDir()
	websiteDir := filepath.Join("..", "..", "..", "..", "apps", "website")

	// Prepare fake installer for /api/v1/site/public-info live SHA-256 verification
	fakeInstallerPath := filepath.Join(t.TempDir(), "HuahuaToolbox-Setup-6.0.0-x64.exe")
	if err := os.WriteFile(fakeInstallerPath, []byte("MZ\x90\x00M26_INSTALLER_SENTINEL"), 0o644); err != nil {
		t.Fatalf("write fake installer: %v", err)
	}
	t.Setenv("HUAHUA_INSTALLER_PATH", fakeInstallerPath)
	t.Setenv("HUAHUA_LAN_DISCOVERY_PORT", "0")

	app, err := BuildApp(AppConfig{
		Mode:       "server",
		DataDir:    t.TempDir(),
		AnchorDir:  t.TempDir(),
		WebDir:     webDir,
		WebsiteDir: websiteDir,
		PublicURL:  "https://studio.huahua.example",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	noRedirectClient := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	doReq := func(client *http.Client, method, urlPath, token string, extraHeaders map[string]string, body any) (*http.Response, []byte) {
		t.Helper()
		if client == nil {
			client = http.DefaultClient
		}
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, srv.URL+urlPath, rdr)
		if err != nil {
			t.Fatalf("NewRequest %s %s: %v", method, urlPath, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, urlPath, err)
		}
		raw, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res, raw
	}

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "m26_admin", "AdminPass#2026!")
	memberTok, _ := registerHelper(t, srv.URL, "m26_member", "MemberPass#2026!", "M26普通成员")

	// =========================================================================
	// 1. M22: POST /api/v1/yingce/plugins/deploy-from-doc
	//    (Auth/RBAC/SSRF + OpenAPI 3.0 hot deploy + User AI Mock hot deploy)
	// =========================================================================
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"nebula-xl-v2"},{"id":"nebula-turbo"}]}`))
		case "/v1/images/generate":
			_, _ = w.Write([]byte(`{"data":[{"image_url":"https://cdn.nebula.example/demo.png"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockUpstream.Close()

	openAPIDoc := fmt.Sprintf(`{
  "openapi": "3.0.3",
  "info": { "title": "M26 Nebula Image API", "version": "1.0.0" },
  "servers": [{ "url": %q }],
  "components": {
    "securitySchemes": { "BearerAuth": { "type": "http", "scheme": "bearer" } },
    "schemas": {
      "GenReq": {
        "type": "object",
        "required": ["model", "prompt"],
        "properties": {
          "model": { "type": "string", "enum": ["nebula-xl-v2", "nebula-turbo"], "default": "nebula-xl-v2" },
          "prompt": { "type": "string", "description": "画面提示词" },
          "aspect_ratio": { "type": "string", "default": "9:16" }
        }
      }
    }
  },
  "paths": {
    "/v1/images/generate": {
      "post": {
        "summary": "生成图像",
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/GenReq" } } }
        },
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "data": { "type": "array", "items": { "type": "object", "properties": { "image_url": { "type": "string" } } } }
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`, mockUpstream.URL)

	// 1a. Unauthenticated -> 401
	rUnauthDep, _ := doReq(nil, http.MethodPost, "/api/v1/yingce/plugins/deploy-from-doc", "", nil, map[string]any{
		"docText": openAPIDoc,
		"dryRun":  true,
	})
	if rUnauthDep.StatusCode != http.StatusUnauthorized {
		t.Fatalf("M22 expected 401 for unauthenticated deploy-from-doc, got %d", rUnauthDep.StatusCode)
	}

	// 1b. Non-admin member: dryRun=true allowed (200), but dryRun=false / system scope / allowLocalEndpoint blocked (403)
	rMemDry, memDryRaw := doReq(nil, http.MethodPost, "/api/v1/yingce/plugins/deploy-from-doc", memberTok, nil, map[string]any{
		"docText": openAPIDoc,
		"dryRun":  true,
	})
	if rMemDry.StatusCode != http.StatusOK || !strings.Contains(string(memDryRaw), `"deployed":false`) {
		t.Fatalf("M22 expected 200 dryRun preview for member, got status=%d body=%s", rMemDry.StatusCode, string(memDryRaw))
	}
	rMemWrite, _ := doReq(nil, http.MethodPost, "/api/v1/yingce/plugins/deploy-from-doc", memberTok, nil, map[string]any{
		"docText": openAPIDoc,
		"dryRun":  false,
	})
	if rMemWrite.StatusCode != http.StatusForbidden {
		t.Fatalf("M22 expected 403 when non-admin writes server plugin dir, got %d", rMemWrite.StatusCode)
	}
	rMemLocal, _ := doReq(nil, http.MethodPost, "/api/v1/yingce/plugins/deploy-from-doc", memberTok, nil, map[string]any{
		"docText":            openAPIDoc,
		"dryRun":             true,
		"allowLocalEndpoint": true,
	})
	if rMemLocal.StatusCode != http.StatusForbidden {
		t.Fatalf("M22 expected 403 when non-admin sets allowLocalEndpoint=true in server mode, got %d", rMemLocal.StatusCode)
	}

	// 1c. SSRF protection on remote docUrl (cloud metadata IP blocked)
	rSSRF, ssrfRaw := doReq(nil, http.MethodPost, "/api/v1/yingce/plugins/deploy-from-doc", adminTok, nil, map[string]any{
		"docUrl": "http://169.254.169.254/latest/meta-data/",
		"dryRun": true,
	})
	if rSSRF.StatusCode == http.StatusOK {
		t.Fatalf("M22 expected SSRF docUrl to be rejected, got 200 body=%s", string(ssrfRaw))
	}

	// 1d. Admin OpenAPI 3.0 hot deploy + channel save + live probe -> immediately visible in GET /api/v1/yingce/plugins
	rOpenAPI, openAPIRaw := doReq(nil, http.MethodPost, "/api/v1/yingce/plugins/deploy-from-doc", adminTok, nil, map[string]any{
		"docText":            openAPIDoc,
		"pluginId":           "m26-nebula-openapi",
		"pluginName":         "M26 星云生图",
		"capability":         "auto",
		"apiKey":             "sk-m26-nebula-secret-key",
		"channelScope":       "system",
		"allowLocalEndpoint": true,
		"dryRun":             false,
	})
	if rOpenAPI.StatusCode != http.StatusOK {
		t.Fatalf("M22 OpenAPI hot deploy failed: status=%d body=%s", rOpenAPI.StatusCode, string(openAPIRaw))
	}
	var openAPIRes struct {
		OK             bool   `json:"ok"`
		ParserMode     string `json:"parserMode"`
		PluginID       string `json:"pluginId"`
		Deployed       bool   `json:"deployed"`
		SavedChannelID string `json:"savedChannelId"`
		ExtractedSpec  struct {
			Capability string `json:"capability"`
			CreatePath string `json:"createPath"`
		} `json:"extractedSpec"`
		ProbeResult *struct {
			Connected bool `json:"connected"`
		} `json:"probeResult"`
	}
	if err := json.Unmarshal(openAPIRaw, &openAPIRes); err != nil {
		t.Fatalf("decode OpenAPI deploy result: %v", err)
	}
	if !openAPIRes.OK || !openAPIRes.Deployed || openAPIRes.PluginID != "m26-nebula-openapi" ||
		openAPIRes.ParserMode != "deterministic" || openAPIRes.ExtractedSpec.Capability != "image" ||
		openAPIRes.SavedChannelID == "" || openAPIRes.ProbeResult == nil || !openAPIRes.ProbeResult.Connected {
		t.Fatalf("unexpected M22 OpenAPI deploy result: %+v raw=%s", openAPIRes, string(openAPIRaw))
	}

	// 1e. Admin User AI Mock hot deploy (Engine A: user_ai)
	mockUserAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		specJSON := `{
			"name": "M26 AI Video Synth",
			"capability": "video",
			"baseUrl": "https://api.m26-video.example.com",
			"createMethod": "POST",
			"createPath": "/v2/videos/generations",
			"pollMethod": "GET",
			"pollPath": "/v2/videos/generations/{{taskId}}",
			"authType": "bearer",
			"models": ["m26-video-pro"],
			"parameters": [
				{"name": "model", "type": "string", "required": true, "defaultValue": "m26-video-pro", "mappedFrom": "model"},
				{"name": "prompt", "type": "string", "required": true, "mappedFrom": "prompt"},
				{"name": "duration", "type": "integer", "required": false, "defaultValue": 5, "mappedFrom": "durationSec"}
			],
			"responseMapping": {
				"taskIdPaths": ["id", "data.task_id"],
				"statusPaths": ["status"],
				"videoUrlPaths": ["video_url", "output.url"]
			}
		}`
		respObj := map[string]any{
			"id": "chatcmpl-m26-mock",
			"choices": []map[string]any{
				{
					"index": 0,
					"message": map[string]any{
						"role":    "assistant",
						"content": "```json\n" + specJSON + "\n```",
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(respObj)
	}))
	defer mockUserAI.Close()

	rUserAI, userAIRaw := doReq(nil, http.MethodPost, "/api/v1/yingce/plugins/deploy-from-doc", adminTok, nil, map[string]any{
		"docText":            "# M26 Video API\nPOST https://api.m26-video.example.com/v2/videos/generations\nBearer token required.\nParams: model, prompt, duration.",
		"pluginId":           "m26-ai-video-plugin",
		"aiBaseUrl":          mockUserAI.URL,
		"aiApiKey":           "sk-user-ai-mock-key",
		"aiModel":            "gpt-4o-mini",
		"allowLocalEndpoint": true,
		"dryRun":             false,
	})
	if rUserAI.StatusCode != http.StatusOK {
		t.Fatalf("M22 User AI mock hot deploy failed: status=%d body=%s", rUserAI.StatusCode, string(userAIRaw))
	}
	var aiRes struct {
		OK            bool   `json:"ok"`
		ParserMode    string `json:"parserMode"`
		PluginID      string `json:"pluginId"`
		Deployed      bool   `json:"deployed"`
		ExtractedSpec struct {
			Capability string `json:"capability"`
			CreatePath string `json:"createPath"`
		} `json:"extractedSpec"`
	}
	if err := json.Unmarshal(userAIRaw, &aiRes); err != nil {
		t.Fatalf("decode User AI deploy result: %v", err)
	}
	if !aiRes.OK || !aiRes.Deployed || aiRes.ParserMode != "user_ai" ||
		aiRes.PluginID != "m26-ai-video-plugin" || aiRes.ExtractedSpec.Capability != "video" {
		t.Fatalf("unexpected M22 User AI deploy result: %+v raw=%s", aiRes, string(userAIRaw))
	}

	// Verify BOTH dynamically deployed plugins immediately appear in GET /api/v1/yingce/plugins without restart!
	rListPlug, listPlugRaw := doReq(nil, http.MethodGet, "/api/v1/yingce/plugins", adminTok, nil, nil)
	if rListPlug.StatusCode != http.StatusOK ||
		!strings.Contains(string(listPlugRaw), `"m26-nebula-openapi"`) ||
		!strings.Contains(string(listPlugRaw), `"m26-ai-video-plugin"`) {
		t.Fatalf("M22 expected both hot-deployed plugins in GET /api/v1/yingce/plugins, status=%d", rListPlug.StatusCode)
	}

	// =========================================================================
	// 2. M23: POST /api/v1/editing/subtitles/align (Pure Chinese zh_only single-track mode)
	// =========================================================================
	zhSRT := strings.Join([]string{
		"1",
		"00:00:00,000 --> 00:00:03,200",
		"今晚风雪交加，你以为躲在这里就能逃过一劫吗？",
		"",
		"2",
		"00:00:02,800 --> 00:00:05,400",
		"交出寒冰之冠，我还可以考虑饶你不死。",
		"",
		"3",
		"00:00:05,450 --> 00:00:05,600",
		"凭你也配！",
		"",
	}, "\n")

	rSub, subRaw := doReq(nil, http.MethodPost, "/api/v1/editing/subtitles/align", memberTok, nil, map[string]any{
		"subtitleMode":             "zh_only",
		"zhContent":                zhSRT,
		"stripTrailingPunctuation": true,
		"fixOverlapAndMinDuration": true,
		"enableAutoLineWrap":       true,
		"maxZhCharsPerLine":        16,
	})
	if rSub.StatusCode != http.StatusOK {
		t.Fatalf("M23 zh_only align failed: status=%d body=%s", rSub.StatusCode, string(subRaw))
	}
	var subRes struct {
		OK           bool   `json:"ok"`
		ResolvedMode string `json:"resolvedMode"`
		ZhSRT        string `json:"zhSrt"`
		EnSRT        string `json:"enSrt"`
		Items        []struct {
			StartMs   int64  `json:"startMs"`
			EndMs     int64  `json:"endMs"`
			ZhText    string `json:"zhText"`
			EnText    string `json:"enText"`
			MatchKind string `json:"matchKind"`
		} `json:"items"`
		Stats struct {
			OverlapFixedCount     int `json:"overlapFixedCount"`
			MinDurationFixedCount int `json:"minDurationFixedCount"`
			SplitLongLineCount    int `json:"splitLongLineCount"`
		} `json:"stats"`
		JianyingTracks struct {
			Tracks []struct {
				Type string `json:"type"`
			} `json:"tracks"`
			EnClips []any `json:"enClips"`
		} `json:"jianyingTracks"`
	}
	if err := json.Unmarshal(subRaw, &subRes); err != nil {
		t.Fatalf("decode M23 align response: %v", err)
	}
	if !subRes.OK || subRes.ResolvedMode != "zh_only" || len(subRes.Items) != 5 {
		t.Fatalf("unexpected M23 zh_only result: ok=%v mode=%q items=%d (expected 5 after 2 long-line splits) raw=%s", subRes.OK, subRes.ResolvedMode, len(subRes.Items), string(subRaw))
	}
	if subRes.Stats.SplitLongLineCount != 2 || subRes.Stats.OverlapFixedCount < 1 || subRes.Stats.MinDurationFixedCount < 1 {
		t.Fatalf("unexpected M23 zh_only stats: %+v", subRes.Stats)
	}
	if strings.TrimSpace(subRes.EnSRT) != "" || len(subRes.JianyingTracks.EnClips) != 0 {
		t.Fatalf("M23 zh_only must NOT emit English SRT or English clips: enSrt=%q enClips=%d", subRes.EnSRT, len(subRes.JianyingTracks.EnClips))
	}
	if len(subRes.JianyingTracks.Tracks) != 1 {
		t.Fatalf("M23 zh_only must export single Chinese Jianying track (len=1), got %d", len(subRes.JianyingTracks.Tracks))
	}
	for i, it := range subRes.Items {
		if it.EnText != "" || it.MatchKind != "monolingual_zh" {
			t.Fatalf("M23 item[%d] invalid for zh_only: %+v", i, it)
		}
		if i > 0 && it.StartMs < subRes.Items[i-1].EndMs {
			t.Fatalf("M23 overlap not fixed between item %d and %d: prevEnd=%d curStart=%d", i-1, i, subRes.Items[i-1].EndMs, it.StartMs)
		}
		if it.EndMs-it.StartMs < 300 {
			t.Fatalf("M23 min duration (<300ms) not fixed on item %d: %dms", i, it.EndMs-it.StartMs)
		}
	}
	// Trailing period stripped on split cue 4 ("我还可以考虑饶你不死") while ? and ! preserved on cue 2 & 5
	if strings.HasSuffix(subRes.Items[3].ZhText, "。") {
		t.Fatalf("M23 expected trailing '。' stripped, got %q", subRes.Items[3].ZhText)
	}
	if !strings.HasSuffix(subRes.Items[1].ZhText, "？") || !strings.HasSuffix(subRes.Items[4].ZhText, "！") {
		t.Fatalf("M23 expected '？' and '！' preserved, got cue1=%q cue4=%q", subRes.Items[1].ZhText, subRes.Items[4].ZhText)
	}

	// =========================================================================
	// 3. M25 Entitlement: Unauthenticated public-matrix + Admin rules/batch hot sync
	// =========================================================================
	rPub1, pub1Raw := doReq(nil, http.MethodGet, "/api/v1/entitlement/public-matrix", "", nil, nil)
	if rPub1.StatusCode != http.StatusOK {
		t.Fatalf("M25 unauthenticated GET /api/v1/entitlement/public-matrix failed: status=%d body=%s", rPub1.StatusCode, string(pub1Raw))
	}
	// Ensure zero sensitive/internal tokens leak in public-matrix
	pub1Str := string(pub1Raw)
	for _, forbidden := range []string{"antiCrackLevel", "desktopPolicy", "vaultAsset", "sessionToken"} {
		if strings.Contains(pub1Str, forbidden) {
			t.Fatalf("M25 security violation: public-matrix leaked %q", forbidden)
		}
	}

	// Admin endpoints strictly remain protected (401 unauth, 403 member)
	rAdmUnauth, _ := doReq(nil, http.MethodGet, "/api/v1/admin/entitlement/rules", "", nil, nil)
	if rAdmUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("M25 expected 401 on unauthenticated /api/v1/admin/entitlement/rules, got %d", rAdmUnauth.StatusCode)
	}
	rAdmMem, _ := doReq(nil, http.MethodPost, "/api/v1/admin/entitlement/rules/batch", memberTok, nil, map[string]any{
		"rules": []map[string]any{{"featureId": "cost-ledger", "unlockTier": "free_forever"}},
	})
	if rAdmMem.StatusCode != http.StatusForbidden {
		t.Fatalf("M25 expected 403 on member /api/v1/admin/entitlement/rules/batch, got %d", rAdmMem.StatusCode)
	}

	// Admin batch updates cost-ledger -> free_forever + standalone=true, desktop-pet -> paid_only + standalone=false
	rBatch, batchRaw := doReq(nil, http.MethodPost, "/api/v1/admin/entitlement/rules/batch", adminTok, nil, map[string]any{
		"rules": []map[string]any{
			{
				"featureId":              "cost-ledger",
				"unlockTier":             "free_forever",
				"standaloneDownloadable": true,
				"displayPriceNote":       "M26 限时免费独立版",
			},
			{
				"featureId":              "desktop-pet",
				"unlockTier":             "paid_only",
				"standaloneDownloadable": false,
			},
		},
	})
	if rBatch.StatusCode != http.StatusOK {
		t.Fatalf("M25 admin POST /api/v1/admin/entitlement/rules/batch failed: status=%d body=%s", rBatch.StatusCode, string(batchRaw))
	}

	// Unauthenticated guest immediately sees the updated pricing & standalone flags via public-matrix!
	rPub2, pub2Raw := doReq(nil, http.MethodGet, "/api/v1/entitlement/public-matrix", "", nil, nil)
	if rPub2.StatusCode != http.StatusOK {
		t.Fatalf("M25 public-matrix #2 failed: status=%d body=%s", rPub2.StatusCode, string(pub2Raw))
	}
	var pub2 struct {
		OK    bool `json:"ok"`
		Items []struct {
			FeatureID              string `json:"featureId"`
			UnlockTier             string `json:"unlockTier"`
			StandaloneDownloadable bool   `json:"standaloneDownloadable"`
			DisplayPriceNote       string `json:"displayPriceNote"`
		} `json:"items"`
	}
	if err := json.Unmarshal(pub2Raw, &pub2); err != nil {
		t.Fatalf("decode public-matrix #2: %v", err)
	}
	foundCost, foundPet := false, false
	for _, it := range pub2.Items {
		if it.FeatureID == "cost-ledger" {
			foundCost = true
			if it.UnlockTier != "free_forever" || !it.StandaloneDownloadable || it.DisplayPriceNote != "M26 限时免费独立版" {
				t.Fatalf("M25 cost-ledger did not hot-sync to public-matrix: %+v", it)
			}
		}
		if it.FeatureID == "desktop-pet" {
			foundPet = true
			if it.UnlockTier != "paid_only" || it.StandaloneDownloadable {
				t.Fatalf("M25 desktop-pet did not hot-sync to public-matrix: %+v", it)
			}
		}
	}
	if !foundCost || !foundPet {
		t.Fatalf("M25 expected cost-ledger & desktop-pet in public-matrix, foundCost=%v foundPet=%v", foundCost, foundPet)
	}

	// =========================================================================
	// 4. M25 Anti-Bot Hardening: sliderX-only & legacy slider:<x> MUST be blocked 403
	// =========================================================================
	issueChallenge := func() string {
		rCh, chRaw := doReq(nil, http.MethodPost, "/api/v1/site/antibot/challenge", "", nil, map[string]any{"scene": "download"})
		if rCh.StatusCode != http.StatusOK {
			t.Fatalf("issue antibot challenge failed: %d %s", rCh.StatusCode, string(chRaw))
		}
		var out struct {
			Challenge struct {
				ChallengeID string `json:"challengeId"`
				ImageSVG    string `json:"imageSvg"`
			} `json:"challenge"`
		}
		if err := json.Unmarshal(chRaw, &out); err != nil || out.Challenge.ChallengeID == "" || !strings.Contains(out.Challenge.ImageSVG, "<svg") {
			t.Fatalf("invalid antibot challenge payload: %s", string(chRaw))
		}
		return out.Challenge.ChallengeID
	}

	ch1 := issueChallenge()
	rSliderOnly, sliderOnlyRaw := doReq(nil, http.MethodPost, "/api/v1/site/antibot/verify", "", nil, map[string]any{
		"challengeId": ch1,
		"scene":       "download",
		"sliderX":     128,
	})
	if rSliderOnly.StatusCode != http.StatusForbidden {
		t.Fatalf("M25 antibot expected 403 when only sliderX is provided (no arithmetic answer), got %d body=%s",
			rSliderOnly.StatusCode, string(sliderOnlyRaw))
	}

	ch2 := issueChallenge()
	rLegacySlider, legacySliderRaw := doReq(nil, http.MethodPost, "/api/v1/site/antibot/verify", "", nil, map[string]any{
		"challengeId": ch2,
		"scene":       "download",
		"answer":      "slider:128",
	})
	if rLegacySlider.StatusCode != http.StatusForbidden {
		t.Fatalf("M25 antibot expected 403 on legacy slider:<pos> bypass string, got %d body=%s",
			rLegacySlider.StatusCode, string(legacySliderRaw))
	}

	// =========================================================================
	// 5. M24 + M26 Official Golden Cat Website Hosted at /website -> /website/
	// =========================================================================
	rWebRedir, _ := doReq(noRedirectClient, http.MethodGet, "/website", "", nil, nil)
	if rWebRedir.StatusCode != http.StatusFound || rWebRedir.Header.Get("Location") != "/website/" ||
		rWebRedir.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("M26 GET /website expected 302 -> /website/ + nosniff, got status=%d loc=%q nosniff=%q",
			rWebRedir.StatusCode, rWebRedir.Header.Get("Location"), rWebRedir.Header.Get("X-Content-Type-Options"))
	}

	rWebHome, webHomeRaw := doReq(nil, http.MethodGet, "/website/", "", nil, nil)
	if rWebHome.StatusCode != http.StatusOK || rWebHome.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("M26 GET /website/ failed: status=%d nosniff=%q", rWebHome.StatusCode, rWebHome.Header.Get("X-Content-Type-Options"))
	}
	webHTML := string(webHomeRaw)
	if !strings.Contains(webHTML, "花花工具箱") {
		t.Fatalf("M26 GET /website/ HTML missing expected branding")
	}

	rWebJS, webJSRaw := doReq(nil, http.MethodGet, "/website/app.js", "", nil, nil)
	if rWebJS.StatusCode != http.StatusOK || rWebJS.Header.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(string(webJSRaw), "/api/v1/entitlement/public-matrix") {
		t.Fatalf("M26 GET /website/app.js missing public-matrix wiring (status=%d)", rWebJS.StatusCode)
	}
	rRules, _ := doReq(nil, http.MethodGet, "/api/v1/admin/entitlement/rules", adminTok, nil, nil)
	if rRules.StatusCode != http.StatusOK {
		t.Fatalf("M26 admin GET /api/v1/admin/entitlement/rules status=%d, want 200", rRules.StatusCode)
	}

	// Website path traversal MUST be rejected
	rWebTrav, _ := doReq(noRedirectClient, http.MethodGet, "/website/%2e%2e/workspace-web/index.html", "", nil, nil)
	if rWebTrav.StatusCode == http.StatusOK {
		t.Fatalf("M26 security violation: /website/ path traversal returned 200 OK!")
	}

	// =========================================================================
	// 6. M26 ws.ErrForbiddenOrigin Clean Single-Write 403 Check (/ws/collab, /ws/chat, /ws/piik)
	// =========================================================================
	for _, wsPath := range []string{"/ws/collab", "/ws/chat", "/ws/piik"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+wsPath, nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		req.Header.Set("Origin", "https://evil-attacker.example")
		app.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("M26 WS %s evil Origin expected 403 Forbidden, got %d body=%q", wsPath, rec.Code, rec.Body.String())
		}
		if strings.Count(rec.Body.String(), "forbidden websocket origin") != 1 {
			t.Fatalf("M26 WS %s wrote duplicate error body on ErrForbiddenOrigin: %q", wsPath, rec.Body.String())
		}
	}

	// =========================================================================
	// 7. UI Redline & Workspace-Web Feature Integration Guard
	// =========================================================================
	idxBytes, err := os.ReadFile(filepath.Join(webDir, "index.html"))
	if err != nil {
		t.Fatalf("read apps/workspace-web/index.html: %v", err)
	}
	idxText := string(idxBytes)
	if !strings.Contains(idxText, "<title>花花工具箱</title>") {
		t.Fatalf("apps/workspace-web/index.html missing canonical title 花花工具箱")
	}
	for _, forbidden := range []string{"m12_boot_cat.js", "m12_studio_ui.css", "v6.0.0", "花花的工具箱"} {
		if strings.Contains(idxText, forbidden) {
			t.Fatalf("UI REDLINE VIOLATION: apps/workspace-web/index.html must NOT include %q", forbidden)
		}
	}
	var bundleCorpus strings.Builder
	jsCandidates := []string{
		filepath.Join(webDir, "app.js"),
		filepath.Join(webDir, "m8.js"),
		filepath.Join(webDir, "m10_overseas.js"),
	}
	if chunkFiles, err := filepath.Glob(filepath.Join(webDir, "chunks", "*.js")); err == nil {
		jsCandidates = append(jsCandidates, chunkFiles...)
	}
	for _, jsPath := range jsCandidates {
		raw, err := os.ReadFile(jsPath)
		if err != nil {
			t.Fatalf("read %s: %v", jsPath, err)
		}
		bundleCorpus.Write(raw)
		bundleCorpus.WriteByte('\n')
	}
	// The consolidated editor loads its bilingual environment through tools/env.
	// Exercise both remaining legacy subtitle modes over HTTP, in addition to zh_only above.
	for _, mode := range []string{"en_only", "bilingual"} {
		req := map[string]any{"subtitleMode": mode, "enContent": "1\n00:00:00,000 --> 00:00:01,800\nHello\n"}
		if mode == "bilingual" {
			req["zhContent"] = "1\n00:00:00,000 --> 00:00:01,800\n你好\n"
		}
		resp, raw := doReq(nil, http.MethodPost, "/api/v1/editing/subtitles/align", memberTok, nil, req)
		var result struct {
			OK                         bool
			ResolvedMode, EnSRT, ZhSRT string
		}
		if resp.StatusCode != 200 || json.Unmarshal(raw, &result) != nil || !result.OK || result.ResolvedMode != mode || !strings.Contains(result.EnSRT, "Hello") || (mode == "bilingual") != strings.Contains(result.ZhSRT, "你好") {
			t.Fatalf("subtitle mode %s: status=%d result=%+v", mode, resp.StatusCode, result)
		}
	}
	wsBundleText := bundleCorpus.String()
	for _, required := range []string{
		"/api/v1/yingce/plugins/deploy-from-doc",
		"/api/v1/editing/tools/env",
		"huahua-edit",
		"bilingual",
	} {
		if !strings.Contains(wsBundleText, required) {
			t.Fatalf("apps/workspace-web JS bundle missing M26 wired token %q", required)
		}
	}
}
