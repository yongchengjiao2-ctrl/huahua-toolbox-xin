package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCanvasCloudDesktopSession(t *testing.T) {
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	var calls atomic.Int32
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer web-alice", "Bearer web-bob":
		default:
			t.Error("client local secret unexpectedly sent upstream")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/auth/me":
			username := "alice_canvas"
			if r.Header.Get("Authorization") == "Bearer web-bob" {
				username = "bob_canvas"
			}
			writeJSON(w, 200, map[string]any{"user": map[string]string{"id": "cloud_" + username, "username": username}})
		case "/api/v1/yingce/canvas-catalog":
			_, _ = io.WriteString(w, `{"gatewayApiKey":"untrusted","models":[{"modelKey":"published-model","displayName":"Official","capability":"text","isDefault":true,"apiKey":"untrusted"}]}`)
		case "/api/v1/yingce/official-gateway/v1/images/generations":
			if r.Header.Get("Authorization") != "Bearer web-alice" {
				t.Error("wrong cloud session")
			}
			calls.Add(1)
			writeJSON(w, 200, map[string]bool{"ok": true})
		default:
			w.WriteHeader(404)
		}
	}))
	defer cloud.Close()
	e := newHC21Env(t, "local")
	e.mgr.officialURLs = func() []string { return []string{cloud.URL} }
	aid, alice := e.account("alice_canvas")
	bid, bob := e.account("bob_canvas")
	start := func(uid, token, server, cloudToken string, want int) *http.Cookie {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"uid": uid, "cloudBase": server, "cloudToken": cloudToken})
		req, _ := http.NewRequest("POST", e.srv.URL+canvasSessionPath, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("session expected %d got %d", want, resp.StatusCode)
		}
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "huahua_canvas_token" {
				if !cookie.HttpOnly || cookie.Path != "/yingce-canvas" || cookie.Value != token || want != 200 {
					t.Fatal("unsafe cookie")
				}
				return cookie
			}
		}
		if want == 200 {
			t.Fatal("no SSO cookie issued")
		}
		return nil
	}
	start(aid, alice, "https://not-allowed.invalid", "web-alice", 403)
	start(aid, bob, cloud.URL, "web-alice", 401)
	start(aid, alice, cloud.URL, "web-bob", 401)
	cookie := start(aid, alice, cloud.URL, "web-alice", 200)
	uid, _ := e.openCanvas("", map[string]string{"huahua_canvas_token": cookie.Value})
	if uid != aid || e.mgr.storedUserToken(aid) != "web-alice" {
		t.Fatal("cloud link changed local project ownership")
	}
	payload := e.mgr.buildSyncPayload("http://127.0.0.1:5001")
	raw, _ := json.Marshal(payload)
	if bytes.Contains(raw, []byte("untrusted")) || !bytes.Contains(raw, []byte("published-model")) || bytes.Contains(raw, []byte("web-alice")) || payload["gatewayApiKey"] != e.mgr.gatewaySecret {
		t.Fatal("incorrect remote catalog or unsafe credentials")
	}
	if e.generateAs(aid) != 200 || e.generateAs(bid) != 401 {
		t.Fatal("user gateway isolation failed")
	}
	start(bid, bob, "", "", 200)
	if e.generateAs(bid) != 401 {
		t.Fatal("offline account sent to public gateway")
	}
	for _, path := range []string{"/huahua/wallet", "/huahua/price-state", "/models"} {
		if code, _ := e.call(http.MethodGet, path, e.mgr.gatewaySecret, e.as(bid), nil); code != http.StatusOK {
			t.Fatalf("local canvas metadata %s: %d", path, code)
		}
	}
	logout, _ := http.NewRequest(http.MethodPost, e.srv.URL+canvasLogoutPath, nil)
	logout.AddCookie(cookie)
	res, err := http.DefaultClient.Do(logout)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || e.generateAs(aid) != 401 || e.mgr.storedUserToken(aid) != "" {
		t.Fatal("logout retained a live credential")
	}
	if code, _ := e.call(http.MethodGet, "/huahua/wallet", e.mgr.gatewaySecret, e.as(aid), nil); code != http.StatusUnauthorized {
		t.Fatal("logged-out account retained metadata access")
	}
	// Direct website login from the local shell without an explicit license server.
	direct := "cloud_alice_canvas"
	start(direct, "web-alice", cloud.URL, "", 200)
	if e.generateAs(direct) != 200 || calls.Load() != 2 {
		t.Fatal("direct login not forwarded")
	}
	if !strings.HasPrefix(e.mgr.cloudSession(direct).server, "http://127.0.0.1:") {
		t.Fatal("wrong verified server")
	}
}
