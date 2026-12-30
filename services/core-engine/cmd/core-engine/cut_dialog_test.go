package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

func TestCutDialogBoundSite(t *testing.T) {
	t.Setenv("HUAHUA_CUT_AI_RUNTIME", "dialog")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	const fake = "test-key-never-send-to-client"
	const admin = adminaccess.CutDialog
	const dialog = "/api/v1/cut/dialog"
	const input = `{"instruction":"把选中片段音量改到50%","selected":["c1"],"clips":[{"kind":"video","id":"c1","durationUs":5000000}]}`
	var calls atomic.Int32
	var revoke func()
	mock := canvasA6Transport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.URL.Scheme != "https" || r.URL.Host != "api-a6api.asia" || r.Header.Get("Authorization") != "Bearer "+fake {
			t.Error("unexpected credentials or upstream")
			w.WriteHeader(401)
			return w.Result(), nil
		}
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"gpt-6.2-sol"}]}`)
			return w.Result(), nil
		}
		if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" {
			t.Error("unexpected path")
		}
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "音量改到50%") || !strings.Contains(string(raw), `"model":"gpt-6.2-sol"`) || strings.Contains(string(raw), fake) {
			t.Error("unexpected input")
		}
		answer := `{"actions":[{"kind":"volume","clipId":"c1","volume":0.5}]}`
		switch calls.Add(1) {
		case 7:
			revoke()
		case 2:
			answer = `{"actions":[{"kind":"delete","clipId":"c1"}]}`
		case 3:
			answer = `{"reply":"` + fake + `"}`
		case 4:
			answer = `{"reply":"请确认要处理哪一段。"}`
		case 6:
			w.WriteHeader(403)
			io.WriteString(w, `{"error":{"message":"今天还没有打卡，免费令牌暂不可用。`+fake+`"}}`)
			return w.Result(), nil
		case 5:
			w.Header().Set("Location", "https://wrong.invalid/")
			w.WriteHeader(307)
			return w.Result(), nil
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}, "finish_reason": "stop"}}})
		return w.Result(), nil
	})
	web := resolveCanonicalWebDir()
	data := t.TempDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: data, AnchorDir: t.TempDir(), WebDir: web, AdminDir: legacyAdminDir(t, web), PublicURL: "https://test.invalid", HTTPClient: &http.Client{Transport: mock}, FirstMonthFreeNoPoints: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, rid := bootstrapAdminHelper(t, app, srv.URL, "dialog_admin", "Test#2026!")
	alice, uid := seedSiteMember(t, app, "dialog_user", "Member#2026!", "Example")
	call := func(tok, method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		r.Header.Set("X-Admin-Reason", "configuration")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), fake) {
			t.Fatal("credential in response")
		}
		if w.Code != want {
			t.Fatalf("got %d want %d at %s %s: %.160s", w.Code, want, method, path, w.Body.String())
		}
		return w.Body.String()
	}
	call("", "POST", dialog, input, 401)
	call(alice, "PUT", admin, `{"rev":0,"enabled":true}`, 403)
	call(root, "PUT", admin, `{"rev":0,"enabled":true}`, 409)
	call(root, "POST", "/api/v1/portal/admin/yingce/channels/a6", `{"action":"bind","models":["gpt-6.2-sol"],"apiKey":"`+fake+`"}`, 200)
	call(alice, "POST", dialog, input, 503)
	call(root, "PUT", admin, `{"rev":0,"enabled":true}`, 200)
	call(root, "PUT", admin, `{"rev":0,"enabled":false}`, 409)
	const mode = "/api/v1/cut/admin/runtime-mode"
	const users = "/api/v1/cut/admin/runtime-users?q=dialog_user"
	const catalog = "/api/v1/cut/ai/catalog"
	stateJSON := call(root, "GET", mode, "", 200)
	for _, v := range []string{`"managed":true`, `"hardLocked":false`, `"dialogOnly":true`, `"mode":"off"`} {
		if !strings.Contains(stateJSON, v) {
			t.Fatalf("missing initial state %s", v)
		}
	}
	call(alice, "PUT", mode, `{"mode":"live","confirmLive":true,"rev":0}`, 403)
	call(alice, "GET", users, "", 403)
	if !strings.Contains(call(root, "GET", users, "", 200), uid) {
		t.Fatal("active member not found")
	}
	call(alice, "POST", dialog, input, 503)
	call(root, "PUT", mode, `{"mode":"test","testerId":"unknown","rev":0}`, 400)
	call(root, "PUT", mode, `{"mode":"test","testerId":"`+rid+`","rev":0}`, 200)
	if !strings.Contains(call(root, "GET", dialog, "", 200), `"ready":true`) || !strings.Contains(call(alice, "GET", dialog, "", 200), "仅限站长") {
		t.Fatal("wrong initial testing audience")
	}
	call(alice, "POST", dialog, input, 403)
	bob, bid := seedSiteMember(t, app, "dialog_bob", "Member#2026!", "Bob")
	outside, oid := seedSiteMember(t, app, "dialog_outside", "Member#2026!", "Outside")
	call(bob, "GET", mode, "", 403)
	call(root, "PUT", mode, `{"mode":"test","testerIds":[],"rev":1}`, 400)
	call(root, "PUT", mode, `{"mode":"test","testerIds":["`+uid+`","missing"],"rev":1}`, 400)
	call(root, "PUT", mode, `{"mode":"test","testerId":"`+uid+`","testerIds":["`+bid+`"],"rev":1}`, 400)
	call(root, "PUT", mode, `{"mode":"live","testerIds":["`+bid+`"],"confirmLive":true,"rev":1}`, 400)
	call(root, "PUT", mode, `{"mode":"test","testerIds":["`+uid+`","`+bid+`","`+uid+`"],"rev":1}`, 200)
	got := call(root, "GET", mode, "", 200)
	if !strings.Contains(got, `"testerIds":["`+uid+`","`+bid+`"]`) || !strings.Contains(got, "dialog_bob") || strings.Contains(got, oid) {
		t.Fatal("saved list or membership details invalid")
	}
	call(root, "PUT", mode, `{"mode":"test","testerId":"`+uid+`","rev":2}`, 409)
	call(root, "PUT", mode, `{"mode":"test","testerIds":["`+uid+`"],"rev":1}`, 409)
	if !strings.Contains(call(bob, "GET", dialog, "", 200), `"ready":true`) {
		t.Fatal("second tester denied")
	}
	for _, tok := range []string{alice, bob, outside} {
		for _, endpoint := range []string{dialog, catalog} {
			raw := call(tok, "GET", endpoint, "", 200)
			if strings.Contains(raw, uid) || strings.Contains(raw, bid) || strings.Contains(raw, "dialog_bob") || strings.Contains(raw, "testerIds") {
				t.Fatal("private testing audience in public response")
			}
		}
	}
	call(outside, "POST", dialog, input, 403)
	call(root, "PUT", mode, `{"mode":"test","testerIds":["`+uid+`"],"rev":2}`, 200)
	call(bob, "POST", dialog, input, 403)
	if !strings.Contains(call(bob, "GET", dialog, "", 200), "仅限站长") {
		t.Fatal("revoked tester still authorized")
	}
	if !strings.Contains(call(root, "GET", dialog, "", 200), `"ready":true`) || !strings.Contains(call(alice, "GET", dialog, "", 200), `"ready":true`) {
		t.Fatal("tester or administrator missing")
	}
	c := call(alice, "GET", catalog, "", 200)
	if !strings.Contains(c, `"testAccess":true`) || strings.Contains(c, uid) || strings.Contains(c, rid) || !strings.Contains(c, `"billingLocked":true`) {
		t.Fatal("invalid public catalog")
	}
	call(root, "PUT", mode, `{"mode":"live","rev":3}`, 400)
	call(root, "PUT", mode, `{"mode":"live","confirmLive":true,"rev":1}`, 409)
	call(root, "PUT", mode, `{"mode":"live","confirmLive":true,"rev":3}`, 200)
	if app.CutGateway.TaskBillingEnabled() {
		t.Fatal("old paid task path enabled")
	}
	if _, ok := app.CutGateway.RuntimeFor(uid); ok {
		t.Fatal("old paid runtime access")
	}
	if !strings.Contains(call(alice, "GET", dialog, "", 200), `"ready":true`) {
		t.Fatal("no dialog")
	}
	raw, _ := os.ReadFile(filepath.Join(data, "cut-gateway", "dialog.json"))
	if !strings.Contains(string(raw), `"enabled":true`) {
		t.Fatal("switch not durable")
	}
	state, _, _, _ := app.Membership.GetState(uid)
	balance := state.TotalAvailableMicros()
	call(alice, "POST", dialog, strings.Replace(input, `"c1"`, `"unknown"`, 1), 400)
	call(alice, "POST", dialog, strings.Replace(input, `{"instruction"`, `{"model":"another","instruction"`, 1), 400)
	if !strings.Contains(call(alice, "POST", dialog, input, 200), `"volume":0.5`) {
		t.Fatal("no volume edit")
	}
	call(alice, "POST", dialog, input, 422)
	call(alice, "POST", dialog, input, 502)
	if !strings.Contains(call(alice, "POST", dialog, input, 200), "请确认") {
		t.Fatal("no clarification")
	}
	call(alice, "POST", dialog, input, 502)
	if !strings.Contains(call(alice, "POST", dialog, input, 502), "打卡") {
		t.Fatal("missing check-in guidance")
	}
	revoke = func() { call(root, "PUT", mode, `{"mode":"off","rev":4}`, 200) }
	call(alice, "POST", dialog, input, 409)
	call(alice, "POST", dialog, input, 503)
	const ratesBody = `{"rev":1,"fees":{"comic":{"pointsPerMinute":30},"commerce":{"pointsPerMinute":20}}}`
	call(alice, "PUT", admin, ratesBody, 403)
	call(root, "PUT", admin, strings.Replace(ratesBody, `"pointsPerMinute":30`, `"minimum":5`, 1), 400)
	call(root, "PUT", admin, strings.Replace(ratesBody, `"pointsPerMinute":30`, `"pointsPerMinute":-1`, 1), 400)
	call(root, "PUT", admin, strings.Replace(ratesBody, `"rev":1`, `"rev":1,"enabled":false`, 1), 400)
	if res := call(root, "PUT", admin, ratesBody, 200); !strings.Contains(res, `"enabled":true`) || !strings.Contains(res, `"pointsPerMinute":20`) {
		t.Fatal("fees changed switch")
	}
	call(root, "PUT", admin, ratesBody, 409)
	if res := call(alice, "GET", dialog, "", 200); strings.Contains(res, `"pointsPerMinute":20`) || strings.Contains(res, "gpt-6.2-sol") {
		t.Fatal("disabled account saw private dialog configuration")
	}
	if res := call(root, "PUT", admin, `{"rev":2,"enabled":false}`, 200); !strings.Contains(res, `"pointsPerMinute":30`) {
		t.Fatal("switch discarded prices")
	}
	stored, err := os.ReadFile(filepath.Join(data, "cut-gateway", "dialog.json"))
	if err != nil || !strings.Contains(string(stored), `"pointsPerMinute":20`) {
		t.Fatal("rates not durable")
	}
	call(alice, "POST", dialog, input, 503)
	state, _, _, _ = app.Membership.GetState(uid)
	if calls.Load() != 7 || balance != state.TotalAvailableMicros() || !app.CutGateway.MCPOnly() {
		t.Fatal("unexpected charges, requests or legacy gateway")
	}
}
