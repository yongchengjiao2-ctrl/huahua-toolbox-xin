package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

func TestOC05FilmSettings(t *testing.T) {
	t.Setenv("HUAHUA_CUT_AI_RUNTIME", "dialog")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	const admin, dialog = adminaccess.CutDialog, "/api/v1/cut/dialog"
	mock := canvasA6Transport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		io.WriteString(w, `{"data":[{"id":"gpt-6.2-sol"}]}`)
		return w.Result(), nil
	})
	web, data := resolveCanonicalWebDir(), t.TempDir()
	// 旧数据：没有 film 字段
	stored := filepath.Join(data, "cut-gateway", "dialog.json")
	if err := persistDialogSwitch(stored, dialogSwitch{Enabled: true, Rev: 3}); err != nil {
		t.Fatal(err)
	}
	build := func() *AppComponents {
		app, err := BuildApp(AppConfig{Mode: "server", DataDir: data, AnchorDir: t.TempDir(), WebDir: web, AdminDir: legacyAdminDir(t, web), PublicURL: "https://test.invalid", HTTPClient: &http.Client{Transport: mock}, FirstMonthFreeNoPoints: true})
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	app := build()
	defer func() { app.Shutdown() }()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "film_admin", "Test#2026!")
	alice, _ := seedSiteMember(t, app, "film_user", "Member#2026!", "Example")
	try := func(tok, method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		r.Header.Set("X-Admin-Reason", "configuration")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	call := func(tok, method, path, body string, want int) map[string]any {
		t.Helper()
		code, out := try(tok, method, path, body)
		if code != want {
			t.Fatalf("%s %s %s 得到 %d，应为 %d：%v", method, path, body, code, want, out)
		}
		return out
	}
	names := []string{"enabled", "dedupe", "bilingual", "music", "sfx", "grade"}
	// expect 核对下发的六个开关，只有 off 里的是关
	expect := func(tok string, off ...string) {
		t.Helper()
		film, _ := call(tok, "GET", dialog, "", 200)["film"].(map[string]any)
		comic, _ := film["comic"].(map[string]any)
		if len(film) != 1 || len(comic) != len(names) {
			t.Fatalf("film 字段不对：%v", film)
		}
		for _, name := range names {
			if want := !strings.Contains(strings.Join(off, " "), name); comic[name] != want {
				t.Fatalf("%s 下发为 %v，应为 %v", name, comic[name], want)
			}
		}
	}
	put := func(rev int, off ...string) string {
		comic := map[string]bool{}
		for _, name := range names {
			comic[name] = !strings.Contains(strings.Join(off, " "), name)
		}
		raw, _ := json.Marshal(map[string]any{"rev": rev, "film": map[string]any{"comic": comic}})
		return string(raw)
	}

	call(root, "POST", "/api/v1/portal/admin/yingce/channels/a6", `{"action":"bind","models":["gpt-6.2-sol"],"apiKey":"test-only"}`, 200)
	// 运行模式关着时，谁都拿不到；未登录 401
	call("", "GET", dialog, "", 401)
	if _, ok := call(alice, "GET", dialog, "", 200)["film"]; ok {
		t.Fatal("未开放时仍下发了一键成片设置")
	}
	call(root, "PUT", "/api/v1/cut/admin/runtime-mode", `{"mode":"test","testerIds":["`+call(root, "GET", adminaccess.Self, "", 200)["userId"].(string)+`"],"rev":0}`, 200)
	if _, ok := call(alice, "GET", dialog, "", 200)["film"]; ok {
		t.Fatal("名单外的账号拿到了一键成片设置")
	}
	expect(root) // 旧数据按全开

	// 逐个关掉，再全部打开；每次核对接口和磁盘
	rev := 3
	for _, name := range names {
		call(root, "PUT", admin, put(rev, name), 200)
		rev++
		expect(root, name)
		raw, _ := os.ReadFile(stored)
		if !strings.Contains(string(raw), `"`+name+`":false`) {
			t.Fatalf("%s 没有写到磁盘：%s", name, raw)
		}
	}
	// 权限与参数
	call(alice, "PUT", admin, put(rev), 403)
	call("", "PUT", admin, put(rev), 401)
	for _, bad := range []string{
		`{"rev":9,"film":{"comic":{"enabled":true}}}`, `{"rev":9,"film":{}}`, `{"rev":9,"film":null}`,
		strings.Replace(put(rev), `"enabled"`, `"typo"`, 1), strings.Replace(put(rev), `{"film"`, `{"enabled":true,"film"`, 1),
		`{"film":{"comic":{"enabled":true,"dedupe":true,"bilingual":true,"music":true,"sfx":true,"grade":true}}}`,
	} {
		call(root, "PUT", admin, bad, 400)
	}
	expect(root, "grade")

	// 两个管理员同时保存：一个成功，一个被告知刷新
	var ok, conflict atomic.Int32
	var wg sync.WaitGroup
	for _, name := range []string{"music", "sfx"} {
		wg.Go(func() {
			switch code, out := try(root, "PUT", admin, put(rev, name)); {
			case code == 200:
				ok.Add(1)
			case code == 409 && strings.Contains(out["error"].(string), "刷新"):
				conflict.Add(1)
			}
		})
	}
	wg.Wait()
	rev++
	if ok.Load() != 1 || conflict.Load() != 1 {
		t.Fatalf("同时保存：成功 %d，冲突 %d", ok.Load(), conflict.Load())
	}

	// 改价格、总开关不动一键成片设置，反过来也一样；重启后还在
	call(root, "PUT", admin, put(rev, "enabled", "music"), 200)
	call(root, "PUT", admin, `{"rev":`+itoa(rev+1)+`,"fees":{"comic":{"pointsPerMinute":30},"commerce":{"pointsPerMinute":20}}}`, 200)
	expect(root, "enabled", "music")
	call(root, "PUT", admin, put(rev+2, "sfx"), 200)
	if fees := call(root, "GET", dialog, "", 200)["fees"].(map[string]any); fees["comic"].(map[string]any)["pointsPerMinute"] != 30.0 {
		t.Fatal("保存开关丢了价格")
	}
	app.Shutdown()
	app = build()
	expect(root, "sfx")

	// 名单里的人没了剪辑权限，后台要标出来
	app.CutGateway.BindRuntime(func(string) bool { return false }, nil)
	list := call(root, "GET", "/api/v1/cut/admin/runtime-mode", "", 200)["testers"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["inactive"] != true {
		t.Fatalf("没有标出失去权限的测试会员：%v", list)
	}
}

func itoa(n int) string { raw, _ := json.Marshal(n); return string(raw) }

// 设置文件坏了：按关闭处理，但原文件要留着。
func TestOC05BrokenDialogFileKept(t *testing.T) {
	t.Setenv("HUAHUA_OFFICIAL_API_SERVER", "")
	dir := t.TempDir()
	path := filepath.Join(dir, "cut-gateway", "dialog.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(`{"enabled":true,"rev":5,"fees":{"comic":`), 0o600); err != nil {
		t.Fatal(err)
	}
	newHC28App(t, "server", dir, true)
	if raw, err := os.ReadFile(path + ".bad"); err != nil || !strings.Contains(string(raw), `"rev":5`) {
		t.Fatalf("坏文件没有留下：%v", err)
	}
}
