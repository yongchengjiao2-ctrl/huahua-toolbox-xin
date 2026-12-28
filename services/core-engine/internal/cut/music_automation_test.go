package cut

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func soundFixture(t *testing.T) *Engine { t.Helper(); return soundFixtureOn(t, testEngine) }

func soundFixtureOn(t *testing.T, open func(*testing.T) *Engine) *Engine {
	t.Helper()
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", "")
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	t.Setenv("HUAHUA_CUT_PREVIEW", "")
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	e := open(t)
	if !e.FFmpeg.Available {
		t.Skip("FFmpeg required")
	}
	return e
}

func TestHH51AutoMusic(t *testing.T) {
	for _, kind := range []string{"lx", "local"} {
		t.Run(kind, func(t *testing.T) {
			e := soundFixture(t)
			dir := t.TempDir()
			path := filepath.Join(dir, "配乐.wav")
			synth(t, e, path, "-f", "lavfi", "-i", "sine=frequency=512:duration=10:sample_rate=48000")
			if kind == "lx" {
				if err := e.Music.setLXFolder(dir); err != nil {
					t.Fatal(err)
				}
			} else if _, err := e.Music.bindPersonal(dir, true); err != nil {
				t.Fatal(err)
			}
			songs := e.Music.Search("配乐", kind, 1, 10).Items
			if len(songs) != 1 || !strings.HasPrefix(songs[0].ID, kind+"_") {
				t.Fatal(songs)
			}
			song := songs[0]
			p := withMedia(t, e, 8)
			p, _, err := e.Do(p.ID, Actor{}, "", []Op{op("add_clip", map[string]string{"mediaId": "ma"})})
			if err != nil {
				t.Fatal(err)
			}
			req := autoSoundRequest{ProjectID: p.ID, Rev: &p.Rev, Mode: "local", IncludeMusic: true}
			var plan struct{ Events []autoSoundEvent }
			if err = json.Unmarshal(autoSoundPost(t, e, "auto-plan", req, 200), &plan); err != nil {
				t.Fatal(err)
			}
			// Mirror ScriptFlow's replacement of a generated cue with the selected song.
			for _, v := range plan.Events {
				if v.Music {
					v.Score = nil
					v.MediaID = ""
					v.LibraryID = song.ID
					v.Name = song.Name
					req.Events = append(req.Events, v)
				}
			}
			if len(req.Events) != 1 {
				t.Fatal(plan)
			}
			cue := req.Events[0]
			req.Events[0].Name = "other"
			autoSoundPost(t, e, "auto-apply", req, 400)
			req.Events[0] = cue
			var result struct {
				Project *Project
				Results []*OpResult
			}
			if err = json.Unmarshal(autoSoundPost(t, e, "auto-apply", req, 200), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Results) != 1 || result.Project.Rev != p.Rev+1 || len(result.Project.Media) != len(p.Media)+1 {
				t.Fatal("batch")
			}
			tr, _, c := result.Project.FindClip(result.Results[0].ClipIDs[0])
			if c == nil || tr.AudioRole != "music" || c.StartUs != cue.TargetUs || c.DurationUs != cue.DurationUs || c.FadeInUs == 0 || c.Volume != cue.Volume {
				t.Fatal("music placement", c)
			}
			m := result.Project.FindMedia(c.MediaID)
			if m == nil || m.Kind != "audio" || m.Path != path || m.DurationUs < 9*Second {
				t.Fatal(m)
			}
			t.Logf("%s: %d us, volume %.2f", kind, c.DurationUs, c.Volume)
			autoSoundPost(t, e, "auto-apply", req, 409)
			undo, _, err := e.Undo(p.ID, Actor{})
			if err != nil || len(undo.Media) != len(p.Media) || len(undo.Tracks) != len(p.Tracks) {
				t.Fatal("undo", err)
			}
			redo, _, err := e.Redo(p.ID, Actor{})
			if err != nil || redo.FindMedia(c.MediaID) == nil {
				t.Fatal("redo", err)
			}
		})
	}
}

func TestHH51LXStaleIndex(t *testing.T) {
	e := soundFixture(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.wav")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(path, testWAV(2), 0600))
	must(e.Music.setLXFolder(dir))
	song := e.Music.Search("demo", "lx", 1, 10).Items[0]
	p := withMedia(t, e, 8)
	p, _, err := e.Do(p.ID, Actor{}, "", []Op{op("add_clip", map[string]string{"mediaId": "ma"})})
	must(err)
	a := autoSoundEvent{Music: true, LibraryID: song.ID, Name: song.Name, DurationUs: Second, Volume: .1}
	a.EventID = "a"
	b := a
	b.EventID = "b"
	b.TargetUs = 2 * Second
	b.LibraryID = "lx_../demo.wav"
	req := autoSoundRequest{ProjectID: p.ID, Rev: &p.Rev, Events: []autoSoundEvent{a, b}}
	autoSoundPost(t, e, "auto-apply", req, 400)
	req.Events = []autoSoundEvent{a}
	req.Events[0].Music = false
	autoSoundPost(t, e, "auto-apply", req, 400)
	req.Events[0] = a
	must(os.WriteFile(path, testWAV(3), 0600))
	autoSoundPost(t, e, "auto-apply", req, 400)
	next := e.Music.lxDownloads(true)[0]
	if next.ID == song.ID {
		t.Fatal("replacement reused stale id")
	}
	req.Events[0].LibraryID = next.ID
	other := t.TempDir()
	must(os.WriteFile(filepath.Join(other, "demo.wav"), testWAV(3), 0600))
	must(e.Music.setLXFolder(other))
	autoSoundPost(t, e, "auto-apply", req, 400)
	current, err := e.GetProject(p.ID)
	must(err)
	if current.Rev != p.Rev || len(current.Media) != len(p.Media) || len(current.Tracks) != len(p.Tracks) {
		t.Fatal("partial update")
	}
}

func TestHH53VisionLocalPlacement(t *testing.T) {
	e := soundFixtureOn(t, openTestEngine)
	dir := t.TempDir()
	sound := filepath.Join(dir, "风声.wav")
	synth(t, e, sound, "-f", "lavfi", "-i", "sine=frequency=800:duration=3")
	if _, err := e.Music.bindPersonal(dir, true); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "action.mp4")
	synth(t, e, src, "-f", "lavfi", "-i", "color=red:s=160x90:r=25:d=3", "-c:v", "libx264")
	p, err := e.CreateProject("vision", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.AddMedia(p.ID, Actor{}, []*Media{{ID: "src", Kind: "video", Path: src, DurationUs: 3 * Second}}); err != nil {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, Actor{}, "", []Op{op("add_clip", map[string]string{"mediaId": "src"})})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != gwPrefix+"/v1/chat/completions" || bytes.Count(b, []byte("data:image/jpeg;base64,")) != 2 || r.Header.Get("X-Cut-Expected-Price") != "500000" {
			t.Error("unexpected vision request")
		}
		writeJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(mustJSON([]soundEvent{{Query: "风声", TargetUs: Second}}))}}}})
	}))
	defer gw.Close()
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "fixture"
	e.AI.catalog = &AICatalog{BillingLocked: true, Capabilities: []AICapability{{ID: "vision", Services: []AIService{{Name: "test", ID: "demo", Cloud: true, Unit: "张", Price: .5}}}}}
	mux := http.NewServeMux()
	(&Server{E: e}).registerSoundVision(func(pattern string, h http.HandlerFunc) { mux.HandleFunc(pattern, h) })
	req := autoSoundRequest{ProjectID: p.ID, Rev: &p.Rev, Mode: "vision"}
	quote := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/cut/sfx/vision-quote", bytes.NewReader(mustJSON(req))))
		return w
	}
	if w := quote(); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	e.AI.catalog.BillingLocked = false
	w := quote()
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &req) != nil || req.QuoteID == "" || calls.Load() != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	e.AI.catalog.BillingLocked = true
	autoSoundPost(t, e, "auto-plan", req, 400)
	if calls.Load() != 0 {
		t.Fatal("frames sent while locked")
	}
	e.AI.catalog.BillingLocked = false
	autoSoundPost(t, e, "auto-plan", req, 400)
	req.QuoteID = ""
	w = quote()
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &req) != nil || req.QuoteID == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	var plan struct{ Events []autoSoundEvent }
	if err = json.Unmarshal(autoSoundPost(t, e, "auto-plan", req, 200), &plan); err != nil {
		t.Fatal(err)
	}
	autoSoundPost(t, e, "auto-plan", req, 400)
	if calls.Load() != 1 || len(plan.Events) != 1 || !strings.HasPrefix(plan.Events[0].LibraryID, "local_") {
		t.Fatal(plan)
	}
	req.Events = plan.Events
	var result struct {
		Project *Project
		Results []*OpResult
	}
	if err = json.Unmarshal(autoSoundPost(t, e, "auto-apply", req, 200), &result); err != nil || len(result.Results) != 1 {
		t.Fatal(err)
	}
	_, _, c := result.Project.FindClip(result.Results[0].ClipIDs[0])
	if c == nil || c.SFXMeta == nil || c.StartUs+c.SFXMeta.SyncUs-c.InUs != Second || result.Project.FindMedia(c.MediaID).Path != sound || calls.Load() != 1 {
		t.Fatal("wrong placement or repeat call")
	}
}
