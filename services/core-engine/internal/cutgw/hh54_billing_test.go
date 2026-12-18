package cutgw

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/sfxseed"
)

func hh54Call(t *testing.T, g *Gateway, user, path, model, turn string, want int) *httptest.ResponseRecorder {
	t.Helper()
	method := "POST"
	if model == "" {
		method = "GET"
	}
	body, _ := json.Marshal(map[string]any{"model": model, "messages": []any{map[string]string{"role": "user", "content": "hh54 synthetic"}}})
	req := httptest.NewRequest(method, Prefix+"/v1/"+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+user)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Huahua-Turn", turn)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s status %d want %d: %.180s", path, w.Code, want, w.Body.String())
	}
	return w
}

func TestHH54Lock(t *testing.T) {
	e := newEnv(t)
	opt := e.gw.opt
	opt.Locked = true
	g := New(e.gw.store, opt)
	before := hh54Call(t, g, "alice", "balance", "", "", 200).Body.String()
	for path, model := range map[string]string{"chat/completions": "agent.std", "audio/transcriptions": "asr.pro", "sfx/jobs": "text", "sfx/quotes": "text"} {
		w := hh54Call(t, g, "alice", path, model, "", 403)
		if !strings.Contains(w.Body.String(), "billing_locked") || w.Header().Get("X-Huahua-Billing") != "uncharged" {
			t.Fatal(path)
		}
	}
	hh54Call(t, g, "unknown", "chat/completions", "agent.std", "", 401)
	if after := hh54Call(t, g, "alice", "balance", "", "", 200).Body.String(); before != after || len(g.allUsage()) != 0 {
		t.Fatal(before, after)
	}
	checkFX(t, g, 10*Scale)
}

func TestHH54Chat(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(503)
		case 2:
			<-r.Context().Done()
		case 3:
			io.WriteString(w, `{"choices":[]}`)
		default:
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
		}
	}))
	defer up.Close()
	g := e.gw
	g.client = &http.Client{Timeout: 500 * time.Millisecond}
	if _, err := g.store.Upsert(Route{ID: "agent.std", Name: "HH54", Capability: "agent", Kind: KindChat, Model: "synthetic", Price: 1, Unit: UnitCall, Enabled: true, BaseURL: up.URL + "/v1", APIKey: "fixture"}); err != nil {
		t.Fatal(err)
	}
	const path = "chat/completions"
	hh54Call(t, g, "poor", path, "agent.std", "turn", 402)
	if calls.Load() != 0 {
		t.Fatal("insufficient balance reached model")
	}
	seen := map[string]bool{}
	for i, billing := range []string{"refunded", "refunded", "refunded", "charged", "uncharged"} {
		want := 502
		paid := int64(0)
		if i >= 3 {
			want = 200
			paid = Scale
		}
		w := hh54Call(t, g, "alice", path, "agent.std", "same-turn", want)
		id := w.Header().Get("X-Huahua-Receipt")
		if id == "" || seen[id] || w.Header().Get("X-Huahua-Billing") != billing {
			t.Fatalf("step %d: %v", i, w.Header())
		}
		seen[id] = true
		checkFX(t, g, 10*Scale-paid)
		state, _, entries, _, report := e.mem.BillingState("alice")
		if state.ReservedMicros != 0 || len(report.Issues) != 0 {
			t.Fatal(i, report)
		}
		var hit int
		for _, raw := range g.allUsage() {
			var row struct {
				ReceiptID, ReservationID, UserID, Route, BillingStatus string
				Micros                                                 int64
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				t.Fatal(err)
			}
			if row.ReceiptID != id {
				continue
			}
			hit++
			wantMicros := int64(0)
			if i == 3 {
				wantMicros = Scale
			}
			if row.UserID != "alice" || row.Route != "agent.std" || row.Micros != wantMicros || row.BillingStatus != billing {
				t.Fatal(row)
			}
			if i < 4 {
				stages := map[string]int{}
				final := "refund"
				if i == 3 {
					final = "settle"
				}
				for _, l := range entries {
					if l.ReferenceID == row.ReservationID {
						stages[l.Type]++
						if l.Type == "reserve" && (l.ReservedAfter != Scale || l.DeltaMicros != -Scale) {
							t.Fatal("wrong precharge", l.ReservedAfter, l.DeltaMicros)
						}
						if l.Type == final && (l.ReservedAfter != 0 || l.DeltaMicros != Scale-wantMicros) {
							t.Fatal("wrong final posting", l.ReservedAfter, l.DeltaMicros)
						}
					}
				}
				if row.ReservationID == "" || stages["reserve"] != 1 || stages[final] != 1 || len(stages) != 2 {
					t.Fatal(i, stages)
				}
			}
		}
		if hit != 1 {
			t.Fatal("receipt count", hit)
		}
		t.Logf("step=%d status=%s balance=%d frozen=%d", i+1, billing, state.TotalAvailableMicros(), state.ReservedMicros)
	}
	own := hh54Call(t, g, "alice", "receipts", "", "", 200).Body.String()
	other := hh54Call(t, g, "poor", "receipts", "", "", 200).Body.String()
	for id := range seen {
		if !strings.Contains(own, id) || strings.Contains(other, id) {
			t.Fatal("receipt scope")
		}
	}
	rows, err := g.ReportCalls()
	if err != nil || len(rows) != 5 || calls.Load() != 5 {
		t.Fatal(len(rows), calls.Load(), err)
	}
}

func TestHH54SFX(t *testing.T) {
	for _, status := range []string{"ready", "failed", "timeout"} {
		t.Run(status, func(t *testing.T) {
			e, a := setupFX(t)
			g := e.gw
			var count atomic.Int32
			g.sfx.submit = func(_ context.Context, in sfxseed.Input) (sfxseed.Result, error) {
				count.Add(1)
				switch status {
				case "failed":
					return sfxseed.Result{Status: "failed"}, nil
				case "timeout":
					return sfxseed.Result{}, context.DeadlineExceeded
				}
				return mockAudio(in), nil
			}
			id := callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"].(string)
			j := idleFX(t, g, id)
			if j.Reservation == "" {
				t.Fatal("missing reservation")
			}
			want := int64(10 * Scale)
			phase := status
			switch status {
			case "ready":
				if j.Due != 400000 {
					t.Fatal(j.Due)
				}
				want -= j.Due
			case "timeout":
				phase = "unknown"
				want -= j.Max
			}
			if j.Phase != phase {
				t.Fatal(j.Phase)
			}
			if callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"] != id {
				t.Fatal("duplicate job")
			}
			idleFX(t, g, id)
			callFX(t, g, "poor", "", sfxPath+"requests/"+a.RequestID, nil, 404)
			checkFX(t, g, want)
			st, _, entries, _, report := e.mem.BillingState("alice")
			var reserve, final int
			for _, l := range entries {
				if l.ReferenceID == j.Reservation {
					switch l.Type {
					case "reserve":
						reserve++
						if l.ReservedAfter != 400000 || l.DeltaMicros != -400000 {
							t.Fatal("wrong SFX freeze")
						}
					case "settle", "refund":
						final++
						if (l.Type == "settle") != (status == "ready") {
							t.Fatal("wrong SFX final posting")
						}
					}
				}
			}
			if count.Load() != 1 || reserve != 1 || len(report.Issues) > 0 {
				t.Fatal(count.Load(), reserve, report)
			}
			if status == "timeout" {
				if final != 0 || st.ReservedMicros != j.Max {
					t.Fatal("unknown must stay frozen")
				}
			} else if final != 1 || st.ReservedMicros != 0 {
				t.Fatal("invalid final state", final)
			}
			if status == "timeout" {
				path := "/admin/sfx/confirm-failed/" + id
				proof := map[string]string{"evidence": "HH54-synthetic"}
				callFX(t, g, "alice", "", path, proof, 403)
				callFX(t, g, "admin", "", path, map[string]string{}, 400)
				checkFX(t, g, want)
				callFX(t, g, "admin", "", path, proof, 200)
				callFX(t, g, "admin", "", path, proof, 409)
				j = idleFX(t, g, id)
				if j.Phase != "failed" || j.Reviewer != "admin" || j.Evidence != proof["evidence"] {
					t.Fatal("no review trail")
				}
				want = 10 * Scale
			}
			_, _, before, _, _ := e.mem.BillingState("alice")
			var replay error
			if status == "ready" {
				replay = g.opt.Billing.Settle(j.Reservation, j.Due)
			} else {
				replay = g.opt.Billing.Refund(j.Reservation, "sfx_failed")
			}
			checkFX(t, g, want)
			after, _, ledger, _, reconciled := e.mem.BillingState("alice")
			if replay != nil || len(ledger) != len(before) || after.ReservedMicros != 0 || len(reconciled.Issues) != 0 {
				t.Fatal("duplicate callback", replay, reconciled)
			}
			rows, err := g.ReportCalls()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("phase=%s frozen=%d finalBalance=%d finalFrozen=%d reportRows=%d", phase, st.ReservedMicros, want, after.ReservedMicros, len(rows))
		})
	}
}

// Exercise the non-preview accounting branch. The provider adapter is replaced
// before the route is registered. Only synthetic PCM is returned in process.
func TestHH54SFXReceipt(t *testing.T) {
	for _, status := range []string{"ready", "failed"} {
		t.Run(status, func(t *testing.T) {
			due, billing := int64(400000), "charged"
			if status == "failed" {
				due, billing = 0, "refunded"
			}
			e, a := setupFX(t)
			g := e.gw
			var calls atomic.Int32
			g.sfx.submit = func(_ context.Context, in sfxseed.Input) (sfxseed.Result, error) {
				calls.Add(1)
				if status == "failed" {
					return sfxseed.Result{Status: "failed"}, nil
				}
				return mockAudio(in), nil
			}
			if _, err := g.store.Upsert(Route{ID: "hh54", Mode: "text", Kind: KindSFX, BaseURL: seedURL, APIKey: "fixture", Model: "synthetic", Price: 6, Enabled: true}); err != nil {
				t.Fatal(err)
			}
			a.ServiceID = "hh54"
			a.QuoteID = callFX(t, g, "alice", "", sfxPath+"quotes", a.sfxSpec, 200)["quoteId"].(string)
			id := callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"].(string)
			j := idleFX(t, g, id)
			if calls.Load() != 1 || j.Mock || g.opt.Preview || j.Phase != status || j.Due != due {
				t.Fatal("invalid fixture", calls.Load(), j.Mock, j.Phase, j.Due)
			}
			checkFX(t, g, 10*Scale-due)
			for range 2 {
				repeat := callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)
				if repeat["receiptId"] != j.ReceiptID || repeat["jobId"] != id {
					t.Fatal("unstable receipt")
				}
			}
			if calls.Load() != 1 {
				t.Fatal("provider replayed")
			}
			// A new gateway must recover the same receipt without replaying the job.
			g = New(g.store, g.opt)
			defer g.Close()
			other := callFX(t, g, "poor", "", "/v1/receipts", nil, 200)["items"].([]any)
			if len(other) != 0 {
				t.Fatal("foreign receipt")
			}

			own := callFX(t, g, "alice", "", "/v1/receipts", nil, 200)["items"].([]any)
			rows, err := g.ReportCalls()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("preview=%t mock=%t settled=%d usage=%d receipts=%d report=%d", g.opt.Preview, j.Mock, j.Due, len(g.allUsage()), len(own), len(rows))
			if len(own) != 1 || len(rows) != 1 {
				t.Fatal("settled SFX missing from user receipts or usage report")
			}
			item := own[0].(map[string]any)
			if item["micros"] != float64(j.Due) || item["billingStatus"] != billing || rows[0].BillingStatus != billing || rows[0].ReservationID != j.Reservation || rows[0].Success != (status == "ready") || rows[0].ReceiptID != j.ReceiptID || item["receiptId"] != rows[0].ReceiptID || rows[0].ReceiptID == "" {
				t.Fatal("SFX receipt mismatch")
			}
		})
	}
}

func TestHH54ConcurrentTurn(t *testing.T) {
	for _, first := range []int{200, 503} {
		t.Run(http.StatusText(first), func(t *testing.T) {
			var n atomic.Int32
			e := newEnv(t)
			entered := make(chan struct{}, 2)
			release := make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				idx := n.Add(1)
				entered <- struct{}{}
				<-release
				if idx == 1 && first == 503 {
					w.WriteHeader(first)
					return
				}
				io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
			}))
			defer up.Close()
			if _, err := e.gw.store.Upsert(Route{ID: "agent.std", Name: "HH54", Capability: "agent", Kind: KindChat, Model: "synthetic", Price: 1, Unit: UnitCall, Enabled: true, BaseURL: up.URL + "/v1", APIKey: "fixture"}); err != nil {
				t.Fatal(err)
			}
			done := make(chan int, 2)
			send := func() {
				r := httptest.NewRequest("POST", Prefix+"/v1/chat/completions", strings.NewReader(`{"model":"agent.std","messages":[{"role":"user","content":"sample"}]}`))
				r.Header.Set("Authorization", "Bearer alice")
				r.Header.Set("X-Huahua-Turn", "same")
				w := httptest.NewRecorder()
				e.gw.ServeHTTP(w, r)
				done <- w.Code
			}
			go send()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				close(release)
				t.Fatal("no first call")
			}
			go send()
			select {
			case <-entered:
			case <-time.After(500 * time.Millisecond):
			}
			close(release)
			a, b := <-done, <-done
			if first == 200 && (a != 200 || b != 200) || first == 503 && !(a == 200 && b == 502 || a == 502 && b == 200) {
				t.Fatal(a, b)
			}
			t.Logf("responses %d %d", a, b)
			checkFX(t, e.gw, 9*Scale)

			st, _, _, _, report := e.mem.BillingState("alice")
			if st.ReservedMicros != 0 || len(report.Issues) > 0 {
				t.Fatal(report)
			}
			hh54Call(t, e.gw, "poor", "chat/completions", "agent.std", "same", 402)
			if n.Load() != 2 {
				t.Fatal("cross-user turn")
			}
		})
	}
}

// A terminal receipt write failure must leave the job retryable after the
// membership ledger has already settled, with no second supplier submission.
func TestHH54ReceiptRecovery(t *testing.T) {
	e, a := setupFX(t)
	g := e.gw
	var calls atomic.Int32
	g.sfx.submit = func(_ context.Context, in sfxseed.Input) (sfxseed.Result, error) {
		calls.Add(1)
		return mockAudio(in), nil
	}
	if _, err := g.sfx.db.Exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON sfx_usage BEGIN SELECT RAISE(ABORT,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	id := callFX(t, g, "alice", "", sfxPath+"jobs", a, 200)["jobId"].(string)
	if j := idleFX(t, g, id); j.Phase != "settle" || len(g.allUsage()) != 0 {
		t.Fatal(j.Phase)
	}
	checkFX(t, g, 9600000)
	if _, err := g.sfx.db.Exec("DROP TRIGGER fail_receipt"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := g.advance(id); err != nil {
			t.Fatal(err)
		}
	}
	checkFX(t, g, 9600000)
	rows, err := g.ReportCalls()
	if err != nil || len(rows) != 0 || len(g.allUsage()) != 1 || calls.Load() != 1 {
		t.Fatal("invalid recovered mock usage", err, len(rows), calls.Load())
	}
	if got := callFX(t, g, "alice", "", "/v1/receipts", nil, 200)["items"].([]any); len(got) != 1 || got[0].(map[string]any)["simulated"] != true {
		t.Fatal("missing mock receipt")
	}
}
