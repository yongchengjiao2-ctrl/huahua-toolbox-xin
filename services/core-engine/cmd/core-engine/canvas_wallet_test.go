package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCanvasCloudWalletUsesLinkedAccount(t *testing.T) {
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	e := newHC21Env(t, "local")
	uid, local := e.account("wallet_linked")
	var cents atomic.Int64
	cents.Store(123456789)
	var status atomic.Int32
	var served atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer remote-wallet" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Huahua-Acting-User") != "" || r.URL.Query().Get("userId") != "" {
			t.Error("incorrect account or untrusted headers")
			w.WriteHeader(401)
			return
		}
		served.Add(1)
		if s := int(status.Load()); s != 0 {
			if s == 302 {
				w.Header().Set("Location", "/unexpected")
			}
			w.WriteHeader(s)
			_, _ = io.WriteString(w, "upstream-private-error")
			return
		}
		switch r.URL.Path {
		case "/yingce-canvas/api/teams/credit-overview":
			fmt.Fprintf(w, `{"code":0,"data":{"personal":{"availableMicrocredits":%d,"reservedMicrocredits":6789},"spaces":[{"teamId":"team-a","availableMicrocredits":1234}]}}`, cents.Load())
		case "/yingce-canvas/api/teams/team-a/wallet":
			io.WriteString(w, `{"code":0,"data":{"myAccount":{"availableMicrocredits":1234}}}`)
		case "/yingce-canvas/api/teams/team-a/wallet/ledger":
			if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("pageSize") != "15" {
				t.Error("pagination lost")
			}
			io.WriteString(w, `{"code":0,"data":{"entries":[],"total":0}}`)
		default:
			t.Error("unexpected remote path")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	e.mgr.officialURLs = func() []string { return []string{srv.URL} }
	e.mgr.storeCanvasSession(uid, local, srv.URL, "remote-wallet")
	read := func(path string, want int, part string) {
		t.Helper()
		r, _ := http.NewRequest("GET", e.srv.URL+"/yingce-canvas/api/teams/"+path, nil)
		r.AddCookie(&http.Cookie{Name: "huahua_canvas_token", Value: local})
		r.Header.Set(headerActingUser, "untrusted")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want || !strings.Contains(string(raw), part) || strings.Contains(string(raw), "upstream-private-error") || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("wallet status %d want %d; %s", res.StatusCode, want, raw)
		}
	}
	read("credit-overview?userId=unauthorized", 200, `"availableMicrocredits":123456789`)
	cents.Store(120000004)
	read("credit-overview", 200, `"availableMicrocredits":120000004`)
	read("team-a/wallet", 200, `"availableMicrocredits":1234`)
	read("team-a/wallet/ledger?page=2&pageSize=15&userId=unauthorized", 200, `"entries":[]`)
	status.Store(401)
	read("credit-overview", 401, `"data":null`)
	status.Store(503)
	read("credit-overview", 502, `"data":null`)
	status.Store(302)
	read("credit-overview", 502, `"data":null`)
	status.Store(200)
	read("credit-overview", 502, `"data":null`)
	e.mgr.storeCanvasSession(uid, "changed", srv.URL, "remote-wallet")
	read("credit-overview", 401, `"data":null`)
	if served.Load() != 8 {
		t.Fatalf("unexpected request count %d", served.Load())
	}
	e.mgr.storeCanvasSession(uid, local, "", "")
	read("credit-overview", 200, fmt.Sprintf(`"availableMicrocredits":%d`, e.balance(uid)))
}

func TestCanvasServerOverviewEqualsGateway(t *testing.T) {
	e := newHC21Env(t, "server")
	id, tok := e.account("wallet_server")
	r, _ := http.NewRequest("GET", e.srv.URL+"/yingce-canvas/api/teams/credit-overview", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct {
		Data struct {
			Personal struct{ AvailableMicrocredits int64 }
		}
	}
	if json.NewDecoder(res.Body).Decode(&got) != nil || res.StatusCode != 200 || got.Data.Personal.AvailableMicrocredits != e.balance(id) || e.balance(id) <= 0 {
		t.Fatalf("server overview mismatch %d", res.StatusCode)
	}
	code, wallet := e.call("GET", "/huahua/wallet", tok, nil, nil)
	if code != 200 || wallet["availableMicros"] != float64(got.Data.Personal.AvailableMicrocredits) {
		t.Fatal("gateway wallet and overview differ")
	}
}
