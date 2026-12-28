package cut

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var frameRatios = []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"}

// 换比例的参数：写错要报错，不填和以前一样。
func TestExportRatioOptions(t *testing.T) {
	p := NewProject("x", "16:9")
	for _, c := range []struct {
		o    ExportOptions
		w, h int
	}{
		{ExportOptions{Resolution: "1080"}, 1920, 1080}, {ExportOptions{Resolution: "1080", Ratio: "9:16"}, 1080, 1920},
		{ExportOptions{Resolution: "720", Ratio: "1:1"}, 720, 720}, {ExportOptions{Resolution: "2160", Ratio: "3:4"}, 2160, 2880},
		{ExportOptions{Resolution: "source", Ratio: "21:9"}, 2560, 1080}, {ExportOptions{Resolution: "1080", Ratio: "16:9"}, 1920, 1080},
	} {
		normalizeOptions(&c.o, p)
		if err := normalizeFrame(&c.o, p); err != nil {
			t.Fatal(err)
		}
		if w, h := exportDims(p, c.o); w != c.w || h != c.h {
			t.Errorf("%+v 得到 %d×%d", c.o, w, h)
		}
	}
	for _, o := range []ExportOptions{{Ratio: "2:1"}, {Ratio: "9:16", Fit: "stretch"}, {Ratio: "9:16", Fit: "contain", Fill: "red"}} {
		if normalizeFrame(&o, p) == nil {
			t.Errorf("%+v 应该报错", o)
		}
	}
	same := ExportOptions{Ratio: "16:9", Fit: "contain"}
	if _ = normalizeFrame(&same, p); same.Ratio != "" || newReframe(p, same, 1920, 1080) != nil {
		t.Error("和工程一样的比例不该做任何处理")
	}
}

// 文字换到任何比例都完整留在安全区里；从画面外飞进来的仍从画面外开始。
func TestReframeTextStaysInside(t *testing.T) {
	for _, from := range frameRatios {
		p := NewProject("x", from)
		text := func(s string, x, y, size float64) *Clip {
			return &Clip{ID: newID("c"), Kind: "text", Text: s, DurationUs: 4 * Second, Transform: Transform{X: x, Y: y, Scale: 1, Opacity: 1}, Style: &TextStyle{Size: size, Color: "#fff"}}
		}
		short := math.Min(1, float64(p.Width)/float64(p.Height))
		a, b, c, d := text("一句十二个字的字幕放在下面", 0, -0.85, 0.055*short), text("左上", -0.75, 0.85, 0.05*short), text("⭐", 0.8, 0.8, 0.1*short), text("飞进来", 0, 0, 0.05*short)
		d.Keyframes = []Keyframe{{AtUs: 0, Property: "x", Value: -1.6}, {AtUs: Second, Property: "x", Value: 0.7}}
		p.Tracks[0].Clips = []*Clip{a, b, c, d}
		before := string(snapshot(p))
		for _, to := range frameRatios {
			dim := ratioDims[to]
			q, long := reframeText(p, dim[0], dim[1])
			if long > 0 {
				t.Errorf("%s→%s 不该有放不下的", from, to)
			}
			asp := float64(dim[0]) / float64(dim[1])
			for i, k := range q.Tracks[0].Clips {
				w, h := textBox(k)
				x, y := AnimValue(k, "x", 4*Second), AnimValue(k, "y", 4*Second)
				if math.Abs(x)+w/asp > textSafe+0.001 || math.Abs(y)+h > textSafe+0.001 {
					t.Errorf("%s→%s 第 %d 条出了安全区：x=%.3f 半宽 %.3f y=%.3f 半高 %.3f", from, to, i, x, w/asp, y, h)
				}
				if v := AnimValue(k, "x", 0); i == 3 && v+w/asp > -1 {
					t.Errorf("%s→%s 飞入的起点进了画面：%.3f", from, to, v)
				}
			}
		}
		if string(snapshot(p)) != before {
			t.Fatal("工程被改动了")
		}
	}
}

// 横屏字幕换到竖屏：先折行，断在标点或词之间，最多两行；还放不下才缩，不小于 80%；双语两条轨不相压、上下顺序不变。
func TestReframeTextWraps(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"我们一直都在这里，等你回来告诉我答案", "我们一直都在这里，\n等你回来告诉我答案"},
		{"今天我们一起来看看这个视频是怎么剪辑出来的", ""},
		{"I have been waiting here for a very long time", ""},
		{"短句", "短句"},
		{"我以为你再也不会回到这栋老房子里来", "我以为你再也不会回到\n这栋老房子里来"},
	} {
		got := wrapText(c.in, 12.5, 0)
		if c.want != "" && got != c.want {
			t.Errorf("%q 折成 %q", c.in, got)
		}
		if n := strings.Count(got, "\n"); n > 1 || strings.ReplaceAll(strings.ReplaceAll(got, "\n", ""), " ", "") != strings.ReplaceAll(c.in, " ", "") {
			t.Errorf("%q 折坏了：%q", c.in, got)
		}
		t.Logf("%q", got)
	}
	if got := wrapText("Where have you been all this time\n这么长时间你到底去了哪里", 11, 0); len(strings.Split(got, "\n")) != 4 || !strings.HasPrefix(got, "Where") {
		t.Errorf("双语折成 %q", got)
	}

	p := NewProject("x", "16:9")
	line := func(s string, y, size float64) *Clip {
		return &Clip{ID: newID("c"), Kind: "text", Text: s, DurationUs: 2 * Second, Transform: Transform{Y: y, Scale: 1, Opacity: 1}, Style: &TextStyle{Size: size, Color: "#fff"}}
	}
	en, zh := line("I thought you would never come back to this old house again", -0.62, 46.0/1080), line("我以为你再也不会回到这栋老房子里来了，没想到今天又见面了", -0.75, 60.0/1080)
	p.Tracks = append([]*Track{{ID: "en", Kind: TrackText, Clips: []*Clip{en}}, {ID: "zh", Kind: TrackText, Clips: []*Clip{zh}}}, p.Tracks...)
	q, long := reframeText(p, 1080, 1920)
	e2, z2 := q.Tracks[0].Clips[0], q.Tracks[1].Clips[0]
	_, eh := textBox(e2)
	_, zh2 := textBox(z2)
	if strings.Count(e2.Text, "\n") != 1 || strings.Count(z2.Text, "\n") != 1 || long != 0 {
		t.Errorf("没有折成两行：%q %q，放不下 %d", e2.Text, z2.Text, long)
	}
	if e2.Transform.Y-z2.Transform.Y < eh+zh2-1e-6 {
		t.Errorf("英文和中文叠在一起：%.3f %.3f，半高 %.3f %.3f", e2.Transform.Y, z2.Transform.Y, eh, zh2)
	}
	for _, k := range [][2]*Clip{{en, e2}, {zh, z2}} {
		if px := k[1].Style.Size * 1920 / (k[0].Style.Size * 1080); px < textShrink-1e-9 || px > 1+1e-9 {
			t.Errorf("字号变成原来的 %.2f", px)
		}
	}
	zh.Text = strings.Repeat("这一句特别特别长", 8)
	if _, long = reframeText(p, 1080, 1920); long != 1 {
		t.Errorf("放不下的应有 1 条，得到 %d", long)
	}
}

func TestCutPictures(t *testing.T) {
	p := NewProject("x", "16:9")
	p.Media = []*Media{{ID: "m", Kind: "video", Width: 1000, Height: 1000}}
	pip := func(x float64) *Clip {
		return &Clip{ID: newID("c"), Kind: "video", MediaID: "m", DurationUs: Second, Transform: Transform{X: x, Scale: 0.3, Opacity: 1}}
	}
	p.Tracks = []*Track{{ID: "a", Kind: TrackVideo, Clips: []*Clip{pip(0), pip(0.6)}}, {ID: "m", Kind: TrackVideo, Main: true, Clips: []*Clip{{ID: "s", Kind: "solid", DurationUs: Second, Transform: defaultTransform()}}}}
	o := ExportOptions{Ratio: "9:16", Fit: "crop"}
	if n := cutPictures(p, newReframe(p, o, 1080, 1920)); n != 1 {
		t.Errorf("应有 1 段被裁到，得到 %d", n)
	}
}

// 换帧率：时间点都在新的帧上，相邻的仍相接，同一时刻放的仍是素材的同一处，速度不变。
func TestRegridKeepsSync(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p := regionFixture(t, e)
	for _, fps := range []int{24, 25, 50, 60} {
		q := regrid(p, fps)
		on := func(us int64) bool { return abs64(frameUs(frameOf(us, fps), fps)-us) <= 1 }
		for ti, tr := range q.Tracks {
			for i, c := range tr.Clips {
				o := p.Tracks[ti].Clips[i]
				if tr.Kind == TrackAudio {
					a, _ := json.Marshal(c)
					b, _ := json.Marshal(o)
					if string(a) != string(b) {
						t.Errorf("%d 帧：声音片段被改了", fps)
					}
					continue
				}
				if !on(c.StartUs) || !on(c.EndUs()) {
					t.Errorf("%d 帧：%s 的起止 %d–%d 不在帧上", fps, c.ID, c.StartUs, c.EndUs())
				}
				if i > 0 && abs64(tr.Clips[i-1].EndUs()-c.StartUs) > 1 && abs64(p.Tracks[ti].Clips[i-1].EndUs()-o.StartUs) <= 1 {
					t.Errorf("%d 帧：%s 和上一段分开了", fps, c.ID)
				}
				for _, k := range c.Keyframes {
					if !on(c.StartUs + k.AtUs) {
						t.Errorf("%d 帧：关键帧 %s@%d 不在帧上", fps, k.Property, k.AtUs)
					}
				}
				if clipRamp(o) == nil && math.Abs(constSpeed(c)-constSpeed(o)) > 1e-9 {
					t.Errorf("%d 帧：%s 变速了", fps, c.ID)
				}
				mid := o.StartUs + o.DurationUs/2
				if a, b := srcAt(c, float64(mid-c.StartUs)), srcAt(o, float64(mid-o.StartUs)); c.Kind == "video" && math.Abs(a-b) > 21000 {
					t.Errorf("%d 帧：%s 画面偏了 %.0f 微秒", fps, c.ID, a-b)
				}
			}
		}
	}
}

func framePixels(t *testing.T, e *Engine, path string, at float64, w, h int) []byte {
	t.Helper()
	b, err := exec.Command(e.FFmpeg.FFmpegPath, "-v", "error", "-ss", ff(at), "-i", path, "-frames:v", "1", "-s", fmt.Sprintf("%dx%d", w, h), "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil || len(b) < w*h*3 {
		t.Fatalf("取不到画面 %v", err)
	}
	return b
}

// frameFixture：横屏工程。底下是左红右绿、中间灰的画面，上面压一条伸出画面右边的蓝色画中画，再来一条整幅特效。
func frameFixture(t *testing.T, e *Engine) *Project {
	t.Helper()
	dir := t.TempDir()
	vid, pip := filepath.Join(dir, "底.mp4"), filepath.Join(dir, "窗.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "color=gray:s=640x360:r=30:d=3", "-f", "lavfi", "-i", "sine=f=440:d=3", "-vf", "drawbox=x=0:y=0:w=64:h=360:c=red:t=fill,drawbox=x=576:y=0:w=64:h=360:c=lime:t=fill", "-shortest", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac")
	synth(t, e, pip, "-f", "lavfi", "-i", "color=blue:s=200x200:r=30:d=3", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	p, _ := e.CreateProject("比例", "16:9")
	p, added, fails, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{vid, pip})
	if err != nil || len(added) != 2 {
		t.Fatal(err, fails)
	}
	p = cloneProject(p)
	p.FPS = 30
	mk := func(i int, tr Transform) *Clip {
		return &Clip{ID: newID("c"), Kind: "video", MediaID: added[i].ID, DurationUs: 2 * Second, Speed: 1, Volume: 1, Transform: tr}
	}
	p.Tracks = []*Track{{ID: "fx", Kind: TrackEffect, Clips: []*Clip{{ID: "e", Kind: "effect", Effects: []string{"rgb"}, StartUs: 0, DurationUs: Second}}},
		{ID: "pip", Kind: TrackVideo, Name: "画中画", Clips: []*Clip{mk(1, Transform{X: 0.95, Scale: 0.3, Opacity: 1})}},
		{ID: "main", Kind: TrackVideo, Name: "主轨", Main: true, Clips: []*Clip{mk(0, defaultTransform())}}}
	return p
}

// 六种比例 × 三种处理：宽高、帧率、时长、裁掉和留白的位置都对，工程不变。
func TestExportRatios(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p := frameFixture(t, e)
	before := string(snapshot(p))
	for _, r := range frameRatios {
		for _, way := range [][2]string{{"crop", ""}, {"contain", "black"}, {"contain", "blur"}} {
			o := ExportOptions{Format: "mp4", Resolution: "480", Quality: "low", FPS: 24, Ratio: r, Fit: way[0], Fill: way[1]}
			name := r + way[0] + way[1]
			j := exportSnap(t, e, p, o)
			out, err := exec.Command(e.FFmpeg.FFprobePath, "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height,r_frame_rate,nb_frames:format=duration", "-of", "csv=p=0", j.Output).Output()
			if want := fmt.Sprintf("%d,%d,24/1,48", j.Width, j.Height); err != nil || !strings.HasPrefix(string(out), want) {
				t.Errorf("%s：ffprobe %s，应为 %s", name, out, want)
			}
			if j.Ratio != r {
				t.Errorf("%s：任务里的比例是 %q", name, j.Ratio)
			}
			pix := framePixels(t, e, j.Output, 1.5, j.Width, j.Height)
			at := func(x, y float64) (int, int, int) { // 0..1
				i := (int(y*float64(j.Height-1))*j.Width + int(x*float64(j.Width-1))) * 3
				return int(pix[i]), int(pix[i+1]), int(pix[i+2])
			}
			a, b := 16.0/9, float64(ratioDims[r][0])/float64(ratioDims[r][1])
			if r0, g0, b0 := at(0.5, 0.5); max(abs(r0-128), abs(g0-128), abs(b0-128)) > 12 {
				t.Errorf("%s：正中间应是灰色，得到 %d %d %d", name, r0, g0, b0)
			}
			lr, lg, _ := at(0.02, 0.5)
			red := lr > 180 && lg < 80
			if way[0] == "crop" {
				if vis := math.Min(1, b/a); red != (vis > 0.85) {
					t.Errorf("%s：左边红条在不在不对（%d %d）", name, lr, lg)
				}
				continue
			}
			if b > a+0.01 { // 左右留白
				if way[1] == "black" && max(lr, lg) > 12 {
					t.Errorf("%s：左边留白不是黑的", name)
				}
				edge := (1 - a/b) / 2
				if r1, g1, _ := at(edge+0.02, 0.5); r1 < 180 || g1 > 80 {
					t.Errorf("%s：画面左沿不在该在的位置", name)
				}
			} else if !red {
				t.Errorf("%s：完整显示时左边红条不见了", name)
			} else if b < a-0.01 {
				tr, tg, tb := at(0.5, 0.02)
				if dark := max(tr, tg, tb) < 12; dark != (way[1] == "black") {
					t.Errorf("%s：上边留白颜色不对 %d %d %d", name, tr, tg, tb)
				}
			}
		}
	}
	if string(snapshot(p)) != before {
		t.Fatal("工程被改动了")
	}
}

// 剪映草稿：画布、帧率字段正确；按剪映的规则把每个片段摆回画布，和 MP4 里的位置一样。
func TestExportJianyingRatios(t *testing.T) {
	e := testEngine(t)
	if !e.FFmpeg.Available || e.FFmpeg.FFprobePath == "" {
		t.Skip("no ffmpeg")
	}
	p := frameFixture(t, e)
	type seg struct {
		Mat  string         `json:"material_id"`
		Clip map[string]any `json:"clip"`
	}
	for _, r := range append([]string{""}, frameRatios...) {
		for _, fit := range []string{"crop", "contain"} {
			for _, fps := range []int{0, 24, 60} {
				j := exportSnap(t, e, p, ExportOptions{Format: "jianying", Ratio: r, Fit: fit, FPS: fps})
				b, err := os.ReadFile(filepath.Join(j.Output, "draft_content.json"))
				if err != nil {
					t.Fatal(err)
				}
				var d struct {
					Canvas    struct{ Width, Height int } `json:"canvas_config"`
					FPS       float64                     `json:"fps"`
					Duration  int64                       `json:"duration"`
					Materials struct {
						Videos []struct {
							ID            string
							Width, Height int
							Crop          map[string]float64
						}
					}
					Tracks []struct {
						Type     string
						Segments []seg
					}
				}
				if err := json.Unmarshal(b, &d); err != nil {
					t.Fatal(err)
				}
				name := fmt.Sprint(r, fit, fps)
				W, H := 1920, 1080
				if r != "" {
					W, H = ratioDims[r][0], ratioDims[r][1]
				}
				wantFPS := float64(fps)
				if fps == 0 {
					wantFPS = 30
				}
				if d.Canvas.Width != W || d.Canvas.Height != H || d.FPS != wantFPS || d.Duration != 2*Second || j.FPS != int(wantFPS) {
					t.Errorf("%s：画布 %v 帧率 %v 时长 %d", name, d.Canvas, d.FPS, d.Duration)
				}
				k := math.Min(float64(W)/1920, float64(H)/1080)
				if fit == "crop" {
					k = math.Max(float64(W)/1920, float64(H)/1080)
				}
				var boxes [][4]float64
				for _, tr := range d.Tracks {
					if tr.Type != "video" {
						continue
					}
					for _, s := range tr.Segments {
						i := slices.IndexFunc(d.Materials.Videos, func(v struct {
							ID            string
							Width, Height int
							Crop          map[string]float64
						}) bool {
							return v.ID == s.Mat
						})
						m := d.Materials.Videos[i]
						sw, sh := float64(m.Width)*(m.Crop["upper_right_x"]-m.Crop["upper_left_x"]), float64(m.Height)*(m.Crop["lower_left_y"]-m.Crop["upper_left_y"])
						px := math.Min(float64(W)/sw, float64(H)/sh) * s.Clip["scale"].(map[string]any)["x"].(float64)
						pos := s.Clip["transform"].(map[string]any)
						cx, cy := pos["x"].(float64)*float64(W)/2, pos["y"].(float64)*float64(H)/2
						boxes = append(boxes, [4]float64{cx - sw*px/2, cx + sw*px/2, cy, sh * px})
					}
				}
				// 主轨铺满工程画面；画中画 324 像素见方，中心在 912，伸出右边的在完整显示时裁到 960
				right := (912 + 162.0) * k
				if fit == "contain" && r != "" && r != "16:9" {
					right = 960 * k
				}
				want := [][4]float64{{-960 * k, 960 * k, 0, 1080 * k}, {(912 - 162.0) * k, right, 0, 324 * k}}
				for i := range want {
					for n := range want[i] {
						if math.Abs(boxes[i][n]-want[i][n]) > 2 {
							t.Errorf("%s：第 %d 段在 %.0f，应在 %.0f", name, i, boxes[i], want[i])
							break
						}
					}
				}
			}
		}
	}
}
