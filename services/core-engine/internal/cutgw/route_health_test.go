package cutgw

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

const healthPath = "/admin/route-health"

type testTrialWallet struct{ reserved, settled, refunded int }

func (b *testTrialWallet) Reserve(user, team, scene string, m int64) (string, int64, error) {
	b.reserved++
	return "fixture-reservation", m, nil
}
func (b *testTrialWallet) Settle(string, int64) error    { b.settled++; return nil }
func (b *testTrialWallet) Refund(string, string) error   { b.refunded++; return nil }
func (b *testTrialWallet) Balance(string) (int64, error) { return 0, nil }

func TestHH23RouteHealth(t *testing.T) {
	e := newEnv(t)
	wallet := &testTrialWallet{}
	e.gw.opt.Billing = wallet
	rt := Route{ID: "health", Model: "fixture-model", BaseURL: a6Base, APIKey: "fixture-secret", Kind: KindChat, Capability: "title", Enabled: true, Price: 1, Unit: UnitCall}
	e.admin("PUT", "/admin/routes", rt, 200)
	status, calls, posts := 200, 0, 0
	const models = `{"data":[{"id":"fixture-model"}]}`
	payload := models
	auth := false
	e.gw.opt.Client = &http.Client{Transport: connectorRT(func(r *http.Request) (*http.Response, error) {
		calls++
		if auth && r.Header.Get("Authorization") != "Bearer fixture-secret" || !auth && r.Header.Get("Authorization") != "" {
			t.Error("credential scope")
		}
		if r.Method == "POST" {
			posts++
			if r.URL.String() != a6Base+"/chat/completions" || !auth {
				t.Error("unapproved trial")
			}
		} else if r.Method != "GET" || r.URL.String() != a6Base+"/models" || r.Body != nil {
			t.Error("probe destination")
		}
		if status == 0 {
			return nil, context.DeadlineExceeded
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	run := func(in probeInput, want int) healthRow {
		t.Helper()
		raw := e.admin("POST", healthPath, in, want)
		if strings.Contains(string(raw), "fixture-secret") || strings.Contains(string(raw), "private-body") {
			t.Fatal("leaked secret or response")
		}
		var row healthRow
		if json.Unmarshal(raw, &row) != nil {
			t.Fatal(string(raw))
		}
		return row
	}
	basic := probeInput{ID: rt.ID}
	permission := probeInput{ID: rt.ID, Level: "permission", Confirmed: true}
	trial := probeInput{ID: rt.ID, Level: "trial", Confirmed: true, PriceMicros: Scale}
	e.admin("POST", healthPath, map[string]string{"routeId": rt.ID, "baseUrl": "https://other.invalid"}, 400)
	run(probeInput{ID: "copy.std"}, 400)
	run(probeInput{ID: rt.ID, Level: "permission"}, 403)
	run(trial, 409)
	if calls != 0 {
		t.Fatal("unexpected network call")
	}
	for _, tc := range []struct {
		code    int
		message string
	}{{200, ""}, {401, "401"}, {404, "404"}, {0, "超时"}, {307, "307"}} {
		status = tc.code
		row := run(basic, 200)
		if !strings.Contains(row.LastError, tc.message) || row.Trial != "未试运行" || row.Protocol != "未实测" || row.Ticket != "" || row.CheckedAt.IsZero() {
			t.Fatal(row)
		}
		if status == 200 && (row.Directory != "可达 · HTTP 200" || row.Permission != "未检测" || row.Auth != "未检测" || row.LastError != "") {
			t.Fatal(row)
		}
	}
	if calls != 5 || posts != 0 || wallet.reserved != 0 {
		t.Fatal("redirect or unrequested billing")
	}
	auth = true
	status = 401
	payload = "private-body"
	if run(permission, 200).Auth != "拒绝" {
		t.Fatal("false auth")
	}
	status = 200
	payload = `{"data":[{"id":"other"}]}`
	if row := run(permission, 200); row.Ticket != "" || row.Permission != "模型不匹配" {
		t.Fatal(row)
	}
	run(trial, 409)
	payload = models
	result := run(permission, 200)
	if result.Ticket == "" || result.TrialBlock != "" || posts != 0 || wallet.reserved != 0 {
		t.Fatal(result)
	}
	trial.Ticket = result.Ticket
	trial.PriceMicros++
	run(trial, 409)
	trial.PriceMicros--
	e.gw.opt.Locked = true
	run(trial, 403)
	run(permission, 403)
	e.gw.opt.Locked = false
	if posts != 0 || wallet.reserved != 0 {
		t.Fatal("locked or price mismatch")
	}
	payload = `{"model":"other","choices":[{"message":{"content":"private-body"}}]}`
	failed := run(trial, 200)
	if failed.Protocol != "模型不匹配" || wallet.refunded != 1 || wallet.settled != 0 {
		t.Fatal(failed)
	}
	run(trial, 409)
	payload = models
	trial.Ticket = run(permission, 200).Ticket
	payload = `{"model":"fixture-model","choices":[{"message":{"content":"private-body"}}]}`
	result = run(trial, 200)
	if !strings.Contains(result.Trial, "生成成功") || posts != 2 || wallet.settled != 1 || wallet.reserved != 2 {
		t.Fatal(result)
	}
	run(trial, 409)
	list := func() string { return string(e.admin("GET", healthPath, nil, 200)) }
	if !strings.Contains(list(), "生成成功") || strings.Contains(list(), "fixture-secret") || strings.Contains(list(), "fingerprint") {
		t.Fatal("health readback")
	}
	rt.APIKey = "replacement"
	e.admin("PUT", "/admin/routes", rt, 200)
	if strings.Contains(list(), "生成成功") {
		t.Fatal("stale test survived rotation")
	}
}
