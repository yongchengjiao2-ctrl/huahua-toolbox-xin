package cut

import (
	"strings"
	"testing"
)

func TestCloudOrderActionsProxy(t *testing.T) {
	e := testEngine(t)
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
	e := testEngine(t)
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
