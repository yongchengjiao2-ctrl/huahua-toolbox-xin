package cut

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

// 特效轨：每种特效都能导出；特效只在它的时间段里、作用在下面的整幅画面上；贴纸放进贴纸轨。
func TestEffectTrackExport(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	vid := filepath.Join(dir, "bars.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d=10", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	p, _ := e.CreateProject("特效轨", "original")
	p, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{vid})
	if err != nil || len(added) != 1 {
		t.Fatal(err)
	}
	do := func(ops ...Op) []*OpResult {
		t.Helper()
		_, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	do(op("add_clip", map[string]any{"mediaId": added[0].ID, "trackId": p.MainTrack().ID}))
	effects := []string{"blur", "glow", "glitch", "vignette", "shake", "pulse", "rgb", "grain"}
	var fxTrack string
	for i, f := range effects {
		r := do(op("add_effect", map[string]any{"effect": f, "startUs": int64(i) * Second, "durationUs": Second}))
		if fxTrack == "" {
			fxTrack = r[0].TrackID
		} else if r[0].TrackID != fxTrack {
			t.Fatalf("不重叠的特效应该放在同一条特效轨上")
		}
	}
	st := do(op("add_text", map[string]any{"text": "🎉", "sticker": true, "startUs": 0}))
	cur, _ := e.GetProject(p.ID)
	if tr := cur.FindTrack(st[0].TrackID); tr == nil || tr.Kind != TrackSticker {
		t.Fatal("贴纸没放进贴纸轨")
	}
	if tr := cur.FindTrack(fxTrack); tr == nil || tr.Kind != TrackEffect || tr.Name != "特效" {
		t.Fatal("特效轨不对")
	}
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_effect", map[string]any{"effect": "nope"})}); err == nil {
		t.Fatal("未知特效应报错")
	}
	// 贴纸要界面画，测试里把贴纸删掉只验证特效
	do(op("delete_clips", map[string]any{"clipIds": st[0].ClipIDs}))

	job, err := e.Export.Enqueue(p.ID, "test", ExportOptions{Dir: dir, Name: "fx"})
	if err != nil {
		t.Fatal(err)
	}
	jb := waitExport(t, e, job.ID)
	if jb.Status != "done" {
		t.Fatalf("导出失败: %s", jb.Error)
	}
	// 比较有特效 / 没特效的帧：原片在 x 秒的帧 vs 导出在 x 秒的帧
	frame := func(path string, sec float64) []byte {
		t.Helper()
		b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-ss", ff(sec), "-i", path, "-frames:v", "1", "-s", "160x90", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
		if err != nil || len(b) != 160*90*3 {
			t.Fatalf("取帧失败 %s@%v: %v", path, sec, err)
		}
		return b
	}
	diff := func(a, b []byte) float64 {
		s := 0
		for i := range a {
			d := int(a[i]) - int(b[i])
			if d < 0 {
				d = -d
			}
			s += d
		}
		return float64(s) / float64(len(a))
	}
	for i, f := range effects {
		at := float64(i) + 0.5
		d := diff(frame(vid, at), frame(jb.Output, at))
		t.Logf("%s：和原片平均差 %.1f", f, d)
		if d < 2.5 {
			t.Errorf("特效 %s 没有生效（差 %.1f）", f, d)
		}
	}
	if d := diff(frame(vid, 9.5), frame(jb.Output, 9.5)); d > 2.5 {
		t.Errorf("特效时间段外不该有变化（差 %.1f）", d)
	}
}
