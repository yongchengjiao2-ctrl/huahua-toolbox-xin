package huahua_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/huahua"
)

// fakeLedger 模拟 core-engine 官方网关的花花账本接口（/huahua/wallet、/huahua/quote）。
type fakeLedger struct {
	mu        sync.Mutex
	srv       *httptest.Server
	available int64
	payable   int64
	quotes    []huahua.QuoteRequest
	actors    []string
	auth      []string
}

func newFakeLedger(t *testing.T) *fakeLedger {
	f := &fakeLedger{available: 100_000_000, payable: 6_000_000}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.actors = append(f.actors, r.Header.Get(huahua.HeaderActingUser))
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/yingce/official-gateway/v1/huahua/wallet":
			now := time.Now()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"userId": r.Header.Get(huahua.HeaderActingUser), "availableMicros": f.available, "reservedMicros": 0,
				"planName": "首月免费", "billingEnabled": true, "rechargeUrl": "/?tool=recharge-center",
				"entries": []map[string]any{
					{"id": "l3", "type": "refund", "deltaMicros": 18_000_000, "note": "生成失败退回", "createdAt": now},
					{"id": "l2", "type": "settle", "deltaMicros": 0, "note": "结算", "createdAt": now},
					{"id": "l1", "type": "reserve", "deltaMicros": -6_000_000, "note": "任务预冻结 [image_gen]", "scene": "image_gen", "createdAt": now},
					{"id": "l0", "type": "grant_sub", "deltaMicros": 100_000_000, "note": "注册赠送", "createdAt": now},
				},
				"teams": []map[string]any{{"id": "team_1", "name": "A组", "poolAvailableMicros": 5_000_000}},
			})
		case "/api/v1/yingce/official-gateway/v1/huahua/quote":
			var q huahua.QuoteRequest
			_ = json.NewDecoder(r.Body).Decode(&q)
			f.quotes = append(f.quotes, q)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payableMicros": f.payable, "availableMicros": f.available, "sufficient": f.available >= f.payable,
				"quote": map[string]any{"waived": false, "ruleSummary": "实扣"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeLedger) syncRequest() huahua.SyncRequest {
	req := sampleSync()
	req.GatewayBaseURL = f.srv.URL + "/api/v1/yingce/official-gateway/v1"
	return req
}

func (f *fakeLedger) lastQuote(t *testing.T) huahua.QuoteRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.quotes) == 0 {
		t.Fatal("core-engine quote was not called")
	}
	return f.quotes[len(f.quotes)-1]
}

func TestCreditsWalletReadsHuahuaLedger(t *testing.T) {
	e := newTestEngine(t)
	f := newFakeLedger(t)
	e.sync(f.syncRequest())

	res := e.do(http.MethodGet, "/api/wallet?page=1&pageSize=30", alice.headers(), nil)
	if res.Status != http.StatusOK {
		t.Fatalf("wallet: %d %s", res.Status, res.Raw)
	}
	var w struct {
		Account struct {
			Available int64 `json:"availableMicrocredits"`
		} `json:"account"`
		Entries []struct {
			Type   string `json:"type"`
			Amount int64  `json:"amountMicrocredits"`
		} `json:"entries"`
		Total  int `json:"total"`
		Huahua struct {
			Source string `json:"source"`
		} `json:"huahua"`
	}
	res.decode(t, &w)
	if w.Account.Available != 100_000_000 || w.Huahua.Source != "huahua-ledger" {
		t.Fatalf("wallet should come from huahua ledger: %s", res.Raw)
	}
	types := []string{}
	for _, entry := range w.Entries {
		types = append(types, entry.Type)
	}
	if strings.Join(types, ",") != "refund,consume,membership_bonus" || w.Total != 3 {
		t.Fatalf("entries mapped wrong (settle rows hidden): %v", types)
	}
	f.mu.Lock()
	actor, auth := f.actors[len(f.actors)-1], f.auth[len(f.auth)-1]
	f.mu.Unlock()
	if actor != alice.uid || auth != "Bearer hhgw_test_gateway_key" {
		t.Fatalf("ledger call must carry huahua user and gateway key, got %q %q", actor, auth)
	}
	// 只看支出
	res = e.do(http.MethodGet, "/api/wallet?type=expenses", alice.headers(), nil)
	res.decode(t, &w)
	if len(w.Entries) != 1 || w.Entries[0].Type != "consume" || w.Entries[0].Amount != -6_000_000 {
		t.Fatalf("expenses filter: %s", res.Raw)
	}

	res = e.do(http.MethodGet, "/api/teams/credit-overview", alice.headers(), nil)
	if res.Status != http.StatusOK || !strings.Contains(res.Raw, `"availableMicrocredits":100000000`) {
		t.Fatalf("credit overview: %d %s", res.Status, res.Raw)
	}
}

func TestCreditsLedgerNotReadyBeforeSync(t *testing.T) {
	e := newTestEngine(t)
	res := e.do(http.MethodGet, "/api/wallet", alice.headers(), nil)
	if res.Status != http.StatusServiceUnavailable || !strings.Contains(res.Raw, huahua.ReasonLedgerUnavailable) {
		t.Fatalf("expected 503 before first sync, got %d %s", res.Status, res.Raw)
	}
}

func TestCreditsQuoteUsesHuahuaPricing(t *testing.T) {
	e := newTestEngine(t)
	f := newFakeLedger(t)
	result := e.sync(f.syncRequest())
	f.payable = 28_800_000

	res := e.do(http.MethodPost, "/api/model-catalog/quote", alice.headers(), map[string]any{
		"channelId": result.ChannelID, "modelKey": "doubao-seedance-2.0",
		"intent": map[string]any{"capability": "video", "options": map[string]any{"videoSeconds": "10", "vquality": "1080p", "size": "16:9"}, "inputs": map[string]int{"image": 1}},
	})
	if res.Status != http.StatusOK {
		t.Fatalf("quote: %d %s", res.Status, res.Raw)
	}
	var out struct {
		Quote map[string]any `json:"quote"`
	}
	res.decode(t, &out)
	if out.Quote["amountMicrocredits"].(float64) != 28_800_000 || out.Quote["huahuaSufficient"] != true {
		t.Fatalf("quote must be the huahua payable amount: %s", res.Raw)
	}
	q := f.lastQuote(t)
	if q.Kind != "video" || q.Model != "doubao-seedance-2.0" || q.Duration != 10 || q.Resolution != "1080p" || len(q.Images) != 1 {
		t.Fatalf("intent not mapped: %+v", q)
	}

	// 前台模型 huahua-<modelKey>
	var lm struct{ ID string }
	e.db.Table("logical_models").Select("id").Where("code = ?", huahua.LogicalModelCode("gpt-image-1")).Scan(&lm)
	if lm.ID == "" {
		t.Fatal("logical model not projected")
	}
	f.payable = 12_000_000
	res = e.do(http.MethodPost, "/api/models/"+lm.ID+"/quote", alice.headers(), map[string]any{"capability": "image", "options": map[string]any{"count": 2, "size": "1024x1024"}})
	res.decode(t, &out)
	if res.Status != http.StatusOK || out.Quote["amountMicrocredits"].(float64) != 12_000_000 {
		t.Fatalf("logical quote: %d %s", res.Status, res.Raw)
	}
	if q := f.lastQuote(t); q.Kind != "image" || q.Model != "gpt-image-1" || q.ImageCount != 2 || q.Resolution != "1024x1024" {
		t.Fatalf("image intent not mapped: %+v", q)
	}
}

func TestCreditsTaskPrecheckBlocksInsufficientBalance(t *testing.T) {
	e := newTestEngine(t)
	f := newFakeLedger(t)
	result := e.sync(f.syncRequest())
	f.available, f.payable = 3_000_000, 6_000_000

	body := map[string]any{
		"type": "canvas_image", "operation": "image", "prompt": "橘猫", "model": result.ChannelID + "::gpt-image-1",
		"input": map[string]any{"mode": "image", "prompt": "橘猫", "config": map[string]any{"channelId": result.ChannelID, "model": "gpt-image-1", "size": "1024x1024", "count": "1"}},
	}
	res := e.do(http.MethodPost, "/api/tasks", alice.headers(), body)
	if res.Status != http.StatusPaymentRequired || !strings.Contains(res.Raw, huahua.ReasonInsufficientCredits) {
		t.Fatalf("expected 402 insufficient credits, got %d %s", res.Status, res.Raw)
	}
	if !strings.Contains(res.Msg, "花花积分不足") || !strings.Contains(res.Msg, "充值中心") || !strings.Contains(res.Msg, "需要 6 积分") {
		t.Fatalf("expected Chinese hint with recharge guide, got %q", res.Msg)
	}
	var count int64
	e.db.Table("tasks").Count(&count)
	if count != 0 {
		t.Fatalf("blocked task must not be queued, got %d tasks", count)
	}

	// 余额足够时交给上游正常排队
	f.available = 100_000_000
	res = e.do(http.MethodPost, "/api/tasks", alice.headers(), body)
	if res.Status == http.StatusPaymentRequired {
		t.Fatalf("sufficient balance must not be blocked: %s", res.Raw)
	}
}

func TestCreditsEngineBillingStaysOff(t *testing.T) {
	e := newTestEngine(t)
	f := newFakeLedger(t)
	e.sync(f.syncRequest())
	res := e.do(http.MethodGet, "/api/features", alice.headers(), nil)
	if !strings.Contains(res.Raw, `"creditsEnabled":false`) {
		t.Fatalf("engine-internal credits must stay off (no double charging): %s", res.Raw)
	}
}

// 端到端发现：画布默认图片参数（1:1 · 自动）在同步后的 gpt-image-1 上能通过引擎参数校验（同步补了 defaultTier）。
func TestSyncedImageModelAcceptsCanvasDefaultSize(t *testing.T) {
	e := newTestEngine(t)
	f := newFakeLedger(t)
	result := e.sync(f.syncRequest())
	body := map[string]any{
		"type": "canvas_image", "operation": "image", "prompt": "橘猫", "model": result.ChannelID + "::gpt-image-1",
		"input": map[string]any{"mode": "image", "prompt": "橘猫", "config": map[string]any{
			"channelId": result.ChannelID, "model": "gpt-image-1", "size": "1:1", "count": "1",
			"imageParameters": map[string]any{"size": "1:1", "quality": "auto", "count": 1, "transparentBackground": false},
		}},
	}
	res := e.do(http.MethodPost, "/api/tasks", alice.headers(), body)
	if res.Status != http.StatusOK || strings.Contains(res.Raw, "像素尺寸映射") {
		t.Fatalf("canvas default image size must be accepted: %d %s", res.Status, res.Raw)
	}
	// 再同步一次（内容不变）不会丢掉 defaultTier
	e.sync(f.syncRequest())
	var raw struct{ CapabilityConfigJSON string }
	e.db.Table("channel_models").Select("capability_config_json").Where("channel_id = ? AND model_key = ?", result.ChannelID, "gpt-image-1").Scan(&raw)
	if !strings.Contains(raw.CapabilityConfigJSON, `"defaultTier":"1k"`) {
		t.Fatalf("defaultTier not persisted: %s", raw.CapabilityConfigJSON)
	}
}
