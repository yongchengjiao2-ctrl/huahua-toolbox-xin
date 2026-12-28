package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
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

func TestHH25Release(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	dir, web := t.TempDir(), resolveCanonicalWebDir()
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "https://test.invalid"}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "config_root", "Test#2026!")
	user, uid := seedSiteMember(t, app, "config_member", "Staff#2026!", "Member")
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	svc := configdraft.Service{Prices: pricing.Service{Registry: reg}}
	archive := func(id, name, skill string, order int, hidden bool, rate int64) string {
		f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)[0]
		f.Name = name
		d := configdraft.Document{Feature: catalog.FeatureDraft{Feature: f, Sort: order, Hidden: hidden}, Requires: configdraft.Requirement{Schema: 1, MinVersion: "0.1.0", Features: []string{id, "cut.asr"}}, Workflow: cutgw.FrozenWorkflow{Plan: cutgw.SkillRef{ID: "talk-clear", Name: skill}, Steps: []cutgw.FrozenStep{{FeatureID: id, Prompt: "PRIVATE", Primary: cutgw.FrozenTarget{Route: cutgw.Route{ID: "PRIVATE"}}}}}, Prices: map[string]configdraft.Price{"PRIVATE": {Rate: rate}}}
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(b))
		if err = reg.StoreCompiled("cut", id, "talk-clear", hash, b); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	const path = "/api/v1/cut/client-config?appId=cut&schema=1&version=0.1.0&feature=cut.title&feature=cut.vision&feature=cut.asr"
	get := func(token, url, tag string, status int) catalog.ClientRelease {
		t.Helper()
		r := httptest.NewRequest("GET", url, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatal(w.Code, w.Body.String())
		}
		var v catalog.ClientRelease
		if status == 200 && (json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Version != v.Digest()) {
			t.Fatal(w.Body.String())
		}
		return v
	}
	a := archive("cut.title", "标题", "口播", 9, false, 1500000)
	b := archive("cut.vision", "画面", "分析", 3, false, 1000000)
	get("", path, "", 401)
	get(root, strings.Replace(path, "cut&", "canvas&", 1), "", 400)
	if len(get(root, path, "", 200).Plans) != 0 {
		t.Fatal("unpublished")
	}
	if err = svc.Activate("cut", 0, []string{a, b}); err != nil {
		t.Fatal(err)
	}
	if svc.Activate("cut", 0, []string{a}) != catalog.ErrConflict || svc.Activate("cut", 1, []string{a, a}) == nil || svc.Activate("cut", 1, []string{"missing"}) == nil {
		t.Fatal("invalid activation")
	}
	first := get(root, path, "", 200)
	if len(first.Plans) != 2 || first.Plans[0].Hash != b {
		t.Fatal(first)
	}
	tag := `"` + first.Version + `"`
	get(root, path, tag, 304)
	for _, url := range []string{strings.Replace(path, "0.1.0", "0.0.9", 1), strings.Replace(path, "schema=1", "schema=0", 1), strings.TrimSuffix(path, "&feature=cut.asr")} {
		if len(get(root, url, tag, 200).Plans) != 0 {
			t.Fatal(url)
		}
	}
	if v := get(user, path, tag, 200); !v.Restricted || len(v.Plans) != 0 {
		t.Fatal(v)
	}
	if _, err = app.Membership.AdminGiftMonth(uid, "fixture", "fixture", time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(get(user, path, "", 200).Plans) != 2 {
		t.Fatal("membership")
	}
	e, err := openCutEngine(t.TempDir(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	h := e.AI
	h.CloudURL, h.CloudTok = srv.URL, user
	events, stop := e.Hub.Subscribe()
	defer stop()
	await := func(rev int64) *cut.AICatalog {
		t.Helper()
		h.Catalog(true)
		timeout := time.After(5 * time.Second)
		for {
			select {
			case <-events:
				v := h.Catalog(false)
				if v.Release != nil && v.Release.Revision == rev {
					return v
				}
			case <-timeout:
				t.Fatal("local refresh", rev)
			}
		}
	}
	if await(1).Release.Plans[0].Hash != b {
		t.Fatal("wrong order")
	}
	c := archive("cut.title", "新标题", "新口播", 1, false, 1200000)
	if err = svc.Activate("cut", 1, []string{b, c}); err != nil {
		t.Fatal(err)
	}
	v := await(2)
	if p := v.Release.Plans[0]; p.Name != "新标题" || p.PlanName != "新口播" || p.Rates[0].Micros != 1200000 {
		t.Fatal(p)
	}
	hidden := archive("cut.title", "隐藏", "不可见", 1, true, 0)
	if err = svc.Activate("cut", 2, []string{hidden, b}); err != nil {
		t.Fatal(err)
	}
	v = await(3)
	if len(v.Release.Plans) != 1 {
		t.Fatal(v)
	}
	for _, cap := range v.Capabilities {
		if cap.ID == "title" {
			t.Fatal("hidden")
		}
	}
	if err = svc.Activate("cut", 3, []string{a, b}); err != nil {
		t.Fatal(err)
	}
	if await(4).Release.Plans[1].Hash != a {
		t.Fatal("rollback")
	}
	if err = reg.Update(catalog.ApplicationEdit{ID: "cut", Owner: "fixture", Versions: "0.1.0", Status: "inactive", Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if !get(root, path, tag, http.StatusOK).Restricted {
		t.Fatal("inactive")
	}
}
