package yingce

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"huahua-toolbox/core-engine/internal/membership"
)

func TestBeforeAndAfterAPIConnectionNodesMatrix(t *testing.T) {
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
	pStore, err := NewPricingStore(dataDir)
	if err != nil {
		t.Fatalf("NewPricingStore: %v", err)
	}

	// 1. Before connecting any upstream API channel: stage must be "before_api", all 7 nodes sandbox
	mBefore := pStore.ComputeCanvasNodesMatrix(chStore, reg)
	if mBefore.ConnectionStage != "before_api" {
		t.Fatalf("expected before_api stage, got %q", mBefore.ConnectionStage)
	}
	if len(mBefore.Nodes) != 7 {
		t.Fatalf("expected 7 canvas node kinds, got %d", len(mBefore.Nodes))
	}
	for _, nd := range mBefore.Nodes {
		if nd.APIConnected {
			t.Fatalf("expected node %q apiConnected=false before API connected", nd.Kind)
		}
		if !nd.Visible {
			t.Fatalf("expected node %q visible=true under show_all_with_badge", nd.Kind)
		}
	}

	// 2. Switch policy to connected_only before API -> all nodes hidden
	if _, err := pStore.UpdateConfig(UpdatePricingInput{
		NodeDisplayPolicy: NodeDisplayConnectedOnly,
	}, "admin"); err != nil {
		t.Fatalf("pStore.UpdateConfig: %v", err)
	}
	mHidden := pStore.ComputeCanvasNodesMatrix(chStore, reg)
	for _, nd := range mHidden.Nodes {
		if nd.Visible {
			t.Fatalf("expected node %q visible=false under connected_only before API connection", nd.Kind)
		}
	}

	// 3. Connect an upstream Video API channel with custom bound models -> partial_api, storyboard & video light up!
	vidCh, err := chStore.SaveChannel("admin", true, SaveChannelInput{
		Scope:          ScopeSystem,
		Name:           "Seedance主力视频网关",
		ProviderID:     "a6api-seedance-video",
		BaseURL:        "https://api.example.com",
		Models:         []string{"doubao-seedance-2.0", "huahua-custom-video-x1"},
		RateMultiplier: 1.2,
		ExecutionMode:  "upstream",
		Enabled:        true,
		Credentials:    map[string]string{"apiKey": "sk-test-video-key"},
	})
	if err != nil {
		t.Fatalf("SaveChannel video: %v", err)
	}

	mPartial := pStore.ComputeCanvasNodesMatrix(chStore, reg)
	if mPartial.ConnectionStage != "partial_api" {
		t.Fatalf("expected partial_api stage, got %q", mPartial.ConnectionStage)
	}
	for _, nd := range mPartial.Nodes {
		if nd.Kind == "storyboard" || nd.Kind == "video" {
			if !nd.APIConnected || !nd.Visible {
				t.Fatalf("expected %s apiConnected=true and visible=true after video API connected", nd.Kind)
			}
		} else if nd.Visible {
			t.Fatalf("expected unconnected node %s visible=false under connected_only", nd.Kind)
		}
	}
	// Custom channel model must be auto-surfaced onto matrix models
	foundCustom := false
	for _, mod := range mPartial.Models {
		if mod.ModelID == "huahua-custom-video-x1" && mod.APIConnected {
			foundCustom = true
			break
		}
	}
	if !foundCustom {
		t.Fatalf("expected channel-bound custom model huahua-custom-video-x1 to appear as apiConnected")
	}

	// 4. Disable the video channel -> reverts cleanly to before_api
	if _, err := chStore.SetChannelEnabled("admin", true, vidCh.ID, false); err != nil {
		t.Fatalf("SetChannelEnabled false: %v", err)
	}
	mReverted := pStore.ComputeCanvasNodesMatrix(chStore, reg)
	if mReverted.ConnectionStage != "before_api" {
		t.Fatalf("expected revert to before_api after disabling channel, got %q", mReverted.ConnectionStage)
	}
}

func TestMultiModeAndMultiRuleCreditPricing(t *testing.T) {
	dataDir := t.TempDir()
	pStore, err := NewPricingStore(dataDir)
	if err != nil {
		t.Fatalf("NewPricingStore: %v", err)
	}

	// 1. Smart Dual Mode: local_synth (before API) waives to 0 payable points while computing formal price
	qSandbox := pStore.EstimateQuote(QuoteInput{
		NodeKind:      "storyboard",
		SelectedModel: "doubao-seedance-2.0",
		GenMode:       "flf_control", // +5 pts on doubao-seedance-2.0
		Resolution:    "1080p",       // x1.6
		DurationSec:   10,            // 10s / 5s = x2
		GenerateAudio: true,          // +6 pts
		ExecutionMode: "local_synth",
	})
	// Base 15 * 2 (10s) * 1.6 (1080p) = 48; + 4 (flf_control) + 5 (audio) = 57 formal points
	if qSandbox.FormalPoints != 57 {
		t.Fatalf("expected formalPoints=57 for 10s 1080p flf+audio Seedance 2.0, got %v", qSandbox.FormalPoints)
	}
	if !qSandbox.Waived || qSandbox.PayablePoints != 0 {
		t.Fatalf("expected SmartDual local_synth to waive payablePoints=0, got payable=%v waived=%v", qSandbox.PayablePoints, qSandbox.Waived)
	}

	// 2. Smart Dual Mode: upstream (after API connected) with 1.2x channel rate & 80% VIP discount (8000 bps)
	qProd := pStore.EstimateQuote(QuoteInput{
		NodeKind:              "storyboard",
		SelectedModel:         "doubao-seedance-2.0",
		GenMode:               "flf_control",
		Resolution:            "1080p",
		DurationSec:           10,
		GenerateAudio:         true,
		ExecutionMode:         "upstream",
		ChannelRateMultiplier: 1.2,  // 57 * 1.2 = 68.4
		DiscountBps:           8000, // 80% of 68.4 = 54.72
	})
	if qProd.Waived || qProd.FormalPoints != 68.4 || qProd.PayablePoints != 54.72 {
		t.Fatalf("unexpected upstream quote: formal=%v payable=%v waived=%v", qProd.FormalPoints, qProd.PayablePoints, qProd.Waived)
	}

	// 3. Multi-dimensional Image Quote: gpt-image-1 (base 6) at 2K (x1.5) + character_sheet (+2) * 2 images
	qImg := pStore.EstimateQuote(QuoteInput{
		NodeKind:      "character",
		SelectedModel: "gpt-image-1",
		GenMode:       "character_sheet",
		Resolution:    "2k",
		ImageCount:    2,
		ExecutionMode: "upstream",
	})
	if qImg.PayablePoints <= 18 {
		t.Fatalf("expected multi-image 2K character_sheet quote > 18 points, got %v", qImg.PayablePoints)
	}

	// 4. Flat Per Node Mode: ignores duration/resolution multipliers
	if _, err := pStore.UpdateConfig(UpdatePricingInput{
		BillingMode: BillingModeFlatPerNode,
		FlatRates:   &FlatNodeRates{TextPoints: 3, ImagePoints: 8, VideoPoints: 22, AudioPoints: 4},
	}, "admin"); err != nil {
		t.Fatalf("update flat mode: %v", err)
	}
	qFlat := pStore.EstimateQuote(QuoteInput{
		NodeKind:      "video",
		SelectedModel: "sora-2",
		Resolution:    "1080p",
		DurationSec:   15,
		ExecutionMode: "upstream",
	})
	if qFlat.PayablePoints != 22 {
		t.Fatalf("expected flat video rate 22, got %v", qFlat.PayablePoints)
	}

	// 5. Preview Free Mode: waives even on upstream
	_, _ = pStore.UpdateConfig(UpdatePricingInput{BillingMode: BillingModePreviewFree}, "admin")
	qFree := pStore.EstimateQuote(QuoteInput{
		NodeKind:      "video",
		SelectedModel: "doubao-seedance-2.0",
		ExecutionMode: "upstream",
	})
	if !qFree.Waived || qFree.PayablePoints != 0 {
		t.Fatalf("expected preview_free to waive upstream charge, got payable=%v", qFree.PayablePoints)
	}

	// 6. Live Admin Price Tuning & Persistence across restart ("最后再做费用调整")
	curCfg := pStore.GetConfig()
	for i := range curCfg.ModelRules {
		if curCfg.ModelRules[i].ModelID == "gpt-image-1" {
			curCfg.ModelRules[i].BasePoints = 9
		}
	}
	if _, err := pStore.UpdateConfig(UpdatePricingInput{
		BillingMode: BillingModeEnforced,
		ModelRules:  curCfg.ModelRules,
	}, "station-master"); err != nil {
		t.Fatalf("save tuned price: %v", err)
	}
	reloaded, err := NewPricingStore(dataDir)
	if err != nil {
		t.Fatalf("reload PricingStore: %v", err)
	}
	qTuned := reloaded.EstimateQuote(QuoteInput{
		NodeKind:      "image",
		SelectedModel: "gpt-image-1",
		Resolution:    "1k",
		ImageCount:    1,
		ExecutionMode: "local_synth",
	})
	if qTuned.PayablePoints != 9 {
		t.Fatalf("expected tuned enforced gpt-image-1 basePoints=9 after reload, got %v", qTuned.PayablePoints)
	}
}

func TestTaskManagerSmartDualWaiverAndEnforcedSettlement(t *testing.T) {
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
	memEngine, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	pStore, err := NewPricingStore(dataDir)
	if err != nil {
		t.Fatalf("NewPricingStore: %v", err)
	}

	tinyPNG, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(tinyPNG)}},
		})
	}))
	defer upstream.Close()

	tm, err := NewTaskManager(dataDir, reg, chStore, memEngine, upstream.Client())
	if err != nil {
		t.Fatalf("NewTaskManager: %v", err)
	}
	tm.SetPricingStore(pStore)

	userID := "creator_unified_wallet"
	startWallet := memEngine.EnsureUserAccount(userID, "漫剧主创")
	startMicros := startWallet.TotalAvailableMicros()

	// Phase A: Before API connected -> SmartDual sandbox waives credit deduction (0 micros deducted!)
	sandboxTask, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        userID,
		ActorName:     "漫剧主创",
		NodeKind:      "character",
		Prompt:        "白衣剑客角色三视图",
		SelectedModel: "gpt-image-1",
		GenMode:       "character_sheet",
		Resolution:    "2k",
	})
	if err != nil {
		t.Fatalf("Submit sandbox task: %v", err)
	}
	if sandboxTask.BillingQuote == nil || !sandboxTask.BillingQuote.Waived || sandboxTask.BillingQuote.PayablePoints != 0 {
		t.Fatalf("expected waived sandbox quote before API connection, got %+v", sandboxTask.BillingQuote)
	}
	afterSandbox, _, _, _ := memEngine.GetState(userID)
	if afterSandbox.TotalAvailableMicros() != startMicros {
		t.Fatalf("expected 0 credits deducted before API connection, start=%d after=%d", startMicros, afterSandbox.TotalAvailableMicros())
	}

	// Phase B: Connect upstream API channel -> SmartDual automatically enforces multi-rule billing (2K x1.5 + character_sheet +2 = 11 pts)
	_, err = chStore.SaveChannel("admin", true, SaveChannelInput{
		Scope:         ScopeSystem,
		Name:          "官方生图网关",
		ProviderID:    "openai-image",
		BaseURL:       upstream.URL,
		Models:        []string{"gpt-image-1"},
		ExecutionMode: "upstream",
		Enabled:       true,
		Credentials:   map[string]string{"apiKey": "sk-prod-key"},
	})
	if err != nil {
		t.Fatalf("SaveChannel: %v", err)
	}

	prodTask, err := tm.Submit(context.Background(), SubmitTaskInput{
		UserID:        userID,
		ActorName:     "漫剧主创",
		NodeKind:      "character",
		Prompt:        "白衣剑客角色三视图正式出图",
		SelectedModel: "gpt-image-1",
		GenMode:       "character_sheet",
		Resolution:    "2k",
		ImageCount:    1,
	})
	if err != nil {
		t.Fatalf("Submit prod task: %v", err)
	}
	if prodTask.BillingQuote == nil || prodTask.BillingQuote.PayablePoints != 11 {
		t.Fatalf("expected payablePoints=11 (6*1.5 + 2), got quote=%+v", prodTask.BillingQuote)
	}
	afterProd, _, _, _ := memEngine.GetState(userID)
	expectedDeducted := int64(11) * membership.MicrocreditScale
	if startMicros-afterProd.TotalAvailableMicros() != expectedDeducted {
		t.Fatalf("expected unified wallet deduction of %d micros (11 pts), got %d", expectedDeducted, startMicros-afterProd.TotalAvailableMicros())
	}
}
