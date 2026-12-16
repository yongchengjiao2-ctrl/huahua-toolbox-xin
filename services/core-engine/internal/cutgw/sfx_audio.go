package cutgw

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"huahua-toolbox/core-engine/internal/sfxseed"
)

func wavDuration(b []byte) int64 {
	le := binary.LittleEndian
	if len(b) < 44 || string(b[:4]) != "RIFF" || int(le.Uint32(b[4:])) != len(b)-8 || string(b[8:12]) != "WAVE" {
		return 0
	}
	var rate, frame, bytes int64
	for b = b[12:]; len(b) > 0; {
		if len(b) < 8 {
			return 0
		}
		size := int64(le.Uint32(b[4:]))
		end := 8 + size + size%2
		if end > int64(len(b)) {
			return 0
		}
		switch string(b[:4]) {
		case "fmt ":
			if rate != 0 || size < 16 || le.Uint16(b[8:]) != 1 || le.Uint16(b[22:]) != 16 {
				return 0
			}
			frame = 2 * int64(le.Uint16(b[10:]))
			rate = int64(le.Uint32(b[12:]))
			if frame < 2 || frame > 4 || rate < 8000 || rate > 96000 || int64(le.Uint16(b[20:])) != frame || int64(le.Uint32(b[16:])) != frame*rate {
				return 0
			}
		case "data":
			if frame == 0 || size == 0 || size%frame != 0 || bytes != 0 {
				return 0
			}
			// Never settle a silent output that the desktop importer would reject.
			audible := false
			for n := int64(8); n < 8+size; n += 2 {
				sample := int16(le.Uint16(b[n:]))
				if sample > 1 || sample < -1 {
					audible = true
					break
				}
			}
			if !audible {
				return 0
			}
			bytes = size
		}
		b = b[end:]
	}
	if bytes == 0 {
		return 0
	}
	return bytes * 1000000 / (rate * frame)
}
func (j *sfxJob) accept(r sfxseed.Result) bool {
	if len(r.Outputs) != j.Input.Tracks {
		return false
	}
	var total int64
	var out []sfxOutput
	for i, o := range r.Outputs {
		if o.MIME != "audio/wav" || len(o.DataBase64) > 32<<20 {
			return false
		}
		b, e := base64.StdEncoding.Strict().DecodeString(o.DataBase64)
		us := wavDuration(b)
		if e != nil || us < 50000 || us > 61000000 {
			return false
		}
		total += us
		out = append(out, sfxOutput{fmt.Sprintf("sfx-%02d.wav", i+1), o.MIME, o.DataBase64})
	}
	// Seed reports aggregate track milliseconds. Never charge above delivered
	// duration, the confirmed cap or the actual discounted reservation.
	if r.DurationMs > 0 && r.DurationMs < total/1000 {
		total = r.DurationMs * 1000
	}
	j.DurationMs = total / 1000
	maxUs := j.Input.DurationUs * int64(j.Input.Tracks)
	j.Due = ceilRatio(j.Reserved, min(maxUs, total), maxUs)
	j.Outputs = out
	return true
}
func mockAudio(in sfxseed.Input) sfxseed.Result {
	if strings.Contains(in.Prompt, "失败") {
		return sfxseed.Result{Status: "failed"}
	}
	r := sfxseed.Result{Status: "ready"}
	n := int(in.DurationUs * 16000 / 1000000)
	b := make([]byte, 44+n*2)
	copy(b, "RIFF0000WAVEfmt ")
	copy(b[36:], "data")
	le := binary.LittleEndian
	for pos, v := range map[int]int{4: len(b) - 8, 16: 16, 20: 65537, 24: 16000, 28: 32000, 32: 16<<16 | 2, 40: n * 2} {
		le.PutUint32(b[pos:], uint32(v))
	}
	for i := 0; i < in.Tracks; i++ {
		for k := 0; k < n; k++ {
			t := float64(k) / 16000
			x := 12000 * math.Exp(-4*t) * math.Sin(2*math.Pi*(180+float64(i)*110)*t)
			le.PutUint16(b[44+k*2:], uint16(int16(x)))
		}
		r.Outputs = append(r.Outputs, sfxseed.Output{MIME: "audio/wav", DataBase64: base64.StdEncoding.EncodeToString(b)})
	}
	return r
}
