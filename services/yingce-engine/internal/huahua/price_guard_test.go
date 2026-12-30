package huahua_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"yingce/backend/internal/huahua"
)

// priceGateway 模拟官方网关的报价、价格状态和生成；价格和「用户是否已确认」可以随时改。
type priceGateway struct {
	mu      sync.Mutex
	srv     *httptest.Server
	payable int64
	acked   bool
	caps    []string // 每次生成请求带来的上限
	confirm []string
}

func newPriceGateway(t *testing.T) *priceGateway {
	g := &priceGateway{payable: 6_000_000, acked: true}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		state := map[string]any{"billingEnabled": true, "epoch": 3, "acked": g.acked, "version": "v"}
		switch path := strings.TrimPrefix(r.URL.Path, "/api/v1/yingce/official-gateway/v1"); path {
		case "/huahua/quote":
			_ = json.NewEncoder(w).Encode(map[string]any{"payableMicros": g.payable, "availableMicros": 1_000_000_000, "sufficient": true, "priceAcked": g.acked})
		case "/huahua/price-state":
			_ = json.NewEncoder(w).Encode(state)
		case "/huahua/price-ack":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["epoch"] != float64(3) {
				w.WriteHeader(http.StatusConflict)
				return
			}
			g.acked, state["acked"] = true, true
			_ = json.NewEncoder(w).Encode(state)
		default:
			g.caps = append(g.caps, r.Header.Get("X-Huahua-Max-Charge"))
			g.confirm = append(g.confirm, r.Header.Get("X-Huahua-Price-Confirm"))
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"huahua_price_changed","message":"价格已更新，这次要用 9 积分。没有开始生成，也没有扣费；请确认后再点一次生成"}}`))
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *priceGateway) set(payable int64, acked bool) {
	g.mu.Lock()
	g.payable, g.acked = payable, acked
	g.mu.Unlock()
}

func (g *priceGateway) generations() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.caps...)
}

type priceEnv struct {
	*testEngine
	t       *testing.T
	g       *priceGateway
	channel string
}

func newPriceEnv(t *testing.T) *priceEnv {
	e, g := newTestEngine(t), newPriceGateway(t)
	req := sampleSync()
	req.GatewayBaseURL = g.srv.URL + "/api/v1/yingce/official-gateway/v1"
	return &priceEnv{e, t, g, e.sync(req).ChannelID}
}

func (e *priceEnv) quote(capability, modelKey string, options map[string]any) (key string, amount int64) {
	e.t.Helper()
	res := e.do(http.MethodPost, "/api/model-catalog/quote", alice.headers(), map[string]any{"channelId": e.channel, "modelKey": modelKey, "intent": map[string]any{"capability": capability, "options": options}})
	var out struct {
		Quote struct {
			Key    string `json:"huahuaQuoteKey"`
			Amount int64  `json:"amountMicrocredits"`
		} `json:"quote"`
	}
	res.decode(e.t, &out)
	if out.Quote.Key == "" {
		e.t.Fatalf("报价没有标识: %s", res.Raw)
	}
	return out.Quote.Key, out.Quote.Amount
}

func (e *priceEnv) post(path, seen string, body any) response {
	h := alice.headers()
	if seen != "" {
		h.Set(huahua.HeaderSeenQuotes, seen)
	}
	return e.do(http.MethodPost, path, h, body)
}

func (e *priceEnv) tasks() (n int64) {
	e.db.Table("tasks").Count(&n)
	return
}

func isPriceChanged(r response) bool {
	return r.Status == http.StatusUnprocessableEntity && strings.Contains(r.Raw, huahua.ReasonPriceChanged)
}

// 看到的比实际少就不建任务；相等或更便宜照常，并把看到的价格一路带到网关冻结之前。
func TestPriceGuardTaskCap(t *testing.T) {
	e := newPriceEnv(t)
	body := mediaTaskBody(e.channel, "image", "gpt-image-1", "橘猫")
	config := body["input"].(map[string]any)["config"].(map[string]any)
	e.g.set(0, true)
	key, zero := e.quote("image", "gpt-image-1", config)
	if zero != 0 {
		t.Fatal(zero)
	}
	e.g.set(6_000_000, true)
	res := e.post("/api/tasks", key+":0", body)
	var data struct {
		Required int64  `json:"requiredMicrocredits"`
		Key      string `json:"quoteKey"`
	}
	res.decode(t, &data)
	if !isPriceChanged(res) || data.Required != 6_000_000 || data.Key != key || !strings.Contains(res.Msg, "6 积分") || e.tasks() != 0 {
		t.Fatalf("%d %s", res.Status, res.Raw)
	}
	// 用户在别的参数上看到的报价不算数；还没确认时照样拒绝
	e.g.set(6_000_000, false)
	if res = e.post("/api/tasks", "ffff:99000000", body); !isPriceChanged(res) {
		t.Fatalf("%d %s", res.Status, res.Raw)
	}
	// 看到了新价格：放行，哪怕没点过确认
	startWorker(t, e.svc)
	for _, seen := range []int64{6_000_000, 20_000_000} {
		if res = e.post("/api/tasks", fmt.Sprintf("x:1,%s:%d", key, seen), body); res.Status != http.StatusOK {
			t.Fatalf("seen=%d: %d %s", seen, res.Status, res.Raw)
		}
		var task struct{ ID string }
		res.decode(t, &task)
		status, msg := waitTask(t, e.testEngine, task.ID)
		// 排队期间又涨价：网关拒绝，用户看到原话，不自动重试
		if status != "failed" || !strings.Contains(msg, "这次要用 9 积分") {
			t.Fatalf("%s %q", status, msg)
		}
		caps := e.g.generations()
		if caps[len(caps)-1] != fmt.Sprint(seen) {
			t.Fatalf("网关收到的上限 %v，应为 %d", caps, seen)
		}
	}
	if caps := e.g.generations(); len(caps) != 2 {
		t.Fatalf("价格变化不应自动重试: %v", caps)
	}

	// 重试按这次看到的价格重新核对
	var id string
	e.db.Table("tasks").Select("id").Where("status = ?", "failed").Limit(1).Scan(&id)
	e.g.set(9_000_000, true)
	if res = e.post("/api/tasks/"+id+"/retry", key+":6000000", nil); !isPriceChanged(res) {
		t.Fatalf("%d %s", res.Status, res.Raw)
	}
	if res = e.post("/api/tasks/"+id+"/retry", key+":9000000", nil); res.Status != http.StatusOK {
		t.Fatalf("%d %s", res.Status, res.Raw)
	}
	waitTask(t, e.testEngine, id)
	if caps := e.g.generations(); caps[len(caps)-1] != "9000000" {
		t.Fatalf("重试应带新的上限: %v", caps)
	}
}

// 画布节点按「1 张」询价、任务带 count=1；视频带时长、清晰度。两边算出的标识必须一致，否则上限不起作用。
func TestPriceGuardKeysMatch(t *testing.T) {
	e := newPriceEnv(t)
	for _, c := range []struct {
		kind, model  string
		quoted, sent map[string]any
	}{
		{"image", "gpt-image-1", map[string]any{"size": "1024x1024", "quality": "high", "count": 1}, map[string]any{"size": "1024x1024", "quality": "high", "count": "1"}},
		{"image", "gpt-image-1", map[string]any{"size": "1024x1024", "count": 1}, map[string]any{"size": "1024x1024"}},
		{"video", "doubao-seedance-2.0", map[string]any{"vquality": "1080P", "videoSeconds": "10"}, map[string]any{"vquality": "1080p", "videoSeconds": "10", "size": "16:9"}},
		{"audio", "tts-timed", map[string]any{"durationSec": "90s"}, map[string]any{"videoSeconds": "6", "audioSeconds": 90}},
	} {
		key, amount := e.quote(c.kind, c.model, c.quoted)
		body := mediaTaskBody(e.channel, c.kind, c.model, "猫")
		c.sent["channelId"], c.sent["model"] = e.channel, c.model
		body["input"].(map[string]any)["config"] = c.sent
		if res := e.post("/api/tasks", fmt.Sprintf("%s:%d", key, amount-1), body); !isPriceChanged(res) {
			t.Fatalf("%s %v: 标识没对上，%d %s", c.kind, c.quoted, res.Status, res.Raw)
		}
	}
	// 参数不同，标识不同
	a, _ := e.quote("video", "doubao-seedance-2.0", map[string]any{"videoSeconds": "5"})
	b, _ := e.quote("video", "doubao-seedance-2.0", map[string]any{"videoSeconds": "10"})
	if a == b {
		t.Fatal("不同时长不能共用报价")
	}
}

// 没有逐次报价的入口：确认前直接拒绝，确认后放行（后面的业务校验不归这里管）。
func TestPriceGuardStartsNeedConfirm(t *testing.T) {
	e := newPriceEnv(t)
	text := mediaTaskBody(e.channel, "text", "gpt-4.1", "写一句旁白")
	starts := []string{"/api/agent/runs", "/api/agent/runs/r1/messages", "/api/agent/runs/r1/approvals/a1/decision", "/api/agent/generate", "/api/workbench/tasks",
		"/api/creation-runs/c1/execute", "/api/dramas/d1/start", "/api/dramas/d1/retry-failed", "/api/dramas/d1/retry-failed/media", "/api/dramas/d1/chapters/produce", "/api/dramas/d1/media/release",
		"/api/dramas/d1/cast/regenerate-all", "/api/dramas/d1/cast/c1/regenerate", "/api/dramas/d1/episodes/e1/approve", "/api/dramas/d1/episodes/e1/segments/generate",
		"/api/dramas/d1/episodes/e1/segments/0/reprocess", "/api/ecommerce/projects/p1/tasks", "/api/ecommerce/creative-directions"}
	e.g.set(2_000_000, false)
	for _, path := range starts {
		if res := e.post(path, "", map[string]any{}); !isPriceChanged(res) {
			t.Errorf("%s: %d %s", path, res.Status, res.Raw)
		}
	}
	if res := e.post("/api/tasks", "", text); !isPriceChanged(res) || e.tasks() != 0 {
		t.Fatalf("文本: %d %s", res.Status, res.Raw)
	}
	for _, path := range []string{"/api/dramas/estimate", "/api/dramas/d1/pause", "/api/agent/runs/r1/cancel"} {
		if res := e.post(path, "", map[string]any{}); isPriceChanged(res) {
			t.Errorf("%s 不花积分，不应拦", path)
		}
	}
	res := e.do(http.MethodGet, "/api/huahua/price-state", alice.headers(), nil)
	if !strings.Contains(res.Raw, `"acked":false`) {
		t.Fatal(res.Raw)
	}
	if res = e.post("/api/huahua/price-ack", "", map[string]any{"epoch": 2}); res.Status != http.StatusConflict {
		t.Fatalf("旧的一期: %d", res.Status)
	}
	if res = e.post("/api/huahua/price-ack", "", map[string]any{"epoch": 3}); res.Status != http.StatusOK {
		t.Fatalf("%d %s", res.Status, res.Raw)
	}
	for _, path := range starts {
		if res := e.post(path, "", map[string]any{}); isPriceChanged(res) {
			t.Errorf("确认后仍被拦: %s", path)
		}
	}
	startWorker(t, e.svc)
	res = e.post("/api/tasks", "", text)
	if res.Status != http.StatusOK {
		t.Fatalf("%d %s", res.Status, res.Raw)
	}
	var task struct{ ID string }
	res.decode(t, &task)
	waitTask(t, e.testEngine, task.ID)
	e.g.mu.Lock()
	defer e.g.mu.Unlock()
	if len(e.g.caps) != 1 || e.g.caps[0] != "" || e.g.confirm[0] != "explicit" {
		t.Fatalf("文本不带上限，但要声明有确认按钮: %v %v", e.g.caps, e.g.confirm)
	}
}
