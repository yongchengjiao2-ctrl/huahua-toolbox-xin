package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"os/exec"
	"path/filepath"
	"testing"
)

// 新建文字、贴纸轨放在所有视频轨上面，新建视频轨放在文字下面；已有顺序不动。
func TestNewTrackOrder(t *testing.T) {
	order := func(p *Project) (out string) {
		for _, tr := range p.Tracks {
			switch {
			case tr.Main:
				out += "M"
			default:
				out += map[TrackKind]string{TrackVideo: "v", TrackText: "t", TrackSticker: "s", TrackEffect: "e", TrackAudio: "a"}[tr.Kind]
			}
		}
		return
	}
	bare := func() *Project {
		p := NewProject("x", "16:9")
		p.Tracks = []*Track{p.MainTrack()}
		p.Media = []*Media{{ID: "m", Kind: "video", DurationUs: 10 * Second}}
		return p
	}
	do := func(p *Project, typ string, args map[string]any) *OpResult {
		t.Helper()
		r, err := Apply(p, op(typ, args))
		if err != nil {
			t.Fatal(typ, err)
		}
		return r
	}
	want := func(p *Project, name, s string) {
		t.Helper()
		if got := order(p); got != s {
			t.Fatalf("%s：%s，应是 %s", name, got, s)
		}
	}
	p := bare()
	do(p, "add_track", map[string]any{"kind": "video"})
	do(p, "add_track", map[string]any{"kind": "text"})
	want(p, "先视频后文字", "tvM")
	do(p, "add_track", map[string]any{"kind": "sticker"})
	do(p, "add_track", map[string]any{"kind": "video"})
	want(p, "再加贴纸和视频", "tsvvM")

	for name, add := range map[string]func(*Project) (string, string){
		"add_text": func(p *Project) (string, string) { do(p, "add_text", map[string]any{"text": "字"}); return "tvM", "" },
		"贴纸": func(p *Project) (string, string) {
			do(p, "add_text", map[string]any{"text": "😀", "sticker": true})
			return "svM", ""
		},
		"set_captions": func(p *Project) (string, string) {
			do(p, "set_captions", map[string]any{"cues": []any{map[string]any{"text": "字", "startUs": 0, "durationUs": Second}}})
			return "tvM", ""
		},
		"移到新轨": func(p *Project) (string, string) {
			id := do(p, "add_text", map[string]any{"text": "字"}).ClipIDs[0]
			do(p, "move_clip", map[string]any{"clipId": id, "startUs": 0, "newTrack": true})
			return "ttvM", ""
		},
		"粘贴自动建轨": func(p *Project) (string, string) {
			id := do(p, "add_text", map[string]any{"text": "字"}).ClipIDs[0]
			do(p, "paste_clips", map[string]any{"clipIds": []string{id}, "atUs": 0})
			return "ttvM", ""
		},
		"译文字幕": func(p *Project) (string, string) {
			do(p, "set_captions", map[string]any{"cues": []any{map[string]any{"text": "你好", "startUs": 0, "durationUs": Second}}})
			if _, err := translateOps(p, "Hello"); err != nil {
				t.Fatal(err)
			}
			return "ttvM", ""
		},
	} {
		p := bare()
		do(p, "add_track", map[string]any{"kind": "video"})
		s, _ := add(p)
		want(p, name, s)
	}

	// 用户自己排过的、旧草稿里的顺序不改：只决定新轨放哪儿
	p = bare()
	p.Tracks = []*Track{{ID: "v", Kind: TrackVideo}, {ID: "t", Kind: TrackText}, p.Tracks[0]}
	do(p, "add_track", map[string]any{"kind": "video"})
	want(p, "旧草稿加视频", "vtvM")
	do(p, "add_track", map[string]any{"kind": "text"})
	want(p, "旧草稿加文字", "tvtvM")
	if p.Tracks[1].ID != "v" || p.Tracks[2].ID != "t" {
		t.Fatal("动了原来的顺序")
	}
}

// 导出：空镜那一段看得到字幕。
func TestCaptionOverCutaway(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir, ui := t.TempDir(), Actor{Kind: "ui"}
	clip := filepath.Join(dir, "a.mp4")
	synth(t, e, clip, "-f", "lavfi", "-i", "color=c=blue:s=320x180:r=30:d=3", "-c:v", "libx264", "-pix_fmt", "yuv420p")
	p, _ := e.CreateProject("空镜", "16:9")
	_, added, _, err := e.ImportPaths(context.Background(), p.ID, ui, []string{clip})
	if err != nil {
		t.Fatal(err)
	}
	do := func(typ string, args map[string]any) *OpResult {
		t.Helper()
		_, r, err := e.Do(p.ID, ui, "", []Op{op(typ, args)})
		if err != nil {
			t.Fatal(err)
		}
		return r[0]
	}
	do("add_clip", map[string]any{"mediaId": added[0].ID})
	top := do("add_track", map[string]any{"kind": "video", "name": "空镜"}).TrackID
	do("add_solid", map[string]any{"color": "#00ff00", "startUs": 0, "durationUs": 3 * Second, "trackId": top})
	line := do("add_track", map[string]any{"kind": "text"}).TrackID
	do("add_text", map[string]any{"text": "字幕", "startUs": 0, "durationUs": 3 * Second, "trackId": line})
	fakeText(t, e)
	job, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Dir: dir, Resolution: "480", FPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	j := waitExport(t, e, job.ID)
	if j.Status != "done" || len(j.Warnings) > 0 {
		t.Fatal(j.Error, j.Warnings)
	}
	b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-ss", "1.5", "-i", j.Output, "-frames:v", "1", "-vf", "scale=2:3:flags=area", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil || len(b) != 18 {
		t.Fatal(len(b), err)
	}
	if top, mid := b[:3], b[6:9]; top[0] > 60 || top[1] < 180 || mid[0] < 180 || mid[2] < 180 {
		t.Fatalf("空镜 %v，字幕那一行 %v", top, mid)
	}
}

// fakeText 代替界面交文字画面：中间三分之一是白条。
func fakeText(t *testing.T, e *Engine) {
	ch, stop := e.Hub.Subscribe()
	t.Cleanup(stop)
	go func() {
		for b := range ch {
			var ev struct {
				Type string        `json:"type"`
				Data SpriteRequest `json:"data"`
			}
			if json.Unmarshal(b, &ev) != nil || ev.Type != "export.sprites" {
				continue
			}
			im := image.NewNRGBA(image.Rect(0, 0, ev.Data.Width, ev.Data.Height))
			draw.Draw(im, image.Rect(0, ev.Data.Height/3, ev.Data.Width, ev.Data.Height*2/3), image.White, image.Point{}, draw.Src)
			var buf bytes.Buffer
			_ = png.Encode(&buf, im)
			for _, g := range ev.Data.Groups {
				_ = e.Export.PutSprite(ev.Data.JobID, g.Key, "f0.png", buf.Bytes(), 1)
				_ = e.Export.FinishSprites(ev.Data.JobID, g.Key, []SpriteFrame{{File: "f0.png", DurUs: ev.Data.DurationUs}})
			}
		}
	}()
}
