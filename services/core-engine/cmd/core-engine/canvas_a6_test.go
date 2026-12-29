package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"huahua-toolbox/core-engine/internal/yingce"
)

type canvasA6Transport func(*http.Request) (*http.Response, error)

func (f canvasA6Transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Use the complete application (including admin permissions, encrypted disk
// store, quoting, model catalog and gateway). No network key or live user.
func TestCanvasA6AdminBindAndMemberGateway(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	t.Setenv("HUAHUA_ENABLE_POINTS_BILLING", "false")
	const fake = "test-credential-only-not-a-real-key"
	var chatCalls, imageCalls atomic.Int32
	var chatFailure atomic.Bool
	mock := canvasA6Transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api-a6api.asia" || r.URL.RawQuery != "" {
			t.Errorf("unexpected upstream target")
			return nil, io.EOF
		}
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer " + fake:
		case "Bearer redirect-key":
			w.Header().Set("Location", "https://wrong.invalid/")
			w.WriteHeader(307)
			return w.Result(), nil
		default:
			w.WriteHeader(401)
			_, _ = io.WriteString(w, r.Header.Get("Authorization"))
			return w.Result(), nil
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"gpt-4.1-mini"},{"id":"gpt-image-1"},{"id":"extra-model"},{"id":"text-embedding-3-small"},{"id":"gpt-4.1-mini"},{"id":"`+fake+`"}]}`)
		case "POST /v1/chat/completions":
			if chatFailure.Load() {
				_, _ = io.WriteString(w, `{"error":{"message":"`+fake+`"}}`)
				return w.Result(), nil
			}
			chatCalls.Add(1)
			var input struct {
				Model    string `json:"model"`
				Messages []any  `json:"messages"`
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Model != "gpt-4.1-mini" || len(input.Messages) == 0 {
				t.Error("wrong chat payload")
			}
			_, _ = io.WriteString(w, `{"id":"test","choices":[{"message":{"role":"assistant","content":"A6 sent this text"}}]}`)
		case "POST /v1/images/generations":
			imageCalls.Add(1)
			var input struct{ Model, Prompt string }
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Model != "gpt-image-1" || input.Prompt == "" {
				t.Error("wrong image payload")
			}
			_, _ = io.WriteString(w, `{"data":[{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}]}`)
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			w.WriteHeader(404)
		}
		return w.Result(), nil
	})
	web := resolveCanonicalWebDir()
	data := t.TempDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: data, AnchorDir: t.TempDir(), WebDir: web, AdminDir: legacyAdminDir(t, web), PublicURL: "https://test.invalid", HTTPClient: &http.Client{Transport: mock}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "a6_root", "Test#2026!")
	alice, _ := seedSiteMember(t, app, "alice_a6", "Member#2026!", "Alice")
	bob, _ := seedSiteMember(t, app, "bob_a6", "Member#2026!", "Bob")
	call := func(token, path, body string, want int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("X-Admin-Reason", "maintenance")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), fake) || strings.Contains(w.Body.String(), "wrong-credential") {
			t.Fatal("secret in response")
		}
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %.350s", path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	const path = "/api/v1/portal/admin/yingce/channels/a6"
	const catalog = "/api/v1/yingce/canvas-catalog"
	const chat = "/api/v1/yingce/official-gateway/v1/chat/completions"
	const body = `{"model":"gpt-4.1-mini","messages":[{"role":"user","content":"test"}]}`
	check := `{"action":"check","apiKey":"` + fake + `"}`
	call("", path, check, 401)
	call(alice, path, check, 403)
	call(root, path, `{"action":"check","apiKey":"wrong-credential"}`, 400)
	call(root, path, `{"action":"check","apiKey":"redirect-key"}`, 400)
	call(root, path, `{"action":"check","apiKey":"`+fake+`","baseUrl":"https://wrong.invalid"}`, 400)
	found := call(root, path, check, 200)
	if strings.Count(found, "gpt-4.1-mini") != 1 || strings.Contains(found, "embedding") {
		t.Fatal("discovery filtering")
	}
	call(root, path, `{"action":"bind","models":["unknown"],"apiKey":"`+fake+`"}`, 400)
	call(root, path, `{"action":"test","models":["gpt-4.1-mini"],"apiKey":"`+fake+`"}`, 200)
	call(root, path, `{"action":"bind","models":["gpt-4.1-mini","gpt-image-1"],"apiKey":"`+fake+`"}`, 200)
	persisted, err := os.ReadFile(filepath.Join(data, "yingce_channels_v6.json"))
	if err != nil || bytes.Contains(persisted, []byte(fake)) || !bytes.Contains(persisted, []byte("cipherText")) {
		t.Fatal("credential not encrypted")
	}
	call("", catalog, "", 401)
	for _, member := range []string{alice, bob} {
		raw := call(member, catalog, "", 200)
		if !strings.Contains(raw, "gpt-image-1") || strings.Contains(raw, "extra-model") || strings.Contains(raw, "api-a6api") || strings.Contains(raw, "apiKey") {
			t.Fatal("unexpected public catalog")
		}
		if !strings.Contains(call(member, chat, body, 200), "A6 sent this text") {
			t.Fatal("response was not upstream content")
		}
	}
	if chatCalls.Load() != 3 {
		t.Fatal("expected one probe and two real gateway calls")
	}
	chatFailure.Store(true)
	if strings.Contains(call(alice, chat, body, 502), fake) {
		t.Fatal("upstream error disclosed credentials")
	}
	chatFailure.Store(false)
	call(alice, chat, strings.Replace(body, "gpt-4.1-mini", "extra-model", 1), 503)
	image := call(alice, "/api/v1/yingce/official-gateway/v1/images/generations", `{"model":"gpt-image-1","prompt":"fixture","response_format":"b64_json"}`, 200)
	if imageCalls.Load() != 1 || !strings.Contains(image, "b64_json") {
		t.Fatal("image was not routed to selected channel")
	}
	call(root, path, `{"action":"bind","useStored":true,"models":["gpt-4.1-mini"]}`, 200)
	if strings.Contains(call(bob, catalog, "", 200), "gpt-image-1") {
		t.Fatal("removed model is still available")
	}
	channels := currentYingceSidecar().yingceCh.ListActiveUpstreamChannels()
	if len(channels) != 1 {
		t.Fatal("rebinding duplicated channel")
	}
	call(root, "/api/v1/portal/admin/yingce/channels/probe", `{"channelId":"`+channels[0].ID+`"}`, 200)
	if strings.Contains(call(bob, catalog, "", 200), "extra-model") {
		t.Fatal("probing added models")
	}
	call(root, "/api/v1/portal/admin/yingce/canvas-models/listing", `{"modelKey":"gpt-4.1-mini","listed":false}`, 200)
	call(alice, chat, body, 503)
	call(root, "/api/v1/portal/admin/yingce/channels/toggle", `{"channelId":"`+channels[0].ID+`","enabled":false}`, 200)
	call(bob, chat, body, 503)
	if chatCalls.Load() != 3 {
		t.Fatal("unavailable models called upstream")
	}
	restored, err := yingce.NewChannelStore(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = restored.ConfigureCanvasA6(t.Context(), "member", false, yingce.CanvasA6Request{Action: "check", UseStored: true}); err == nil {
		t.Fatal("non-admin could access stored credentials")
	}
}
