package cutjob

import (
	"encoding/json"
	"math"
	"strings"
)

// Timed unwraps a transcription. The gateway returns either Segments or a text
// holding {"transcript","segmentsSeconds"}; text is always the plain speech.
func Timed(r Result) (segs []Segment, text string) {
	text = strings.TrimSpace(r.Text)
	var v struct {
		Transcript string `json:"transcript"`
		Segments   []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segmentsSeconds"`
	}
	wrapped := strings.HasPrefix(text, "{") && json.Unmarshal([]byte(text), &v) == nil && len(v.Segments) > 0
	if wrapped {
		text = strings.TrimSpace(v.Transcript)
	}
	if len(r.Segments) > 0 {
		return r.Segments, text
	}
	if wrapped {
		for _, s := range v.Segments {
			segs = append(segs, Segment{Start: int64(math.Round(s.Start * 1e6)), End: int64(math.Round(s.End * 1e6)), Text: s.Text})
		}
	}
	return segs, text
}
