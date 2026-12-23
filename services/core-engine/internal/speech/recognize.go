package speech

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	rate       = 16000
	chunkSec   = 240 // 每次最多读这么长的声音，长素材不会整段进内存
	longestSec = 18  // 送去识别的一段最长多少秒
	padSec     = 0.15
)

// Word 是一个词（中文是一个字），时间是素材内的微秒。标点跟在前一个词后面。
type Word struct {
	S int64  `json:"s"`
	E int64  `json:"e"`
	T string `json:"t"`
}

// Line 是一句话。
type Line struct {
	S, E  int64
	Words []Word
}

func (l Line) Text() string { return Join(l.Words) }

// Partial 是识别到一半的结果，存下来可以接着识别。
type Partial struct {
	Engine string `json:"engine"`
	AtUs   int64  `json:"atUs"` // 到这里为止都识别完了
	Lines  []Line `json:"lines"`
}

// Input 说明要识别什么。
type Input struct {
	FFmpeg     string
	Path       string
	DurationUs int64
	Resume     *Partial
	Progress   func(float64) // 0 到 1
	Waiting    func()        // 前面还有别的素材在识别
	Save       func(Partial) // 每识别完一段调用一次
}

// Recognize 识别一份素材的声音。同时只跑一个，其余排队；取消 ctx 立刻停。
// 没有人声时返回空，不会编出台词。
func (m *Manager) Recognize(ctx context.Context, in Input) (Partial, error) {
	if !m.Ready() {
		return Partial{}, ErrNotInstalled
	}
	select {
	case m.slot <- struct{}{}:
	default:
		if in.Waiting != nil {
			in.Waiting()
		}
		select {
		case m.slot <- struct{}{}:
		case <-ctx.Done():
			return Partial{}, ctx.Err()
		}
	}
	m.setRunning(true)
	defer func() { m.setRunning(false); <-m.slot }()
	if !m.Ready() { // 排队期间可能被删掉了
		return Partial{}, ErrNotInstalled
	}
	out := Partial{Engine: m.Engine()}
	if in.Resume != nil && in.Resume.Engine == out.Engine {
		out = *in.Resume
	}
	work, err := m.workDir()
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(work)
	r := &run{m: m, ctx: ctx, work: work, engine: out.Engine}
	err = r.stream(in, &out)
	if err == nil && onlyFillers(out.Lines) {
		out.Lines = nil
	}
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if isDiskFull(err) {
		err = fmt.Errorf("%w，识别不了。请清理后再试", ErrDisk)
	}
	return out, err
}

func (m *Manager) setRunning(on bool) {
	m.mu.Lock()
	m.running = on
	m.mu.Unlock()
	m.push(true)
}

// 临时声音放在安装目录里，命令行里就只有英文相对路径。
// 识别程序在 Windows 上按系统编码读参数，用户名是中文时完整路径会读错。
func (m *Manager) workDir() (string, error) {
	base := filepath.Join(m.root(), "work")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", errors.New("安装位置不能写入，识别不了")
	}
	return os.MkdirTemp(base, "")
}

type run struct {
	m      *Manager
	ctx    context.Context
	work   string
	engine string
}

// rel 把安装目录里的文件写成相对路径。
func (r *run) rel(elem ...string) string {
	p, err := filepath.Rel(r.m.root(), filepath.Join(elem...))
	if err != nil {
		return filepath.Join(elem...)
	}
	return filepath.ToSlash(p)
}

func (r *run) pack(id, file string) string {
	return r.rel(r.m.packDir(Pack{ID: id}), file)
}

func (r *run) command(tool string, args ...string) *exec.Cmd {
	root := r.m.root()
	cmd := exec.CommandContext(r.ctx, filepath.Join(packDir(root, Pack{ID: packEngine}), tool+exeSuffix), append([]string{"--print-args=false"}, args...)...)
	cmd.Dir = root
	cmd.WaitDelay = 3 * time.Second
	prepare(cmd)
	return cmd
}

func start(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("识别程序打不开，请在「剪辑设置」里重新安装：%w", err)
	}
	lower(cmd)
	return nil
}

func threads() string { return strconv.Itoa(max(1, min(4, runtime.NumCPU()/2))) }

// stream 让 ffmpeg 边解码边给声音，读满一段处理一段。
func (r *run) stream(in Input, out *Partial) error {
	from := out.AtUs
	if from >= in.DurationUs && from > 0 {
		return nil
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if from > 0 {
		args = append(args, "-ss", strconv.FormatFloat(float64(from)/1e6, 'f', 6, 64))
	}
	// first_pts=0：声音比画面晚开始时补上静音，时间才和画面一致
	args = append(args, "-i", in.Path, "-vn", "-sn", "-dn", "-map", "0:a:0", "-af", "aresample=async=1:first_pts=0", "-ac", "1", "-ar", strconv.Itoa(rate), "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	cmd := exec.CommandContext(r.ctx, in.FFmpeg, args...)
	cmd.WaitDelay = 3 * time.Second
	prepare(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("读不出这份素材的声音")
	}
	lower(cmd)
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	src := bufio.NewReaderSize(pipe, 1<<18)
	base := from // buf 第一个采样在素材里的时间
	buf := make([]int16, 0, (chunkSec+longestSec)*rate)
	raw := make([]byte, 1<<16)
	read := int64(0)
	for {
		end := false
		for len(buf) < chunkSec*rate {
			n, err := io.ReadFull(src, raw[:min(len(raw), (chunkSec*rate-len(buf))*2)])
			for i := 0; i+1 < n; i += 2 {
				buf = append(buf, int16(binary.LittleEndian.Uint16(raw[i:])))
			}
			read += int64(n)
			if err != nil {
				end = true
				break
			}
		}
		if r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		if end {
			if err := cmd.Wait(); err != nil && read == 0 {
				return errors.New("读不出这份素材的声音")
			}
		}
		progress := func(v float64) {
			if in.Progress != nil && in.DurationUs > 0 {
				in.Progress(min(1, (float64(base)+v*float64(us(len(buf))))/float64(in.DurationUs)))
			}
		}
		progress(0)
		used, lines, err := r.chunk(buf, end, progress)
		if err != nil {
			return err
		}
		for _, l := range lines {
			l.shift(base)
			out.Lines = append(out.Lines, l)
		}
		base += us(used)
		out.AtUs = base
		if end {
			out.AtUs = max(base, in.DurationUs)
		}
		if in.Save != nil {
			in.Save(*out)
		}
		if end {
			return nil
		}
		buf = append(buf[:0], buf[used:]...)
	}
}

func us(samples int) int64 { return int64(samples) * 1e6 / rate }

func (l *Line) shift(d int64) {
	l.S, l.E = l.S+d, l.E+d
	for i := range l.Words {
		l.Words[i].S += d
		l.Words[i].E += d
	}
}

type span struct{ a, b int } // 采样序号

// chunk 识别一段声音，返回处理到哪里。没到结尾时，最后一句可能没说完，留给下一段。
func (r *run) chunk(pcm []int16, last bool, progress func(float64)) (int, []Line, error) {
	if len(pcm) < rate/10 || silent(pcm) {
		return len(pcm), nil, nil
	}
	spans, err := r.voices(pcm)
	if err != nil {
		return 0, nil, err
	}
	used := len(pcm)
	if !last {
		used -= rate / 2
		if n := len(spans); n > 0 && len(pcm)-spans[n-1].b < rate {
			cut := spans[n-1].a
			if len(pcm)-cut > 60*rate { // 一口气说了一分钟以上，在最安静的地方切开
				cut = quietest(pcm, len(pcm)-20*rate, len(pcm)-rate)
				spans[n-1].b = cut
			} else {
				spans = spans[:n-1]
			}
			used = max(0, min(used, cut-int(padSec*rate)))
		}
	}
	var parts []span
	for _, s := range spans {
		parts = append(parts, pieces(pcm, s)...)
	}
	found, err := r.decode(pcm, parts, packModel, 0, progress)
	if err != nil {
		return 0, nil, err
	}
	if r.engine == EngineEnglish {
		// 标准模型先听出是不是英文，英文句子再交给英文模型
		var pick []int
		var again []span
		for i, v := range found {
			if v.Lang == "<|en|>" && v.speech() {
				pick, again = append(pick, i), append(again, parts[i])
			}
		}
		better, err := r.decode(pcm, again, packEnglish, 0.5, progress)
		if err != nil {
			return 0, nil, err
		}
		for k, i := range pick {
			if better[k].words() > 0 {
				better[k].Lang, better[k].Event = found[i].Lang, found[i].Event
				found[i] = better[k]
			}
		}
	}
	var lines []Line
	for i, v := range found {
		if !v.speech() {
			continue
		}
		words := v.timed(pcm, parts[i])
		lines = append(lines, sentences(words)...)
	}
	return used, lines, nil
}

func silent(pcm []int16) bool {
	for _, v := range pcm {
		if v > 60 || v < -60 {
			return false
		}
	}
	return true
}

var spanLine = regexp.MustCompile(`(?m)^\s*([\d.]+) -- ([\d.]+)`)

// voices 找出有人声的地方。
func (r *run) voices(pcm []int16) ([]span, error) {
	name := filepath.Join(r.work, "voice.wav")
	if err := writeWAV(name, pcm); err != nil {
		return nil, err
	}
	cmd := r.command("sherpa-onnx-vad", "--silero-vad-model="+r.pack(packVAD, "silero_vad.onnx"),
		"--silero-vad-min-silence-duration=0.35", "--silero-vad-max-speech-duration=15", r.rel(name), r.rel(r.work, "voice-only.wav"))
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := start(cmd); err != nil {
		return nil, err
	}
	err := cmd.Wait()
	if r.ctx.Err() != nil {
		return nil, r.ctx.Err()
	}
	var out []span
	for _, v := range spanLine.FindAllStringSubmatch(log.String(), -1) {
		a, _ := strconv.ParseFloat(v[1], 64)
		b, _ := strconv.ParseFloat(v[2], 64)
		s := span{int(a * rate), min(len(pcm), int(b*rate))}
		if s.b > s.a {
			out = append(out, s)
		}
	}
	// 整段都没有人声时，这个程序写不出结果文件，退出码不是 0，不算失败
	if err != nil && len(out) == 0 && !strings.Contains(log.String(), "Started") && !strings.Contains(log.String(), "Elapsed") {
		return nil, errEngine(log.String())
	}
	return out, nil
}

func errEngine(log string) error {
	lines := strings.Split(strings.TrimSpace(log), "\n")
	tail := strings.TrimSpace(lines[len(lines)-1])
	if r := []rune(tail); len(r) > 160 {
		tail = string(r[len(r)-160:])
	}
	return fmt.Errorf("识别程序出错了，请在「剪辑设置」里重新安装后再试（%s）", tail)
}

// pieces 把太长的一段在安静处切开。
func pieces(pcm []int16, s span) []span {
	var out []span
	for s.b-s.a > longestSec*rate {
		n := (s.b-s.a)/(longestSec*rate) + 1
		mid := s.a + (s.b-s.a)/n
		cut := quietest(pcm, max(s.a+rate, mid-4*rate), min(s.b-rate, mid+4*rate))
		cut = min(cut, s.a+longestSec*rate)
		out = append(out, span{s.a, cut})
		s.a = cut
	}
	return append(out, s)
}

const hop = rate / 100 // 10 毫秒

func level(pcm []int16, at int) float64 {
	sum := 0.0
	n := 0
	for i := max(0, at); i < min(len(pcm), at+hop); i++ {
		v := float64(pcm[i]) / 32768
		sum += v * v
		n++
	}
	if n == 0 {
		return 0
	}
	return math.Sqrt(sum / float64(n))
}

func quietest(pcm []int16, a, b int) int {
	best, at := math.Inf(1), (a+b)/2
	const width = 12
	var ring []float64
	sum := 0.0
	for i := a; i < b; i += hop {
		v := level(pcm, i)
		ring, sum = append(ring, v), sum+v
		if len(ring) > width {
			sum -= ring[len(ring)-1-width]
		}
		if len(ring) >= width && sum < best {
			best, at = sum, i-width/2*hop
		}
	}
	return at
}

func writeWAV(name string, pcm []int16) error {
	b := make([]byte, 44+len(pcm)*2)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+len(pcm)*2))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(len(pcm)*2))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[44+i*2:], uint16(v))
	}
	return os.WriteFile(name, b, 0o600)
}

// heard 是识别程序对一段声音的输出。
type heard struct {
	Lang  string    `json:"lang"`
	Event string    `json:"event"`
	Text  string    `json:"text"`
	Times []float64 `json:"timestamps"`
	Lasts []float64 `json:"durations"`
	Token []string  `json:"tokens"`
}

func (r *run) args(model string) (args []string, budget int) {
	if model == packEnglish {
		return []string{"--encoder=" + r.pack(model, "encoder.int8.onnx"), "--decoder=" + r.pack(model, "decoder.int8.onnx"),
			"--joiner=" + r.pack(model, "joiner.int8.onnx"), "--tokens=" + r.pack(model, "tokens.txt"), "--model-type=nemo_transducer"}, 75 * rate
	}
	return []string{"--sense-voice-model=" + r.pack(model, "model.int8.onnx"), "--tokens=" + r.pack(model, "tokens.txt"), "--sense-voice-use-itn=1"}, 150 * rate
}

// decode 识别若干段。一次送多段时程序会按最长的一段补齐，所以长短相近的放一起，总长有上限，内存才稳定。
func (r *run) decode(pcm []int16, parts []span, model string, base float64, progress func(float64)) ([]heard, error) {
	out := make([]heard, len(parts))
	order := make([]int, len(parts))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return (parts[a].b - parts[a].a) - (parts[b].b - parts[b].a) })
	fixed, budget := r.args(model)
	scale := 1.0
	if r.engine == EngineEnglish {
		scale = 0.5
	}
	for at := 0; at < len(order); {
		n := at + 1
		for n < len(order) && (n-at+1)*(parts[order[n]].b-parts[order[n]].a) <= budget {
			n++
		}
		batch := order[at:n]
		args := append(slices.Clone(fixed), "--num-threads="+threads())
		for i, k := range batch {
			p := parts[k].pad(len(pcm))
			name := filepath.Join(r.work, fmt.Sprintf("%d.wav", i))
			if err := writeWAV(name, pcm[p.a:p.b]); err != nil {
				return nil, err
			}
			args = append(args, r.rel(name))
		}
		got, err := r.offline(args, len(batch))
		if err != nil {
			return nil, err
		}
		for i, k := range batch {
			out[k] = got[i]
		}
		at = n
		progress(base + scale*float64(at)/float64(len(order)))
	}
	return out, nil
}

func (s span) pad(n int) span {
	return span{max(0, s.a-int(padSec*rate)), min(n, s.b+int(padSec*rate))}
}

func (r *run) offline(args []string, want int) ([]heard, error) {
	cmd := r.command("sherpa-onnx-offline", args...)
	var log, result bytes.Buffer // 分开收：混在一起时日志会插进长长的结果行里
	cmd.Stdout, cmd.Stderr = &result, &log
	if err := start(cmd); err != nil {
		return nil, err
	}
	err := cmd.Wait()
	if r.ctx.Err() != nil {
		return nil, r.ctx.Err()
	}
	var out []heard
	for _, line := range strings.Split(result.String(), "\n") {
		if strings.HasPrefix(line, `{"lang"`) {
			var v heard
			if json.Unmarshal([]byte(line), &v) != nil {
				return nil, errEngine("输出格式不对")
			}
			out = append(out, v)
		}
	}
	if len(out) != want {
		if err == nil {
			err = errors.New("结果不完整")
		}
		return nil, errEngine(log.String() + "\n" + err.Error())
	}
	return out, nil
}

func (v heard) words() (n int) {
	for _, t := range v.Token {
		if strings.IndexFunc(t, spoken) >= 0 {
			n++
		}
	}
	return n
}

func spoken(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// speech 判断这一段是不是真的有人说话。音乐、噪音被误当成人声时，模型常给出一两个字的废话。
func (v heard) speech() bool {
	n := v.words()
	if n == 0 || v.Lang == "<|nospeech|>" {
		return false
	}
	if v.Event != "" && v.Event != "<|Speech|>" && n <= 3 {
		return false
	}
	return true
}

var fillers = []string{"oh", "ah", "uh", "um", "mm", "hmm", "yeah", "yes", "i", "the", "嗯", "啊", "哦", "呃", "唔", "我", "是"}

// onlyFillers：整份素材只听出一两个语气词，多半是音乐或杂音，不当成台词。
func onlyFillers(lines []Line) bool {
	n := 0
	for _, l := range lines {
		for _, w := range l.Words {
			n++
			if !slices.Contains(fillers, strings.ToLower(strings.TrimFunc(w.T, func(r rune) bool { return !spoken(r) }))) {
				return false
			}
		}
	}
	return n <= 2
}

// tryOut 装好以后真的识别一小段声音，确认程序和模型能用。
func (m *Manager) tryOut(ctx context.Context) error {
	m.setPhase("installing")
	work, err := m.workDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	r := &run{m: m, ctx: ctx, work: work, engine: EngineStandard}
	pcm := make([]int16, rate)
	for i := range pcm {
		pcm[i] = int16(1000 * math.Sin(float64(i)/6))
	}
	if _, err = r.voices(pcm); err == nil {
		_, err = r.decode(pcm, []span{{0, len(pcm)}}, packModel, 0, func(float64) {})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("文件都装好了，但在这台电脑上运行不起来：%w", err)
	}
	return nil
}
