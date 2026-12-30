package cut

import (
	"context"
	"errors"
	"fmt"
	"huahua-toolbox/core-engine/internal/cutjob"
	"math"
	"reflect"
	"slices"
	"sync"
)

type paceShot struct {
	clip       *Clip
	at, end    int64
	head, tail int64
	remove     bool
	failed     bool
}

func (s paceShot) saved() int64 {
	if s.remove {
		return s.end - s.at
	}
	return s.head + s.tail
}

func (e *Engine) dialogTighten(ctx context.Context, d *dialogDraft, t cutjob.DialogTurn, stage func(string)) error {
	main := d.p.MainTrack()
	if !t.Tighten || main == nil || main.Locked || !main.FreeOnly || !cutjob.WantsTighten(t.Instruction) {
		return errors.New("请先解锁主轨，并选中需要精简的视频")
	}
	return e.tightenRange(ctx, d, t, stage)
}
func (e *Engine) tightenRange(ctx context.Context, d *dialogDraft, t cutjob.DialogTurn, stage func(string)) error {
	main := d.p.MainTrack()
	if main == nil || main.Locked || main.magnetic() {
		return errors.New("请先解锁主轨并关闭联动")
	}
	if !e.FFmpeg.Available {
		return errors.New("本机 FFmpeg 不可用，无法检查镜头与原声")
	}
	var shots []paceShot
	for _, c := range main.Clips {
		if (len(t.Selected) > 0 && !slices.Contains(t.Selected, c.ID)) || !slices.Contains(t.Main, c.ID) {
			continue
		}
		if c.Kind != "video" {
			continue
		}
		if len(shots) > 0 && c.StartUs != shots[len(shots)-1].end {
			return errors.New("请选中一段连续的主轨视频，保留未选中的镜头与原有间隔")
		}
		shots = append(shots, paceShot{clip: c, at: c.StartUs, end: c.EndUs()})
	}
	if len(shots) == 0 {
		return errors.New("当前选区没有主轨视频，请选中要精简的镜头")
	}
	if len(shots) > 160 {
		return errors.New("本机一次最多分析 160 段镜头，请分段选择")
	}
	// Workers only sample a detached read-only draft. Publish stages in order,
	// wait for all children on cancellation, then plan the changes in time order.
	next := make(chan int, len(shots))
	done := make(chan struct{}, len(shots))
	for i := range shots {
		next <- i
	}
	close(next)
	stage(fmt.Sprintf("正在本机检查 %d 段画面、停顿和原声", len(shots)))
	var wg sync.WaitGroup
	for range min(len(shots), 3) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				if ctx.Err() != nil {
					return
				}
				s := &shots[i]
				m := d.p.FindMedia(s.clip.MediaID)
				var err error
				s.head, s.tail, s.remove, err = e.inspectPace(ctx, m, s.clip)
				if err != nil {
					s.head, s.tail, s.remove, s.failed = 0, 0, false, true
				}
				done <- struct{}{}
			}
		}()
	}
	go func() { wg.Wait(); close(done) }()
	completed := 0
	for range done {
		completed++
		if ctx.Err() == nil {
			stage(fmt.Sprintf("正在核对画面与原声 %d/%d", completed, len(shots)))
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return d.tightenShots(main, shots)
}

// An adjacent take can deliberately repeat a source interval with different
// grading, framing, audio or effects. Only remove a true duplicate.
func repeatedTake(a, b *Clip) bool {
	if a.MediaID == "" || a.MediaID != b.MediaID || a.InUs != b.InUs || a.DurationUs != b.DurationUs ||
		a.Reversed || b.Reversed || a.Ramp != nil || b.Ramp != nil || a.Transition != nil || b.Transition != nil {
		return false
	}
	x, y := *a, *b
	x.ID, x.StartUs = y.ID, y.StartUs
	return reflect.DeepEqual(x, y)
}

func matchDetached(c, v *Clip) bool {
	return c.Kind == "audio" && c.MediaID != "" && c.MediaID == v.MediaID &&
		c.StartUs == v.StartUs && c.DurationUs == v.DurationUs && c.InUs == v.InUs &&
		c.Speed == v.Speed && c.Reversed == v.Reversed && c.Ramp == nil && v.Ramp == nil
}

func (d *dialogDraft) tightenShots(main *Track, shots []paceShot) error {
	first, last := shots[0].at, shots[len(shots)-1].end
	fps := int64(max(1, d.p.FPS))
	floorFrame := func(x int64) int64 {
		return int64(math.Round(float64(max(0, x)*fps/Second) * float64(Second) / float64(fps)))
	}
	var captions []*Clip
	type row struct {
		track *Track
		clip  *Clip
	}
	audio := map[int][]row{}
	for _, tr := range d.p.Tracks {
		if tr == main {
			continue
		}
		for _, c := range tr.Clips {
			if c.EndUs() <= first || c.StartUs >= last {
				continue
			}
			if c.Kind == "text" || c.Kind == "caption" {
				captions = append(captions, c)
				continue
			}
			if c.Kind != "audio" || tr.AudioRole == "music" {
				continue
			}
			found := false
			for i, s := range shots {
				if matchDetached(c, s.clip) {
					audio[i] = append(audio[i], row{tr, c})
					found = true
					break
				}
			}
			if !found && tr.AudioRole == "dialogue" {
				return errors.New("选区内有单独录制或错位的对白，无法保证精简后同步。请改选没有独立对白的连续镜头")
			}
		}
	}
	var saved int64
	var removed, trimmed, unread int
	for i := range shots {
		s := &shots[i]
		if s.failed {
			unread++
			continue
		}
		span := s.end - s.at
		// Only an exact, adjacent repeat or a wholly silent black shot is
		// eligible for complete deletion. Never remove the entire selection.
		if i > 0 && !shots[i-1].failed && !shots[i-1].remove && repeatedTake(s.clip, shots[i-1].clip) &&
			slices.EqualFunc(audio[i], audio[i-1], func(a, b row) bool {
				return a.track == b.track && repeatedTake(a.clip, b.clip)
			}) {
			s.remove = true
		}
		if s.clip.Transition != nil || i+1 < len(shots) && shots[i+1].clip.Transition != nil {
			s.head, s.tail, s.remove = 0, 0, false
			continue
		}
		for _, c := range captions {
			if c.EndUs() <= s.at || c.StartUs >= s.end {
				continue
			}
			s.remove = false
			s.head = min(s.head, max(0, c.StartUs-s.at-120000))
			s.tail = min(s.tail, max(0, s.end-c.EndUs()-120000))
		}
		if s.remove && removed+1 == len(shots) {
			s.remove = false
			s.head = 0
			s.tail = 0
		}
		if !s.remove {
			// Leave at least 0.85 s, trim at most 28% or 0.7 s of an ordinary
			// take. Preserve meaningful pauses and keep both ends on frames.
			budget := min(int64(700000), span*28/100, span-850000)
            switch d.pacing {
            case "节奏舒缓":
                budget = min(int64(350000),span*14/100,span-1200000)
            case "节奏紧凑":
                budget = min(int64(1100000),span*38/100,span-700000)
            }
			if budget < 100000 {
				continueWithoutCut(s)
				continue
			}
			if s.head < 100000 {
				s.head = 0
			}
			if s.tail < 100000 {
				s.tail = 0
			}
			if s.head+s.tail > budget {
				s.head = budget * s.head / (s.head + s.tail)
				s.tail = budget - s.head
			}
			s.head = floorFrame(s.head)
			s.tail = floorFrame(s.tail)
			if s.head+s.tail < 100000 {
				continueWithoutCut(s)
				continue
			}
			trimmed++
		} else {
			removed++
		}
		saved += s.saved()
	}
	if unread == len(shots) {
		return errors.New("选区内的画面或原声暂时无法读取，请检查素材连接后重试")
	}
	if unread > 0 {
		d.notes = append(d.notes, fmt.Sprintf("已跳过 %d 段无法完整分析的素材。", unread))
	}
	if saved == 0 {
		d.notes = append(d.notes, fmt.Sprintf("已检查 %d 段镜头，没有找到能安全剪掉的空白、重复或静音停顿。", len(shots)))
		return nil
	}
	// Map each cue using its original boundary, never by a matching filename.
	shiftAt := func(at int64) int64 {
		var sum int64
		for _, s := range shots {
			if at >= s.end {
				sum += s.saved()
			} else if at >= s.at {
				sum += s.head
				break
			} else {
				break
			}
		}
		return sum
	}
	movedCues, paired := 0, 0
	for _, c := range captions {
		delta := shiftAt(c.StartUs)
		if delta == 0 {
			continue
		}
		if c.EndUs() > last || shiftAt(c.EndUs()-1) != delta {
			return errors.New("字幕跨过选区边界，请把整句对白对应的画面一起选中")
		}
		tr, _, _ := d.p.FindClip(c.ID)
		if err := d.pinClip(tr, c, c.StartUs-delta, "字幕"); err != nil {
			return err
		}
		movedCues++
	}
	var delta int64
	for i, s := range shots {
		at := s.at - delta
		if err := d.paceEdit(main, s.clip, s, at, "画面"); err != nil {
			return err
		}
		for _, pair := range audio[i] {
			if err := d.paceEdit(pair.track, pair.clip, s, at, "对应原声"); err != nil {
				return err
			}
			paired++
		}
		delta += s.saved()
	}
	// Music stays at its original start. Trim only the overhang that this
	// edit would introduce at the very end, never a pre-existing outro.
	if end := trackEnd(main); end == last-saved {
		for _, tr := range d.p.Tracks {
			if tr.AudioRole != "music" {
				continue
			}
			for _, c := range tr.Clips {
				if c.EndUs() <= end || c.EndUs() > last {
					continue
				}
				if c.StartUs >= end-Second/30 || tr.Locked {
					return errors.New("片尾配乐没有可安全收尾的空间，请保留片尾或调整配乐后重试")
				}
				if err := d.paceTrim(c, "right", end, "配乐收尾"); err != nil {
					return err
				}
			}
		}
	}
	d.notes = append(d.notes, fmt.Sprintf("检查 %d 段，去除 %d 段空白或重复镜头，缩短 %d 段停顿，共精简 %.2f 秒。逐段核对 %d 段对应原声，调整 %d 条字幕位置。主轨联动保持关闭。", len(shots), removed, trimmed, float64(saved)/1e6, paired, movedCues))
	return nil
}

func continueWithoutCut(s *paceShot) { s.head, s.tail = 0, 0 }

func (d *dialogDraft) paceTrim(c *Clip, side string, at int64, title string) error {
	if err := d.add(mustOp("trim_clip", map[string]any{"clipId": c.ID, "side": side, "toUs": at}), title+"剪至 "+secs(at)); err != nil {
		return err
	}
	if side == "left" && c.StartUs != at || side == "right" && c.EndUs() != at {
		return errors.New("剪点超出素材可用范围，本次没有修改时间线")
	}
	return nil
}

func (d *dialogDraft) paceEdit(tr *Track, c *Clip, s paceShot, at int64, title string) error {
	if s.saved() == 0 && c.StartUs == at {
		return nil
	}
	if tr.Locked {
		return errors.New("对应的原声或画面已锁定，无法保证同步，请解锁后重试")
	}
	if s.remove {
		return d.add(mustOp("delete_clips", map[string]any{"clipIds": []string{c.ID}, "ripple": false}), "去掉 "+secs(s.at)+" 处空白或重复"+title)
	}
	if s.tail > 0 {
		if err := d.paceTrim(c, "right", s.end-s.tail, title+"尾部"); err != nil {
			return err
		}
	}
	if s.head > 0 {
		if err := d.paceTrim(c, "left", s.at+s.head, title+"开头"); err != nil {
			return err
		}
	}
	return d.pinClip(tr, c, at, title)
}
