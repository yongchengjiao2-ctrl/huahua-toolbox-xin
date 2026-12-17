package cutgw

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelCatalogProtocols(t *testing.T) {
	e := newEnv(t)
	c := Channel{ID: "media", Directory: "manual", Name: "media", BaseURL: "https://models.invalid/v1"}
	for _, x := range []struct{ id, kind, protocol, cap string }{
		{"movie", "video", "video", "video"}, {"voice", "audio", "speech", "tts"}, {"listen", "audio", "transcriptions", "asr"}, {"script", "text", "json", "copywrite"},
	} {
		m := ChannelModel{ID: x.id, Kind: x.kind, Protocol: x.protocol, Capability: x.cap, BasePrice: 1, Multiplier: 1}
		m.Source = "manual"
		if x.id == "script" {
			m.Ranges = map[string]ParameterRange{"temperature": {0.2, 0.7}, "max_tokens": {1, 100}}
			m.Parameters = map[string]float64{"temperature": 0.5}
		}
		c.Models = append(c.Models, m)
	}
	save := func() {
		t.Helper()
		var got Channel
		if err := json.Unmarshal(e.admin("PUT", "/admin/channels", c, 200), &got); err != nil {
			t.Fatal(err)
		}
		c = got
	}
	save()
	voice, listen := c.Models[1], c.Models[2]
	if voice.Unit != UnitKChars || voice.Inputs[0] != "text" || voice.Output != "audio" || listen.Unit != UnitMinute || listen.Inputs[0] != "audio" || listen.Output != "text" || c.Models[3].Output != "json" || c.Models[3].Ranges["max_tokens"].Max != 100 {
		t.Fatal(c)
	}
	c.Models[3].Parameters["temperature"] = 0.8
	e.admin("PUT", "/admin/channels", c, 400)
	c.Models[3].Parameters["temperature"] = 0.3
	c.Models[3].Ranges["max_tokens"] = ParameterRange{1, 1.5}
	e.admin("PUT", "/admin/channels", c, 400)
	c.Models[3].Ranges["max_tokens"] = ParameterRange{1, 100}
	r := Route{ID: "demo", Name: "demo", BaseURL: c.BaseURL, ChannelID: c.ID, Price: 1, Enabled: true}
	publish := func(model, kind, cap, unit string, want int) {
		t.Helper()
		r.Model = model
		r.Kind = kind
		r.Capability = cap
		r.Unit = unit
		e.admin("PUT", "/admin/routes", r, want)
	}
	publish("movie", KindChat, "copywrite", UnitCall, 400)
	publish("voice", KindTranscription, "asr", UnitMinute, 400)
	publish("listen", KindSpeech, "tts", UnitKChars, 400)
	publish("listen", KindSpeech, "asr", UnitMinute, 400)
	publish("voice", KindSpeech, "tts", UnitMinute, 400)
	publish("voice", KindSpeech, "tts", UnitKChars, 200)
	publish("listen", KindTranscription, "asr", UnitMinute, 200)
	publish("script", KindChat, "copywrite", UnitCall, 200)
	c.Models[3].Disabled = true
	save()
	r.ID = "next"
	publish("script", KindChat, "copywrite", UnitCall, 400)
	c.Models = nil
	save()
	publish("script", KindChat, "copywrite", UnitCall, 400)
	if old, _, err := e.gw.store.Resolve(KindChat, "demo"); err != nil || old.Model != "script" {
		t.Fatal("old route broken")
	}
}

func TestModelCatalogSync(t *testing.T) {
	e := newEnv(t)
	c := Channel{ID: "sync", Name: "sync", BaseURL: a6Base, Directory: "openai"}
	for _, source := range []string{"directory", "manual"} {
		c.Models = append(c.Models, ChannelModel{ModelSpec: ModelSpec{Source: source, Status: "listed"}, ID: source, Kind: "text", Protocol: "chat", Capability: "copywrite", BasePrice: 1, Multiplier: 1})
	}
	e.admin("PUT", "/admin/channels", c, 200)
	r := Route{ID: "existing", Name: "demo", BaseURL: a6Base, ChannelID: c.ID, Kind: KindChat, Capability: "copywrite", Model: "directory", BasePrice: 1, Multiplier: 1, Price: 1, Enabled: true, APIKey: "fixture-only"}
	e.admin("PUT", "/admin/connectors", r, 400)
	syncModels := func(body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		client := http.Client{Transport: catalogTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.Header.Get("Authorization") != "" || req.URL.Path != "/api/pricing" && req.URL.Path != "/v1/models" {
				t.Error("unexpected request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		e.gw.testChannel(w, httptest.NewRequest("POST", "/channels/sync/test", nil), "sync", client)
		if w.Code != want || strings.Contains(w.Body.String(), `"inferenceTested":true`) {
			t.Fatal(w.Body)
		}
	}
	const listed = `{"data":[{"model_name":"directory"}]}`
	syncModels(listed, 200)
	e.admin("PUT", "/admin/connectors", r, 200)
	syncModels(`{"data":[{"model_name":"other"}]}`, 200)
	syncModels(`{"data":[]}`, 502)
	var list struct{ Items []Channel }
	if err := json.Unmarshal(e.admin("GET", "/admin/channels", nil, 200), &list); err != nil {
		t.Fatal(err)
	}
	models := list.Items[0].Models
	if models[0].Status != "missing" || models[1].Status != "manual" {
		t.Fatal(models)
	}
	if _, _, err := e.gw.store.Resolve(KindChat, "existing"); err != nil {
		t.Fatal(err)
	}
	r.ID = "new"
	e.admin("PUT", "/admin/connectors", r, 400)
	e.admin("PUT", "/admin/routes", r, 400)
	r.Enabled = false
	e.admin("PUT", "/admin/routes", r, 200)
	r.Enabled = true
	e.admin("PUT", "/admin/routes", r, 400)
	r.Model = "manual"
	e.admin("PUT", "/admin/routes", r, 200)
	syncModels(listed, 200)
	r.Model = "directory"
	e.admin("PUT", "/admin/routes", r, 200)
}

func TestModelCatalogLegacyPublication(t *testing.T) {
	e := newEnv(t)
	// Before catalogue adoption a channel could be only an account.
	account := Channel{ID: "old", Name: "old", Directory: "openai", BaseURL: a6Base}
	e.admin("PUT", "/admin/channels", account, 200)
	r := Route{ID: "live", ChannelID: account.ID, BaseURL: a6Base, Kind: KindChat, Capability: "title", Name: "title", Model: "retired", Enabled: true, Price: 1, APIKey: "test-fixture"}
	e.admin("PUT", "/admin/routes", r, 200)
	catalog := Channel{ID: "inventory", Name: "models", Directory: "openai", BaseURL: a6Base, Models: []ChannelModel{
		{ID: r.Model, Kind: "text", Protocol: "chat", Capability: "title", BasePrice: 1, Multiplier: 1},
	}}
	e.admin("PUT", "/admin/channels", catalog, 200)
	w := httptest.NewRecorder()
	client := http.Client{Transport: catalogTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"model_name":"other"}]}`))}, nil
	})}
	e.gw.testChannel(w, httptest.NewRequest("POST", "/channels/inventory/test", nil), catalog.ID, client)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	r.ID = "new"
	e.admin("PUT", "/admin/routes", r, 400)
	r.BasePrice, r.Multiplier = 1, 1
	e.admin("PUT", "/admin/connectors", r, 400)
	r.ChannelID = ""
	e.admin("PUT", "/admin/routes", r, 400)
	if old, _, err := e.gw.store.Resolve(KindChat, "live"); err != nil || old.Model != "retired" {
		t.Fatal("existing service changed")
	}
	r.ChannelID = account.ID
	r.Model = "unknown"
	e.admin("PUT", "/admin/routes", r, 200)
}
