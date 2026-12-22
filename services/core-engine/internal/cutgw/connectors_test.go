package cutgw

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type connectorRT func(*http.Request) (*http.Response, error)

func (f connectorRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestConnectorMembership(t *testing.T) {
	e := newEnv(t)
	route := Route{ID: "a6.v", Name: "视觉", Model: "upstream-name", Capability: "vision", APIKey: "private-marker", BasePrice: .25, Multiplier: 2, Enabled: true}
	api := "/admin/connectors"
	e.admin("PUT", api, route, 200)
	if bytes.Contains(e.admin("GET", api, nil, 200), []byte(route.APIKey)) {
		t.Fatal("credential exposed")
	}
	b := e.balance()
	e.gw.opt.Client = &http.Client{Transport: connectorRT(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != a6Base+"/chat/completions" || r.Header.Get("Authorization") != "Bearer "+route.APIKey {
			t.Fatal("wrong destination")
		}
		data, _ := io.ReadAll(r.Body)
		if !bytes.Contains(data, []byte(route.Model)) {
			t.Fatal("model substitution")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"[]"}}]}`))}, nil
	})}
	body := `{"model":"a6.v","messages":[{"role":"user","content":[{"type":"text","text":"test"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}]}`
	call := func(price string) int {
		req := httptest.NewRequest("POST", Prefix+"/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer alice")
		req.Header.Set("X-Cut-Expected-Price", price)
		w := httptest.NewRecorder()
		e.gw.ServeHTTP(w, req)
		return w.Code
	}
	if call("200000") != 409 || e.balance() != b {
		t.Fatal("price guard")
	}
	if call("500000") != 200 || e.balance() != b-.5 {
		t.Fatalf("settlement: %v", e.balance())
	}
	e.gw.opt.Client = &http.Client{Transport: connectorRT(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"error":"provider"}`))}, nil
	})}
	if call("500000") != 502 || e.balance() != b-.5 {
		t.Fatal("refund")
	}
	rows := e.admin("GET", api+"/usage", nil, 200)
	if !bytes.Contains(rows, []byte("已退款")) || !bytes.Contains(rows, []byte("已结算")) {
		t.Fatal("usage")
	}
}
