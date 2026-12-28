//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/soundgw"
	"huahua-toolbox/core-engine/internal/soundgw/soundmock"
)

// 正式服务端 + 真的剪辑引擎，只有供应商是模拟的：管理员测试模式下走完设计、拆分、一类静音、余额不足。
func TestSoundDesignWithCutEngine(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("没有 ffmpeg")
	}
	t.Setenv("HUAHUA_MASTER_KEY", strings.Repeat("x", 32))
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	vendor := soundmock.NewProvider(soundmock.Faults{GenerateMs: 200, SplitMs: 200, Generate: "ok", Split: "ok"})
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir(), soundPipeline: func(o *soundgw.ServiceOptions) {
		o.OpenJobs = func(d soundgw.PipelineDeps) (soundgw.Jobs, error) {
			return soundgw.NewJobs(soundgw.Options{Dir: d.Dir, Key: d.Key, Provider: vendor, Ledger: d.Ledger, Cost: d.Cost})
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	cloud := httptest.NewServer(app.Handler)
	defer cloud.Close()
	if _, err = app.Auth.EnsureBootstrapAdmin("sound_root", "Test#2026!"); err != nil {
		t.Fatal(err)
	}
	_, root, _ := app.Auth.Login("sound_root", "Test#2026!")
	user, member, _ := app.Auth.Register("sound_member", "Test#2026!", "")
	_, outsider, _ := app.Auth.Register("sound_other", "Test#2026!", "")
	app.Membership.SetFirstMonthFreeNoPoints(false)
	if _, err = app.Membership.AdminGrantUserCredits(user.ID, 20, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	balance := func() int64 { return app.Membership.EnsureUserAccount(user.ID, "").TotalAvailableMicros() }

	type object = map[string]any
	kinds := object{}
	for _, k := range soundgw.Kinds {
		kinds[string(k)] = object{"open": true, "micros": 300000}
	}
	b, _ := json.Marshal(object{"version": "0", "mode": "test", "testerIds": []string{user.ID}, "model": "fixture-model", "apiKey": "fixture-api-key-0001",
		"storage": object{"bucket": "fixture-bucket", "accessKey": "fixture-key-2", "secretKey": "fixture-key-3"}, "baseMicros": 500000, "splitMicros": 200000, "splitOpen": true, "kinds": kinds})
	r, _ := http.NewRequest("PUT", cloud.URL+soundgw.AdminPrefix+"config", bytes.NewReader(b))
	r.Header.Set("Authorization", "Bearer "+root)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Admin-Reason", "configuration")
	if resp, err := http.DefaultClient.Do(r); err != nil || resp.StatusCode != 200 {
		t.Fatal(err, resp)
	}

	// 剪辑引擎：界面页面里取口令，登录走工具箱的交接文件
	dir, ui := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(ui, "index.html"), []byte("<head></head>"), 0o644)
	e, err := cut.NewEngine(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewServer(cut.NewServer(e, "local", ui).Handler())
	defer local.Close()
	key := ""
	var seen strings.Builder
	call := func(method, path string, in any, want int) object {
		t.Helper()
		b, _ := json.Marshal(in)
		r, _ := http.NewRequest(method, local.URL+path, bytes.NewReader(b))
		r.Header.Set("X-Cut-Token", "local")
		r.Header.Set("X-Cut-UI-Key", key)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s：%d，应为 %d：%s", method, path, resp.StatusCode, want, buf.String())
		}
		if strings.HasPrefix(path, "/api/") {
			seen.Write(buf.Bytes())
		} else {
			_, rest, _ := strings.Cut(buf.String(), `cut-ui-key" content="`)
			key, _, _ = strings.Cut(rest, `"`)
		}
		var v object
		_ = json.Unmarshal(buf.Bytes(), &v)
		return v
	}
	login := func(token string) {
		b, _ := json.Marshal(object{"mode": "remote", "url": cloud.URL, "token": token, "user": object{"username": "x"}})
		if err := os.WriteFile(filepath.Join(dir, "toolbox-session.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const api = "/api/cut/sound/"
	login(outsider)
	if c := call("GET", api+"config", nil, 200); c["loggedIn"] != true || c["open"] != false || c["reason"] == "" {
		t.Fatal("不是测试账号也开放了", c)
	}
	login(member)
	if c := call("GET", api+"config", nil, 200); c["open"] != true || c["mode"] != "test" || int64(c["balanceMicros"].(float64)) != balance() {
		t.Fatal(c)
	}

	clip := filepath.Join(t.TempDir(), "a.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=25:d=5", "-f", "lavfi", "-i", "sine=f=300:r=48000:d=5", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", clip).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	start := func(action, request string, want ...string) (object, object) {
		t.Helper()
		p := call("POST", "/api/cut/projects", object{"name": "联调", "ratio": "16:9"}, 200)
		id := p["id"].(string)
		m := call("POST", "/api/cut/projects/"+id+"/media", object{"paths": []string{clip}}, 200)["imported"].([]any)[0].(object)
		p = call("POST", "/api/cut/projects/"+id+"/ops", object{"ops": []object{{"type": "add_clip", "args": object{"mediaId": m["id"]}}}}, 200)
		c := p["results"].([]any)[0].(object)["clipIds"].([]any)[0]
		rev := p["project"].(object)["rev"]
		q := call("POST", api+"quote", object{"projectId": id, "rev": rev, "action": action, "scope": "clip", "clipId": c, "kinds": want}, 200)
		return q, object{"projectId": id, "rev": rev, "quoteId": q["quoteId"], "requestId": request, "original": "keep"}
	}
	finish := func(j object) object {
		t.Helper()
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			j = call("GET", api+"jobs/"+j["jobId"].(string), nil, 200)
			if s := j["step"]; s == "done" || s == "partial" || s == "failed" || s == "needsPlace" {
				return j
			}
		}
		t.Fatal("等不到结果", j)
		return nil
	}
	tracks := func(id any) (out []string) {
		p := call("GET", fmt.Sprintf("/api/cut/projects/%v", id), nil, 200)["project"].(object)
		for _, x := range p["tracks"].([]any) {
			if k, _ := x.(object)["soundKind"].(string); k != "" {
				out = append(out, k)
			}
		}
		return out
	}

	q, body := start("design", "r1", "fx", "voice")
	call("POST", api+"jobs", body, 403) // 只有本机令牌、没有界面口令
	before := balance()
	call("GET", "/", nil, 200)
	j := finish(call("POST", api+"jobs", body, 200))
	if n := int64(q["payableMicros"].(float64)); j["step"] != "done" || fmt.Sprint(tracks(body["projectId"])) != "[full fx voice]" || q["tracks"] != 3.0 || before-balance() != n || int64(j["chargedMicros"].(float64)) != n {
		t.Fatal("设计", j, before-balance())
	}
	_, body = start("split", "r2", "music", "voice")
	if j = finish(call("POST", api+"jobs", body, 200)); j["step"] != "done" || fmt.Sprint(tracks(body["projectId"])) != "[music voice]" {
		t.Fatal("拆分", j)
	}
	f := vendor.Faults()
	f.Silent = []soundgw.Kind{soundgw.Voice}
	if err := vendor.Set(f); err != nil {
		t.Fatal(err)
	}
	before = balance()
	q, body = start("design", "r3", "fx", "voice")
	if j = finish(call("POST", api+"jobs", body, 200)); j["step"] != "done" || fmt.Sprint(j["empty"]) != "[voice]" || fmt.Sprint(tracks(body["projectId"])) != "[full fx]" || before-balance() != int64(j["chargedMicros"].(float64)) || before-balance() >= int64(q["payableMicros"].(float64)) {
		t.Fatal("一类静音", j, before-balance())
	}
	// 余额不足：不扣，不生成，不改工程
	before = balance()
	gen, sep := vendor.Calls()
	if before >= 10_000_000 {
		t.Fatal("余额还够，用例要改", before)
	}
	_, body = start("design", "r4", "fx", "foley", "music", "voice", "ambience")
	j = finish(call("POST", api+"jobs", body, 200))
	g2, s2 := vendor.Calls()
	if why := j["error"].(object); j["step"] != "failed" || why["code"] != "insufficient" || balance() != before || g2 != gen || s2 != sep || len(tracks(body["projectId"])) != 0 {
		t.Fatal("余额不足", j)
	}
	for _, bad := range []string{"fixture-", member, key, "costYuan", "needsReview"} {
		if strings.Contains(seen.String(), bad) {
			t.Error("本机接口里有不该有的内容")
		}
	}
}
