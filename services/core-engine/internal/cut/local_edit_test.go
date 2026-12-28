package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func localEditRequest(t *testing.T, h http.Handler, path string, in any, want int) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", path, bytes.NewReader(raw))
	r.Header.Set("X-Cut-Token", "fixture")
	r.Header.Set("Accept", cutjob.StreamType)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]any
	if w.Code != want || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("want %d got %d: %s", want, w.Code, w.Body.String())
	}
	return out
}

func TestLocalEditCaptionApproval(t *testing.T) {
	e := openTestEngine(t)
	e.UpdateSettings(Settings{RequirePlanApproval: false})
	p, _ := e.CreateProject("fixture", "16:9")
	h := NewServer(e, "fixture", "").Handler()
	path := "/api/cut/projects/" + p.ID + "/local-edit"
	in := map[string]any{"kind": "caption", "revision": p.Rev, "text": "花花工具箱", "atUs": Second}
	r := httptest.NewRequest("POST", path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("missing authorization")
	}
	localEditRequest(t, h, path, map[string]any{"kind": "caption", "revision": p.Rev, "text": " "}, 400)
	localEditRequest(t, h, path, map[string]any{"kind": "caption", "text": "x"}, 409)
	localEditRequest(t, h, path, map[string]any{"kind": "paid", "revision": p.Rev}, 400)
	id := localEditRequest(t, h, path, in, 200)["planId"].(string)
	stale := localEditRequest(t, h, path, in, 200)["planId"].(string)
	pl, _ := e.GetPlan(id)
	before, _ := e.GetProject(p.ID)
	if !pl.Manual || !pl.NeedsApproval || pl.Status != "pending" || before.Rev != p.Rev || before.DurationUs() != 0 || len(pl.Marks) != 1 {
		t.Fatalf("not preview: %+v", pl)
	}
	if err := e.ApprovePlan(id, 1, 20); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, id)
	after, _ := e.GetProject(p.ID)
	found := false
	for _, tr := range after.Tracks {
		for _, c := range tr.Clips {
			if c.Text == "花花工具箱" && c.StartUs == Second && c.DurationUs == 3*Second {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("caption not applied")
	}
	if e.ApprovePlan(stale, 1, 20) == nil {
		t.Fatal("stale preview approved")
	}
	localEditRequest(t, h, path, in, 409)
	if err := e.UndoPlan(id, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	undone, _ := e.GetProject(p.ID)
	if undone.DurationUs() != 0 {
		t.Fatal("undo")
	}
}

func TestLocalEditScenes(t *testing.T) {
	e := openTestEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg required")
	}
	src := filepath.Join(t.TempDir(), "scene.mp4")
	cmd := exec.Command(e.FFmpeg.FFmpegPath, "-loglevel", "error", "-f", "lavfi", "-i", "color=black:s=320x240:r=25:d=1", "-f", "lavfi", "-i", "color=white:s=320x240:r=25:d=2", "-f", "lavfi", "-i", "color=black:s=320x240:r=25:d=3", "-filter_complex", "concat=n=3:v=1:a=0", "-c:v", "libx264", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	p, _ := e.CreateProject("fixture", "16:9")
	actor := Actor{Kind: "ui"}
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, actor, []string{src})
	if err != nil || len(added) != 1 {
		t.Fatal(err)
	}
	_, err = e.AddMedia(p.ID, actor, []*Media{{ID: "audio", Kind: "audio", Name: "对白", DurationUs: 6 * Second}})
	if err != nil {
		t.Fatal(err)
	}
	p, res, err := e.Do(p.ID, actor, "", []Op{op("add_clip", map[string]any{"mediaId": added[0].ID}), op("add_clip", map[string]any{"mediaId": "audio"})})
	if err != nil {
		t.Fatal(err)
	}
	e.UpdateSettings(Settings{RequirePlanApproval: false})
	h := NewServer(e, "fixture", "").Handler()
	path := "/api/cut/projects/" + p.ID + "/local-edit"
	in := map[string]any{"kind": "scenes", "revision": p.Rev, "clipIds": []string{res[1].ClipIDs[0]}}
	localEditRequest(t, h, path, in, 400)
	in["clipIds"] = []string{res[0].ClipIDs[0], "invalid"}
	localEditRequest(t, h, path, in, 400)
	in["clipIds"] = []string{res[0].ClipIDs[0]}
	out := localEditRequest(t, h, path, in, 200)
	if out["cuts"] != float64(2) || out["audioCuts"] != float64(2) {
		t.Fatalf("unexpected cuts %v", out)
	}
	id := out["planId"].(string)
	pl, _ := e.GetPlan(id)
	before, _ := e.GetProject(p.ID)
	if before.Rev != p.Rev || !pl.Manual || !pl.NeedsApproval || len(pl.Steps) != 4 {
		t.Fatal("requires approval")
	}
	if err := e.ApprovePlan(id, 2, 20); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, id)
	after, _ := e.GetProject(p.ID)
	clips := after.MainTrack().Clips
	if len(clips) != 3 || clips[1].StartUs != Second || clips[2].StartUs != 3*Second || after.DurationUs() != 6*Second {
		t.Fatalf("wrong positions %+v", clips)
	}
	in["revision"] = after.Rev
	in["clipIds"] = []string{clips[0].ID}
	if x := localEditRequest(t, h, path, in, 200); x["planId"] != nil || x["message"] == nil {
		t.Fatalf("invented cuts: %v", x)
	}
	if err := e.UndoPlan(id, actor); err != nil {
		t.Fatal(err)
	}
	undone, _ := e.GetProject(p.ID)
	if len(undone.MainTrack().Clips) != 1 {
		t.Fatal("undo")
	}
}

func TestLocalEditCloudErrors(t *testing.T) {
	e := openTestEngine(t)
	p := withMedia(t, e, 4)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	turn := &agentTurn{Instruction: "在第2秒分割", Hash: "old", Owner: "fixture", Project: p.ID, Rev: p.Rev}
	h := e.AI
	h.mu.Lock()
	var input cutjob.Input
	features := []string{"cut.agent"}
	var calls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ref publishedID
		_ = json.NewDecoder(r.Body).Decode(&ref)
		switch r.URL.Path {
		case gwPrefix + "/task-input":
			writeJSON(w, 200, map[string]any{"projectId": p.ID, "revision": p.Rev, "features": features, "inputHash": cutjob.Hash(input)})
		case gwPrefix + "/task-progress":
			writeJSON(w, 200, map[string]any{"events": []any{map[string]any{"taskId": "partial", "projectId": p.ID, "state": "failed", "error": agentFailure("agent_invalid_stream").Error()}}})
		case gwPrefix + "/task-run":
			calls.Add(1)
			if ref.Task == "partial" {
				_, s := cutjob.NewStream(r.Context(), w, "partial")
				s.Push(cutjob.Action{Kind: "split", ClipID: input.Clips[0].ID, At: 2 * Second})
				s.End(nil, agentFailure("agent_invalid_stream"))
				return
			}
			if ref.Task == "invalid" || ref.Task == "stale" {
				result := cutjob.Output{Task: ref.Task, Project: p.ID, Rev: p.Rev, InputHash: cutjob.Hash(input), Result: cutjob.Result{Feature: "cut.agent", Edit: &cutjob.Edit{ClipID: "missing", To: 1}}}
				if ref.Task == "stale" {
					result.Rev++
				}
				writeJSON(w, 200, result)
				return
			}
			writeJSON(w, agentFailure(ref.Task).status, map[string]string{"error": "unsafe diagnostic", "code": ref.Task})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()
	h.CloudURL = mock.URL
	h.CloudTok = "fixture"
	v := hh55Release(false)
	c := h.releaseLocked()
	c.data = &v
	c.gatewayReady = true
	c.offline = false
	h.cloudUser = &CloudUser{ID: "fixture"}
	h.catalog = &AICatalog{}
	h.mu.Unlock()

	input, err = e.turnInput(context.Background(), p, features, turn)
	if err != nil {
		t.Fatal(err)
	}

	srv := NewServer(e, "fixture", "").Handler()
	for task, want := range map[string]int{"agent_empty_body": 502, "agent_invalid_stream": 502, "agent_invalid_response": 502, "agent_invalid_tool": 502, "agent_invalid_action": 422, "agent_no_action": 422, "agent_shots_required": 422, "invalid": 422, "stale": 409} {
		out := localEditRequest(t, srv, "/api/cut/task-run", publishedID{Task: task, Project: p.ID, Agent: turn}, want)
		if task == "stale" {
			if out["error"] != errChanged.Error() {
				t.Fatal(out)
			}
			continue
		}
		if task == "invalid" {
			task = "agent_invalid_action"
		}
		if out["code"] != task || strings.Contains(out["error"].(string), "unsafe") || out["error"] == errChanged.Error() {
			t.Fatal(out)
		}
	}
	// A partial action is not an executable result. Only task progress
	// may report the terminal reason after NDJSON headers have been sent.
	raw, _ := json.Marshal(publishedID{Task: "partial", Project: p.ID, Agent: turn})
	req := httptest.NewRequest("POST", "/api/cut/task-run", bytes.NewReader(raw))
	req.Header.Set("X-Cut-Token", "fixture")
	req.Header.Set("Accept", cutjob.StreamType)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "预览已撤回") || strings.Contains(w.Body.String(), `"final"`) {
		t.Fatal(w.Body.String())
	}
	req = httptest.NewRequest("GET", "/api/cut/task-progress?projectId="+p.ID, nil)
	req.Header.Set("X-Cut-Token", "fixture")
	w = httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), agentFailure("agent_invalid_stream").Error()) {
		t.Fatal(w.Body.String())
	}
	h.mu.Lock()
	h.catalog.BillingLocked = true
	h.mu.Unlock()
	localEditRequest(t, srv, "/api/cut/task-run", publishedID{Task: "invalid", Project: p.ID, Agent: turn}, 409)
	if calls.Load() != 10 {
		t.Fatalf("rerun or bypass %d", calls.Load())
	}
}

func TestLocalEditSceneFilter(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg required")
	}
	for _, tc := range []struct {
		name, src string
		want      int64
	}{
		{"static", "color=black:s=320x180:r=25:d=4", 0},
		{"flash", "color=black:s=320x180:r=25:d=4,drawbox=enable='between(n,40,42)':color=white:t=fill", 0},
		{"fade", "color=white:s=320x180:r=25:d=4,fade=t=in:st=1:d=0.5,fade=t=out:st=2:d=1", 0},
		{"subtle", "color=0x183956:s=320x180:r=25:d=4,drawbox=enable='gte(n,50)':color=0x0c5149:t=fill", 2 * Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cuts, err := dialogueCuts(context.Background(), e, []string{"-f", "lavfi", "-i", tc.src})
			if err != nil || tc.want == 0 && len(cuts) != 0 || tc.want != 0 && (len(cuts) != 1 || cuts[0] != tc.want) {
				t.Fatalf("cuts=%v err=%v", cuts, err)
			}
		})
	}
}
