package cutgw

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestOperations(t *testing.T) {
	e := newEnv(t)
	e.gw.opt.Locked = true
	e.gw.CanvasRows = func() []json.RawMessage {
		return []json.RawMessage{json.RawMessage(fmt.Sprintf(`{"receiptId":"canvas:1","time":%q,"product":"canvas","userId":"alice","billingStatus":"refunded","points":0}`, time.Now().Format(time.RFC3339)))}
	}
	call := func(method, user, body string, want int) string {
		res, raw := e.do(method, "/admin/operations", user, "application/json", strings.NewReader(body))
		if res.StatusCode != want {
			t.Fatalf("%d: %s", res.StatusCode, raw)
		}
		return string(raw)
	}
	call("GET", "alice", "", 403)
	const zero = `{"receiptId":"canvas:1","costFen":1000,"netFen":0,"reference":"test-001","rev":0}`
	call("PUT", "alice", zero, 403)
	call("PUT", "admin", strings.Replace(zero, "netFen\":0", "netFen\":99", 1), 409)
	call("PUT", "admin", zero, 200)
	call("PUT", "admin", zero, 409)
	if !strings.Contains(call("GET", "admin", "", 200), `"costFen":1000`) {
		t.Fatal("no cost")
	}
	_, raw := e.do("GET", "/v1/receipts", "alice", "", nil)
	if strings.Contains(string(raw), "costFen") || !strings.Contains(string(raw), "refunded") {
		t.Fatal(string(raw))
	}
}
