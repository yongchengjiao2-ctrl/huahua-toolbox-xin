package cut

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestHH49BatchLifecycle(t *testing.T) {
	for _, mode := range []string{"commit", "cancel", "invalid", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			e := testEngine(t)
			p := withMedia(t, e, 1)
			before, _ := e.GetProject(p.ID)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			events, unsubscribe := e.Hub.Subscribe()
			defer unsubscribe()
			ops := []Op{op("add_clip", map[string]any{"mediaId": "ma"}), op("add_clip", map[string]any{"mediaId": "ma"})}
			if mode == "invalid" {
				ops[1].Type = "missing"
			}
			done := make(chan error, 1)
			go func() { _, _, err := e.doMCPBatch(ctx, p.ID, Actor{Kind: "mcp"}, "batch", ops); done <- err }()
			var batch string
			next := func() Event {
				t.Helper()
				for {
					select {
					case raw := <-events:
						var ev Event
						if err := json.Unmarshal(raw, &ev); err != nil {
							t.Fatal(err)
						}
						if ev.Type == "plan" || ev.Type == "plan.step" {
							continue // 计划卡进度和光标移动，不代表时间线有变化
						}
						return ev
					case <-time.After(3 * time.Second):
						t.Fatal("missing event")
						return Event{}
					}
				}
			}
			for i := 1; i <= 2; i++ {
				ev := next()
				if ev.Type != "mcp.step" {
					t.Fatal(ev.Type)
				}
				data := ev.Data.(map[string]any)
				if i == 1 {
					batch = data["batch"].(string)
				}
				if batch == "" || data["batch"] != batch || data["index"] != float64(i) {
					t.Fatal(data)
				}
				var patch planPatch
				raw, _ := json.Marshal(data["patch"])
				if json.Unmarshal(raw, &patch) != nil || patch.Base != before.Rev || len(patch.Tracks[before.MainTrack().ID].Clips) != i {
					t.Fatal(string(raw))
				}
				live, _ := e.GetProject(p.ID)
				if live.Rev != before.Rev || len(live.MainTrack().Clips) != 0 {
					t.Fatal("preview escaped")
				}
				if mode == "cancel" {
					cancel()
					break
				}
				if mode == "invalid" {
					break
				}
				if mode == "conflict" {
					if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "rename", []Op{op("set_project", map[string]any{"name": "preserve"})}); err != nil {
						t.Fatal(err)
					}
					if next().Type != "project.changed" {
						t.Fatal("missing UI edit")
					}
					break
				}
			}
			err := <-done
			last := next()
			if mode == "commit" {
				if err != nil || last.Type != "project.changed" || last.Rev != before.Rev+1 {
					t.Fatal(err, last)
				}
				if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
					t.Fatal(err)
				}
			} else if err == nil || last.Type != "mcp.cancel" || last.Data != batch {
				t.Fatal(err, last)
			}
			live, _ := e.GetProject(p.ID)
			if len(live.MainTrack().Clips) != 0 || mode == "conflict" && live.Name != "preserve" {
				t.Fatal("unexpected edit")
			}
		})
	}
}

// Set HH49_UI to the absolute path of the built huahua-cut-ui dist directory.
func TestHH50Browser(t *testing.T) {
	for _, mode := range []string{"published", "hidden"} {
		t.Run(mode, func(t *testing.T) { runHH50Browser(t, mode) })
	}
}
func runHH50Browser(t *testing.T, mode string) {
	dir := os.Getenv("HH49_UI")
	if dir == "" {
		t.Skip("set HH49_UI to run isolated Chromium")
	}
	t.Setenv("HUAHUA_CUT_CLOUD_TOKEN", "")
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", t.TempDir())
	e := testEngine(t)
	p, err := e.CreateProject("HH50", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetActive(p.ID); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(e, "fixture50", dir).Handler())
	defer srv.Close()
	cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/hh50_mcp.py", srv.URL, p.ID, mode)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	live, err := e.GetProject(p.ID)
	if err != nil || live.Rev != p.Rev+7 {
		t.Fatal("unexpected final revision", err)
	}
}
