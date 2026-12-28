package cut

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudReceipts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/cut/v1/receipts" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error("incorrect receipt request")
		}
		w.Write([]byte(`{"items":[{"billingStatus":"charged","micros":123456,"private":"redacted"},{"billingStatus":"pending"},{"billingStatus":"refunded"},{"billingStatus":"uncharged"}]}`))
	}))
	defer srv.Close()
	h := &AIHub{e: &Engine{cloudFixture: true}, CloudURL: srv.URL, cloudClient: srv.Client()}
	if _, err := h.CloudReceipts(context.Background()); err != ErrNeedLogin {
		t.Fatal(err)
	}
	h.CloudTok = "local-test"
	data, err := h.CloudReceipts(context.Background())
	if err != nil || len(data.Items) != 4 || data.Items[0].Micros != 123456 {
		t.Fatal(data, err)
	}
	b, _ := json.Marshal(data)
	if strings.Contains(string(b), "redacted") {
		t.Fatal("leaked upstream fields")
	}
	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	h.CloudURL = missing.URL
	if _, err := h.CloudReceipts(context.Background()); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatal(err)
	}
}
