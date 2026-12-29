package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestSoundOrigin(t *testing.T) {
	for _, origin := range []string{"http://localhost.invalid", "http://127.0.0.1.invalid", "https://cut.huahua.local.invalid", "http://localhost@evil.test"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Origin", origin)
		if sameOrigin(r) {
			t.Fatal(origin)
		}
	}
}
func TestSoundVisionOnce(t *testing.T) {
	e := openTestEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg")
	}
	src := filepath.Join(t.TempDir(), "action.mp4")
	synth(t, e, src, "-f", "lavfi", "-i", "color=red:s=160x90:r=25:d=3", "-c:v", "libx264")
	p := NewProject("action", "16:9")
	p.Media = []*Media{{ID: "src", Kind: "video", Path: src, DurationUs: 3 * Second}}
	p.Tracks[1].Clips = []*Clip{{ID: "c", Kind: "video", MediaID: "src", Speed: 1, DurationUs: 3 * Second, Transform: Transform{Scale: 1, Opacity: 1}}}
	e.projects[p.ID] = p
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer demo" || r.URL.Path != gwPrefix+"/v1/chat/completions" || bytes.Count(b, []byte("data:image/jpeg;base64,")) != 2 {
			t.Error("unexpected vision request")
		}
		writeJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(mustJSON([]soundEvent{{Query: "风声", TargetUs: Second}, {Query: "雨", TargetUs: 5 * Second}}))}}}})
	}))
	defer gw.Close()
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "demo"
	e.AI.catalog = &AICatalog{Capabilities: []AICapability{{ID: "vision", Services: []AIService{{Name: "测试", ID: "demo", Cloud: true, Unit: "张", Price: .5}}}}}
	mux := http.NewServeMux()
	(&Server{E: e}).registerSoundVision(func(pattern string, h http.HandlerFunc) { mux.HandleFunc(pattern, h) })
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/cut/sfx/vision-quote", bytes.NewReader(mustJSON(autoSoundRequest{ProjectID: p.ID, Rev: &p.Rev}))))
	var q struct {
		QuoteID         string
		EstimatedPoints float64
	}
	if json.Unmarshal(w.Body.Bytes(), &q) != nil || q.EstimatedPoints != 1 {
		t.Fatal(w.Body.String())
	}
	ctx, err := e.consumeSoundQuote(context.Background(), p, 0, p.DurationUs(), q.QuoteID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.consumeSoundQuote(context.Background(), p, 0, p.DurationUs(), q.QuoteID); err == nil {
		t.Fatal("quote replay")
	}
	events, err := e.sfxVisionEvents(ctx, p, 0, p.DurationUs())
	if err != nil || len(events) != 1 || events[0].Query != "风声" {
		t.Fatal(events, err)
	}
}
