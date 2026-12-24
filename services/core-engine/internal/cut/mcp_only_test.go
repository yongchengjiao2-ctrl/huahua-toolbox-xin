package cut

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMCPOnlyRelease(t *testing.T) {
	e, err := NewEngine(t.TempDir(), cutClientVersion)
	if err != nil {
		t.Fatal(err)
	}
	e.RegisterLocalServices()
	p, err := e.CreateProject("synthetic", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(e, "fixture", "")
	h := s.Handler()
	for _, path := range []string{"cloud/login", "cloud/orders", "agent/runs", "task-run", "task-quotes", "task-confirmations", "ai/tasks", "ai/write", "sfx/quote", "sfx/jobs", "sfx/design/quote", "sfx/vision-quote", "projects/" + p.ID + "/chat", "projects/" + p.ID + "/local-edit"} {
		r := httptest.NewRequest("POST", "/api/cut/"+path, strings.NewReader("{}"))
		r.Header.Set("X-Cut-Token", "fixture")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "mcp_only") {
			t.Errorf("%s %d", path, w.Code)
		}
	}
	_, sid := rpc(t, h, "fixture", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`, "")
	seq := 1
	call := func(name string, args map[string]any) bool {
		seq++
		args["projectId"] = p.ID
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": seq, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		v, _ := rpc(t, h, "fixture", string(raw), sid)
		result, ok := v["result"].(map[string]any)
		return ok && result["isError"] != true
	}
	for _, name := range []string{"list_ai_services", "run_ai_task", "get_ai_task", "generate_rough_cut"} {
		if s.MCP.index[name] != nil || call(name, map[string]any{}) {
			t.Fatal(name)
		}
	}
	for _, blocked := range []struct {
		name string
		args map[string]any
	}{
		{"run_local_task", map[string]any{"capability": "tts", "serviceId": "tts.emotion"}},
		{"analyze_media", map[string]any{"cloud": true}},
		{"build_storyboard", map[string]any{"useAI": true, "script": "test"}},
	} {
		if call(blocked.name, blocked.args) {
			t.Fatal(blocked.name)
		}
	}
	if !call("list_local_services", map[string]any{}) || !call("add_text", map[string]any{"text": "test", "durationUs": 2000000}) {
		t.Fatal("local MCP edit failed")
	}
	got, _ := e.GetProject(p.ID)
	if got.DurationUs() != 2000000 || got.Rev != p.Rev+1 {
		t.Fatal("timeline not edited")
	}
	if !call("undo", map[string]any{}) {
		t.Fatal("undo")
	}
	got, _ = e.GetProject(p.ID)
	if got.DurationUs() != 0 {
		t.Fatal("not restored")
	}
	t.Logf("%d tools; zero-account timeline edit and undo passed", len(s.MCP.ToolNames()))
}

func TestMCPOnlyToolboxIdentity(t *testing.T) {
	e := testEngine(t)
	h := e.AI
	for _, mode := range []string{"remote", "local"} {
		data := []byte(`{"mode":"` + mode + `","token":"synthetic-only","user":{"username":"demo","displayName":"Demo","role":"admin"}}`)
		if err := os.WriteFile(h.toolboxSessionPath(), data, 0600); err != nil {
			t.Fatal(err)
		}
		st := h.toolboxIdentity()
		if !st.Toolbox || st.ToolboxUser == nil || st.ToolboxUser.Username != "demo" || st.ToolboxUser.Role != "" || st.LoggedIn || h.loggedIn() || st.SignIn {
			t.Fatal("account scope")
		}
		for _, f := range []string{h.toolboxSessionPath(), h.sessionPath()} {
			if _, err := os.Stat(f); !os.IsNotExist(err) {
				t.Fatal("credential persisted")
			}
		}
	}
}
func TestMCPOnlyScenes(t *testing.T) {
	e := testEngine(t)
	e.RegisterLocalServices()
	h := NewServer(e, "fixture", "").Handler()
	request := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/cut/ai/"+path, strings.NewReader(body))
		r.Header.Set("X-Cut-Token", "fixture")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	var cat AICatalog
	if err := json.Unmarshal([]byte(request("GET", "catalog?refresh=1", "", 200)), &cat); err != nil || !cat.BillingLocked || len(cat.Capabilities) != 1 || len(cat.Capabilities[0].Services) != 1 {
		t.Fatal(err, cat)
	}
	if s := cat.Capabilities[0].Services[0]; s.ID != "scenes.local" || !s.Available || s.Cloud {
		t.Fatal(s)
	}
	for _, body := range []string{`{"capability":"scenes","serviceId":"scenes.cloud"}`, `{"capability":"tts","serviceId":"scenes.local"}`, `{"capability":"scenes","serviceId":"scenes.local","input":{"useAI":true}}`} {
		request("POST", "tasks", body, 403)
	}
	path := filepath.Join(t.TempDir(), "scene.mp4")
	synth(t, e, path, "-f", "lavfi", "-i", "color=black:size=160x90:rate=24:d=1[a];color=white:size=160x90:rate=24:d=1[b];[a][b]concat=n=2:v=1:a=0", "-c:v", "libx264")
	p, err := e.CreateProject("synthetic", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	actor := Actor{Kind: "ui"}
	p, ms, _, err := e.ImportPaths(t.Context(), p.ID, actor, []string{path})
	if err != nil || len(ms) != 1 {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, actor, "", []Op{mustOp("add_clip", map[string]any{"mediaId": ms[0].ID})})
	if err != nil {
		t.Fatal(err)
	}
	body := request("POST", "tasks", `{"projectId":"`+p.ID+`","capability":"scenes","serviceId":"scenes.local","input":{"clipIds":[]}}`, 200)
	var task AITask
	if err = json.Unmarshal([]byte(body), &task); err != nil || task.ID == "" {
		t.Fatal(body)
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		body = request("GET", "tasks/"+task.ID, "", 200)
		if err = json.Unmarshal([]byte(body), &task); err != nil || task.Status == "failed" || task.Cloud {
			t.Fatal(body)
		}
		if task.Status == "done" {
			if !strings.Contains(body, `"cuts":1`) || !strings.Contains(body, `"planId"`) || !strings.Contains(request("GET", "tasks?projectId="+p.ID, "", 200), task.ID) {
				t.Fatal(body)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(body)
}
