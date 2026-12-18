package cut

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestR1707Wizard(t *testing.T) {
	ui, out := os.Getenv("HH49_UI"), os.Getenv("R17_07_OUT")
	if ui == "" || out == "" {
		t.Skip("run scripts/r17_07.ps1")
	}
	proof := out + "-wizard"
	if err := os.Mkdir(proof, 0700); err != nil {
		t.Fatal(err)
	}
	features := []string{"cut.vision", "cut.copywrite"}
	plan := catalog.ClientPlan{FeatureID: features[1], Name: "智能粗剪", PlanID: "rough07", PlanName: "双素材粗剪", Hash: "rough07", Rates: []catalog.PublicRate{{FeatureID: features[0], Unit: "张", Micros: 1000000}, {FeatureID: features[1], Unit: "次", Micros: 1000000}}}
	release := catalog.ClientRelease{AppID: "cut", Schema: 1, Revision: 1, Plans: []catalog.ClientPlan{plan}}
	release.Version = release.Digest()
	var mu sync.Mutex
	var result cutjob.Output
	var quote struct {
		ProjectID, InputHash string
		ProjectRev, Images   int64
	}
	confirmed, runs, applied := false, 0, false
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		switch strings.TrimPrefix(r.URL.Path, gwPrefix) {
		case "/client-config":
			writeJSON(w, 200, release)
		case "/ai/catalog":
			writeJSON(w, 200, AICatalog{Version: "local"})
		case "/v1/balance":
			writeJSON(w, 200, map[string]int{"points": 50})
		case "/task-progress":
			writeJSON(w, 200, map[string]any{"events": []int{}, "cursor": 0})
		case "/task-quotes":
			if json.Unmarshal(raw, &quote) != nil || quote.InputHash == "" || quote.Images != 2 || strings.Contains(string(raw), "蓝") {
				t.Error("invalid quote metadata")
			}
			writeJSON(w, 200, map[string]any{"quoteId": "quote", "requestDigest": "bound", "finalMicros": 3000000, "expiresAt": time.Now().Add(time.Minute), "lines": []any{map[string]any{"units": 2, "unit": "张", "finalMicros": 2000000}, map[string]any{"units": 1, "unit": "次", "finalMicros": 1000000}}})
		case "/task-confirmations":
			if !strings.Contains(string(raw), "3000000") || !strings.Contains(string(raw), "bound") {
				t.Error("confirmation mismatch")
			}
			confirmed = true
			writeJSON(w, 200, map[string]any{"taskId": "task07", "confirmedMicros": 3000000})
		case "/task-input":
			writeJSON(w, 200, map[string]any{"projectId": quote.ProjectID, "revision": quote.ProjectRev, "inputHash": quote.InputHash, "features": features})
		case "/task-run":
			runs++
			var req cutjob.Request
			if !confirmed || json.Unmarshal(raw, &req) != nil || req.Task != "task07" || cutjob.Hash(req.Input) != quote.InputHash || !strings.Contains(req.Input.Script, "双色剧本") || !strings.Contains(req.Input.Script, "先蓝后红") || len(req.Input.Frames) != 2 || len(req.Input.FrameRefs) != 2 || req.Input.FrameRefs[0].MediaID == req.Input.FrameRefs[1].MediaID || !req.Input.ValidFrames() {
				t.Errorf("bad execution input frames=%v script=%s", req.Input.FrameRefs, req.Input.Script)
			}
			result = cutjob.Output{Task: req.Task, Project: quote.ProjectID, Rev: quote.ProjectRev, InputHash: quote.InputHash, Result: cutjob.Result{Feature: features[1], Edit: &cutjob.Edit{Cuts: []cutjob.Cut{{MediaID: "blue", Duration: 2 * Second, Caption: "蓝"}, {MediaID: "red", Duration: Second, Caption: "红"}}}}}
			writeJSON(w, 200, result)
		case "/task-result":
			writeJSON(w, 200, result)
		case "/task-applied":
			applied = true
			writeJSON(w, 200, map[string]bool{"applied": true})
		default:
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
	p, err := e.CreateProject("R320", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"red", "blue"} {
		path := filepath.Join(t.TempDir(), id+".mp4")
		synth(t, e, path, "-f", "lavfi", "-i", "color="+id+":s=160x120:r=25:d=6", "-c:v", "libx264", "-pix_fmt", "yuv420p")
		p, err = e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: id, Name: id, Path: path, Kind: "video", DurationUs: 6 * Second}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = e.SetActive(p.ID); err != nil {
		t.Fatal(err)
	}
	e.AI.mu.Lock()
	e.AI.cloudUser = &CloudUser{ID: "user", Username: "test"}
	e.AI.mu.Unlock()
	srv := httptest.NewServer(NewServer(e, "fixture07", ui).Handler())
	defer srv.Close()
	cmd := exec.Command("python", "-B", "-X", "utf8", "testdata/r17_07_wizard.py", srv.URL, p.ID, proof)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	got, err := e.GetProject(p.ID)
	if err != nil || runs != 1 || !applied || got.Script != "双色剧本" || got.DurationUs() != 3*Second || len(got.MainTrack().Clips) != 2 || got.MainTrack().Clips[0].MediaID != "blue" || got.MainTrack().Clips[1].MediaID != "red" {
		t.Fatal("timeline or execution mismatch")
	}
	captions := 0
	for _, track := range got.Tracks {
		for _, clip := range track.Clips {
			if clip.Text == "蓝" && clip.StartUs == 0 || clip.Text == "红" && clip.StartUs == 2*Second {
				captions++
			}
		}
	}
	if captions != 2 {
		t.Fatal("caption mismatch")
	}
}
