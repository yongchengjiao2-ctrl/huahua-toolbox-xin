package cut

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
)

// Use the same entry points as the desktop: an explicit first read, then
// non-refreshing reads after the hub signals a change.
func TestHH47DesktopRelease(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer upstream.Close()
	e, err := NewEngine(t.TempDir(), cutClientVersion)
	if err != nil {
		t.Fatal(err)
	}
	h := e.AI
	h.CloudURL, h.CloudTok, h.cloudUser = upstream.URL, "fixture", &CloudUser{ID: "one"}
	for _, refresh := range []bool{false, true} {
		c := h.Catalog(refresh)
		if !c.BillingLocked || c.RuntimeMode != "off" || c.TestAccess || c.AgentTurns || c.Release != nil && len(c.Release.Plans) > 0 {
			t.Fatal("release must remain locked")
		}
		for _, cap := range c.Capabilities {
			for _, svc := range cap.Services {
				if svc.Cloud || !svc.Local {
					t.Fatal("nonlocal service exposed")
				}
			}
		}
	}
	if _, err = h.cloudCall(t.Context(), "POST", "/test", "", nil); err != errMCPOnly {
		t.Fatal("gateway not blocked")
	}
	if requests.Load() != 0 {
		t.Fatal("unexpected upstream")
	}
}

func TestHH47LegacyLoopback(t *testing.T) {
	v, fs := ClientProfile()
	if v != "6.9.33" || !slices.Contains(fs, "cut.copywrite") || !slices.Contains(fs, "cut.agent") || !slices.Contains(fs, "cut.sfx.video") {
		t.Fatal(v, fs)
	}
	var state atomic.Int32
	var drafts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case gwPrefix + "/edit-skills":
			drafts.Add(1)
		case gwPrefix + "/ai/catalog":
			json.NewEncoder(w).Encode(AICatalog{Version: "gateway", Capabilities: []AICapability{{ID: "title", Services: []AIService{{ID: "route", Name: "route"}}}}})
		case gwPrefix + "/client-config":
			if r.URL.Query().Get("schema") != "1" || r.URL.Query().Get("version") != v {
				t.Error("wrong client profile")
			}
			if r.Header.Get("Authorization") != "Bearer first" {
				w.WriteHeader(403)
				return
			}
			n := state.Load()
			if n < 0 {
				w.WriteHeader(503)
				return
			}
			release := catalog.ClientRelease{AppID: "cut", Schema: 1, Revision: int64(n), Plans: []catalog.ClientPlan{}}
			if n == 1 || n == 2 {
				release.Plans = append(release.Plans, catalog.ClientPlan{FeatureID: "cut.title", Name: "published", PlanName: "skill", Hash: []string{"", "model-a", "model-b"}[n], Rates: []catalog.PublicRate{{FeatureID: "cut.title", Micros: 1200000, Unit: "次"}}})
			}
			release.Version = release.Digest()
			json.NewEncoder(w).Encode(release)
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer server.Close()
	e := &Engine{DataDir: t.TempDir(), Hub: NewHub(), Version: "6.9.33"}
	h := NewAIHub(e)
	e.AI = h
	h.client = server.Client()
	registerCloudRunners(h)
	h.CloudURL, h.CloudTok, h.cloudUser = server.URL, "first", &CloudUser{ID: "one"}
	t.Cleanup(func() { // 后台可能还在刷新目录、写缓存：连着 0.1 秒没有动静再删临时目录
		for idle, end := 0, time.Now().Add(5*time.Second); idle < 5 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			h.mu.Lock()
			if h.fetching || h.release != nil && h.release.fetching {
				idle = 0
			} else {
				idle++
			}
			h.mu.Unlock()
		}
	})
	events, stop := e.Hub.Subscribe()
	defer stop()
	wait := func(n int32, done func(*AICatalog) bool) {
		t.Helper()
		state.Store(n)
		h.syncedCatalog(true)
		timeout := time.After(3 * time.Second)
		again := time.NewTicker(100 * time.Millisecond) // 上一次刷新还没回来时，这次会被合并掉；软件里也是定时再查
		defer again.Stop()
		for {
			select {
			case <-again.C:
				h.syncedCatalog(true)
			case <-events:
				cat := h.syncedCatalog(false)
				if cat.Release != nil && done(cat) {
					return
				}
			case <-timeout:
				t.Fatal("missing catalog update", n)
			}
		}
	}
	visible := func(cat *AICatalog) bool {
		for _, cap := range cat.Capabilities {
			for _, s := range cap.Services {
				if s.Cloud && s.Available {
					return true
				}
			}
		}
		return false
	}
	state.Store(-1)
	if initial := h.syncedCatalog(false); initial.Release == nil || !initial.BillingLocked || visible(initial) {
		t.Fatal("cloud access before subscription")
	}
	wait(-1, func(c *AICatalog) bool { return c.Offline && c.BillingLocked && !visible(c) })
	w := httptest.NewRecorder()
	(&Server{E: e}).editCatalog(w, httptest.NewRequest("GET", "/api/cut/edit-skills", nil))
	if drafts.Load() != 0 || !strings.Contains(w.Body.String(), `"source":"builtin"`) {
		t.Fatal("public draft fetched")
	}
	empty := func(c *AICatalog) bool {
		return c.Release.Version != "" && !c.Offline && !c.Release.Restricted && len(c.Release.Plans) == 0 && !visible(c)
	}
	wait(0, empty)
	for i, hash := range []string{"model-a", "model-b"} {
		wait(int32(i+1), func(c *AICatalog) bool {
			return c.ConfigOwner == "one" && len(c.Release.Plans) == 1 && c.Release.Plans[0].Hash == hash && visible(c)
		})
	}
	wait(-1, func(c *AICatalog) bool { return c.Offline && !visible(c) && c.BillingLocked && c.Release.Revision == 2 })
	wait(3, empty)
	wait(1, func(c *AICatalog) bool { return c.Release.Revision == 1 && visible(c) })
	h.mu.Lock()
	h.CloudTok, h.cloudUser = "other", &CloudUser{ID: "two"}
	h.mu.Unlock()
	if c := h.syncedCatalog(false); c.ConfigOwner != "two" || len(c.Release.Plans) != 0 || visible(c) || !c.BillingLocked {
		t.Fatal("cross-account leak")
	}
	wait(1, func(c *AICatalog) bool { return c.Release.Restricted && !visible(c) && c.BillingLocked })
}
