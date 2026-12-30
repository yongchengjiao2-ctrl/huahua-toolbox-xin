package main

// HC-07 · 站长后台「花花画布」页接口：模型目录、上下架、默认模型、改价、立即同步与同步状态。

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

type hc07Catalog struct {
	Models []struct {
		ModelKey      string  `json:"modelKey"`
		Capability    string  `json:"capability"`
		Listed        bool    `json:"listed"`
		IsDefault     bool    `json:"isDefault"`
		DefaultPinned bool    `json:"defaultPinned"`
		BasePoints    float64 `json:"basePoints"`
	} `json:"models"`
	DefaultModels map[string]string `json:"defaultModels"`
	ListedCount   int               `json:"listedCount"`
	Sync          map[string]any    `json:"sync"`
}

func TestHC07CanvasAdminModelsAndSync(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	web := resolveCanonicalWebDir()
	app, err := BuildApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: web, AdminDir: legacyAdminDir(t, web), PublicURL: "https://test.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "canvas_root", "Test#2026!")
	member, _ := seedSiteMember(t, app, "canvas_member", "Member#2026!", "Member")

	call := func(token, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("X-Admin-Reason", "maintenance")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s expected %d got %d %s", method, path, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	readCatalog := func(raw string) hc07Catalog {
		t.Helper()
		var c hc07Catalog
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatalf("bad catalog: %v %s", err, raw)
		}
		return c
	}
	const base = "/api/v1/portal/admin/yingce"

	// 权限：未登录 401，普通会员 403
	call("", "GET", base+"/canvas-models", "", 401)
	call(member, "GET", base+"/canvas-models", "", 403)
	call(member, "POST", base+"/canvas-models/listing", `{"modelKey":"gpt-4.1","listed":false}`, 403)
	call(member, "POST", base+"/canvas-sync", "", 403)
	call(member, "GET", base+"/canvas-sync/status", "", 403)

	cat := readCatalog(call(root, "GET", base+"/canvas-models", "", 200))
	if len(cat.Models) == 0 || cat.ListedCount != len(cat.Models) {
		t.Fatalf("all models should start listed: %+v", cat)
	}
	for _, c := range []string{"image", "video", "audio", "text"} {
		if cat.DefaultModels[c] == "" {
			t.Fatalf("missing default for %s: %v", c, cat.DefaultModels)
		}
	}

	// 引擎没在运行：立即同步返回「引擎未启动，下次启动时自动同步」
	raw := call(root, "POST", base+"/canvas-sync", "", 200)
	if !strings.Contains(raw, "引擎未启动，下次启动时自动同步") || !strings.Contains(raw, `"synced":false`) {
		t.Fatalf("unexpected sync reply: %s", raw)
	}
	if st := call(root, "GET", base+"/canvas-sync/status", "", 200); !strings.Contains(st, `"lastResult":"engine_not_running"`) || !strings.Contains(st, `"engineRunning":false`) {
		t.Fatalf("unexpected status: %s", st)
	}

	// 参数校验
	call(root, "POST", base+"/canvas-models/listing", `{"modelKey":"gpt-4.1"}`, 400)
	call(root, "POST", base+"/canvas-models/listing", `{"modelKey":"nope","listed":false}`, 404)
	call(root, "POST", base+"/canvas-models/default", `{"capability":"image","modelKey":"gpt-4.1"}`, 400)
	call(root, "POST", base+"/canvas-models/price", `{"modelKey":"gpt-4.1","basePoints":0}`, 400)
	call(member, "POST", base+"/canvas-models/price", `{"modelKey":"gpt-4.1","basePoints":20}`, 403)
	call(root, "POST", base+"/canvas-models/price", `{"modelKey":"gpt-4.1","basePoints":20,"priceUnit":"per_minute"}`, 400)
	call(root, "POST", base+"/canvas-models/price", `{"modelKey":"gpt-image-1","basePoints":20,"priceUnit":"per_minute"}`, 400)
	call(root, "POST", base+"/canvas-models/price", `{"modelKey":"gpt-4o-mini-tts","basePoints":20,"priceUnit":"per_minute"}`, 200)
	call(root, "GET", base+"/canvas-models/listing", "", 405)

	// 下架、设默认、改价
	cat = readCatalog(call(root, "POST", base+"/canvas-models/listing", `{"modelKey":"flux-1.1-pro","listed":false}`, 200))
	cat = readCatalog(call(root, "POST", base+"/canvas-models/default", `{"capability":"video","modelKey":"kling-v2-master"}`, 200))
	if cat.DefaultModels["video"] != "kling-v2-master" {
		t.Fatalf("default not set: %v", cat.DefaultModels)
	}
	cat = readCatalog(call(root, "POST", base+"/canvas-models/price", `{"modelKey":"kling-v2-master","basePoints":18}`, 200))
	for _, m := range cat.Models {
		if m.ModelKey == "flux-1.1-pro" && m.Listed {
			t.Fatal("flux should be delisted")
		}
		if m.ModelKey == "kling-v2-master" && (m.BasePoints != 18 || !m.IsDefault || !m.DefaultPinned) {
			t.Fatalf("kling wrong: %+v", m)
		}
	}
	if cat.ListedCount != len(cat.Models)-1 {
		t.Fatalf("listedCount wrong: %d of %d", cat.ListedCount, len(cat.Models))
	}

	// 模拟一个正在运行的画布引擎，接住 huahua-sync
	var mu sync.Mutex
	var got []map[string]any
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/internal/huahua-sync" {
			http.NotFound(w, r)
			return
		}
		mgr := currentYingceSidecar()
		if r.Header.Get("X-Huahua-SSO-Secret") != mgr.ssoSecret {
			http.Error(w, "bad secret", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(body, &p)
		mu.Lock()
		got = append(got, p)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer fake.Close()
	mgr := currentYingceSidecar()
	if mgr == nil {
		t.Fatal("sidecar manager not registered")
	}
	sleeper := exec.Command("sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Skipf("cannot start placeholder process: %v", err)
	}
	defer func() { _ = sleeper.Process.Kill(); _, _ = sleeper.Process.Wait() }()
	target, _ := url.Parse(fake.URL)
	mgr.mu.Lock()
	mgr.cmd = sleeper
	mgr.targetURL = target
	mgr.proxy = httputil.NewSingleHostReverseProxy(target)
	mgr.mu.Unlock()
	defer func() {
		mgr.mu.Lock()
		mgr.cmd, mgr.targetURL, mgr.proxy = nil, nil, nil
		mgr.mu.Unlock()
	}()

	raw = call(root, "POST", base+"/canvas-sync", "", 200)
	if !strings.Contains(raw, `"synced":true`) {
		t.Fatalf("manual sync failed: %s", raw)
	}
	mu.Lock()
	if len(got) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 sync, got %d", len(got))
	}
	p := got[0]
	mu.Unlock()
	for _, k := range []string{"channelName", "gatewayBaseUrl", "gatewayApiKey", "models", "defaultModels"} {
		if _, ok := p[k]; !ok {
			t.Fatalf("sync payload missing %s: %v", k, p)
		}
	}
	models, _ := p["models"].([]any)
	defaults := map[string]int{}
	for _, it := range models {
		m := it.(map[string]any)
		if m["modelKey"] == "flux-1.1-pro" {
			t.Fatal("delisted model synced")
		}
		for _, k := range []string{"modelKey", "displayName", "capability", "billingMode", "unitPriceMicrocredits", "inputTokenPriceMicrocredits", "outputTokenPriceMicrocredits", "isDefault"} {
			if _, ok := m[k]; !ok {
				t.Fatalf("model missing %s: %v", k, m)
			}
		}
		if m["isDefault"] == true {
			defaults[m["capability"].(string)]++
			if m["capability"] == "video" && m["modelKey"] != "kling-v2-master" {
				t.Fatalf("wrong video default: %v", m)
			}
		}
	}
	if len(defaults) != 4 || defaults["video"] != 1 || defaults["image"] != 1 {
		t.Fatalf("defaults per capability wrong: %v", defaults)
	}
	if dm, _ := p["defaultModels"].(map[string]any); dm["video"] != "kling-v2-master" {
		t.Fatalf("defaultModels wrong: %v", p["defaultModels"])
	}
	st := call(root, "GET", base+"/canvas-sync/status", "", 200)
	if !strings.Contains(st, `"lastResult":"ok"`) || !strings.Contains(st, `"lastTrigger":"manual"`) || !strings.Contains(st, `"engineRunning":true`) || !strings.Contains(st, `"lastSuccessAt"`) {
		t.Fatalf("status after manual sync: %s", st)
	}

	// 改模型后引擎在运行 → 自动同步一次
	call(root, "POST", base+"/canvas-models/listing", `{"modelKey":"flux-1.1-pro","listed":true}`, 200)
	// 改售价（价格中心接口）后同样自动同步
	call(root, "PUT", base+"/pricing", `{"currencyUnitName":"积分"}`, 200)
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		var last map[string]any
		if n > 0 {
			last = got[n-1]
		}
		mu.Unlock()
		if n >= 3 {
			found := false
			for _, it := range last["models"].([]any) {
				if it.(map[string]any)["modelKey"] == "flux-1.1-pro" {
					found = true
				}
			}
			if !found {
				t.Fatal("relisted model not in auto sync")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("auto sync not triggered, got %d syncs", n)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st := call(root, "GET", base+"/canvas-sync/status", "", 200); !strings.Contains(st, `"lastTrigger":"auto"`) {
		t.Fatalf("status after auto sync: %s", st)
	}

	// 引擎返回错误 → 502 + 记录失败
	fake.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	raw = call(root, "POST", base+"/canvas-sync", "", 502)
	if !strings.Contains(raw, "同步失败") {
		t.Fatalf("expected failure reply: %s", raw)
	}
	if st := call(root, "GET", base+"/canvas-sync/status", "", 200); !strings.Contains(st, `"lastResult":"failed"`) {
		t.Fatalf("status after failure: %s", st)
	}
}
