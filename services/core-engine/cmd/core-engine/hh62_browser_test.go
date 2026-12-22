package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
)

// Only synthetic historical data. No provider is contacted and no wallet is debited.
func hh62History(t *testing.T, dir string) {
	t.Helper()
	reg, err := catalog.OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	reg.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "applications.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bindings := map[string]any{}
	for i, uid := range []string{"one", "one", "two", "failed", "simulated", "refunded", "preview", "unfinished"} {
		id := fmt.Sprintf("hh62-%d", i)
		settle := "applied"
		if uid == "refunded" {
			settle = "failed"
		}
		bindings[id] = map[string]any{"userId": uid, "taskId": id, "settlement": map[string]string{"outcome": settle, "ledgerId": "row-" + id}}
		event, err := json.Marshal(catalog.CutEvent{Task: id, State: settle, At: time.Now().UnixMilli(), Bill: &catalog.CutBill{Ledger: "row-" + id}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO cut_executions(task_id,user_id,config_hash,state) VALUES(?,?,?,?)", id, uid, "", settle); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO cut_events(task_id,user_id,project,body) VALUES(?,?,?,?)", id, uid, "", event); err != nil {
			t.Fatal(err)
		}
		a := map[string]any{"Number": 1, "Started": time.Now().UTC(), "Status": "success", "Supplier": "https://127.0.0.1:1/v1", "Finished": time.Now().UTC(), "Skills": []map[string]string{{"id": "legacy62"}, {"id": "legacy62"}}}
		switch uid {
		case "failed":
			a["Status"] = "failed"
		case "simulated":
			a["Simulated"] = true
		case "preview":
			a["Preview"] = true
		case "unfinished":
			delete(a, "Finished")
		}
		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO cut_attempts(task_id,attempt,body) VALUES(?,?,?)", id, 1, raw); err != nil {
			t.Fatal(err)
		}
	}
	b, err := json.Marshal(map[string]any{"cutTasks": bindings, "users": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "membership_ledger_v6.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(dir, "cut-gateway"), 0700); err != nil {
		t.Fatal(err)
	}
	// A6 is an inert legacy record, never a destination for a test request.
	legacy := `{"items":[{"id":"a6old","name":"A6 旧渠道","baseUrl":"https://a6api.vip/v1","directory":"openai","models":[],"rev":1}],"checks":{"a6old":{"ok":false,"message":"HTTP 401","checkedAt":"2026-12-17T02:00:00Z"}},"skillSet":{"rev":7,"skills":[{"id":"legacy62","name":"原有剪辑方法","category":"自由","prompt":"按原稿保留对白。","enabled":true}]}}`
	if err = os.WriteFile(filepath.Join(dir, "cut-gateway", "channels.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
}

func hh62Seed(t *testing.T, app *AppComponents, base string) {
	t.Helper()
	root, _ := bootstrapAdminHelper(t, app, base, "hh62_root", "Test#2026!")
	member, _ := seedSiteMember(t, app, "hh62_member", "Test#2026!", "隔离成员")
	for _, path := range []string{"channels", "edit-skills", "workflows?featureId=cut.title", "skill-usage"} {
		req := httptest.NewRequest("GET", "/api/v1/cut/admin/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+member)
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Errorf("member %s status %d", path, w.Code)
		}
	}
	for i, capability := range []string{"title", "agent", "copywrite", "vision", "translate", "asr", "tts", "cover", "title", "agent"} {
		id := fmt.Sprintf("demo%02d", i+1)
		addr := fmt.Sprintf("https://127.0.0.1:%d/v1", 18001+i)
		kind, protocol, unit := "text", "chat", cutgw.UnitCall
		switch capability {
		case "vision":
			unit = cutgw.UnitImage
		case "tts":
			kind, protocol, unit = "audio", "speech", cutgw.UnitKChars
		case "asr":
			kind, protocol, unit = "audio", "transcriptions", cutgw.UnitMinute
		case "cover":
			kind, protocol, unit = "image", "images", cutgw.UnitImage
		}
		name := fmt.Sprintf("接口%02d-%s", i+1, capability)
		model := "model-" + id
		body := fmt.Sprintf(`{"id":%q,"name":%q,"directory":"manual","baseUrl":%q,"credential":"local-fixture-only","models":[{"id":%q,"kind":%q,"protocol":%q,"capability":%q,"source":"manual","basePrice":2,"multiplier":1}]}`, id, name, addr, model, kind, protocol, capability)
		req := httptest.NewRequest("PUT", "/api/v1/cut/admin/channels", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+root)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Admin-Reason", "configuration")
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("seed %s HTTP %d", id, w.Code)
		}
		routeKind := protocol
		if capability == "cover" {
			routeKind = cutgw.KindImage
		}
		if capability == "asr" {
			routeKind = cutgw.KindTranscription
		}
		_, err := app.CutGateway.Store().Upsert(cutgw.Route{ID: "route." + id, Name: name, Kind: routeKind, Capability: capability, ChannelID: id, UseChannelKey: true, BaseURL: addr, Model: model, Price: 2, Unit: unit, Enabled: true})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	for i := 1; i <= 3; i++ {
		_, err := app.CutGateway.Store().Upsert(cutgw.Route{ID: fmt.Sprintf("legacy.off%d", i), Name: fmt.Sprintf("旧自定义%d", i), Kind: cutgw.KindChat, Capability: "title", Model: "disabled", BaseURL: "https://127.0.0.1:1/v1", Unit: cutgw.UnitCall, Enabled: false})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestHH62Browser(t *testing.T) {
	mode := os.Getenv("HH62_BROWSER")
	if mode != "prepare" && mode != "final" {
		t.Skip("use testdata/hh62/run.ps1")
	}
	for _, k := range []string{"HUAHUA_CUT_BILLING", "HUAHUA_LAN_DISCOVERY_PORT"} {
		t.Setenv(k, "0")
	}
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_DISABLE_AUTO_SCHEDULER", "1")
	dir := t.TempDir()
	hh62History(t, dir)
	web := resolveCanonicalWebDir()
	cfg := AppConfig{Mode: "server", DataDir: dir, AnchorDir: t.TempDir(), WebDir: web, AdminDir: filepath.Join(web, "..", "webmaster-admin"), PublicURL: "http://127.0.0.1:1"}
	out := os.Getenv("HH62_OUTPUT")
	if out == "" {
		out = t.TempDir()
	}
	for _, phase := range []string{"write", "restart"} {
		if !t.Run(phase, func(t *testing.T) {
			app, err := BuildApp(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer app.Shutdown()
			srv := httptest.NewServer(app.Handler)
			defer srv.Close()
			if phase == "write" {
				hh62Seed(t, app, srv.URL)
			}
			cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh62/acceptance.py", srv.URL, phase, mode, out)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err = cmd.Run(); err != nil {
				t.Fatal(err)
			}
		}) {
			break
		}
	}
}
