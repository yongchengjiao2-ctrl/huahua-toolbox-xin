package yingce

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type sharedTestTransport func(*http.Request) (*http.Response, error)

func (fn sharedTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestSharedMultipleModels(t *testing.T) {
	dir := t.TempDir()
	cs, err := NewChannelStore(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := NewPricingStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	const first = "gpt-4.1-mini"
	const standby = "gpt-4.1"
	const host = "https://example.net/v1"
	const fake = "non-production-test-value"
	var count int
	var posts []string
	var fail string
	transport := sharedTestTransport(func(r *http.Request) (*http.Response, error) {
		count++
		if r.Header.Get("Authorization") != "Bearer "+fake || r.URL.Scheme != "https" {
			t.Fatal("incorrect credential target")
		}
		if r.URL.Host != "example.net" && r.URL.Host != "second.example.net" && r.URL.Host != "api-a6api.asia" {
			t.Fatal("incorrect endpoint")
		}
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"gpt-4.1-mini"},{"id":"gpt-4.1"},{"id":"gpt-image-1"},{"id":"gpt-5"}]}`)
		case "/v1/chat/completions":
			var req struct {
				Model  string
				Stream bool
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || !req.Stream {
				t.Fatal("expected streaming call")
			}
			posts = append(posts, r.URL.Host+"/"+req.Model)
			if req.Model == first && fail == "json" {
				io.WriteString(w, `{"choices":[]}`)
				break
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"OK"}}]}`+"\n\n")
			if req.Model == first && fail == "partial" {
				break
			}
			io.WriteString(w, "data: "+`{"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		default:
			t.Fatal("unexpected path")
		}
		return w.Result(), nil
	})
	cs.SetHTTPClient(&http.Client{Transport: transport})
	req := SharedChannelRequest{CanvasA6Request: CanvasA6Request{Action: "bind", Models: []string{first}, APIKey: fake}, BaseURL: host, Name: "同一渠道"}
	save := func(r SharedChannelRequest) (CanvasA6Result, error) {
		return cs.ConfigureSharedChannel(t.Context(), "owner", true, r)
	}
	if _, err := cs.ConfigureSharedChannel(t.Context(), "member", false, req); err == nil || count != 0 {
		t.Fatal("member should not reach the provider")
	}
	a, err := save(req)
	if err != nil || a.ID == "" {
		t.Fatal(a, err)
	}
	req.APIKey = ""
	req.SourceID = a.ID
	req.UseStored = true
	req.Version = 1
	req.Models = []string{standby}
	incompatible := req
	incompatible.BaseURL = "https://second.example.net/v1"
	if _, err = save(incompatible); err == nil || count != 1 {
		t.Fatal("credential must stay on original endpoint")
	}
	b, err := save(req)
	if err != nil || b.ID == a.ID || !b.Bound {
		t.Fatal(b, err)
	}
	req.SourceID = ""
	req.ID = b.ID
	req.Action = "stream"
	if result, err := save(req); err != nil || !result.Tested {
		t.Fatal(result, err)
	}
	req.Action = "bind"
	if _, err := save(req); err != nil {
		t.Fatal(err)
	}
	if _, err := save(req); err == nil {
		t.Fatal("stale update accepted")
	}
	if len(cs.ListActiveUpstreamChannels()) != 2 {
		t.Fatal("wrong number of channels")
	}
	for _, r := range []struct{ id, other, model string }{{a.ID, b.ID, first}, {b.ID, a.ID, standby}} {
		chosen, cred, err := cs.ResolveForTaskWithModel("", "", "a6api-chat", r.model)
		if err != nil || chosen.ID != r.id || cred["apiKey"] != fake {
			t.Fatal("wrong model routing", err)
		}
		if _, _, err = cs.ResolveForTaskWithModel("", r.other, "a6api-chat", r.model); err == nil {
			t.Fatal("cross-channel model accepted")
		}
	}
	raw, err := os.ReadFile(dir + "/yingce_channels_v6.json")
	if err != nil || strings.Contains(string(raw), fake) {
		t.Fatal("unexpected channel storage", err)
	}
	restored, err := NewChannelStore(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	restored.SetHTTPClient(&http.Client{Transport: transport})
	cs = restored
	catalog := func() []CanvasCatalogModel { return BuildCanvasModelCatalog(ps, cs, nil) }
	if err := ps.SetCanvasDefaultModel(catalog(), "text", first, "owner"); err != nil {
		t.Fatal(err)
	}
	if cs.CutDialogModel(ps) != first || CanvasDefaultModelMap(catalog())["text"] != first {
		t.Fatal("default mismatch")
	}
	posts = nil
	fail = "json"
	text, err := cs.StreamCutDialog(t.Context(), ps, first, "system", "input", nil)
	if err != nil || text != "OK" || strings.Join(posts, ",") != "example.net/"+first+",example.net/"+standby {
		t.Fatal("standby", posts, err)
	}
	posts = nil
	if _, err = cs.StreamCutDialogChecked(t.Context(), ps, first, "system", "input", nil, func() bool { return false }); err == nil || len(posts) != 1 {
		t.Fatal("retried revoked access")
	}
	posts = nil
	fail = "partial"
	if _, err = cs.StreamCutDialog(t.Context(), ps, first, "system", "input", nil); err == nil || len(posts) != 1 {
		t.Fatal("must not splice partial output")
	}
	fail = ""
	posts = nil
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = cs.StreamCutDialog(cancelled, ps, first, "system", "input", nil); !errors.Is(err, context.Canceled) || len(posts) > 0 {
		t.Fatal("cancellation bypassed")
	}
	if err := ps.SetCanvasDefaultModel(catalog(), "text", standby, "owner"); err != nil || cs.CutDialogModel(ps) != standby {
		t.Fatal(err)
	}
	if _, err := cs.SetChannelEnabled("owner", true, b.ID, false); err != nil || cs.CutDialogModel(ps) != first {
		t.Fatal("disabled model still active", err)
	}
	req.ID = ""
	req.APIKey = fake
	req.Version = 0
	req.UseStored = false
	req.Models = []string{"gpt-5"}
	req.BaseURL = "https://second.example.net/v1"
	c, err := save(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = ps.SetCanvasDefaultModel(catalog(), "text", first, "owner"); err != nil {
		t.Fatal(err)
	}
	posts = nil
	fail = "json"
	if _, err = cs.StreamCutDialog(t.Context(), ps, first, "system", "input", nil); err == nil || len(posts) != 1 {
		t.Fatal("must not send content to a different endpoint", posts)
	}
	if err := cs.DeleteChannelVersion("owner", true, b.ID, 2); err == nil {
		t.Fatal("stale deletion")
	}
	if err := cs.DeleteChannelVersion("owner", true, b.ID, 3); err != nil {
		t.Fatal(err)
	}
	if err := cs.DeleteChannel("owner", true, c.ID); err != nil {
		t.Fatal(err)
	}
	if len(cs.ListActiveUpstreamChannels()) != 1 || cs.CutDialogModel(ps) != first {
		t.Fatal("unrelated channel mutated")
	}
	for i := range 2 {
		_, err := cs.ConfigureCanvasA6(t.Context(), "owner", true, CanvasA6Request{Action: "bind", APIKey: fake, Models: []string{standby}})
		if err != nil || len(cs.ListActiveUpstreamChannels()) != 2 {
			t.Fatal("fixed endpoint compatibility", i, err)
		}
	}
}

func TestSharedBasePolicy(t *testing.T) {
	for _, url := range []string{"http://example.com", "https://localhost:9000", "https://10.1.2.3/v1", "https://user@api.example.net", "https://a.example.net/v1?token=fake", "https://[::1]", "https://x.example.com/../v1", "https://169.254.169.254", "https://100.64.0.3"} {
		if _, err := sharedChannelBase(url); err == nil {
			t.Fatal(url)
		}
	}
}
