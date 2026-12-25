package cut

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 倒放文件。画面按帧数分块倒放，每块多少帧是算好的，接起来不多一帧也不少一帧；
// 声音整段解成采样后从后往前读，没有块，也就没有接缝。两路长度相同。
// 导出、剪映草稿用原尺寸；预览用 720p 的小文件，在后台准备。

const revRate = 48000

type revOptions struct {
	preview  bool // 预览用：缩到 720p，声音用 AAC，浏览器能直接播
	progress func(float64)
}

// frameRate 解析「30000/1001」。读不出来、或明显不是帧率的（个别录屏写成 90000）按 30。
func frameRate(avg, real string) (num, den int64) {
	for _, s := range []string{avg, real} {
		a, b, _ := strings.Cut(s, "/")
		n, _ := strconv.ParseInt(a, 10, 64)
		d, _ := strconv.ParseInt(b, 10, 64)
		if n > 0 && d > 0 && float64(n)/float64(d) >= 1 && float64(n)/float64(d) <= 240 {
			return n, d
		}
	}
	return 30, 1
}

// reverseSegment 把源素材从 inSec 起的 spanSec 秒倒过来，返回文件路径。
func (e *Engine) reverseSegment(ctx context.Context, src string, info *srcInfo, inSec, spanSec float64, dir string) (string, error) {
	ext := ".mov"
	if !info.HasVideo {
		ext = ".wav"
	}
	out := filepath.Join(dir, cacheKey(src, ff(inSec), ff(spanSec), fmt.Sprint(info.HasVideo, info.HasAudio))+ext)
	return out, e.reverseTo(ctx, src, info, inSec, spanSec, out, revOptions{})
}

func (e *Engine) reverseTo(ctx context.Context, src string, info *srcInfo, inSec, spanSec float64, out string, o revOptions) error {
	if _, err := os.Stat(out); err == nil {
		return nil
	}
	if !info.HasVideo && !info.HasAudio {
		return errors.New("素材里没有画面和声音")
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(out), "rev-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	say := func(v float64) {
		if o.progress != nil {
			o.progress(v)
		}
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	var maps []string
	in := 0
	if info.HasVideo {
		list, err := e.reverseFrames(ctx, src, info, inSec, spanSec, work, o, func(v float64) { say(v * 0.9) })
		if err != nil {
			return err
		}
		args = append(args, "-f", "concat", "-safe", "0", "-i", list)
		maps = append(maps, "-map", "0:v:0", "-c:v", "copy")
		in++
	}
	if info.HasAudio {
		wav, err := e.reverseSound(ctx, src, info, inSec, spanSec, work)
		if err != nil {
			return err
		}
		args = append(args, "-i", wav)
		maps = append(maps, "-map", fmt.Sprintf("%d:a:0", in))
		if o.preview {
			maps = append(maps, "-c:a", "aac", "-b:a", "160k")
		} else {
			maps = append(maps, "-c:a", "pcm_s16le")
		}
	}
	tmp := filepath.Join(work, "out"+filepath.Ext(out))
	if o.preview {
		maps = append(maps, "-movflags", "+faststart")
	}
	if log, err := ffOut(ctx, e, append(append(args, maps...), tmp)...); err != nil {
		return fmt.Errorf("%v %s", err, lastLine(log))
	}
	say(1)
	return os.Rename(tmp, out)
}

// reverseFrames 分块倒放画面，返回拼接列表。
func (e *Engine) reverseFrames(ctx context.Context, src string, info *srcInfo, inSec, spanSec float64, dir string, o revOptions, progress func(float64)) (string, error) {
	num, den := info.FPSNum, info.FPSDen
	if num <= 0 || den <= 0 {
		num, den = 30, 1
	}
	fps := float64(num) / float64(den)
	total := max(1, int(math.Round(spanSec*fps)))
	w, h, pix, crf := info.W, info.H, "yuv420p", "12"
	if info.Full && !o.preview { // 复合片段的中间视频：下半幅是透明度，压成 420 边缘会发虚
		pix, crf = "yuv444p", "8"
	}
	if o.preview && min(w, h) > 720 {
		k := 720 / float64(min(w, h))
		w, h = even(float64(w)*k), even(float64(h)*k)
	}
	// 一块的画面要全放进内存：4 秒，4K 等大画面按 400 MB 收短
	chunk := max(1, min(int(math.Round(4*fps)), int(400e6/(float64(max(1, w*h))*1.5))))
	n := (total + chunk - 1) / chunk
	var b strings.Builder
	for i := n - 1; i >= 0; i-- { // 从后往前
		first, count := i*chunk, min(chunk, total-i*chunk)
		// 从这一帧往前半格处开始取：一帧属于哪一块只看它离哪一格近，相邻两块不会都拿到它
		want := inSec + (float64(first)-0.5)/fps
		at := math.Max(0, want)
		vf := []string{fmt.Sprintf("setpts=PTS+%s/TB", ff(at-want)), fmt.Sprintf("fps=fps=%d/%d:start_time=0:round=down", num, den)}
		if o.preview {
			vf = append(vf, fmt.Sprintf("scale=%d:%d", even(float64(w)), even(float64(h))))
		} else {
			vf = append(vf, "scale=ceil(iw/2)*2:ceil(ih/2)*2") // yuv420p 要偶数边
		}
		vf = append(vf, "format="+pix, fmt.Sprintf("tpad=stop_mode=clone:stop=%d", count), fmt.Sprintf("trim=end_frame=%d", count), "reverse", "setpts=N")
		part := filepath.Join(dir, fmt.Sprintf("p%05d.mov", i))
		enc := []string{"-preset", "ultrafast", "-crf", crf}
		if o.preview {
			enc = []string{"-preset", "veryfast", "-crf", "23", "-g", strconv.Itoa(max(1, int(math.Round(fps/2)))), "-bf", "0"}
		}
		// setpts=N 后时间基是一帧，输出帧率再写明一次
		vf[len(vf)-1] = fmt.Sprintf("setpts=N/(%d/%d)/TB", num, den)
		args := append([]string{"-hide_banner", "-loglevel", "error", "-y", "-ss", ff(at), "-t", ff(float64(count+2)/fps + 0.5), "-i", src, "-an", "-vf", strings.Join(vf, ","),
			"-frames:v", strconv.Itoa(count), "-c:v", "libx264"}, enc...)
		args = append(args, "-pix_fmt", pix, "-r", fmt.Sprintf("%d/%d", num, den), "-video_track_timescale", strconv.FormatInt(num*100, 10), part)
		if log, err := ffOut(ctx, e, args...); err != nil {
			return "", fmt.Errorf("%v %s", err, lastLine(log))
		}
		fmt.Fprintf(&b, "file %s\nduration %s\n", fq2concat(part), strconv.FormatFloat(float64(count)/fps, 'f', 9, 64))
		progress(float64(n-i) / float64(n))
	}
	list := filepath.Join(dir, "list.txt")
	return list, os.WriteFile(list, []byte(b.String()), 0o644)
}

// reverseSound 整段解成 16 位采样，再从尾到头写一遍。
func (e *Engine) reverseSound(ctx context.Context, src string, info *srcInfo, inSec, spanSec float64, dir string) (string, error) {
	ch := 2
	if info.Channels == 1 {
		ch = 1
	}
	frames := int64(math.Max(1, math.Round(spanSec*revRate)))
	raw, wav := filepath.Join(dir, "s.pcm"), filepath.Join(dir, "s.wav")
	// first_pts=0：声音比画面晚开始时补上静音；apad + atrim 让长度正好
	if log, err := ffOut(ctx, e, "-hide_banner", "-loglevel", "error", "-y", "-ss", ff(math.Max(0, inSec)), "-t", ff(spanSec+0.2), "-i", src, "-vn", "-map", "0:a:0",
		"-af", fmt.Sprintf("aresample=%d:async=1:first_pts=0,apad,atrim=end_sample=%d", revRate, frames), "-ac", strconv.Itoa(ch), "-f", "s16le", raw); err != nil {
		return "", fmt.Errorf("%v %s", err, lastLine(log))
	}
	if err := reversePCM(ctx, raw, wav, ch); err != nil {
		return "", err
	}
	return wav, os.Remove(raw)
}

func reversePCM(ctx context.Context, raw, wav string, ch int) error {
	in, err := os.Open(raw)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	frame := int64(ch * 2)
	size := st.Size() / frame * frame
	out, err := os.Create(wav)
	if err != nil {
		return err
	}
	defer out.Close()
	u32 := func(v int64) []byte { return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)} }
	limit := min(size, math.MaxUint32-36)
	head := append([]byte("RIFF"), u32(limit+36)...)
	head = append(append(head, "WAVEfmt "...), u32(16)...)
	head = append(append(head, 1, 0, byte(ch), 0), u32(revRate)...)
	head = append(append(head, u32(revRate*frame)...), byte(frame), 0, 16, 0)
	head = append(append(head, "data"...), u32(limit)...)
	if _, err := out.Write(head); err != nil {
		return err
	}
	block := frame * 65536
	buf := make([]byte, block)
	for end := size; end > 0; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		from := max(0, end-block)
		b := buf[:end-from]
		if _, err := in.ReadAt(b, from); err != nil && err != io.EOF {
			return err
		}
		for i, j := int64(0), int64(len(b))-frame; i < j; i, j = i+frame, j-frame {
			for k := int64(0); k < frame; k++ {
				b[i+k], b[j+k] = b[j+k], b[i+k]
			}
		}
		if _, err := out.Write(b); err != nil {
			return err
		}
		end = from
	}
	return out.Close()
}

// ---------- 预览 ----------

// RevProxy 一段素材倒过来的预览文件：第 0 秒是素材的 ToUs，往后播就是往前退。
type RevProxy struct {
	Status   string  `json:"status"` // ready | working | failed
	Progress float64 `json:"progress"`
	File     string  `json:"file,omitempty"`
	FromUs   int64   `json:"fromUs"`
	ToUs     int64   `json:"toUs"`
	Error    string  `json:"error,omitempty"`
}

type revJobs struct {
	mu   sync.Mutex
	jobs map[string]*RevProxy // 输出文件 → 进度
	turn sync.Mutex           // 一次只做一个，不和播放抢太多
}

const revMargin = 2 * Second // 两头多做一点，稍微拖长片段不用重做

// revKey 这份素材的倒放文件都以它开头，文件内容换了就换一个。
func revKey(m *Media) string { return cacheKey(m.cacheID(), m.Stamp, "rev1") }

func revName(m *Media, from, to int64, sound bool) string {
	ext := "mp4"
	if sound {
		ext = "m4a"
	}
	return fmt.Sprintf("%s_%d_%d.%s", revKey(m), from, to, ext)
}

// ReverseProxies 草稿里每个往回放的片段（自己倒放，或在倒放的复合片段里面）对应的预览文件；没有的马上开始在后台准备。
func (e *Engine) ReverseProxies(projectID string) (map[string]RevProxy, error) {
	p, err := e.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(e.cacheDir(p.ID), "rev")
	out := map[string]RevProxy{}
	e.rev.mu.Lock()
	defer e.rev.mu.Unlock()
	if e.rev.jobs == nil {
		e.rev.jobs = map[string]*RevProxy{}
	}
	var have []string
	if ents, err := os.ReadDir(dir); err == nil {
		for _, x := range ents {
			have = append(have, x.Name())
		}
	}
	type need struct {
		m        *Media
		from, to int64
		clips    []string
	}
	needs := map[string][]*need{}
	for _, l := range leaves(p) {
		c, m := l.clip, p.FindMedia(l.clip.MediaID)
		if !l.backward() || m == nil || m.Kind == "image" {
			continue
		}
		from, to := max(0, c.InUs), min(m.DurationUs, c.InUs+sourceSpan(c))
		if to <= from {
			continue
		}
		if v, ok := e.findProxyLocked(dir, have, m, from, to); ok {
			out[c.ID] = v
			continue
		}
		from, to = max(0, from-revMargin), min(m.DurationUs, to+revMargin)
		needs[m.ID] = append(needs[m.ID], &need{m, from, to, []string{c.ID}})
	}
	for _, list := range needs { // 同一素材挨着的几段（切开的、分离出来的声音）合成一个文件
		sort.Slice(list, func(i, j int) bool { return list[i].from < list[j].from })
		var merged []*need
		for _, n := range list {
			if k := len(merged); k > 0 && n.from <= merged[k-1].to {
				merged[k-1].to = max(merged[k-1].to, n.to)
				merged[k-1].clips = append(merged[k-1].clips, n.clips...)
				continue
			}
			merged = append(merged, n)
		}
		for _, n := range merged {
			path := filepath.Join(dir, revName(n.m, n.from, n.to, n.m.Kind == "audio"))
			job := &RevProxy{Status: "working", FromUs: n.from, ToUs: n.to}
			e.rev.jobs[path] = job
			for _, id := range n.clips {
				out[id] = *job
			}
			go e.makeProxy(p.ID, *n.m, path, job)
		}
	}
	return out, nil
}

// findProxyLocked 找一个盖得住 [from,to] 的文件，做好的优先，正在做的也算。
func (e *Engine) findProxyLocked(dir string, have []string, m *Media, from, to int64) (RevProxy, bool) {
	prefix := revKey(m) + "_"
	fits := func(name string) (int64, int64, bool) {
		a, b, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(name, prefix), filepath.Ext(name)), "_")
		x, e1 := strconv.ParseInt(a, 10, 64)
		y, e2 := strconv.ParseInt(b, 10, 64)
		return x, y, ok && e1 == nil && e2 == nil && strings.HasPrefix(name, prefix) && x <= from+1000 && y >= to-1000
	}
	for _, name := range have {
		if a, b, ok := fits(name); ok {
			return RevProxy{Status: "ready", Progress: 1, File: name, FromUs: a, ToUs: b}, true
		}
	}
	for path, j := range e.rev.jobs {
		if filepath.Dir(path) != dir {
			continue
		}
		if _, _, ok := fits(filepath.Base(path)); ok && j.Status != "ready" { // 失败的不反复重试，重新打开软件再试
			return *j, true
		}
	}
	return RevProxy{}, false
}

func (e *Engine) makeProxy(projectID string, m Media, path string, job *RevProxy) {
	e.rev.turn.Lock()
	defer e.rev.turn.Unlock()
	set := func(f func()) {
		e.rev.mu.Lock()
		f()
		e.rev.mu.Unlock()
		e.Hub.Publish(Event{Type: "reverse", ProjectID: projectID})
	}
	if !e.wantsProxy(projectID, m.ID, job) { // 排队时用户已经取消倒放
		e.rev.mu.Lock()
		delete(e.rev.jobs, path)
		e.rev.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), scanTime(10*time.Minute, 4*(job.ToUs-job.FromUs)))
	defer cancel()
	info, err := e.probeSrc(ctx, m.Path)
	if err == nil {
		if m.Kind == "audio" {
			info.HasVideo = false
		}
		last := time.Now()
		err = e.reverseTo(ctx, m.Path, info, float64(job.FromUs)/1e6, float64(job.ToUs-job.FromUs)/1e6, path, revOptions{preview: true, progress: func(v float64) {
			if time.Since(last) > 400*time.Millisecond {
				last = time.Now()
				set(func() { job.Progress = v })
			}
		}})
	}
	set(func() {
		if err != nil {
			job.Status, job.Error = "failed", "倒放预览没有准备好，导出不受影响"
			return
		}
		job.Status, job.Progress = "ready", 1
		delete(e.rev.jobs, path)
	})
}

func (e *Engine) wantsProxy(projectID, mediaID string, job *RevProxy) bool {
	p, err := e.GetProject(projectID)
	if err != nil {
		return false
	}
	for _, l := range leaves(p) {
		if c := l.clip; c.MediaID == mediaID && l.backward() && c.InUs < job.ToUs && c.InUs+sourceSpan(c) > job.FromUs {
			return true
		}
	}
	return false
}

func (s *Server) reverseProxies(w http.ResponseWriter, r *http.Request) {
	list, err := s.E.ReverseProxies(r.PathValue("id"))
	if err != nil {
		fail(w, 404, err)
		return
	}
	writeJSON(w, 200, map[string]any{"clips": list})
}

func (s *Server) reverseFile(w http.ResponseWriter, r *http.Request) {
	p, err := s.E.GetProject(r.PathValue("id"))
	name := r.PathValue("name")
	if err != nil || name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) || strings.HasPrefix(name, ".") {
		fail(w, 404, errors.New("没有这个文件"))
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, filepath.Join(s.E.cacheDir(p.ID), "rev", name))
}
