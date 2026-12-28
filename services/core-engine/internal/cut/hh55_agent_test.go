package cut

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

func hh55Release(changed bool) catalog.ClientRelease {
	plan := catalog.ClientPlan{FeatureID: "cut.agent", Name: "剪辑助手", PlanID: "edit", PlanName: "标准调整", Hash: "old", Rates: []catalog.PublicRate{{FeatureID: "cut.agent", Unit: "次", Micros: 1000000}}}
	if changed {
		plan.Name = "精剪助手"
		plan.PlanName = "定点裁短"
		plan.Hash = "updated"
		plan.Rates[0].Micros = 3000000
	}
	v := catalog.ClientRelease{AppID: "cut", Schema: 1, Revision: 1, Plans: []catalog.ClientPlan{plan, {FeatureID: "cut.sfx.text", Hash: "noise", Rates: []catalog.PublicRate{{FeatureID: "cut.sfx.text", Unit: "次", Micros: 2}}}}}
	v.Version = v.Digest()
	return v
}

func TestHH55AgentInput(t *testing.T) {
	t.Setenv("HUAHUA_CUT_CLOUD_TOKEN", "fixture")
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	e := openTestEngine(t)
	p := NewProject("fixture", "16:9")
	p.Script = "saved"
	p.Tracks[0].Clips = []*Clip{{ID: "clip", DurationUs: Second}}
	h := e.AI
	h.mu.Lock()
	c := h.releaseLocked()
	v := hh55Release(true)
	c.data = &v
	c.gatewayReady = true
	h.cloudUser = &CloudUser{ID: "user"}
	h.catalog = &AICatalog{}
	h.mu.Unlock()
	turn := agentTurn{Project: p.ID, Rev: p.Rev, Owner: "user", Instruction: "shorten", Hash: "updated"}
	makeInput := func(feature string) cutjob.Input {
		in, err := e.turnInput(context.Background(), p, []string{feature}, &turn)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	a := makeInput("cut.agent")
	turn.Instruction = "different"
	if cutjob.Hash(a) == cutjob.Hash(makeInput("cut.agent")) {
		t.Fatal("instruction not bound")
	}
	turn.Hash = "noise"
	if makeInput("cut.sfx.text").Script != "different" || p.Script != "saved" {
		t.Fatal("script mutated or sfx leaked script")
	}
	for _, bad := range []agentTurn{{}, {Project: p.ID, Owner: "other", Instruction: "x", Hash: "noise"}, {Project: p.ID, Owner: "user", Instruction: "x", Hash: "old"}} {
		if h.checkTurn(&bad) == nil {
			t.Fatal("invalid turn")
		}
	}
	h.mu.Lock()
	h.catalog.BillingLocked = true
	h.mu.Unlock()
	if h.checkTurn(&turn) == nil {
		t.Fatal("locked")
	}
}

func TestHH55AgentBrowser(t *testing.T)  { runDialogBrowser(t, false) }
func TestR185StreamBrowser(t *testing.T) { runDialogBrowser(t, true) }
func runDialogBrowser(t *testing.T, streaming bool) {
	seen := make(chan struct{}, 1)
	mode := "json"
	if streaming {
		mode = "stream"
	}
	dir := os.Getenv("HH49_UI")
	if dir == "" {
		t.Skip("set HH49_UI to built client")
	}
	var changed, locked atomic.Bool
	var calls, executions atomic.Int32
	var mu sync.Mutex
	var expected cutjob.Input
	var output cutjob.Output
	var revision int64
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, gwPrefix)
		raw, _ := io.ReadAll(r.Body)
		if strings.HasPrefix(path, "/task-") && path != "/task-progress" {
			calls.Add(1)
		}
		switch path {
		case "/client-config":
			writeJSON(w, 200, hh55Release(changed.Load()))
		case "/ai/catalog":
			writeJSON(w, 200, AICatalog{Version: "fixture", BillingLocked: locked.Load()})
		case "/v1/balance":
			writeJSON(w, 200, map[string]int{"points": 50})
		case "/task-progress":
			writeJSON(w, 200, map[string]any{"events": []int{}, "cursor": 0})
		case "/task-quotes":
			var q struct {
				Hash, InputHash string
				Characters      int
			}
			if json.Unmarshal(raw, &q) != nil || q.Hash != "updated" || q.InputHash != cutjob.Hash(expected) || q.Characters != utf8.RuneCountInString(expected.Script) || strings.Contains(string(raw), "HH55") {
				t.Error("wrong quote metadata or leaked text")
			}
			writeJSON(w, 200, map[string]any{"quoteId": "q", "requestDigest": "bound", "finalMicros": 2250000, "expiresAt": time.Now().Add(time.Minute), "lines": []any{map[string]any{"units": 1, "unit": "次", "finalMicros": 2250000}}})
		case "/task-confirmations":
			if strings.Contains(string(raw), "agent") || !strings.Contains(string(raw), "2250000") || !strings.Contains(string(raw), "bound") {
				t.Error("wrong confirmation")
			}
			writeJSON(w, 200, map[string]any{"taskId": "fixture-task", "confirmedMicros": 2250000})
		case "/task-input":
			writeJSON(w, 200, map[string]any{"projectId": expected.Project, "revision": revision, "inputHash": cutjob.Hash(expected), "features": []string{"cut.agent"}})
		case "/task-run":
			executions.Add(1)
			var req cutjob.Request
			if json.Unmarshal(raw, &req) != nil || req.Task != "fixture-task" || cutjob.Hash(req.Input) != cutjob.Hash(expected) {
				t.Error("wrong input")
			}
			if streaming {
				if !cutjob.IsStream(r.Header.Get("Accept")) {
					t.Error("missing negotiation")
				}
				_, s := cutjob.NewStream(r.Context(), w, req.Task)
				s.Push(output.Result.Edit.Actions[0])
				select {
				case <-seen:
				case <-time.After(8 * time.Second):
					t.Error("browser did not see first step before final")
					return
				}
				s.Push(output.Result.Edit.Actions[1])
				s.End(output, nil)
			} else {
				writeJSON(w, 200, output)
			}
		case "/task-result":
			writeJSON(w, 200, output)
		case "/task-applied":
			writeJSON(w, 200, map[string]bool{"applied": true})
		default:
			if r.Method == "POST" {
				t.Errorf("unexpected POST %s", path)
			}
			http.NotFound(w, r)
		}
	}))
	defer gateway.Close()
	t.Setenv("HUAHUA_CUT_CLOUD_URL", gateway.URL)
	t.Setenv("HUAHUA_CUT_CLOUD_TOKEN", "fixture")
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", t.TempDir())
	e, err := NewEngine(t.TempDir(), cutClientVersion)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.CreateProject("HH55", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetActive(p.ID); err != nil {
		t.Fatal(err)
	}
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "fixture", []Op{op("set_project", map[string]any{"script": "HH55 original"}), op("add_text", map[string]any{"text": "fixture", "durationUs": 3 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	h := e.AI
	h.mu.Lock()
	h.cloudUser = &CloudUser{ID: "user", Username: "test"}
	h.mu.Unlock()
	mu.Lock()
	expected, err = e.publishedInput(context.Background(), p, []string{"cut.agent"})
	expected.Script = `{"已保存剧本":"HH55 original","本轮改片指令":"HH55 shorten"}`
	revision = p.Rev
	output = cutjob.Output{Task: "fixture-task", Project: p.ID, Rev: p.Rev, InputHash: cutjob.Hash(expected), Result: cutjob.Result{Feature: "cut.agent", Edit: &cutjob.Edit{ClipID: res[1].ClipIDs[0], To: Second}}}
	if streaming {
		output.Result.Edit = &cutjob.Edit{Actions: []cutjob.Action{{Kind: "subtitle", ClipID: res[1].ClipIDs[0], Text: "先显示字幕"}, {Kind: "trim", ClipID: res[1].ClipIDs[0], At: Second}}}
	}
	mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	client := NewServer(e, "fixture55", dir).Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/first-action" {
			select {
			case seen <- struct{}{}:
			default:
			}
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/fixture-change" {
			changed.Store(true)
			locked.Store(r.URL.Query().Get("locked") == "1")
			h.Catalog(true)
			writeJSON(w, 200, calls.Load())
			return
		}
		client.ServeHTTP(w, r)
	}))
	defer srv.Close()
	cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh55_agent.py", srv.URL, p.ID, mode)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if executions.Load() != 1 {
		t.Fatal("unexpected execution count", executions.Load())
	}
}
