package yingce

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"huahua-toolbox/core-engine/internal/billingpolicy"
)

func (e *hc06Env) seen(path, uid string, max int64, body map[string]any) (int, map[string]any) {
	e.t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	r.Header.Set(HeaderPriceConfirm, "explicit")
	if max >= 0 {
		r.Header.Set(HeaderMaxCharge, strconv.FormatInt(max, 10))
	}
	w := httptest.NewRecorder()
	e.gw.ServeSubpath(w, r, path, uid, uid, "")
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func priceCode(out map[string]any) any {
	e, _ := out["error"].(map[string]any)
	return e["code"]
}

// 实际要扣的比用户看到的多：不冻结、不调上游；相等或更便宜照常。
func TestHC28SeenPriceCap(t *testing.T) {
	env := newHC06Env(t, "")
	uid := "hc28_cap"
	env.mem.EnsureUserAccount(uid, uid)
	img := map[string]any{"model": "gpt-image-1", "prompt": "猫"}
	price := env.quote(uid, map[string]any{"kind": "image", "model": "gpt-image-1", "prompt": "猫"})
	start, _ := env.balance(uid)
	calls := env.upCalls.Load()
	for _, max := range []int64{0, price - 1} {
		code, out := env.seen("/v1/images/generations", uid, max, img)
		if code != http.StatusConflict || priceCode(out) != CodePriceChanged || int64(out["error"].(map[string]any)["requiredMicros"].(float64)) != price {
			t.Fatalf("max=%d: %d %v", max, code, out)
		}
	}
	for path, body := range map[string]map[string]any{
		"/v1/videos/generations": {"model": "doubao-seedance-2.0", "prompt": "猫", "duration": 5},
		"/v1/audio/speech":       {"model": "gpt-4o-mini-tts", "input": "你好"},
		"/v1/chat/completions":   {"model": "gpt-4.1", "messages": []map[string]any{{"role": "user", "content": "你好"}}},
	} {
		// 演练网关免扣的能力不会拒绝，强制计费后再比较
		if _, err := env.ps.UpdateConfig(UpdatePricingInput{BillingMode: BillingModeEnforced}, "t"); err != nil {
			t.Fatal(err)
		}
		if code, out := env.seen(path, uid, 0, body); code != http.StatusConflict || priceCode(out) != CodePriceChanged {
			t.Fatalf("%s: %d %v", path, code, out)
		}
	}
	if avail, frozen := env.balance(uid); avail != start || frozen != 0 || env.upCalls.Load() != calls || env.ledgerTypes(uid)["reserve"] != 0 {
		t.Fatalf("拒绝时不应动账本或上游：%d→%d 冻结 %d", start, avail, frozen)
	}
	for _, max := range []int64{price, price * 10} {
		before, _ := env.balance(uid)
		if code, out := env.seen("/v1/images/generations", uid, max, img); code != http.StatusOK {
			t.Fatalf("max=%d: %d %v", max, code, out)
		}
		if after, _ := env.balance(uid); before-after != price {
			t.Fatalf("应按实际价 %d 扣，扣了 %d", price, before-after)
		}
	}
	// 免费期间不受上限影响
	env.mem.SetFirstMonthFreeNoPoints(true)
	if code, out := env.seen("/v1/images/generations", uid, 0, img); code != http.StatusOK {
		t.Fatalf("免费时不应拒绝: %d %v", code, out)
	}
}

// 没有逐次报价的请求（助手、短剧、文本）：确认前一直拒绝，确认后放行。
func TestHC28UnconfirmedRequestsRefused(t *testing.T) {
	env := newHC06Env(t, "")
	n, err := billingpolicy.OpenNotice(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env.tm.SetPriceNotice(n)
	env.ps.SetRaiseObserver(func() { _ = n.Raise() })
	if _, err := env.ps.UpdateConfig(UpdatePricingInput{BillingMode: BillingModeEnforced}, "t"); err != nil { // 计费模式变化算涨价
		t.Fatal(err)
	}
	uid := "hc28_agent"
	env.mem.EnsureUserAccount(uid, uid)
	start, _ := env.balance(uid)
	img := map[string]any{"model": "gpt-image-1", "prompt": "猫"}
	chat := map[string]any{"model": "gpt-4.1", "messages": []map[string]any{{"role": "user", "content": "你好"}}}
	for path, body := range map[string]map[string]any{"/v1/images/generations": img, "/v1/chat/completions": chat, "/v1/responses": {"model": "gpt-4.1", "input": "你好"}} {
		for range 2 {
			if code, out := env.seen(path, uid, -1, body); code != http.StatusConflict || priceCode(out) != CodePriceChanged {
				t.Fatalf("%s: %d %v", path, code, out)
			}
		}
	}
	_, state, _ := env.call(http.MethodGet, "/v1/huahua/price-state", uid, nil)
	if state["acked"] != false || state["epoch"] != float64(1) || state["billingEnabled"] != true {
		t.Fatalf("%v", state)
	}
	if code, _, _ := env.call(http.MethodPost, "/v1/huahua/price-ack", uid, map[string]any{"epoch": 0}); code != http.StatusConflict {
		t.Fatalf("旧的一期不能确认: %d", code)
	}
	if code, out, _ := env.call(http.MethodPost, "/v1/huahua/price-ack", uid, map[string]any{"epoch": 1}); code != http.StatusOK || out["acked"] != true {
		t.Fatalf("%d %v", code, out)
	}
	if avail, frozen := env.balance(uid); avail != start || frozen != 0 {
		t.Fatal("确认本身不扣积分")
	}
	if code, out := env.seen("/v1/chat/completions", uid, -1, chat); code != http.StatusOK {
		t.Fatalf("确认后应放行: %d %v", code, out)
	}
}

// 只有真的涨价才要求重新确认。
func TestHC28RaiseDetection(t *testing.T) {
	ps, err := NewPricingStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raised := 0
	ps.SetRaiseObserver(func() { raised++ })
	rules := func(f func(*ModelPricingRule)) []ModelPricingRule {
		list := ps.GetConfig().ModelRules
		for i := range list {
			if list[i].ModelID == "gpt-image-1" {
				f(&list[i])
			}
		}
		return list
	}
	steps := []struct {
		name string
		in   UpdatePricingInput
		want int
	}{
		{"原样保存", UpdatePricingInput{ModelRules: rules(func(*ModelPricingRule) {})}, 0},
		{"降价", UpdatePricingInput{ModelRules: rules(func(r *ModelPricingRule) { r.BasePoints /= 2 })}, 0},
		{"改名称和单位", UpdatePricingInput{CurrencyUnitName: "花花币"}, 0},
	}
	for _, s := range steps {
		if _, err := ps.UpdateConfig(s.in, "t"); err != nil {
			t.Fatal(err)
		}
		if raised != s.want {
			t.Fatalf("%s: 触发 %d 次", s.name, raised)
		}
	}
	if _, err := ps.UpdateConfig(UpdatePricingInput{ModelRules: rules(func(r *ModelPricingRule) { r.BasePoints *= 3 })}, "t"); err != nil || raised != 1 {
		t.Fatalf("涨价应触发一次: %d %v", raised, err)
	}
	if _, err := ps.UpdateConfig(UpdatePricingInput{ModelRules: rules(func(r *ModelPricingRule) { r.AudioSyncPoints = 5 })}, "t"); err != nil || raised != 2 {
		t.Fatalf("新增加价项应触发: %d %v", raised, err)
	}
}
