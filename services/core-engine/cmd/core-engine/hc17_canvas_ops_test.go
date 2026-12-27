package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHC17ParseCanvasSyncFailures(t *testing.T) {
	list, n, err := parseCanvasSyncFailures([]byte(`{"code":0,"data":{"failed":["gpt-4.1：请选择有效的模型请求协议","坏掉的一行"]}}`))
	if err != nil || n != 2 || list[0] != (canvasSyncFailure{"gpt-4.1", "请选择有效的模型请求协议"}) || list[1] != (canvasSyncFailure{"", "坏掉的一行"}) {
		t.Fatalf("list=%v n=%d err=%v", list, n, err)
	}
	if list, n, err := parseCanvasSyncFailures([]byte(`{"code":0}`)); err != nil || n != 0 || len(list) != 0 {
		t.Fatalf("empty: %v %d %v", list, n, err)
	}
	for _, bad := range []string{``, `<html>`, `{"code":500,"msg":"x"}`} {
		if _, _, err := parseCanvasSyncFailures([]byte(bad)); err == nil {
			t.Errorf("%q 应报错，不能当作同步成功", bad)
		}
	}
}

// 普通会员、伪造站长参数、游客都到不了画布运维接口和引擎内部接口；同步的部分失败要如实显示。
func TestHC17CanvasOpsPermissionsAndPartialSync(t *testing.T) {
	app, err := BuildApp(AppConfig{Mode: "local", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	account := func(path, body string) (string, string) {
		t.Helper()
		res, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct {
			Token string `json:"token"`
			User  struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		if out.Token == "" {
			t.Fatalf("%s: no token (%d)", path, res.StatusCode)
		}
		return out.Token, out.User.ID
	}
	member, memberID := account("/api/v1/auth/register", `{"username":"hc17_member","password":"Hc17-pass-2026","displayName":"会员"}`)
	admin, adminID := account("/api/v1/auth/admin-setup", `{"username":"hc17_boss","password":"Hc17-boss-2026","displayName":"站长"}`)

	// 假引擎：同步接口回「部分失败」，其余请求记数（用来证明被拦的请求没有到达引擎）。
	var reached atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/internal/huahua-sync" && r.Header.Get("X-Huahua-User-ID") == "" {
			_, _ = io.WriteString(w, `{"code":0,"data":{"failed":["gpt-4.1：请选择有效的模型请求协议","flux-1.1-pro：排序 冲突"]}}`)
			return
		}
		reached.Add(1)
		_, _ = io.WriteString(w, `{"code":0,"data":{"role":"`+r.Header.Get("X-Huahua-Role")+`"}}`)
	}))
	defer fake.Close()
	sleeper := exec.Command("sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Skipf("cannot start placeholder process: %v", err)
	}
	defer func() { _ = sleeper.Process.Kill(); _, _ = sleeper.Process.Wait() }()
	mgr := currentYingceSidecar()
	target, _ := url.Parse(fake.URL)
	mgr.mu.Lock()
	mgr.cmd, mgr.targetURL, mgr.proxy = sleeper, target, httputil.NewSingleHostReverseProxy(target)
	mgr.mu.Unlock()
	defer func() {
		mgr.mu.Lock()
		mgr.cmd, mgr.targetURL, mgr.proxy = nil, nil, nil
		mgr.mu.Unlock()
	}()

	do := func(method, path string, cookies, headers map[string]string) (int, string) {
		t.Helper()
		r, _ := http.NewRequest(method, srv.URL+"/yingce-canvas/api"+path, strings.NewReader("{}"))
		for k, v := range cookies {
			r.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	actors := []struct {
		name             string
		query            string
		cookies, headers map[string]string
	}{
		{"游客", "", nil, nil},
		{"会员", "", map[string]string{"huahua_canvas_token": member}, nil},
		{"会员 + 伪造角色 Cookie", "?hh_role=admin", map[string]string{"huahua_canvas_token": member, "huahua_canvas_role": "admin", "huahua_canvas_uid": adminID}, nil},
		{"无令牌冒充站长 ID", "?hh_uid=" + adminID + "&hh_role=admin", nil, nil},
		{"伪造 X-Huahua 头", "", map[string]string{"huahua_canvas_token": member}, map[string]string{"X-Huahua-Role": "admin", "X-Huahua-User-ID": adminID, "X-Huahua-SSO-Secret": "guess"}},
		{"伪造令牌", "?hh_token=forged.admin.token&hh_role=admin", nil, nil},
	}
	for _, a := range actors {
		for _, req := range [][2]string{
			{"GET", "/admin"}, {"GET", "/admin/users"}, {"PATCH", "/admin/settings/features"}, {"GET", "/admin/huahua-sync"}, {"POST", "/admin/huahua-sync"},
			{"POST", "/channels"}, {"GET", "/internal/huahua-status"}, {"POST", "/internal/huahua-sync"},
		} {
			if code, body := do(req[0], req[1]+a.query, a.cookies, a.headers); code != http.StatusForbidden {
				t.Errorf("%s %s %s = %d %s，应为 403", a.name, req[0], req[1], code, body)
			}
		}
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("被拦的请求有 %d 个到达了引擎", n)
	}

	// 冒充站长 ID 时不能得到站长本人的身份；冒充其他账号也不认。
	idOf := func(query string) (string, bool) {
		uid, _, _, _, isAdmin := mgr.resolveHuahuaActor(httptest.NewRequest("GET", "/yingce-canvas/api/auth/session"+query, nil))
		return uid, isAdmin
	}
	if uid, isAdmin := idOf("?hh_uid=" + adminID); uid == adminID || isAdmin {
		t.Fatalf("未验证的 hh_uid 拿到了站长身份：%s %v", uid, isAdmin)
	}
	if code, body := do("GET", "/canvas-projects?hh_uid="+adminID, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("没有有效令牌的站长 ID 应 401：%d %s", code, body)
	}
	// HC-21：普通账号同样要有令牌，否则能读到对方在这台电脑上的画布。
	if uid, _ := idOf("?hh_uid=" + memberID); uid != "" {
		t.Fatalf("未验证的 hh_uid 不应认出身份：%s", uid)
	}

	// 站长：运维接口进引擎并带 admin 角色；内部接口同样不转发。
	boss := map[string]string{"huahua_canvas_token": admin}
	if code, body := do("GET", "/admin/users", boss, nil); code != 200 || !strings.Contains(body, `"role":"admin"`) {
		t.Fatalf("站长 /admin/users: %d %s", code, body)
	}
	if code, _ := do("POST", "/internal/huahua-sync", boss, nil); code != http.StatusForbidden {
		t.Fatalf("站长经反代调内部接口应 403，得到 %d", code)
	}
	code, body := do("POST", "/admin/huahua-sync", boss, nil)
	if code != 200 || !strings.Contains(body, "有 2 个模型没有同步成功") {
		t.Fatalf("手动同步: %d %s", code, body)
	}
	_, body = do("GET", "/admin/huahua-sync", boss, nil)
	var st struct {
		Data struct {
			LastResult      string              `json:"lastResult"`
			LastFailedCount int                 `json:"lastFailedCount"`
			LastFailures    []canvasSyncFailure `json:"lastFailures"`
			LastSuccessAt   string              `json:"lastSuccessAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatal(err)
	}
	if st.Data.LastResult != "partial" || st.Data.LastFailedCount != 2 || len(st.Data.LastFailures) != 2 || st.Data.LastFailures[0].Reason != "请选择有效的模型请求协议" || st.Data.LastSuccessAt != "" {
		t.Fatalf("部分失败的状态不对：%s", body)
	}
}
