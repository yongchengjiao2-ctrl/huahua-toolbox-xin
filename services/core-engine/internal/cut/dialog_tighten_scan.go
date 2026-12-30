package cut

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"time"
)

// Local only. Each sample contains one luminance thumbnail at 10 Hz and up
// to five audio RMS windows. Neither the samples nor dialogue leave the PC.
const (
	pacePixels = 48 * 32
	paceSample = Second / 10
	paceWindow = 8 * 20 // 20 ms at 8 kHz
)

type paceEvidence struct {
	motion   []float64
	levels   []float64
	black    bool
	hasAudio bool
}

func (e *Engine) samplePace(ctx context.Context, m *Media, start, duration int64) (paceEvidence, error) {
	var out paceEvidence
	if m == nil || duration <= 0 || duration > 12*Second || start < 0 {
		return out, errors.New("镜头分析范围无效")
	}
	scan, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	load := func(options ...string) ([]byte, error) {
		args := []string{"-v", "error", "-nostdin", "-threads", "2", "-ss", fmt.Sprintf("%.6f", float64(start)/1e6), "-i", m.Path, "-t", fmt.Sprintf("%.6f", float64(duration)/1e6), "-sn", "-dn"}
		cmd := exec.CommandContext(scan, e.FFmpeg.FFmpegPath, append(args, options...)...)
		hideWindow(cmd)
		return cmd.Output()
	}
	video, err := load("-an", "-vf", "fps=10,scale=48:32:flags=area", "-pix_fmt", "gray", "-threads", "1", "-f", "rawvideo", "pipe:1")
	if err != nil || len(video)/pacePixels < 2 || int64(len(video)/pacePixels)*paceSample+paceSample < duration {
		return out, errors.New("无法读取完整画面")
	}
	out.hasAudio = m.HasAudio
	if m.HasAudio {
		pcm, err := load("-vn", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
		if err != nil || int64(len(pcm))*Second/16000+60000 < duration {
			return out, errors.New("无法核对原声")
		}
		for len(pcm) >= paceWindow*2 {
			rms := 0.0
			for i := 0; i < paceWindow; i++ {
				v := float64(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
				rms += v * v
			}
			out.levels = append(out.levels, math.Sqrt(rms/paceWindow))
			pcm = pcm[paceWindow*2:]
		}
	}
	out.black = true
	for i := 0; i+pacePixels <= len(video); i += pacePixels {
		light, diff := 0, 0
		for j, v := range video[i : i+pacePixels] {
			if v > 16 {
				light++
			}
			if i > 0 {
				diff += int(math.Abs(float64(v) - float64(video[i+j-pacePixels])))
			}
		}
		if light > pacePixels/200 {
			out.black = false
		}
		if i > 0 {
			out.motion = append(out.motion, float64(diff)/pacePixels)
		}
	}
	return out, nil
}

// Only use quiet, low-motion runs at the actual edges. Cap the quiet
// threshold, so constant loud sound cannot be "normalized" into silence.
func (s paceEvidence) edges() (head, tail int64, silent bool) {
	if len(s.motion) == 0 || s.hasAudio && len(s.levels) == 0 {
		return 0, 0, false
	}
	threshold := 0.007
	if len(s.levels) > 0 {
		levels := slices.Clone(s.levels)
		slices.Sort(levels)
		threshold = max(threshold, min(0.020, levels[len(levels)*9/10]*0.21))
	}
	silent = true
	for _, v := range s.levels {
		if v > 0.003 {
			silent = false
			break
		}
	}
	run := func(reverse bool) int64 {
		var quiet int64
		for i := range s.levels {
			j := i
			if reverse {
				j = len(s.levels) - 1 - i
			}
			if s.levels[j] > threshold {
				break
			}
			quiet += 20000
		}
		var steady int64
		for i := range s.motion {
			j := i
			if reverse {
				j = len(s.motion) - 1 - i
			}
			if s.motion[j] > 8.0 {
				break
			}
			steady += paceSample
		}
		if !s.hasAudio {
			return max(0, steady-250000)
		}
		return max(0, min(steady, quiet-160000))
	}
	return run(false), run(true), silent
}

func (e *Engine) inspectPace(ctx context.Context, m *Media, c *Clip) (head, tail int64, blank bool, err error) {
	span := sourceSpan(c)
	if span < 3*paceSample || c.Ramp != nil || c.Reversed || c.Speed <= 0 {
		return
	}
	// Keep memory and runtime bounded even for a multi-hour source.
	n := min(span, int64(12*Second))
	if span > n {
		n = 2 * Second
	}
	s, err := e.samplePace(ctx, m, c.InUs, n)
	if err != nil {
		return
	}
	head, tail, silent := s.edges()
	blank = s.black && silent && span == n
	if n < span {
		s, err = e.samplePace(ctx, m, c.InUs+span-n, n)
		if err != nil {
			return
		}
		_, tail, _ = s.edges()
	}
	return int64(float64(head) / c.Speed), int64(float64(tail) / c.Speed), blank, nil
}
