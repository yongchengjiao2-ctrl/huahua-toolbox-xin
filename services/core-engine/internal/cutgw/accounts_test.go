package cutgw

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountLegacyRotation(t *testing.T) {
	dir := t.TempDir()
	open := func() *Store {
		st, err := NewStore(dir, "fixture-master")
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := open()
	// Simulate pre-migration data: identical keys and channel IDs do not prove intent.
	write := func(name string, v any) {
		b, err := json.Marshal(v)
		if err != nil || os.WriteFile(filepath.Join(filepath.Dir(st.path), name), b, 0600) != nil {
			t.Fatal("fixture write")
		}
	}
	write("channels.json", map[string]any{"items": []json.RawMessage{json.RawMessage(strings.Replace(draftJSON, `"rev":0`, `"rev":1`, 1))}, "sealedKeys": map[string]string{"demo": st.seal("fixture-one")}})
	write("routes.json", []map[string]any{{"id": "legacy", "kind": "chat", "enabled": true, "channelId": "demo", "baseUrl": a6Base, "apiKey": st.seal("fixture-one")}})
	st = open()
	rt := Route{ID: "shared", BaseURL: a6Base, Kind: KindChat, ChannelID: "demo", UseChannelKey: true, Enabled: true}
	if _, err := st.Upsert(rt); err != nil {
		t.Fatal(err)
	}
	if st.routes[1].APIKey != "" {
		t.Fatal("stored key copy")
	}
	g := &Gateway{store: st}
	c := Channel{ID: "demo", Name: "demo", Rev: 1, Directory: "openai", BaseURL: a6Base}
	status, v := g.channelTransaction("PUT", c, "fixture-two", false)
	if status != 200 {
		t.Fatal(v)
	}
	saved := v.(Channel)
	if saved.CredentialVersion != 2 || len(saved.Impact) != 1 || !strings.Contains(saved.Impact[0], "shared") {
		t.Fatal(saved)
	}
	st = open()
	shared, key, err := st.Resolve(KindChat, "shared")
	if err != nil || key != "fixture-two" || shared.CredentialVersion != 2 || shared.AccountID != saved.AccountID {
		t.Fatal("rotation")
	}
	old, key, err := st.Resolve(KindChat, "legacy")
	if err != nil || key != "fixture-one" || old.UseChannelKey || old.AccountID == shared.AccountID || old.SupplierID != shared.SupplierID {
		t.Fatal("legacy isolation")
	}
	shared.UseChannelKey = false
	if _, err := st.Upsert(shared); err == nil {
		t.Fatal("silently detached")
	}
	shared.APIKey = "fixture-independent"
	if _, err := st.Upsert(shared); err != nil {
		t.Fatal(err)
	}
	if _, key, err := st.Resolve(KindChat, "shared"); err != nil || key != "fixture-independent" {
		t.Fatal("override")
	}
	if _, err := st.Upsert(rt); err != nil {
		t.Fatal(err)
	}
	rt.BaseURL += "/different"
	if _, err := st.Upsert(rt); err == nil {
		t.Fatal("shared across prefixes")
	}
	if _, _, err := st.Resolve(KindChat, "shared"); err != nil {
		t.Fatal(err)
	}
	saved.BaseURL = "https://api.a6api.vip/v1"
	if code, _ := g.channelTransaction("PUT", saved, "replacement", false); code != 409 {
		t.Fatal("changed referenced address")
	}
	if code, _ := g.channelTransaction("DELETE", saved, "", false); code != 409 {
		t.Fatal("deleted referenced channel")
	}
}

func TestAccountAdminIntegration(t *testing.T) {
	e := newEnv(t)
	balance := e.balance()
	channel := map[string]any{"name": "demo", "id": "demo", "directory": "openai", "baseUrl": a6Base, "credential": "fixture-original"}
	put := func() {
		t.Helper()
		b := e.admin("PUT", "/admin/channels", channel, 200)
		if bytes.Contains(b, []byte("fixture-")) {
			t.Fatal("credential echoed")
		}
	}
	put()
	r := Route{ID: "ref", Kind: KindChat, Name: "ref", Capability: "title", Model: "model", BaseURL: a6Base, Enabled: true, UseChannelKey: true, ChannelID: "demo", Price: 1}
	e.admin("PUT", "/admin/routes", r, 200)
	r.ID = "own"
	r.UseChannelKey = false
	r.APIKey = "fixture-own"
	e.admin("PUT", "/admin/routes", r, 200)
	channel["rev"] = 1
	channel["credential"] = "fixture-rotated"
	put()
	calls := 0
	e.gw.client = &http.Client{Transport: connectorRT(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 || req.URL.String() != a6Base+"/chat/completions" || req.Header.Get("Authorization") != "Bearer fixture-rotated" {
			t.Fatal("unexpected upstream")
		}
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": []string{"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	rt, k, err := e.gw.store.Resolve(KindChat, "ref")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := e.gw.upstream(context.Background(), rt, k, "/chat/completions", "application/json", nil)
	if err != nil || resp.StatusCode != 307 || calls != 1 {
		t.Fatal("redirect followed")
	}
	resp.Body.Close()
	channel["rev"] = 2
	delete(channel, "credential")
	channel["disabled"] = true
	put()
	b := e.admin("GET", "/admin/channels", nil, 200)
	if !bytes.Contains(b, []byte("ref · title")) || bytes.Contains(b, []byte("own")) {
		t.Fatal(string(b))
	}
	if _, key, err := e.gw.store.Resolve(KindChat, "ref"); err == nil || key != "" {
		t.Fatal("disabled reference resolved")
	}
	if _, key, err := e.gw.store.Resolve(KindChat, "own"); err != nil || key != "fixture-own" {
		t.Fatal("override changed")
	}
	catalog, _ := json.Marshal(e.gw.Catalog())
	if bytes.Contains(catalog, []byte(`"id":"ref"`)) || !bytes.Contains(catalog, []byte(`"id":"own"`)) || bytes.Contains(catalog, []byte("accountId")) {
		t.Fatal(string(catalog))
	}
	b = e.admin("GET", "/admin/routes", nil, 200)
	if bytes.Contains(b, []byte("fixture-")) || bytes.Contains(b, []byte("enc:")) || !bytes.Contains(b, []byte(`"credentialBlocked":true`)) {
		t.Fatal("unsafe route metadata")
	}
	channel["rev"] = 3
	channel["disabled"] = false
	put()
	if _, key, err := e.gw.store.Resolve(KindChat, "ref"); err != nil || key != "fixture-rotated" || e.balance() != balance {
		t.Fatal("restore or wallet mismatch")
	}
}

func TestAccountConnectorCheck(t *testing.T) {
	e := newEnv(t)
	c := map[string]any{"id": "demo", "name": "demo", "directory": "openai", "baseUrl": a6Base, "credential": "fixture-first"}
	e.admin("PUT", "/admin/channels", c, 200)
	rt := Route{ID: "linked", Name: "linked", ChannelID: "demo", UseChannelKey: true, Model: "mock", Capability: "title", BasePrice: 1, Multiplier: 1, BaseURL: "https://other.invalid/v1"}
	e.admin("PUT", "/admin/connectors", rt, 400)
	rt.BaseURL = a6Base
	e.admin("PUT", "/admin/connectors", rt, 200)
	c["rev"] = 1
	c["credential"] = "fixture-next"
	c["impact"] = []string{}
	e.admin("PUT", "/admin/channels", c, 409)
	delete(c, "impact")
	e.admin("PUT", "/admin/channels", c, 200)
	calls := 0
	e.gw.opt.Client = &http.Client{Transport: connectorRT(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != a6Base+"/models" || req.Header.Get("Authorization") != "Bearer fixture-next" {
			t.Error("invalid probe")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"mock"}]}`))}, nil
	})}
	e.admin("POST", "/admin/connectors/check", map[string]string{"id": rt.ID}, 200)
	c["rev"] = 2
	c["disabled"] = true
	delete(c, "credential")
	e.admin("PUT", "/admin/channels", c, 200)
	e.admin("POST", "/admin/connectors/check", map[string]string{"id": rt.ID}, 400)
	if calls != 1 {
		t.Fatal("disabled probe sent")
	}
}
