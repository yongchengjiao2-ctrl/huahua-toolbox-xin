package main

import (
	"bytes"
	"net/http/httptest"
	"testing"
)

func TestPrivateReportAPI(t *testing.T) {
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	ts := httptest.NewServer(app.Handler)
	defer ts.Close()
	alice, uid := seedSiteMember(t, app, "report_a", "TestExample2026!", "same")
	bob, _ := seedSiteMember(t, app, "report_b", "TestExample2026!", "same")
	a := map[string]string{"Authorization": "Bearer " + alice}
	b := map[string]string{"Authorization": "Bearer " + bob, "X-Huahua-Actor-Id": uid, "X-Huahua-User-Id": uid}
	const root = "/api/v1/studio/"
	const title = "AccountPrivateExample"
	for _, path := range []string{"drama-metrics", "drama-registry"} {
		r, raw := doJSONReq(t, ts.URL, "POST", root+path, map[string]any{"title": title, "season": 1, "totalEpisodes": 3, "heat": 100}, a)
		if r.StatusCode != 200 {
			t.Fatalf("create %s: %d %s", path, r.StatusCode, raw)
		}
	}
	for _, path := range []string{"drama-metrics", "drama-registry", "drama-metrics/export.csv", "home-dashboard?reports=1"} {
		for i, h := range []map[string]string{a, b, nil} {
			r, raw := doJSONReq(t, ts.URL, "GET", root+path, nil, h)
			if (i == 2 && r.StatusCode != 401) || (i < 2 && r.StatusCode != 200) || bytes.Contains(raw, []byte(title)) != (i == 0) {
				t.Fatalf("%s principal %d: %d %s", path, i, r.StatusCode, raw)
			}
		}
	}
}
