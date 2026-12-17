package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestCutChannelServerLocked(t *testing.T) {
	t.Setenv("HUAHUA_CUT_BILLING", "")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), WebDir: resolveCanonicalWebDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	admin, _ := bootstrapAdminHelper(t, app, srv.URL, "cut_admin", "Admin#2026!")
	user, _ := registerHelper(t, srv.URL, "cut_member", "Member#2026!", "剪辑用户")
	if admin == "" || user == "" || user == admin {
		t.Fatal("missing distinct admin and member sessions")
	}

	type object = map[string]any
	const prefix = "/api/v1/cut"
	const channels = "/admin/channels"
	request := func(t *testing.T, method, path, token string, body object, want int) object {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, prefix+path, &buf)
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %.300s", method, path, w.Code, want, w.Body.String())
		}
		ct := w.Header().Get("Content-Type")
		if path == "/admin-ui/" {
			if !strings.HasPrefix(ct, "text/html") || !strings.Contains(strings.ToLower(w.Body.String()), "<html") {
				t.Fatalf("invalid console HTML (%s)", ct)
			}
			return nil
		}
		var out object
		if !strings.HasPrefix(ct, "application/json") || json.Unmarshal(w.Body.Bytes(), &out) != nil || out == nil {
			t.Fatalf("%s %s: expected JSON object, got %s", method, path, ct)
		}
		return out
	}

	t.Run("routes", func(t *testing.T) {
		request(t, "GET", "/admin-ui/", "", nil, 200)
		request(t, "GET", "/ai/catalog", "", nil, 200)
		request(t, "GET", "/edit-skills", "", nil, 200)
		request(t, "GET", "/admin/edit-skills", user, nil, 403)
		request(t, "GET", "/admin/edit-skills", admin, nil, 200)
		request(t, "GET", "/v1/models", user, nil, 200)
		if request(t, "GET", "/admin/connectors", admin, nil, 200)["locked"] != true {
			t.Fatal("server must default to locked")
		}
	})
	t.Run("noCharge", func(t *testing.T) {
		balance := func() float64 {
			b := request(t, "GET", "/v1/balance", user, nil, 200)
			n, ok := b["micros"].(float64)
			if !ok {
				t.Fatalf("invalid balance: %v", b)
			}
			return n
		}
		before := balance()
		result := request(t, "POST", "/v1/chat/completions", user, object{"model": "draft-text", "messages": []object{{"role": "user", "content": "test"}}}, 403)
		failure, _ := result["error"].(object)
		if failure["code"] != "billing_locked" {
			t.Errorf("unexpected refusal: %v", result)
		}
		if after := balance(); after != before {
			t.Fatalf("balance changed: %v -> %v", before, after)
		}
	})
	t.Run("connectors", func(t *testing.T) {
		draft := object{"id": "a6.test", "name": "测试", "model": "draft-text", "capability": "title", "basePrice": 0.25, "multiplier": 2}
		request(t, "PUT", "/admin/connectors", admin, draft, 200)
		draft["enabled"] = true
		request(t, "PUT", "/admin/connectors", admin, draft, 400)
		draft["enabled"] = false
		draft["apiKey"] = "test-placeholder-only"
		saved := request(t, "PUT", "/admin/connectors", admin, draft, 200)
		if saved["hasKey"] != true || saved["apiKey"] != nil || saved["enabled"] == true {
			t.Fatal("draft secret leaked or activated")
		}
	})

	draft := object{"id": "demo", "name": "测试渠道", "baseUrl": "https://a6api.vip/v1", "directory": "openai", "headers": object{"X-Client-Name": "test"}, "rev": 0,
		"models": []any{
			object{"id": "draft-text", "kind": "text", "protocol": "chat", "capability": "title", "basePrice": 0.25, "multiplier": 2.0, "parameters": object{"temperature": 0.5, "max_tokens": 512.0}, "isDefault": true},
			object{"id": "draft-image", "kind": "image", "protocol": "images", "capability": "cover", "basePrice": 1.5, "multiplier": 1.0, "parameters": object{}, "isDefault": false},
		}}
	t.Run("memberDenied", func(t *testing.T) {
		request(t, "GET", channels, user, nil, 403)
		request(t, "PUT", channels, user, draft, 403)
		request(t, "DELETE", channels+"/demo", user, nil, 403)
	})
	t.Run("channels", func(t *testing.T) {
		list := func() []any {
			t.Helper()
			out := request(t, "GET", channels, admin, nil, 200)
			items, ok := out["items"].([]any)
			if !ok || out["locked"] != true {
				t.Fatalf("expected locked channel list: %v", out)
			}
			return items
		}
		if len(list()) != 0 {
			t.Fatal("expected empty channel store")
		}
		invalid := object{
			"apiKey":  "forbidden-marker",
			"headers": object{"Authorization": "forbidden-marker"},
			"baseUrl": "https://other.invalid/v1",
		}
		for field, value := range invalid {
			bad := maps.Clone(draft)
			bad[field] = value
			request(t, "PUT", channels, admin, bad, 400)
		}
		for field, value := range (object{
			"protocol":   "speech",
			"capability": "cover",
			"basePrice":  -1,
			"multiplier": 0,
			"parameters": object{"temperature": 2.1},
		}) {
			model := maps.Clone(draft["models"].([]any)[0].(object))
			model[field] = value
			bad := maps.Clone(draft)
			bad["models"] = []any{model}
			request(t, "PUT", channels, admin, bad, 400)
		}
		if len(list()) != 0 {
			t.Fatal("invalid channel was persisted")
		}
		saved := request(t, "PUT", channels, admin, draft, 200)
		rev, _ := saved["rev"].(float64)
		// Check the complete metadata contract before comparing the original
		// payload. Keep the actual response intact for update and list checks.
		checkMetadata := func(got object, want object) object {
			t.Helper()
			original := maps.Clone(got)
			for k, v := range want {
				if !reflect.DeepEqual(got[k], v) {
					t.Fatalf("%v metadata %s: got %v, want %v", got["id"], k, got[k], v)
				}
				delete(original, k)
			}
			return original
		}
		original := checkMetadata(saved, object{
			"accountId": "channel:demo", "supplierId": draft["baseUrl"], "credentialVersion": 0.0, "managedModels": true,
		})
		metadata := []object{
			{"source": "legacy", "status": "unverified", "inputs": []any{"text"}, "output": "text", "unit": "次",
				"ranges": object{"temperature": object{"min": 0.0, "max": 2.0}, "max_tokens": object{"min": 1.0, "max": 4096.0}}},
			{"source": "legacy", "status": "unverified", "inputs": []any{"text"}, "output": "image", "unit": "张"},
		}
		entries, ok := saved["models"].([]any)
		if !ok || len(entries) != len(metadata) {
			t.Fatalf("unexpected models: %v", saved["models"])
		}
		originalModels := make([]any, len(entries))
		for i, item := range entries {
			row, ok := item.(object)
			if !ok {
				t.Fatalf("invalid model %d: %v", i, item)
			}
			originalModels[i] = checkMetadata(row, metadata[i])
		}
		original["models"] = originalModels
		expected := maps.Clone(draft)
		expected["rev"] = rev
		if rev <= 0 || saved["id"] != "demo" || !reflect.DeepEqual(original, expected) || !reflect.DeepEqual(list(), []any{saved}) {
			t.Fatalf("invalid saved channel: %v", saved)
		}
		models := request(t, "GET", "/v1/models", user, nil, 200)
		if data, ok := models["data"].([]any); !ok || len(data) != 0 {
			t.Fatalf("locked drafts must not be offered for inference: %v", models)
		}
		saved["name"] = "渠道改名"
		saved["directory"] = "gemini"
		saved["baseUrl"] = "https://api.a6api.vip/v1"
		updated := request(t, "PUT", channels, admin, saved, 200)
		request(t, "PUT", channels, admin, saved, 409)
		next, _ := updated["rev"].(float64)
		if next <= rev || updated["name"] != saved["name"] || updated["directory"] != "gemini" || !reflect.DeepEqual(list(), []any{updated}) {
			t.Fatalf("update did not round-trip: %v", updated)
		}
		request(t, "DELETE", channels+"/demo", admin, nil, 200)
		if len(list()) != 0 {
			t.Fatal("channel survived deletion")
		}
	})
}
