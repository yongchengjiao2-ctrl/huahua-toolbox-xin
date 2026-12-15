package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCutGatewayAuthenticatedDiscovery(t *testing.T) {
	for _, flag := range []string{"", "1"} {
		t.Run("flag="+flag, func(t *testing.T) {
			t.Setenv("HUAHUA_CUT_GATEWAY", flag)
			t.Setenv("HUAHUA_MASTER_KEY", "fixture-only-cut-discovery-master-key")
			app, err := BuildApp(AppConfig{Mode: "server", WebDir: t.TempDir(), DataDir: t.TempDir(), PublicURL: "https://studio.test"})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Shutdown()
			if (app.CutGateway != nil) != (flag == "1") {
				t.Fatal("unexpected mount state")
			}
			token, _ := seedSiteMember(t, app, "cutfixture", "Fixture-Only-9876", "Cut Fixture")
			want := http.StatusNotFound
			if flag == "1" {
				want = http.StatusOK
			}
			for _, suffix := range []string{"/ai/catalog", "/v1/balance", "/v1/models"} {
				req := httptest.NewRequest("GET", "/api/v1/cut"+suffix, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				app.Handler.ServeHTTP(rec, req)
				if rec.Code != want {
					t.Errorf("%s got %d, want %d", suffix, rec.Code, want)
					continue
				}
				if want == http.StatusOK && suffix == "/ai/catalog" {
					var catalog struct {
						Source       string
						Capabilities []json.RawMessage
					}
					if err := json.Unmarshal(rec.Body.Bytes(), &catalog); err != nil || catalog.Source != "cloud" || catalog.Capabilities == nil || len(catalog.Capabilities) != 0 {
						t.Errorf("expected an empty cloud catalog, got %s", rec.Body.String())
					}
				}
			}
		})
	}
}
