package cut

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// A cue has a reproducible arrangement. Preview and placement share the same renderer.
type scoreCue struct {
	Mood      string `json:"mood"`
	BPM       int    `json:"bpm"`
	Variation int    `json:"variation"`
}
type harmony struct {
	tempo int
	roots [4]int // semitones above C2
	minor [4]bool
	pulse float64
}

var palettes = map[string]harmony{
	"悬疑": {74, [4]int{2, 3, 10, 9}, [4]bool{true, false, false, false}, .45},
	"紧张": {126, [4]int{9, 5, 2, 4}, [4]bool{true, false, true, false}, 1},
	"悲伤": {62, [4]int{9, 4, 5, 0}, [4]bool{true, true, false, false}, 0},
	"温馨": {84, [4]int{0, 7, 9, 5}, [4]bool{false, false, true, false}, .18},
	"氛围": {78, [4]int{5, 0, 2, 9}, [4]bool{false, false, true, true}, .1},
}

func (s scoreCue) valid(d int64) bool {
	_, ok := palettes[s.Mood]
	return ok && d >= Second && d <= 30*Second && s.BPM >= 50 && s.BPM <= 160 && s.Variation >= 0 && s.Variation <= 127
}
func (s scoreCue) name() string {
	return fmt.Sprintf("%s · %d BPM · %02d", s.Mood, s.BPM, s.Variation+1)
}
func (s scoreCue) render(ctx context.Context, d int64) ([]byte, error) {
	if !s.valid(d) {
		return nil, errors.New("配乐段落参数无效")
	}
	const rate = 32000
	samples := make([]float64, (d*rate+Second-1)/Second)
	beat := 60 / float64(s.BPM)
	h := palettes[s.Mood]
	// Recurrent oscillators keep long projects affordable on a laptop.
	note := func(at, length float64, pitch int, gain, attack, decay float64) {
		begin := int(at * rate)
		stop := min(len(samples), begin+int(length*rate))
		if begin >= stop || gain == 0 {
			return
		}
		omega := 2 * math.Pi * 440 * math.Exp2(float64(pitch-69)/12) / rate
		step := 2 * math.Cos(omega)
		prev, cur := -math.Sin(omega), 0.
		env, fall := gain, math.Exp(-decay/rate)
		for i := begin; i < stop; i++ {
			ramp := min(1., float64(i-begin)/(attack*rate), float64(stop-i)/(.12*rate))
			samples[i] += env * ramp * cur
			prev, cur = cur, step*cur-prev
			env *= fall
		}
	}
	for bar := 0; float64(bar*4)*beat < float64(d)/1e6; bar++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pos := (bar + s.Variation) % 4
		root := 36 + h.roots[pos]
		third := 4
		if h.minor[pos] {
			third = 3
		}
		chord := []int{0, third, 7, 12, 14, 19}
		at := float64(bar*4) * beat
		note(at, 4*beat, root, .19, .065, .55)
		for _, offset := range []int{0, third, 7, 14} {
			note(at, 4.3*beat, root+12+offset, .068, .28, .23)
		}
		for j := 0; j < 8; j++ {
			onset := at + float64(j)*beat/2
			if j%2 == 0 {
				note(onset, .45, root, .2*h.pulse, .008, 9)
			}
			if h.pulse < .4 && j%2 == 1 || j == 7 {
				continue
			}
			degree := []int{0, 2, 1, 3, 5, 3, 2, 1}[(j+2*s.Variation+bar)%8]
			pitch := root + 12 + chord[degree]
			note(onset, 1.8*beat, pitch, .14, .012, 2.8)
			note(onset, beat, pitch+12, .041, .004, 5)
			note(onset+.75*beat, beat, pitch, .028, .025, 4)
		}
	}
	out := make([]byte, 44+2*len(samples))
	copy(out, "RIFF----WAVEfmt ")
	put := binary.LittleEndian.PutUint32
	put(out[4:], uint32(len(out)-8))
	put(out[16:], 16)
	put(out[20:], 0x10001)
	put(out[24:], rate)
	put(out[28:], rate*2)
	put(out[32:], 0x100002)
	copy(out[36:], "data")
	put(out[40:], uint32(len(out)-44))
	for i, v := range samples {
		edge := min(1., float64(i)/(.05*rate), float64(len(samples)-i)/(.28*rate))
		binary.LittleEndian.PutUint16(out[44+i*2:], uint16(int16(max(-1., min(1., v*edge))*32767)))
	}
	return out, nil
}

func previewScore(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	bpm, _ := strconv.Atoi(q.Get("bpm"))
	v, _ := strconv.Atoi(q.Get("variation"))
	d, _ := strconv.ParseInt(q.Get("durationUs"), 10, 64)
	cue := scoreCue{q.Get("mood"), bpm, v}
	data, err := cue.render(r.Context(), d)
	if err != nil {
		fail(w, 400, err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, "score.wav", time.Time{}, bytes.NewReader(data))
}

func (e *Engine) stageScore(ctx context.Context, p *Project, s scoreCue, d int64) (*Media, error) {
	data, err := s.render(ctx, d)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(e.DataDir, "music-cache")
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(root, "score-*.wav")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	m := &Media{ID: newID("m"), Name: s.name() + ".wav", Kind: "audio", HasAudio: true, Path: f.Name(), DurationUs: d, Source: "local"}
	if err = e.persistMusicCache(p.ID, m); err != nil {
		return nil, err
	}
	for _, old := range p.Media {
		if old.Path == m.Path {
			return old, nil
		}
	}
	p.Media = append(p.Media, m)
	return m, nil
}
