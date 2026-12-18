package cutgw

import (
	"encoding/json"
	"strings"
)

// Only forward time-aligned speech to planning. Do not forward the raw response
// (which may contain provider-specific metadata or debug fields).
func roughTimedTranscript(raw []byte, text string, duration int64) string {
	type Segment struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	}
	var v struct {
		Segments []Segment `json:"segments"`
	}
	if strings.TrimSpace(text) == "" || json.Unmarshal(raw, &v) != nil || len(v.Segments) == 0 || len(v.Segments) > 2000 {
		return text
	}
	last := 0.0
	for _, s := range v.Segments {
		if s.Start < last || s.End <= s.Start || s.End > float64(duration)/1e6 || strings.TrimSpace(s.Text) == "" {
			return text
		}
		last = s.Start
	}
	b, err := json.Marshal(struct {
		Transcript string    `json:"transcript"`
		Segments   []Segment `json:"segmentsSeconds"`
	}{text, v.Segments})
	if err != nil || len(b) > 65536 {
		return text
	}
	return string(b)
}
