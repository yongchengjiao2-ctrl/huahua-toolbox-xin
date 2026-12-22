package cutgw

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/sfxseed"
)

func wavDuration(b []byte) int64 { return cutjob.WAVDuration(b) }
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
