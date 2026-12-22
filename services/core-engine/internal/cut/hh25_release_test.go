package cut

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
)

func TestHH25Cache(t *testing.T) {
	var status atomic.Int32
	status.Store(200)
	var conditional atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != gwPrefix+"/client-config" || r.Header.Get("Authorization") != "Bearer fixture" || !strings.Contains(r.URL.RawQuery, "cut.title") {
			t.Error("wrong request")
			w.WriteHeader(400)
			return
		}
		if r.Header.Get("If-None-Match") != "" {
			conditional.Store(true)
		}
		code := status.Load()
		if code != 200 && code != 201 {
			w.WriteHeader(int(code))
			return
		}
		v := catalog.ClientRelease{Schema: 1, AppID: "cut", Revision: int64(code) - 199, Plans: []catalog.ClientPlan{{FeatureID: "cut.title", Name: "标题"}}}
		v.Version = v.Digest()
		json.NewEncoder(w).Encode(v)
	}))
	defer srv.Close()
	e := &Engine{DataDir: t.TempDir(), Hub: NewHub()}
	newHub := func(token string) *AIHub {
		h := NewAIHub(e)
		h.CloudURL, h.CloudTok = srv.URL, token
		h.catalog = BuiltinCatalog()
		return h
	}
	events, stop := e.Hub.Subscribe()
	defer stop()
	syncView := func(h *AIHub, code int32) *AICatalog {
		t.Helper()
		status.Store(code)
		h.refreshRelease()
		select {
		case ev := <-events:
			if !strings.Contains(string(ev), "ai.catalog") {
				t.Fatal(string(ev))
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing event", code)
		}
		return h.Catalog(false)
	}
	h := newHub("fixture")
	if v := syncView(h, 200); v.Release == nil || v.Offline {
		t.Fatal(v)
	}
	e.AI = h
	w := httptest.NewRecorder()
	(&Server{E: e}).editCatalog(w, httptest.NewRequest("GET", "/api/cut/edit-skills", nil))
	if !strings.Contains(w.Body.String(), `"source":"builtin"`) {
		t.Fatal("managed client requested legacy skills")
	}
	if v := syncView(h, 503); !v.Offline || v.Release.Revision != 1 {
		t.Fatal(v)
	}
	if newHub("other").Catalog(false).Release != nil {
		t.Fatal("cross-session cache")
	}
	h = newHub("fixture")
	if v := h.Catalog(false); !v.Offline || v.Release == nil || v.Release.Revision != 1 {
		t.Fatal(v)
	}
	if v := syncView(h, 304); v.Offline || !conditional.Load() {
		t.Fatal("conditional reconnect")
	}
	if v := syncView(h, 201); v.Release.Revision != 2 {
		t.Fatal(v)
	}
	if err := os.WriteFile(h.release.path, []byte(`{"appId":"cut","version":"bad"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if newHub("fixture").Catalog(false).Release != nil {
		t.Fatal("invalid cache accepted")
	}
	if v := syncView(h, 403); !v.Release.Restricted || len(v.Release.Plans) != 0 {
		t.Fatal(v)
	}
}
