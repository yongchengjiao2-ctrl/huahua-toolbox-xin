package cut

import (
	"math"
	"strings"
	"testing"
)

func bilingualProject(w, h int) *Project {
	return &Project{Width: w, Height: h, FPS: 25, Tracks: []*Track{{ID: "main", Kind: TrackVideo, Main: true, Clips: []*Clip{{ID: "v", Kind: "image", DurationUs: 60 * Second, Speed: 1, Transform: defaultTransform()}}}}}
}

func TestBilingualCaptions(t *testing.T) {
	long := map[string]any{"startUs": 5 * Second, "durationUs": 6 * Second,
		"en": "I told you a thousand times, never come back to this house, not even when the lights are on and the door is open.",
		"zh": "我跟你说过一千遍，不要再回到这栋房子里来，哪怕灯亮着、门也开着，你也不许踏进来一步。"}
	for _, size := range [][2]int{{1080, 1920}, {720, 1280}, {1920, 1080}, {1080, 1080}} {
		p := bilingualProject(size[0], size[1])
		if _, err := Apply(p, op("add_overlay", map[string]any{})); err == nil {
			t.Fatal("空镜没有素材也放进去了")
		}
		p.Media = []*Media{{ID: "sea", Kind: "image", Name: "海.jpg"}}
		cues := []any{map[string]any{"startUs": Second, "durationUs": 2 * Second, "en": "You came back?", "zh": "你还知道回来？"}, long,
			map[string]any{"startUs": 12 * Second, "durationUs": 4 * Second, "en": "Yes, but I never meant to hurt you or the child who was waiting upstairs.", "zh": "是"}}
		// 先有空镜再写字幕，写完以后又加空镜，字幕都要在最上面
		for _, step := range []Op{op("add_overlay", map[string]any{"mediaId": "sea", "startUs": Second, "durationUs": 3 * Second}),
			op("set_bilingual_captions", map[string]any{"cues": cues}), op("add_overlay", map[string]any{"mediaId": "sea", "startUs": 2 * Second, "durationUs": 3 * Second})} {
			if _, err := Apply(p, step); err != nil {
				t.Fatal(size, err)
			}
		}
		if p.Tracks[0].Name != "English" || p.Tracks[1].Name != "中文" || len(p.Tracks) != 5 {
			t.Fatal(size, "字幕轨不在最上层")
		}
		en, zh := p.Tracks[0].Clips, p.Tracks[1].Clips
		if len(en) != len(zh) || len(en) < 4 {
			t.Fatal(size, len(en), len(zh))
		}
		var a, b strings.Builder
		for i := range en {
			if en[i].StartUs != zh[i].StartUs || en[i].DurationUs != zh[i].DurationUs || en[i].DurationUs < 300_000 {
				t.Fatal(size, "两种语言时间不一致", i)
			}
			if i > 0 && en[i].StartUs < en[i-1].EndUs() {
				t.Fatal(size, "前后重叠", i)
			}
			h := float64(size[1])
			for _, c := range []*Clip{en[i], zh[i]} {
				if w := textEm(c.Text) * c.Style.Size * h; w > float64(size[0])*bilingualWide+1 || strings.Contains(c.Text, "\n") {
					t.Fatalf("%v「%s」宽 %.0f，超出画面", size, c.Text, w)
				}
			}
			// 上下两行的中心距离要大于两行半高之和
			gap := (en[i].Transform.Y - zh[i].Transform.Y) / 2 * h
			if need := (en[i].Style.Size + zh[i].Style.Size) * h * bilingualLine / 2; gap < need-0.01 {
				t.Fatalf("%v 两行相距 %.1f，至少要 %.1f", size, gap, need)
			}
			if en[i].StartUs >= 5*Second && en[i].StartUs < 11*Second {
				a.WriteString(en[i].Text + " ")
				b.WriteString(zh[i].Text)
			}
		}
		if strings.TrimSpace(a.String()) != long["en"] || b.String() != long["zh"] {
			t.Fatalf("%v 拆开后文字变了\n%s\n%s", size, a.String(), b.String())
		}
		if last := en[len(en)-1]; last.EndUs() != 16*Second || zh[len(zh)-1].Text != "是" {
			t.Fatal(size, "短的一边没有停留到最后")
		}
		if _, err := Apply(p, op("set_bilingual_captions", map[string]any{"cues": cues})); err == nil {
			t.Fatal("重叠的字幕也写进去了")
		}
		n := len(en)
		if _, err := Apply(p, op("set_bilingual_captions", map[string]any{"cues": cues, "replace": true})); err != nil || len(p.Tracks[0].Clips) != n || len(p.Tracks) != 5 {
			t.Fatal("整轨替换", err)
		}
	}
	p := bilingualProject(1080, 1920)
	for name, cue := range map[string]map[string]any{
		"缺一种语言": {"startUs": 0, "durationUs": Second, "en": "Hi", "zh": " "}, "时间不对": {"startUs": 0, "durationUs": 0, "en": "Hi", "zh": "嗨"}} {
		if _, err := Apply(p, op("set_bilingual_captions", map[string]any{"cues": []any{cue}})); err == nil {
			t.Error(name)
		}
	}
	if len(p.Tracks) != 1 {
		t.Fatal("失败了还留下空轨")
	}
	// 时间太短拆不开时缩小，仍然不超出
	if _, err := Apply(p, op("set_bilingual_captions", map[string]any{"cues": []any{map[string]any{"startUs": 0, "durationUs": 400_000, "en": "I never meant to hurt you or anyone", "zh": "我从来没有想过要伤害你或者任何人"}}})); err != nil {
		t.Fatal(err)
	}
	if c := p.Tracks[0].Clips[0]; len(p.Tracks[0].Clips) != 1 || textEm(c.Text)*c.Style.Size*1920 > 1080 {
		t.Fatal("短字幕超出画面")
	}
}

func TestPlaceMusicDucks(t *testing.T) {
	p := bilingualProject(1080, 1920)
	p.Media = []*Media{{ID: "bgm", Kind: "audio", Name: "悬疑.wav", HasAudio: true, DurationUs: 20 * Second}}
	r, err := Apply(p, op("place_music", map[string]any{"mediaId": "bgm", "startUs": 0, "durationUs": 20 * Second, "volume": 0.2, "duckDb": -12, "fadeInUs": 500_000}))
	if err != nil {
		t.Fatal(err)
	}
	tr, _, c := p.FindClip(r.ClipIDs[0])
	if tr.AudioRole != "music" || isVoice(p, tr, c) {
		t.Fatal("配乐被当成人声")
	}
	keys := duckKeys([]timeSpan{{5 * Second, 8 * Second}}, c)
	if len(keys) != 4 || math.Abs(keys[1].Value-dbGain(-12)) > 1e-9 {
		t.Fatalf("%+v", keys)
	}
	if _, err := Apply(p, op("place_music", map[string]any{"mediaId": "bgm", "startUs": 19 * Second, "durationUs": 20 * Second, "volume": 0.2})); err != nil || len(p.Tracks) != 3 {
		t.Fatal("重叠的配乐应放到另一条轨", err)
	}
}

func TestTakeReport(t *testing.T) {
	m := &Media{ID: "m1", Name: "a.mp4", DurationUs: 10 * Second, HasAudio: true}
	log := "black_start:0 black_end:2 black_duration:2\nfreeze_start: 6\nsilence_start: 3\nsilence_end: 4 |\n"
	v := takeReport(m, log)
	shots := v["shots"].([]any)
	if len(shots) != 1 || shots[0].(map[string]any)["start"] != 2.0 || v["problem"] != nil || v["black"] == nil {
		t.Fatalf("%+v", v)
	}
	if v := takeReport(m, "black_start:0 black_end:9.9"); v["problem"] != "几乎整条是黑场" {
		t.Fatalf("%+v", v)
	}
	if v := takeReport(m, "freeze_start: 0.4"); v["problem"] != "几乎整条画面不动" {
		t.Fatalf("%+v", v)
	}
}
