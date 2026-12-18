package cutgw

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/membership"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func r1708Clean(t *testing.T, e *env, h http.Header, b []byte) {
	t.Helper()
	headers, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{upKey, e.up.URL, "https://x"} {
		if strings.Contains(string(b), s) || strings.Contains(string(headers), s) {
			t.Fatal("synthetic upstream credential or endpoint exposed")
		}
	}
}

func TestR1708Routes(t *testing.T) {
	e := newEnv(t)
	before := e.balance()
	check := func(method, path, user string, want int) {
		t.Helper()
		r, b := e.do(method, path, user, "application/json", strings.NewReader("{"))
		t.Logf("%s %s %q = %d", method, path, user, r.StatusCode)
		if r.StatusCode != want {
			t.Errorf("%s: wanted %d", path, want)
		}
		if strings.Contains(string(b), upKey) {
			t.Fatal("credential exposed")
		}
		if !strings.HasPrefix(path, "/admin/") {
			r1708Clean(t, e, r.Header, b)
		}
	}
	for _, p := range []string{"/ai/catalog", "/edit-skills"} {
		check("GET", p, "", 200)
	}
	for _, p := range []string{"/v1/models", "/v1/balance", "/v1/receipts"} {
		check("GET", p, "invalid", 401)
		check("GET", p, "alice", 200)
	}
	for _, p := range []string{"/admin/routes", "/admin/channels", "/admin/edit-skills", "/admin/workflows?featureId=cut.tts", "/admin/operations", "/admin/route-health"} {
		check("GET", p, "", 403)
		check("GET", p, "alice", 403)
		check("GET", p, "admin", 200)
	}
	for _, p := range []string{"/v1/chat/completions", "/v1/images/generations", "/v1/audio/speech", "/v1/audio/transcriptions"} {
		check("POST", p, "", 401)
		check("POST", p, "alice", 400)
	}
	check("GET", "/v1/r17-missing", "alice", 404)
	check("GET", "/admin/workflows", "admin", 400)
	check("GET", "/r17-missing", "", 404)
	if !near(before, e.balance()) {
		t.Fatal("unexpected charge")
	}
}

func TestR1708Statement(t *testing.T) {
	e := newEnv(t)
	if _, err := e.mem.AdminGrantUserCredits("alice", 200, 0, "fixture", "admin"); err != nil {
		t.Fatal(err)
	}
	in := membership.WalletChange{RequestID: "gift08", UserID: "alice", Kind: "promotion", Micros: 20 * Scale, Note: "fixture"}
	for i := 0; i < 2; i++ {
		if _, _, err := e.mem.ChangeWallet("admin", in); err != nil {
			t.Fatal(err)
		}
	}
	if !near(e.balance(), 230) {
		t.Fatalf("grant + gift replay: %v", e.balance())
	}
	e.admin("PUT", "/admin/routes", Route{ID: "r17.agent", Name: "R17", Capability: "agent", Kind: KindChat, Model: "up-chat", Price: 100, Unit: UnitCall, Enabled: true, BaseURL: e.up.URL + "/v1", APIKey: upKey}, 200)
	expected := map[string]string{}
	for i, status := range []string{"refunded", "charged", "uncharged"} {
		e.fail = 0
		code, balance := 200, 130.0
		if i == 0 {
			e.fail = 500
			code, balance = 502, 230
		}
		req := httptest.NewRequest("POST", Prefix+"/v1/chat/completions", strings.NewReader(`{"model":"r17.agent","messages":[{"role":"user","content":"synthetic"}]}`))
		req.Header.Set("Authorization", "Bearer alice")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Huahua-Turn", "turn08")
		w := httptest.NewRecorder()
		e.gw.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("got %d want %d", w.Code, code)
		}
		r1708Clean(t, e, w.Header(), w.Body.Bytes())
		id := w.Header().Get("X-Huahua-Receipt")
		if id == "" || expected[id] != "" || w.Header().Get("X-Huahua-Billing") != status {
			t.Fatal("receipt status or identity", i)
		}
		expected[id] = status
		state, _, rows, _, report := e.mem.BillingState("alice")
		var net int64
		for _, row := range rows {
			switch row.Type {
			case "reserve", "refund", "settle":
				net += row.DeltaMicros
			}
		}
		t.Logf("%s HTTP %d available=%v net=%d frozen=%d issues=%d", status, code, e.balance(), net, state.ReservedMicros, len(report.Issues))
		if !near(balance, e.balance()) || !near(points(net), balance-230) || state.ReservedMicros != 0 || len(report.Issues) != 0 {
			t.Fatal("ledger mismatch")
		}
	}
	for _, user := range []string{"poor", "alice"} {
		r, b := e.do("GET", "/v1/receipts", user, "", nil)
		if strings.Contains(string(b), upKey) {
			t.Fatal("credential exposed")
		}
		r1708Clean(t, e, r.Header, b)
		var out struct {
			Items []struct {
				ReceiptID, BillingStatus string
				Micros                   int64
			}
		}
		if r.StatusCode != 200 || json.Unmarshal(b, &out) != nil || !strings.Contains(r.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("invalid statement")
		}
		if user == "poor" && len(out.Items) != 0 {
			t.Fatal("cross-account disclosure")
		}
		for _, row := range out.Items {
			status, ok := expected[row.ReceiptID]
			var want int64
			if status == "charged" {
				want = 100 * Scale
			}
			if !ok || status != row.BillingStatus || row.Micros != want {
				t.Fatal("statement mismatch")
			}
			delete(expected, row.ReceiptID)
		}
	}
	if len(expected) != 0 {
		t.Fatal("missing receipts")
	}
}
