package cutgw

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/cutjob"
	"math"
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

// transcriptSegments 单独识别字幕时返回的分句时间（时间线微秒）。
// 只取起止和文字；个别坏段跳过，结尾略超出的截到总时长。一段都没有时返回空，由剪辑端估算。
func transcriptSegments(raw []byte, duration int64) []cutjob.Segment {
	var v struct {
		Segments []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segments"`
	}
	if json.Unmarshal(raw, &v) != nil || len(v.Segments) > 5000 {
		return nil
	}
	var out []cutjob.Segment
	size := 0
	for _, s := range v.Segments {
		text := strings.TrimSpace(s.Text)
		if text == "" || s.Start < 0 || s.End <= s.Start || s.End > 1e6 {
			continue
		}
		start, end := int64(math.Round(s.Start*1e6)), min(int64(math.Round(s.End*1e6)), duration)
		if size += len(text); size > 65536 {
			return nil // 和正文同一个上限
		}
		if end > start {
			out = append(out, cutjob.Segment{Start: start, End: end, Text: text})
		}
	}
	return out
}
