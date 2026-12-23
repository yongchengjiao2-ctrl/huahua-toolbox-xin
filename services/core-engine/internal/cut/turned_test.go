package cut

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
)

// 手机竖拍：文件里是横的画面加旋转标记。导入、原始比例画布、缩略图、给 Agent 看的尺寸和导出都按转正后的样子。
func TestTurnedVideo(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	dir, ctx, ui := t.TempDir(), context.Background(), Actor{Kind: "ui"}
	flat := filepath.Join(dir, "无标记.mp4")
	synth(t, e, flat, "-f", "lavfi", "-i", "testsrc=size=1280x720:rate=30:duration=2", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	// 缩成 16×16 比颜色：方向不对或多了黑边都会差很多
	small := func(path string) []byte {
		t.Helper()
		b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-ss", "0.5", "-i", path, "-frames:v", "1", "-vf", "scale=16:16:flags=area", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
		if err != nil || len(b) != 768 {
			t.Fatal(path, len(b), err)
		}
		return b
	}
	for _, turn := range []int{0, 90, -90, 180} {
		path, w, h := flat, 1280, 720
		if turn != 0 {
			path = filepath.Join(dir, fmt.Sprintf("转%d.mp4", turn))
			synth(t, e, path, "-display_rotation", fmt.Sprint(turn), "-i", flat, "-c", "copy")
		}
		if turn == 90 || turn == -90 {
			w, h = h, w
		}
		size := func(what string, gw, gh int) {
			t.Helper()
			if gw != w || gh != h {
				t.Fatalf("转 %d° %s：%d×%d，应是 %d×%d", turn, what, gw, gh, w, h)
			}
		}
		p, _ := e.CreateProject("竖拍", RatioOriginal)
		p, added, fails, err := e.ImportPaths(ctx, p.ID, ui, []string{path})
		if err != nil || len(added) != 1 {
			t.Fatal(err, fails)
		}
		m := added[0]
		size("素材", m.Width, m.Height)
		size("画布", p.Width, p.Height)
		info, err := e.probeSrc(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		size("导出时读到的", info.W, info.H)
		d, err := e.MediaDetail(ctx, p.ID, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		size("素材信息", d.Width, d.Height)
		if _, _, err = e.Do(p.ID, ui, "", []Op{op("add_clip", map[string]any{"mediaId": m.ID})}); err != nil {
			t.Fatal(err)
		}
		j, err := e.Export.Enqueue(p.ID, "ui", ExportOptions{Resolution: "720", FPS: 30, Dir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if j = waitExport(t, e, j.ID); j.Status != "done" {
			t.Fatalf("%+v", j)
		}
		out, err := e.probeSrc(ctx, j.Output)
		if err != nil || out.Rotate != 0 {
			t.Fatal(out, err)
		}
		size("成片", out.W, out.H)
		a, b, diff := small(path), small(j.Output), 0
		for i := range a {
			diff += max(int(a[i])-int(b[i]), int(b[i])-int(a[i]))
		}
		if diff /= len(a); diff > 8 {
			t.Fatalf("转 %d° 成片画面和原片不一样：平均差 %d", turn, diff)
		}

		// 旧草稿：素材宽高记反、画布是横的。重新导入同一个文件只改正素材，不动画布；再选一次原始比例才换
		if w < h {
			e.mu.Lock()
			old := e.projects[p.ID]
			old.Width, old.Height = h, w
			old.Media[0].Width, old.Media[0].Height = h, w
			e.mu.Unlock()
			p, _, _, err = e.ImportPaths(ctx, p.ID, ui, []string{path})
			if err != nil || len(p.Media) != 1 || p.Width != h || p.Height != w {
				t.Fatal("画布被动了", p.Width, p.Height, err)
			}
			size("重新导入后的素材", p.Media[0].Width, p.Media[0].Height)
			if p, _, err = e.Do(p.ID, ui, "", []Op{op("set_project", map[string]any{"ratio": RatioOriginal})}); err != nil {
				t.Fatal(err)
			}
			size("重选原始比例后的画布", p.Width, p.Height)
		}
	}
}
