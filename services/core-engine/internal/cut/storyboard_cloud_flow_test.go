package cut

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// In-process gateway fixture. No provider account, credentials or billing store.
func TestCloudEditOfflineFlow(t *testing.T) {
	var calls atomic.Int32
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case gwPrefix + "/v1/audio/transcriptions":
			if r.FormValue("model") != "test.asr" {
				t.Error("unexpected ASR route")
			}
			json.NewEncoder(w).Encode(map[string]any{"text": "快走", "segments": []any{map[string]any{"text": "快走", "start": 0.1, "end": 1.9}}})
		case gwPrefix + "/v1/chat/completions":
			var req struct {
				Model    string
				Messages []struct{ Content any }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) < 2 {
				http.Error(w, "bad messages", 400)
				return
			}
			sys, _ := req.Messages[0].Content.(string)
			user, _ := req.Messages[1].Content.(string)
			if !strings.Contains(sys, "视频剪辑助理") && req.Model != "test.copywrite" {
				t.Errorf("wrong script route: %s", req.Model)
			}
			var answer string
			switch {
			case strings.Contains(sys, "视频剪辑助理"):
				if req.Model != "test.vision" || len(req.Messages[1].Content.([]any)) != 3 {
					t.Error("expected two frames")
				}
				answer = `[{"i":1,"desc":"人物讲话"},{"i":2,"desc":"沿街奔跑"}]`
			case strings.Contains(sys, "分镜师"):
				if !strings.Contains(user, "保留表情") {
					t.Error("missing direction")
				}
				answer = `[{"text":"快走","visual":"人物讲话","sec":2},{"text":"出发寻找线索","visual":"沿街奔跑","sec":2}]`
			case strings.Contains(sys, "视频剪辑师"):
				if !strings.Contains(user, "保留表情") || !strings.Contains(user, "沿街奔跑") {
					t.Error("missing visual context")
				}
				answer = `[{"row":1,"best":"S2"}]`
			default:
				http.Error(w, "unexpected call", 500)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer svc.Close()
	t.Setenv("HUAHUA_CUT_CLOUD_URL", svc.URL)
	e := openTestEngine(t)
	e.Settings.Pace = 50
	p, _ := e.CreateProject("云端模拟", "16:9")
	video := filepath.Join(t.TempDir(), "shots.mp4")
	synth(t, e, video, "-f", "lavfi", "-i", "color=c=red:s=160x284:r=25:d=3", "-f", "lavfi", "-i", "color=c=blue:s=160x284:r=25:d=3", "-f", "lavfi", "-i", "sine=f=300:d=6", "-filter_complex", "[0][1]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-map", "2:a", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-shortest")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, _, _, err := e.ImportPaths(ctx, p.ID, Actor{Kind: "ui"}, []string{video}); err != nil {
		t.Fatal(err)
	}
	setLocked := func(lock bool) {
		cat := &AICatalog{BillingLocked: lock}
		for _, id := range []string{"vision", "asr", "agent", "copywrite"} {
			cat.Capabilities = append(cat.Capabilities, AICapability{ID: id, Services: []AIService{{ID: "test." + id, Cloud: true}}})
		}
		e.AI.mu.Lock()
		e.AI.CloudTok = "local-test-session"
		e.AI.catalog = cat
		e.AI.mu.Unlock()
	}
	opts := BuildOptions{Script: "快走\n出发寻找线索", EditPrompt: "保留表情", SoundMode: "local", Template: "vlog", UseAI: true}
	setLocked(true)
	if _, err := e.StartAnalysis(p.ID, nil, true); err == nil {
		t.Fatal("analysis bypassed lock")
	}
	if _, err := e.BuildStoryboard(ctx, p.ID, opts); err == nil {
		t.Fatal("storyboard bypassed lock")
	}
	if calls.Load() != 0 {
		t.Fatal("locked request reached gateway")
	}
	setLocked(false)
	if _, err := e.StartAnalysis(p.ID, nil, true); err != nil {
		t.Fatal(err)
	}
	an, err := e.WaitAnalysis(ctx, p.ID)
	if err != nil || len(an.Media) != 1 || an.Media[0].Status != "done" || an.Cost != 0 {
		t.Fatalf("analysis: %v %+v", err, an.Media[0])
	}
	sb, err := e.BuildStoryboard(ctx, p.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	if sb.Cost != 0 || len(sb.Rows) != 2 || sb.Rows[0].Kind != "talk" || sb.Rows[1].Pick.InUs < 3*Second || calls.Load() != 4 {
		t.Fatal("unexpected output", sb, calls.Load())
	}
	plan, _, err := e.GenerateRoughCut(ctx, p.ID, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	current, _ := e.GetProject(p.ID)
	if len(current.MainTrack().Clips) != 2 {
		t.Fatal("rough cut missing clips")
	}
}
