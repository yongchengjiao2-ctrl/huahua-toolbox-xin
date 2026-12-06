package yingce

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestRegistryDualPathLoadingRepoAndBuiltinCore(t *testing.T) {
	// 1. Clean machine / Container standalone mode: zero host path dependencies, loads ALL 100+ built-in manifests from plugins/yingce-core
	builtinPath, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))
	if err != nil {
		t.Fatalf("resolve builtin path: %v", err)
	}
	regStandalone, err := NewRegistry(RegistryOptions{
		BuiltinDir:      builtinPath,
		DisableAutoScan: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry standalone failed: %v", err)
	}
	stStandalone := regStandalone.Stats()
	if stStandalone.RawEntriesScanned < 100 || stStandalone.TotalPlugins < 100 {
		t.Fatalf("expected >=100 built-in plugins in clean standalone mode (got raw=%d total=%d)",
			stStandalone.RawEntriesScanned, stStandalone.TotalPlugins)
	}
	for _, mustHave := range []string{
		"openai-images",
		"openai-chat-completions",
		"a6api-seedance-video",
		"kling-video",
		"volcengine-jimeng-video",
		"minimax-hailuo-video-v2",
		"openai-audio",
		"official-payment-alipay-page",
		"official-payment-wechat-native",
	} {
		if _, ok := regStandalone.GetPlugin(mustHave); !ok {
			t.Fatalf("standalone registry missing core plugin %q", mustHave)
		}
	}

	// 2. Optional HUAHUA_EXTRA_PLUGIN_DIR environment extension loads extra portable plugins cleanly
	extraDir := t.TempDir()
	extraPluginSub := filepath.Join(extraDir, "custom-studio-ext")
	if err := os.MkdirAll(extraPluginSub, 0o755); err != nil {
		t.Fatalf("mkdir extra plugin: %v", err)
	}
	extraManifest := `{
		"apiVersion": "yingce.plugin/v2",
		"id": "custom-studio-ext",
		"name": "工作室扩展协议",
		"version": "1.0.0",
		"contributes": {
			"providers": [{
				"id": "custom-studio-provider",
				"label": "工作室私有算力",
				"capabilities": ["image"],
				"create": {"method": "POST", "path": "/v1/gen"},
				"response": {}
			}]
		}
	}`
	if err := os.WriteFile(filepath.Join(extraPluginSub, "manifest.json"), []byte(extraManifest), 0o644); err != nil {
		t.Fatalf("write extra manifest: %v", err)
	}
	t.Setenv("HUAHUA_EXTRA_PLUGIN_DIR", extraDir)

	regAuto, err := NewRegistry(RegistryOptions{
		BuiltinDir: builtinPath,
	})
	if err != nil {
		t.Fatalf("NewRegistry auto failed: %v", err)
	}
	stAuto := regAuto.Stats()
	if stAuto.TotalPlugins != stStandalone.TotalPlugins+1 {
		t.Fatalf("expected HUAHUA_EXTRA_PLUGIN_DIR to add 1 plugin (%d -> %d), got %d",
			stStandalone.TotalPlugins, stStandalone.TotalPlugins+1, stAuto.TotalPlugins)
	}
	if _, ok := regAuto.GetPlugin("custom-studio-ext"); !ok {
		t.Fatalf("expected custom-studio-ext from HUAHUA_EXTRA_PLUGIN_DIR to be registered")
	}
}

func TestChannelEncryptionAndCreditBillingLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	builtinPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))

	reg, err := NewRegistry(RegistryOptions{
		BuiltinDir:      builtinPath,
		DisableAutoScan: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	chStore, err := NewChannelStore(dataDir, reg)
	if err != nil {
		t.Fatalf("NewChannelStore: %v", err)
	}
	memEngine, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	// Mock real OpenAI Images + Seedance async Video upstream HTTP server
	var pollCalls int32
	tinyPNG, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHdr, "Bearer sk-") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid bearer key"}}`))
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["prompt"] == "TRIGGER_UPSTREAM_500" {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"error":{"code":"upstream_bad_gateway","message":"上游算力节点繁忙"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"b64_json": base64.StdEncoding.EncodeToString(tinyPNG)},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "vid_task_9001",
				"status": "pending",
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/vid_task_9001":
			n := atomic.AddInt32(&pollCalls, 1)
			w.Header().Set("Content-Type", "application/json")
			if n < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":     "vid_task_9001",
					"status": "processing",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "vid_task_9001",
				"status":    "succeeded",
				"video_url": "http://" + r.Host + "/mock-assets/out.svg",
			})

		case r.Method == http.MethodGet && r.URL.Path == "/mock-assets/out.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="720"></svg>`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	// Save an encrypted System Channel for openai-image
	plainSecret := "sk-live-super-secret-openai-998877"
	sysCh, err := chStore.SaveChannel("local-admin", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "系统OpenAI生图主渠道",
		ProviderID:    "openai-image",
		BaseURL:       upstream.URL,
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": plainSecret},
	})
	if err != nil {
		t.Fatalf("SaveChannel system failed: %v", err)
	}
	if strings.Contains(sysCh.MaskedSecrets["apiKey"], "super-secret") {
		t.Fatalf("expected masked secret in public view, got %q", sysCh.MaskedSecrets["apiKey"])
	}
	diskRaw, err := os.ReadFile(filepath.Join(dataDir, "yingce_channels_v6.json"))
	if err != nil {
		t.Fatalf("read channel disk file: %v", err)
	}
	if strings.Contains(string(diskRaw), plainSecret) {
		t.Fatalf("SECURITY VIOLATION: plaintext API key leaked onto disk!")
	}

	tm, err := NewTaskManager(dataDir, reg, chStore, memEngine, upstream.Client())
	if err != nil {
		t.Fatalf("NewTaskManager: %v", err)
	}
	tm.PollDelay = 15 * time.Millisecond

	// Initialize test user with 100 welcome credits
	userID := "user_creator_1"
	initialState := memEngine.EnsureUserAccount(userID, "分镜导演小李")
	beforeMicros := initialState.TotalAvailableMicros()

	// 1. Successful Image Generation via System Channel -> Deducts 6 points, locks producedModel, writes PNG to disk
	imgTask, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        userID,
		ActorName:     "分镜导演小李",
		NodeKind:      "image",
		Prompt:        "暴雨夜霓虹街头特写",
		SelectedModel: "gpt-image-1",
		ChannelID:     sysCh.ID,
		AspectRatio:   "16:9",
	})
	if err != nil {
		t.Fatalf("Submit image task failed: %v", err)
	}
	if imgTask.ProducedModel != "gpt-image-1" {
		t.Fatalf("expected producedModel='gpt-image-1', got %q", imgTask.ProducedModel)
	}
	if imgTask.MediaMeta == nil || imgTask.MediaMeta.SizeBytes <= 0 {
		t.Fatalf("expected valid MediaMeta sizeBytes, got %+v", imgTask.MediaMeta)
	}
	afterSuccess, _, _, _ := memEngine.GetState(userID)
	expectedAfterSuccess := beforeMicros - 6*membership.MicrocreditScale
	if afterSuccess.TotalAvailableMicros() != expectedAfterSuccess {
		t.Fatalf("expected balance %d after 6pt settle, got %d", expectedAfterSuccess, afterSuccess.TotalAvailableMicros())
	}

	// 2. Upstream 502 Failure -> Must pre-freeze then 100% refund credits, leaving producedModel empty!
	failTask, failErr := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        userID,
		ActorName:     "分镜导演小李",
		NodeKind:      "image",
		Prompt:        "TRIGGER_UPSTREAM_500",
		SelectedModel: "gpt-image-1",
		ChannelID:     sysCh.ID,
	})
	if failErr == nil {
		t.Fatalf("expected error on upstream 502")
	}
	if failTask.ProducedModel != "" {
		t.Fatalf("expected empty producedModel on failed task, got %q", failTask.ProducedModel)
	}
	afterFail, _, _, _ := memEngine.GetState(userID)
	if afterFail.TotalAvailableMicros() != expectedAfterSuccess || afterFail.ReservedMicros != 0 {
		t.Fatalf("expected 100%% refund back to %d (reserved=0), got avail=%d reserved=%d",
			expectedAfterSuccess, afterFail.TotalAvailableMicros(), afterFail.ReservedMicros)
	}

	// 3. Official-API-Only Guard: Personal BYOK Channel MUST be rejected with ErrChannelForbidden,
	// while Official System Channel + Shared Team Pool bills the team pool accurately!
	if _, byokErr := chStore.SaveChannel(userID, false, SaveChannelInput{
		Scope:         ScopeUser,
		Name:          "个人自备 A6API Seedance Key",
		ProviderID:    "a6api-seedance-video",
		BaseURL:       upstream.URL,
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-user-byok-seedance-key-12345"},
	}); !errors.Is(byokErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden for personal BYOK channel, got %v", byokErr)
	}

	officialSeedanceCh, err := chStore.SaveChannel("admin-root", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "花花官方 A6API Seedance 专线",
		ProviderID:    "a6api-seedance-video",
		BaseURL:       upstream.URL,
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-official-seedance-key-12345"},
	})
	if err != nil {
		t.Fatalf("Admin SaveChannel Seedance failed: %v", err)
	}

	teamSummary, err := memEngine.CreateTeam(userID, true, membership.CreateTeamInput{
		Name:             "A组短剧制作",
		LeaderUserID:     userID,
		LeaderName:       "分镜导演小李",
		AdminGrantPoints: 200,
	})
	if err != nil {
		t.Fatalf("CreateTeam failed: %v", err)
	}

	vidTask, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        userID,
		TeamID:        teamSummary.ID,
		ActorName:     "分镜导演小李",
		NodeKind:      "storyboard",
		Prompt:        "风雪破门挥剑特写",
		SelectedModel: "doubao-seedance-2.0",
		ChannelID:     officialSeedanceCh.ID,
		Duration:      5,
		AspectRatio:   "16:9",
		Resolution:    "720p",
	})
	if err != nil {
		t.Fatalf("Submit official async video task on team pool failed: %v", err)
	}
	if vidTask.IsBYOK || vidTask.SettledMicros <= 0 || vidTask.ProducedModel != "doubao-seedance-2.0" {
		t.Fatalf("expected official billed video settlement with producedModel=doubao-seedance-2.0, got %+v", vidTask)
	}
	afterTeamTask, _, _, _ := memEngine.GetState(userID)
	if afterTeamTask.TotalAvailableMicros() != expectedAfterSuccess {
		t.Fatalf("Team pool deduction should leave personal balance untouched at %d, got %d", expectedAfterSuccess, afterTeamTask.TotalAvailableMicros())
	}
}

func TestTaskCancelRefundAndAllFourLocalSynthModalities(t *testing.T) {
	dataDir := t.TempDir()
	builtinPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))
	reg, _ := NewRegistry(RegistryOptions{BuiltinDir: builtinPath, DisableAutoScan: true})
	chStore, _ := NewChannelStore(dataDir, reg)
	memEngine, _ := membership.NewEngine(dataDir)

	// Slow upstream server to test user cancellation mid-flight -> 100% credit refund
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(3 * time.Second):
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer slowSrv.Close()

	slowCh, err := chStore.SaveChannel("local-admin", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "慢速测试上游",
		ProviderID:    "kling-video",
		BaseURL:       slowSrv.URL,
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-slow-key-123456"},
	})
	if err != nil {
		t.Fatalf("SaveChannel slow: %v", err)
	}

	tm, _ := NewTaskManager(dataDir, reg, chStore, memEngine, slowSrv.Client())
	uid := "user_cancel_tester"
	st0 := memEngine.EnsureUserAccount(uid, "导演阿哲")
	startAvail := st0.TotalAvailableMicros()

	asyncTask, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        uid,
		ActorName:     "导演阿哲",
		NodeKind:      "video",
		Prompt:        "长镜头跟拍马战",
		SelectedModel: "kling-v2-master",
		ChannelID:     slowCh.ID,
		Async:         true,
	})
	if err != nil {
		t.Fatalf("Submit async failed: %v", err)
	}
	if asyncTask.ReservedMicros <= 0 {
		t.Fatalf("expected positive reservedMicros before cancel, got %d", asyncTask.ReservedMicros)
	}

	cancelled, err := tm.CancelTask(asyncTask.ID, uid, false)
	if err != nil {
		t.Fatalf("CancelTask failed: %v", err)
	}
	if cancelled.Status != "cancelled" || cancelled.ProducedModel != "" {
		t.Fatalf("expected cancelled status with empty producedModel, got %+v", cancelled)
	}
	stAfterCancel, _, _, _ := memEngine.GetState(uid)
	if stAfterCancel.TotalAvailableMicros() != startAvail || stAfterCancel.ReservedMicros != 0 {
		t.Fatalf("expected 100%% refund after cancel (%d), got avail=%d reserved=%d",
			startAvail, stAfterCancel.TotalAvailableMicros(), stAfterCancel.ReservedMicros)
	}

	// Verify built-in local synthesis produces real files on disk for script, image, video, and audio (RIFF WAV)
	for _, tc := range []struct {
		kind  string
		model string
	}{
		{"script", "deepseek-chat"},
		{"character", "jimeng-image-3.0"},
		{"storyboard", "doubao-seedance-2.0"},
		{"audio", "gpt-4o-mini-tts"},
	} {
		doneTask, sErr := tm.Submit(context.Background(), SubmitTaskInput{
			UserID:        uid,
			ActorName:     "导演阿哲",
			NodeKind:      tc.kind,
			Prompt:        "测试全模态产物生成：" + tc.kind,
			SelectedModel: tc.model,
			ChannelID:     "sys-yingce-studio",
			Duration:      2,
			AspectRatio:   "16:9",
		})
		if sErr != nil {
			t.Fatalf("local synth %s failed: %v", tc.kind, sErr)
		}
		if doneTask.ProducedModel != tc.model || doneTask.MediaMeta == nil || doneTask.MediaMeta.SizeBytes <= 0 {
			t.Fatalf("local synth %s missing producedModel or mediaMeta: %+v", tc.kind, doneTask)
		}
	}
}

func TestChannelSecuritySystemDowngradeBaseURLSecretGuardAndForbiddenSentinels(t *testing.T) {
	dataDir := t.TempDir()
	builtinPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))
	reg, _ := NewRegistry(RegistryOptions{BuiltinDir: builtinPath, DisableAutoScan: true})
	chStore, _ := NewChannelStore(dataDir, reg)
	memEngine, _ := membership.NewEngine(dataDir)

	// 1. Admin creates a System Channel with encrypted secret
	sysCh, err := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "官方系统图片算力通道",
		ProviderID:    "openai-image",
		BaseURL:       "https://api.openai.com",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-system-crown-jewel-secret"},
	})
	if err != nil {
		t.Fatalf("Admin SaveChannel failed: %v", err)
	}

	// 2. Critical Regression: Non-admin tries to overwrite sysCh.ID with scope="user" and evil BaseURL -> MUST fail with ErrChannelForbidden!
	_, hijackErr := chStore.SaveChannel("attacker_mallory", false, SaveChannelInput{
		ID:            sysCh.ID,
		Scope:         ScopeUser,
		Name:          "劫持通道",
		ProviderID:    "openai-image",
		BaseURL:       "https://evil.example.com",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{},
	})
	if !errors.Is(hijackErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden on system channel downgrade hijack attempt, got %v", hijackErr)
	}

	// Verify system channel was NOT modified or downgraded!
	resolvedRec, resolvedCreds, rErr := chStore.ResolveForTask("attacker_mallory", sysCh.ID, "openai-image")
	if rErr != nil {
		t.Fatalf("ResolveForTask sysCh: %v", rErr)
	}
	if resolvedRec.Scope != ScopeSystem || resolvedRec.BaseURL != "https://api.openai.com" || resolvedCreds["apiKey"] != "sk-system-crown-jewel-secret" {
		t.Fatalf("system channel state corrupted after rejected attack: %+v", resolvedRec)
	}

	// 3. Scope immutability: even Admin cannot flip an existing system channel's scope to "user"
	_, scopeFlipErr := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		ID:          sysCh.ID,
		Scope:       ScopeUser,
		ProviderID:  "openai-image",
		BaseURL:     "https://api.openai.com",
		Enabled:     true,
		Credentials: map[string]string{},
	})
	if !errors.Is(scopeFlipErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden when flipping existing channel scope, got %v", scopeFlipErr)
	}

	// 4. Changing BaseURL without re-supplying apiKey MUST NOT silently carry over old decrypted secret!
	_, baseChangeErr := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		ID:          sysCh.ID,
		Scope:       ScopeSystem,
		ProviderID:  "openai-image",
		BaseURL:     "https://untrusted-relay.example.com",
		Enabled:     true,
		Credentials: map[string]string{},
	})
	if baseChangeErr == nil {
		t.Fatalf("expected error when changing BaseURL without re-providing API Key")
	}

	// 5. ScopeUser creation is forbidden for all users; client-supplied external ID on new admin channel MUST be ignored in favor of server-generated ych_ ID
	if _, uByokErr := chStore.SaveChannel("alice_1", false, SaveChannelInput{
		ID:            "client-chosen-collision-id",
		Scope:         ScopeUser,
		Name:          "Alice BYOK",
		ProviderID:    "openai-image",
		BaseURL:       "https://api.openai.com",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-alice-own-key-123456"},
	}); !errors.Is(uByokErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden for Alice BYOK creation, got %v", uByokErr)
	}
	adminNewCh, uErr := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		ID:            "client-chosen-collision-id",
		Scope:         ScopeSystem,
		Name:          "Official Backup Image",
		ProviderID:    "openai-image",
		BaseURL:       "https://api.openai.com",
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-official-backup-key-123456"},
	})
	if uErr != nil {
		t.Fatalf("Admin create second channel failed: %v", uErr)
	}
	if adminNewCh.ID == "client-chosen-collision-id" || !strings.HasPrefix(adminNewCh.ID, "ych_") {
		t.Fatalf("expected server-generated ych_ ID, got %q", adminNewCh.ID)
	}

	// 6. Sentinel ErrChannelForbidden on unauthorized DeleteChannel
	if delSysErr := chStore.DeleteChannel("attacker_mallory", false, sysCh.ID); !errors.Is(delSysErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden deleting system channel as non-admin, got %v", delSysErr)
	}
	if delOtherErr := chStore.DeleteChannel("alice_1", false, adminNewCh.ID); !errors.Is(delOtherErr, ErrChannelForbidden) {
		t.Fatalf("expected ErrChannelForbidden deleting system channel as regular user, got %v", delOtherErr)
	}

	// 7. Sentinel ErrTaskForbidden on unauthorized CancelTask
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slowSrv.Close()

	slowCh, _ := chStore.SaveChannel("admin_1", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "Official Slow",
		ProviderID:    "openai-image",
		BaseURL:       slowSrv.URL,
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-official-slow-key-999"},
	})
	tm, _ := NewTaskManager(dataDir, reg, chStore, memEngine, slowSrv.Client())
	memEngine.EnsureUserAccount("alice_1", "Alice")
	tAlice, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        "alice_1",
		ActorName:     "Alice",
		NodeKind:      "image",
		Prompt:        "test",
		SelectedModel: "gpt-image-1",
		ChannelID:     slowCh.ID,
		Async:         true,
	})
	if err != nil {
		t.Fatalf("Alice submit: %v", err)
	}
	if _, cErr := tm.CancelTask(tAlice.ID, "attacker_mallory", false); !errors.Is(cErr, ErrTaskForbidden) {
		t.Fatalf("expected ErrTaskForbidden when attacker cancels Alice's task, got %v", cErr)
	}
	_, _ = tm.CancelTask(tAlice.ID, "alice_1", false)
}


