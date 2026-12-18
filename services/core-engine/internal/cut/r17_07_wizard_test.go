package cut

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/planquote"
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
	release.Plans = append(release.Plans, catalog.ClientPlan{
		FeatureID: "cut.agent", Name: "独立对话", PlanID: "chat07", PlanName: "对话", Hash: "chat07",
		Rates: []catalog.PublicRate{{FeatureID: "cut.agent", Unit: "次", Micros: 7000000}},
	})
	for _, audio := range []struct {
		feature, id, name string
		price             int64
	}{
		{"cut.tts", "voiceA", "音色甲", 125000},
		{"cut.tts", "voiceB", "音色乙", 375000},
		{"cut.sfx.text", "soundA", "拟音", 250000},
		{"cut.sfx.text", "soundB", "环境声", 750000},
	} {
		release.Plans = append(release.Plans, catalog.ClientPlan{
			FeatureID: audio.feature, Name: "声音", SkillID: audio.id, PlanID: audio.id, PlanName: audio.name, Hash: audio.id, Category: audio.name,
			Rates:   []catalog.PublicRate{{FeatureID: audio.feature, Unit: "秒", Micros: audio.price}},
			Pricing: &catalog.PlanPricing{Unit: "second", SecondMicros: audio.price, Basis: "output", Rounding: "exact"},
		})
	}
	for i, p := range release.Plans {
		if p.FeatureID == "cut.tts" {
			release.Plans[i].VoiceID = p.PlanID
		}
	}
	release.Version = release.Digest()
	var mu sync.Mutex
	points, price := 100, 4000000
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
			if points < 0 {
				http.Error(w, "fixture offline", 503)
				return
			}
			writeJSON(w, 200, map[string]int{"points": points})
		case "/task-progress":
			writeJSON(w, 200, map[string]any{"events": []int{}, "cursor": 0})
		case "/task-quotes":
			var req struct {
				Hash       string
				Characters int64
			}
			if json.Unmarshal(raw, &req) == nil && (req.Hash == "voiceA" || req.Hash == "voiceB") {
				if req.Characters != 4 || strings.Contains(string(raw), "双色剧本") {
					t.Errorf("unexpected TTS quote metadata: characters=%d", req.Characters)
				}
				for _, p := range release.Plans {
					if p.Hash != req.Hash {
						continue
					}
					line, err := planquote.Base(*p.Pricing, planquote.Dimensions{FeatureID: p.FeatureID, Characters: req.Characters})
					if err != nil {
						t.Error(err)
						http.Error(w, "bad estimate", 400)
						return
					}
					line.FeatureID, line.SkillID, line.Category, line.VoiceID = p.FeatureID, p.PlanID, p.Category, p.VoiceID
					writeJSON(w, 200, planquote.TaskQuote{QuoteID: p.Hash, RequestDigest: strings.Repeat("e", 64), ExpiresAt: time.Now().Add(time.Minute), Final: line.Final, Lines: []planquote.TaskLine{line, {Kind: "included", FeatureID: p.FeatureID}}})
					return
				}
			}
			if strings.Contains(string(raw), "chat07") {
				if strings.Contains(string(raw), "对白") {
					t.Error("chat text leaked to quote")
				}
				writeJSON(w, 200, map[string]any{"quoteId": "chat", "requestDigest": "chat", "finalMicros": 7000000, "expiresAt": time.Now().Add(time.Minute), "lines": []any{map[string]any{"units": 1, "unit": "次", "finalMicros": 7000000}}})
				return
			}
			if json.Unmarshal(raw, &quote) != nil || quote.InputHash == "" || quote.Images != 2 || strings.Contains(string(raw), "蓝") {
				t.Error("invalid quote metadata")
			}
			writeJSON(w, 200, map[string]any{"quoteId": "quote", "requestDigest": "bound", "finalMicros": price, "expiresAt": time.Now().Add(time.Minute), "lines": []any{map[string]any{"units": 2, "unit": "张", "finalMicros": 2000000}, map[string]any{"units": 1, "unit": "次", "finalMicros": price - 2000000}}})
		case "/task-confirmations":
			if points != 100 || price != 3000000 || confirmed || !strings.Contains(string(raw), "3000000") || !strings.Contains(string(raw), "bound") {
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
	if _, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "test chat", []Op{op("add_text", map[string]any{"text": "对白", "durationUs": 3 * Second})}); err != nil {
		t.Fatal(err)
	}
	e.AI.mu.Lock()
	e.AI.cloudUser = &CloudUser{ID: "user", Username: "test"}
	e.AI.mu.Unlock()
	mux := http.NewServeMux()
	mux.Handle("/", NewServer(e, "fixture07", ui).Handler())
	mux.HandleFunc("POST /fixture07/{state}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Cut-Token") != "fixture07" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.PathValue("state") {
		case "unknown":
			points = -1
		case "clear":
			points = 100
			if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
				http.Error(w, "undo", 500)
				return
			}
		case "zero":
			points = 0
		case "ready":
			points = 100
		case "change":
			price = 3000000
		default:
			http.NotFound(w, r)
			return
		}
		writeJSON(w, 200, map[string]any{"confirmed": confirmed, "runs": runs})
	})
	srv := httptest.NewServer(mux)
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
