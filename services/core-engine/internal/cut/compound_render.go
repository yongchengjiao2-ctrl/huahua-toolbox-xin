package cut

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// 复合片段的渲染：先把它们变成现有流程认得的东西，再照常渲染。
//   - 外面没有任何改动的，摊平成几条普通轨道，画面和不合成时一样，也不多花时间；
//   - 其余的把里面渲染成一段中间视频（上半是颜色，下半是透明度，声音一起），再当普通视频套上外面的调整。

type flattener struct {
	e        *Engine
	ctx      context.Context
	w, h     int // 整条时间线的输出大小
	fps      int
	dir      string
	progress func(string, float64)
	warn     func(string)
	keep     func(p *Project, c *Clip) bool // 剪映草稿用：为真时先留着，由调用方处理
	n        int
}

func hasCompound(tracks []*Track) bool {
	return slices.ContainsFunc(tracks, func(t *Track) bool {
		return slices.ContainsFunc(t.Clips, func(c *Clip) bool { return c.Compound != nil })
	})
}

// flat 返回不含复合片段的副本；本来就没有时原样返回。[from, to) 之外的不处理。
func (f *flattener) flat(p *Project, from, to int64) (*Project, error) {
	if !hasCompound(p.Tracks) {
		return p, nil
	}
	out := cloneProject(p)
	for expandPlain(out) { // 摊平以后里面可能还有复合片段
	}
	for _, t := range out.Tracks {
		for i, c := range t.Clips {
			if c.Compound == nil || t.Hidden && t.Kind != TrackAudio || c.StartUs >= to || c.EndUs()+tailUs(t, c) <= from {
				continue
			}
			m, n, err := f.bake(out, t, c)
			if err != nil {
				return nil, err
			}
			out.Media = append(out.Media, m)
			t.Clips[i] = n
		}
	}
	return out, nil
}

// expandPlain 摊平一个外面没有改动的复合片段，摊了返回真。会影响下面画面的特效、混合模式留在里面才对，不摊。
func expandPlain(p *Project) bool {
	for ti, t := range p.Tracks {
		for ci, c := range t.Clips {
			if c.Compound == nil || !plainOuter(c) || c.Compound.Width*p.Height != c.Compound.Height*p.Width || tailUs(t, c) > 0 {
				continue
			}
			in := p.inside(c)
			if ducking(in) || soloing(in) || slices.ContainsFunc(in.Tracks, func(x *Track) bool {
				return !x.Hidden && (x.Kind == TrackEffect && len(x.Clips) > 0 || slices.ContainsFunc(x.Clips, func(k *Clip) bool { return k.Blend != "" }))
			}) {
				continue
			}
			var add []*Track
			for _, x := range in.Tracks {
				if len(x.Clips) == 0 || t.Kind == TrackAudio && x.Kind != TrackAudio {
					continue
				}
				n := *x
				n.Main, n.Locked, n.Solo = false, false, t.Solo
				n.Muted, n.Hidden, n.VolumeDB = x.Muted || t.Muted, x.Hidden || t.Hidden && t.Kind != TrackAudio, x.VolumeDB+t.VolumeDB
				n.Clips = nil
				for _, k := range x.Clips {
					k.StartUs += c.StartUs
					n.Clips = append(n.Clips, k)
				}
				add = append(add, &n)
			}
			t.Clips = slices.Delete(slices.Clone(t.Clips), ci, ci+1)
			p.Tracks = slices.Insert(slices.Clone(p.Tracks), ti, add...)
			return true
		}
	}
	return false
}

// bake 把一个复合片段渲染成素材，返回素材和替换它的普通片段。
func (f *flattener) bake(p *Project, t *Track, c *Clip) (*Media, *Clip, error) {
	in := p.inside(c)
	total := c.Compound.endUs()
	k := float64(f.w) / float64(max(1, p.Width))
	W, H := even(float64(in.Width)*k), even(float64(in.Height)*k)
	fps := f.fps
	if s := constSpeed(c); s < 0.999 { // 慢放时多渲染几帧，不会一顿一顿
		fps = min(max(fps, 120), fps*int(math.Ceil(1/s)))
	}
	lo, hi := clipSourceRange(c)
	still := c.Kind == "freeze"
	if still {
		lo = min(float64(c.InUs), float64(total)-1e6/float64(fps))
		hi = lo
	} else if tail := float64(tailUs(t, c)); tail > 0 {
		if more := tail * speedAt(c, float64(c.DurationUs)); c.Reversed {
			lo -= more
		} else {
			hi += more
		}
	}
	f0 := max(0, int64(math.Floor(lo*float64(fps)/1e6+1e-6)))
	f1 := max(f0+1, int64(math.Ceil(math.Min(hi, float64(total))*float64(fps)/1e6-1e-6)))
	if still {
		f1 = f0 + 1
	}
	f.n++
	dir := filepath.Join(f.dir, fmt.Sprintf("compound%02d", f.n))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	f.progress("合成「"+clip(c.Name, 20)+"」", 0)
	sound := t.Kind == TrackAudio
	path, audio, err := f.renderInside(in, dir, W, H, fps, f0, f1, still, sound)
	if err != nil {
		return nil, nil, fmt.Errorf("合成复合片段「%s」失败：%w", c.Name, err)
	}
	m := &Media{ID: newID("m"), Name: c.Name, Path: path, Kind: "video", DurationUs: frameUs(f1-f0, fps), Width: W, Height: H, HasAudio: audio, packed: true}
	n := *c
	n.Compound, n.MediaID, n.Kind = nil, m.ID, "video"
	n.InUs = max(0, c.InUs-frameUs(f0, fps))
	switch {
	case still:
		m.Kind, m.packed, n.Kind, n.InUs = "image", false, "image", 0
	case sound:
		m.Kind, m.packed, n.Kind = "audio", false, "audio"
	}
	return m, &n, nil
}

// renderInside 渲染里面这条时间线的 [f0, f1) 帧。still 时出一张带透明的图片；soundOnly 时只出声音。
func (f *flattener) renderInside(in *Project, dir string, W, H, fps int, f0, f1 int64, still, soundOnly bool) (string, bool, error) {
	e, ctx := f.e, f.ctx
	from, to := frameUs(f0, fps), frameUs(f1, fps)
	spans, _, err := e.duckSpans(ctx, in, true)
	if err != nil {
		return "", false, err
	}
	sub := &flattener{e: e, ctx: ctx, w: W, h: H, fps: fps, dir: dir, progress: f.progress, warn: f.warn}
	flat, err := sub.flat(in, from, to)
	if err != nil {
		return "", false, err
	}
	spec := &RenderSpec{Project: flat, W: W, H: H, FPS: fps, WorkDir: dir, FromUs: from, ToUs: to, clear: true, single: still, voices: &spans}
	prep, err := e.prepareRender(ctx, spec, func(string, float64) {})
	if err != nil {
		return "", false, err
	}
	for _, w := range prep.warns {
		f.warn(w)
	}
	caps := e.caps(ctx, false)
	run := func(args ...string) error {
		out, err := ffOut(ctx, e, append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)...)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s", lastLine(out))
		}
		return nil
	}
	script := func(name, graph string) ([]string, error) {
		path := filepath.Join(dir, name)
		return scriptArgs(caps, path), os.WriteFile(path, []byte(graph), 0o644)
	}

	wav := ""
	if len(prep.auds) > 0 && !still {
		wav = filepath.Join(dir, "inside.wav")
		args, err := script("inside.audio", audioRange(prep.auds, float64(from)/1e6, float64(to)/1e6))
		if err != nil {
			return "", false, err
		}
		if err := run(append(args, "-map", "[aout]", "-c:a", "pcm_s16le", "-ar", "48000", wav)...); err != nil {
			return "", false, err
		}
	}
	if soundOnly {
		if wav == "" { // 里面全静音：给一段无声的，时间还在
			wav = filepath.Join(dir, "inside.wav")
			if err := run("-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-t", ff(float64(to-from)/1e6), "-c:a", "pcm_s16le", wav); err != nil {
				return "", false, err
			}
		}
		return wav, true, nil
	}

	if keys, groups := textGroupsIn(flat, from, to); len(keys) > 0 {
		job := &ExportJob{ID: newID("x"), Width: W, Height: H, FPS: fps, DurationUs: to, Options: ExportOptions{StartUs: from, EndUs: to}}
		sprites, w := e.Export.requestSprites(ctx, job, flat, keys, groups, dir, func(float64) {})
		e.Export.dropSprites(job.ID)
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		if w != "" {
			f.warn(w)
		}
		spec.TextSprites = sprites
	}
	layers := buildLayers(flat, prep.vis, spec.TextSprites)
	all := max(f1, int64(math.Ceil(float64(flat.DurationUs())/1e6*float64(fps)-1e-6)))
	segs, skip := planRange(layers, f0, f1, all, fps)
	segs[0].skip = skip
	e.measureCuts(ctx, layers, segs, fps)
	var files []string
	for i, sg := range segs {
		lists := map[string]string{}
		for k, st := range spec.TextSprites {
			if path, err := writeSpriteList(st, frameUs(sg.a, fps), frameUs(sg.b, fps), fmt.Sprintf("inside%03d.ffconcat", i)); err == nil && path != "" {
				lists[k] = path
			}
		}
		args, err := script(fmt.Sprintf("inside%03d.graph", i), segmentGraph(spec, caps, layers, sg, lists))
		if err != nil {
			return "", false, err
		}
		frames := strconv.FormatInt(min(sg.b, f1)-sg.a-sg.skip, 10)
		out := filepath.Join(dir, fmt.Sprintf("inside%03d.mov", i))
		if still {
			out = filepath.Join(dir, "inside.png")
			args = append(args, "-map", "[vout]", "-frames:v", "1", "-c:v", "png", out)
		} else {
			args = append(args, "-map", "[vout]", "-an", "-frames:v", frames, "-r", strconv.Itoa(fps), "-c:v", "libx264", "-preset", "veryfast", "-crf", "8", "-bf", "0", "-pix_fmt", "yuv444p",
				"-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709", "-color_range", "tv", "-video_track_timescale", "90000", out)
		}
		if err := run(args...); err != nil {
			return "", false, err
		}
		f.progress("合成复合片段", float64(i+1)/float64(len(segs)))
		if still {
			return out, false, nil
		}
		files = append(files, out)
	}
	list := filepath.Join(dir, "inside.txt")
	var b strings.Builder
	for _, p := range files {
		fmt.Fprintf(&b, "file %s\n", fq2concat(p))
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o644); err != nil {
		return "", false, err
	}
	out := filepath.Join(dir, "inside.mov")
	args := []string{"-f", "concat", "-safe", "0", "-i", list}
	if wav != "" {
		args = append(args, "-i", wav, "-map", "0:v:0", "-map", "1:a:0")
	}
	if err := run(append(args, "-c", "copy", "-video_track_timescale", "90000", out)...); err != nil {
		return "", false, err
	}
	for _, p := range files {
		_ = os.Remove(p)
	}
	return out, wav != "", nil
}

// measureCuts 从中间切开的视频，先量出它第一帧的时间。
func (e *Engine) measureCuts(ctx context.Context, layers []*layer, segs []segment, fps int) {
	for _, l := range layers {
		if v := l.vis; v != nil && v.clip.Kind == "video" && v.path != "" {
			for _, sg := range segs {
				if f := frameOf(v.clip.StartUs, fps); sg.a > f && sg.a < frameOf(l.endUs, fps) {
					v.first, v.measured = e.firstFrameAt(ctx, v.path, float64(v.inUs)/1e6+v.info.Start), true
					break
				}
			}
		}
	}
}

// flatten 渲染前的准备：没有复合片段时原样返回。人声区间按原来的时间线算，摊平以后也不会变。
func (e *Engine) flatten(ctx context.Context, spec *RenderSpec, progress func(string, float64), warn func(string)) error {
	p := spec.Project
	if !hasCompound(p.Tracks) {
		return nil
	}
	spans, rough, err := e.duckSpans(ctx, p, true)
	if err != nil {
		return err
	}
	if note := roughNote(rough); note != "" {
		warn(note)
	}
	from, to := spec.FromUs, spec.ToUs
	if to <= 0 {
		from, to = 0, p.DurationUs()
	}
	f := &flattener{e: e, ctx: ctx, w: spec.W, h: spec.H, fps: spec.FPS, dir: spec.WorkDir, progress: progress, warn: warn}
	flat, err := f.flat(p, from, to)
	if err != nil {
		return err
	}
	spec.Project, spec.voices = flat, &spans
	return nil
}

// unpack 中间视频的上半是颜色、下半是透明度，合回一路带透明的画面。
func unpack(g *graph, chain []string) []string {
	a, b, c, d, out := g.lbl("ua"), g.lbl("ub"), g.lbl("uc"), g.lbl("ud"), g.lbl("u")
	g.add(strings.Join(chain, ",") + fmt.Sprintf(",split[%s][%s]", a, b))
	g.add(fmt.Sprintf("[%s]crop=iw:ih/2:0:0,format=gbrp[%s]", a, c))
	g.add(fmt.Sprintf("[%s]crop=iw:ih/2:0:ih/2,format=gbrp,format=gray[%s]", b, d))
	g.add(fmt.Sprintf("[%s][%s]alphamerge,format=rgba[%s]", c, d, out))
	return []string{fmt.Sprintf("[%s]null", out)}
}

// pack 和 unpack 相反：带透明的画面拆成上下两半。
func pack(g *graph, src string) {
	a, b, c, d := g.lbl("pa"), g.lbl("pb"), g.lbl("pc"), g.lbl("pd")
	g.add(fmt.Sprintf("[%s]format=rgba,split[%s][%s]", src, a, b))
	g.add(fmt.Sprintf("[%s]format=gbrp[%s]", a, c))
	g.add(fmt.Sprintf("[%s]alphaextract,format=gray,format=gbrp[%s]", b, d))
	g.add(fmt.Sprintf("[%s][%s]vstack,scale=out_color_matrix=bt709:out_range=tv,format=yuv444p[vout]", c, d))
}

func premul(g *graph, src string) string {
	out := g.lbl("pm")
	g.add(fmt.Sprintf("[%s]format=gbrap,premultiply=inplace=1[%s]", src, out))
	return out
}

// keepsAlpha 只改颜色、不挪动画面的特效：透明的地方照旧透明。
func keepsAlpha(effects []string) bool {
	return !slices.ContainsFunc(effects, func(f string) bool { return f == "blur" || f == "shake" || f == "pulse" })
}

// colorOnly 加上特效，透明度用原来的。有的滤镜不认透明度，会把透明的地方变成不透明。
func colorOnly(g *graph, src string, chain []string, out string) {
	a, b, c, d := g.lbl("ka"), g.lbl("kb"), g.lbl("kc"), g.lbl("kd")
	g.add(fmt.Sprintf("[%s]split[%s][%s]", src, a, b))
	g.add(fmt.Sprintf("[%s]%s,format=rgba[%s]", a, strings.Join(chain, ","), c))
	g.add(fmt.Sprintf("[%s]alphaextract[%s]", b, d))
	g.add(fmt.Sprintf("[%s][%s]alphamerge,format=rgba[%s]", c, d, out))
}
