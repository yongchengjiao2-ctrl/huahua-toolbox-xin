package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

const lockedSecret = "sk-LOCKED-fixture-credential"

type noNetwork struct{ calls atomic.Int32 }

func (n *noNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	n.calls.Add(1)
	return nil, errors.New("network disabled: " + r.URL.Host)
}

// seedLockedCut 用未锁定的网关写入锁定前会留下的历史：渠道、模型、已发布的 Skill 和一笔已结束的任务。
func seedLockedCut(t *testing.T, cfg AppConfig) (rootID, taskID string) {
	t.Helper()
	type object = map[string]any
	app, err := BuildApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	root, err := app.Auth.EnsureBootstrapAdmin("lock_root", "Test#2026!")
	if err != nil {
		t.Fatal(err)
	}
	wallet := app.Membership
	wallet.SetFirstMonthFreeNoPoints(false)
	if _, err = wallet.AdminGrantUserCredits(root.ID, 20, 0, "fixture", "fixture"); err != nil {
		t.Fatal(err)
	}
	store, err := cutgw.NewStore(cfg.DataDir, os.Getenv("HUAHUA_MASTER_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	gw := cutgw.New(store, cutgw.RouteOptions{AllowMockSFX: true, Billing: cutgw.MembershipBilling{E: wallet}, ResolveUser: func(*http.Request) (string, bool, bool) { return root.ID, true, true }})
	call := func(method, path string, body any) object {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		gw.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/cut/admin"+path, bytes.NewReader(b)))
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
		var v object
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return v
	}
	call("PUT", "/channels", object{"id": "agents", "name": "历史渠道", "directory": "manual", "baseUrl": "https://mock.invalid/v1", "credential": lockedSecret, "models": []object{{"id": "see-and-call", "kind": "text", "protocol": "chat", "capability": "title", "basePrice": 1, "multiplier": 1}}})
	target := call("PUT", "/model-binding", object{"featureId": "cut.agent", "channelId": "agents", "modelId": "see-and-call"})["target"]
	v := call("GET", "/edit-skills", nil)
	for _, raw := range v["skills"].([]any) {
		if s := raw.(object); s["id"] == "agent-captions" {
			s["pricing"] = object{"unit": "call", "points": 2, "basis": "input", "rounding": "ceil"}
			s["selected"] = true
			call("PUT", "/edit-skills?draft=1", object{"rev": v["rev"], "skill": s})
		}
	}
	call("PUT", "/workflows", object{"featureId": "cut.agent", "planId": "agent-captions", "steps": []object{{"id": "main", "featureId": "cut.agent", "primary": target, "onFailure": "stop"}}})

	reg, err := catalog.OpenRegistry(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	svc := configdraft.Service{Prices: pricing.Service{Registry: reg, Users: app.Auth, Members: wallet, Access: app.Entitlement, Gateway: gw}}
	version, features := cut.ClientProfile()
	snap, err := svc.Compile(configdraft.Request{AppID: "cut", FeatureID: "cut.agent", PlanID: "agent-captions", Client: configdraft.Client{Schema: 1, Version: version, Features: features}})
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.Activate("cut", 0, []string{snap.Hash()}); err != nil {
		t.Fatal(err)
	}
	bind, err := wallet.ConfirmCut(root.ID, "req", "quote", "digest", 1000000, func(membership.PricingAccount, time.Time) (membership.CutTaskBinding, error) {
		return membership.CutTaskBinding{FeatureID: "cut.agent", PlanID: "agent-captions", ProjectID: "p1", ConfigHash: snap.Hash(), RequestDigest: "digest", PriceJSON: "{}", Final: 1000000}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = reg.RegisterCut(bind.TaskID, root.ID, "p1", "cut.agent", snap.Hash(), 1000000); err != nil {
		t.Fatal(err)
	}
	return root.ID, bind.TaskID
}

// 锁定时每个后台读取都能用、不写盘、不联网、不露密钥；每个写入、检测、发布、中止仍然 403。
func TestCutLockedAdminIsReadOnly(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", strings.Repeat("x", 32))
	t.Setenv("HUAHUA_FIRST_MONTH_TRIAL_DAYS", "0")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	dir := t.TempDir()
	cfg := AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir()}
	rootID, task := seedLockedCut(t, cfg)
	app, err := BuildApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if !app.CutGateway.MCPOnly() {
		t.Fatal("server must be locked")
	}
	_, root, err := app.Auth.Login("lock_root", "Test#2026!")
	if err != nil {
		t.Fatal(err)
	}
	_, member, _ := app.Auth.Register("lock_member", "Test#2026!", "")
	staffUser, staff, _ := app.Auth.Register("lock_staff", "Test#2026!", "")

	network := &noNetwork{}
	old := http.DefaultTransport
	http.DefaultTransport = network
	defer func() { http.DefaultTransport = old }()

	call := func(token, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Admin-Reason", "configuration")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		return w
	}
	if w := call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":"ai","reason":"onboarding"}`, staffUser.ID)); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	state := func() string {
		t.Helper()
		h := sha256.New()
		_ = filepath.WalkDir(filepath.Join(dir, "cut-gateway"), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				fmt.Fprintf(h, "%s %x\n", p, sha256.Sum256(b))
			}
			return nil
		})
		db, err := sql.Open("sqlite", filepath.Join(dir, "applications.db")+"?_pragma=busy_timeout(3000)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		tables, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for tables.Next() {
			var n string
			_ = tables.Scan(&n)
			names = append(names, n)
		}
		tables.Close()
		for _, n := range names {
			var count int
			if err := db.QueryRow("SELECT count(*) FROM " + n).Scan(&count); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(h, n, count)
		}
		b, _ := json.Marshal(app.Membership.CutBindings())
		h.Write(b)
		fmt.Fprint(h, app.Membership.EnsureUserAccount(rootID, "").TotalAvailableMicros())
		return fmt.Sprintf("%x", h.Sum(nil))
	}
	before := state()

	const gw = "/api/v1/cut/admin"
	reads := []struct {
		path     string
		want     string
		readOnly bool
		staff    int // AI 岗位能否查看，沿用原有规则
	}{
		{gw + "/channels", "历史渠道", true, 200},
		{gw + "/routes", "see-and-call", true, 200},
		{gw + "/route-health", "see-and-call", true, 200},
		{gw + "/workflows?featureId=cut.agent", "agent-captions", true, 200},
		{gw + "/edit-skills", "agent-captions", true, 200},
		{gw + "/edit-skills?check=agent-captions", "地址和密钥齐全", false, 200},
		{gw + "/edit-skills?preview=agent-captions", "agent-captions", false, 200},
		{gw + "/edit-skills?baseline=agent-captions&featureId=cut.agent", "agent-captions", false, 200},
		{gw + "/skill-usage", "items", true, 200},
		{gw + "/speech", "defaultBase", true, 403},
		{gw + "/connectors", "items", true, 403},
		{gw + "/connectors/usage", "items", false, 403},
		{gw + "/operations", "items", false, 403},
		{gw + "/runtime-mode", `"hardLocked":true`, false, 403},
		{adminaccess.AgentSkills, task, true, 200},
		{adminaccess.ConfigRelease, `"Current":[{"FeatureID":"cut.agent"`, true, 403},
		{adminaccess.ConfigRelease + "?featureId=cut.agent", `"DraftChanged":false`, true, 403},
		{adminaccess.DraftReferences + "?kind=channel&id=agents", "agent-captions", true, 200},
		{adminaccess.CutProgress, "cut.agent", true, 200},
		{adminaccess.SyncDevices, "items", true, 200},
		{adminaccess.SyncDevices + "?profile=1", "client", false, 200},
		{adminaccess.CutBilling, task, false, 403},
		{adminaccess.CutOrders + "?userId=" + rootID, task, false, 403},
		{adminaccess.Self, `"cutReadOnly":true`, false, 200},
	}
	for _, c := range reads {
		w := call(root, "GET", c.path, "")
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, c.want) || strings.Contains(body, `"readOnly":true`) != c.readOnly {
			t.Errorf("GET %s: %d %.400s", c.path, w.Code, body)
		}
		if strings.Contains(body, lockedSecret) || strings.Contains(body, "enc:") {
			t.Errorf("GET %s exposes the credential", c.path)
		}
		if w := call(member, "GET", c.path, ""); w.Code != 403 {
			t.Errorf("member GET %s: %d", c.path, w.Code)
		}
		if w := call("", "GET", c.path, ""); w.Code != 401 {
			t.Errorf("anonymous GET %s: %d", c.path, w.Code)
		}
		if w := call(staff, "GET", c.path, ""); w.Code != c.staff {
			t.Errorf("ai staff GET %s: %d want %d", c.path, w.Code, c.staff)
		}
	}
	if w := call("", "GET", "/api/v1/cut/admin-ui/?embed=1", ""); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Error("console page", w.Code)
	}
	if after := state(); after != before {
		t.Error("a read changed stored data")
	}

	writes := [][3]string{
		{"PUT", gw + "/channels", `{"id":"new"}`}, {"DELETE", gw + "/channels/agents", ""},
		{"POST", gw + "/channels/agents/test", "{}"}, {"POST", gw + "/channels/agents/probe", `{"model":"see-and-call"}`},
		{"PUT", gw + "/routes", "{}"}, {"POST", gw + "/routes", "{}"}, {"DELETE", gw + "/routes/x", ""},
		{"POST", gw + "/route-health", `{"routeId":"x","level":"local"}`}, {"POST", gw + "/connection-test", "{}"},
		{"PUT", gw + "/model-binding", "{}"}, {"POST", gw + "/legacy-routes/delete", "{}"},
		{"PUT", gw + "/workflows", "{}"}, {"PUT", gw + "/edit-skills?draft=1", "{}"}, {"PUT", gw + "/speech", "{}"},
		{"PUT", gw + "/connectors", "{}"}, {"POST", gw + "/connectors/check", "{}"},
		{"PUT", gw + "/operations", "{}"}, {"PUT", gw + "/runtime-mode", `{"mode":"live","rev":0,"confirmLive":true}`},
		{"POST", gw + "/sfx/confirm-failed/x", "{}"},
		{"POST", "/api/v1/cut/task-cancel", fmt.Sprintf(`{"taskId":%q}`, task)}, {"POST", "/api/v1/cut/client-config/receipt", "{}"},
		{"POST", "/api/v1/cut/task-quotes", "{}"}, {"POST", "/api/v1/cut/task-confirmations", "{}"}, {"POST", "/api/v1/cut/task-execute", "{}"},
		{"POST", "/api/v1/cut/v1/chat/completions", "{}"}, {"POST", "/api/v1/cut/v1/images/generations", "{}"},
		{"POST", adminaccess.AgentStop, fmt.Sprintf(`{"taskId":%q}`, task)},
		{"POST", adminaccess.ConfigRelease, `{"Action":"rollback","Revision":1}`},
		{"POST", adminaccess.DraftCompile, `{"appId":"cut"}`},
		{"POST", adminaccess.CutBilling, "{}"},
	}
	for _, c := range writes {
		w := call(root, c[0], c[1], c[2])
		if w.Code != 403 || !strings.Contains(w.Body.String(), "error") {
			t.Errorf("%s %s: %d %.200s", c[0], c[1], w.Code, w.Body.String())
		}
		if strings.HasPrefix(c[1], "/api/v1/webmaster/") && !strings.Contains(w.Body.String(), "只") {
			t.Errorf("%s gives no reason: %s", c[1], w.Body.String())
		}
	}
	// 没列进白名单的读取照旧拒绝，包括会建立任务库的音效对账和用户端接口。
	for _, path := range []string{gw + "/sfx/reconciliation", gw + "/runtime-users", gw + "/unknown", "/api/v1/cut/edit-skills", "/api/v1/cut/client-config/watch?revision=0", "/api/v1/cut/task-progress?projectId=p1", "/api/v1/cut/v1/sfx/jobs/x"} {
		if w := call(root, "GET", path, ""); w.Code != 403 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
	if network.calls.Load() != 0 {
		t.Error("the locked admin contacted a provider")
	}
	if after := state(); after != before {
		t.Error("a refused write changed stored data")
	}
}
