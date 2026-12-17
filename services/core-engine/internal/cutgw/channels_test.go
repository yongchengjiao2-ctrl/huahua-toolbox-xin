package cutgw

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func draftGateway(t *testing.T) *Gateway {
	return &Gateway{store: &Store{path: filepath.Join(t.TempDir(), "routes.json")}}
}

func draftRequest(g *Gateway, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	g.channels(w, httptest.NewRequest(method, Prefix+"/admin"+path, strings.NewReader(body)), path)
	return w
}

const draftJSON = `{"id":"demo","name":"测试","baseUrl":"https://a6api.vip/v1","directory":"openai","headers":{"User-Agent":"Huahua/1.0","X-Client-Name":"Desktop"},"models":[],"rev":0}`

func TestChannelDraftLifecycle(t *testing.T) {
	g := draftGateway(t)
	check := func(method, path, body string, status int) []byte {
		t.Helper()
		w := draftRequest(g, method, path, body)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	const path = "/channels"
	empty := check("GET", path, "", 200)
	if !bytes.Contains(empty, []byte(`"items":[]`)) || !bytes.Contains(empty, []byte(`"locked":true`)) {
		t.Fatal(string(empty))
	}
	first := check("PUT", path, draftJSON, 200)
	var c Channel
	if json.Unmarshal(first, &c) != nil || c.Rev != 1 || c.Models == nil || len(c.Models) != 0 {
		t.Fatal(string(first))
	}
	check("PUT", path, draftJSON, 409)
	c.Directory = "gemini"
	c.BaseURL = "https://api.a6api.vip/v1"
	for _, spec := range []string{"text chat vision", "text json copywrite", "text chat title", "text json translate", "text chat agent", "image images cover", "video video video", "audio speech tts", "audio transcriptions asr", "audio sfx sfx"} {
		a := strings.Fields(spec)
		c.Models = append(c.Models, ChannelModel{ID: "model/" + a[2], Kind: a[0], Protocol: a[1], Capability: a[2], BasePrice: 0.25, Multiplier: 2, Parameters: map[string]float64{"temperature": 2, "max_tokens": 4096}, IsDefault: true})
	}
	body, _ := json.Marshal(c)
	saved := check("PUT", path, string(body), 200)
	if !bytes.Contains(saved, []byte(`"rev":2`)) {
		t.Fatal(string(saved))
	}
	check("PUT", path, string(body), 409)
	g = &Gateway{store: &Store{path: g.store.path}}
	if !bytes.Contains(check("GET", path, "", 200), bytes.TrimSpace(saved)) {
		t.Fatal("draft not persisted")
	}
	check("DELETE", path+"/demo", "", 200)
	check("DELETE", path+"/demo", "", 404)
	check("PUT", path, string(saved), 409)
	check("PUT", path, draftJSON, 200)
	check("PUT", path, string(first), 409)
	if _, err := os.Stat(g.store.path); !os.IsNotExist(err) {
		t.Fatal("draft wrote to route store")
	}
}

func TestChannelDraftValidation(t *testing.T) {
	g := draftGateway(t)
	const model = `{"id":"demo","kind":"text","protocol":"json","capability":"agent","basePrice":1,"multiplier":1,"parameters":{"temperature":0,"max_tokens":1},"isDefault":false}`
	valid := strings.Replace(draftJSON, "[]", "["+model+"]", 1)
	for _, change := range [][2]string{
		{"https://", "http://"}, {"vip/v1", "vip.evil/v1"}, {"openai", "custom"}, {"User-Agent", "Authorization"}, {"Huahua/1.0", "Bearer dummy"}, {"Desktop", `a\r\nb`},
		{`"rev":0`, `"apiKey":"dummy"`}, {`"rev":0`, `"enabled":true`}, {"json", "images"}, {"agent", "asr"}, {"text", "audio"}, {"temperature", "other"}, {"temperature\":0", "temperature\":2.1"}, {"max_tokens\":1", "max_tokens\":4097"}, {"max_tokens\":1", "max_tokens\":1.5"}, {"basePrice\":1", "basePrice\":0"}, {"multiplier\":1", "multiplier\":-1"}, {model, model + "," + model},
	} {
		body := strings.Replace(valid, change[0], change[1], 1)
		if w := draftRequest(g, "PUT", "/channels", body); w.Code != 400 {
			t.Errorf("%v: %d", change, w.Code)
		}
	}
	if draftRequest(g, "PUT", "/channels", valid+"{}").Code != 400 {
		t.Fatal("accepted trailing JSON")
	}
	if draftRequest(g, "PUT", "/channels", valid).Code != 200 {
		t.Fatal("rejected lower bounds")
	}
}

func TestChannelConcurrentSave(t *testing.T) {
	g := draftGateway(t)
	first := draftRequest(g, "PUT", "/channels", draftJSON).Body.String()
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- draftRequest(g, "PUT", "/channels", first).Code }()
	}
	a, b := <-codes, <-codes
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatalf("got %d %d", a, b)
	}
}

func TestChannelCorruptFile(t *testing.T) {
	g := draftGateway(t)
	path := filepath.Join(filepath.Dir(g.store.path), "channels.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if draftRequest(g, "PUT", "/channels", draftJSON).Code != 500 {
		t.Fatal("expected storage failure")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
		t.Fatal("corrupt file overwritten")
	}
}

func TestChannelManualMapping(t *testing.T) {
	g := draftGateway(t)
	c := Channel{ID: "manual", Name: "音效联调", Directory: "manual", BaseURL: seedURL, Models: []ChannelModel{{ID: "sample", Kind: "audio", Protocol: "sfx", Capability: "sfx", Mode: "video", Product: "cut", DisplayName: "视频拟音", BasePrice: 6, Multiplier: 1}}}
	put := func(want int) {
		t.Helper()
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if r := draftRequest(g, "PUT", "/channels", string(raw)); r.Code != want {
			t.Fatalf("%d: %s", r.Code, r.Body)
		}
	}
	for _, addr := range []string{"http://example.invalid", "https://user@example.invalid", "https://example.invalid/?token=invalid"} {
		c.BaseURL = addr
		put(400)
	}
	c.BaseURL = seedURL
	c.Models[0].Mode = "unknown"
	put(400)
	c.Models[0].Mode = "video"
	put(200)
	list := draftRequest(g, "GET", "/channels", "")
	if !strings.Contains(list.Body.String(), "视频拟音") || !strings.Contains(list.Body.String(), `"product":"cut"`) {
		t.Fatal(list.Body.String())
	}
	if _, err := os.Stat(g.store.path); !os.IsNotExist(err) {
		t.Fatal("manual draft should not publish")
	}
}

func TestChannelCredentialLifecycle(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, "local-test-master")
	if err != nil {
		t.Fatal(err)
	}
	g := &Gateway{store: store}
	g.opt.Locked = true
	const marker = "local-test-placeholder"
	put := func(rev int, extra string, status int) {
		body := strings.Replace(draftJSON, `"rev":0`, fmt.Sprintf(`"rev":%d%s`, rev, extra), 1)
		w := draftRequest(g, "PUT", "/channels", body)
		if w.Code != status || strings.Contains(w.Body.String(), marker) {
			t.Fatalf("unexpected result: %d", w.Code)
		}
	}
	put(0, `,"credential":"local-test-placeholder"`, 200)
	put(1, "", 200)
	put(1, `,"clearKey":true`, 409)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(store.path), "channels.json"))
	if err != nil || bytes.Contains(b, []byte(marker)) || !bytes.Contains(b, []byte("enc:")) {
		t.Fatal("expected sealed channel credential")
	}
	list := draftRequest(g, "GET", "/channels", "").Body.String()
	if strings.Contains(list, marker) || strings.Contains(list, "enc:") || !strings.Contains(list, `"hasKey":true`) {
		t.Fatal("invalid key status")
	}
	rt := Route{ID: "cut.test", Name: "demo", Capability: "tts", Kind: KindSpeech, Model: "voice", Price: 1, ChannelID: "demo", UseChannelKey: true, BaseURL: "https://other.invalid/v1"}
	if _, err := store.Upsert(rt); err == nil {
		t.Fatal("cross-site import allowed")
	}
	rt.BaseURL = "https://a6api.vip/v1"
	saved, err := store.Upsert(rt)
	if err != nil || !saved.HasKey || saved.APIKey != "" || saved.Enabled {
		t.Fatal("cannot create disabled service")
	}
	put(2, `,"clearKey":true`, 200)
	if _, err := store.Upsert(rt); err == nil {
		t.Fatal("cleared key was imported")
	}
}
