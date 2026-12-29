package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"

	"net/http"
	"net/http/httptest"
	"path/filepath"

	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"

	"huahua-toolbox/core-engine/internal/pricing"
)

func TestR17PublishedSound(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	base := httptest.NewServer(app.Handler)
	defer base.Close()
	root, uid := bootstrapAdminHelper(t, app, base.URL, "quote_root", "Test#2026!")

	wallet := app.Membership
	wallet.SetFirstMonthFreeNoPoints(false)
	if _, err = wallet.AdminGrantUserCredits(uid, 50, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	stub := &hh27Transport{}
	gateway := cutgw.New(app.CutGateway.Store(), cutgw.RouteOptions{AllowMockSFX: true, Client: &http.Client{Transport: stub}, Billing: cutgw.MembershipBilling{E: wallet}})
	mux := http.NewServeMux()
	svc := registerTaskQuotes(mux, pricing.Service{Users: app.Auth, Gateway: gateway, Members: wallet, Access: app.Entitlement, Registry: reg})
	defer gateway.Close()
	registerClientRelease(mux, svc.Prices)
	mux.HandleFunc("/api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"user": map[string]any{"id": uid}})
	})
	mux.HandleFunc("/api/v1/cut/v1/balance", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]int{"points": 10}) })
	mux.HandleFunc("/api/v1/cut/ai/catalog", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, gateway.Catalog()) })
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, e := app.Auth.AuthenticateRequest(r)
		if e != nil {
			w.WriteHeader(401)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalCtxKey, u)))
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	call := func(h http.Handler, token, url string, value any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(value)
		r := httptest.NewRequest("POST", url, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	want := func(w *httptest.ResponseRecorder, status int) string {
		t.Helper()
		if w.Code != status || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatalf("expected %d got %d %s", status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	step := func(mode, cap, host, kind, protocol, unit string) cutgw.FrozenStep {
		id := "cut." + cap
		route := cutgw.Route{ID: cap + "." + host, BaseURL: "https://" + host + ".invalid", Model: cap + "-old", Kind: kind, Unit: unit, Capability: cap, Price: 1, Enabled: true, APIKey: "synthetic-test-only"}
		if cap == "sfx" {
			id += "." + mode
			route.ID += "." + mode
			route.Model = "mock-sfx"
			route.Mode = mode
		}
		saved, e := gateway.Store().Upsert(route)
		if e != nil {
			t.Fatal(e)
		}
		return cutgw.FrozenStep{ID: cap, FeatureID: id, Primary: cutgw.FrozenTarget{Route: saved, Protocol: protocol, Parameters: map[string]float64{"temperature": 0.4}}, Skills: []cutgw.SkillRef{{ID: "fixture", Version: 7}}, Prompt: "PRIVATE EDIT RULE", OnFailure: "stop"}
	}
	var rev int64
	var hashes []string
	publish := func(steps ...cutgw.FrozenStep) string {
		id := steps[len(steps)-1].FeatureID
		for _, st := range steps {
			if st.FeatureID == "cut.copywrite" {
				id = st.FeatureID
			}
		}
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)[0]
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: f}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "6.9.17"}, Workflow: cutgw.FrozenWorkflow{Plan: cutgw.SkillRef{ID: "talk-clear", Version: 7}, Pricing: &catalog.PlanPricing{Unit: "call", Basis: "input", Rounding: "ceil", Points: 1}, Steps: steps}, Prices: map[string]configdraft.Price{}}
		for _, st := range steps {
			d.Requires.Features = append(d.Requires.Features, st.FeatureID)
			for _, target := range []*cutgw.FrozenTarget{&st.Primary, st.Backup} {
				if target == nil {
					continue
				}
				r := target.Route
				price := int64(1000000)
				cfg := pricing.Config{ToolID: "huahua-edit", Rule: catalog.PriceRule{AppID: "cut", FeatureID: st.FeatureID, Unit: r.Unit, Base: &price}, Models: []cutgw.PriceSource{{ID: r.ID, Unit: r.Unit, Micros: price, Enabled: true}}, Schemes: []cutgw.PriceScheme{{ID: "talk-clear", Enabled: true, ServiceIDs: []string{r.ID}}}}
				d.Prices[r.ID] = configdraft.Price{Rate: price, Config: cfg}
			}
		}
		b, _ := json.Marshal(d)
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		if err := reg.StoreCompiled("cut", id, "talk-clear", hash, b); err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, hash)
		if err := svc.Activate("cut", rev, hashes); err != nil {
			t.Fatal(err)
		}
		rev++
		return hash
	}

	video := publish(step("video", "sfx", "mock", "sfx", "sfx", "分钟"))
	text := publish(step("text", "sfx", "mock", "sfx", "sfx", "分钟"))
	e, err := openCutEngine(t.TempDir(), "6.9.17", true)
	if err != nil {
		t.Fatal(err)
	}
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg required")
	}
	if _, err = e.AI.CloudUseToken(t.Context(), srv.URL, root); err != nil {
		t.Fatal(err)
	}
	var cat *cut.AICatalog
	for i := 0; i < 100; i++ {
		cat = e.AI.Catalog(false)
		// The manifest and live catalog arrive independently. Quote only on a stable cloud catalog.
		if cat.Source == "cloud" && cat.Release != nil && cat.ConfigOwner == uid && !cat.BillingLocked && len(cat.Release.Plans) == 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if cat.Source != "cloud" || cat.Release == nil || len(cat.Release.Plans) != 2 || cat.BillingLocked {
		t.Fatalf("release %+v locked %v", cat.Release, cat.BillingLocked)
	}
	p, err := e.CreateProject("合成声音", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "sample.mp4")
	if out, err := exec.Command(e.FFmpeg.FFmpegPath, "-f", "lavfi", "-i", "color=blue:s=640x360:r=25:d=6", "-c:v", "libx264", src).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if _, err = e.AddMedia(p.ID, cut.Actor{}, []*cut.Media{{ID: "src", Path: src, Kind: "video", DurationUs: 6000000}}); err != nil {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, cut.Actor{}, "init", []cut.Op{{Type: "add_clip", Args: json.RawMessage(`{"mediaId":"src"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	local := cut.NewServer(e, "desktop", "").Handler()
	post := func(path string, v any) string { return want(call(local, "desktop", "/api/cut/sfx/"+path, v), 200) }
	jobs := 0
	for _, mode := range []string{"video", "music", "sound"} {
		hash := text
		if mode == "video" {
			hash = video
		}
		req := map[string]any{"projectId": p.ID, "version": cat.Version, "rev": p.Rev, "mode": mode, "scope": "range", "categories": []string{"特殊音效", "拟音", "环境声", "背景音乐", "人声"}, "startUs": 1000000, "durationUs": 4000000, "prompt": "柔和", "count": 1}
		req["serviceId"] = "sfx.mock.text"
		if call(local, "desktop", "/api/cut/sfx/design/quote", req).Code == 200 {
			t.Fatal("accepted raw route")
		}
		req["serviceId"] = hash
		var q struct {
			Lines     []struct{ Input map[string]any }
			MaxMicros int64
		}
		raw := post("design/quote", req)
		if json.Unmarshal([]byte(raw), &q) != nil || len(q.Lines) == 0 || mode == "video" && len(q.Lines) != 5 {
			t.Fatal(raw)
		}
		var ids []string
		for _, l := range q.Lines {
			jobs++
			l.Input["requestId"] = fmt.Sprintf("design_request_%d", jobs)
			var receipt struct{ JobID string }
			raw = post("jobs", l.Input)
			if json.Unmarshal([]byte(raw), &receipt) != nil || receipt.JobID == "" {
				t.Fatal(raw)
			}
			if post("jobs", l.Input) != raw {
				t.Fatal("confirmation not idempotent")
			}
			task, ok := wallet.CutTask(uid, receipt.JobID)
			if !ok || task.ConfigHash != hash || task.PlanID != "talk-clear" || task.Final != q.MaxMicros/int64(len(q.Lines)) {
				t.Fatal("wrong binding")
			}
			ids = append(ids, receipt.JobID)
		}
		for _, id := range ids {
			get := func() string {
				r := httptest.NewRequest("GET", "/api/cut/sfx/jobs/"+id+"?projectId="+p.ID, nil)
				r.Header.Set("X-Cut-Token", "desktop")
				w := httptest.NewRecorder()
				local.ServeHTTP(w, r)
				return want(w, 200)
			}
			raw = get()
			var result struct {
				Status        string
				Outputs       []struct{ MediaID string }
				SettledMicros int64
			}
			if json.Unmarshal([]byte(raw), &result) != nil || result.Status != "ready" || len(result.Outputs) != 1 || result.SettledMicros != q.MaxMicros/int64(len(q.Lines)) || get() != raw {
				t.Fatal(raw)
			}
			p, err = e.GetProject(p.ID)
			if err != nil || p.FindMedia(result.Outputs[0].MediaID) == nil {
				t.Fatal(err)
			}
			events, err := reg.CutEvents(uid, p.ID, 0)
			found := false
			for _, evt := range events {
				if evt.Task == id && evt.State == "applied" && evt.Bill != nil && evt.Bill.Net == result.SettledMicros {
					found = true
				}
			}
			if err != nil || !found {
				t.Fatal("missing settlement", id, err)
			}
		}
	}
	if jobs != 7 {
		t.Fatal(jobs)
	}
	if os.Getenv("R17_SOUND_BROWSER") != "" {
		testDesignBrowser(t, e, p.ID, uid)
	}
}
func testDesignBrowser(t *testing.T, e *cut.Engine, pid string, uid string) {
	dir := t.TempDir()
	build := exec.Command("node", "scripts/r17-sound.mjs", dir)
	build.Dir = os.Getenv("R17_SOUND_BROWSER")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><meta charset=utf-8><link rel="stylesheet" href="/style.css"><main style="display:block;width:340px;height:690px;overflow:auto;padding:10px"></main><script type=module src="/design.js"></script>`)
	})
	mux.HandleFunc("/fixture", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"catalog": e.AI.Catalog(false), "pid": pid})
	})
	mux.HandleFunc("/api/cut/cloud", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"url": e.AI.CloudURL, "loggedIn": true, "user": map[string]string{"id": uid}})
	})
	mux.Handle("/api/", cut.NewServer(e, "fixture", "").Handler())
	mux.Handle("/", http.FileServer(http.Dir(dir)))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cmd := exec.Command("python", "-B", "-X", "utf8", filepath.Join(build.Dir, "scripts", "r17-sound.py"), srv.URL, "published")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
