package cut

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

// Use the real desktop client, real gateway and a disposable membership ledger.
// Only the provider is simulated. Never reads operator keys.
func TestR17SoundDesign(t *testing.T) {
	e := openTestEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("FFmpeg required")
	}
	dir := t.TempDir()
	mem, err := membership.NewEngine(filepath.Join(dir, "accounts"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = mem.AdminGrantUserCredits("editor", 10, 0, "fixture", "admin"); err != nil {
		t.Fatal(err)
	}
	st, err := cutgw.NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	bill := cutgw.MembershipBilling{E: mem}
	g := cutgw.New(st, cutgw.RouteOptions{AllowMockSFX: true, Billing: bill, ResolveUser: func(r *http.Request) (string, bool, bool) {
		return "editor", false, r.Header.Get("Authorization") == "Bearer local-test"
	}})
	defer g.Close()
	if _, err = st.Upsert(cutgw.Route{ID: "fixture", Mode: "text", Kind: cutgw.KindSFX, BaseURL: "https://mock.invalid", APIKey: "fixture", Model: "mock-sfx", Price: 6, Enabled: true, Default: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.Upsert(cutgw.Route{ID: "movie", Mode: "video", Kind: cutgw.KindSFX, BaseURL: "https://mock.invalid", APIKey: "fixture", Model: "mock-sfx", Price: 6, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(g)
	defer gw.Close()
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "local-test"
	p, err := e.CreateProject("拟音联调", "16:9")
	if err != nil {
		t.Fatal(err)
	}

	var c AICatalog
	if err = json.Unmarshal(mustJSON(g.Catalog()), &c); err != nil {
		t.Fatal(err)
	}
	e.AI.mu.Lock()
	e.AI.catalog = mergeCatalog(BuiltinCatalog(), &c)
	e.AI.mu.Unlock()
	src := filepath.Join(dir, "test.mp4")
	synth(t, e, src, "-f", "lavfi", "-i", "color=red:s=640x360:r=25:d=7", "-f", "lavfi", "-i", "sine=duration=7", "-c:v", "libx264", "-c:a", "aac")
	if _, err = e.AddMedia(p.ID, Actor{}, []*Media{{ID: "src", Path: src, Kind: "video", DurationUs: 7 * Second, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, Actor{}, "init", []Op{{Type: "add_clip", Args: mustJSON(map[string]any{"mediaId": "src"})}})
	if err != nil {
		t.Fatal(err)
	}
	d := designRequest{ProjectID: p.ID, Rev: p.Rev, Version: e.AI.Catalog(false).Version, Mode: "video", Scope: "range", ServiceID: "movie", StartUs: Second, DurationUs: 4 * Second, Categories: []string{"特殊音效", "拟音", "环境声", "背景音乐", "人声"}, Prompt: "轻柔"}
	for _, invalid := range []designRequest{
		{Version: d.Version, Rev: d.Rev, Mode: "video", Scope: "range", DurationUs: 4 * Second, Categories: []string{"人声", "人声"}},
		{Version: d.Version, Rev: d.Rev, Mode: "video", Scope: "range", DurationUs: 4*Second - 1, Categories: []string{"人声"}},
		{Version: d.Version, Rev: d.Rev, Mode: "sound", Count: 1, DurationUs: 99999, Prompt: "test"},
		{Version: d.Version, Rev: d.Rev, Mode: "music", Count: 1, DurationUs: 60*Second + 1, Prompt: "test"},
		{Version: d.Version, Rev: d.Rev, Mode: "music", Count: 6, DurationUs: Second, Prompt: "test"},
	} {
		if _, err := invalid.labels(p); err == nil {
			t.Fatal("invalid design accepted")
		}
	}
	for _, scope := range []string{"clip", "all"} {
		a := d
		a.StartUs = 0
		a.DurationUs = p.DurationUs()
		a.Scope = scope
		for _, tr := range p.Tracks {
			if tr.Kind == "video" && len(tr.Clips) > 0 {
				a.ClipID = tr.Clips[0].ID
			}
		}
		if _, err = a.labels(p); err != nil {
			t.Fatal(err)
		}
		a.DurationUs--
		if _, err = a.labels(p); err == nil {
			t.Fatal("范围不匹配")
		}
	}
	for _, mode := range []string{"music", "sound"} {
		a := d
		a.Mode = mode
		a.ServiceID = "fixture"
		a.Count = 2
		q, err := e.designQuotes(t.Context(), a)
		if err != nil || len(q.Lines) != 2 || q.Max != 800000 {
			t.Fatalf("独立生成 %v %+v", err, q)
		}
	}
	group, err := e.designQuotes(t.Context(), d)
	if err != nil || len(group.Lines) != 5 || group.Max != 2000000 {
		t.Fatalf("设计报价 %v %+v", err, group)
	}
	stale := group.Lines[0].Input
	stale.DesignVersion = "changed"
	stale.RequestID = "changed"
	if _, err = e.sfxRun(t.Context(), stale, "", false); err == nil {
		t.Fatal("版本变化未拒绝")
	}
	var jobs []sfxInput
	for i, line := range group.Lines {
		a := line.Input
		a.RequestID = "fixture-" + string(rune('a'+i))
		if a.Tracks != 1 || line.Label != d.Categories[i] || !strings.Contains(a.Prompt, d.Prompt) || !strings.Contains(a.Prompt, line.Label) {
			t.Fatal("应按类别独立执行")
		}
		if _, err = e.sfxRun(t.Context(), a, "", false); err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, a)
	}
	var ops []Op
	for i, a := range jobs {
		var result sfxResult
		for j := 0; j < 100; j++ {
			out, err := e.sfxDispatch(t.Context(), sfxInput{ProjectID: p.ID}, "", false, a.RequestID)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(mustJSON(out), &result); err != nil {
				t.Fatal(err)
			}
			if result.Status != "pending" {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if result.Status != "ready" || len(result.Outputs) != 1 {
			t.Fatalf("任务 %+v", result)
		}
		ops = append(ops, Op{Type: "place_sfx", Args: mustJSON(map[string]any{"jobId": result.ID, "mediaId": result.Outputs[0].MediaID, "targetUs": a.StartUs, "durationUs": result.Outputs[0].DurationUs, "eventId": d.Categories[i], "volume": 0.5})})
	}
	orig := sfxHash(p.Tracks)
	_, res, err := e.Do(p.ID, Actor{}, "设计", ops)
	if err != nil || len(res) != 5 {
		t.Fatalf("落轨 %v", err)
	}
	ids := map[string]bool{}
	for _, r := range res {
		if r.AtUs != Second || ids[r.TrackID] {
			t.Fatal("时间或分轨错误")
		}
		ids[r.TrackID] = true
	}
	restored, _, err := e.Undo(p.ID, Actor{})
	if err != nil || sfxHash(restored.Tracks) != orig {
		t.Fatal("撤销未恢复原轨", err)
	}
	if left, err := bill.Balance("editor"); err != nil || left != 8000000 {
		t.Fatal(left, err)
	}

	if os.Getenv("R17_SOUND_BROWSER") != "" {
		testDesignBrowser(t, e, p.ID)
	}
}
func testDesignBrowser(t *testing.T, e *Engine, pid string) {
	dir := t.TempDir()
	build := exec.Command("node", "scripts/r17-sound.mjs", dir)
	build.Dir = os.Getenv("R17_SOUND_BROWSER")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><meta charset=utf-8><link rel="stylesheet" href="/style.css"><main style="display:block;width:340px;height:690px;overflow:auto;padding:10px"></main><script type=module src="/design.js"></script>`)
	})
	mux.HandleFunc("/fixture", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"catalog": e.AI.Catalog(false), "pid": pid})
	})
	mux.HandleFunc("/api/cut/cloud", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"url": e.AI.CloudURL, "loggedIn": true, "user": map[string]string{"id": "editor"}})
	})
	mux.Handle("/api/", NewServer(e, "fixture", "").Handler())
	mux.Handle("/", http.FileServer(http.Dir(dir)))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cmd := exec.Command("python", "-B", "-X", "utf8", filepath.Join(build.Dir, "scripts", "r17-sound.py"), srv.URL, "legacy")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
