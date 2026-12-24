package cut

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
)

// 蒙版进成片：先把每一帧的蒙版画成灰度 PNG 首尾相接写进一个文件，再作为片段的透明度合进去。
// 不动的蒙版只画一张；有关键帧时只画变化的那一段，前后用首尾两张补齐。没有蒙版的片段滤镜图和以前一字不差。

// maskFilters 给片段画面加上蒙版。chain 是到此为止的滤镜，画面 cw×ch；从片段第 from 帧起画 n 帧。返回接着往下写的滤镜。
// glow：光晕要在蒙版之前做，不然会从蒙版边上漏出来。
func maskFilters(g *graph, spec *RenderSpec, v *visClip, chain []string, cw, ch int, from, n int64, glow bool) []string {
	if glow {
		a, b, c := g.lbl("ga"), g.lbl("gb"), g.lbl("gc")
		g.add(fmt.Sprintf("%s,split[%s][%s]", strings.Join(chain, ","), a, b))
		g.add(fmt.Sprintf("[%s]gblur=sigma=%s[%s]", b, ff(float64(spec.H)/60), c))
		chain = []string{fmt.Sprintf("[%s][%s]blend=all_mode=screen:all_opacity=0.55", a, c)}
	}
	path := maskFile(spec.WorkDir, v.clip.ID, from)
	lead, tail, k, err := writeMask(spec.ctx, path, v.clip, cw, ch, from, n, spec.FPS)
	if err != nil {
		_ = os.Remove(path) // 文件不在，FFmpeg 会报错停下，不会悄悄导出没有蒙版的画面
	}
	pic, mask := g.lbl("mv"), g.lbl("mk")
	g.add(strings.Join(chain, ",") + "[" + pic + "]")
	load := []string{fmt.Sprintf("movie=filename=%s:f=png_pipe", fq(path)), fmt.Sprintf("settb=1/%d", spec.FPS), "setpts=N"}
	if lead > 0 || tail > 0 {
		load = append(load, fmt.Sprintf("tpad=start_mode=clone:start=%d:stop_mode=clone:stop=%d", lead, tail))
	}
	load = append(load, "format=gray")
	if k > 1 {
		load = append(load, fmt.Sprintf("scale=%d:%d:flags=bilinear", cw, ch))
	}
	g.add(strings.Join(load, ",") + "[" + mask + "]")
	if !v.info.Alpha { // 画面本来不透明，直接换上
		return []string{fmt.Sprintf("[%s][%s]alphamerge", pic, mask)}
	}
	a, b, old, both := g.lbl("ma"), g.lbl("mb"), g.lbl("mo"), g.lbl("mm")
	g.add(fmt.Sprintf("[%s]split[%s][%s]", pic, a, b))
	g.add(fmt.Sprintf("[%s]alphaextract[%s]", b, old))
	g.add(fmt.Sprintf("[%s][%s]blend=all_mode=multiply[%s]", old, mask, both))
	return []string{fmt.Sprintf("[%s][%s]alphamerge", a, both)}
}

// writeMask 画出片段第 from 帧起 n 帧的蒙版。lead、tail 是开头、结尾要重复的张数；k 是缩小的倍数，边缘很柔和时小图放大看不出差别。
func writeMask(ctx context.Context, path string, c *Clip, cw, ch int, from, n int64, fps int) (lead, tail int64, k int, err error) {
	at := func(i int64) Mask { return maskAt(c, int64(math.Round(float64(from+i)*1e6/float64(fps)))) }
	k = 1
	masks := []Mask{at(0)}
	if hasKeys(c, MaskProps...) {
		masks = make([]Mask, n)
		soft := math.Inf(1)
		for i := range masks {
			masks[i] = at(int64(i))
			soft = math.Min(soft, masks[i].Feather*float64(min(cw, ch))/2)
		}
		if soft >= 32 {
			k = 4
		} else if soft >= 16 {
			k = 2
		}
		for lead < n-1 && masks[lead] == masks[lead+1] {
			lead++
		}
		last := n - 1
		for last > lead && masks[last] == masks[last-1] {
			last--
		}
		masks = masks[lead : last+1]
	}
	tail = n - lead - int64(len(masks)) + 1
	w, h := (cw+k-1)/k, (ch+k-1)/k
	f, err := os.Create(path)
	if err != nil {
		return lead, tail, k, err
	}
	out := bufio.NewWriterSize(f, 1<<20)
	workers := min(runtime.GOMAXPROCS(0), 8, len(masks))
	bufs, res := make([][]byte, workers), make([]bytes.Buffer, workers)
	for i := 0; i < len(masks) && err == nil; i += workers {
		if ctx != nil && ctx.Err() != nil {
			err = ctx.Err()
			break
		}
		var wg sync.WaitGroup
		batch := min(workers, len(masks)-i)
		for j := range batch {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if bufs[j] == nil {
					bufs[j] = make([]byte, w*h)
				}
				newMaskGeo(masks[i+j], float64(w), float64(h)).raster(bufs[j], w, h)
				res[j].Reset()
				grayPNG(&res[j], bufs[j], w, h)
			}()
		}
		wg.Wait()
		for j := range batch {
			if _, e := out.Write(res[j].Bytes()); e != nil {
				err = e
			}
		}
	}
	return lead, tail, k, errors.Join(err, out.Flush(), f.Close())
}

// grayPNG 写一张 8 位灰度 PNG。每行存和上一行的差，蒙版大片相同，又快又小。
func grayPNG(b *bytes.Buffer, pix []byte, w, h int) {
	chunk := func(name string, data []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(data)))
		b.Write(n[:])
		sum := crc32.NewIEEE()
		sum.Write([]byte(name))
		sum.Write(data)
		b.WriteString(name)
		b.Write(data)
		binary.BigEndian.PutUint32(n[:], sum.Sum32())
		b.Write(n[:])
	}
	b.WriteString("\x89PNG\r\n\x1a\n")
	head := make([]byte, 13)
	binary.BigEndian.PutUint32(head, uint32(w))
	binary.BigEndian.PutUint32(head[4:], uint32(h))
	head[8] = 8
	chunk("IHDR", head)
	var data bytes.Buffer
	z, _ := zlib.NewWriterLevel(&data, zlib.BestSpeed)
	line, zero := make([]byte, w+1), make([]byte, w)
	line[0] = 2
	for y := range h {
		row, up := pix[y*w:(y+1)*w], zero
		if y > 0 {
			up = pix[(y-1)*w : y*w]
		}
		if y > 0 && bytes.Equal(row, up) {
			clear(line[1:])
		} else {
			for i := range row {
				line[i+1] = row[i] - up[i]
			}
		}
		_, _ = z.Write(line)
	}
	_ = z.Close()
	chunk("IDAT", data.Bytes())
	chunk("IEND", nil)
}

// alphaFmt：这种像素格式带不带透明度。
func alphaFmt(pix string) bool {
	for _, p := range []string{"yuva", "gbrap", "ya8", "ya16", "rgba", "bgra", "argb", "abgr", "pal8", "ayuv"} {
		if strings.HasPrefix(pix, p) {
			return true
		}
	}
	return false
}
