package cutgw

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type catalogTransport func(*http.Request) (*http.Response, error)

func (f catalogTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestChannelCheck(t *testing.T) {
	g := draftGateway(t)
	model := `{"id":"demo","kind":"text","protocol":"json","capability":"agent","basePrice":1,"multiplier":1,"parameters":{},"isDefault":false}`
	raw := strings.Replace(draftJSON, "[]", "["+model+"]", 1)
	if draftRequest(g, "PUT", "/channels", raw).Code != 200 {
		t.Fatal("save")
	}
	var response string
	client := http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/models" && r.Method == "GET" && r.Header.Get("Authorization") == "" && r.Body == nil {
			return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		if r.URL.String() != "https://a6api.vip/api/pricing" || r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Client-Name") != "" || r.Body != nil {
			t.Fatal("unsafe request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	test := func(body, status string) {
		t.Helper()
		response = body
		w := httptest.NewRecorder()
		g.testChannel(w, httptest.NewRequest("POST", "/channels/demo/test", nil), "demo", client)
		if status == "error" {
			if w.Code != 502 {
				t.Fatal(w.Code)
			}
			return
		}
		var result channelCheck
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.OK || !strings.Contains(result.Endpoint, "401") || result.Authenticated || result.InferenceTested || len(result.Models) != 1 || result.Models[0].Status != status {
			t.Fatal(w.Code, w.Body)
		}
	}
	const initial = `{"data":[{"model_name":"demo","quota_type":0,"model_ratio":1,"completion_ratio":2}]}`
	test(initial, "baseline")
	test(initial, "stable")
	test(`{"data":[{"model_name":"demo","quota_type":0}]}`, "unknown")
	test(`{"data":[{"model_name":"other"}]}`, "missing")
	changed := strings.Replace(initial, "ratio\":1", "ratio\":3", 1)
	test(changed, "changed")
	test(changed, "changed")
	test(`{"data":[]}`, "error")
	saved := draftRequest(g, "GET", "/channels", "").Body.String()
	if !strings.Contains(saved, `"status":"changed"`) || !strings.Contains(saved, `"previous":"模型倍率 1`) || !strings.Contains(saved, `"current":"模型倍率 3`) {
		t.Fatal(saved)
	}
	draftRequest(g, "DELETE", "/channels/demo", "")
	if strings.Contains(draftRequest(g, "GET", "/channels", "").Body.String(), "changed") {
		t.Fatal("stale check")
	}
}
