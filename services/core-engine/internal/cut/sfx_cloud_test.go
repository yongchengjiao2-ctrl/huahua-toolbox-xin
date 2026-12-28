package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestSFXCloudRecovery(t *testing.T) {
	e := openTestEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg")
	}
	p, err := e.CreateProject("测试", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sine.wav")
	synth(t, e, path, "-f", "lavfi", "-i", "sine=duration=1")
	wav, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var posts, gets atomic.Int32
	var ready atomic.Bool
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 切换账号（CloudTok = "other"）后，引擎用新账号令牌重新读取目录是正确行为；
		// 计费相关的 sfx 请求仍必须带原账号令牌。
		if r.Header.Get("Authorization") != "Bearer test" && r.URL.Path != "/api/v1/cut/ai/catalog" {
			t.Error("auth", r.Method, r.URL.Path)
		}
		var in map[string]any
		if r.Method == "POST" {
			if json.NewDecoder(r.Body).Decode(&in) != nil || len(in) == 0 {
				t.Error("empty")
			}
			for _, k := range []string{"mediaBase64", "mime", "projectId", "rev", "startUs", "mediaId"} {
				if _, ok := in[k]; ok {
					t.Error(k)
				}
			}
		}
		switch r.URL.Path {
		case "/api/v1/cut/ai/catalog":
			json.NewEncoder(w).Encode(BuiltinCatalog())
		case gwPrefix + "/v1/sfx/quotes":
			writeJSON(w, 200, map[string]any{"quoteId": "q", "maxMicros": 5, "estimatedMicros": 4, "expiresAt": time.Now().Add(time.Minute)})
		case gwPrefix + "/v1/sfx/jobs":
			posts.Add(1)
			if in["requestId"] != "req" || in["quoteId"] != "q" {
				t.Error("ids")
			}
			writeJSON(w, 200, map[string]any{"jobId": "job", "status": "pending"})
		case gwPrefix + "/v1/sfx/jobs/job":
			if !ready.Load() {
				writeJSON(w, 200, map[string]any{"jobId": "job", "status": "pending"})
				return
			}
			gets.Add(1)
			writeJSON(w, 200, map[string]any{"jobId": "job", "status": "ready", "settledMicros": 4, "outputs": []sfxAudio{{"声", "audio/wav", wav}}})
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer gw.Close()
	route := func(e *Engine) http.Handler {
		e.AI.CloudURL, e.AI.CloudTok = gw.URL, "test"
		return NewServer(e, "local", "").Handler()
	}
	mux := route(e)
	a := sfxInput{sfxParams: sfxParams{"svc", "text", "脚步", Second, 1}, ProjectID: p.ID, Rev: p.Rev}
	call := func(method, endpoint string, code int) sfxResult {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/cut/sfx/"+endpoint, bytes.NewReader(mustJSON(a)))
		if code != 401 {
			req.Header.Set("X-Cut-Token", "local")
		}
		mux.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %d %s", endpoint, w.Code, w.Body)
		}
		if bytes.Contains(w.Body.Bytes(), []byte("dataBase64")) {
			t.Fatal("raw audio")
		}
		var out sfxResult
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	call("POST", "quote", 401)
	call("POST", "quote", 200)
	a.QuoteID, a.RequestID = "q", "req"
	a.StartUs++
	call("POST", "jobs", 400)
	a.StartUs--
	errs := make(chan error, 10)
	for range 10 {
		go func() {
			result, err := e.sfxRun(context.Background(), a, "", false)
			if err == nil && result.(sfxResult).Status != "pending" {
				err = errors.New("pending expected")
			}
			errs <- err
		}()
	}
	for range 10 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	ready.Store(true)
	re, err := openEngineAt(e.DataDir, "test")
	if err != nil {
		t.Fatal(err)
	}
	mux = route(re)
	endpoint := "jobs/job?projectId=" + p.ID
	out := call("GET", endpoint, 200)
	if len(out.Outputs) != 1 || out.Outputs[0].DurationUs != Second || out.Settled != 4 {
		t.Fatalf("%+v", out)
	}
	if call("POST", "jobs", 200).Outputs[0] != out.Outputs[0] || posts.Load() != 1 || gets.Load() != 1 {
		t.Fatal("duplicate order")
	}
	re.AI.mu.Lock()
	re.AI.CloudTok = "other"
	re.AI.mu.Unlock()
	call("GET", endpoint, 400)
	p, err = re.GetProject(p.ID)
	if err != nil || len(p.Media) != 1 {
		t.Fatal(err)
	}
	a.Mode, a.MediaID, a.StartUs = "separate", p.Media[0].ID, 5*Second
	a.DurationUs = Second / 2
	data, mime, err := re.sfxInputMedia(context.Background(), p, a)
	if err != nil || mime != "audio/wav" || len(data) < 88000 || len(data) > 89000 {
		t.Fatal(err, len(data))
	}
	_, err = re.sfxImport(context.Background(), p.ID, t.TempDir(), "bad", []sfxAudio{{"ok", "audio/wav", wav}, {"bad", "audio/wav", []byte("bad")}})
	after, _ := re.GetProject(p.ID)
	if err == nil || after.Rev != p.Rev {
		t.Fatal("partial import")
	}
	tracks, err := re.sfxImport(context.Background(), p.ID, t.TempDir(), "good", []sfxAudio{{"环境", "audio/wav", wav}, {"动作", "audio/wav", wav}, {"其他", "audio/wav", wav}})
	after, _ = re.GetProject(p.ID)
	if err != nil || len(tracks) != 3 || len(after.Media) != 4 || after.Rev != p.Rev+1 || after.FindMedia(p.Media[0].ID) == nil {
		t.Fatal("three tracks", err)
	}
}

func TestSFXCloudProxy(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "marker.mp4")
	synth(t, e, src, "-f", "lavfi", "-i", "color=red:s=160x90:r=25:d=3,drawbox=color=blue:t=fill:enable='between(n,25,49)'", "-f", "lavfi", "-i", "sine=duration=3", "-c:v", "libx264", "-c:a", "aac")
	p := NewProject("proxy", "16:9")
	p.Media = []*Media{{ID: "src", Kind: "video", Path: src, DurationUs: 3 * Second}}
	p.Tracks[1].Clips = []*Clip{{ID: "c", Kind: "video", MediaID: "src", Speed: 1, DurationUs: 3 * Second, Transform: Transform{Scale: 1, Opacity: 1}}}
	a := sfxInput{sfxParams: sfxParams{Mode: "video", DurationUs: Second}, StartUs: Second}
	ctx := context.Background()
	data, mime, err := e.sfxInputMedia(ctx, p, a)
	if err != nil || mime != "video/mp4" {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "proxy.mp4")
	if err = os.WriteFile(dst, data, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := e.probeSrc(ctx, dst)
	if err != nil || info.HasAudio || !info.HasVideo || info.Dur != 1 {
		t.Fatal(info, err)
	}
	raw, err := ffOut(ctx, e, "-v", "error", "-i", dst, "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-")
	if err != nil || len(raw) != 75 {
		t.Fatal(err, len(raw))
	}
	for i := 0; i < len(raw); i += 3 {
		if raw[i] > 25 || raw[i+2] < 220 {
			t.Fatalf("marker at %d: %v", i/3, []byte(raw[i:i+3]))
		}
	}
}

func TestSFXCloudLostRequest(t *testing.T) {
	e := openTestEngine(t)
	p, err := e.CreateProject("original", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.CreateProject("other", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	var posts, queries atomic.Int32
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer original" {
			t.Error("wrong owner")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/cut/ai/catalog":
			json.NewEncoder(w).Encode(BuiltinCatalog())
		case "POST " + gwPrefix + "/v1/sfx/quotes":
			writeJSON(w, 200, map[string]any{"quoteId": "q", "maxMicros": 10, "estimatedMicros": 10, "expiresAt": time.Now().Add(time.Minute)})
		case "POST " + gwPrefix + "/v1/sfx/jobs":
			posts.Add(1)
			w.WriteHeader(502)
		case "GET " + gwPrefix + "/v1/sfx/requests/lost":
			if queries.Add(1) == 1 {
				w.WriteHeader(404)
				return
			}
			writeJSON(w, 200, map[string]any{"jobId": "found", "status": "pending"})
		case "GET " + gwPrefix + "/v1/sfx/jobs/found":
			writeJSON(w, 200, map[string]any{"jobId": "found", "status": "failed", "error": "refunded"})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer gw.Close()
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "original"
	a := sfxInput{sfxParams: sfxParams{"svc", "text", "footstep", Second, 1}, ProjectID: p.ID, Rev: p.Rev}
	check := func(method, path string, status int) sfxResult {
		t.Helper()
		req := httptest.NewRequest(method, "/api/cut/sfx/"+path, bytes.NewReader(mustJSON(a)))
		req.Header.Set("X-Cut-Token", "local")
		w := httptest.NewRecorder()
		NewServer(e, "local", "").Handler().ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %d %s", path, w.Code, w.Body)
		}
		var result sfxResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	check("POST", "quote", 200)
	a.QuoteID, a.RequestID = "q", "lost"
	check("POST", "jobs", 400)
	e, err = openEngineAt(e.DataDir, "test")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "requests/lost?projectId=" + p.ID
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "other"
	check("GET", endpoint, 404)
	e.AI.CloudTok = "original"
	check("GET", "requests/lost?projectId="+other.ID, 404)
	check("GET", "requests/unknown?projectId="+p.ID, 404)
	if queries.Load() != 0 {
		t.Fatal("unbound lookup")
	}
	original := a
	a.ProjectID, a.Rev = other.ID, other.Rev
	check("POST", "quote", 200)
	check("POST", "jobs", 400)
	check("POST", "jobs", 400)
	a = original
	check("GET", endpoint, 404)
	if r := check("GET", endpoint, 200); r.ID != "found" || r.Status != "pending" {
		t.Fatal(r)
	}
	if r := check("GET", "jobs/found?projectId="+p.ID, 200); r.Status != "failed" {
		t.Fatal(r)
	}
	if r := check("GET", endpoint, 200); r.ID != "found" || r.Status != "failed" {
		t.Fatal(r)
	}
	if posts.Load() != 1 || queries.Load() != 2 {
		t.Fatal(posts.Load(), queries.Load())
	}
}
