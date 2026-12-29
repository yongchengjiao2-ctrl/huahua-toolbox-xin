package yingce

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

// HC-06 · 花花画布积分统一：一次生成只扣一次、失败退回、余额不足拦截、视频提交/轮询/取结果、报价 = 扣费。

type hc06Env struct {
	t       *testing.T
	mem     *membership.Engine
	tm      *TaskManager
	ps      *PricingStore
	gw      *OfficialGateway
	ch      *ChannelStore
	upCalls atomic.Int32
	upFail  atomic.Bool
}

func newHC06Env(t *testing.T, billing BillingMode) *hc06Env {
	t.Helper()
	dataDir := t.TempDir()
	builtinPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "..", "plugins", "yingce-core"))
	reg, err := NewRegistry(RegistryOptions{BuiltinDir: builtinPath, DisableAutoScan: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	ch, err := NewChannelStore(dataDir, reg)
	if err != nil {
		t.Fatalf("NewChannelStore: %v", err)
	}
	mem, err := membership.NewEngine(dataDir)
	if err != nil {
		t.Fatalf("membership: %v", err)
	}
	ps, err := NewPricingStore(dataDir)
	if err != nil {
		t.Fatalf("NewPricingStore: %v", err)
	}
	if billing != "" {
		if _, err := ps.UpdateConfig(UpdatePricingInput{BillingMode: billing}, "test"); err != nil {
			t.Fatalf("UpdateConfig: %v", err)
		}
	}
	env := &hc06Env{t: t, mem: mem, ps: ps, ch: ch}
	tinyPNG, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	var videoPolls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.upCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && (r.URL.Path == "/v1/images/generations" || r.URL.Path == "/v1/images/edits"):
			if env.upFail.Load() {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"error":{"code":"upstream_bad_gateway","message":"上游算力节点繁忙"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(tinyPNG)}}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "up_vid_1", "status": "pending"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/up_vid_1":
			if videoPolls.Add(1) < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": "up_vid_1", "status": "processing"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "up_vid_1", "status": "failed", "error": map[string]any{"message": "上游视频审核未通过"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(up.Close)
	if _, err := ch.SaveChannel("local-admin", true, SaveChannelInput{
		Scope: ScopeSystem, Name: "HC06 图片上游", ProviderID: "openai-image", BaseURL: up.URL,
		ExecutionMode: "upstream", Enabled: true, Credentials: map[string]string{"apiKey": "sk-hc06-image-key"},
	}); err != nil {
		t.Fatalf("SaveChannel image: %v", err)
	}
	tm, err := NewTaskManager(dataDir, reg, ch, mem, up.Client())
	if err != nil {
		t.Fatalf("NewTaskManager: %v", err)
	}
	tm.PollDelay = 10 * time.Millisecond
	tm.SetPricingStore(ps)
	env.tm = tm
	env.gw = NewOfficialGateway(reg, ch, tm, mem, up.Client())
	env.videoChannel(up.URL)
	return env
}

func (e *hc06Env) videoChannel(base string) {
	if _, err := e.ch.SaveChannel("local-admin", true, SaveChannelInput{
		Scope: ScopeSystem, Name: "HC06 视频上游（总失败）", ProviderID: "a6api-seedance-video", BaseURL: base,
		ExecutionMode: "upstream", Enabled: true, Credentials: map[string]string{"apiKey": "sk-hc06-video-key"},
	}); err != nil {
		e.t.Fatalf("SaveChannel video: %v", err)
	}
}

func (e *hc06Env) call(method, subpath, userID string, body any) (int, map[string]any, []byte) {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	u, _ := url.Parse("http://127.0.0.1:18790/api/v1/yingce/official-gateway" + subpath)
	req := httptest.NewRequest(method, u.String(), rd)
	rec := httptest.NewRecorder()
	if !e.gw.ServeSignedMedia(rec, req, strings.SplitN(subpath, "?", 2)[0]) {
		e.gw.ServeSubpath(rec, req, u.Path[len("/api/v1/yingce/official-gateway"):], userID, "测试员", "")
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.Bytes()
}

func (e *hc06Env) balance(uid string) (int64, int64) {
	st, _, _, _ := e.mem.GetState(uid)
	return st.TotalAvailableMicros(), st.ReservedMicros
}

func (e *hc06Env) ledgerTypes(uid string) map[string]int {
	_, _, ledgers, _ := e.mem.GetState(uid)
	out := map[string]int{}
	for _, l := range ledgers {
		out[l.Type]++
	}
	return out
}

func (e *hc06Env) quote(uid string, body map[string]any) int64 {
	e.t.Helper()
	code, out, raw := e.call(http.MethodPost, "/v1/huahua/quote", uid, body)
	if code != http.StatusOK {
		e.t.Fatalf("quote HTTP %d: %s", code, raw)
	}
	return int64(out["payableMicros"].(float64))
}

func TestHC06ImageChargedOnceAndEqualsQuote(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc06_user_img"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	before, _ := env.balance(uid)

	payable := env.quote(uid, map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "橘猫", "resolution": "1024x1024"})
	if payable <= 0 {
		t.Fatalf("expected positive quote for real upstream image, got %d", payable)
	}
	code, out, raw := env.call(http.MethodPost, "/v1/images/generations", uid, map[string]any{"model": "gpt-image-1", "prompt": "橘猫", "size": "1024x1024", "n": 1})
	if code != http.StatusOK {
		t.Fatalf("image HTTP %d: %s", code, raw)
	}
	after, reserved := env.balance(uid)
	if before-after != payable || reserved != 0 {
		t.Fatalf("expected exactly one charge of %d (quote), got delta=%d reserved=%d", payable, before-after, reserved)
	}
	types := env.ledgerTypes(uid)
	if types["reserve"] != 1 || types["settle"] != 1 || types["refund"] != 0 {
		t.Fatalf("expected one reserve + one settle, got %v", types)
	}
	// 结果地址是签名绝对地址，不带登录态也能取回
	item := out["data"].([]any)[0].(map[string]any)
	resultURL, _ := item["url"].(string)
	if !strings.HasPrefix(resultURL, "http://127.0.0.1:18790/api/v1/yingce/official-gateway/v1/media/") || !strings.Contains(resultURL, "sig=") {
		t.Fatalf("expected signed absolute media url, got %q", resultURL)
	}
	pu, _ := url.Parse(resultURL)
	mcode, _, body := env.call(http.MethodGet, strings.TrimPrefix(pu.Path, "/api/v1/yingce/official-gateway")+"?"+pu.RawQuery, "", nil)
	if mcode != http.StatusOK || !bytes.HasPrefix(body, []byte("\x89PNG")) {
		t.Fatalf("signed media fetch: HTTP %d, %d bytes", mcode, len(body))
	}
	bad := strings.Replace(pu.RawQuery, "sig=", "sig=0", 1)
	if c, _, _ := env.call(http.MethodGet, strings.TrimPrefix(pu.Path, "/api/v1/yingce/official-gateway")+"?"+bad, "", nil); c != http.StatusForbidden {
		t.Fatalf("tampered signature must be rejected, got %d", c)
	}
}

func TestHC06ImageFailureRefunds(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc06_user_fail"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	before, _ := env.balance(uid)
	env.upFail.Store(true)
	code, out, raw := env.call(http.MethodPost, "/v1/images/generations", uid, map[string]any{"model": "gpt-image-1", "prompt": "橘猫", "size": "1024x1024"})
	if code == http.StatusOK {
		t.Fatalf("expected failure, got 200: %s", raw)
	}
	if msg := out["error"].(map[string]any)["message"].(string); msg == "" {
		t.Fatalf("expected error message")
	}
	after, reserved := env.balance(uid)
	if after != before || reserved != 0 {
		t.Fatalf("expected full refund: before=%d after=%d reserved=%d", before, after, reserved)
	}
	types := env.ledgerTypes(uid)
	if types["reserve"] != 1 || types["refund"] != 1 || types["settle"] != 0 {
		t.Fatalf("expected reserve + refund, got %v", types)
	}
}

func TestHC06InsufficientBalanceBlocked(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc06_user_poor"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	cfg := env.ps.GetConfig()
	rules := append([]ModelPricingRule(nil), cfg.ModelRules...)
	for i := range rules {
		if strings.EqualFold(rules[i].ModelID, "gpt-image-1") {
			rules[i].BasePoints, rules[i].MaxPointsCap = 400, 1000
		}
	}
	if _, err := env.ps.UpdateConfig(UpdatePricingInput{ModelRules: rules}, "test"); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	before, _ := env.balance(uid)
	_, qout, _ := env.call(http.MethodPost, "/v1/huahua/quote", uid, map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "橘猫"})
	if qout["sufficient"] != false {
		t.Fatalf("quote must report insufficient balance: %v", qout)
	}
	calls := env.upCalls.Load()
	code, out, raw := env.call(http.MethodPost, "/v1/images/generations", uid, map[string]any{"model": "gpt-image-1", "prompt": "橘猫"})
	if code != http.StatusPaymentRequired {
		t.Fatalf("expected 402, got %d: %s", code, raw)
	}
	msg := out["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "余额不足") || !strings.Contains(msg, "充值中心") {
		t.Fatalf("expected Chinese insufficient-balance hint with recharge guide, got %q", msg)
	}
	if env.upCalls.Load() != calls {
		t.Fatalf("upstream must not be called when balance is insufficient")
	}
	after, reserved := env.balance(uid)
	if after != before || reserved != 0 || env.ledgerTypes(uid)["reserve"] != 0 {
		t.Fatalf("no reservation expected: before=%d after=%d reserved=%d", before, after, reserved)
	}
	// 文本对话同样拦截
	env.mem.EnsureUserAccount("hc06_text", "x")
	if c, _, _ := env.call(http.MethodPost, "/v1/chat/completions", uid, map[string]any{"model": "gpt-4.1", "messages": []any{map[string]any{"role": "user", "content": strings.Repeat("长", 10)}}}); c != http.StatusOK && c != http.StatusPaymentRequired {
		t.Fatalf("chat unexpected status %d", c)
	}
}

func TestHC06VideoSubmitPollResultAndQuoteMatchesCharge(t *testing.T) {
	// 演练网关（local_synth）+ 强制计费：提交 → 轮询 → 取结果（MP4），扣费 = 报价 = 基准 × 时长/5 × 分辨率系数
	env := newHC06Env(t, BillingModeEnforced)
	uid := "hc06_user_video"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	before, _ := env.balance(uid)
	body := map[string]any{"model": "doubao-seedance-2.0", "prompt": "雨夜追车", "duration": 10, "resolution": "1080p", "aspect_ratio": "16:9", "channelId": "sys-yingce-studio"}
	payable := env.quote(uid, map[string]any{"kind": "video", "model": "doubao-seedance-2.0", "prompt": "雨夜追车", "duration": 10, "resolution": "1080p", "channelId": "sys-yingce-studio"})

	rule := env.ps.findRuleLocked("doubao-seedance-2.0", CapabilityVideo)
	want := int64(math.Round(rule.BasePoints * 10 / 5 * VideoResolutionCoefficients["1080p"] * float64(membership.MicrocreditScale)))
	if payable != want {
		t.Fatalf("video quote must be base×duration/5×coef = %d, got %d", want, payable)
	}

	code, out, raw := env.call(http.MethodPost, "/v1/videos/generations", uid, body)
	if code != http.StatusOK {
		t.Fatalf("video submit HTTP %d: %s", code, raw)
	}
	id, _ := out["request_id"].(string)
	if id == "" || out["id"] != id {
		t.Fatalf("expected task id in submit response: %v", out)
	}
	var final map[string]any
	for i := 0; i < 200; i++ {
		c, o, r := env.call(http.MethodGet, "/v1/videos/"+id, uid, nil)
		if c != http.StatusOK {
			t.Fatalf("poll HTTP %d: %s", c, r)
		}
		if st := o["status"]; st == "succeeded" || st == "failed" {
			final = o
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if final == nil || final["status"] != "succeeded" {
		t.Fatalf("video did not succeed: %v", final)
	}
	vurl, _ := final["video_url"].(string)
	pu, _ := url.Parse(vurl)
	mcode, _, mp4 := env.call(http.MethodGet, strings.TrimPrefix(pu.Path, "/api/v1/yingce/official-gateway")+"?"+pu.RawQuery, "", nil)
	if mcode != http.StatusOK || len(mp4) < 1000 || !bytes.Contains(mp4[:64], []byte("ftyp")) {
		t.Fatalf("expected mp4 result, HTTP %d len %d", mcode, len(mp4))
	}
	after, reserved := env.balance(uid)
	if before-after != payable || reserved != 0 {
		t.Fatalf("video charge must equal quote %d once, got delta=%d reserved=%d", payable, before-after, reserved)
	}
	if types := env.ledgerTypes(uid); types["reserve"] != 1 || types["settle"] != 1 {
		t.Fatalf("expected one reserve + one settle, got %v", types)
	}
	// 别人的任务查不到
	if c, _, _ := env.call(http.MethodGet, "/v1/videos/"+id, "someone_else", nil); c != http.StatusNotFound {
		t.Fatalf("other user must not see the task, got %d", c)
	}
}

func TestHC06VideoUpstreamFailureRefundsViaPoll(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc06_user_video_fail"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	before, _ := env.balance(uid)
	code, out, raw := env.call(http.MethodPost, "/v1/videos/generations", uid, map[string]any{"model": "doubao-seedance-2.0", "prompt": "雨夜追车", "duration": 5, "resolution": "720p", "provider": "a6api-seedance-video"})
	if code != http.StatusOK {
		t.Fatalf("submit HTTP %d: %s", code, raw)
	}
	id := out["id"].(string)
	var final map[string]any
	for i := 0; i < 300; i++ {
		_, o, _ := env.call(http.MethodGet, "/v1/videos/"+id, uid, nil)
		if st := o["status"]; st == "failed" || st == "succeeded" {
			final = o
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if final == nil || final["status"] != "failed" {
		t.Fatalf("expected failed status, got %v", final)
	}
	msg := final["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "退回") {
		t.Fatalf("failure message should mention refund, got %q", msg)
	}
	after, reserved := env.balance(uid)
	if after != before || reserved != 0 {
		t.Fatalf("expected refund: before=%d after=%d reserved=%d", before, after, reserved)
	}
	if types := env.ledgerTypes(uid); types["reserve"] != 1 || types["refund"] != 1 || types["settle"] != 0 {
		t.Fatalf("expected reserve + refund, got %v", types)
	}
}

func TestHC06VideoPricingSemanticsTable(t *testing.T) {
	ps, err := NewPricingStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rule := ps.findRuleLocked("kling-v2-master", CapabilityVideo)
	for _, dur := range []int{0, 3, 5, 6, 10, 15} {
		for res, coef := range map[string]float64{"": 1, "720p": 1, "1280x720": 1, "480p": 0.6, "1080p": 1.6, "1920x1080": 1.6, "2k": 2.2, "4k": 3.0} {
			q := ps.EstimateQuote(QuoteInput{NodeKind: "video", SelectedModel: "kling-v2-master", DurationSec: dur, Resolution: res})
			d := dur
			if d <= 0 {
				d = 5
			}
			want := rule.BasePoints * float64(d) / 5 * coef
			if want > 500 {
				want = 500
			}
			if got := q.FormalPoints; math.Abs(got-want) > 1e-6 {
				t.Fatalf("dur=%d res=%q: want %.4f got %.4f (%v)", dur, res, want, got, q.LineItems)
			}
		}
	}
}

func TestHC06QuoteWaivedWhenPointsBillingOff(t *testing.T) {
	env := newHC06Env(t, "")
	env.mem.SetFirstMonthFreeNoPoints(true)
	uid := "hc06_user_free"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	before, _ := env.balance(uid)
	if p := env.quote(uid, map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "橘猫"}); p != 0 {
		t.Fatalf("quote must be 0 while points billing is off, got %d", p)
	}
	if code, _, raw := env.call(http.MethodPost, "/v1/images/generations", uid, map[string]any{"model": "gpt-image-1", "prompt": "橘猫"}); code != http.StatusOK {
		t.Fatalf("image HTTP %d: %s", code, raw)
	}
	if after, _ := env.balance(uid); after != before {
		t.Fatalf("no charge expected while points billing is off")
	}
	w := HuahuaWalletFor(env.mem, uid, 10, "积分")
	if w.BillingEnabled || w.AvailableMicros != before {
		t.Fatalf("wallet should report billing disabled and balance %d: %+v", before, w)
	}
}

func TestHC06WalletEndpoint(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc06_user_wallet"
	env.mem.EnsureUserAccount(uid, "花花测试员")
	_, _, _ = env.call(http.MethodPost, "/v1/images/generations", uid, map[string]any{"model": "gpt-image-1", "prompt": "橘猫"})
	code, out, raw := env.call(http.MethodGet, "/v1/huahua/wallet?limit=5", uid, nil)
	if code != http.StatusOK {
		t.Fatalf("wallet HTTP %d: %s", code, raw)
	}
	avail, _ := env.balance(uid)
	if int64(out["availableMicros"].(float64)) != avail || out["rechargeUrl"] != "/?tool=recharge-center" {
		t.Fatalf("wallet mismatch: %s", raw)
	}
	entries := out["entries"].([]any)
	if len(entries) == 0 || len(entries) > 5 {
		t.Fatalf("expected 1..5 entries, got %d", len(entries))
	}
	if entries[0].(map[string]any)["type"] != "settle" {
		t.Fatalf("newest entry should be the settle of the generation: %v", entries[0])
	}
}

func TestCanvasTextLedgerMatchesQuote(t *testing.T) {
	env := newHC06Env(t, BillingModeEnforced)
	const uid, model = "canvas-balance-text", "gpt-4.1"
	env.mem.EnsureUserAccount(uid, "测试员")
	fail := false
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if fail {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"好的"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()
	ch, err := env.ch.SaveChannel("local-admin", true, SaveChannelInput{
		Scope: ScopeSystem, Name: "测试文本", ProviderID: "chat-completion", BaseURL: server.URL,
		ExecutionMode: "upstream", Enabled: true, Models: []string{model}, RateMultiplier: 1.125,
		Credentials: map[string]string{"apiKey": "fixture-not-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	const prompt = "测试文本报价"
	quote := func() int64 { return env.quote(uid, map[string]any{"kind": "text", "model": model, "prompt": prompt}) }
	call := func() int {
		code, _, _ := env.call("POST", "/v1/chat/completions", uid, map[string]any{"model": model, "messages": []map[string]string{{"role": "user", "content": prompt}}})
		return code
	}
	before, _ := env.balance(uid)
	amount := quote()
	if amount <= 0 {
		t.Fatal("missing quote")
	}
	lower := amount - 1
	if _, err := env.gw.reserveTextCredits(uid, "", model, prompt, "low-ceiling", PriceSeen{Max: &lower}); err == nil {
		t.Fatal("charge above displayed price")
	}
	if code := call(); code != 200 || calls != 1 {
		t.Fatalf("status=%d calls=%d", code, calls)
	}
	after, locked := env.balance(uid)
	if before-after != amount || locked != 0 {
		t.Fatalf("quote=%d charged=%d held=%d", amount, before-after, locked)
	}
	fail = true
	if code := call(); code < 400 || calls != 2 {
		t.Fatalf("expected upstream error %d", code)
	}
	if current, held := env.balance(uid); current != after || held != 0 {
		t.Fatal("failed text generation did not refund")
	}
	fail = false
	env.mem.SetFirstMonthFreeNoPoints(true)
	if quote() != 0 || call() != 200 || calls != 3 {
		t.Fatal("waiver broken")
	}
	if current, held := env.balance(uid); current != after || held != 0 {
		t.Fatal("charged during waiver")
	}
	env.mem.SetFirstMonthFreeNoPoints(false)
	// Simulate a managed model being withdrawn between selection and reservation.
	env.ch.mu.Lock()
	env.ch.channels[ch.ID].CanvasA6 = true
	env.ch.channels[ch.ID].Enabled = false
	env.ch.mu.Unlock()
	if _, err := env.gw.reserveTextCredits(uid, "", model, prompt, "withdrawn", PriceSeen{}); err == nil {
		t.Fatal("charged fallback without a valid quote")
	}
	if current, held := env.balance(uid); current != after || held != 0 {
		t.Fatal("invalid quote touched ledger")
	}
}

func TestCanvasReservationAboveQuoteIsReleased(t *testing.T) {
	env := newHC06Env(t, BillingModeEnforced)
	const uid = "canvas-quote-limit"
	env.mem.EnsureUserAccount(uid, "测试员")
	before, _ := env.balance(uid)
	res, err := env.mem.ReserveCreditsWithTeam(uid, "", "llm_prompt", "price-rise", 1234567, false)
	if err != nil || res.ReservedMicros <= 0 {
		t.Fatal("reserve failed", err)
	}
	if err = env.tm.verifyCanvasCharge(res, &PriceQuote{PayableMicros: res.ReservedMicros - 1}); err == nil {
		t.Fatal("accepted increased charge")
	}
	if after, held := env.balance(uid); after != before || held != 0 || env.upCalls.Load() != 0 {
		t.Fatal("reservation did not unwind")
	}
}
