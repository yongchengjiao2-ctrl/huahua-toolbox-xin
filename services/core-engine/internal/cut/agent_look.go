package cut

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// 看画面：内置 Agent 和 MCP 共用。原视频不离开本机，只送出抽好的小图。

type lookResult struct {
	JPEG  []byte
	Times []float64 // 素材内时间，秒；照片为空
	Text  string
}

func (e *Engine) grab(ctx context.Context, m *Media, at float64, box int) (image.Image, error) {
	ctx, cancel := context.WithTimeout(ctx, seekTime(30*time.Second, m.DurationUs))
	defer cancel()
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if at > 0 {
		args = append(args, "-ss", ff(at))
	}
	args = append(args, "-i", m.Path, "-an", "-frames:v", "1", "-vf",
		fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", box, box), "-c:v", "png", "-f", "image2pipe", "pipe:1")
	cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, args...)
	hideWindow(cmd)
	b, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(b) == 0 {
		return nil, errors.New("抽帧失败")
	}
	return png.Decode(bytes.NewReader(b))
}

// lookTimes 默认取每一份时长的中点；指定时间点时按给的来。
func lookTimes(durUs int64, frames int, times []float64) ([]float64, error) {
	dur := float64(durUs) / 1e6
	if len(times) > cutjob.LookFramesMax {
		return nil, fmt.Errorf("一次最多看 %d 个时间点", cutjob.LookFramesMax)
	}
	if len(times) > 0 {
		out := make([]float64, len(times))
		for i, t := range times {
			if !(t >= 0 && t <= dur+0.1) {
				return nil, fmt.Errorf("时间 %.1f 秒超出素材范围，素材长 %.1f 秒", t, dur)
			}
			out[i] = math.Min(t, dur)
		}
		return out, nil
	}
	if frames == 0 {
		frames = cutjob.LookFrames
	}
	if frames < 1 || frames > cutjob.LookFramesMax {
		return nil, fmt.Errorf("一次看 1 到 %d 帧", cutjob.LookFramesMax)
	}
	out := make([]float64, frames)
	for i := range out {
		out[i] = (float64(i) + 0.5) * dur / float64(frames)
	}
	return out, nil
}

// frameAt 抽一帧；片尾常常没有画面，往前找一点。
func (e *Engine) frameAt(ctx context.Context, m *Media, at float64, box int) (image.Image, error) {
	var last error
	for _, back := range []float64{0, 0.1, 0.5} {
		img, err := e.grab(ctx, m, math.Max(0, at-back), box)
		if err == nil {
			return img, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		last = err
	}
	return nil, last
}

func (e *Engine) lookAtMedia(ctx context.Context, m *Media, frames int, times []float64) (*lookResult, error) {
	if m == nil {
		return nil, errors.New("素材不存在")
	}
	if m.Kind != "video" && m.Kind != "image" {
		return nil, errors.New("音频没有画面")
	}
	if _, err := os.Stat(m.Path); err != nil {
		return nil, errors.New("素材文件不存在")
	}
	if !e.FFmpeg.Available {
		return nil, errors.New("未找到 FFmpeg，看不了画面")
	}
	if m.Kind == "image" {
		img, err := e.grab(ctx, m, 0, cutjob.LookPhoto)
		if err != nil {
			return nil, err
		}
		b, err := encodeJPEG(img)
		return &lookResult{JPEG: b, Text: fmt.Sprintf("照片「%s」", m.Name)}, err
	}
	at, err := lookTimes(m.DurationUs, frames, times)
	if err != nil {
		return nil, err
	}
	tiles, labels := make([]image.Image, len(at)), make([]string, len(at))
	if err = roughParallel(ctx, len(at), func(i int) (err error) {
		labels[i] = fmt.Sprintf("%.1fs", at[i])
		tiles[i], err = e.frameAt(ctx, m, at[i], cutjob.LookTile)
		return err
	}); err != nil {
		return nil, err
	}
	b, err := encodeJPEG(contactSheet(tiles, labels))
	return &lookResult{JPEG: b, Times: at, Text: fmt.Sprintf("「%s」的 %d 帧，从左到右、从上到下，左上角是素材内时间：%s", m.Name, len(at), strings.Join(labels, "、"))}, err
}

// materialOverview 发第一轮之前先给模型看一眼素材：一份素材看 6 帧，多份各取中间一帧，拼成一张图。
func (e *Engine) materialOverview(ctx context.Context, p *Project) (*lookResult, error) {
	var visual []*Media
	for _, m := range p.Media {
		if m.Kind == "video" || m.Kind == "image" {
			if _, err := os.Stat(m.Path); err == nil {
				visual = append(visual, m)
			}
		}
	}
	if len(visual) == 0 || !e.FFmpeg.Available {
		return nil, nil
	}
	if len(visual) == 1 {
		v, err := e.lookAtMedia(ctx, visual[0], 0, nil)
		if v != nil {
			v.Text += "；素材编号 " + visual[0].ID
		}
		return v, err
	}
	total := len(visual)
	visual = visual[:min(total, cutjob.LookFramesMax)]
	tiles, labels, lines := make([]image.Image, len(visual)), make([]string, len(visual)), make([]string, len(visual))
	err := roughParallel(ctx, len(visual), func(i int) (err error) {
		m := visual[i]
		labels[i], lines[i] = fmt.Sprint(i+1), fmt.Sprintf("%d 是 %s「%s」", i+1, m.ID, m.Name)
		tiles[i], err = e.frameAt(ctx, m, float64(m.DurationUs)/2e6, cutjob.LookTile)
		return err
	})
	if err != nil {
		return nil, err
	}
	b, err := encodeJPEG(contactSheet(tiles, labels))
	text := "每份素材中间的一帧，左上角是序号：" + strings.Join(lines, "；")
	if total > len(visual) {
		text += fmt.Sprintf("。另有 %d 份没有列出", total-len(visual))
	}
	return &lookResult{JPEG: b, Text: text}, err
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, img, &jpeg.Options{Quality: cutjob.LookQuality})
	return b.Bytes(), err
}

func contactSheet(tiles []image.Image, labels []string) image.Image {
	return sheetOf(tiles, labels, cutjob.LookColumns)
}

func sheetOf(tiles []image.Image, labels []string, columns int) image.Image {
	cw, ch := 1, 1
	for _, t := range tiles {
		cw, ch = max(cw, t.Bounds().Dx()), max(ch, t.Bounds().Dy())
	}
	cols := min(columns, len(tiles))
	rows := (len(tiles) + cols - 1) / cols
	out := image.NewRGBA(image.Rect(0, 0, cols*cw+(cols-1)*cutjob.LookGap, rows*ch+(rows-1)*cutjob.LookGap))
	draw.Draw(out, out.Bounds(), image.Black, image.Point{}, draw.Src)
	for i, t := range tiles {
		x, y := (i%cols)*(cw+cutjob.LookGap), (i/cols)*(ch+cutjob.LookGap)
		x, y = x+(cw-t.Bounds().Dx())/2, y+(ch-t.Bounds().Dy())/2
		draw.Draw(out, image.Rect(x, y, x+t.Bounds().Dx(), y+t.Bounds().Dy()), t, t.Bounds().Min, draw.Src)
		badge(out, x, y, labels[i])
	}
	return out
}

// 角标只用到数字、小数点和 s，内置点阵，不依赖系统字体。
var badgeGlyphs = map[rune][7]string{
	'0': {" ### ", "#   #", "#  ##", "# # #", "##  #", "#   #", " ### "},
	'1': {"  #  ", " ##  ", "  #  ", "  #  ", "  #  ", "  #  ", " ### "},
	'2': {" ### ", "#   #", "    #", "   # ", "  #  ", " #   ", "#####"},
	'3': {"#####", "   # ", "  #  ", "   # ", "    #", "#   #", " ### "},
	'4': {"   # ", "  ## ", " # # ", "#  # ", "#####", "   # ", "   # "},
	'5': {"#####", "#    ", "#### ", "    #", "    #", "#   #", " ### "},
	'6': {"  ## ", " #   ", "#    ", "#### ", "#   #", "#   #", " ### "},
	'7': {"#####", "    #", "   # ", "  #  ", " #   ", " #   ", " #   "},
	'8': {" ### ", "#   #", "#   #", " ### ", "#   #", "#   #", " ### "},
	'9': {" ### ", "#   #", "#   #", " ####", "    #", "   # ", " ##  "},
	'.': {"  ", "  ", "  ", "  ", "  ", "##", "##"},
	's': {"     ", "     ", " ####", "#    ", " ### ", "    #", "#### "},
}

func badge(dst *image.RGBA, x, y int, label string) {
	const k, pad = 3, 5
	w := 0
	for _, r := range label {
		w += (len(badgeGlyphs[r][0]) + 1) * k
	}
	draw.Draw(dst, image.Rect(x, y, x+w-k+2*pad, y+7*k+2*pad).Intersect(dst.Bounds()), image.NewUniform(color.RGBA{0, 0, 0, 200}), image.Point{}, draw.Over)
	at := x + pad
	for _, r := range label {
		g := badgeGlyphs[r]
		for row, line := range g {
			for col, c := range line {
				if c == '#' {
					px := image.Rect(at+col*k, y+pad+row*k, at+(col+1)*k, y+pad+(row+1)*k).Intersect(dst.Bounds())
					draw.Draw(dst, px, image.White, image.Point{}, draw.Src)
				}
			}
		}
		at += (len(g[0]) + 1) * k
	}
}

// renderStill 合成时间线某一刻的画面，长边 640。文字由界面用预览同一套代码画；界面没开时在 note 里说明。
func (e *Engine) renderStill(ctx context.Context, p *Project, atUs int64) (picture []byte, note string, err error) {
	total := p.DurationUs()
	if total <= 0 {
		return nil, "", errors.New("时间线是空的")
	}
	if atUs < 0 || atUs > total {
		return nil, "", fmt.Errorf("时间超出范围，成片长 %.1f 秒", float64(total)/1e6)
	}
	if !e.FFmpeg.Available {
		return nil, "", errors.New("未找到 FFmpeg，看不了画面")
	}
	const fps = 25
	const frameUs = Second / fps
	atUs = min(atUs, total-1)
	// 正在转场时要把整个转场都合成出来，只取其中一帧，进度才对
	from, to := atUs, atUs+1
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if tr := c.Transition; t.Kind == TrackVideo && !t.Hidden && tr != nil && atUs >= c.StartUs && atUs < c.StartUs+tr.DurationUs {
				from, to = min(from, max(0, c.StartUs)), max(to, c.StartUs+min(tr.DurationUs, c.DurationUs))
			}
		}
	}
	still := cloneProject(p)
	texts := cloneProject(p)
	still.Markers, texts.Markers = nil, nil
	var shown []string
	for i, t := range still.Tracks {
		var keep, words []*Clip
		tails := map[string]int64{}
		for _, c := range t.Clips {
			if t.Kind == TrackVideo {
				tails[c.ID] = tailUs(t, c)
			}
		}
		for _, c := range t.Clips {
			end := c.EndUs() + tails[c.ID] // 下一段转场时，上一段还在底下播
			if end <= from || c.StartUs > atUs {
				continue
			}
			if textLike(t.Kind) {
				if c.StartUs <= atUs && c.EndUs() > atUs && !t.Hidden {
					cp := *c
					cp.StartUs -= atUs
					words = append(words, &cp)
					shown = append(shown, "「"+clip(c.Text, 40)+"」")
				}
				continue
			}
			if (c.Kind == "video" || c.Kind == "compound") && t.Kind == TrackVideo {
				// 只要一帧：取这一刻对应的素材画面，不解码整段
				local := float64(max(0, min(atUs, end-1)-c.StartUs))
				at := int64(math.Round(srcAt(c, local)))
				if m := still.FindMedia(c.MediaID); m != nil {
					at = max(0, min(at, m.DurationUs-frameUs*2))
				} else if c.Compound != nil {
					at = max(0, min(at, c.Compound.endUs()-frameUs))
				}
				c.Kind, c.InUs, c.Speed, c.Reversed, c.Ramp = "freeze", at, 1, false, nil
			}
			keep = append(keep, c)
		}
		if t.Kind == TrackAudio {
			keep = nil
		}
		t.Clips = keep
		texts.Tracks[i].Clips = words
	}
	work, err := os.MkdirTemp(e.cacheRoot(), "still")
	if err != nil {
		return nil, "", errors.New("无法创建临时文件")
	}
	defer os.RemoveAll(work)
	W, H := cutjob.FrameLongEdge, cutjob.FrameLongEdge
	if p.Width >= p.Height {
		H = max(2, even(float64(W)*float64(p.Height)/float64(p.Width)))
	} else {
		W = max(2, even(float64(H)*float64(p.Width)/float64(p.Height)))
	}
	spec := &RenderSpec{Project: still, W: W, H: H, FPS: fps, WorkDir: work}
	if err := e.flatten(ctx, spec, func(string, float64) {}, func(string) {}); err != nil {
		return nil, "", err
	}
	still = spec.Project
	prep, err := e.prepareRender(ctx, spec, func(string, float64) {})
	if err != nil {
		return nil, "", err
	}
	a := from * fps / Second
	target := max(a, atUs*fps/Second)
	b := max(target+1, (to*fps+Second-1)/Second)
	// 渲染按帧取整，这里只要 atUs 这一刻：片段的起止往前靠到帧上，这一刻在场的一定画进目标帧
	for _, t := range still.Tracks {
		for _, c := range t.Clips {
			f0, f1 := c.StartUs*fps/Second, c.EndUs()*fps/Second
			if c.EndUs() > atUs {
				f1 = max(f1, target+1)
			}
			c.StartUs, c.DurationUs = f0*frameUs, max(1, f1-f0)*frameUs
		}
	}
	lists := map[string]string{}
	if len(shown) > 0 {
		wait, cancel := context.WithTimeout(ctx, 8*time.Second)
		job := &ExportJob{ID: newID("x"), Width: W, Height: H, FPS: fps, DurationUs: frameUs}
		keys, groups := TextGroups(texts)
		sprites, _ := e.Export.requestSprites(wait, job, texts, keys, groups, work, func(float64) {})
		cancel()
		e.Export.dropSprites(job.ID)
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		if sprites == nil {
			note = "画面里没有画出文字，因为剪辑界面没有响应。这一刻应有的文字：" + strings.Join(shown, "、") + "。文字的位置和大小没有核对。"
		}
		for k, st := range sprites {
			if len(st.Frames) > 0 {
				st.Frames = st.Frames[:1]
				st.Frames[0].DurUs = b * frameUs
			}
			if path, err := writeSpriteList(st, 0, b*frameUs, k+".ffconcat"); err == nil && path != "" {
				lists[k] = path
			}
		}
		spec.TextSprites = sprites
	}
	caps := e.caps(ctx, false)
	layers := buildLayers(still, prep.vis, spec.TextSprites)
	graph := strings.Replace(segmentGraph(spec, caps, layers, segment{a: a, b: b}, lists), "[vout]", "[whole]", 1)
	// 直接出 RGB：转成视频用的颜色再转回来会偏色
	graph = strings.Replace(graph, "scale=out_color_matrix=bt709:out_range=tv,format=yuv420p[whole]", "format=rgb24[whole]", 1)
	graph = strings.TrimRight(graph, "\n") + fmt.Sprintf(";\n[whole]trim=start_frame=%d:end_frame=%d,setpts=PTS-STARTPTS[vout]\n", target-a, target-a+1)
	script := filepath.Join(work, "still.graph")
	if err = os.WriteFile(script, []byte(graph), 0o644); err != nil {
		return nil, "", errors.New("无法创建临时文件")
	}
	out := filepath.Join(work, "still.png")
	args := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, scriptArgs(caps, script)...)
	args = append(args, "-map", "[vout]", "-frames:v", "1", "-c:v", "png", out)
	if log, err := ffOut(ctx, e, args...); err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", fmt.Errorf("合成画面失败：%s", lastLine(log))
	}
	picture, err = os.ReadFile(out)
	return picture, note, err
}

func (e *Engine) cacheRoot() string {
	dir := filepath.Join(e.DataDir, "cache")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// ---------- MCP ----------

func lookTool() mcpTool {
	return mcpTool{Name: "look_at_media", Title: "看素材", Description: "看素材画面：视频默认抽 6 帧拼成一张图，左上角标着素材内时间；图片直接返回。看完用 note_media 记下要点，下次不用重看。",
		InputSchema: obj(map[string]any{"mediaId": str("素材 ID"), "frames": intg("抽几帧，1-12，默认 6"), "times": arr(num("秒"), "指定时间点（秒），最多 12 个；给了就不用 frames"), "projectId": projectIDProp}, "mediaId"),
		run: func(ctx context.Context, e *Engine, client string, args json.RawMessage) (any, error) {
			a, err := decode[struct {
				lookArgs
				ProjectID string `json:"projectId"`
			}](args)
			if err != nil {
				return nil, err
			}
			p, err := e.GetProject(a.ProjectID)
			if err != nil {
				return nil, err
			}
			m := p.FindMedia(a.MediaID)
			v, err := e.lookAtMedia(ctx, m, a.Frames, a.Times)
			if err != nil {
				return nil, err
			}
			text := v.Text
			if note := m.SceneNote(); note != "" {
				text += "\n已有笔记：" + note
			}
			return mcpContent{{"type": "text", "text": text}, {"type": "image", "data": base64.StdEncoding.EncodeToString(v.JPEG), "mimeType": "image/jpeg"}}, nil
		}}
}

type mcpContent []map[string]any

type lookArgs struct {
	MediaID string    `json:"mediaId"`
	Frames  int       `json:"frames"`
	Times   []float64 `json:"times"`
}
