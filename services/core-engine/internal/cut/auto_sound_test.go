package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func autoSoundPost(t *testing.T, e *Engine, action string, body any, status int) []byte {
	t.Helper()
	mux := http.NewServeMux()
	(&Server{E: e}).registerAutoSound(func(pattern string, h http.HandlerFunc) { mux.HandleFunc(pattern, h) })
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/cut/sfx/"+action, bytes.NewReader(mustJSON(body))))
	if w.Code != status {
		t.Fatalf("%s: %d %s", action, w.Code, w.Body.String())
	}
	return w.Body.Bytes()
}

func TestAutoSoundLibraryBatch(t *testing.T) {
	root := t.TempDir()
	idx := filepath.Join(root, "index.json")
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", idx)
	e := testEngine(t)
	path := filepath.Join(root, "转场.wav")
	synth(t, e, path, "-f", "lavfi", "-i", "sine=frequency=800:duration=1:sample_rate=48000")
	item := map[string]any{"Name": "转场.wav", "FullPath": path, "SourceRoot": root, "RelativePath": "转场.wav", "Extension": ".wav", "Kind": "音效", "DurationSeconds": 1}
	if err := os.WriteFile(idx, mustJSON(map[string]any{"RootPath": root, "Items": []any{item}}), 0600); err != nil {
		t.Fatal(err)
	}
	p := withMedia(t, e, 3, 3, 3)
	p, _, err := e.Do(p.ID, Actor{}, "", []Op{op("add_clip", map[string]string{"mediaId": "ma"}), op("add_clip", map[string]string{"mediaId": "mb"}), op("add_clip", map[string]string{"mediaId": "mc"})})
	if err != nil {
		t.Fatal(err)
	}
	req := map[string]any{"projectId": p.ID, "rev": p.Rev, "mode": "vision"}
	autoSoundPost(t, e, "auto-plan", req, 400)
	req["quoteId"] = "invalid"
	autoSoundPost(t, e, "auto-plan", req, 400)
	req["mode"] = "local"
	var plan struct {
		Rev      int64
		Events   []autoSoundEvent
		Warnings []string
	}
	if err = json.Unmarshal(autoSoundPost(t, e, "auto-plan", req, 200), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Events) != 2 || plan.Events[0].LibraryID == "" || plan.Rev != p.Rev || plan.Events[0].TargetUs != 3*Second {
		t.Fatalf("%+v", plan)
	}
	req["events"] = plan.Events
	plan.Events[0].SyncUs = 700000
	plan.Events[1].MediaID = "missing"
	autoSoundPost(t, e, "auto-apply", req, 400)
	check, _ := e.GetProject(p.ID)
	if check.Rev != p.Rev || len(check.Media) != 3 {
		t.Fatal("partial batch persisted")
	}
	plan.Events[1].MediaID = ""
	var applied struct {
		Project *Project
		Results []*OpResult
		History map[string]any
	}
	if err = json.Unmarshal(autoSoundPost(t, e, "auto-apply", req, 200), &applied); err != nil {
		t.Fatal(err)
	}
	if len(applied.Results) != 2 || len(applied.Project.Media) != 4 || applied.Project.Rev != p.Rev+1 || applied.History == nil {
		t.Fatal("wrong batch result")
	}
	_, _, c := applied.Project.FindClip(applied.Results[0].ClipIDs[0])
	if c.StartUs+c.SFXMeta.SyncUs-c.InUs != 3*Second {
		t.Fatal("lost sync")
	}
	autoSoundPost(t, e, "auto-apply", req, 409)
	autoSoundPost(t, e, "auto-plan", req, 409)
	if cues := e.autoSoundCues(applied.Project, 0, 9*Second, nil); len(cues) != 0 {
		t.Fatal(cues)
	}
	u, _, err := e.Undo(p.ID, Actor{})
	if err != nil || len(u.Media) != 3 || len(u.Tracks) != len(p.Tracks) {
		t.Fatal("undo", err)
	}
	redo, _, err := e.Redo(p.ID, Actor{})
	if err != nil || len(redo.Media) != 4 {
		t.Fatal("redo", err)
	}
	if _, err = os.Stat(redo.FindMedia(c.MediaID).Path); err != nil {
		t.Fatal(err)
	}
}

func TestAutoSoundCues(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 12)
	e.updateAnalysis(p.ID, "ma", func(m *MediaAnalysis) { m.Shots = []Shot{{InUs: 4 * Second, OutUs: 6 * Second, Desc: "推门"}} })
	p.MainTrack().Clips = []*Clip{{Kind: "video", MediaID: "ma", InUs: 2 * Second, Speed: 2, DurationUs: 5 * Second}, {Kind: "image", StartUs: 7 * Second, DurationUs: Second}}
	p.Tracks = append(p.Tracks, &Track{Clips: []*Clip{{Kind: "caption", StartUs: Second, DurationUs: Second, Text: "脚步"}, {Kind: "text", StartUs: 3 * Second, DurationUs: Second, Text: "打雷"}}})
	cues := e.autoSoundCues(p, Second, 8*Second, nil)
	if len(cues) != 2 || cues[0].TargetUs != Second || cues[0].Query != "开门" || cues[0].Volume >= .5 || cues[1].Query != "雷声" {
		t.Fatal(cues)
	}
	cues = e.autoSoundCues(p, Second, 3*Second, []soundEvent{{TargetUs: Second, Query: "雨声"}})
	if len(cues) != 1 || cues[0].Query != "雨声" || cues[0].DurationUs != 2*Second {
		t.Fatal(cues)
	}
	p.Media = append(p.Media, &Media{ID: "fx", Kind: "audio", DurationUs: Second})
	if !e.matchAutoSound(p, &cues[0], map[string]sfxNote{"fx": {Description: "下雨", SyncUs: 123}}, nil, map[string]int{}) || cues[0].MediaID != "fx" || cues[0].SyncUs != 123 {
		t.Fatal(cues)
	}
}

func TestAutoSoundStoryboardAndMotion(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 8)
	p.MainTrack().Clips = []*Clip{{Kind: "video", MediaID: "ma", DurationUs: 8 * Second, Keyframes: []Keyframe{{Property: "scale", Value: 1, AtUs: 5 * Second}, {Property: "scale", Value: 1.5, AtUs: 5500000}}}}
	if err := e.saveSB(&Storyboard{ProjectID: p.ID, Rows: []*SBRow{{Visual: "窗外下雨", Pick: &SBPick{MediaID: "ma", InUs: Second, OutUs: 3 * Second}}}}); err != nil {
		t.Fatal(err)
	}
	cues := e.autoSoundCues(p, 0, 8*Second, nil)
	if len(cues) != 2 || cues[0].Query != "雨声" || cues[0].TargetUs != Second || cues[1].TargetUs != 5500000 || cues[1].Query != "转场" {
		t.Fatal(cues)
	}
}

func TestAutoSoundLockedAndManual(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 5)
	p, _ = e.GetProject(p.ID)
	p.Media = append(p.Media, &Media{ID: "fx", Kind: "audio", DurationUs: Second})
	locked := &Track{ID: "lock", Kind: TrackAudio, AudioRole: "sfx", Locked: true, Clips: []*Clip{{ID: "manual", StartUs: Second, DurationUs: Second}}}
	p.Tracks = append(p.Tracks, locked)
	p.MainTrack().Clips = []*Clip{{Kind: "video", DurationUs: 5 * Second}}
	v := autoSoundEvent{soundEvent: soundEvent{EventID: "test", TargetUs: Second}, MediaID: "fx", DurationUs: Second, Volume: .4}
	if _, _, err := e.applyAutoSound(context.Background(), p, []autoSoundEvent{v}); err == nil {
		t.Fatal("manual collision")
	}
	v.TargetUs = 3 * Second
	out, res, err := e.applyAutoSound(context.Background(), p, []autoSoundEvent{v})
	if err != nil || res[0].TrackID == "lock" || len(out.FindTrack("lock").Clips) != 1 {
		t.Fatal(err)
	}
}
