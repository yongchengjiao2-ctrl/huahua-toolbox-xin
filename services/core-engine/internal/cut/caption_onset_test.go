package cut

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"huahua-toolbox/core-engine/internal/speech"
)

// 用真模型和已知开口时刻的真人声量字幕偏差。需要 HUAHUA_SPEECH_REAL（装好本机识别的数据目录）
// 和 HH_ONSET（docs/agent-edit/reports/ae17-scripts/onset-media.py 的输出目录）。
func TestCaptionOnsetReal(t *testing.T) {
	real, dir := os.Getenv("HUAHUA_SPEECH_REAL"), os.Getenv("HH_ONSET")
	if real == "" || dir == "" {
		t.Skip("设置 HUAHUA_SPEECH_REAL 和 HH_ONSET 后运行")
	}
	var truth []float64
	b, err := os.ReadFile(filepath.Join(dir, "truth.json"))
	if err != nil || json.Unmarshal(b, &truth) != nil {
		t.Fatal(err)
	}
	e := testEngine(t)
	got, err := speech.New(filepath.Join(real, "speech")).Recognize(context.Background(), speech.Input{FFmpeg: e.FFmpeg.FFmpegPath, Path: filepath.Join(dir, "onset.mp4")})
	if err != nil {
		t.Fatal(err)
	}
	delay := int64(0) // HH_LATE：人为再晚多少毫秒，模拟别的识别工具给的时间
	if v, err := strconv.Atoi(os.Getenv("HH_LATE")); err == nil {
		delay = int64(v) * 1000
	}
	var cues []CaptionCue
	for _, l := range got.Lines {
		l.S += delay
		cues = append(cues, CaptionCue{StartUs: l.S, DurationUs: l.E - l.S, Text: l.Text()})
	}
	p, _ := e.CreateProject("量", "16:9")
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, []*Media{{ID: "m", Name: "a", Path: filepath.Join(dir, "onset.mp4"), Kind: "video", DurationUs: 90 * Second, HasAudio: true}}); err != nil {
		t.Fatal(err)
	}
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "m"}), op("set_captions", map[string]any{"cues": cues})})
	if err != nil {
		t.Fatal(err)
	}
	stat := func(name string, at func(int) float64) {
		var d []float64
		sum, worst := 0.0, -1.0
		for _, want := range truth {
			best := math.Inf(1)
			for i := range cues {
				if v := at(i) - want; math.Abs(v) < math.Abs(best) {
					best = v
				}
			}
			if math.Abs(best) < 0.6 {
				d, sum, worst = append(d, best), sum+best, math.Max(worst, best)
			}
		}
		late := 0
		for _, v := range d {
			if v > 0.001 {
				late++
			}
		}
		t.Logf("%s：%d 句，平均 %+.0f 毫秒，最晚 %+.0f 毫秒，晚于开口的 %d 句  %.3f", name, len(d), sum/float64(len(d))*1000, worst*1000, late, d)
	}
	stat("识别结果", func(i int) float64 { return float64(cues[i].StartUs) / 1e6 })
	at := func(i int) float64 { _, _, c := p.FindClip(res[1].ClipIDs[i]); return float64(c.StartUs) / 1e6 }
	stat("写进时间线", at)
	after := func(i int) float64 { return float64(frameOf(int64(at(i)*1e6), p.FPS)) / float64(p.FPS) }
	stat("成片第一帧", after)
	for i := range cues {
		if on, ok := onsetNear(p, leaves(p), cues[i].StartUs); ok && after(i) > float64(on)/1e6 {
			t.Errorf("第 %d 条仍晚于开口", i+1)
		}
	}
}

// 用造出来的波形：晚了的提前，早的、连续说话中间的不动；重写一遍不会越提越早。
func TestCaptionsNotLate(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 20)
	wave := make([]float32, 20*voicePeakRate)
	for i := range wave {
		if at := float64(i) / voicePeakRate; at >= 1 && at < 3 || at >= 4 && at < 7 || at >= 9 && at < 9.01 {
			wave[i] = .4
		}
	}
	m := e.projects[p.ID].Media[0]
	m.Stamp = "onset-test"
	heardPeaks.Store(peakID(m), wave)
	ms := func(v int64) int64 { return v * 1000 }
	cues := []CaptionCue{{StartUs: ms(1200), DurationUs: ms(2850), Text: "晚了"}, {StartUs: ms(4100), DurationUs: ms(1000), Text: "也晚"}, {StartUs: ms(5130), DurationUs: ms(1000), Text: "连着说"}, {StartUs: ms(8900), DurationUs: ms(500), Text: "只有一声响"}}
	starts := func(args map[string]any) (out []int64) {
		t.Helper()
		q, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_captions", args)})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range res[0].ClipIDs {
			_, _, c := q.FindClip(id)
			out = append(out, c.StartUs/1000)
			if c.EndUs() > 0 && len(out) == 1 && args["exact"] == nil && c.EndUs() != ms(3920) {
				t.Error("前一条应让出位置", c.EndUs())
			}
		}
		return
	}
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})}); err != nil {
		t.Fatal(err)
	}
	want := []int64{920, 3920, 5130, 8900}
	if got := starts(map[string]any{"cues": cues, "replace": true}); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	again := slices.Clone(cues)
	for i := range again {
		again[i].StartUs = ms(want[i])
	}
	again[0].DurationUs = ms(3000)
	if got := starts(map[string]any{"cues": again, "replace": true}); !slices.Equal(got, want) {
		t.Fatal("重写后又变了", got)
	}
	if got := starts(map[string]any{"cues": cues, "replace": true, "exact": true}); got[0] != 1200 {
		t.Fatal("exact 应照给的时间写", got)
	}
}

func TestShiftCaptions(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 20)
	p, res, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_captions", map[string]any{"cues": []CaptionCue{{StartUs: Second / 10, DurationUs: Second, Text: "一"}, {StartUs: 2 * Second, DurationUs: Second, Text: "二"}, {StartUs: 3 * Second, DurationUs: Second, Text: "三"}}})})
	if err != nil {
		t.Fatal(err)
	}
	ids, track := res[0].ClipIDs, res[0].TrackID
	at := func(p *Project) (out []int64) {
		for _, c := range p.FindTrack(track).Clips {
			out = append(out, c.StartUs/1000, c.DurationUs/1000)
		}
		return
	}
	do := func(args map[string]any) []int64 {
		t.Helper()
		p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("shift_captions", args)})
		if err != nil {
			t.Fatal(err)
		}
		return at(p)
	}
	if got := do(map[string]any{"trackId": track, "deltaUs": -500_000}); !slices.Equal(got, []int64{0, 1000, 1900, 1000, 2900, 1000}) {
		t.Fatal("到开头就停，间隔不变", got)
	}
	if got := do(map[string]any{"clipIds": ids[2:], "deltaUs": -200_000}); !slices.Equal(got, []int64{0, 1000, 1900, 800, 2700, 1000}) {
		t.Fatal(got)
	}
	if _, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("shift_captions", map[string]any{"clipIds": ids[2:], "deltaUs": -750_000})}); err == nil {
		t.Fatal("会叠在一起时应当报错")
	}
}
