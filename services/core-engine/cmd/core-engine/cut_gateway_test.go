package main

import (
	"net/http/httptest"
	"testing"
)

func TestCutProductionGatewayOptIn(t *testing.T) {
	t.Setenv("HUAHUA_CUT_GATEWAY", "1")
	t.Setenv("HUAHUA_MASTER_KEY", "test-only-key-never-used-outside-fixture")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), PublicURL: "https://studio.test"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if app.CutGateway == nil {
		t.Fatal("missing cut gateway")
	}
	for path, want := range map[string]int{"/api/v1/cut/ai/catalog": 200, "/api/v1/cut/v1/balance": 401, "/api/v1/cut/v1/sfx/jobs/demo": 401, "/api/v1/cut/admin/sfx/reconciliation": 401} {
		rec := httptest.NewRecorder()
		app.Handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != want {
			t.Errorf("%s got %d, want %d", path, rec.Code, want)
		}
	}
}
