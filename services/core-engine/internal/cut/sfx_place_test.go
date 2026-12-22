package cut

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func sfxArgs(media, event string) map[string]any {
	return map[string]any{"mediaId": media, "eventId": event, "targetUs": 503000, "inUs": 100000, "syncUs": 300000, "durationUs": 600000, "volume": 0.5, "fadeInUs": 20000, "fadeOutUs": 30000}
}

func TestSFXAtomic(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 1)
	p, err := e.AddMedia(p.ID, Actor{}, []*Media{{ID: "a", Kind: "audio", Path: "a.wav", DurationUs: Second}, {ID: "b", Kind: "audio", Path: "b.wav", DurationUs: Second}})
	if err != nil {
		t.Fatal(err)
	}
	p, r, err := e.Do(p.ID, Actor{}, "", []Op{
		op("add_track", map[string]any{"kind": "audio", "audioRole": "dialogue", "name": "音效"}),
		op("add_track", map[string]any{"kind": "audio", "audioRole": "music"}),
		op("add_track", map[string]any{"kind": "audio", "audioRole": "sfx", "name": "音效"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = e.Do(p.ID, Actor{}, "", []Op{op("set_track", map[string]any{"trackId": r[2].TrackID, "locked": true})})
	if err != nil {
		t.Fatal(err)
	}
	one := op("place_sfx", sfxArgs("a", "one"))
	for key, v := range map[string]any{"eventId": "one", "volume": 1.1, "trackId": r[2].TrackID, "mediaId": "ma", "syncUs": 700000, "durationUs": 900001, "targetUs": -1, "fadeInUs": 600000} {
		a := sfxArgs("a", "two")
		a[key] = v
		if _, _, err = e.Do(p.ID, Actor{}, "", []Op{one, op("place_sfx", a)}); err == nil {
			t.Fatal(key)
		}
		got, _ := e.GetProject(p.ID)
		if !bytes.Equal(snapshot(p), snapshot(got)) {
			t.Fatal("partial commit", key)
		}
	}
	a := sfxArgs("a", "two")
	a["targetUs"] = 50000
	a["volume"] = 0
	q, res, err := e.DoExpected(p.ID, Actor{}, "", []Op{one, op("place_sfx", a)}, &p.Rev)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.Tracks) != len(p.Tracks)+2 || res[0].TrackID == res[1].TrackID {
		t.Fatal("track isolation")
	}
	tr, _, c := q.FindClip(res[1].ClipIDs[0])
	if !writableSFX(tr) || c.StartUs != 0 || c.InUs != 250000 || c.DurationUs != 450000 || c.Volume != 0 {
		t.Fatal(c)
	}
	before, _, err := e.Undo(p.ID, Actor{})
	if err != nil || !bytes.Equal(snapshotTracks(p), snapshotTracks(before)) {
		t.Fatal("undo", err)
	}
	after, _, err := e.Redo(p.ID, Actor{})
	if err != nil || !bytes.Equal(snapshotTracks(q), snapshotTracks(after)) {
		t.Fatal("redo", err)
	}
	a = sfxArgs("b", "one")
	a["replaceClipId"] = res[0].ClipIDs[0]
	a["syncUs"] = 200000
	a["targetUs"] = 0
	a["volume"] = 0
	a["fadeInUs"] = 0
	a["fadeOutUs"] = 0
	replaced, _, err := e.Do(p.ID, Actor{}, "", []Op{op("place_sfx", a)})
	if err != nil {
		t.Fatal(err)
	}
	tr, _, c = replaced.FindClip(res[0].ClipIDs[0])
	if tr.ID != res[0].TrackID || c.StartUs != 403000 || c.MediaID != "b" || c.Volume != 0.5 || c.FadeInUs != 20000 || c.FadeOutUs != 30000 {
		t.Fatal(c)
	}
	for _, id := range []string{r[0].TrackID, r[1].TrackID} {
		if _, _, err = e.Do(p.ID, Actor{}, "", []Op{op("move_clip", map[string]any{"clipId": c.ID, "trackId": id})}); err == nil {
			t.Fatal("cross role")
		}
	}
	if _, _, err = e.Do(p.ID, Actor{}, "", []Op{op("set_track", map[string]any{"trackId": tr.ID, "locked": true}), op("place_sfx", a)}); err == nil {
		t.Fatal("locked replacement")
	}
}

func snapshotTracks(p *Project) []byte { b, _ := json.Marshal(p.Tracks); return b }

func TestSFXRevision(t *testing.T) {
	e := testEngine(t)
	p, err := e.CreateProject("sfx", "16:9")
	if err != nil {
		t.Fatal(err)
	}
	h := NewServer(e, "tok", "").Handler()
	body, _ := json.Marshal(map[string]any{"expectedRev": p.Rev, "ops": []Op{op("add_track", map[string]any{"kind": "audio", "audioRole": "sfx"})}})
	replies := make(chan *httptest.ResponseRecorder, 2)
	for i := 0; i < 2; i++ {
		go func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/api/cut/projects/"+p.ID+"/ops?token=tok", bytes.NewReader(body)))
			replies <- w
		}()
	}
	a, b := <-replies, <-replies
	if a.Code == 409 {
		a, b = b, a
	}
	var conflict struct{ Rev int64 }
	if a.Code != 200 || b.Code != 409 || json.Unmarshal(b.Body.Bytes(), &conflict) != nil || conflict.Rev != p.Rev+1 {
		t.Fatal(a.Body, b.Body)
	}
}

func TestSFXExport(t *testing.T) {
	for _, fps := range []int{24, 25, 30} {
		t.Run(fmt.Sprint(fps), func(t *testing.T) {
			e := testEngine(t)
			if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
				t.Skip("requires ffmpeg and ffprobe")
			}
			dir := filepath.Join(e.DataDir, "music-cache")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			wav := filepath.Join(dir, "pulse.wav")
			synth(t, e, wav, "-f", "lavfi", "-i", `aevalsrc=if(eq(n\,14400)\,1\,0):s=48000:d=1`)
			p, err := e.CreateProject("pulse", "16:9")
			if err != nil {
				t.Fatal(err)
			}
			p, ms, fail, err := e.ImportPaths(context.Background(), p.ID, Actor{}, []string{wav})
			if err != nil || len(ms) != 1 {
				t.Fatal(err, fail)
			}
			if err = os.Remove(wav); err != nil {
				t.Fatal(err)
			}
			a := sfxArgs(ms[0].ID, "pulse")
			b := sfxArgs(ms[0].ID, "muted")
			b["targetUs"] = 703000
			p, r, err := e.Do(p.ID, Actor{}, "", []Op{op("set_project", map[string]any{"fps": fps}), op("add_solid", map[string]any{"durationUs": 1200000}), op("place_sfx", a), op("place_sfx", b)})
			if err != nil {
				t.Fatal(err)
			}
			p, _, err = e.Do(p.ID, Actor{}, "", []Op{op("set_track", map[string]any{"trackId": r[3].TrackID, "muted": true})})
			if err != nil {
				t.Fatal(err)
			}
			e, err = NewEngine(e.DataDir, "test")
			if err != nil {
				t.Fatal(err)
			}
			q, err := e.GetProject(p.ID)
			if err != nil || q.FPS != fps || !bytes.Equal(snapshotTracks(q), snapshotTracks(p)) {
				t.Fatal("reopen", err)
			}
			tr, _, c := q.FindClip(r[2].ClipIDs[0])
			if tr.AudioRole != "sfx" || c.SFXMeta == nil || c.StartUs+c.SFXMeta.SyncUs-c.InUs != 503000 {
				t.Fatal(c)
			}
			export := func(format string) string {
				job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: t.TempDir(), Format: format, Resolution: "480", Quality: "low", FPS: fps})
				if err != nil {
					t.Fatal(err)
				}
				j := waitExport(t, e, job.ID)
				if j.Status != "done" {
					t.Fatal(j.Error)
				}
				return j.Output
			}
			mp4 := export("mp4")
			pcm, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-i", mp4, "-ac", "1", "-ar", "48000", "-f", "s16le", "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			peak, at, muted := 0, 0, 0
			for i := 0; i+1 < len(pcm); i += 2 {
				v := int(int16(binary.LittleEndian.Uint16(pcm[i:])))
				if v < 0 {
					v = -v
				}
				if v > peak {
					peak, at = v, i/2
				}
				if i/2 > 30000 {
					muted = max(muted, v)
				}
			}
			us := int64(at) * Second / 48000
			t.Logf("peak=%d at %d us muted=%d", peak, us, muted)
			if peak == 0 || muted > peak/20 || abs64(us-503000) > Second/int64(fps) {
				t.Fatal("MP4 timing/mute")
			}
			var draft struct {
				FPS    float64 `json:"fps"`
				Tracks []struct {
					Type     string
					Segments []struct {
						Volume float64
						Source struct{ Start, Duration int64 } `json:"source_timerange"`
						Target struct{ Start, Duration int64 } `json:"target_timerange"`
					}
				}
				Materials struct {
					Fades []struct {
						In  int64 `json:"fade_in_duration"`
						Out int64 `json:"fade_out_duration"`
					} `json:"audio_fades"`
				}
			}
			loadJSON(t, filepath.Join(export("jianying"), "draft_content.json"), &draft)
			volumes := map[int64]float64{}
			for _, track := range draft.Tracks {
				if track.Type != "audio" {
					continue
				}
				for _, seg := range track.Segments {
					if seg.Source.Start != 100000 || seg.Source.Duration != 600000 || seg.Target.Duration != 600000 {
						t.Fatal(seg)
					}
					volumes[seg.Target.Start+300000-seg.Source.Start] = seg.Volume
				}
			}
			v, ok := volumes[703000]
			if draft.FPS != float64(fps) || !ok || v != 0 || volumes[503000] != 0.5 || len(draft.Materials.Fades) != 2 {
				t.Fatal(draft)
			}
			for _, fade := range draft.Materials.Fades {
				if fade.In != 20000 || fade.Out != 30000 {
					t.Fatal(fade)
				}
			}
		})
	}
}

func TestSFXReuseAndReplacementCollision(t *testing.T) {
	p := NewProject("touch", "16:9")
	p.Media = []*Media{{ID: "a", Kind: "audio", DurationUs: 2 * Second}}
	first, err := Apply(p, op("place_sfx", sfxArgs("a", "one")))
	if err != nil {
		t.Fatal(err)
	}
	a := sfxArgs("a", "two")
	a["targetUs"] = 1103000
	second, err := Apply(p, op("place_sfx", a))
	if err != nil || second.TrackID != first.TrackID {
		t.Fatal("adjacent clips should share an SFX track", err)
	}
	before := snapshot(p)
	a = sfxArgs("a", "one")
	a["replaceClipId"] = first.ClipIDs[0]
	a["durationUs"] = 600001
	if _, err = Apply(p, op("place_sfx", a)); err == nil || !bytes.Equal(before, snapshot(p)) {
		t.Fatal("overlapping replacement changed project")
	}
}
