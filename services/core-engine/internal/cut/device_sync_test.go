package cut

import (
	"context"
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestR17WatchReceipt(t *testing.T) {
	var rev atomic.Int64
	rev.Store(1)
	type ack struct {
		Device, Version, Failure string
		Revision                 int64
	}
	acks := make(chan ack, 20)
	ready := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case gwPrefix + "/client-config":
			w.Header().Set("X-HH-Config-Sync", "1")
			if rev.Load() < 0 {
				w.Write([]byte("{}"))
				return
			}
			v := catalog.ClientRelease{AppID: "cut", Schema: 1, Revision: rev.Load(), Plans: []catalog.ClientPlan{}}
			v.Version = v.Digest()
			if r.Header.Get("If-None-Match") == `"`+v.Version+`"` {
				w.WriteHeader(304)
				return
			}
			json.NewEncoder(w).Encode(v)
		case gwPrefix + "/client-config/watch":
			if r.URL.Query().Get("revision") == "1" {
				select {
				case ready <- struct{}{}:
				default:
				}
				for rev.Load() == 1 {
					select {
					case <-r.Context().Done():
						return
					case <-time.After(time.Millisecond * 5):
					}
				}
				w.Write([]byte(`{"changed":true}`))
				return
			}
			<-r.Context().Done()
		case gwPrefix + "/client-config/receipt":
			var v ack
			if json.NewDecoder(r.Body).Decode(&v) != nil {
				t.Error("bad receipt")
			}
			acks <- v
			w.WriteHeader(204)
		case gwPrefix + "/ai/catalog":
			json.NewEncoder(w).Encode(AICatalog{Version: "test", BillingLocked: true})
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer srv.Close()
	e := &Engine{cloudFixture: true, DataDir: t.TempDir(), Hub: NewHub()}
	h := NewAIHub(e)
	h.CloudURL, h.CloudTok, h.cloudUser = srv.URL, "local", &CloudUser{ID: "a"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.Catalog(true)
	go h.watchRevisions(ctx)
	wait := func(rev int64, failure string) ack {
		t.Helper()
		select {
		case a := <-acks:
			if a.Revision != rev || a.Failure != failure || len(a.Device) != 32 || len(a.Version) != 64 {
				t.Fatalf("bad revision/failure: %d/%s", a.Revision, a.Failure)
			}
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				h.mu.Lock()
				sending := h.release.sending
				h.mu.Unlock()
				if !sending {
					return a
				}
				time.Sleep(time.Millisecond)
			}
		case <-time.After(2 * time.Second):
		}
		t.Fatal("missing receipt", rev, failure)
		return ack{}
	}
	first := wait(1, "")
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("no watcher")
	}
	rev.Store(2)
	second := wait(2, "")
	if first.Version == second.Version || first.Device != second.Device {
		t.Fatal("receipt identity")
	}
	rev.Store(-1)
	h.refreshRelease()
	wait(2, "invalid")
	if cat := h.Catalog(false); !cat.BillingLocked || !cat.Offline || cat.Release.Revision != 2 {
		t.Fatal("bad manifest must keep locked offline copy")
	}
	rev.Store(2)
	h.refreshRelease()
	wait(2, "")
	if cat := h.Catalog(false); cat.Offline || !cat.BillingLocked {
		t.Fatal("reconnect or lock")
	}
	h.mu.Lock()
	h.CloudTok = "other"
	h.cloudUser = &CloudUser{ID: "b"}
	same := h.deviceLocked() == first.Device
	h.mu.Unlock()
	if same || h.Catalog(false).Release.Revision != 0 {
		t.Fatal("cross-account reuse")
	}
}

func TestR17PlanFields(t *testing.T) {
	yes := true
	v := catalog.ClientRelease{Schema: 1, Revision: 7, AppID: "cut", Plans: []catalog.ClientPlan{{
		FeatureID: "cut.copywrite", PlanID: "demo", SkillID: "demo", Description: "介绍", Category: "测试", Selected: &yes,
		Inputs:  &catalog.PlanInputs{Script: "required", Suggestion: "optional", Duration: "hidden", Voice: "optional", Sound: "hidden", Subtitle: "required"},
		Pricing: &catalog.PlanPricing{Unit: "minute", Points: 30, Basis: "input", Rounding: "ceil"},
	}}}
	v.Version = v.Digest()
	h := NewAIHub(&Engine{DataDir: t.TempDir()})
	h.CloudURL, h.CloudTok = "http://127.0.0.1", "synthetic"
	h.releaseLocked().data = &v
	h.requireRelease = true
	h.releaseLocked().gatewayReady = true
	var out AICatalog
	out.Capabilities = []AICapability{
		{ID: "copywrite", Services: []AIService{{ID: "public", FeatureID: "cut.copywrite", Cloud: true}}},
		{ID: "asr", Services: []AIService{{ID: "internal", FeatureID: "cut.asr", Cloud: true}}},
	}
	h.applyRelease(&out)
	if len(out.Capabilities) != 1 || out.Capabilities[0].ID != "copywrite" {
		t.Fatal("internal workflow step leaked as public capability")
	}
	h.catalog = &out
	h.releaseLocked().data = &catalog.ClientRelease{Schema: 1, AppID: "cut", Revision: 8, Plans: []catalog.ClientPlan{}}
	if _, err := h.StartTask("fixture", "copywrite", "public", nil); err == nil {
		t.Fatal("disabled feature accepted new task")
	}
	b, _ := json.Marshal(out)
	var round AICatalog
	if err := json.Unmarshal(b, &round); err != nil || !validRelease(round.Release) || round.Release.Version != v.Version {
		t.Fatal("display fields lost")
	}
	for _, change := range []func(*catalog.ClientPlan){
		func(p *catalog.ClientPlan) { p.SkillID = "mismatch" },
		func(p *catalog.ClientPlan) { p.Inputs = &catalog.PlanInputs{Script: "bad"} },
		func(p *catalog.ClientPlan) { p.Pricing = &catalog.PlanPricing{Unit: "call", Points: -1} },
		func(p *catalog.ClientPlan) { p.Selected = new(bool) },
	} {
		test := v
		test.Plans = append([]catalog.ClientPlan(nil), v.Plans...)
		change(&test.Plans[0])
		test.Version = test.Digest()
		if validRelease(&test) {
			t.Error("invalid form accepted")
		}
	}
}

func TestR17PollReconnect(t *testing.T) {
	var rev atomic.Int64
	rev.Store(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case gwPrefix + "/client-config":
			n := rev.Load()
			if n < 0 {
				w.WriteHeader(503)
				return
			}
			v := catalog.ClientRelease{Schema: 1, AppID: "cut", Revision: n, Plans: []catalog.ClientPlan{}}
			v.Version = v.Digest()
			json.NewEncoder(w).Encode(v)
		case gwPrefix + "/ai/catalog":
			json.NewEncoder(w).Encode(AICatalog{Version: "old", BillingLocked: true})
		default:
			t.Error("old server received a new protocol request")
		}
	}))
	defer srv.Close()
	e := &Engine{cloudFixture: true, DataDir: t.TempDir(), Hub: NewHub()}
	h := NewAIHub(e)
	h.CloudURL, h.CloudTok = srv.URL, "local"
	h.requireRelease = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.watchCatalog(ctx, time.Minute)
	wait := func(revision int64, offline bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			h.mu.Lock()
			c := h.release
			ok := c.managed() && c.offline == offline && c.data.Revision == revision
			h.mu.Unlock()
			if ok {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("revision %d offline %v not reached", revision, offline)
	}
	wait(1, false)
	rev.Store(-1)
	wait(1, true)
	rev.Store(3)
	wait(3, false)
}
