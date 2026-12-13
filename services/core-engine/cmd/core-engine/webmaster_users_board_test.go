package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestWebmasterUserBoardShowsVersionFailuresAndRenewal(t *testing.T) {
	dir := t.TempDir()
	webDir := resolveCanonicalWebDir()
	repoRoot := filepath.Clean(filepath.Join(webDir, "..", ".."))
	app, err := BuildApp(AppConfig{
		Mode:      "server",
		DataDir:   dir,
		WebDir:    webDir,
		AdminDir:  filepath.Join(repoRoot, "apps", "webmaster-admin"),
		PublicURL: "https://huahua-board.test",
	})
	if err != nil {
		t.Fatalf("BuildApp: %v", err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()

	adminTok, _ := bootstrapAdminHelper(t, app, srv.URL, "board_admin", "Admin#2026!")
	memberTok, memberID := seedSiteMember(t, app, "board_member", "Member#2026!", "测试用户")

	do := func(method, path, tok string, body any) (int, []byte) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rd = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rd)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	// 一次输错密码，留下失败原因
	do("POST", "/api/v1/auth/login", "", map[string]string{"username": "board_member", "password": "wrong-pass"})
	// 客户端检查更新时上报版本
	if code, _ := do("GET", "/api/v1/site/updates/check?currentVersion=6.9.5&channel=stable", memberTok, nil); code != http.StatusOK {
		t.Fatalf("updates/check status=%d", code)
	}

	if code, _ := do("GET", "/api/v1/webmaster/users/board", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous board status=%d, want 401", code)
	}
	if code, _ := do("GET", "/api/v1/webmaster/users/board", memberTok, nil); code != http.StatusForbidden {
		t.Fatalf("member board status=%d, want 403", code)
	}
	code, raw := do("GET", "/api/v1/webmaster/users/board", adminTok, nil)
	if code != http.StatusOK {
		t.Fatalf("admin board status=%d body=%s", code, raw)
	}
	var res struct {
		Users []userBoardRow `json:"users"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode board: %v", err)
	}
	var row *userBoardRow
	for i := range res.Users {
		if res.Users[i].ID == memberID {
			row = &res.Users[i]
		}
	}
	if row == nil {
		t.Fatalf("member %s missing from board: %s", memberID, raw)
	}
	if row.ClientVersion != "6.9.5" {
		t.Fatalf("clientVersion=%q, want 6.9.5", row.ClientVersion)
	}
	if row.FailCount != 1 || len(row.Failures) != 1 || row.Failures[0].Reason != "密码错误或账号不存在" {
		t.Fatalf("unexpected failures: count=%d %+v", row.FailCount, row.Failures)
	}
	if row.Tier != "trial" || row.RenewAt == nil || !row.RenewAt.Equal(row.CreatedAt.Add(30*24*time.Hour)) || row.DaysLeft < 29 || row.DaysLeft > 31 {
		t.Fatalf("unexpected renewal: tier=%s renewAt=%v daysLeft=%d", row.Tier, row.RenewAt, row.DaysLeft)
	}
	if row.CreatedAt.IsZero() {
		t.Fatalf("createdAt missing")
	}
}

func TestClassifyLoginFailure(t *testing.T) {
	cases := map[string]string{
		"用户名或密码错误": "密码错误或账号不存在",
		"登录失败次数过多，已触发安全限流保护，请稍后再试": "连续输错被临时限制登录",
		"账号已被撤销或令牌已失效":             "账号已被禁用",
		"该账号已在另一台电脑登录，本机已自动退出":     "账号在另一台电脑登录，被挤下线",
		"": "未知原因",
	}
	for in, want := range cases {
		if got := classifyLoginFailure(in); got != want {
			t.Errorf("classifyLoginFailure(%q)=%q, want %q", in, got, want)
		}
	}
}
