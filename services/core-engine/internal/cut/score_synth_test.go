package cut

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"
)

func TestScoreRhythmAndGaps(t *testing.T) {
	t.Setenv("HUAHUA_AUDIO_INDEX_PATH", "")
	e := testEngine(t)
	p := &Project{Tracks: []*Track{{Main: true, Kind: TrackVideo, Clips: []*Clip{
		{Kind: "video", Name: "快跑", DurationUs: 6 * Second},
		{Kind: "video", Name: "再见", StartUs: 6 * Second, DurationUs: 6 * Second},
		{Kind: "video", Name: "拥抱", StartUs: 12 * Second, DurationUs: 6 * Second},
	}}}}
	cues, w := e.planScore(p, 0, 18*Second, nil, 128)
	if len(cues) != 3 || w != "" {
		t.Fatalf("%+v %s", cues, w)
	}
	for i, mood := range []string{"紧张", "悲伤", "温馨"} {
		c := cues[i]
		if c.Score == nil || c.Score.Mood != mood || c.DurationUs >= 6*Second || c.TargetUs != int64(i)*6*Second {
			t.Fatalf("%+v", c)
		}
		a, err := c.Score.render(context.Background(), c.DurationUs)
		if err != nil || len(a) < 44 || string(a[:4]) != "RIFF" || int(binary.LittleEndian.Uint32(a[40:])) != len(a)-44 || bytes.Equal(a[44:], make([]byte, len(a)-44)) {
			t.Fatal("bad preview", err)
		}
		b, _ := c.Score.render(context.Background(), c.DurationUs)
		if !bytes.Equal(a, b) {
			t.Fatal("unstable preview")
		}
	}
	if cues[1].Score.BPM >= cues[0].Score.BPM {
		t.Fatal("tempo")
	}
}
