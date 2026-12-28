package cut

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// 复合片段写进剪映草稿。剪映自己的复合片段在草稿里怎么存没有公开资料，也没有真剪映可以核对，不猜着写：
//   - 没改过画面和速度的，拆成普通轨道，在剪映里仍然每段都能改；
//   - 改过的，拆开会走样，合成一段视频放进草稿。
// 两种都在导出结果里逐个说明。

// jyExpandable 拆开以后和原来一样。裁过头尾、整体调过音量的也能拆。
func jyExpandable(p *Project, t *Track, c *Clip) bool {
	if c.Compound == nil || !sameTiming(c) || !plainLook(c) || c.Transition != nil && c.Transition.DurationUs > 0 || tailUs(t, c) > 0 || c.Compound.Width*p.Height != c.Compound.Height*p.Width {
		return false
	}
	s := *c
	s.Volume = 1
	return plainSound(&s) && c.Volume > 0 && !slices.ContainsFunc(c.Compound.Tracks, func(x *Track) bool {
		return !x.Hidden && slices.ContainsFunc(x.Clips, func(k *Clip) bool { return k.Blend != "" })
	})
}

// openCompounds 把草稿里的复合片段都换掉，没有时原样返回。
func (w *jyWriter) openCompounds() error {
	if !hasCompound(w.p.Tracks) {
		return nil
	}
	p := cloneProject(w.p)
	end := p.DurationUs()
	for w.splitCompound(p) {
	}
	f := &flattener{e: w.e, ctx: w.ctx, w: p.Width, h: p.Height, fps: max(1, p.FPS), dir: filepath.Join(w.work, "compound"), progress: func(s string, _ float64) { w.step(s); w.done-- }, warn: w.note}
	for _, t := range p.Tracks {
		for i, c := range t.Clips {
			if c.Compound == nil {
				continue
			}
			if w.to > 0 && (c.StartUs >= w.to || c.EndUs() <= w.from) {
				continue
			}
			if r := w.shape.frame; r != nil && r.crop && bakedText(&Project{Width: p.Width, Height: p.Height, Tracks: []*Track{{Kind: t.Kind, Hidden: t.Hidden, Clips: []*Clip{c}}}}) {
				w.note(bakedTextNote)
			}
			f.w, f.h = w.bakeSize(p, c)
			m, n, err := f.bake(p, t, c)
			if err != nil {
				return err
			}
			if err := w.keepBaked(m, i); err != nil {
				return err
			}
			p.Media = append(p.Media, m)
			t.Clips[i] = n
			w.note(fmt.Sprintf("「%s」调过画面、速度或转场，在剪映草稿里合成了一段视频，里面的片段不能再单独改", clip(c.Name, 20)))
		}
	}
	if d := p.DurationUs(); d < end { // 不会发生；真短了宁可说出来
		w.note("复合片段拆开后总长变短了，请在剪映里核对结尾")
	}
	w.p = p
	return nil
}

// bakeSize：裁切填满时画面会放大，合成得大一点才不糊；本来就缩小摆着的不用。
func (w *jyWriter) bakeSize(p *Project, c *Clip) (int, int) {
	r := w.shape.frame
	if r == nil || !r.crop {
		return p.Width, p.Height
	}
	k := float64(r.SW) / float64(p.Width)
	if !hasKeys(withAnim(c), "scale") {
		k *= math.Min(1, c.Transform.Scale)
	}
	if k <= 1 {
		return p.Width, p.Height
	}
	return even(float64(p.Width) * k), even(float64(p.Height) * k)
}

func (w *jyWriter) splitCompound(p *Project) bool {
	for ti, t := range p.Tracks {
		for ci, c := range t.Clips {
			if !jyExpandable(p, t, c) {
				continue
			}
			in := p.inside(c)
			spans, _, err := w.e.duckSpans(w.ctx, in, true)
			if err != nil {
				return false
			}
			cut, notes := regionProject(in, spans, c.InUs, c.InUs+c.DurationUs)
			for _, s := range notes {
				w.note(s)
			}
			quiet := soloing(in)
			var add []*Track
			for i, x := range cut.Tracks {
				if len(x.Clips) == 0 || t.Kind == TrackAudio && x.Kind != TrackAudio {
					continue
				}
				n := *x
				n.Main, n.Locked, n.Solo = false, false, t.Solo
				n.Muted, n.Hidden = x.Muted || t.Muted || quiet && !in.Tracks[i].Solo && (x.Kind == TrackAudio || x.Kind == TrackVideo), x.Hidden || t.Hidden && t.Kind != TrackAudio
				n.VolumeDB = t.VolumeDB + 20*math.Log10(c.Volume)
				if n.Name == "主轨" {
					n.Name = clip(c.Name, 20)
				}
				for _, k := range x.Clips {
					k.StartUs += c.StartUs
				}
				add = append(add, &n)
			}
			t.Clips = slices.Delete(slices.Clone(t.Clips), ci, ci+1)
			p.Tracks = slices.Insert(slices.Clone(p.Tracks), ti, add...)
			w.note(fmt.Sprintf("「%s」是复合片段，在剪映草稿里拆成了 %d 条普通轨道，每一段都能继续改", clip(c.Name, 20), len(add)))
			return true
		}
	}
	return false
}

// keepBaked 把合成好的画面转成剪映能读的文件，放进草稿文件夹。有透明的地方用带透明度的 MOV。
func (w *jyWriter) keepBaked(m *Media, i int) error {
	name := fmt.Sprintf("compound_%s_%d", m.ID, i)
	switch {
	case m.Kind == "image":
		out := w.resource(name + ".png")
		if err := copyFile(m.Path, out); err != nil {
			return err
		}
		m.Path = out
	case m.Kind == "audio":
		out := w.resource(name + ".wav")
		if err := copyFile(m.Path, out); err != nil {
			return err
		}
		m.Path = out
	default:
		log, err := ffOut(w.ctx, w.e, "-hide_banner", "-loglevel", "error", "-i", m.Path, "-an", "-vf", "crop=iw:ih/2:0:ih/2,signalstats,metadata=print:key=lavfi.signalstats.YMIN:file=-", "-f", "null", "-")
		if err != nil {
			return fmt.Errorf("检查复合片段的透明度失败：%s", lastLine(log))
		}
		solid := true
		for _, ln := range strings.Split(log, "\n") {
			if _, v, ok := strings.Cut(ln, "YMIN="); ok {
				if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && n < 233 {
					solid = false
				}
			}
		}
		graph := &graph{}
		chain := unpack(graph, []string{"[0:v]null"})
		out, enc := w.resource(name+".mov"), []string{"-c:v", "prores_ks", "-profile:v", "4444", "-pix_fmt", "yuva444p10le"}
		pixels := "format=yuva444p10le"
		if solid {
			out, enc = w.resource(name+".mp4"), vencArgs("libx264", "max", max(1, w.p.FPS))
			pixels = "format=yuv420p"
		}
		graph.add(strings.Join(chain, ",") + ",scale=out_color_matrix=bt709:out_range=tv," + pixels + "[v]")
		args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", m.Path, "-filter_complex", graph.String(), "-map", "[v]", "-map", "0:a?"}
		if solid {
			args = append(args, "-c:a", "aac", "-b:a", "256k")
		} else {
			args = append(args, "-c:a", "pcm_s16le")
		}
		if o, err := ffOut(w.ctx, w.e, append(append(args, enc...), out)...); err != nil {
			return fmt.Errorf("保存复合片段失败：%s", lastLine(o))
		}
		_ = os.Remove(m.Path)
		m.Path, m.packed = out, false
	}
	w.copied[m.Path] = w.finalPath(m.Path)
	return nil
}
