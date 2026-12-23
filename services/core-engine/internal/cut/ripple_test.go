package cut

import (
	"slices"
	"testing"
)

// 一次删几段并让后面前移：画面和分离出来的声音要一起移动同样的距离。
func TestRippleDeleteSeveral(t *testing.T) {
	clips := func(prefix string) (v []*Clip) {
		for i, s := range []int64{0, 7140, 7170, 7190} {
			end := []int64{7140, 7170, 7190, 7200}[i]
			v = append(v, &Clip{ID: prefix + string(rune('1'+i)), Kind: "video", StartUs: s * Second, DurationUs: (end - s) * Second, Speed: 1, Volume: 1})
		}
		return
	}
	for _, order := range [][]string{{"v1", "v2", "a1", "a2"}, {"a2", "v2", "a1", "v1"}} {
		p := NewProject("前移", "16:9")
		p.Tracks[1].Clips, p.Tracks[2].Clips = clips("v"), clips("a")
		if _, err := Apply(p, mustOp("delete_clips", map[string]any{"clipIds": order, "ripple": true})); err != nil {
			t.Fatal(err)
		}
		for _, tr := range p.Tracks[1:] {
			var at []int64
			for _, c := range tr.Clips {
				at = append(at, c.StartUs/Second)
			}
			if !slices.Equal(at, []int64{0, 20}) {
				t.Fatal(tr.Name, at)
			}
		}
	}
	// 隔着删：各段前移的距离不同
	p := NewProject("隔着删", "16:9")
	p.Tracks[2].Clips = clips("a")
	if _, err := Apply(p, mustOp("delete_clips", map[string]any{"clipIds": []string{"a2", "a3"}, "ripple": true})); err != nil {
		t.Fatal(err)
	}
	if c := p.Tracks[2].Clips; c[0].StartUs != 0 || c[1].StartUs != 7140*Second {
		t.Fatal(c[0].StartUs, c[1].StartUs)
	}
}
