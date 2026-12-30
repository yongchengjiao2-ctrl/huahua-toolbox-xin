package cut

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"time"
)

// Analyze actual decoded frames, never a filename, a fixed LUT or LLM guesses.
// Use bounded adjustments to preserve intentional night shots and color casts.
func (e *Engine) dialogGrade(ctx context.Context, p *Project, c *Clip, level float64) (map[string]float64, error) {
	if level == 0 {
		return measuredGrade(nil, 0), nil
	}
	m := p.FindMedia(c.MediaID)
	if m == nil || !e.FFmpeg.Available {
		return nil, errors.New("调色需要可读取的本机画面与 FFmpeg")
	}
	span := sourceSpan(c)
	offsets := []int64{span / 2}
	if span >= 2*Second {
		offsets = []int64{span / 6, span / 2, span * 5 / 6}
	}
	if m.Kind == "image" {
		offsets = []int64{0}
	}
	var rgb []byte
	for _, at := range offsets {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		args := []string{"-v", "error", "-nostdin", "-threads", "2"}
		if m.Kind == "video" {
			args = append(args, "-ss", fmt.Sprintf("%.6f", float64(c.InUs+at)/1e6))
		}
		args = append(args, "-i", m.Path, "-an", "-sn", "-frames:v", "1", "-vf", "scale=96:72:flags=area", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
		scan, cancel := context.WithTimeout(ctx, 20*time.Second)
		cmd := exec.CommandContext(scan, e.FFmpeg.FFmpegPath, args...)
		hideWindow(cmd)
		frame, err := cmd.Output()
		cancel()
		if err == nil && len(frame) == 96*72*3 {
			rgb = append(rgb, frame...)
		}
	}
	if len(rgb) == 0 {
		return nil, errors.New("无法读取调色样本，请检查原素材是否可用")
	}
	return measuredGrade(rgb, level), nil
}

func measuredGrade(rgb []byte, strength float64) map[string]float64 {
	var hist [256]int
	var chroma, cast float64
	count, gray := 0, 0
	for i := 0; i+2 < len(rgb); i += 3 {
		r, g, b := int(rgb[i]), int(rgb[i+1]), int(rgb[i+2])
		y := (54*r + 183*g + 19*b) >> 8
		if y < 5 || y > 250 {
			continue
		}
		hist[y]++
		count++
		delta := max(r, g, b) - min(r, g, b)
		chroma += float64(delta) / float64(max(40, r, g, b))
		if delta < 38 && y > 55 && y < 222 {
			cast += float64(b - r)
			gray++
		}
	}
	pct := func(q float64) float64 {
		remaining := int(float64(count) * q)
		for i, n := range hist {
			remaining -= n
			if remaining < 0 {
				return float64(i)
			}
		}
		return 128
	}
	if count < 32 {
		strength = 0
	} else {
		chroma /= float64(count)
	}
	if gray > max(20, count/40) {
		cast /= float64(gray)
	} else {
		cast = 0
	}
	lo, mid, hi := pct(.05), pct(.50), pct(.95)
	auto := func(v, lo, hi float64) float64 { return math.Round(max(lo, min(hi, v))*strength*1000) / 1000 }
	return map[string]float64{
		"exposure":    auto((112-mid)/255, -.22, .26),
		"contrast":    auto((178-(hi-lo))/525-(112-mid)/1800, -.10, .12),
		"saturation":  auto((.27-chroma)*.58, -.13, .13),
		"temperature": auto(cast/240, -.065, .065),
		"shadows":     auto((38-lo)/250, -.08, .105),
		"highlights":  auto((202-hi)/340, -.12, .05),
	}
}

// The softened stream is edge-preserving. Luma and chroma gates create a
// feathered skin mask at reduced resolution. Alpha and background stay intact.
func skinFilters(g *graph, chain []string, w, h int, amount float64) []string {
	if amount <= 0 || w < 4 || h < 4 {
		return chain
	}
	amount = min(1, amount)
	original, texture, colors := g.lbl("orig"), g.lbl("tex"), g.lbl("colors")
	soft, mask := g.lbl("skin"), g.lbl("matte")
	g.add(fmt.Sprintf("%s,format=gbrap,split=3[%s][%s][%s]", strings.Join(chain, ","), original, texture, colors))
	sigma := max(.8, min(4, float64(min(w, h))/460)) * (.85 + .55*amount)
	g.add(fmt.Sprintf("[%s]bilateral=sigmaS=%s:sigmaR=%s:planes=7[%s]", texture, ff(sigma), ff(.043+.045*amount), soft))
	k := min(1.0, 300/float64(max(w, h)))
	gate := ff(232*amount) + "*clip((lum(X,Y)-28)/34,0,1)*clip((232-lum(X,Y))/28,0,1)" +
		"*clip((cr(X,Y)-124)/12,0,1)*clip((182-cr(X,Y))/18,0,1)" +
		"*clip((cb(X,Y)-75)/18,0,1)*clip((148-cb(X,Y))/18,0,1)"
	g.add(fmt.Sprintf("[%s]scale=%d:%d:flags=area,format=yuv444p,geq=lum='%s':cb=128:cr=128,extractplanes=y,scale=%d:%d:flags=bilinear,format=gbrap[%s]", colors, max(2, int(float64(w)*k)), max(2, int(float64(h)*k)), gate, w, h, mask))
	return []string{fmt.Sprintf("[%s][%s][%s]maskedmerge=planes=7", original, soft, mask), "format=rgba"}
}
