package yingce

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestNormalizeEndpointURLAndDeduplication(t *testing.T) {
	cases := []struct {
		name       string
		baseURL    string
		relPath    string
		originPath bool
		want       string
	}{
		{
			name:    "auto insert /v1 for openai-chat-completions versionless path",
			baseURL: "https://api.openai.com",
			relPath: "/chat/completions",
			want:    "https://api.openai.com/v1/chat/completions",
		},
		{
			name:    "dedup /v1/v1 when baseURL ends with /v1",
			baseURL: "https://api.xxx.com/v1",
			relPath: "/v1/chat/completions",
			want:    "https://api.xxx.com/v1/chat/completions",
		},
		{
			name:    "dedup /v1/ trailing slash",
			baseURL: "https://api.xxx.com/v1/",
			relPath: "/v1/chat/completions",
			want:    "https://api.xxx.com/v1/chat/completions",
		},
		{
			name:    "collapse accidental /v1/v1 already inside baseURL",
			baseURL: "https://api.xxx.com/v1/v1/",
			relPath: "/v1/chat/completions",
			want:    "https://api.xxx.com/v1/chat/completions",
		},
		{
			name:    "pasted full endpoint URL exact match",
			baseURL: "https://api.xxx.com/v1/chat/completions",
			relPath: "/v1/chat/completions",
			want:    "https://api.xxx.com/v1/chat/completions",
		},
		{
			name:    "pasted full endpoint URL with versionless manifest path",
			baseURL: "https://api.xxx.com/v1/chat/completions",
			relPath: "/chat/completions",
			want:    "https://api.xxx.com/v1/chat/completions",
		},
		{
			name:    "dedup /api/v1/api/v1 for DashScope",
			baseURL: "https://dashscope.aliyuncs.com/api/v1",
			relPath: "/api/v1/services/aigc/video-generation/video-synthesis",
			want:    "https://dashscope.aliyuncs.com/api/v1/services/aigc/video-generation/video-synthesis",
		},
		{
			name:    "dedup /v2/v2 for Baidu Qianfan",
			baseURL: "https://qianfan.baidubce.com/v2/",
			relPath: "/v2/images/generations",
			want:    "https://qianfan.baidubce.com/v2/images/generations",
		},
		{
			name:    "explicit /v2 path overrides trailing /v1 in baseURL",
			baseURL: "https://relay.example.com/v1",
			relPath: "/v2/images/generations",
			want:    "https://relay.example.com/v2/images/generations",
		},
		{
			name:    "auto prepend https:// for bare domain",
			baseURL: "api.deepseek.com",
			relPath: "/v1/chat/completions",
			want:    "https://api.deepseek.com/v1/chat/completions",
		},
		{
			name:    "strip invisible copy-paste zero-width chars and newlines",
			baseURL: " \u200B\uFEFFhttps://api.deepseek.com/v1/\r\n\t ",
			relPath: "/v1/chat/completions",
			want:    "https://api.deepseek.com/v1/chat/completions",
		},
		{
			name:    "auto prepend http:// for bare localhost Ollama",
			baseURL: "127.0.0.1:11434",
			relPath: "/v1/chat/completions",
			want:    "http://127.0.0.1:11434/v1/chat/completions",
		},
		{
			name:       "originPath strips pure /v1",
			baseURL:    "https://api.a6api.com/v1",
			relPath:    "/v1/videos",
			originPath: true,
			want:       "https://api.a6api.com/v1/videos",
		},
		{
			name:       "originPath preserves reverse proxy sub-prefix",
			baseURL:    "https://proxy.corp.com/a6/v1",
			relPath:    "/v1/videos",
			originPath: true,
			want:       "https://proxy.corp.com/a6/v1/videos",
		},
		{
			name:    "preserve custom non-v1 route without injecting /v1",
			baseURL: "https://queue.fal.run",
			relPath: "/fal-ai/flux",
			want:    "https://queue.fal.run/fal-ai/flux",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeEndpointURL(tc.baseURL, tc.relPath, tc.originPath)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAPIKeyCleaningAndMultiProtocolAuthHeaders(t *testing.T) {
	if got := CleanAPIKey(" \u200B Bearer   bearer sk-live-abc123\r\n "); got != "sk-live-abc123" {
		t.Fatalf("CleanAPIKey failed: got %q", got)
	}

	// 1. Bearer with accidental repeated "Bearer " prefix
	req1, _ := http.NewRequest(http.MethodPost, "https://api.openai.com/v1/chat/completions", nil)
	if err := ApplyProviderAuth(req1, &ManifestProvider{Auth: ManifestAuth{Type: "bearer", Field: "apiKey"}}, map[string]string{
		"apiKey": "Bearer Bearer sk-openai-999\n",
	}); err != nil {
		t.Fatalf("bearer auth: %v", err)
	}
	if got := req1.Header.Get("Authorization"); got != "Bearer sk-openai-999" {
		t.Fatalf("expected clean Bearer header, got %q", got)
	}

	// 2. Anthropic Claude x-api-key + anthropic-version
	req2, _ := http.NewRequest(http.MethodPost, "https://api.anthropic.com/v1/messages", nil)
	if err := ApplyProviderAuth(req2, &ManifestProvider{Auth: ManifestAuth{Type: "anthropic", Field: "apiKey"}}, map[string]string{
		"apiKey": "Bearer sk-ant-12345",
	}); err != nil {
		t.Fatalf("anthropic auth: %v", err)
	}
	if req2.Header.Get("x-api-key") != "sk-ant-12345" || req2.Header.Get("anthropic-version") != "2023-06-01" {
		t.Fatalf("anthropic headers mismatch: key=%q ver=%q", req2.Header.Get("x-api-key"), req2.Header.Get("anthropic-version"))
	}

	// 3. Google Gemini x-goog-api-key
	req3, _ := http.NewRequest(http.MethodPost, "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash:generateContent", nil)
	if err := ApplyProviderAuth(req3, &ManifestProvider{Auth: ManifestAuth{Type: "google-api-key", Field: "apiKey"}}, map[string]string{
		"apiKey": "AIzaSy-test-key",
	}); err != nil {
		t.Fatalf("gemini auth: %v", err)
	}
	if req3.Header.Get("x-goog-api-key") != "AIzaSy-test-key" {
		t.Fatalf("expected x-goog-api-key, got %q", req3.Header.Get("x-goog-api-key"))
	}

	// 4. Query param auth
	req4, _ := http.NewRequest(http.MethodPost, "https://generativelanguage.googleapis.com/v1beta/models/gemini:generateContent", nil)
	if err := ApplyProviderAuth(req4, &ManifestProvider{Auth: ManifestAuth{Type: "query", Query: "key", Field: "apiKey"}}, map[string]string{
		"apiKey": "AIzaSy-qkey",
	}); err != nil {
		t.Fatalf("query auth: %v", err)
	}
	if req4.URL.Query().Get("key") != "AIzaSy-qkey" {
		t.Fatalf("expected query key, got %q", req4.URL.RawQuery)
	}

	// 5. Real Volcengine V4 HMAC-SHA256 signing when both apiKey & secretKey provided
	req5, _ := http.NewRequest(http.MethodPost, "https://visual.volcengineapi.com/?Action=CVProcess", strings.NewReader(`{"req_key":"jimeng"}`))
	if err := ApplyProviderAuth(req5, &ManifestProvider{Auth: ManifestAuth{Type: "volcengine-v4", Service: "cv", Region: "cn-north-1", Field: "apiKey", SecretField: "secretKey"}}, map[string]string{
		"apiKey":    "AKLT_test_ak",
		"secretKey": "SK_test_secret",
	}); err != nil {
		t.Fatalf("volcengine-v4 sign: %v", err)
	}
	if !strings.HasPrefix(req5.Header.Get("Authorization"), "HMAC-SHA256 Credential=AKLT_test_ak/") || req5.Header.Get("X-Date") == "" || req5.Header.Get("X-Content-Sha256") == "" {
		t.Fatalf("invalid volcengine-v4 headers: auth=%q x-date=%q", req5.Header.Get("Authorization"), req5.Header.Get("X-Date"))
	}

	// 6. Real AWS SigV4 & Tencent TC3 signing
	req6, _ := http.NewRequest(http.MethodPost, "https://bedrock-runtime.us-west-2.amazonaws.com/model/claude/converse", strings.NewReader(`{}`))
	if err := ApplyProviderAuth(req6, &ManifestProvider{Auth: ManifestAuth{Type: "aws-sigv4", Service: "bedrock"}}, map[string]string{
		"apiKey": "AKIA_TEST", "secretKey": "AWS_SECRET",
	}); err != nil || !strings.HasPrefix(req6.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIA_TEST/") {
		t.Fatalf("aws-sigv4 failed: err=%v auth=%q", err, req6.Header.Get("Authorization"))
	}

	req7, _ := http.NewRequest(http.MethodPost, "https://hunyuan.tencentcloudapi.com/", strings.NewReader(`{}`))
	if err := ApplyProviderAuth(req7, &ManifestProvider{Auth: ManifestAuth{Type: "tc3", Service: "hunyuan", Region: "ap-guangzhou"}}, map[string]string{
		"apiKey": "AKID_TC", "secretKey": "TC_SECRET",
	}); err != nil || !strings.HasPrefix(req7.Header.Get("Authorization"), "TC3-HMAC-SHA256 Credential=AKID_TC/") {
		t.Fatalf("tc3 failed: err=%v auth=%q", err, req7.Header.Get("Authorization"))
	}
}

func TestSSRFBoundaryAndLocalEndpointToggle(t *testing.T) {
	if err := ValidateEndpointURL("https://relay.newapi.example.com/v1", false); err != nil {
		t.Fatalf("public relay must be allowed: %v", err)
	}
	if err := ValidateEndpointURL("http://169.254.169.254/latest/meta-data", true); err == nil {
		t.Fatalf("cloud metadata IP must ALWAYS be blocked even with allowLocal=true")
	}
	if err := ValidateEndpointURL("file:///etc/passwd", true); err == nil {
		t.Fatalf("file:// scheme must be blocked")
	}
	if err := ValidateEndpointURL("http://127.0.0.1:11434/v1", false); err == nil {
		t.Fatalf("loopback must be blocked when allowLocal=false")
	}
	if err := ValidateEndpointURL("http://127.0.0.1:11434/v1", true); err != nil {
		t.Fatalf("loopback must be allowed when allowLocal=true: %v", err)
	}
}

func TestMultiVendorResponseFormatsAndNewExpressionOperators(t *testing.T) {
	builtinPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))
	reg, err := NewRegistry(RegistryOptions{BuiltinDir: builtinPath, DisableAutoScan: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	// 1. Anthropic multi-block content array MUST join cleanly without Go slice brackets!
	claudeDesc, ok := reg.FindProvider("claude-api")
	if !ok {
		t.Fatalf("missing claude-api provider")
	}
	claudeBody := `{"id":"msg_1","type":"message","content":[{"type":"thinking","thinking":"先构思镜头"},{"type":"text","text":"第一镜：风雪破庙。"},{"type":"text","text":"第二镜：拔剑特写。"}]}`
	parsedClaude, err := ParseUpstreamResponse(&claudeDesc.Provider, 200, []byte(claudeBody), "application/json", "")
	if err != nil {
		t.Fatalf("parse anthropic: %v", err)
	}
	if parsedClaude.Text != "第一镜：风雪破庙。第二镜：拔剑特写。" {
		t.Fatalf("anthropic text join bug! got %q", parsedClaude.Text)
	}

	// 2. Non-standard relay text format (output.text) with nil provider
	dashText, err := ParseUpstreamResponse(nil, 200, []byte(`{"output":{"text":"通义百炼文本回复"}}`), "application/json", "")
	if err != nil || dashText.Text != "通义百炼文本回复" {
		t.Fatalf("expected output.text extraction, got res=%+v err=%v", dashText, err)
	}

	// 3. Forced SSE stream fallback on OpenAI-compatible relay
	sseRaw := "data: {\"choices\":[{\"delta\":{\"content\":\"分镜\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"完成\"}}]}\n\ndata: [DONE]\n"
	parsedSSE, err := ParseUpstreamResponse(nil, 200, []byte(sseRaw), "text/event-stream", "")
	if err != nil || parsedSSE.Text != "分镜完成" {
		t.Fatalf("expected SSE delta assembly, got res=%+v err=%v", parsedSSE, err)
	}

	// 4. Non-standard image array & task_id fallback
	parsedImg, err := ParseUpstreamResponse(nil, 200, []byte(`{"images":[{"url":"https://cdn.example.com/a.png"}],"data":{"task_id":"relay_task_88"}}`), "application/json", "")
	if err != nil || len(parsedImg.MediaURLs) != 1 || parsedImg.MediaURLs[0] != "https://cdn.example.com/a.png" || parsedImg.TaskID != "relay_task_88" {
		t.Fatalf("unexpected fallback media/taskId parse: %+v err=%v", parsedImg, err)
	}

	// 5. Missing expression operators used across 105+ manifests ($split, $at, $add, $multiply, $divide, $ceilStep, $dataMime, $dataPayload)
	env := map[string]any{
		"aspect":  "16:9",
		"dataUrl": "data:image/webp;base64,QUJD",
	}
	if v, err := evaluateExpr(map[string]any{"$at": []any{map[string]any{"$split": []any{map[string]any{"$ref": "aspect"}, ":"}}, 1}}, env); err != nil || exprString(v) != "9" {
		t.Fatalf("$split/$at failed: v=%v err=%v", v, err)
	}
	if v, err := evaluateExpr(map[string]any{"$ceilStep": []any{map[string]any{"$divide": []any{map[string]any{"$multiply": []any{10, 3}}, 4}}, 8}}, env); err != nil || exprString(v) != "8" {
		t.Fatalf("$multiply/$divide/$ceilStep failed: v=%v err=%v", v, err)
	}
	if v, err := evaluateExpr(map[string]any{"$add": []any{2, 3, 5}}, env); err != nil || exprString(v) != "10" {
		t.Fatalf("$add failed: v=%v err=%v", v, err)
	}
	if v, _ := evaluateExpr(map[string]any{"$dataMime": map[string]any{"$ref": "dataUrl"}}, env); exprString(v) != "image/webp" {
		t.Fatalf("$dataMime failed: got %v", v)
	}
	if v, _ := evaluateExpr(map[string]any{"$dataPayload": map[string]any{"$ref": "dataUrl"}}, env); exprString(v) != "QUJD" {
		t.Fatalf("$dataPayload failed: got %v", v)
	}
}

func TestProbeChannelEndToEndWithHTTPTestServer(t *testing.T) {
	dataDir := t.TempDir()
	builtinPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))
	reg, err := NewRegistry(RegistryOptions{BuiltinDir: builtinPath, DisableAutoScan: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	chStore, err := NewChannelStore(dataDir, reg)
	if err != nil {
		t.Fatalf("NewChannelStore: %v", err)
	}

	// Mock multi-behavior upstream server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		// Case 1: Standard OpenAI / NewAPI /v1/models discovery
		case r.Method == http.MethodGet && r.URL.Path == "/relay-ok/v1/models":
			if r.Header.Get("Authorization") != "Bearer sk-valid-relay" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":"invalid_api_key","message":"Incorrect API key provided"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"deepseek-chat"},{"id":"doubao-seedance-2.0"}]}`))

		// Case 2: Relay that returns 404 on /v1/models -> must fall back to minimal POST /v1/chat/completions
		case r.Method == http.MethodGet && r.URL.Path == "/no-models/v1/models":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"models endpoint disabled"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/no-models/v1/chat/completions":
			if r.Header.Get("Authorization") != "Bearer sk-fallback-ok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))

		// Case 3: Anthropic protocol probe (404 on /v1/models -> fallback POST /v1/messages with x-api-key + anthropic-version)
		case r.Method == http.MethodGet && r.URL.Path == "/claude/v1/models":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/claude/v1/messages":
			if r.Header.Get("x-api-key") != "sk-ant-valid" || r.Header.Get("anthropic-version") != "2023-06-01" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"type":"authentication_error","message":"missing x-api-key or anthropic-version"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"msg_probe","content":[{"type":"text","text":"ok"}]}`))

		// Case 4: Gemini /v1beta/models discovery with x-goog-api-key
		case r.Method == http.MethodGet && r.URL.Path == "/gemini/v1beta/models":
			if r.Header.Get("x-goog-api-key") != "AIza-ok" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"message":"API key not valid"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-pro"},{"name":"models/gemini-2.0-flash"}]}`))

		// Case 5: Quota exceeded 429
		case r.URL.Path == "/quota/v1/models":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"insufficient_quota","message":"You exceeded your current quota, 余额不足"}}`))

		// Case 6: Upstream 502 error
		case r.URL.Path == "/err500/v1/models":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream cluster unavailable"}}`))

		// Case 7: HTML homepage 200 (must NOT report false-positive connected!)
		case strings.HasPrefix(r.URL.Path, "/html-home"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Welcome to Relay Portal</title></head><body>Login</body></html>`))

		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"route not found"}}`))
		}
	}))
	defer srv.Close()
	chStore.SetHTTPClient(srv.Client())

	// A. Successful discovery even when user pasted full /v1/chat/completions AND repeated "Bearer Bearer " key!
	resOK := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "newapi-chat",
		BaseURL:    srv.URL + "/relay-ok/v1/chat/completions",
		APIKey:     "Bearer Bearer sk-valid-relay\n",
		Model:      "deepseek-chat",
	})
	if !resOK.Connected || resOK.ProbeMethod != "models_list" || len(resOK.DiscoveredModels) != 3 {
		t.Fatalf("expected successful models_list probe, got %+v", resOK)
	}
	if resOK.ModelMatched == nil || !*resOK.ModelMatched {
		t.Fatalf("expected modelMatched=true for deepseek-chat, got %+v", resOK)
	}

	// B. 401 Auth diagnostic
	res401 := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "newapi-chat",
		BaseURL:    srv.URL + "/relay-ok/v1",
		APIKey:     "sk-wrong-key",
	})
	if res401.Connected || res401.HTTPStatus != 401 || res401.Diagnostic.Stage != "auth" || res401.Diagnostic.ActionableHint == "" {
		t.Fatalf("expected 401 auth diagnostic, got %+v", res401)
	}

	// C. Fallback to 1-token minimal_chat when /v1/models returns 404
	resFallback := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "chat-completion",
		BaseURL:    srv.URL + "/no-models",
		APIKey:     "sk-fallback-ok",
		Model:      "gpt-4o-mini",
	})
	if !resFallback.Connected || resFallback.ProbeMethod != "minimal_chat" {
		t.Fatalf("expected minimal_chat fallback success, got %+v", resFallback)
	}

	// D. Anthropic protocol probe
	resClaude := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "claude-api",
		BaseURL:    srv.URL + "/claude",
		APIKey:     "sk-ant-valid",
	})
	if !resClaude.Connected || resClaude.Protocol != "anthropic" {
		t.Fatalf("expected anthropic probe success, got %+v", resClaude)
	}

	// E. Gemini protocol probe
	resGemini := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "gemini-generate-content",
		BaseURL:    srv.URL + "/gemini",
		APIKey:     "AIza-ok",
		Model:      "gemini-2.5-pro",
	})
	if !resGemini.Connected || resGemini.Protocol != "gemini" || len(resGemini.DiscoveredModels) != 2 || resGemini.ModelMatched == nil || !*resGemini.ModelMatched {
		t.Fatalf("expected gemini probe discovery success, got %+v", resGemini)
	}

	// F. 404 endpoint diagnostic
	res404 := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "newapi-chat",
		BaseURL:    srv.URL + "/does-not-exist",
		APIKey:     "sk-valid",
	})
	if res404.Connected || res404.HTTPStatus != 404 || res404.Diagnostic.Stage != "endpoint_404" {
		t.Fatalf("expected 404 endpoint_404 diagnostic, got %+v", res404)
	}

	// G. 429 Quota diagnostic
	resQuota := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "newapi-chat",
		BaseURL:    srv.URL + "/quota",
		APIKey:     "sk-valid",
	})
	if resQuota.Connected || resQuota.Diagnostic.Stage != "quota" {
		t.Fatalf("expected quota diagnostic, got %+v", resQuota)
	}

	// H. 502 upstream_5xx diagnostic
	res500 := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "newapi-chat",
		BaseURL:    srv.URL + "/err500",
		APIKey:     "sk-valid",
	})
	if res500.Connected || res500.Diagnostic.Stage != "upstream_5xx" {
		t.Fatalf("expected upstream_5xx diagnostic, got %+v", res500)
	}

	// I. 200 HTML portal page must NOT report connected
	resHTML := ProbeChannel(context.Background(), srv.Client(), reg, ProbeChannelRequest{
		ProviderID: "newapi-chat",
		BaseURL:    srv.URL + "/html-home",
		APIKey:     "sk-valid",
	})
	if resHTML.Connected || resHTML.Diagnostic.Stage != "parse" {
		t.Fatalf("expected parse failure on 200 HTML portal page, got %+v", resHTML)
	}

	// J. Stored encrypted channel probe + Official-API-Only RBAC guard + anti-exfiltration when changing BaseURL
	if _, byokErr := chStore.SaveChannel("alice", false, SaveChannelInput{
		Scope:         ScopeUser,
		Name:          "Alice Illegal BYOK",
		ProviderID:    "newapi-chat",
		BaseURL:       srv.URL + "/relay-ok/v1",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "Bearer sk-valid-relay"},
	}); !errors.Is(byokErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden for non-admin BYOK channel creation, got %v", byokErr)
	}
	savedCh, err := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "Official Relay",
		ProviderID:    "newapi-chat",
		BaseURL:       srv.URL + "/relay-ok/v1",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "Bearer sk-valid-relay"},
	})
	if err != nil {
		t.Fatalf("SaveChannel admin: %v", err)
	}
	storedProbe := chStore.ProbeChannel(context.Background(), "admin_1", true, ProbeChannelRequest{ChannelID: savedCh.ID})
	if !storedProbe.Connected || len(storedProbe.DiscoveredModels) != 3 {
		t.Fatalf("stored channel probe failed: %+v", storedProbe)
	}
	// Non-admin must be blocked from probing stored channels
	forbiddenProbe := chStore.ProbeChannel(context.Background(), "mallory", false, ProbeChannelRequest{ChannelID: savedCh.ID})
	if forbiddenProbe.Connected || forbiddenProbe.Diagnostic.Stage != "auth" {
		t.Fatalf("expected auth rejection for non-admin probing channel, got %+v", forbiddenProbe)
	}
	// Changing BaseURL during probe must NOT leak stored secret to attacker URL!
	var leakedAuth string
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakedAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer evilSrv.Close()
	_ = chStore.ProbeChannel(context.Background(), "admin_1", true, ProbeChannelRequest{
		ChannelID: savedCh.ID,
		BaseURL:   evilSrv.URL,
	})
	if strings.Contains(leakedAuth, "sk-valid-relay") {
		t.Fatalf("SECURITY VIOLATION: stored secret leaked to overridden probe BaseURL! got %q", leakedAuth)
	}
}

func TestFrontendBackendAliasesChannelProtocolPriorityAndDiagnostics(t *testing.T) {
	dataDir := t.TempDir()
	builtinPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))
	reg, _ := NewRegistry(RegistryOptions{BuiltinDir: builtinPath, DisableAutoScan: true})
	chStore, _ := NewChannelStore(dataDir, reg)
	memEngine, _ := membership.NewEngine(dataDir)

	var seenPath, seenAuth, seenModel, seenAnthropicKey, seenAnthropicVer string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenAuth = r.Header.Get("Authorization")
		seenAnthropicKey = r.Header.Get("x-api-key")
		seenAnthropicVer = r.Header.Get("anthropic-version")

		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenModel, _ = body["model"].(string)

		if r.URL.Path == "/openai-relay/v1/chat/completions" {
			if seenAuth != "Bearer sk-relay-clean" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"bad bearer token"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"剧本拆解完成：第一场风雪破庙"}}]}`))
			return
		}
		if r.URL.Path == "/claude-official/v1/messages" {
			if seenAnthropicKey != "sk-ant-999" || seenAnthropicVer != "2023-06-01" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"type":"authentication_error","message":"bad claude key"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"msg_1","content":[{"type":"text","text":"Claude 对白精修稿"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer upstream.Close()

	// 1. Test SaveChannelInput JSON aliases (protocol, endpoint, top-level apiKey with repeated Bearer, omitted enabled -> defaults true)
	var saveIn SaveChannelInput
	rawSaveJSON := `{
		"scope": "system",
		"name": "官方中转站",
		"protocol": "newapi-chat",
		"endpoint": "` + upstream.URL + `/openai-relay/v1/",
		"model": "gpt-4o-mini",
		"apiKey": "Bearer Bearer sk-relay-clean\r\n"
	}`
	if err := json.Unmarshal([]byte(rawSaveJSON), &saveIn); err != nil {
		t.Fatalf("unmarshal SaveChannelInput aliases: %v", err)
	}
	if _, nonAdminErr := chStore.SaveChannel("creator_1", false, saveIn); !errors.Is(nonAdminErr, ErrChannelForbidden) {
		t.Fatalf("expected non-admin SaveChannel to fail with ErrChannelForbidden, got %v", nonAdminErr)
	}
	relayCh, err := chStore.SaveChannel("admin_1", true, saveIn)
	if err != nil {
		t.Fatalf("SaveChannel with aliases failed: %v", err)
	}
	if !relayCh.Enabled || relayCh.ProviderID != "newapi-chat" {
		t.Fatalf("expected enabled=true & providerId=newapi-chat, got %+v", relayCh)
	}

	tm, _ := NewTaskManager(dataDir, reg, chStore, memEngine, upstream.Client())
	tm.PollDelay = 10 * time.Millisecond
	memEngine.EnsureUserAccount("creator_1", "编剧小花")

	// 2. Test SubmitTaskInput JSON aliases (model, selectedChannelId, nodeKind, input.prompt, firstFrameUrl)
	// AND critical routing fix: selecting a NewAPI relay channel while picking a Claude model name
	// MUST still speak NewAPI OpenAI /v1/chat/completions + Bearer instead of mistakenly hitting Anthropic /v1/messages!
	var submitIn SubmitTaskInput
	rawTaskJSON := `{
		"userId": "creator_1",
		"nodeKind": "script",
		"model": "claude-sonnet-4-20250514",
		"selectedChannelId": "` + relayCh.ID + `",
		"durationSec": 6,
		"input": {
			"prompt": "帮我扩写破庙拔剑冲突桥段"
		},
		"firstFrameUrl": "https://cdn.example.com/frame1.png"
	}`
	if err := json.Unmarshal([]byte(rawTaskJSON), &submitIn); err != nil {
		t.Fatalf("unmarshal SubmitTaskInput aliases: %v", err)
	}
	if submitIn.SelectedModel != "claude-sonnet-4-20250514" || submitIn.ChannelID != relayCh.ID || submitIn.Duration != 6 || len(submitIn.Images) != 1 || submitIn.Images[0].Role != "first_frame" {
		t.Fatalf("SubmitTaskInput alias mapping failed: %+v", submitIn)
	}

	doneTask, err := tm.Submit(context.Background(), submitIn)
	if err != nil {
		t.Fatalf("Submit to relay channel failed: %v (path=%s auth=%s)", err, seenPath, seenAuth)
	}
	if seenPath != "/openai-relay/v1/chat/completions" || seenModel != "claude-sonnet-4-20250514" {
		t.Fatalf("expected relay path & requested model, got path=%q model=%q", seenPath, seenModel)
	}
	if doneTask.ProducedModel != "claude-sonnet-4-20250514" || doneTask.OutputModel != "claude-sonnet-4-20250514" ||
		doneTask.OutputText != "剧本拆解完成：第一场风雪破庙" || doneTask.ResultURL == "" || len(doneTask.Outputs) == 0 ||
		doneTask.Diagnostic == nil || doneTask.Diagnostic.Stage != "ok" {
		t.Fatalf("unexpected task output fields: %+v", doneTask)
	}

	// 3. Test Canonical Provider matching for Claude official channel (RecommendedModels uses claude-api, plugin ID is anthropic-messages)
	_, err = chStore.SaveChannel("admin_1", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "官方 Claude",
		ProviderID:    "anthropic-messages", // plugin ID alias -> canonicalizes to claude-api!
		BaseURL:       upstream.URL + "/claude-official",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-ant-999"},
	})
	if err != nil {
		t.Fatalf("SaveChannel claude: %v", err)
	}
	claudeTask, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        "creator_1",
		NodeKind:      "script",
		Prompt:        "润色女主冷冽台词",
		SelectedModel: "claude-sonnet-4-20250514", // No explicit ChannelID -> must auto-route to official claude-api channel!
	})
	if err != nil {
		t.Fatalf("auto-routed Claude task failed: %v", err)
	}
	if claudeTask.TextContent != "Claude 对白精修稿" || seenAnthropicKey != "sk-ant-999" || seenAnthropicVer != "2023-06-01" {
		t.Fatalf("Claude auto-routing or headers failed: text=%q key=%q ver=%q", claudeTask.TextContent, seenAnthropicKey, seenAnthropicVer)
	}

	// 4. Test 401 failure returns structured ConnectionDiagnostic & keeps producedModel/outputModel empty
	badCh, _ := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "错误密钥中转",
		ProviderID:    "newapi-chat",
		BaseURL:       upstream.URL + "/openai-relay",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-invalid-expired"},
	})
	badTask, badErr := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        "creator_1",
		NodeKind:      "script",
		Prompt:        "测试401诊断",
		SelectedModel: "gpt-4o-mini",
		ChannelID:     badCh.ID,
	})
	if badErr == nil || badTask == nil {
		t.Fatalf("expected error on 401")
	}
	if badTask.ProducedModel != "" || badTask.OutputModel != "" {
		t.Fatalf("failed task must NOT write producedModel/outputModel: %+v", badTask)
	}
	if badTask.Diagnostic == nil || badTask.Diagnostic.Stage != "auth" || badTask.Diagnostic.HTTPStatus != 401 {
		t.Fatalf("expected structured 401 auth diagnostic on failed task, got %+v", badTask.Diagnostic)
	}
}
