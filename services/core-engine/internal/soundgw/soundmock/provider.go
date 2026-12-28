// Package soundmock 是声音设计的模拟供应商、模拟积分和最小 HTTP 层。
//
// 只给测试代码和 cmd/sound-mock 用。正式程序不引用它，也没有开关能打开它；
// soundgw 的 TestFormalBinariesHaveNoMock 会检查这一点。
package soundmock

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/soundgw"
)

// Faults 可以随时改，下一次调用生效。
type Faults struct {
	GenerateMs int64          `json:"generateMs"`
	SplitMs    int64          `json:"splitMs"`
	Generate   string         `json:"generate"` // ok / reject / uncertain
	Split      string         `json:"split"`    // ok / reject（两次都拒绝）/ reject-once / uncertain
	Silent     []soundgw.Kind `json:"silent"`   // 拆出来全静音的类
}

func (f Faults) valid() bool {
	g, s := f.Generate, f.Split
	for _, k := range f.Silent {
		if !slices.Contains(soundgw.Kinds, k) {
			return false
		}
	}
	return f.GenerateMs >= 0 && f.SplitMs >= 0 && f.GenerateMs <= 600_000 && f.SplitMs <= 600_000 &&
		(g == "ok" || g == "reject" || g == "uncertain") && (s == "ok" || s == "reject" || s == "reject-once" || s == "uncertain")
}

type Provider struct {
	mu               sync.Mutex
	faults           Faults
	rejected         map[string]bool
	generates, split int
}

func NewProvider(f Faults) *Provider { return &Provider{faults: f, rejected: map[string]bool{}} }
func (p *Provider) Set(f Faults) error {
	if !f.valid() {
		return errors.New("模拟参数不对")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.faults = f
	return nil
}
func (p *Provider) Faults() Faults { p.mu.Lock(); defer p.mu.Unlock(); return p.faults }

// Calls 返回生成和拆分各调用了几次。
func (p *Provider) Calls() (generate, split int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.generates, p.split
}

func wait(ctx context.Context, ms int64) error {
	select {
	case <-ctx.Done():
		return soundgw.ErrUncertain
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return nil
	}
}

func (p *Provider) Generate(ctx context.Context, in soundgw.GenerateInput) (soundgw.Audio, error) {
	p.mu.Lock()
	p.generates++
	f := p.faults
	p.mu.Unlock()
	if err := wait(ctx, f.GenerateMs); err != nil {
		return soundgw.Audio{}, err
	}
	switch f.Generate {
	case "reject":
		return soundgw.Audio{}, soundgw.ErrRejected
	case "uncertain":
		return soundgw.Audio{}, soundgw.ErrUncertain
	}
	return soundgw.Audio{Kind: soundgw.Full, Data: wav(mix(in.Kinds, in.DurationUs), rate, 2), DurationUs: in.DurationUs}, nil
}

func (p *Provider) Separate(ctx context.Context, in soundgw.SeparateInput) ([]soundgw.Audio, error) {
	p.mu.Lock()
	p.split++
	f := p.faults
	once := f.Split == "reject-once" && !p.rejected[in.RequestID[:max(0, len(in.RequestID)-2)]]
	if once {
		p.rejected[in.RequestID[:max(0, len(in.RequestID)-2)]] = true
	}
	p.mu.Unlock()
	if err := wait(ctx, f.SplitMs); err != nil {
		return nil, err
	}
	switch {
	case f.Split == "reject" || once:
		return nil, soundgw.ErrRejected
	case f.Split == "uncertain":
		return nil, soundgw.ErrUncertain
	}
	// 自己生成的完整音轨：还原出当初混进去的几条，加起来和它逐采样相等。
	if full := wav(mix(in.Kinds, in.DurationUs), rate, 2); string(full) == string(in.WAV) {
		var out []soundgw.Audio
		for _, k := range in.Kinds {
			out = append(out, soundgw.Audio{Kind: k, Data: wav(stem(k, in.DurationUs), rate, 2), DurationUs: in.DurationUs})
		}
		return mute(out, f.Silent), nil
	}
	list, err := bands(in)
	return mute(list, f.Silent), err
}

func mute(list []soundgw.Audio, kinds []soundgw.Kind) []soundgw.Audio {
	for _, a := range list {
		if slices.Contains(kinds, a.Kind) {
			clear(a.Data[44:])
		}
	}
	return list
}

const rate = 44100

func frames(us int64) int { return int((us*rate + 999_999) / 1_000_000) }

// mix 直接把整数采样相加：每条峰值不超过满幅的 0.19，五条相加也不会削波。
func mix(kinds []soundgw.Kind, us int64) []int16 {
	out := make([]int16, frames(us)*2)
	for _, k := range kinds {
		for i, v := range stem(k, us) {
			out[i] += v
		}
	}
	return out
}

type noise uint32

func (n *noise) next() float64 {
	*n = *n*1664525 + 1013904223
	return float64(int32(*n)) / (1 << 31)
}

// 谐振器：给噪声或脉冲一个音高。
type reson struct{ a, b, g, y1, y2 float64 }

func newReson(hz, width float64) reson {
	r := math.Exp(-math.Pi * width / rate)
	return reson{a: 2 * r * math.Cos(2*math.Pi*hz/rate), b: -r * r, g: 1 - r}
}
func (r *reson) run(x float64) float64 {
	y := r.g*x + r.a*r.y1 + r.b*r.y2
	r.y2, r.y1 = r.y1, y
	return y
}

// stem 合成一条能一听就分清的声音，同样的输入永远得到同样的结果。
func stem(k soundgw.Kind, us int64) []int16 {
	n := frames(us)
	buf := make([]float64, n*2)
	seed := noise(7)
	for _, c := range k {
		seed = seed*31 + noise(c)
	}
	switch k {
	case soundgw.FX: // 每 3 秒一次：先是升高的呼啸，再是低沉的撞击
		body := newReson(900, 500)
		phase := 0.0
		for i := range n {
			t := math.Mod(float64(i)/rate, 3)
			var v float64
			if t < 0.9 {
				body.a = 2 * math.Exp(-math.Pi*500/rate) * math.Cos(2*math.Pi*(300+2600*t)/rate)
				v = body.run(seed.next()) * 5 * t * t
			} else {
				d := t - 0.9
				phase += 2 * math.Pi * (45 + 90*math.Exp(-9*d)) / rate
				v = 1.6*math.Sin(phase)*math.Exp(-3.2*d) + 0.5*seed.next()*math.Exp(-35*d)
			}
			buf[i*2], buf[i*2+1] = v*(1-t/6), v*(0.5+t/6)
		}
	case soundgw.Foley: // 脚步：每 0.55 秒一步，左右交替，跟和掌两下
		low, high := newReson(170, 120), newReson(1900, 900)
		for i := range n {
			t := float64(i) / rate
			step := int(t / 0.55)
			d := t - float64(step)*0.55
			x := seed.next() * (math.Exp(-60*d) + 0.6*math.Exp(-70*math.Max(0, d-0.09))*b2f(d >= 0.09))
			v := low.run(x)*9 + high.run(x)*2
			left := 0.45 + 0.3*float64(step%2)
			buf[i*2], buf[i*2+1] = v*left, v*(1.2-left)
		}
	case soundgw.Music: // 四个和弦循环，加一条分解和弦
		chords := [][]float64{{220, 261.63, 329.63}, {174.61, 220, 261.63}, {261.63, 329.63, 392}, {196, 246.94, 293.66}}
		for i := range n {
			t := float64(i) / rate
			c := chords[int(t/2)%4]
			d := math.Mod(t, 2)
			env := math.Min(1, d*6) * math.Min(1, (2-d)*6)
			var pad float64
			for _, f := range c {
				pad += math.Sin(2*math.Pi*f*t) + 0.35*math.Sin(2*math.Pi*f*2.003*t)
			}
			at := math.Mod(t, 0.25)
			note := c[int(t/0.25)%3] * 2
			pluck := math.Sin(2*math.Pi*note*t) * math.Exp(-11*at) * math.Min(1, at*300)
			buf[i*2], buf[i*2+1] = 0.25*pad*env+0.8*pluck, 0.25*pad*env+0.5*pluck
		}
	case soundgw.Voice: // 含糊的说话声：声带脉冲过三个共振峰，元音和音高随音节变
		vowels := [][3]float64{{730, 1090, 2440}, {270, 2290, 3010}, {570, 840, 2410}, {530, 1840, 2480}, {300, 870, 2240}}
		var f [3]reson
		last, phase := -1, 0.0
		for i := range n {
			t := float64(i) / rate
			syl := int(t / 0.22)
			d := t - float64(syl)*0.22
			if syl != last {
				last = syl
				for q, hz := range vowels[(syl*7+syl/3)%5] {
					next := newReson(hz, 90+40*float64(q))
					f[q].a, f[q].b, f[q].g = next.a, next.b, next.g
				}
			}
			pitch := 125 + 22*math.Sin(t*2.1) + 12*float64((syl*5)%4)
			phase = math.Mod(phase+pitch/rate, 1)
			talk := b2f(syl%9 < 7) * math.Sin(math.Pi*math.Min(1, d/0.2)) // 每两秒停一下
			x := ((1-phase)*2 - 1 + 0.08*seed.next()) * talk
			v := f[0].run(x) + 0.6*f[1].run(x) + 0.3*f[2].run(x)
			buf[i*2], buf[i*2+1] = v, v
		}
	case soundgw.Ambience: // 雨和远处的低频，左右不同
		var l, r, lowL, lowR float64
		for i := range n {
			t := float64(i) / rate
			a, b := seed.next(), seed.next()
			l, r = l+0.35*(a-l), r+0.35*(b-r)
			lowL, lowR = lowL+0.008*(a-lowL), lowR+0.008*(b-lowR)
			swell := 0.75 + 0.25*math.Sin(t*0.7)
			buf[i*2], buf[i*2+1] = (0.4*(a-l)+4*lowL)*swell, (0.4*(b-r)+4*lowR)*swell
		}
	}
	peak := 1e-9
	for _, v := range buf {
		peak = math.Max(peak, math.Abs(v))
	}
	out := make([]int16, len(buf))
	fade := min(rate/50, n/2) // 头尾 20 毫秒淡入淡出，没有爆音
	for i, v := range buf {
		at := i / 2
		g := math.Min(1, float64(min(at, n-1-at))/float64(max(1, fade)))
		out[i] = int16(v / peak * g * 0.19 * 32767)
	}
	return out
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// bands 拆分用户自己的声音：按频段切开，几条加起来约等于原声。只为联调，不代表真实效果。
func bands(in soundgw.SeparateInput) ([]soundgw.Audio, error) {
	le := binary.LittleEndian
	b := in.WAV
	if len(b) < 44 {
		return nil, soundgw.ErrRejected
	}
	var hz, ch int
	var pcm []byte
	for p := 12; p+8 <= len(b); {
		size := int(le.Uint32(b[p+4:]))
		if p+8+size > len(b) {
			return nil, soundgw.ErrRejected
		}
		switch string(b[p : p+4]) {
		case "fmt ":
			ch, hz = int(le.Uint16(b[p+10:])), int(le.Uint32(b[p+12:]))
		case "data":
			pcm = b[p+8 : p+8+size]
		}
		p += 8 + size + size%2
	}
	if hz == 0 || ch < 1 || ch > 2 || len(pcm) == 0 {
		return nil, soundgw.ErrRejected
	}
	cuts := []float64{180, 600, 1800, 5000}
	rest := make([]float64, len(pcm)/2)
	for i := range rest {
		rest[i] = float64(int16(le.Uint16(pcm[i*2:])))
	}
	var out []soundgw.Audio
	for q, k := range in.Kinds {
		part := make([]int16, len(rest))
		if q == len(in.Kinds)-1 {
			for i, v := range rest {
				part[i] = clamp(v)
			}
		} else {
			a := 1 - math.Exp(-2*math.Pi*cuts[q]/float64(hz))
			var y [2]float64
			for i, v := range rest {
				c := i % ch
				y[c] += a * (v - y[c])
				part[i] = clamp(y[c])
				rest[i] = v - y[c]
			}
		}
		out = append(out, soundgw.Audio{Kind: k, Data: wav(part, hz, ch), DurationUs: int64(len(part)/ch) * 1_000_000 / int64(hz)})
	}
	return out, nil
}

func clamp(v float64) int16 { return int16(math.Max(-32768, math.Min(32767, math.Round(v)))) }

func wav(s []int16, hz, ch int) []byte {
	b := make([]byte, 44+len(s)*2)
	le := binary.LittleEndian
	copy(b, "RIFF")
	le.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], uint16(ch))
	le.PutUint32(b[24:], uint32(hz))
	le.PutUint32(b[28:], uint32(hz*ch*2))
	le.PutUint16(b[32:], uint16(ch*2))
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(len(s)*2))
	for i, v := range s {
		le.PutUint16(b[44+i*2:], uint16(v))
	}
	return b
}
