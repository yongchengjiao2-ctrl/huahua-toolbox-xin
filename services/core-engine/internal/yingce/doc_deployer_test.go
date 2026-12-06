package yingce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestDeployPluginFromOpenAPI3AndHotReload(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := NewRegistry(RegistryOptions{DisableAutoScan: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	openAPIDoc := `{
  "openapi": "3.0.3",
  "info": {
    "title": "Nebula Art Image API",
    "description": "高质量动漫与电影概念图生成接口",
    "version": "1.2.0"
  },
  "servers": [
    { "url": "https://api.nebula-art.example.com" }
  ],
  "components": {
    "securitySchemes": {
      "BearerAuth": {
        "type": "http",
        "scheme": "bearer"
      }
    },
    "schemas": {
      "CreateImageReq": {
        "type": "object",
        "required": ["model", "prompt"],
        "properties": {
          "model": {
            "type": "string",
            "enum": ["nebula-xl-v2", "nebula-turbo"],
            "default": "nebula-xl-v2",
            "description": "图像生成模型 ID"
          },
          "prompt": {
            "type": "string",
            "description": "正向画面描述提示词"
          },
          "aspect_ratio": {
            "type": "string",
            "default": "16:9",
            "enum": ["16:9", "9:16", "1:1"],
            "description": "画面比例"
          },
          "cfg_scale": {
            "type": "number",
            "default": 7.5,
            "description": "提示词引导系数"
          },
          "num_images": {
            "type": "integer",
            "default": 1,
            "description": "生成张数"
          }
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
          "content": {
            "application/json": {
              "schema": { "$ref": "#/components/schemas/CreateImageReq" }
            }
          }
        },
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "data": {
                      "type": "array",
                      "items": {
                        "type": "object",
                        "properties": {
                          "image_url": { "type": "string", "example": "https://cdn.nebula-art.example.com/out.png" }
                        }
                      }
                    }
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`

	// 1. Dry-run preview should NOT persist or register into Registry
	dryRes, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "user_1", false, DeployPluginFromDocRequest{
		DocText:    openAPIDoc,
		Capability: "auto",
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("dryRun DeployPluginFromDoc failed: %v", err)
	}
	if !dryRes.OK || dryRes.Deployed || dryRes.ParserMode != ParserModeDeterministic {
		t.Fatalf("unexpected dryRun result: ok=%v deployed=%v mode=%s", dryRes.OK, dryRes.Deployed, dryRes.ParserMode)
	}
	if _, ok := reg.FindProvider(dryRes.ProviderID); ok {
		t.Fatalf("dryRun must not mutate PluginRegistry")
	}

	// 2. Real hot deployment -> immediate availability without restart
	res, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "user_1", false, DeployPluginFromDocRequest{
		DocText:    openAPIDoc,
		Capability: "auto",
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("DeployPluginFromDoc OpenAPI3 failed: %v", err)
	}
	if !res.OK || !res.Deployed || res.ParserMode != ParserModeDeterministic {
		t.Fatalf("unexpected deploy result: ok=%v deployed=%v mode=%s", res.OK, res.Deployed, res.ParserMode)
	}
	if res.ExtractedSpec.Capability != CapabilityImage {
		t.Fatalf("expected inferred capability=image, got %q", res.ExtractedSpec.Capability)
	}
	if res.ExtractedSpec.BaseURL != "https://api.nebula-art.example.com" || res.ExtractedSpec.CreatePath != "/v1/images/generate" {
		t.Fatalf("unexpected endpoint: base=%q path=%q", res.ExtractedSpec.BaseURL, res.ExtractedSpec.CreatePath)
	}
	if res.ExtractedSpec.AuthType != "bearer" {
		t.Fatalf("expected bearer auth, got %q", res.ExtractedSpec.AuthType)
	}
	if len(res.ExtractedSpec.Models) < 2 {
		t.Fatalf("expected extracted models enum [nebula-xl-v2 nebula-turbo], got %v", res.ExtractedSpec.Models)
	}
	if len(res.ExtractedSpec.Parameters) < 5 {
		t.Fatalf("expected >=5 extracted parameters, got %d: %+v", len(res.ExtractedSpec.Parameters), res.ExtractedSpec.Parameters)
	}

	// Verify immediate in-memory lookup (zero restart!)
	desc, ok := reg.FindProvider(res.ProviderID)
	if !ok {
		t.Fatalf("expected registry.FindProvider(%q) to hit immediately after hot deploy", res.ProviderID)
	}
	if desc.Provider.Create.Path != "/v1/images/generate" {
		t.Fatalf("unexpected registered provider create path: %q", desc.Provider.Create.Path)
	}

	// Verify atomic persistence on disk & reloadability by a brand-new Registry
	manifestFile := filepath.Join(dataDir, "yingce_plugins", res.PluginID, "manifest.json")
	if _, statErr := os.Stat(manifestFile); statErr != nil {
		t.Fatalf("expected manifest.json on disk at %s: %v", manifestFile, statErr)
	}
	reloadedReg, err := NewRegistry(RegistryOptions{
		CustomPluginDir: filepath.Join(dataDir, "yingce_plugins"),
		DisableAutoScan: true,
	})
	if err != nil {
		t.Fatalf("reloaded NewRegistry failed: %v", err)
	}
	if _, ok := reloadedReg.FindProvider(res.ProviderID); !ok {
		t.Fatalf("expected reloaded Registry to discover persisted dynamic plugin %q", res.ProviderID)
	}

	// Verify compiled yingce.plugin/v2 request expressions execute cleanly
	httpReq, err := BuildUpstreamHTTPRequest(
		context.Background(),
		&desc.Provider,
		desc.Provider.Create,
		desc.Provider.BaseURL,
		map[string]string{"apiKey": "sk-nebula-live-001"},
		GenerationRequest{
			Capability:  CapabilityImage,
			Model:       "nebula-xl-v2",
			Prompt:      "cyberpunk rainy alley",
			AspectRatio: "16:9",
			ImageCount:  2,
			Extra:       map[string]any{"cfg_scale": 8.5},
		},
		"",
	)
	if err != nil {
		t.Fatalf("BuildUpstreamHTTPRequest failed: %v", err)
	}
	if httpReq.Header.Get("Authorization") != "Bearer sk-nebula-live-001" {
		t.Fatalf("unexpected Authorization header: %q", httpReq.Header.Get("Authorization"))
	}
	var sentBody map[string]any
	if err := json.NewDecoder(httpReq.Body).Decode(&sentBody); err != nil {
		t.Fatalf("decode built body: %v", err)
	}
	if sentBody["model"] != "nebula-xl-v2" || sentBody["prompt"] != "cyberpunk rainy alley" || sentBody["aspect_ratio"] != "16:9" {
		t.Fatalf("unexpected compiled request body: %+v", sentBody)
	}
	if sentBody["cfg_scale"] != 8.5 || sentBody["num_images"] != float64(2) {
		t.Fatalf("expected cfg_scale=8.5 and num_images=2, got %+v", sentBody)
	}
}

func TestDeployPluginFromCurlWithXAPIKey(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := NewRegistry(RegistryOptions{DisableAutoScan: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	curlDoc := `curl -X POST 'https://api.pixelcraft.example.com/v2/paint/draw' \
  -H 'x-api-key: sk-example-placeholder-key' \
  -H 'X-Studio-Region: cn-shanghai' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "pixelcraft-pro-3",
    "prompt": "a golden dragon flying over mountains",
    "size": "1024x1024",
    "steps": 28,
    "seed": 42
  }'`

	res, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "user_2", false, DeployPluginFromDocRequest{
		DocText:    curlDoc,
		PluginName: "PixelCraft 绘梦引擎",
		Capability: "auto",
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("DeployPluginFromDoc cURL failed: %v", err)
	}
	if !res.OK || !res.Deployed || res.ParserMode != ParserModeDeterministic {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.ExtractedSpec.AuthType != "header" || !strings.EqualFold(res.ExtractedSpec.AuthHeader, "x-api-key") {
		t.Fatalf("expected header auth with x-api-key, got type=%q header=%q", res.ExtractedSpec.AuthType, res.ExtractedSpec.AuthHeader)
	}
	if res.ExtractedSpec.BaseURL != "https://api.pixelcraft.example.com" || res.ExtractedSpec.CreatePath != "/v2/paint/draw" {
		t.Fatalf("unexpected url/path: base=%q path=%q", res.ExtractedSpec.BaseURL, res.ExtractedSpec.CreatePath)
	}
	if res.ExtractedSpec.Capability != CapabilityImage {
		t.Fatalf("expected capability=image, got %q", res.ExtractedSpec.Capability)
	}
	if len(res.ExtractedSpec.Models) == 0 || res.ExtractedSpec.Models[0] != "pixelcraft-pro-3" {
		t.Fatalf("expected model pixelcraft-pro-3, got %v", res.ExtractedSpec.Models)
	}

	// Ensure doc example key was NEVER hardcoded into manifest static headers
	if strings.Contains(res.ManifestJSON, "sk-example-placeholder-key") {
		t.Fatalf("SECURITY: example API key from cURL leaked into generated manifest!")
	}

	desc, ok := reg.FindProvider(res.ProviderID)
	if !ok {
		t.Fatalf("provider %q not found in registry after cURL hot deploy", res.ProviderID)
	}
	httpReq, err := BuildUpstreamHTTPRequest(
		context.Background(),
		&desc.Provider,
		desc.Provider.Create,
		desc.Provider.BaseURL,
		map[string]string{"apiKey": "sk-real-user-key-999"},
		GenerationRequest{
			Capability:  CapabilityImage,
			Model:       "pixelcraft-pro-3",
			Prompt:      "snowy temple at sunrise",
			AspectRatio: "16:9",
		},
		"",
	)
	if err != nil {
		t.Fatalf("BuildUpstreamHTTPRequest failed: %v", err)
	}
	if gotKey := httpReq.Header.Get("X-Api-Key"); gotKey != "sk-real-user-key-999" {
		t.Fatalf("expected X-Api-Key='sk-real-user-key-999', got %q", gotKey)
	}
	if gotRegion := httpReq.Header.Get("X-Studio-Region"); gotRegion != "cn-shanghai" {
		t.Fatalf("expected custom non-auth header X-Studio-Region='cn-shanghai', got %q", gotRegion)
	}
	var body map[string]any
	_ = json.NewDecoder(httpReq.Body).Decode(&body)
	if body["steps"] != float64(28) || body["seed"] != float64(42) || body["prompt"] != "snowy temple at sunrise" {
		t.Fatalf("expected defaults steps=28 seed=42 and prompt mapped, got %+v", body)
	}
}

func TestDeployPluginFromMarkdownAsyncVideoDoc(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := NewRegistry(RegistryOptions{DisableAutoScan: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	mdDoc := `# 星辰视频生成 API (Starlight Video)

Base URL: https://api.starlight-video.example.com

## 鉴权说明
请求头携带 ` + "`Authorization: Bearer <YOUR_API_KEY>`" + `

## 1. 创建异步视频生成任务
**POST** ` + "`/v2/videos/generations`" + `

### 请求参数说明
| 参数名 | 类型 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| ` + "`model`" + ` | string | 是 | ` + "`starlight-v2-pro`" + ` | 视频生成模型，支持 ` + "`starlight-v2-pro`" + `、` + "`starlight-v2-fast`" + ` |
| ` + "`prompt`" + ` | string | 是 | - | 分镜与运镜提示词 |
| ` + "`duration`" + ` | integer | 否 | 5 | 视频时长（秒） |
| ` + "`aspect_ratio`" + ` | string | 否 | 16:9 | 画幅比例：16:9 或 9:16 |
| ` + "`first_frame_url`" + ` | string | 否 | - | 首帧参考图 URL |

### 创建响应示例
` + "```json" + `
{
  "code": 0,
  "data": {
    "task_id": "vid_task_8848",
    "status": "queued"
  }
}
` + "```" + `

## 2. 查询视频生成进度（异步轮询）
**GET** ` + "`/v2/videos/tasks/{task_id}`" + `

### 轮询响应示例
` + "```json" + `
{
  "code": 0,
  "data": {
    "task_id": "vid_task_8848",
    "status": "succeeded",
    "output": {
      "video_url": "https://cdn.starlight-video.example.com/result/demo.mp4"
    }
  }
}
` + "```" + `
`

	res, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "user_3", false, DeployPluginFromDocRequest{
		DocText:    mdDoc,
		Capability: "auto",
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("DeployPluginFromDoc Markdown failed: %v", err)
	}
	if !res.OK || !res.Deployed || res.ParserMode != ParserModeDeterministic {
		t.Fatalf("unexpected deploy result: %+v", res)
	}
	if res.ExtractedSpec.Capability != CapabilityVideo {
		t.Fatalf("expected capability=video, got %q", res.ExtractedSpec.Capability)
	}
	if res.ExtractedSpec.CreatePath != "/v2/videos/generations" {
		t.Fatalf("expected createPath=/v2/videos/generations, got %q", res.ExtractedSpec.CreatePath)
	}
	if res.ExtractedSpec.PollPath != "/v2/videos/tasks/{{taskId}}" {
		t.Fatalf("expected normalized pollPath=/v2/videos/tasks/{{taskId}}, got %q", res.ExtractedSpec.PollPath)
	}

	// Verify table parameters parsed accurately (required flags, types, defaults)
	paramMap := make(map[string]ExtractedAPIParameter)
	for _, p := range res.ExtractedSpec.Parameters {
		paramMap[p.Name] = p
	}
	for _, must := range []string{"model", "prompt", "duration", "aspect_ratio", "first_frame_url"} {
		if _, ok := paramMap[must]; !ok {
			t.Fatalf("missing parameter %q in extracted table params: %+v", must, res.ExtractedSpec.Parameters)
		}
	}
	if !paramMap["model"].Required || !paramMap["prompt"].Required || paramMap["duration"].Required {
		t.Fatalf("unexpected required flags: model=%v prompt=%v duration=%v",
			paramMap["model"].Required, paramMap["prompt"].Required, paramMap["duration"].Required)
	}
	if paramMap["duration"].Type != "integer" {
		t.Fatalf("expected duration type=integer, got %q", paramMap["duration"].Type)
	}

	// Verify poll provider & response mapping work end-to-end with expression engine
	desc, ok := reg.FindProvider(res.ProviderID)
	if !ok {
		t.Fatalf("provider not found in registry")
	}
	if desc.Provider.Poll == nil || desc.Provider.Poll.Path != "/v2/videos/tasks/{{taskId}}" {
		t.Fatalf("expected Poll op configured, got %+v", desc.Provider.Poll)
	}
	pollReq, err := BuildUpstreamHTTPRequest(
		context.Background(),
		&desc.Provider,
		*desc.Provider.Poll,
		desc.Provider.BaseURL,
		map[string]string{"apiKey": "sk-starlight-1"},
		GenerationRequest{Capability: CapabilityVideo, Model: "starlight-v2-pro"},
		"vid_task_8848",
	)
	if err != nil {
		t.Fatalf("build poll request failed: %v", err)
	}
	if pollReq.URL.Path != "/v2/videos/tasks/vid_task_8848" {
		t.Fatalf("expected poll path /v2/videos/tasks/vid_task_8848, got %q", pollReq.URL.Path)
	}

	parsedPoll, err := ParseUpstreamResponse(
		&desc.Provider,
		http.StatusOK,
		[]byte(`{"code":0,"data":{"task_id":"vid_task_8848","status":"succeeded","output":{"video_url":"https://cdn.starlight-video.example.com/result/demo.mp4"}}}`),
		"application/json",
		"vid_task_8848",
	)
	if err != nil {
		t.Fatalf("ParseUpstreamResponse failed: %v", err)
	}
	if parsedPoll.Status != "succeeded" || len(parsedPoll.MediaURLs) == 0 || parsedPoll.MediaURLs[0] != "https://cdn.starlight-video.example.com/result/demo.mp4" {
		t.Fatalf("unexpected parsed poll result: %+v", parsedPoll)
	}
}

func TestDeployPluginWithUserAIEndToEndProbeAndTaskExecution(t *testing.T) {
	dataDir := t.TempDir()
	reg, err := NewRegistry(RegistryOptions{DisableAutoScan: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	// Seed a DeepSeek/OpenAI-compatible text provider so user can save their own AI channel
	if err := reg.UpsertDynamicPlugin(dataDir, PluginPackage{
		SchemaVersion: SupportedAPIVersion,
		Manifest: Manifest{
			APIVersion: SupportedAPIVersion,
			ID:         "deepseek-chat",
			Name:       "DeepSeek Chat",
			Version:    "1.0.0",
			Contributes: ManifestContributions{
				Providers: []ManifestProvider{{
					ID:           "deepseek-chat",
					Label:        "DeepSeek Chat",
					Capabilities: []Capability{CapabilityText},
					Auth:         ManifestAuth{Type: "bearer", Field: "apiKey"},
					Create:       ManifestOperation{Method: "POST", Path: "/v1/chat/completions"},
					Response:     ManifestResponse{Status: "succeeded", TextPaths: []string{"choices.0.message.content"}},
				}},
			},
		},
	}); err != nil {
		t.Fatalf("seed deepseek-chat: %v", err)
	}

	chStore, err := NewChannelStore(dataDir, reg)
	if err != nil {
		t.Fatalf("NewChannelStore: %v", err)
	}
	memEngine, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("membership.NewEngine: %v", err)
	}

	// Server 2: Mock the brand-new third-party async video API upstream being deployed!
	var (
		targetProbeHits  int32
		targetCreateHits int32
		targetPollHits   int32
		capturedBody     map[string]any
		bodyMu           sync.Mutex
	)
	targetAPIServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/assets/nova-clip.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720"><text>NOVA</text></svg>`))
			return
		}
		if r.Header.Get("X-Custom-Key") != "sk-target-nova-secret-888" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_key","message":"missing or wrong X-Custom-Key"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			atomic.AddInt32(&targetProbeHits, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "nova-cinematic-v2"},
					{"id": "nova-cinematic-lite"},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/v2/studio/render":
			atomic.AddInt32(&targetCreateHits, 1)
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			bodyMu.Lock()
			capturedBody = payload
			bodyMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"job_id": "job_ai_777",
					"state":  "queued",
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v2/studio/tasks/job_ai_777":
			n := atomic.AddInt32(&targetPollHits, 1)
			if n < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"job_id": "job_ai_777",
						"state":  "processing",
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"job_id": "job_ai_777",
					"state":  "completed",
					"output": map[string]any{
						"video_url": "http://" + r.Host + "/assets/nova-clip.svg",
					},
				},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"not found"}}`))
		}
	}))
	defer targetAPIServer.Close()

	// Server 1: Mock the user's own DeepSeek/OpenAI LLM channel analyzing the doc and returning structured JSON wrapped in ```json fences
	var aiCalled int32
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-user-deepseek-llm-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"unauthorized user llm key"}}`))
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var reqPayload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&reqPayload)
		rawReqStr, _ := json.Marshal(reqPayload)
		if !strings.Contains(string(rawReqStr), "Nova Studio Video") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"missing api doc content in AI prompt"}}`))
			return
		}
		atomic.AddInt32(&aiCalled, 1)

		// Return realistic LLM output including <think> block and ```json fence!
		aiContent := fmt.Sprintf("<think>正在解析 Nova Studio 视频接口参数与异步轮询路径...</think>\n```json\n%s\n```", fmt.Sprintf(`{
  "name": "Nova Studio Video",
  "description": "Nova Studio 异步电影级视频渲染接口",
  "capability": "video",
  "baseUrl": %q,
  "createMethod": "POST",
  "createPath": "/v2/studio/render",
  "contentType": "application/json",
  "pollMethod": "GET",
  "pollPath": "/v2/studio/tasks/{{taskId}}",
  "authType": "header",
  "authHeader": "X-Custom-Key",
  "parameters": [
    {"name": "model", "type": "string", "required": true, "defaultValue": "nova-cinematic-v2", "description": "渲染模型", "mappedFrom": "model"},
    {"name": "prompt", "type": "string", "required": true, "description": "分镜视频提示词", "mappedFrom": "prompt"},
    {"name": "duration_sec", "type": "integer", "required": false, "defaultValue": 5, "description": "时长(秒)", "mappedFrom": "duration"},
    {"name": "aspect_ratio", "type": "string", "required": false, "defaultValue": "16:9", "description": "画幅", "mappedFrom": "aspectRatio"},
    {"name": "camera_style", "type": "string", "required": false, "defaultValue": "cinematic", "description": "运镜风格", "mappedFrom": "extra.camera_style"}
  ],
  "responseMapping": {
    "taskIdPaths": ["data.job_id"],
    "statusPaths": ["data.state"],
    "videoUrlPaths": ["data.output.video_url"],
    "errorPaths": ["error.code"],
    "messagePaths": ["error.message"]
  },
  "models": ["nova-cinematic-v2", "nova-cinematic-lite"]
}`, targetAPIServer.URL))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-ai-doc-001",
			"choices": []map[string]any{
				{
					"index": 0,
					"message": map[string]any{
						"role":    "assistant",
						"content": aiContent,
					},
				},
			},
		})
	}))
	defer aiServer.Close()

	// Verify non-admin cannot save custom AI channel, then save official DeepSeek AI channel as admin
	userID := "director_alice"
	memEngine.EnsureUserAccount(userID, "导演Alice")
	allowLocalTrue := true
	if _, forbiddenErr := chStore.SaveChannel(userID, false, SaveChannelInput{
		Scope:       ScopeUser,
		Name:        "非法个人解析通道",
		ProviderID:  "deepseek-chat",
		BaseURL:     aiServer.URL,
		Enabled:     true,
		Credentials: map[string]string{"apiKey": "sk-user-deepseek-llm-key"},
	}); !errors.Is(forbiddenErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden for non-admin channel save, got %v", forbiddenErr)
	}
	userAICh, err := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		Scope:              ScopeSystem,
		Name:               "官方 DeepSeek 解析助手",
		ProviderID:         "deepseek-chat",
		BaseURL:            aiServer.URL,
		ExecutionMode:      "upstream",
		DefaultModel:       "deepseek-chat",
		AllowLocalEndpoint: &allowLocalTrue,
		Enabled:            true,
		Credentials:        map[string]string{"apiKey": "sk-user-deepseek-llm-key"},
	})
	if err != nil {
		t.Fatalf("save official AI channel failed: %v", err)
	}

	// Execute one-click AI doc parse -> compile -> hot deploy -> auto-save official channel -> live ProbeChannel!
	deployRes, err := DeployPluginFromDoc(context.Background(), reg, chStore, dataDir, "admin_1", true, DeployPluginFromDocRequest{
		DocText:            "Nova Studio Video 内部接口文档：请联系管理员获取完整字段说明，支持异步视频渲染。",
		PluginID:           "nova-studio-video",
		UseAIChannelID:     userAICh.ID,
		APIKey:             "sk-target-nova-secret-888",
		TestModel:          "nova-cinematic-v2",
		Capability:         "auto",
		DryRun:             false,
		AllowLocalEndpoint: true,
	})
	if err != nil {
		t.Fatalf("DeployPluginFromDoc with user AI failed: %v", err)
	}
	if atomic.LoadInt32(&aiCalled) != 1 {
		t.Fatalf("expected user AI channel to be called exactly once, got %d", aiCalled)
	}
	if !deployRes.OK || !deployRes.Deployed || deployRes.ParserMode != ParserModeUserAI {
		t.Fatalf("expected ok=true deployed=true parserMode=user_ai, got ok=%v deployed=%v mode=%s warnings=%v",
			deployRes.OK, deployRes.Deployed, deployRes.ParserMode, deployRes.Warnings)
	}
	if deployRes.SavedChannelID == "" {
		t.Fatalf("expected auto-saved channel ID, got empty (warnings=%v)", deployRes.Warnings)
	}
	if deployRes.ProbeResult == nil || !deployRes.ProbeResult.Connected {
		t.Fatalf("expected live ProbeChannel connected=true, got %+v (warnings=%v)", deployRes.ProbeResult, deployRes.Warnings)
	}
	if deployRes.ProbeResult.ModelMatched == nil || !*deployRes.ProbeResult.ModelMatched {
		t.Fatalf("expected ProbeChannel to match model nova-cinematic-v2, got %+v", deployRes.ProbeResult)
	}
	if atomic.LoadInt32(&targetProbeHits) == 0 {
		t.Fatalf("expected targetAPIServer /v1/models to be hit during ProbeChannel")
	}

	// Immediately execute a real async video generation task via TaskManager using the hot-deployed plugin & auto-saved channel!
	tm, err := NewTaskManager(dataDir, reg, chStore, memEngine, targetAPIServer.Client())
	if err != nil {
		t.Fatalf("NewTaskManager: %v", err)
	}
	tm.PollDelay = 15 * time.Millisecond

	task, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        userID,
		ActorName:     "导演Alice",
		NodeKind:      "video",
		Prompt:        "暴雨竹林剑客凌空一击",
		SelectedModel: "nova-cinematic-v2",
		ProviderID:    deployRes.ProviderID,
		ChannelID:     deployRes.SavedChannelID,
		Duration:      6,
		AspectRatio:   "16:9",
	})
	if err != nil {
		t.Fatalf("TaskManager.Submit on hot-deployed plugin failed: %v", err)
	}
	if task.Status != "succeeded" || task.ProducedModel != "nova-cinematic-v2" || task.MediaURL == "" {
		t.Fatalf("expected succeeded video task with producedModel & mediaUrl, got %+v", task)
	}
	if atomic.LoadInt32(&targetCreateHits) != 1 || atomic.LoadInt32(&targetPollHits) < 2 {
		t.Fatalf("expected 1 create hit and >=2 poll hits on new upstream API, got create=%d poll=%d",
			targetCreateHits, targetPollHits)
	}
	bodyMu.Lock()
	defer bodyMu.Unlock()
	if capturedBody["model"] != "nova-cinematic-v2" || capturedBody["prompt"] != "暴雨竹林剑客凌空一击" ||
		capturedBody["duration_sec"] != float64(6) || capturedBody["aspect_ratio"] != "16:9" ||
		capturedBody["camera_style"] != "cinematic" {
		t.Fatalf("upstream received unexpected compiled parameters: %+v", capturedBody)
	}
}

func TestDeployPluginDocURLSSRFProtection(t *testing.T) {
	dataDir := t.TempDir()
	reg, _ := NewRegistry(RegistryOptions{DisableAutoScan: true})

	blockedURLs := []struct {
		name string
		url  string
	}{
		{"loopback_ipv4", "http://127.0.0.1:8080/openapi.json"},
		{"loopback_localhost", "http://localhost:11434/openapi.json"},
		{"aws_metadata", "http://169.254.169.254/latest/meta-data/"},
		{"aliyun_metadata", "http://100.100.100.200/latest/meta-data/"},
		{"private_lan", "http://192.168.1.10/swagger.json"},
		{"file_scheme_unix", "file:///etc/passwd"},
		{"file_scheme_win", "file:///C:/Windows/win.ini"},
		{"gopher_scheme", "gopher://127.0.0.1:6379/_INFO"},
	}

	for _, tc := range blockedURLs {
		t.Run(tc.name, func(t *testing.T) {
			// Even if AllowLocalEndpoint=true, remote docUrl MUST still enforce strict public-only SSRF protection!
			_, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "user_sec", false, DeployPluginFromDocRequest{
				DocURL:             tc.url,
				DryRun:             true,
				AllowLocalEndpoint: true,
			})
			if err == nil {
				t.Fatalf("SECURITY FAILURE: docUrl %q was NOT blocked by SSRF guard!", tc.url)
			}
		})
	}
}

func TestDeployPluginPathTraversalBlocked(t *testing.T) {
	dataDir := t.TempDir()
	reg, _ := NewRegistry(RegistryOptions{DisableAutoScan: true})

	maliciousIDs := []string{
		"../evil",
		`..\..\evil`,
		"a/../b",
		"foo/bar",
		`foo\bar`,
		"plugin..name",
		"UPPERCASE",
		"has space",
		"bad$id",
	}

	validDoc := `curl -X POST 'https://api.safe.example.com/v1/chat/completions' -H 'Authorization: Bearer sk-demo' -d '{"model":"m1","prompt":"hi"}'`

	for _, badID := range maliciousIDs {
		t.Run("deploy_"+badID, func(t *testing.T) {
			_, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "user_sec", false, DeployPluginFromDocRequest{
				DocText:  validDoc,
				PluginID: badID,
				DryRun:   false,
			})
			if err == nil {
				t.Fatalf("SECURITY FAILURE: DeployPluginFromDoc accepted malicious pluginId %q", badID)
			}
		})

		t.Run("upsert_"+badID, func(t *testing.T) {
			err := reg.UpsertDynamicPlugin(dataDir, PluginPackage{
				SchemaVersion: SupportedAPIVersion,
				Manifest: Manifest{
					APIVersion: SupportedAPIVersion,
					ID:         badID,
					Name:       "Evil Plugin",
					Version:    "1.0.0",
					Contributes: ManifestContributions{
						Providers: []ManifestProvider{{
							ID:           "safe-prov",
							Label:        "Safe",
							Capabilities: []Capability{CapabilityText},
							Create:       ManifestOperation{Method: "POST", Path: "/v1/chat"},
						}},
					},
				},
			})
			if err == nil {
				t.Fatalf("SECURITY FAILURE: UpsertDynamicPlugin accepted malicious pluginId %q", badID)
			}
		})
	}

	// Ensure no escaped files were written outside yingce_plugins
	if _, err := os.Stat(filepath.Join(dataDir, "evil", "manifest.json")); err == nil {
		t.Fatalf("SECURITY FAILURE: escaped manifest written to %s", filepath.Join(dataDir, "evil"))
	}
}

func TestDeployPluginGracefulFallbackWhenUserAIFails(t *testing.T) {
	dataDir := t.TempDir()
	reg, _ := NewRegistry(RegistryOptions{DisableAutoScan: true})

	sampleDoc := `curl -X POST 'https://api.fallback-demo.example.com/v1/chat/completions' \
  -H 'Authorization: Bearer sk-demo' \
  -d '{"model":"fallback-llm-1","messages":[{"role":"user","content":"hello"}],"temperature":0.7}'`

	t.Run("ai_http_500_fallback", func(t *testing.T) {
		brokenAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"AI gateway overloaded"}}`))
		}))
		defer brokenAI.Close()

		// Non-admin custom AIBaseURL must be ignored under Official-API-Only policy (uses deterministic parser directly)
		nonAdminRes, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "user_fb", false, DeployPluginFromDocRequest{
			DocText:            sampleDoc,
			PluginID:           "fallback-nonadmin-dry",
			AIBaseURL:          brokenAI.URL,
			AIAPIKey:           "sk-broken-ai",
			AllowLocalEndpoint: true,
			DryRun:             true,
		})
		if err != nil || nonAdminRes.ParserMode != ParserModeDeterministic {
			t.Fatalf("expected non-admin custom AIBaseURL to be ignored cleanly, got err=%v mode=%v", err, nonAdminRes.ParserMode)
		}

		res, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "admin_fb", true, DeployPluginFromDocRequest{
			DocText:            sampleDoc,
			PluginID:           "fallback-500-chat",
			AIBaseURL:          brokenAI.URL,
			AIAPIKey:           "sk-broken-ai",
			AIModel:            "deepseek-chat",
			AllowLocalEndpoint: true,
			DryRun:             false,
		})
		if err != nil {
			t.Fatalf("expected graceful fallback instead of error, got: %v", err)
		}
		if !res.OK || !res.Deployed || res.ParserMode != ParserModeDeterministicFallback {
			t.Fatalf("expected ok=true deployed=true mode=deterministic_fallback, got ok=%v deployed=%v mode=%s",
				res.OK, res.Deployed, res.ParserMode)
		}
		if len(res.Warnings) == 0 {
			t.Fatalf("expected transparent fallback warning")
		}
		if _, ok := reg.FindProvider("fallback-500-chat"); !ok {
			t.Fatalf("expected fallback deployed plugin to be hot-registered")
		}
	})

	t.Run("ai_invalid_json_output_fallback", func(t *testing.T) {
		garbledAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": "抱歉，我无法输出 JSON 格式。"}},
				},
			})
		}))
		defer garbledAI.Close()

		res, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "admin_fb", true, DeployPluginFromDocRequest{
			DocText:            sampleDoc,
			PluginID:           "fallback-garbled-chat",
			AIBaseURL:          garbledAI.URL,
			AIAPIKey:           "sk-garbled-ai",
			AllowLocalEndpoint: true,
			DryRun:             false,
		})
		if err != nil {
			t.Fatalf("expected graceful fallback on non-JSON AI response, got: %v", err)
		}
		if !res.OK || !res.Deployed || res.ParserMode != ParserModeDeterministicFallback {
			t.Fatalf("expected deterministic_fallback, got %+v", res)
		}
	})
}

func TestDeployPluginSwagger2AndRawHTTPMessage(t *testing.T) {
	dataDir := t.TempDir()
	reg, _ := NewRegistry(RegistryOptions{DisableAutoScan: true})

	// 1. Swagger 2.0 JSON
	swagger2Doc := `{
  "swagger": "2.0",
  "info": { "title": "VoiceForge TTS API", "version": "2.0" },
  "host": "api.voiceforge.example.com",
  "basePath": "/api/v1",
  "schemes": ["https"],
  "securityDefinitions": {
    "ApiKeyQuery": { "type": "apiKey", "in": "query", "name": "api_key" }
  },
  "paths": {
    "/audio/speech": {
      "post": {
        "parameters": [
          {
            "in": "body",
            "name": "body",
            "schema": {
              "type": "object",
              "required": ["model", "text"],
              "properties": {
                "model": { "type": "string", "default": "vf-emotion-v1" },
                "text": { "type": "string", "description": "合成文本" },
                "voice": { "type": "string", "default": "zh_female_1" }
              }
            }
          }
        ],
        "responses": {
          "200": {
            "description": "ok",
            "schema": {
              "type": "object",
              "properties": {
                "audio_url": { "type": "string" }
              }
            }
          }
        }
      }
    }
  }
}`
	swRes, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "u1", false, DeployPluginFromDocRequest{
		DocText:    swagger2Doc,
		Capability: "auto",
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("Swagger 2.0 deploy failed: %v", err)
	}
	if swRes.ExtractedSpec.Capability != CapabilityAudio || swRes.ExtractedSpec.AuthType != "query" || swRes.ExtractedSpec.AuthQuery != "api_key" {
		t.Fatalf("unexpected Swagger 2.0 spec: %+v", swRes.ExtractedSpec)
	}

	// 2. Raw HTTP message example
	rawHTTPDoc := "POST /v1/text/chat HTTP/1.1\r\n" +
		"Host: api.rawhttp.example.com\r\n" +
		"Authorization: Bearer sk-demo\r\n" +
		"Content-Type: application/json\r\n\r\n" +
		`{"model":"raw-chat-1","messages":[{"role":"user","content":"hi"}],"max_tokens":2048}`

	httpRes, err := DeployPluginFromDoc(context.Background(), reg, nil, dataDir, "u1", false, DeployPluginFromDocRequest{
		DocText:    rawHTTPDoc,
		Capability: "auto",
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("Raw HTTP deploy failed: %v", err)
	}
	if httpRes.ExtractedSpec.BaseURL != "https://api.rawhttp.example.com" || httpRes.ExtractedSpec.CreatePath != "/v1/text/chat" || httpRes.ExtractedSpec.Capability != CapabilityText {
		t.Fatalf("unexpected Raw HTTP spec: %+v", httpRes.ExtractedSpec)
	}
}

func TestUpsertDynamicPluginConcurrentSafetyAndValidation(t *testing.T) {
	dataDir := t.TempDir()
	reg, _ := NewRegistry(RegistryOptions{DisableAutoScan: true})

	// Reject unsupported schemaVersion
	if err := reg.UpsertDynamicPlugin(dataDir, PluginPackage{
		SchemaVersion: "yingce.plugin/v99",
		Manifest: Manifest{
			ID:      "bad-ver",
			Name:    "Bad Ver",
			Version: "1.0.0",
			Contributes: ManifestContributions{
				Providers: []ManifestProvider{{
					ID:           "bad-ver",
					Label:        "Bad",
					Capabilities: []Capability{CapabilityText},
					Create:       ManifestOperation{Method: "POST", Path: "/v1/chat"},
				}},
			},
		},
	}); err == nil {
		t.Fatalf("expected invalid schemaVersion to be rejected")
	}

	// Reject unsupported capability
	if err := reg.UpsertDynamicPlugin(dataDir, PluginPackage{
		SchemaVersion: SupportedAPIVersion,
		Manifest: Manifest{
			ID:      "bad-cap",
			Name:    "Bad Cap",
			Version: "1.0.0",
			Contributes: ManifestContributions{
				Providers: []ManifestProvider{{
					ID:           "bad-cap",
					Label:        "Bad",
					Capabilities: []Capability{"quantum"},
					Create:       ManifestOperation{Method: "POST", Path: "/v1/q"},
				}},
			},
		},
	}); err == nil {
		t.Fatalf("expected invalid capability to be rejected")
	}

	// Concurrent hot-registration + reads
	var wg sync.WaitGroup
	errCh := make(chan error, 24)
	for i := 0; i < 12; i++ {
		idx := i
		wg.Add(2)
		go func() {
			defer wg.Done()
			id := fmt.Sprintf("concurrent-plugin-%02d", idx)
			err := reg.UpsertDynamicPlugin(dataDir, PluginPackage{
				SchemaVersion: SupportedAPIVersion,
				Manifest: Manifest{
					APIVersion: SupportedAPIVersion,
					ID:         id,
					Name:       "Concurrent " + id,
					Version:    "1.0.0",
					Contributes: ManifestContributions{
						Providers: []ManifestProvider{{
							ID:           id,
							Label:        "Concurrent " + id,
							Capabilities: []Capability{CapabilityImage},
							Create:       ManifestOperation{Method: "POST", Path: "/v1/gen"},
						}},
					},
				},
			})
			if err != nil {
				errCh <- err
			}
		}()
		go func() {
			defer wg.Done()
			_ = reg.ListPlugins("")
			_ = reg.ListProviders("image")
			_, _ = reg.FindProvider(fmt.Sprintf("concurrent-plugin-%02d", idx))
		}()
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent UpsertDynamicPlugin error: %v", e)
	}
	if st := reg.Stats(); st.TotalPlugins != 12 {
		t.Fatalf("expected 12 concurrently registered plugins, got %d", st.TotalPlugins)
	}
}
