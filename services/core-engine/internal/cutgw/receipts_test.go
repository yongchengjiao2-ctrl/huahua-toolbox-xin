package cutgw

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomerReceiptScope(t *testing.T) {
	e := newEnv(t)
	input := map[string]any{"messages": []any{map[string]any{"role": "user", "content": "private prompt"}}}
	call := func(user, status string) string {
		resp, _ := e.post("/v1/chat/completions", user, input)
		id := resp.Header.Get("X-Huahua-Receipt")
		if id == "" || resp.Header.Get("X-Huahua-Billing") != status {
			t.Fatalf("bad headers %v", resp.Header)
		}
		if status != "charged" && resp.Header.Get("X-Huahua-Charged") != "" {
			t.Fatal("claimed charge")
		}
		return id
	}
	ok := call("alice", "charged")
	poor := call("poor", "uncharged")
	e.fail = 500
	refunded := call("alice", "refunded")
	e.gw.opt.Locked = true
	get := func(user string, code int) string {
		r, b := e.do("GET", "/v1/receipts", user, "", nil)
		if r.StatusCode != code {
			t.Fatal(r.StatusCode)
		}
		return string(b)
	}
	get("", 401)
	out := get("alice", 200)
	if strings.Contains(out, poor) || !strings.Contains(out, ok) || !strings.Contains(out, refunded) || !strings.Contains(out, `"micros":500000`) {
		t.Fatal(out)
	}
	for _, v := range []string{"private prompt", "up-chat", "reservationId", "userId", upKey} {
		if strings.Contains(out, v) {
			t.Fatal(v)
		}
	}
	if !strings.Contains(get("admin", 200), `"items":[]`) {
		t.Fatal("admin should see only own receipts")
	}
	rows := e.gw.allUsage()
	// Timestamps may tie. Identify the denied call by receipt, not sort order.
	denied := 0
	for _, row := range rows {
		if strings.Contains(string(row), `"receiptId":"`+poor+`"`) && strings.Contains(string(row), `"attempted":false`) {
			denied++
		}
	}
	if len(rows) != 3 || denied != 1 {
		t.Fatal("missing denied calls")
	}
}

type brokenLedger struct{ Billing }

func (b brokenLedger) Settle(string, int64) error  { return errors.New("failed") }
func (b brokenLedger) Refund(string, string) error { return errors.New("failed") }
func TestReceiptUncertainSettlement(t *testing.T) {
	e := newEnv(t)
	e.gw.opt.Billing = brokenLedger{e.gw.opt.Billing}
	for _, upstream := range []int{0, 500} {
		e.fail = upstream
		resp, b := e.post("/v1/chat/completions", "alice", map[string]any{"messages": []any{map[string]any{"role": "user", "content": "x"}}})
		if resp.Header.Get("X-Huahua-Billing") != "pending" || resp.Header.Get("X-Huahua-Charged") != "" || strings.Contains(string(b), "积分已退回") {
			t.Fatal(resp.Header, string(b))
		}
	}
}

func TestReceiptActualAmounts(t *testing.T) {
	e := newEnv(t)
	for _, ratio := range []float64{.5, 2} {
		w := httptest.NewRecorder()
		c, ok := e.gw.reserve(w, "alice", "", Route{Price: 1, ChannelID: "A6"}, 1)
		if !ok {
			t.Fatal("reserve")
		}
		c.settle(ratio)
		if c.paid != int64(ratio*float64(Scale)) || c.billing != "charged" || !strings.Contains(string(e.gw.allUsage()[0]), `"channelId":"A6"`) {
			t.Fatal(c.paid, c.billing)
		}
	}
}

func TestCanvasReceiptPrivacy(t *testing.T) {
	e := newEnv(t)
	e.gw.CanvasRows = func() []json.RawMessage {
		return []json.RawMessage{json.RawMessage(`{"time":"2026-01-01T00:00:00Z","receiptId":"canvas:1","userId":"alice","product":"canvas","model":"hidden","micros":0,"billingStatus":"pending"}`)}
	}
	_, mine := e.do("GET", "/v1/receipts", "alice", "", nil)
	_, other := e.do("GET", "/v1/receipts", "poor", "", nil)
	if strings.Contains(string(mine), "hidden") || !strings.Contains(string(mine), `"payer":"unknown"`) || !strings.Contains(string(mine), "canvas:1") || strings.Contains(string(other), "canvas:1") {
		t.Fatal(string(mine), string(other))
	}
}
