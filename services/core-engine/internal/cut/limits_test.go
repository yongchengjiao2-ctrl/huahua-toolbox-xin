package cut

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestTimeLimits(t *testing.T) {
	const hour = 3600 * Second
	fresh := func(length int64) *Project {
		p := NewProject("x", "16:9")
		p.Media = []*Media{{ID: "m", Kind: "video", DurationUs: length, HasAudio: true}}
		if _, err := Apply(p, op("add_clip", map[string]any{"mediaId": "m"})); err != nil {
			t.Fatal(err)
		}
		return p
	}
	args := func(p *Project, n any) []Op {
		id := ""
		for _, tr := range p.Tracks {
			if tr.Main {
				id = tr.Clips[0].ID
			}
		}
		return []Op{
			op("add_text", map[string]any{"text": "字", "durationUs": n}),
			op("add_text", map[string]any{"text": "字", "startUs": n}),
			op("add_solid", map[string]any{"color": "#fff", "durationUs": n}),
			op("add_solid", map[string]any{"color": "#fff", "startUs": n, "durationUs": Second}),
			op("add_effect", map[string]any{"effect": "blur", "durationUs": n}),
			op("add_effect", map[string]any{"effect": "blur", "startUs": n}),
			op("set_captions", map[string]any{"cues": []any{map[string]any{"text": "字", "startUs": n, "durationUs": Second}}}),
			op("set_captions", map[string]any{"cues": []any{map[string]any{"text": "字", "startUs": 0, "durationUs": n}}}),
			op("freeze_frame", map[string]any{"clipId": id, "atUs": Second, "durationUs": n}),
			op("move_clip", map[string]any{"clipId": id, "startUs": n}),
			op("add_clip", map[string]any{"mediaId": "m", "startUs": n, "newTrack": true}),
			op("trim_clip", map[string]any{"clipId": id, "side": "right", "toUs": n}),
			op("add_marker", map[string]any{"atUs": n}),
		}
	}
	// 极大、超出整数、负的极大、刚过上限：全部拒绝，说中文
	for _, n := range []any{int64(9e18), int64(math.MaxInt64), json.Number("1e30"), json.Number("1e999"), int64(-9e18), 100*hour + 1} {
		for _, o := range args(fresh(10*Second), n) {
			if _, err := Apply(fresh(10*Second), o); err != errTooLong || !strings.Contains(err.Error(), "最长 100 小时") {
				t.Fatalf("%s %s: %v", o.Type, o.Args, err)
			}
		}
	}
	// 三小时素材在两个半小时处照常改
	for _, n := range []int64{5 * hour / 2, 96 * hour} {
		p := fresh(3 * hour)
		for _, o := range args(p, n) {
			q := cloneProject(p)
			if _, err := Apply(q, o); err != nil {
				t.Fatalf("%s %s: %v", o.Type, o.Args, err)
			}
			if d := q.DurationUs(); d <= 0 || d > 100*hour {
				t.Fatal(o.Type, d)
			}
		}
	}
	// 每个参数都不大，叠起来过长也拒绝；旧草稿里已经过长的，能改短、能删
	p := fresh(10 * Second)
	if _, err := Apply(p, op("add_text", map[string]any{"text": "字", "startUs": 60 * hour, "durationUs": 60 * hour})); err != errTooLong {
		t.Fatal(err)
	}
	old := fresh(10 * Second)
	if _, err := Apply(old, op("add_text", map[string]any{"text": "字"})); err != nil {
		t.Fatal(err)
	}
	var bad *Clip
	for _, tr := range old.Tracks {
		for _, c := range tr.Clips {
			if c.Text != "" {
				bad = c
			}
		}
	}
	bad.StartUs, bad.DurationUs = 9e18, 9e18
	if _, err := Apply(old, op("add_marker", map[string]any{"atUs": Second})); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(old, op("delete_clips", map[string]any{"clipIds": []string{bad.ID}})); err != nil || old.DurationUs() != 10*Second {
		t.Fatal(err, old.DurationUs())
	}
}
