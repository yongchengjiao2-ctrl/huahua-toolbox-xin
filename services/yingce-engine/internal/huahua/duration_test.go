package huahua

import "testing"

func TestQuoteDurationFromCapability(t *testing.T) {
	for _, tt := range []struct {
		kind string
		opts map[string]any
		want int
	}{
		{"audio", map[string]any{"videoSeconds": "6"}, 0},
		{"audio", map[string]any{"videoSeconds": "6", "audioDuration": "90s"}, 90},
		{"audio", map[string]any{"seconds": 15}, 15},
		{"audio", map[string]any{"duration": "auto"}, 0},
		{"video", map[string]any{"audioSeconds": "8", "videoSeconds": 5}, 5},
		{"image", map[string]any{"duration": 90}, 0},
		{"text", map[string]any{"duration": 30}, 0},
	} {
		q := intentQuoteRequest(tt.kind, "demo", tt.opts, nil)
		if q.Duration != tt.want {
			t.Errorf("%s options %v, duration %d, want %d", tt.kind, tt.opts, q.Duration, tt.want)
		}
	}
}
