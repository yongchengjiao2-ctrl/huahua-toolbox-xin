package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
)

func TestAdminResetUserPassword(t *testing.T) {
	dir := t.TempDir()
	app, err := BuildApp(AppConfig{DataDir: dir, Mode: "server"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	call := func(token, method, path, body string) (int, map[string]any, http.Header, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return res.StatusCode, out, res.Header, string(raw)
	}
	mustAdmin := func(name string) (*auth.UserAccount, string) {
		if _, err := app.Auth.EnsureBootstrapAdmin(name, "Root#2026!"); err != nil {
			t.Fatal(err)
		}
		u, tok, err := app.Auth.Login(name, "Root#2026!")
		if err != nil {
			t.Fatal(err)
		}
		return u, tok
	}
	root, rootTok := mustAdmin("pw_root")
	other, _ := mustAdmin("pw_root2")
	user, userTok, _ := app.Auth.Register("pw_user", "OldPass#1", "用户")
	staff, staffTok, _ := app.Auth.Register("pw_staff", "OldPass#1", "岗位")
	body := func(id string) string { return fmt.Sprintf(`{"userId":%q}`, id) }

	for _, c := range []struct {
		token, method, body string
		want                int
	}{
		{"", "POST", body(user.ID), 401},
		{userTok, "POST", body(staff.ID), 403},
		{userTok, "POST", body(user.ID), 403},
		{rootTok, "GET", "", 405},
		{rootTok, "POST", `{`, 400},
		{rootTok, "POST", `{}`, 400},
		{rootTok, "POST", body("usr_missing"), 404},
		{rootTok, "POST", body("pw_user"), 404}, // 只认账号 ID，不认用户名
		{rootTok, "POST", body(root.ID), 403},
		{rootTok, "POST", body(other.ID), 403},
		{rootTok, "POST", body("local-admin"), 403},
		{rootTok, "POST", fmt.Sprintf(`{"userId":%q,"password":"12345"}`, user.ID), 400},
		{rootTok, "POST", fmt.Sprintf(`{"userId":%q,"password":""}`, user.ID), 400},
		{rootTok, "POST", fmt.Sprintf(`{"userId":%q,"password":%q}`, user.ID, strings.Repeat("a", 129)), 400},
	} {
		if code, out, _, raw := call(c.token, c.method, userPasswordPath, c.body); code != c.want || code != 401 && code != 405 && out["error"] == nil {
			t.Fatalf("%s %s: %d want %d %s", c.method, c.body, code, c.want, raw)
		}
	}
	for _, role := range []string{"support", "finance", "ai", "content", "release"} {
		if code, _, _, raw := call(rootTok, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"reassignment"}`, staff.ID, role)); code != 200 {
			t.Fatal(raw)
		}
		if code, _, _, _ := call(staffTok, "POST", userPasswordPath, body(user.ID)); code != 403 {
			t.Fatal(role, code)
		}
	}
	if _, _, err := app.Auth.AuthenticateToken(userTok); err != nil {
		t.Fatal("rejected calls had side effects", err)
	}

	code, out, hdr, raw := call(rootTok, "POST", userPasswordPath, body(user.ID))
	temp, _ := out["password"].(string)
	if code != 200 || out["ok"] != true || len(temp) < 12 || strings.ContainsAny(temp, "0O1lIo") || hdr.Get("Cache-Control") != "no-store" || strings.Contains(raw, "passwordHash") {
		t.Fatal(code, raw)
	}
	if out["user"].(map[string]any)["id"] != user.ID {
		t.Fatal(raw)
	}
	if _, _, err := app.Auth.AuthenticateToken(userTok); err == nil {
		t.Fatal("old session valid")
	}
	login := func(path, field, password string) int {
		code, _, _, _ := call("", "POST", path, fmt.Sprintf(`{%q:"pw_user","password":%q}`, field, password))
		return code
	}
	for path, field := range map[string]string{"/api/v1/portal/auth/login": "account", "/api/v1/auth/login": "username"} {
		if got := login(path, field, "OldPass#1"); got == 200 {
			t.Fatal(path, "old password works")
		}
		if got := login(path, field, temp); got != 200 {
			t.Fatal(path, "temporary password", got)
		}
	}
	const chosen = "Chosen#Pass9"
	code, out, _, raw = call(rootTok, "POST", userPasswordPath, fmt.Sprintf(`{"userId":%q,"password":%q}`, user.ID, chosen))
	if code != 200 || out["password"] != nil || strings.Contains(raw, chosen) || login("/api/v1/auth/login", "username", chosen) != 200 {
		t.Fatal(code, raw)
	}

	// 审计记下谁、对谁、什么时候；任何落盘文件里都没有密码原文。
	_, _, _, raw = call(rootTok, "GET", adminaccess.Audit+"?pageSize=100", "")
	var page struct{ Items []adminaccess.Entry }
	if err := json.Unmarshal([]byte(raw), &page); err != nil {
		t.Fatal(err)
	}
	done, denied := 0, 0
	for _, e := range page.Items {
		if !strings.Contains(e.Action, userPasswordPath) {
			continue
		}
		if e.Status == 200 && e.Actor == root.ID && e.Diff.TargetID == user.ID && !e.At.IsZero() {
			done++
		}
		if e.Status == 403 && e.Actor == staff.ID {
			denied++
		}
	}
	if done != 2 || denied != 5 {
		t.Fatal("audit", done, denied, raw)
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, secret := range []string{temp, chosen} {
			if strings.Contains(string(b), secret) {
				t.Errorf("%s contains the password", p)
			}
		}
		return nil
	})
}

func TestTempPassword(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		p, err := newTempPassword()
		if err != nil || len(p) != tempPasswordLen || strings.Trim(p, tempPasswordChars) != "" || seen[p] {
			t.Fatal(p, err)
		}
		seen[p] = true
	}
}
