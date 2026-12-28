package cut

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
)

// 声音设计的输入和输出：选区换算、渲染无声画面、取要拆分的声音、把交付的声音对齐并混音。

const (
	soundMinDesignUs = 4 * Second
	soundMinSplitUs  = 2 * Second
	soundMaxUs       = 60 * Second
	soundMaxSide     = 1280
	soundMaxVideo    = 22 << 20
	soundRate        = 48000
	soundTrimFade    = soundRate / 100 // 多出来的裁掉，末尾 10 毫秒淡出
)

func soundErr(code, format string, a ...any) *SoundError {
	return &SoundError{code, fmt.Sprintf(format, a...)}
}

// soundAnchor 记下选区里每段画面当时的样子。写回时它们还是原样，只是一起挪了位置，声音就跟着挪。
type soundAnchor struct {
	ClipID     string     `json:"clipId"`
	MediaID    string     `json:"mediaId,omitempty"`
	StartUs    int64      `json:"startUs"`
	InUs       int64      `json:"inUs"`
	DurationUs int64      `json:"durationUs"`
	Speed      float64    `json:"speed"`
	Reversed   bool       `json:"reversed,omitempty"`
	Ramp       *SpeedRamp `json:"ramp,omitempty"`
	Inside     string     `json:"inside,omitempty"` // 复合片段的内容指纹
}

func anchorOf(c *Clip) soundAnchor {
	a := soundAnchor{ClipID: c.ID, MediaID: c.MediaID, StartUs: c.StartUs, InUs: c.InUs, DurationUs: c.DurationUs, Speed: c.Speed, Reversed: c.Reversed, Ramp: c.Ramp}
	if c.Compound != nil {
		a.Inside = sfxHash(c.Compound)
	}
	return a
}

// anchorShift 选区现在挪了多少。有一段不见了、被裁过，或者几段不再一起动，就说明放不回去。
func anchorShift(p *Project, list []soundAnchor) (int64, bool) {
	var shift int64
	for i, a := range list {
		_, _, c := p.FindClip(a.ClipID)
		if c == nil {
			return 0, false
		}
		now := anchorOf(c)
		d := now.StartUs - a.StartUs
		now.StartUs = a.StartUs
		if !reflect.DeepEqual(now, a) || i > 0 && d != shift {
			return 0, false
		}
		shift = d
	}
	return shift, len(list) > 0
}

type soundPick struct {
	Action  string        `json:"action"`
	Scope   string        `json:"scope"`
	ClipID  string        `json:"clipId,omitempty"`
	StartUs int64         `json:"startUs"`
	EndUs   int64         `json:"endUs"`
	Kinds   []string      `json:"kinds"`
	Anchors []soundAnchor `json:"anchors,omitempty"`
}

func (s soundPick) dur() int64 { return s.EndUs - s.StartUs }

func visualClip(t *Track, c *Clip) bool {
	return t.Kind == TrackVideo && !t.Hidden && c.Kind != "audio"
}

// pickSound 把三种范围统一换算成开始和时长，顺便说明为什么不行。
func pickSound(p *Project, in soundPick) (soundPick, error) {
	out := in
	out.Anchors = nil
	total := p.DurationUs()
	if total <= 0 {
		return out, soundErr("empty", "时间线是空的")
	}
	var host *Track
	var c *Clip
	if in.ClipID != "" {
		host, _, c = p.FindClip(in.ClipID)
	}
	switch in.Scope {
	case "clip":
		if c == nil {
			return out, soundErr("no_clip", "请先选中一个片段")
		}
		if in.Action != "split" || in.EndUs <= in.StartUs { // 拆分给了起止就只拆这一截
			out.StartUs, out.EndUs = c.StartUs, c.EndUs()
		}
	case "range":
		out.StartUs, out.EndUs = max(0, in.StartUs), min(total, in.EndUs)
	case "all":
		out.StartUs, out.EndUs = 0, total
	default:
		return out, soundErr("bad_scope", "请选择片段、入出点或全片")
	}
	least := soundMinDesignUs
	if in.Action == "split" {
		least = soundMinSplitUs
		if c == nil {
			return out, soundErr("no_clip", "请先选中要拆分的声音或视频片段")
		}
		m := p.FindMedia(c.MediaID)
		if c.Compound == nil && (m == nil || !m.HasAudio && m.Kind != "audio" || c.Kind != "audio" && c.Kind != "video") {
			return out, soundErr("no_sound", "这一段没有声音，不能拆分")
		}
		if m != nil {
			if _, err := os.Stat(m.Path); err != nil {
				return out, soundErr("media_lost", "素材找不到了：%s", m.Name)
			}
		}
		out.StartUs, out.EndUs = max(out.StartUs, c.StartUs), min(out.EndUs, c.EndUs())
		out.Anchors = []soundAnchor{anchorOf(c)}
	} else {
		if in.Scope == "clip" && !visualClip(host, c) {
			return out, soundErr("no_picture", "请选中一段画面，声音设计要看着画面配")
		}
		if w, h := p.Width, p.Height; w <= 0 || h <= 0 || w*2 > h*5 || h*2 > w*5 {
			return out, soundErr("bad_ratio", "画面太长或太扁，长宽比要在 2.5 以内")
		}
		fps := p.FPS
		if !validFPS(fps) {
			fps = 25
		}
		a, b := frameOf(out.StartUs, fps), frameOf(out.EndUs, fps)
		if frameUs(b, fps) > total { // 片尾不在整帧上时不越过片尾
			b--
		}
		out.StartUs, out.EndUs = frameUs(a, fps), frameUs(b, fps)
		seen := false
		for _, t := range p.Tracks {
			for _, v := range t.Clips {
				if !visualClip(t, v) || v.StartUs >= out.EndUs || v.EndUs() <= out.StartUs {
					continue
				}
				seen = true
				if in.Scope != "clip" || v.ID == in.ClipID {
					out.Anchors = append(out.Anchors, anchorOf(v))
				}
				if m := p.FindMedia(v.MediaID); m != nil {
					if _, err := os.Stat(m.Path); err != nil {
						return out, soundErr("media_lost", "素材找不到了：%s", m.Name)
					}
				}
			}
		}
		if !seen {
			return out, soundErr("no_picture", "选区里没有画面")
		}
	}
	switch d := out.dur(); {
	case d < least:
		return out, soundErr("too_short", "选区要在 %d 秒以上，现在是 %.2f 秒", least/Second, float64(max(0, d))/1e6)
	case d > soundMaxUs:
		return out, soundErr("too_long", "选区不能超过 60 秒，现在是 %.2f 秒，请缩短或分几次做", float64(d)/1e6)
	}
	return out, nil
}

// cleanKinds 去重并按固定顺序排好。
func cleanKinds(in []string) ([]string, error) {
	want := map[string]bool{}
	for _, k := range in {
		if soundRank(k) < 0 {
			return nil, soundErr("bad_kind", "没有这一类声音")
		}
		want[k] = true
	}
	var out []string
	for _, k := range soundKinds {
		if want[k] {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return nil, soundErr("no_kind", "请至少选一类声音")
	}
	return out, nil
}

// renderSoundVideo 按预览的最终效果渲染选区，出一段无声 MP4。和导出走同一套流程，字幕、特效、复合片段、变速都算。
func (e *Engine) renderSoundVideo(ctx context.Context, p *Project, from, to int64, out string, progress func(float64)) error {
	w, h := float64(p.Width), float64(p.Height)
	k := math.Min(1, soundMaxSide/math.Max(w, h))
	// 服务端要求每边至少 300、总共至少 172800 像素；太小的画布放大一点
	k = math.Max(k, math.Max(302/math.Min(w, h), math.Sqrt(176000/(w*h))))
	fps := p.FPS
	if !validFPS(fps) {
		fps = 25
	}
	j := &ExportJob{ID: newID("x"), ProjectID: p.ID, Width: even(w * k), Height: even(h * k), FPS: fps, DurationUs: to - from,
		Options: ExportOptions{Format: "mp4", Codec: "h264", Quality: "high", FPS: fps, StartUs: from, EndUs: to}, Output: out + ".full.mp4",
		silent: true, quiet: func(f float64) { progress(f * 0.8) }}
	dir := e.Export.jobDir(j.ID)
	defer os.RemoveAll(dir)
	defer os.Remove(j.Output)
	defer e.Export.dropSprites(j.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "project.json"), snapshot(p), 0o600); err != nil {
		return err
	}
	if err := e.Export.render(ctx, j); err != nil {
		return err
	}
	// 按时长算出不超过上限的码率；还是超了就再降
	sec := float64(to-from) / 1e6
	rate := math.Min(6e6, soundMaxVideo*8*0.9/sec)
	for range 4 {
		args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-i", j.Output, "-map", "0:v:0", "-an", "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1",
			"-c:v", "libx264", "-preset", "veryfast", "-crf", "24", "-maxrate", strconv.Itoa(int(rate)), "-bufsize", strconv.Itoa(int(rate)), "-pix_fmt", "yuv420p", "-movflags", "+faststart", "-f", "mp4", out}
		if log, err := ffOut(ctx, e, args...); err != nil {
			return errors.New(lastLine(log))
		}
		st, err := os.Stat(out)
		if err != nil {
			return err
		}
		if st.Size() <= soundMaxVideo {
			progress(1)
			return nil
		}
		rate *= 0.6 * soundMaxVideo / float64(st.Size())
	}
	return soundErr("too_large", "这段画面太大，请缩短选区")
}

// extractSoundWAV 取一段声音：按裁剪和变速后的样子，不带用户调的音量和淡入淡出（拆完以后再还给分轨）。
func (e *Engine) extractSoundWAV(ctx context.Context, p *Project, pick soundPick, out, work string) error {
	t, _, c := p.FindClip(pick.ClipID)
	if c == nil {
		return soundErr("no_clip", "要拆分的片段不见了")
	}
	from, to := pick.StartUs-c.StartUs, pick.EndUs-c.StartUs
	lone := *t
	lone.Muted, lone.Solo, lone.Hidden, lone.VolumeDB, lone.Main = false, false, false, 0, false
	one := *c
	silent := func(k Keyframe) bool { return k.Property == "volume" }
	one.Keyframes = nil
	for _, k := range c.Keyframes {
		if !silent(k) {
			one.Keyframes = append(one.Keyframes, k)
		}
	}
	one.StartUs, one.Volume, one.FadeInUs, one.FadeOutUs, one.DuckDB, one.DuckUnder, one.Transition = 0, 1, 0, 0, 0, nil, nil
	lone.Clips = []*Clip{&one}
	q := *p
	q.Tracks = []*Track{&lone}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	spec := &RenderSpec{Project: &q, W: 2, H: 2, FPS: 30, WorkDir: work}
	if err := e.flatten(ctx, spec, func(string, float64) {}, func(string) {}); err != nil {
		return err
	}
	prep, err := e.prepareRender(ctx, spec, func(string, float64) {})
	if err != nil {
		return err
	}
	if len(prep.auds) == 0 {
		return soundErr("no_sound", "这一段没有声音，不能拆分")
	}
	script := filepath.Join(work, "split.graph")
	if err := os.WriteFile(script, []byte(audioRange(prep.auds, float64(from)/1e6, float64(to)/1e6)), 0o600); err != nil {
		return err
	}
	args := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}, scriptArgs(e.caps(ctx, false), script)...)
	args = append(args, "-map", "[aout]", "-map_metadata", "-1", "-fflags", "+bitexact", "-flags:a", "+bitexact", "-c:a", "pcm_s16le", "-ar", strconv.Itoa(soundRate), "-f", "wav", out)
	if log, err := ffOut(ctx, e, args...); err != nil {
		return errors.New(lastLine(log))
	}
	pcm, err := readPCM(out)
	if err != nil {
		return err
	}
	if peakOf(pcm) < 0.001 {
		return soundErr("no_sound", "这一段几乎没有声音，不能拆分")
	}
	return nil
}

// ---------- 交付的声音 ----------

func soundSamples(us int64) int { return int(math.Round(float64(us) * soundRate / 1e6)) }

// readPCM 读 48k 立体声 PCM16 的 WAV，样本左右交错。
func readPCM(path string) ([]int16, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	bad := errors.New("声音文件不完整")
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, bad
	}
	okFmt := false
	for at := 12; at+8 <= len(b); {
		id, n := string(b[at:at+4]), int(binary.LittleEndian.Uint32(b[at+4:]))
		at += 8
		switch id {
		case "fmt ":
			if n < 16 || at+16 > len(b) {
				return nil, bad
			}
			okFmt = binary.LittleEndian.Uint16(b[at+2:]) == 2 && binary.LittleEndian.Uint32(b[at+4:]) == soundRate && binary.LittleEndian.Uint16(b[at+14:]) == 16
		case "data":
			if !okFmt {
				return nil, bad
			}
			n = min(n, len(b)-at) &^ 3
			out := make([]int16, n/2)
			for i := range out {
				out[i] = int16(binary.LittleEndian.Uint16(b[at+2*i:]))
			}
			return out, nil
		}
		at += n + n&1
	}
	return nil, bad
}

func writePCM(path string, pcm []int16) error {
	n := len(pcm) * 2
	b := make([]byte, 44+n)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 2)
	le.PutUint32(b[24:], soundRate)
	le.PutUint32(b[28:], soundRate*4)
	le.PutUint16(b[32:], 4)
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(n))
	for i, v := range pcm {
		le.PutUint16(b[44+2*i:], uint16(v))
	}
	return sfxWrite(path, b)
}

func peakOf(pcm []int16) float64 {
	top := 0
	for _, v := range pcm {
		top = max(top, int(math.Abs(float64(v))))
	}
	return float64(top) / 32768
}

// fitPCM 对到正好 frames 个采样：短了补静音，长了裁掉并淡出。只动两端，不变速不变调。
func fitPCM(pcm []int16, frames int) []int16 {
	have := len(pcm) / 2
	out := make([]int16, frames*2)
	copy(out, pcm)
	if have > frames {
		n := min(soundTrimFade, frames)
		for i := range n {
			g := float64(n-1-i) / float64(n)
			at := (frames - n + i) * 2
			out[at], out[at+1] = int16(float64(out[at])*g), int16(float64(out[at+1])*g)
		}
	}
	return out
}

// stackPeak 任意几条分轨同时打开时可能出现的最大峰值：每个采样处取绝对值相加。
func stackPeak(tracks [][]int16) float64 {
	top := 0.0
	if len(tracks) == 0 {
		return 0
	}
	for i := range tracks[0] {
		sum := 0.0
		for _, t := range tracks {
			if i < len(t) {
				sum += math.Abs(float64(t[i]))
			}
		}
		top = math.Max(top, sum)
	}
	return top / 32768
}

// 智能混音的目标。只交付一类时按这一类平常的响度来，环境声不会和音乐一样响。
var soundLoudness = map[string]float64{soundFull: -16, "fx": -18, "foley": -22, "music": -20, "voice": -16, "ambience": -28}

const (
	soundPeakDB    = -1.0
	soundMaxGainDB = 12.0 // 很轻的声音最多提这么多，不把底噪放大
	soundUnderDB   = -3.0 // 保留原声时整体再低一点，给对白留余量
	soundDuckDB    = -6.0 // 对白出现时再压这么多
)

// mixGain 从实测响度和峰值算出音量倍数。loud 量不出来（几乎无声）时不放大。
func mixGain(kind string, loud float64, okLoud bool, peak float64, keep bool) float64 {
	db := 0.0
	ceiling := soundPeakDB
	if okLoud {
		db = math.Min(soundMaxGainDB, soundLoudness[kind]-loud)
	}
	if keep {
		ceiling += soundUnderDB
		if okLoud {
			db += soundUnderDB
		}
	}
	if peak > 0 {
		db = math.Min(db, ceiling-20*math.Log10(peak))
	}
	return dbGain(db)
}

// normalizeSound 解码下载来的 WAV，校验、统一成 48k 立体声，再对到选区的采样数。
func (e *Engine) normalizeSound(ctx context.Context, src, dst string, durationUs int64) error {
	tmp := src + ".48k"
	defer os.Remove(tmp)
	info, err := e.probeSrc(ctx, src)
	if err != nil || !info.HasAudio {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("声音文件不完整")
	}
	af := "aresample=48000"
	if info.Channels == 1 {
		af += ",pan=stereo|c0=c0|c1=c0"
	}
	if log, err := ffOut(ctx, e, "-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-xerror", "-protocol_whitelist", "file", "-f", "wav", "-i", src,
		"-map", "0:a:0", "-vn", "-map_metadata", "-1", "-t", "70", "-af", af, "-ac", "2", "-ar", strconv.Itoa(soundRate), "-c:a", "pcm_s16le", "-f", "wav", tmp); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New(lastLine(log))
	}
	pcm, err := readPCM(tmp)
	if err != nil {
		return err
	}
	if len(pcm) == 0 {
		return errors.New("声音文件是空的")
	}
	return writePCM(dst, fitPCM(pcm, soundSamples(durationUs)))
}

// mixSound 算出每条声音的音量。完整音轨看响度；分轨用同一个倍数，几条一起开会削波时再一起降低。
func (e *Engine) mixSound(ctx context.Context, files map[string]string, action string, keep bool) (map[string]float64, error) {
	pcm := map[string][]int16{}
	var stems [][]int16
	for k, f := range files {
		v, err := readPCM(f)
		if err != nil {
			return nil, err
		}
		pcm[k] = v
		if k != soundFull {
			stems = append(stems, v)
		}
	}
	out := map[string]float64{}
	top := stackPeak(stems)
	limit := func(g float64) float64 {
		if top > 0 {
			return math.Min(g, dbGain(soundPeakDB)/top)
		}
		return g
	}
	if action == "split" { // 拆出来的要和原来一样响，只防削波
		for k := range files {
			out[k] = limit(1)
		}
		return out, nil
	}
	lead := soundFull
	if pcm[lead] == nil {
		for _, k := range soundKinds {
			if pcm[k] != nil {
				lead = k
				break
			}
		}
	}
	if pcm[lead] == nil {
		return nil, errors.New("没有可用的声音")
	}
	log, err := ffmpegStderr(ctx, e, "-hide_banner", "-nostats", "-i", files[lead], "-af", "ebur128=peak=true:framelog=quiet", "-f", "null", "-")
	if err != nil {
		return nil, err
	}
	loud, ok := lastFloat(reLUFS.FindAllStringSubmatch(log, -1))
	peak := peakOf(pcm[lead])
	if db, ok := lastFloat(rePeak.FindAllStringSubmatch(log, -1)); ok {
		peak = math.Max(peak, dbGain(db))
	}
	g := mixGain(lead, loud, ok && loud > -69, peak, keep)
	for k := range files {
		if k == lead {
			out[k] = g
		} else {
			out[k] = limit(g)
		}
	}
	return out, nil
}

func lastFloat(m [][]string) (float64, bool) {
	if len(m) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[len(m)-1][1], 64)
	return v, err == nil && !math.IsInf(v, 0)
}

// diskFull：Go 的错误码和 FFmpeg 的英文提示都认。112 是 Windows 的磁盘已满。
func diskFull(err error) bool {
	if err == nil {
		return false
	}
	var n syscall.Errno
	if errors.As(err, &n) && (n == syscall.ENOSPC || n == 112 && os.PathSeparator == '\\') {
		return true
	}
	return strings.Contains(err.Error(), "No space left on device") || strings.Contains(err.Error(), "not enough space on the disk")
}
