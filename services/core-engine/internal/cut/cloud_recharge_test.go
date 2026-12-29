package cut

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// rechargeGateway 模拟云端：只记录收到的请求并返回固定内容，用来核对代理只做转发。
type rechargeGateway struct {
	mu    sync.Mutex
	calls []string
	body  map[string]map[string]any
	code  int
	srv   *httptest.Server
}

func newRechargeGateway(t *testing.T) *rechargeGateway {
	g := &rechargeGateway{body: map[string]map[string]any{}, code: 200}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			writeJSON(w, 401, map[string]string{"error": "请登录"})
			return
		}
		key := r.Method + " " + r.URL.Path
		var in map[string]any
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &in)
		}
		g.mu.Lock()
		g.calls = append(g.calls, key)
		g.body[key] = in
		code := g.code
		g.mu.Unlock()
		if code != 200 {
			writeJSON(w, code, map[string]string{"error": "上游拒绝"})
			return
		}
		switch key {
		case "GET /api/v1/auth/me":
			writeJSON(w, 200, map[string]any{"user": map[string]any{"id": "u1", "username": "siteadmin", "role": "admin"}})
		case "GET " + gwPrefix + "/v1/balance":
			writeJSON(w, 200, map[string]any{"userId": "u1", "micros": 5_000_000})
		case "GET /api/v1/membership/state":
			writeJSON(w, 200, map[string]any{
				"user":             map[string]any{"subAvailableMicros": 1},
				"ledgers":          []any{map[string]any{"id": "secret-ledger"}},
				"orders":           []any{map[string]any{"id": "o-old"}},
				"products":         []any{map[string]any{"id": "pack_1000", "kind": "points_pack", "amountFen": 9800, "points": 1000, "bonusPoints": 180}},
				"providers":        []any{map[string]any{"id": "alipay", "configured": true, "enabled": true}, map[string]any{"id": "local_sandbox", "configured": true, "enabled": true}},
				"rechargeSettings": map[string]any{"manualEnabled": true, "adminContact": "微信 hh"},
				"sandboxEnabled":   true,
				"scale":            1000000,
			})
		case "POST /api/v1/membership/order/create":
			writeJSON(w, 200, map[string]any{"order": map[string]any{"id": "o1", "status": "pending", "provider": in["provider"]}, "qrSvg": "<svg/>", "scanShortUrl": "http://x/go/1"})
		case "GET /api/v1/payment/orders/o1":
			writeJSON(w, 200, map[string]any{"order": map[string]any{"id": "o1", "status": "pending"}})
		case "POST /api/v1/payment/orders/o1/sync":
			writeJSON(w, 200, map[string]any{"ok": true, "order": map[string]any{"id": "o1", "status": "credited"}, "synced": true})
		case "POST /api/v1/membership/order/manual":
			writeJSON(w, 200, map[string]any{"order": map[string]any{"id": "o1", "status": "pending_review"}})
		case "POST /api/v1/membership/order/confirm":
			writeJSON(w, 200, map[string]any{"order": map[string]any{"id": "o1", "status": "credited"}})
		default:
			t.Errorf("unexpected upstream %s", key)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *rechargeGateway) seen() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []string{}
	for _, c := range g.calls {
		if c != "GET /api/v1/auth/me" && c != "GET "+gwPrefix+"/v1/balance" {
			out = append(out, c)
		}
	}
	g.calls = nil
	return out
}

func rechargeCall(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(mustJSON(body))
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("X-Cut-Token", "local")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestCloudRechargeNeedsLogin(t *testing.T) {
	e := openTestEngine(t)
	g := newRechargeGateway(t)
	e.AI.CloudURL, e.AI.CloudTok = g.srv.URL, ""
	h := NewServer(e, "local", "").Handler()
	for _, c := range []struct{ m, p string }{
		{"GET", "/api/cut/cloud/membership"},
		{"POST", "/api/cut/cloud/orders"},
		{"GET", "/api/cut/cloud/orders/o1"},
		{"GET", "/api/cut/cloud/orders/o1?sync=1"},
	} {
		var body any
		if c.m == "POST" {
			body = map[string]string{"productId": "pack_1000", "provider": "manual"}
		}
		if code, out := rechargeCall(t, h, c.m, c.p, body); code != 401 || out["error"] == nil {
			t.Fatalf("%s %s: %d %v", c.m, c.p, code, out)
		}
	}
	if s := g.seen(); len(s) != 0 {
		t.Fatalf("未登录时不应请求云端：%v", s)
	}
	// 令牌被云端判失效（401）时同样回 401，并清掉本机令牌
	e.AI.CloudTok = "expired"
	if code, _ := rechargeCall(t, h, "GET", "/api/cut/cloud/membership", nil); code != 401 || e.AI.loggedIn() {
		t.Fatalf("expired token: %d loggedIn=%v", code, e.AI.loggedIn())
	}
}

func TestCloudMembershipProxy(t *testing.T) {
	e := openTestEngine(t)
	g := newRechargeGateway(t)
	e.AI.CloudURL, e.AI.CloudTok = g.srv.URL, "tok"
	h := NewServer(e, "local", "").Handler()
	code, out := rechargeCall(t, h, "GET", "/api/cut/cloud/membership", nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	if s := g.seen(); len(s) != 1 || s[0] != "GET /api/v1/membership/state" {
		t.Fatal(s)
	}
	for _, k := range []string{"products", "providers", "rechargeSettings", "sandboxEnabled"} {
		if _, ok := out[k]; !ok {
			t.Fatal("missing", k)
		}
	}
	// 只透传购买需要的字段，不把账本、订单历史、钱包带给界面
	for _, k := range []string{"ledgers", "orders", "user"} {
		if _, ok := out[k]; ok {
			t.Fatal("leaked", k)
		}
	}
	p := out["products"].([]any)[0].(map[string]any)
	if p["amountFen"].(float64) != 9800 || p["bonusPoints"].(float64) != 180 {
		t.Fatal("价格要原样透传", p)
	}
	if len(out["providers"].([]any)) != 2 {
		t.Fatal(out["providers"])
	}
}

func TestCloudOrderProxy(t *testing.T) {
	e := openTestEngine(t)
	g := newRechargeGateway(t)
	e.AI.CloudURL, e.AI.CloudTok = g.srv.URL, "tok"
	h := NewServer(e, "local", "").Handler()

	// 参数缺失在本机就拦下，不请求云端
	if code, _ := rechargeCall(t, h, "POST", "/api/cut/cloud/orders", map[string]string{"productId": " "}); code != 400 {
		t.Fatal(code)
	}
	if s := g.seen(); len(s) != 0 {
		t.Fatal(s)
	}

	code, out := rechargeCall(t, h, "POST", "/api/cut/cloud/orders", map[string]any{
		"productId": "pack_1000", "provider": "alipay", "requestId": "r-1", "userId": "someone-else", "amountFen": 1,
	})
	if code != 200 || out["order"].(map[string]any)["id"] != "o1" || out["qrSvg"] != "<svg/>" {
		t.Fatal(code, out)
	}
	sent := g.body["POST /api/v1/membership/order/create"]
	if sent["productId"] != "pack_1000" || sent["provider"] != "alipay" || sent["requestId"] != "r-1" {
		t.Fatal(sent)
	}
	// 用户、金额不转发：云端按令牌定用户、按商品定价
	if _, ok := sent["userId"]; ok {
		t.Fatal("userId forwarded")
	}
	if _, ok := sent["amountFen"]; ok {
		t.Fatal("amount forwarded")
	}

	code, out = rechargeCall(t, h, "GET", "/api/cut/cloud/orders/o1", nil)
	if code != 200 || out["order"].(map[string]any)["status"] != "pending" {
		t.Fatal(code, out)
	}
	if s := g.seen(); strings.Join(s, ",") != "POST /api/v1/membership/order/create,GET /api/v1/payment/orders/o1" {
		t.Fatal(s)
	}

	// ?sync=1：让云端主动查单；到账时通知界面刷新余额
	events, cancel := e.Hub.Subscribe()
	defer cancel()
	code, out = rechargeCall(t, h, "GET", "/api/cut/cloud/orders/o1?sync=1", nil)
	if code != 200 || out["order"].(map[string]any)["status"] != "credited" {
		t.Fatal(code, out)
	}
	if s := g.seen(); len(s) != 1 || s[0] != "POST /api/v1/payment/orders/o1/sync" {
		t.Fatal(s)
	}
	if ev := <-events; !bytes.Contains(ev, []byte(`"cloud.balance"`)) {
		t.Fatal(string(ev))
	}

	// 云端的拒绝原因原样带回
	g.code = 400
	code, out = rechargeCall(t, h, "GET", "/api/cut/cloud/orders/o1", nil)
	if code != 400 || out["error"] != "上游拒绝" {
		t.Fatal(code, out)
	}
}

func TestCloudStatusRole(t *testing.T) {
	e := openTestEngine(t)
	g := newRechargeGateway(t)
	e.AI.CloudURL, e.AI.CloudTok = g.srv.URL, "tok"
	e.AI.cloudUser = &CloudUser{ID: "u1", Username: "siteadmin"} // 旧会话文件没有 role
	h := NewServer(e, "local", "").Handler()
	code, out := rechargeCall(t, h, "GET", "/api/cut/cloud", nil)
	if code != 200 || out["user"].(map[string]any)["role"] != "admin" {
		t.Fatal(code, out)
	}
	// 只补一次：之后不再重复请求 auth/me
	g.mu.Lock()
	g.calls = nil
	g.mu.Unlock()
	rechargeCall(t, h, "GET", "/api/cut/cloud", nil)
	for _, c := range g.calls {
		if c == "GET /api/v1/auth/me" {
			t.Fatal("role refetched")
		}
	}
	// 云端返回的是别的账号时不采用
	e.AI.cloudUser = &CloudUser{ID: "other"}
	e.AI.refreshRole(t.Context())
	if e.AI.cloudUser.Role != "" {
		t.Fatal("role from another account")
	}
}
