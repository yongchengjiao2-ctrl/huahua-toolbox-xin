package cut

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCloudOrderActionsProxy(t *testing.T) {
	e := openTestEngine(t)
	g := newRechargeGateway(t)
	e.AI.CloudURL, e.AI.CloudTok = g.srv.URL, "tok"
	h := NewServer(e, "local", "").Handler()
	for _, a := range []string{"report", "cancel"} {
		code, out := rechargeCall(t, h, "POST", "/api/cut/cloud/orders/o1/"+a, nil)
		if code != 200 || out["order"].(map[string]any)["status"] != "pending_review" {
			t.Fatal(a, code, out)
		}
		sent := g.body["POST /api/v1/membership/order/manual"]
		if sent["orderId"] != "o1" || sent["action"] != a || sent["provider"] != "manual" {
			t.Fatal(sent)
		}
	}
	code, out := rechargeCall(t, h, "POST", "/api/cut/cloud/orders/o1/confirm", nil)
	if code != 200 || out["order"].(map[string]any)["status"] != "credited" {
		t.Fatal(code, out)
	}
	if g.body["POST /api/v1/membership/order/confirm"]["orderId"] != "o1" {
		t.Fatal(g.body)
	}
	if code, _ := rechargeCall(t, h, "POST", "/api/cut/cloud/orders/o1/refund", nil); code != 400 {
		t.Fatal("unknown action", code)
	}
	if s := g.seen(); strings.Join(s, ",") != "POST /api/v1/membership/order/manual,POST /api/v1/membership/order/manual,POST /api/v1/membership/order/confirm" {
		t.Fatal(s)
	}
}

func TestCloudOrderActionsNeedLogin(t *testing.T) {
	e := openTestEngine(t)
	g := newRechargeGateway(t)
	e.AI.CloudURL, e.AI.CloudTok = g.srv.URL, ""
	h := NewServer(e, "local", "").Handler()
	for _, a := range []string{"report", "cancel", "confirm"} {
		if code, _ := rechargeCall(t, h, "POST", "/api/cut/cloud/orders/o1/"+a, nil); code != 401 {
			t.Fatal(a, code)
		}
	}
	if s := g.seen(); len(s) != 0 {
		t.Fatal(s)
	}
}

// 普通用户调 confirm：云端拒绝（403），剪辑原样返回 403 和原因，不改成 200 / 500，也不当作到账。
func TestCloudOrderConfirmMember403(t *testing.T) {
	const refuse = "服务器测试开关下仅管理员可执行沙盒入账演练"
	var hits int
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/membership/order/confirm" {
			t.Errorf("unexpected upstream %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		hits++
		b, _ := io.ReadAll(r.Body)
		var in map[string]any
		if json.Unmarshal(b, &in) != nil || in["orderId"] != "o1" || len(in) != 1 {
			t.Errorf("body %s", b)
		}
		// 带上 order 字段，确认剪辑不会把拒绝响应里的内容当作到账
		writeJSON(w, http.StatusForbidden, map[string]any{"error": refuse, "order": map[string]any{"id": "o1", "status": "credited"}})
	}))
	defer gw.Close()
	e := openTestEngine(t)
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "member"
	events, cancel := e.Hub.Subscribe()
	defer cancel()
	h := NewServer(e, "local", "").Handler()

	req := httptest.NewRequest("POST", "/api/cut/cloud/orders/o1/confirm", nil)
	req.Header.Set("X-Cut-Token", "local")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusForbidden || out["error"] != refuse || len(out) != 1 {
		t.Fatalf("want 403 %q, got %d %s", refuse, w.Code, w.Body)
	}
	if hits != 1 {
		t.Fatal("hits", hits)
	}
	// 403 不是登录失效：令牌保留
	if !e.AI.loggedIn() {
		t.Fatal("token cleared on 403")
	}
	// noteOrder 没有执行：没有 cloud.balance 事件
	select {
	case ev := <-events:
		if bytes.Contains(ev, []byte(`"cloud.balance"`)) {
			t.Fatalf("balance invalidated on refused confirm: %s", ev)
		}
	case <-time.After(200 * time.Millisecond):
	}

	// 直接调用层面也一样：返回错误、不返回内容
	raw, err := e.AI.CloudOrderAction(t.Context(), "o1", "confirm")
	var up *cloudStatusError
	if raw != nil || !errors.As(err, &up) || up.Status != 403 || up.Msg != refuse {
		t.Fatalf("raw=%s err=%v", raw, err)
	}
}
