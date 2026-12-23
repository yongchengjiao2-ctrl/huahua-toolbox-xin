package cut

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"huahua-toolbox/core-engine/internal/cutjob"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bound concurrent video decoding across simultaneous quotes. Collect by index
// so different completion orders never invalidate an otherwise identical quote.
var roughSlots = make(chan struct{}, 2)

func roughParallel(ctx context.Context, n int, fn func(int) error) error {
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		select {
		case roughSlots <- struct{}{}:
			wg.Add(1)
			go func() { defer wg.Done(); defer func() { <-roughSlots }(); errs[i] = fn(i) }()
		case <-ctx.Done():
			wg.Wait()
			return ctx.Err()
		}
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (e *Engine) roughFrames(ctx context.Context, p *Project, in *cutjob.Input, ranges []cutjob.FrameRange) (int, error) {
	var media []*Media
	for _, m := range p.Media {
		if m.Kind == "video" || m.Kind == "image" {
			media = append(media, m)
		}
	}
	if len(media) == 0 || len(media) > 32 || len(ranges) > 32 {
		return 0, errors.New("画面分析每次需要 1 至 32 份画面素材，请分批处理")
	}
	if !in.ValidRanges(ranges) {
		return 0, errMedia
	}
	budget := 32
	var extra []cutjob.FrameRef
	for _, r := range ranges {
		budget -= r.Count
		for k := 0; k < r.Count; k++ {
			at := r.Start + (r.End-r.Start)*int64(2*k+1)/int64(2*r.Count)
			extra = append(extra, cutjob.FrameRef{MediaID: r.MediaID, Start: r.Start, End: r.End, At: at})
		}
	}
	groups := make([][]cutjob.FrameRef, len(media))
	if err := roughParallel(ctx, len(media), func(i int) error {
		m := media[i]
		if m.Kind == "image" {
			groups[i] = []cutjob.FrameRef{{MediaID: m.ID}}
			return nil
		}
		if m.DurationUs <= 0 || m.DurationUs > 86400*Second {
			return errMedia
		}
		cuts, err := e.detectCuts(ctx, m)
		if err != nil {
			return errMedia
		}
		for _, s := range shotsFromCuts(cuts, m.DurationUs) {
			groups[i] = append(groups[i], cutjob.FrameRef{MediaID: m.ID, Start: s.InUs, End: s.OutUs, At: (s.InUs + s.OutUs) / 2})
		}
		return nil
	}); err != nil {
		return 0, err
	}
	// Distribute the remaining frame budget evenly and cover the full source.
	count := make([]int, len(groups))
	for budget > 0 {
		before := budget
		for i, g := range groups {
			if count[i] < len(g) && budget > 0 {
				count[i]++
				budget--
			}
		}
		if before == budget {
			break
		}
	}
	refs := extra
	for i, n := range count {
		g := groups[i]
		for k := 0; k < n; k++ {
			j := len(g) / 2
			if n > 1 {
				j = k * (len(g) - 1) / (n - 1)
			}
			refs = append(refs, g[j])
		}
	}
	frames := make([][]byte, len(refs))
	if err := roughParallel(ctx, len(refs), func(i int) error {
		f := &refs[i]
		m := p.FindMedia(f.MediaID)
		var err error
		if m.Kind == "image" {
			frames[i], err = publishedFrame(m.Path)
		} else {
			frames[i], err = e.roughKeyframe(ctx, m, f)
		}
		return err
	}); err != nil {
		return 0, err
	}
	order := make([]int, len(refs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := refs[order[i]], refs[order[j]]
		if a.MediaID != b.MediaID {
			return a.MediaID < b.MediaID
		}
		return a.At < b.At
	})
	total := 0
	for j, i := range order {
		f := refs[i]
		if j > 0 {
			prev := refs[order[j-1]]
			if f.MediaID == prev.MediaID && f.At == prev.At {
				continue
			}
		}
		total += len(frames[i])
		if total > 20<<20 {
			return 0, errMedia
		}
		in.FrameRefs = append(in.FrameRefs, f)
		in.Frames = append(in.Frames, frames[i])
	}
	if !in.ValidFrames() {
		return 0, errMedia
	}
	return total, nil
}

var roughPTS = regexp.MustCompile(`showinfo[^\n]*?\bn:\s*0\s+pts:\s*(-?\d+)`)

// Thumbnails snap to 250ms. Read the actual decoded PTS in microseconds instead.
func (e *Engine) roughKeyframe(ctx context.Context, m *Media, f *cutjob.FrameRef) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, seekTime(20*time.Second, m.DurationUs))
	defer cancel()
	for _, at := range []int64{f.At, f.Start} {
		cmd := exec.CommandContext(ctx, e.FFmpeg.FFmpegPath, "-nostdin", "-hide_banner", "-nostats", "-ss", fmt.Sprintf("%.6f", float64(at)/1e6), "-copyts", "-start_at_zero", "-i", m.Path, "-an", "-frames:v", "1", "-vf", "settb=AVTB,showinfo,scale=640:360:force_original_aspect_ratio=decrease", "-threads", "1", "-q:v", "4", "-c:v", "mjpeg", "-f", "image2pipe", "pipe:1")
		hideWindow(cmd)
		var log bytes.Buffer
		cmd.Stderr = &log
		b, err := cmd.Output()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		match := roughPTS.FindSubmatch(log.Bytes())
		if err != nil || len(b) == 0 || len(b) > 2<<20 || len(match) != 2 {
			continue
		}
		pts, err := strconv.ParseInt(string(match[1]), 10, 64)
		if err == nil && pts >= f.Start && pts < f.End {
			f.At = pts
			return b, nil
		}
	}
	return nil, errMedia
}

func roughOps(p *Project, edit *cutjob.Edit) ([]Op, error) {
	if edit == nil {
		return nil, errChanged
	}
	var in cutjob.Input
	for _, m := range p.Media {
		in.Sources = append(in.Sources, cutjob.Source{ID: m.ID, Kind: m.Kind, Duration: m.DurationUs})
	}
	if !edit.Valid(in, "cut.copywrite") {
		return nil, errChanged
	}
	t := p.MainTrack()
	if t == nil || t.Locked {
		return nil, errChanged
	}
	at := trackEnd(t)
	var ops []Op
	for _, c := range edit.Cuts {
		m := p.FindMedia(c.MediaID)
		if st, err := os.Stat(m.Path); err != nil || !st.Mode().IsRegular() {
			return nil, errMedia
		}
		ops = append(ops, mustOp("add_clip", map[string]any{"mediaId": c.MediaID, "inUs": c.In, "durationUs": c.Duration}))
		if strings.TrimSpace(c.Caption) != "" {
			ops = append(ops, mustOp("add_text", map[string]any{"text": c.Caption, "startUs": at, "durationUs": c.Duration}))
		}
		at += c.Duration
	}
	return ops, nil
}

// Verify the snapshot before persisting it or acknowledging the task. Explicit
// timeline checks prevent automatic trim/repacking from changing an approved cut.
func verifyRoughTimeline(before, work *Project, edit *cutjob.Edit, results []*OpResult) error {
	at := trackEnd(before.MainTrack())
	idx := 0
	next := func(d int64) *Clip {
		if idx >= len(results) || results[idx] == nil || len(results[idx].ClipIDs) != 1 {
			return nil
		}
		t, _, c := work.FindClip(results[idx].ClipIDs[0])
		idx++
		if c == nil || t == nil || c.StartUs != at || c.DurationUs != d || overlaps(t, at, d, c.ID) {
			return nil
		}
		return c
	}
	for _, cut := range edit.Cuts {
		c := next(cut.Duration)
		if c == nil || c.MediaID != cut.MediaID || c.InUs != cut.In {
			return errChanged
		}
		if strings.TrimSpace(cut.Caption) != "" {
			caption := next(cut.Duration)
			if caption == nil || caption.Text != cut.Caption {
				return errChanged
			}
		}
		at += cut.Duration
	}
	if idx != len(results) {
		return errChanged
	}
	return nil
}
