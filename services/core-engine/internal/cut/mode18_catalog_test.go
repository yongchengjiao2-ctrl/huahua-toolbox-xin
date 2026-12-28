package cut

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/planquote"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestMode18Catalog(t *testing.T) {
	var rev atomic.Int64
	rev.Store(1)
	release := catalog.ClientRelease{Schema: 1, AppID: "cut", Plans: []catalog.ClientPlan{}}
	release.Version = release.Digest()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		if token != "Bearer tester" && token != "Bearer ordinary" {
			t.Error("missing session")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case gwPrefix + "/client-config":
			json.NewEncoder(w).Encode(release)
		case gwPrefix + "/ai/catalog":
			if r.Header.Get("Cache-Control") != "no-store" {
				t.Error("missing no-store")
			}
			n := rev.Load()
			if n < 0 {
				w.WriteHeader(503)
				return
			}
			mode := "test"
			if n == 3 {
				mode = "live"
			} else if n == 4 {
				mode = "off"
			}
			json.NewEncoder(w).Encode(AICatalog{Version: "unchanged", RuntimeRev: n, RuntimeMode: mode, TestAccess: mode == "test" && token == "Bearer tester"})
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	e := &Engine{cloudFixture: true, DataDir: t.TempDir(), Hub: NewHub(), Version: cutClientVersion}
	h := NewAIHub(e)
	e.AI = h
	login := func(id string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.CloudURL, h.CloudTok, h.cloudUser = srv.URL, id, &CloudUser{ID: id}
	}
	login("tester")
	events, stop := e.Hub.Subscribe()
	defer stop()
	wait := func(n int64, locked, test bool) *AICatalog {
		t.Helper()
		rev.Store(n)
		h.refreshAsync(true)
		timeout := time.After(3 * time.Second)
		for {
			select {
			case <-events:
				c := h.Catalog(false)
				if c.RuntimeRev == max(n, 0) && c.BillingLocked == locked && c.TestAccess == test {
					return c
				}
			case <-timeout:
				t.Fatalf("no expected catalog update for %d", n)
			}
		}
	}
	h.Catalog(true)
	initial := wait(1, false, true)
	if initial.ConfigOwner != "tester" {
		t.Fatal("wrong owner")
	}
	if _, err := os.Stat(h.cachePath()); !os.IsNotExist(err) {
		t.Fatal("runtime catalog persisted")
	}
	q := planquote.TaskQuote{RuntimeRev: 1, TestAccess: true, Lines: []planquote.TaskLine{{}}}
	if !h.matchesRuntime(q) {
		t.Fatal("test quote rejected")
	}
	q.Lines[0].Final = 1
	if h.matchesRuntime(q) {
		t.Fatal("paid test line allowed")
	}
	q.Lines[0].Final = 0
	if next := wait(2, false, true); next.Version == initial.Version || h.matchesRuntime(q) {
		t.Fatal("stale quote or version")
	}
	if !wait(-1, true, false).Offline {
		t.Fatal("catalog network failure not shown as offline")
	}
	wait(2, false, true)
	login("ordinary")
	if c := h.Catalog(false); c.TestAccess || !c.BillingLocked || c.ConfigOwner != "ordinary" {
		t.Fatal("test access leaked")
	}
	h.refreshRelease()
	wait(2, true, false)
	wait(3, false, false)
	wait(4, true, false)
	if err := h.CloudLogout(); err != nil {
		t.Fatal(err)
	}
	if c := h.Catalog(false); c.TestAccess || !c.BillingLocked || c.RuntimeRev != 0 || c.ConfigOwner != "" {
		t.Fatal("logout leak")
	}
}
