package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// HC-03 报告第 4 节第 2 条：本机模式下 hh_role / huahua_canvas_role 谁都能写，不能凭它当站长；
// 能在本机验证的工具箱令牌优先，角色取账号本身。
func TestHC05LocalCanvasActorIgnoresForgedRole(t *testing.T) {
	app, err := BuildApp(AppConfig{Mode: "local", DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	t.Cleanup(app.Shutdown)
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	tokenOf := func(path, body string) (string, string) {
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
			t.Fatalf("%s: no token (status %d)", path, res.StatusCode)
		}
		return out.Token, out.User.ID
	}
	memberTok, memberID := tokenOf("/api/v1/auth/register", `{"username":"hc05_member","password":"Hc05-pass-2026","displayName":"会员"}`)
	adminTok, _ := tokenOf("/api/v1/auth/admin-setup", `{"username":"hc05_boss","password":"Hc05-boss-2026","displayName":"站长"}`)

	mgr := currentYingceSidecar()
	req := func(query string, cookies map[string]string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/yingce-canvas/api/auth/session"+query, nil)
		for k, v := range cookies {
			r.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		return r
	}

	cases := []struct {
		name      string
		r         *http.Request
		wantID    string
		wantAdmin bool
	}{
		{"伪造 Cookie 角色，无令牌", req("", map[string]string{"huahua_canvas_uid": "evil", "huahua_canvas_role": "admin"}), "evil", false},
		{"伪造地址栏角色，无令牌", req("?hh_uid=evil2&hh_role=admin", nil), "evil2", false},
		{"会员令牌 + 伪造角色/身份", req("", map[string]string{"huahua_canvas_token": memberTok, "huahua_canvas_uid": "evil", "huahua_canvas_role": "admin"}), memberID, false},
		{"站长令牌", req("", map[string]string{"huahua_canvas_token": adminTok}), "", true},
	}
	for _, c := range cases {
		uid, _, _, role, isAdmin := mgr.resolveHuahuaActor(c.r)
		if isAdmin != c.wantAdmin || (role == "admin") != c.wantAdmin {
			t.Errorf("%s: isAdmin=%v role=%s, want admin=%v", c.name, isAdmin, role, c.wantAdmin)
		}
		if c.wantID != "" && uid != c.wantID {
			t.Errorf("%s: uid=%s, want %s", c.name, uid, c.wantID)
		}
	}

	// 经反代的站长接口：伪造角色被 core-engine 直接拦下（403），不再到达引擎。
	r := req("", map[string]string{"huahua_canvas_uid": "evil", "huahua_canvas_role": "admin"})
	r.URL.Path = "/yingce-canvas/api/admin/users"
	r.RequestURI = ""
	r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(srv.URL, "http://")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("forged admin reached /admin: status %d", res.StatusCode)
	}
}
