package cutjob

import "testing"

func TestMaterial(t *testing.T) {
	const s = int64(1000000)
	clip := []Clip{{ID: "c", Start: 5 * s, Duration: 25 * s}}
	for _, v := range []struct {
		name string
		in   Input
		want int64
	}{
		{"只算视频", Input{Sources: []Source{{"a", "video", 70 * s}, {"b", "image", 5 * s}, {"c", "audio", 300 * s}, {"d", "video", 10 * s}}, Clips: clip}, 80 * s},
		{"同一素材只算一次", Input{Sources: []Source{{"a", "video", 70 * s}, {"a", "video", 70 * s}}}, 70 * s},
		{"只有图片和声音，按时间线", Input{Sources: []Source{{"b", "image", 5 * s}, {"c", "audio", 300 * s}}, Clips: clip}, 30 * s},
		{"都没有，算一分钟", Input{Sources: []Source{{"c", "audio", 300 * s}}}, 60 * s},
	} {
		if got := v.in.MaterialUs(); got != v.want {
			t.Errorf("%s：%d，应为 %d", v.name, got, v.want)
		}
		// Quotes made before the rule changed still verify, invented ones never.
		if !v.in.MaterialMatches("cut.agent", v.want) || !v.in.MaterialMatches("cut.agent", v.in.AllSourcesUs()) || v.in.MaterialMatches("cut.agent", 10*s) {
			t.Error(v.name)
		}
	}
	in := Input{Sources: []Source{{"c", "audio", 300 * s}}}
	if in.QuotedMaterialUs("cut.asr", true) != 300*s || in.QuotedMaterialUs("cut.agent", false) != 300*s || in.MaterialMatches("cut.asr", 60*s) {
		t.Error("识别等其他功能仍按素材本身的时长")
	}
}
