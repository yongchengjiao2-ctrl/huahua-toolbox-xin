package cut

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	"math"
	"os"
	"path/filepath"
	"time"
)

var coverWorkers = make(chan struct{}, 2)

// Score contrast, detail and exposure in the visible central crop.
func coverScore(im image.Image) float64 {
	b := im.Bounds()
	var sum, sq, edges, n, lit float64
	for y := b.Min.Y + b.Dy()/6; y < b.Min.Y+3*b.Dy()/4; y += 2 {
		last := 0.0
		for x := b.Min.X; x < b.Max.X; x += 2 {
			r, g, bl, _ := im.At(x, y).RGBA()
			v := (.299*float64(r) + .587*float64(g) + .114*float64(bl)) / 257
			weight := 1.0
			if x > b.Min.X+b.Dx()/4 && x < b.Min.X+3*b.Dx()/4 {
				weight = 2
			}
			if x > b.Min.X {
				edges += weight * math.Min(56, math.Abs(v-last))
			}
			if v > 40 && v < 232 {
				lit += weight
			}
			sum += weight * v
			sq += weight * v * v
			n += weight
			last = v
		}
	}
	if n == 0 {
		return -1
	}
	mean := sum / n
	return math.Sqrt(math.Max(0, sq/n-mean*mean)) + 2.2*edges/n + 32*lit/n - math.Abs(mean-115)*.22
}

func (e *Engine) HighlightCover(ctx context.Context, id string) (string, error) {
	p, err := e.GetProject(id)
	if err != nil {
		return "", err
	}
	file := filepath.Join(e.cacheDir(id), "highlight-"+cacheKey(p.UpdatedAt.UTC().Format(time.RFC3339Nano), fmt.Sprint(p.Rev))+".jpg")
	if st, err := os.Stat(file); err == nil && st.Size() > 0 {
		return file, nil
	}
	select {
	case coverWorkers <- struct{}{}:
		defer func() { <-coverWorkers }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	var shots []*Clip
	for _, t := range p.Tracks {
		if t.Main && !t.Hidden {
			for _, c := range t.Clips {
				if c.Kind == "video" || c.Kind == "image" || c.Kind == "freeze" {
					shots = append(shots, c)
				}
			}
		}
	}
	best := ""
	score := math.Inf(-1)
	for i := 0; i < 12 && len(shots) > 0 && ctx.Err() == nil; i++ {
		c := shots[(2*i+1)*len(shots)/24]
		m := p.FindMedia(c.MediaID)
		if m == nil {
			continue
		}
		at := c.InUs
		if c.Kind == "video" {
			at += sourceSpan(c) * int64(25+((i*17)%50)) / 100
		}
		path, err := e.Thumbnail(ctx, id, m.ID, at, 360)
		if err != nil {
			continue
		}
		if m.Kind == "image" {
			if _, err := os.Stat(path); err == nil && best == "" {
				best = path
			}
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		im, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			continue
		}
		q := coverScore(im) + float64(i)*.65
		if q > score {
			score = q
			best = path
		}
	}
	if best != "" {
		if !math.IsInf(score, -1) {
			_ = os.Link(best, file)
		}
		return best, nil
	}
	for _, m := range p.Media {
		if ctx.Err() != nil {
			break
		}
		if m.Kind == "image" || m.Kind == "video" {
			if _, err := os.Stat(m.Path); err != nil {
				continue
			}
			if path, err := e.Thumbnail(ctx, id, m.ID, m.DurationUs/3, 360); err == nil {
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("没有可读取的封面素材")
}
