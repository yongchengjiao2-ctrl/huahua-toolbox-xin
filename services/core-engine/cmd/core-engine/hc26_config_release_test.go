package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

// 本机模式打开站长后台首页时，会按功能查发布对比（featureId）。没有剪辑网关也要正常返回，不能 panic。
func TestHC26ConfigReleaseCompareInLocalMode(t *testing.T) {
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	app, err := BuildApp(AppConfig{Mode: "local", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	admin, _ := bootstrapAdminHelper(t, app, srv.URL, "hc26_boss", "Hc26-boss-2026")

	r := httptest.NewRequest("GET", adminaccess.ConfigRelease+"?featureId=cut.agent", nil)
	r.Header.Set("Authorization", "Bearer "+admin)
	w := httptest.NewRecorder()
	app.Handler.ServeHTTP(w, r)
	var out struct {
		DraftChanged bool   `json:"draftChanged"`
		DraftError   string `json:"draftError"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("HTTP %d %.200s", w.Code, w.Body.String())
	}
	if out.DraftChanged || out.DraftError != "" {
		t.Fatalf("没有流程配置时不该报改动或错误：%+v", out)
	}
}
