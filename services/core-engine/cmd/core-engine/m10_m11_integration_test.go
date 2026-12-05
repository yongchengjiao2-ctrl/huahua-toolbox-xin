package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestM10M11LocalModeIntegrationAndAssets(t *testing.T) {
	webDir := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{
		Mode:    "local",
		DataDir: t.TempDir(),
		WebDir:  webDir,
	})
	if err != nil {
		t.Fatalf("BuildApp(local): %v", err)
	}
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	// 1. Static assets check: M10 included, M12 deferred assets MUST NOT be referenced in index.html
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	indexRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status=%d, want 200", resp.StatusCode)
	}
	indexHTML := string(indexRaw)
	for _, mustHave := range []string{"/m10_overseas.css", "/m10_overseas.js"} {
		if !strings.Contains(indexHTML, mustHave) {
			t.Fatalf("index.html missing required M10 reference %q", mustHave)
		}
	}
	for _, mustNotHave := range []string{"m12_boot_cat.js", "m12_studio_ui.css"} {
		if strings.Contains(indexHTML, mustNotHave) {
			t.Fatalf("index.html MUST NOT include deferred M12 asset %q", mustNotHave)
		}
	}

	for _, assetPath := range []string{"/m10_overseas.js", "/m10_overseas.css"} {
		r, err := http.Get(srv.URL + assetPath)
		if err != nil {
			t.Fatalf("GET %s: %v", assetPath, err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", assetPath, r.StatusCode)
		}
	}

	// 2. /api/v1/catalog/tools returns 45 tools including overseas-drama-ranking and skill-hub
	rCat, err := http.Get(srv.URL + "/api/v1/catalog/tools")
	if err != nil {
		t.Fatalf("GET /api/v1/catalog/tools: %v", err)
	}
	var catBody struct {
		Tools []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Group string `json:"group"`
		} `json:"tools"`
	}
	_ = json.NewDecoder(rCat.Body).Decode(&catBody)
	_ = rCat.Body.Close()
	if rCat.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/catalog/tools status=%d, want 200", rCat.StatusCode)
	}
	if len(catBody.Tools) != 45 {
		t.Fatalf("expected 45 tools, got %d", len(catBody.Tools))
	}
	foundOverseas := false
	foundSkillHub := false
	for _, tool := range catBody.Tools {
		if tool.ID == "overseas-drama-ranking" {
			foundOverseas = true
		}
		if tool.ID == "skill-hub" {
			foundSkillHub = true
		}
	}
	if !foundOverseas {
		t.Fatalf("expected overseas-drama-ranking in /api/v1/catalog/tools")
	}
	if !foundSkillHub {
		t.Fatalf("expected skill-hub in /api/v1/catalog/tools")
	}

	// 3. M10 /api/v1/overseas-ranking/analytics returns 200 with 4D analytics
	rAna, err := http.Get(srv.URL + "/api/v1/overseas-ranking/analytics")
	if err != nil {
		t.Fatalf("GET /api/v1/overseas-ranking/analytics: %v", err)
	}
	var anaMap map[string]any
	_ = json.NewDecoder(rAna.Body).Decode(&anaMap)
	_ = rAna.Body.Close()
	if rAna.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/overseas-ranking/analytics status=%d, want 200", rAna.StatusCode)
	}
	for _, key := range []string{"summary", "byPlatform", "byTheme", "episodeBuckets", "durationBuckets", "totalDurationBuckets", "platformThemeMatrix", "insights", "filterOptions"} {
		if _, ok := anaMap[key]; !ok {
			t.Fatalf("analytics response missing key %q", key)
		}
	}
	summary, _ := anaMap["summary"].(map[string]any)
	if totalShows, _ := summary["totalShows"].(float64); totalShows < 20 {
		t.Fatalf("expected >= 20 seeded shows in analytics.summary.totalShows, got %v", summary["totalShows"])
	}

	// 4. M10 sortBy alignment: both "heatScore" and "heat" sort identically by HeatScore descending
	fetchHeatFirst := func(sortBy string) float64 {
		r, err := http.Get(srv.URL + "/api/v1/overseas-ranking/items?sortBy=" + sortBy + "&sortDir=desc")
		if err != nil {
			t.Fatalf("GET items?sortBy=%s: %v", sortBy, err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET items?sortBy=%s status=%d", sortBy, r.StatusCode)
		}
		var payload struct {
			Items []struct {
				HeatScore float64 `json:"heatScore"`
			} `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode items: %v", err)
		}
		if len(payload.Items) < 2 {
			t.Fatalf("expected at least 2 items for sortBy=%s", sortBy)
		}
		if payload.Items[0].HeatScore < payload.Items[1].HeatScore {
			t.Fatalf("sortBy=%s desc violated: first=%v < second=%v", sortBy, payload.Items[0].HeatScore, payload.Items[1].HeatScore)
		}
		return payload.Items[0].HeatScore
	}
	h1 := fetchHeatFirst("heatScore")
	h2 := fetchHeatFirst("heat")
	if h1 != h2 {
		t.Fatalf("sortBy=heatScore (%v) and sortBy=heat (%v) diverged", h1, h2)
	}

	// 5. M10B form upsert compatibility: string viewsEst ("32.5M" and "") MUST succeed
	for _, tc := range []struct {
		title    string
		viewsEst string
		want     int64
	}{
		{title: "契约测试剧A", viewsEst: "32.5M", want: 32500000},
		{title: "契约测试剧B", viewsEst: "", want: 0},
	} {
		body, _ := json.Marshal(map[string]any{
			"title":          tc.title,
			"platform":       "ReelShort",
			"theme":          "狼人 Werewolf",
			"region":         "US",
			"language":       "English",
			"rank":           15,
			"heatScore":      91.2,
			"viewsEst":       tc.viewsEst,
			"episodes":       72,
			"paywallEpisode": 10,
			"avgEpisodeSec":  85,
			"subThemes":      []string{"先婚后爱"},
		})
		rUp, err := http.Post(srv.URL+"/api/v1/overseas-ranking/items", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("POST items (%s): %v", tc.title, err)
		}
		rawUp, _ := io.ReadAll(rUp.Body)
		_ = rUp.Body.Close()
		if rUp.StatusCode != http.StatusOK {
			t.Fatalf("POST items (%s) status=%d body=%s", tc.title, rUp.StatusCode, string(rawUp))
		}
		var upRes struct {
			Item struct {
				ViewsEst int64 `json:"viewsEst"`
			} `json:"item"`
		}
		_ = json.Unmarshal(rawUp, &upRes)
		if upRes.Item.ViewsEst != tc.want {
			t.Fatalf("POST items (%s) viewsEst=%d, want %d", tc.title, upRes.Item.ViewsEst, tc.want)
		}
	}

	// 6. M11 /portal returns 200 portal page, /portal/admin returns 401 unauthenticated, /wechat/qr returns <svg
	rPortal, err := http.Get(srv.URL + "/portal")
	if err != nil {
		t.Fatalf("GET /portal: %v", err)
	}
	portalRaw, _ := io.ReadAll(rPortal.Body)
	_ = rPortal.Body.Close()
	if rPortal.StatusCode != http.StatusOK {
		t.Fatalf("GET /portal status=%d, want 200", rPortal.StatusCode)
	}
	if !strings.Contains(string(portalRaw), "/api/v1/portal/auth/wechat/qr") {
		t.Fatalf("GET /portal did not render usportal storefront HTML (possibly shadowed by static index.html)")
	}

	rAdmin, err := http.Get(srv.URL + "/portal/admin")
	if err != nil {
		t.Fatalf("GET /portal/admin: %v", err)
	}
	_ = rAdmin.Body.Close()
	if rAdmin.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /portal/admin without login status=%d, want 401", rAdmin.StatusCode)
	}

	rQR, err := http.Post(srv.URL+"/api/v1/portal/auth/wechat/qr", "application/json", strings.NewReader(`{"clientChannel":"web"}`))
	if err != nil {
		t.Fatalf("POST /api/v1/portal/auth/wechat/qr: %v", err)
	}
	var qrResp map[string]any
	_ = json.NewDecoder(rQR.Body).Decode(&qrResp)
	_ = rQR.Body.Close()
	if rQR.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/portal/auth/wechat/qr status=%d, want 200", rQR.StatusCode)
	}
	qrSvg, _ := qrResp["qrSvg"].(string)
	if !strings.Contains(qrSvg, "<svg") {
		t.Fatalf("expected qrSvg to contain <svg, got %q", qrSvg)
	}
}

func TestM10M11ServerModeAuthAndPortalEndToEnd(t *testing.T) {
	t.Setenv("HUAHUA_SMS_DEV_ECHO", "true")
	webDir := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   t.TempDir(),
		WebDir:    webDir,
		PublicURL: "https://us-test.huahua.example",
	})
	if err != nil {
		t.Fatalf("BuildApp(server): %v", err)
	}
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	doReq := func(method, path, token string, body any) (*http.Response, []byte) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, raw
	}

	// 1. Server mode MUST enforce JWT on M10 routes
	for _, protectedPath := range []string{
		"/api/v1/overseas-ranking/analytics",
		"/api/v1/overseas-ranking/items",
	} {
		r, _ := doReq(http.MethodGet, protectedPath, "", nil)
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET %s in server mode status=%d, want 401", protectedPath, r.StatusCode)
		}
	}

	// 2. Public M11 portal routes MUST NOT be blocked by outer authGuardMiddleware in server mode
	rPortal, portalBody := doReq(http.MethodGet, "/portal", "", nil)
	if rPortal.StatusCode != http.StatusOK || !strings.Contains(string(portalBody), "huahua_portal_token") {
		t.Fatalf("GET /portal in server mode failed: status=%d", rPortal.StatusCode)
	}
	rSite, _ := doReq(http.MethodGet, "/api/v1/portal/site-info", "", nil)
	if rSite.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/portal/site-info in server mode status=%d, want 200", rSite.StatusCode)
	}
	rCat, _ := doReq(http.MethodGet, "/api/v1/portal/pay/catalog", "", nil)
	if rCat.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/portal/pay/catalog in server mode status=%d, want 200", rCat.StatusCode)
	}
	rQR, qrRaw := doReq(http.MethodPost, "/api/v1/portal/auth/wechat/qr", "", map[string]any{"clientChannel": "desktop_app"})
	var qrParsed struct {
		QRSVG string `json:"qrSvg"`
	}
	_ = json.Unmarshal(qrRaw, &qrParsed)
	if rQR.StatusCode != http.StatusOK || !strings.Contains(qrParsed.QRSVG, "<svg") {
		t.Fatalf("POST /api/v1/portal/auth/wechat/qr in server mode failed: status=%d qrSvg=%q", rQR.StatusCode, qrParsed.QRSVG)
	}

	// 3. Protected M11 admin/account endpoints MUST enforce strict JWT & role check
	for _, p := range []string{"/portal/admin", "/api/v1/portal/admin/overview", "/api/v1/portal/auth/me"} {
		r, _ := doReq(http.MethodGet, p, "", nil)
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET %s status=%d, want 401", p, r.StatusCode)
		}
	}

	// 4. Bootstrap admin & register member via core auth, verify role boundary on /portal/admin and access to M10
	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "m11_srv_admin", "Admin#2026!")
	memberTok, _ := registerHelper(t, srv.URL, "m11_srv_member", "Member#2026!", "美服成员")

	rMemAdminPage, _ := doReq(http.MethodGet, "/portal/admin", memberTok, nil)
	if rMemAdminPage.StatusCode != http.StatusForbidden {
		t.Fatalf("member GET /portal/admin status=%d, want 403", rMemAdminPage.StatusCode)
	}
	rMemAdminAPI, _ := doReq(http.MethodGet, "/api/v1/portal/admin/overview", memberTok, nil)
	if rMemAdminAPI.StatusCode != http.StatusForbidden {
		t.Fatalf("member GET /api/v1/portal/admin/overview status=%d, want 403", rMemAdminAPI.StatusCode)
	}
	rAdmPage, _ := doReq(http.MethodGet, "/portal/admin", adminTok, nil)
	if rAdmPage.StatusCode != http.StatusOK {
		t.Fatalf("admin GET /portal/admin status=%d, want 200", rAdmPage.StatusCode)
	}
	rAdmAPI, _ := doReq(http.MethodGet, "/api/v1/portal/admin/overview", adminTok, nil)
	if rAdmAPI.StatusCode != http.StatusOK {
		t.Fatalf("admin GET /api/v1/portal/admin/overview status=%d, want 200", rAdmAPI.StatusCode)
	}

	// Authenticated member accessing M10 analytics & 44-tool catalog succeeds
	rM10Auth, _ := doReq(http.MethodGet, "/api/v1/overseas-ranking/analytics", memberTok, nil)
	if rM10Auth.StatusCode != http.StatusOK {
		t.Fatalf("member GET /api/v1/overseas-ranking/analytics status=%d, want 200", rM10Auth.StatusCode)
	}

	// 5. Portal free registration (SMS -> register) issues core-compatible JWT usable across core-engine APIs
	rSMS, smsRaw := doReq(http.MethodPost, "/api/v1/portal/sms/send", "", map[string]any{
		"phone": "13800138999",
		"scene": "register",
	})
	if rSMS.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/portal/sms/send status=%d body=%s", rSMS.StatusCode, string(smsRaw))
	}
	var smsRes struct {
		DevCode string `json:"devCode"`
	}
	_ = json.Unmarshal(smsRaw, &smsRes)
	if smsRes.DevCode == "" {
		t.Fatalf("expected devCode with HUAHUA_SMS_DEV_ECHO=true, got %s", string(smsRaw))
	}

	rReg, regRaw := doReq(http.MethodPost, "/api/v1/portal/auth/register", "", map[string]any{
		"username":    "portal_creator",
		"password":    "Creator#2026!",
		"phone":       "13800138999",
		"smsCode":     smsRes.DevCode,
		"displayName": "美服门户创作者",
	})
	if rReg.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/portal/auth/register status=%d body=%s", rReg.StatusCode, string(regRaw))
	}
	var regRes struct {
		AccessToken string `json:"accessToken"`
	}
	_ = json.Unmarshal(regRaw, &regRes)
	if regRes.AccessToken == "" {
		t.Fatalf("expected accessToken from portal register, got %s", string(regRaw))
	}

	// Token issued by portal works seamlessly on both /api/v1/portal/auth/me AND /api/v1/overseas-ranking/analytics
	rMe, _ := doReq(http.MethodGet, "/api/v1/portal/auth/me", regRes.AccessToken, nil)
	if rMe.StatusCode != http.StatusOK {
		t.Fatalf("portal token GET /api/v1/portal/auth/me status=%d, want 200", rMe.StatusCode)
	}
	rCrossM10, _ := doReq(http.MethodGet, "/api/v1/overseas-ranking/analytics", regRes.AccessToken, nil)
	if rCrossM10.StatusCode != http.StatusOK {
		t.Fatalf("portal token GET /api/v1/overseas-ranking/analytics status=%d, want 200", rCrossM10.StatusCode)
	}
}
