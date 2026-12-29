package cut

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sfxCommand(t *testing.T, exe string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), exe, append([]string{"-v", "error"}, args...)...)
	b, err := cmd.Output()
	if x, ok := err.(*exec.ExitError); ok {
		t.Fatalf("%v: %s", err, x.Stderr)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Synthetic timing reference only. No UI or listening scores.
func TestSFXAcceptance(t *testing.T) {
	for _, fps := range []int{24, 25, 30} {
		t.Run(fmt.Sprint(fps), func(t *testing.T) {
			t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
			t.Setenv("LOCALAPPDATA", t.TempDir())
			t.Setenv("APPDATA", t.TempDir())
			e := testEngine(t)
			if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
				t.Skip("requires ffmpeg and ffprobe")
			}
			ff := e.FFmpeg.FFmpegPath
			dir := t.TempDir()
			video := filepath.Join(dir, "flash.mp4")
			tone := filepath.Join(dir, "pulse.wav")
			frame := 10*fps + 7
			target := int64(frame) * Second / int64(fps)
			sfxCommand(t, ff, "-f", "lavfi", "-i", fmt.Sprintf("color=black:s=320x180:d=20:r=%d,drawbox=color=white:t=fill:enable='eq(n,%d)'", fps, frame), "-c:v", "libx264", "-preset", "ultrafast", video)
			sfxCommand(t, ff, "-f", "lavfi", "-i", "sine=f=1000:r=48000:d=0.01,adelay=750:all=1,apad=whole_dur=2", tone)
			idx := filepath.Join(dir, "index.json")
			j := func(x any) json.RawMessage {
				b, err := json.Marshal(x)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			type M = map[string]any
			if err := os.WriteFile(idx, j(M{"RootPath": dir, "Items": []M{{"Name": "pulse.wav", "FullPath": tone, "RelativePath": "pulse.wav", "SourceRoot": dir, "Extension": ".wav", "Kind": "音效", "DurationSeconds": 2}}}), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HUAHUA_AUDIO_INDEX_PATH", idx)
			ui := Actor{Kind: "ui"}
			p, err := e.CreateProjectWith(ProjectOptions{Name: "sync", Ratio: "16:9", FPS: fps})
			if err != nil {
				t.Fatal(err)
			}
			p, v, fail, err := e.ImportPaths(t.Context(), p.ID, ui, []string{video})
			if err != nil || len(v) != 1 {
				t.Fatalf("video: %v %v", fail, err)
			}
			hits := e.Music.Search("pulse", "音效", 1, 10)
			if len(hits.Items) != 1 {
				t.Fatalf("hits=%d", len(hits.Items))
			}
			audio, err := e.Music.Import(t.Context(), p.ID, ui, hits.Items[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			again, err := e.Music.Import(t.Context(), p.ID, ui, hits.Items[0].ID)
			if err != nil || again.ID != audio.ID {
				t.Fatalf("duplicate import: %v %+v", err, again)
			}
			var main string
			for _, tr := range p.Tracks {
				if tr.Main {
					main = tr.ID
				}
			}
			do := func(ops ...Op) []*OpResult {
				t.Helper()
				_, r, err := e.Do(p.ID, ui, "", ops)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			r := do(Op{Type: "add_clip", Args: j(M{"trackId": main, "mediaId": v[0].ID, "durationUs": 20 * Second})},
				Op{Type: "place_sfx", Args: j(M{"eventId": "door", "syncUs": 750000, "mediaId": audio.ID, "inUs": 250000, "targetUs": target, "durationUs": Second})})
			id := r[1].ClipIDs[0]
			do(Op{Type: "set_clip", Args: j(M{"clipId": id, "patch": M{"volume": 0.5, "fadeInUs": 100000, "fadeOutUs": 200000}})})
			check := func(p *Project, err error, vol float64) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				_, _, c := p.FindClip(id)
				if c == nil || c.SFXMeta == nil || c.SFXMeta.SyncUs != 750000 || c.SFXMeta.EventID != "door" || c.Volume != vol || c.StartUs != target-500000 || c.InUs != 250000 || c.DurationUs != Second || p.FPS != fps {
					t.Fatalf("clip=%+v fps=%d", c, p.FPS)
				}
				if vol == 0.5 && (c.FadeInUs != 100000 || c.FadeOutUs != 200000) {
					t.Fatalf("fade=%+v", c)
				}
			}
			u, _, err := e.Undo(p.ID, ui)
			check(u, err, 1)
			d, _, err := e.Redo(p.ID, ui)
			check(d, err, 0.5)
			replacement := do(Op{Type: "place_sfx", Args: j(M{"replaceClipId": id, "mediaId": audio.ID, "inUs": 100000, "syncUs": 750000, "durationUs": Second})})
			if replacement[0].AtUs != target || replacement[0].ClipIDs[0] != id {
				t.Fatal("replacement lost anchor or identity")
			}
			u, _, err = e.Undo(p.ID, ui)
			check(u, err, 0.5)
			if err := os.Rename(tone, tone+".offline"); err != nil {
				t.Fatal(err)
			}
			cache := filepath.Join(e.DataDir, "music-cache")
			if _, err := os.Stat(cache); err == nil {
				if err := os.Rename(cache, cache+".offline"); err != nil {
					t.Fatal(err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
			fresh, err := NewEngine(e.DataDir, "test")
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := fresh.GetProject(p.ID)
			check(reopened, err, 0.5)
			if m := reopened.FindMedia(audio.ID); m == nil {
				t.Fatal("lost audio")
			} else if _, err := os.Stat(m.Path); err != nil {
				t.Fatal(err)
			}
			t.Logf("reopened target=%dus frame=%d source offline", target, frame)
			export := func(format string) string {
				t.Helper()
				job, err := fresh.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Format: format, FPS: fps, Resolution: "480", CopyMedia: true})
				if err != nil {
					t.Fatal(err)
				}
				done := waitExport(t, fresh, job.ID)
				if done.Status != "done" {
					t.Fatalf("%s: %s %v", format, done.Error, done.Warnings)
				}
				return done.Output
			}
			var doc struct {
				FPS    int
				Tracks []struct {
					Type     string
					Segments []struct {
						Source struct{ Start, Duration int64 } `json:"source_timerange"`
						Target struct{ Start, Duration int64 } `json:"target_timerange"`
						Volume float64
						Refs   []string `json:"extra_material_refs"`
					}
				}
				Materials struct {
					Fades []struct {
						ID  string
						In  int64 `json:"fade_in_duration"`
						Out int64 `json:"fade_out_duration"`
					} `json:"audio_fades"`
				}
			}
			loadJSON(t, filepath.Join(export("jianying"), "draft_content.json"), &doc)
			count := 0
			for _, tr := range doc.Tracks {
				if tr.Type == "audio" {
					for _, s := range tr.Segments {
						count++
						if s.Source.Start != 250000 || s.Source.Duration != Second || s.Target.Start != target-500000 || s.Target.Duration != Second || s.Volume != 0.5 {
							t.Errorf("draft segment %+v", s)
						}
						found := false
						for _, f := range doc.Materials.Fades {
							for _, ref := range s.Refs {
								if f.ID == ref && f.In == 100000 && f.Out == 200000 {
									found = true
								}
							}
						}
						if !found {
							t.Error("missing linked fades")
						}
					}
				}
			}
			if count != 1 || doc.FPS != fps {
				t.Errorf("draft audio segments=%d fps=%d", count, doc.FPS)
			}
			mp4 := export("mp4")
			rate := sfxCommand(t, e.FFmpeg.FFprobePath, "-select_streams", "v:0", "-show_entries", "stream=avg_frame_rate", "-of", "csv=p=0", mp4)
			if strings.TrimSpace(string(rate)) != fmt.Sprintf("%d/1", fps) {
				t.Errorf("rate=%q", rate)
			}
			gray := sfxCommand(t, ff, "-i", mp4, "-vf", "scale=1:1", "-pix_fmt", "gray", "-f", "rawvideo", "-")
			flash := -1
			for i, y := range gray {
				if y > 180 {
					if flash >= 0 {
						t.Fatal("multiple flashes")
					}
					flash = i
				}
			}
			if flash < 0 || math.Abs(float64(flash-frame)) > 1 {
				t.Fatalf("flash=%d want %d", flash, frame)
			}
			pcm := sfxCommand(t, ff, "-i", mp4, "-vn", "-ac", "1", "-ar", "48000", "-f", "s16le", "-")
			peak, pos := 0., -1
			for i := 0; i+1 < len(pcm); i += 2 {
				a := math.Abs(float64(int16(binary.LittleEndian.Uint16(pcm[i:]))))
				if a > peak {
					peak = a
					pos = i / 2
				}
			}
			delta := float64(pos)*float64(fps)/48000 - float64(flash)
			t.Logf("MP4 rate=%s flash=%d peakSample=%d peak=%.0f delta=%.4f frames", strings.TrimSpace(string(rate)), flash, pos, peak, delta)
			if peak < 500 || math.Abs(delta) > 1 || math.Abs(float64(pos)*float64(fps)/48000-float64(frame)) > 1 {
				t.Error("pulse missing or out of sync")
			}
		})
	}
}

func TestSFXAcceptanceOfflineBatch(t *testing.T) {
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	e := testEngine(t)
	p, err := e.CreateProject("offline", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	ui := Actor{Kind: "ui"}
	p, err = e.AddMedia(p.ID, ui, []*Media{{ID: "a", Name: "duplicate.wav", Kind: "audio", DurationUs: 2 * Second, Path: filepath.Join(t.TempDir(), "missing.wav")}})
	if err != nil {
		t.Fatal(err)
	}
	op := func(kind, args string) Op { return Op{Type: kind, Args: json.RawMessage(args)} }
	p, r, err := e.Do(p.ID, ui, "", []Op{
		op("add_track", `{"kind":"audio","name":"音效","audioRole":"dialogue"}`),
		op("add_track", `{"kind":"audio","name":"音效","audioRole":"sfx"}`)})
	if err != nil {
		t.Fatal(err)
	}
	lock := r[1].TrackID
	p, _, err = e.Do(p.ID, ui, "", []Op{op("set_track", fmt.Sprintf(`{"trackId":%q,"locked":true}`, lock))})
	if err != nil {
		t.Fatal(err)
	}
	place := func(id, track string) Op {
		return op("place_sfx", fmt.Sprintf(`{"eventId":%q,"trackId":%q,"mediaId":"a","syncUs":750000,"targetUs":100000,"durationUs":1000000}`, id, track))
	}
	a, b := place("a", ""), place("b", "")
	for _, bad := range []Op{place("b", lock), place("b", r[0].TrackID), a} {
		if _, _, err = e.DoExpected(p.ID, ui, "", []Op{a, bad}, &p.Rev); err == nil {
			t.Fatal("invalid batch accepted")
		}
		got, err := e.GetProject(p.ID)
		if err != nil || string(snapshot(got)) != string(snapshot(p)) {
			t.Fatalf("partial batch: %v", err)
		}
	}
	q, res, err := e.DoExpected(p.ID, ui, "", []Op{a, b}, &p.Rev)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].TrackID == res[1].TrackID {
		t.Fatal("overlap on one track")
	}
	for _, result := range res {
		tr, _, c := q.FindClip(result.ClipIDs[0])
		if tr == nil || tr.AudioRole != "sfx" || tr.Locked || c.StartUs != 0 || c.InUs != 650000 || c.DurationUs != 350000 {
			t.Fatalf("invalid placement: %+v %+v", tr, c)
		}
	}
	if _, _, err = e.DoExpected(p.ID, ui, "", []Op{place("late", "")}, &p.Rev); err == nil {
		t.Fatal("stale revision accepted")
	}
	undo, _, err := e.Undo(p.ID, ui)
	if err != nil || len(undo.Tracks) != len(p.Tracks) || !undo.FindTrack(lock).Locked {
		t.Fatalf("undo: %v", err)
	}
	redo, _, err := e.Redo(p.ID, ui)
	if err != nil || len(redo.Tracks) != len(q.Tracks) {
		t.Fatalf("redo: %v", err)
	}
}

// B and C are signal proxies, not licensed reference footage.
func TestSFXAcceptanceProxies(t *testing.T) {
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("requires ffmpeg and ffprobe")
	}
	dir := t.TempDir()
	b := filepath.Join(dir, "B.wav")
	c := filepath.Join(dir, "C.mp4")
	sfxCommand(t, e.FFmpeg.FFmpegPath, "-f", "lavfi", "-i", `aevalsrc=0.08*sin(2*PI*330*t)*lt(mod(t\,3)\,2)|0.02*(random(0)-0.5)|0.2*sin(2*PI*100*t)*lt(mod(t\,0.5)\,0.05):s=48000:d=60`, b)
	sfxCommand(t, e.FFmpeg.FFmpegPath, "-f", "lavfi", "-i", `color=black:s=160x90:r=25:d=120,drawbox=color=white:t=fill:enable='lt(mod(t,10),5)'`, "-c:v", "libx264", "-preset", "ultrafast", c)
	for _, item := range []struct {
		path     string
		duration float64
		channels int
	}{{b, 60, 3}, {c, 120, 0}} {
		raw := sfxCommand(t, e.FFmpeg.FFprobePath, "-show_entries", "format=duration:stream=channels", "-of", "json", item.path)
		var meta struct {
			Format struct {
				Duration float64 `json:"duration,string"`
			}
			Streams []struct{ Channels int }
		}
		if err := json.Unmarshal(raw, &meta); err != nil || len(meta.Streams) != 1 || meta.Streams[0].Channels != item.channels || meta.Format.Duration != item.duration {
			t.Fatalf("probe %v %s", err, raw)
		}
		t.Logf("%s duration=%.3fs channels=%d", filepath.Base(item.path), meta.Format.Duration, item.channels)
	}
}

// Discard the first successful POST response after the real local gateway
// accepted it. Only this test harness retains the original UI request.
func TestSFXAcceptanceLostReply(t *testing.T) {
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	e := openTestEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("requires ffmpeg")
	}
	dir := t.TempDir()
	mem, err := membership.NewEngine(filepath.Join(dir, "mem"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = mem.AdminGrantUserCredits("audit", 1, 0, "fixture", "admin"); err != nil {
		t.Fatal(err)
	}
	st, err := cutgw.NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	bill := cutgw.MembershipBilling{E: mem}
	g := cutgw.New(st, cutgw.RouteOptions{AllowMockSFX: true, Billing: bill, ResolveUser: func(r *http.Request) (string, bool, bool) {
		return "audit", false, r.Header.Get("Authorization") == "Bearer fixture"
	}})
	defer g.Close()
	if _, err = st.Upsert(cutgw.Route{ID: "audit", Mode: "text", Kind: cutgw.KindSFX, BaseURL: "https://mock.invalid", APIKey: "fixture", Model: "mock-sfx", Price: 6, Enabled: true, Default: true}); err != nil {
		t.Fatal(err)
	}
	var sent atomic.Int32
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/jobs") && sent.Add(1) == 1 {
			rec := httptest.NewRecorder()
			g.ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Errorf("gateway returned %d", rec.Code)
			}
			w.WriteHeader(502)
			return
		}
		g.ServeHTTP(w, r)
	}))
	defer gw.Close()
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "fixture"
	p, err := e.CreateProject("audit", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	a := sfxInput{sfxParams: sfxParams{ServiceID: "audit", Mode: "text", Prompt: "pulse", DurationUs: Second, Tracks: 1}, ProjectID: p.ID, Rev: p.Rev}
	q, err := e.sfxRun(t.Context(), a, "", true)
	if err != nil {
		t.Fatal(err)
	}
	a.QuoteID, a.RequestID = q.(sfxQuote).ID, "audit-1"
	if _, err = e.sfxRun(t.Context(), a, "", false); err == nil {
		t.Fatal("expected lost reply")
	}
	e, err = openEngineAt(e.DataDir, "test")
	if err != nil {
		t.Fatal(err)
	}
	e.AI.CloudURL, e.AI.CloudTok = gw.URL, "fixture"
	var r sfxResult
	for i := 0; i < 100; i++ {
		data, err := e.sfxRun(t.Context(), a, r.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		r = data.(sfxResult)
		if r.Status != "pending" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	left, err := bill.Balance("audit")
	if err != nil || r.Status != "ready" || r.Settled != 100000 || len(r.Outputs) != 1 || left != 900000 {
		t.Fatalf("status=%s settled=%d left=%d err=%v", r.Status, r.Settled, left, err)
	}
	t.Logf("POSTs=%d settled=%d left=%d", sent.Load(), r.Settled, left)
}

func TestSFXAcceptanceSilentImport(t *testing.T) {
	t.Setenv("HUAHUA_CUT_CLOUD_URL", "http://127.0.0.1:9")
	e := testEngine(t)
	if !e.FFmpeg.Available {
		t.Skip("requires ffmpeg")
	}
	p, err := e.CreateProject("silent", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "zero.wav")
	sfxCommand(t, e.FFmpeg.FFmpegPath, "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono:d=1", "-c:a", "pcm_s16le", path)
	wav, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.sfxImport(t.Context(), p.ID, dir, "zero", []sfxAudio{{Name: "zero", MIME: "audio/wav", Data: wav}}); err == nil {
		t.Fatal("accepted silent PCM")
	}
	t.Log(err)
	after, err := e.GetProject(p.ID)
	if err != nil || len(after.Media) != 0 {
		t.Fatal("silent file registered")
	}
}
