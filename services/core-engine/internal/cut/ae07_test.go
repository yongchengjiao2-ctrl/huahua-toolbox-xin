package cut

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/speech"
)

func words(from int64, list ...string) (out []speech.Word) {
	for i, t := range list {
		at := from + int64(i)*300_000
		out = append(out, speech.Word{S: at, E: at + 300_000, T: t})
	}
	return
}

// 裁剪、变速、倒放、分离原声以后，字幕仍然落在真正说话的时刻，裁掉的词不出现。
func TestTimedCaptionsFollowClips(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 20)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma", "inUs": 2 * Second, "durationUs": 6 * Second})})
	if err != nil {
		t.Fatal(err)
	}
	c := p.MainTrack().Clips[0]
	w := words(3*Second, "我", "们", "走", "吧。") // 素材 3.0–4.2 秒
	segs := []timedSeg{{cutjob.Segment{MediaID: "ma", Start: 3 * Second, End: 4_200_000, Text: "我们走吧。"}, w}}
	check := func(name, text string, a, b int64) {
		t.Helper()
		got := timedCues(p, segs, p.DurationUs())
		if len(got) != 1 || got[0].Text != text || max(got[0].StartUs-a, a-got[0].StartUs) > 2000 || max(got[0].StartUs+got[0].DurationUs-b, b-got[0].StartUs-got[0].DurationUs) > 2000 {
			t.Fatalf("%s：%+v，应为 %s %d–%d", name, got, text, a, b)
		}
	}
	check("裁剪", "我们走吧。", Second, 2_200_000)
	c.Speed, c.DurationUs = 2, 3*Second
	check("变速", "我们走吧。", Second/2, 1_100_000)
	c.Reversed = true // 倒放：素材 2–8 秒倒着放
	check("倒放", "我们走吧。", 1_900_000, 2_500_000)
	c.Reversed, c.Speed, c.InUs, c.DurationUs = false, 1, 3_600_000, 4*Second
	check("裁掉前两个字", "走吧。", 0, 600_000)

	c.InUs, c.DurationUs = 2*Second, 6*Second
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("detach_audio", map[string]any{"clipId": c.ID})})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(p.Tracks); n < 2 {
		t.Fatal("没有分离出来")
	}
	check("分离原声", "我们走吧。", Second, 2_200_000)
	only := onlyClips(p, map[string]bool{c.ID: true})
	if got := timedCues(only, segs, p.DurationUs()); len(got) != 1 || got[0].LinkedTo != c.ID {
		t.Fatalf("画面片段读不到自己的台词 %+v", got)
	}
}

// 有剧本时字幕用剧本的字；念错的写实际说的，并说明哪里不同。
func TestHeardAgainstScript(t *testing.T) {
	p := &Project{Script: "第一场\nMAYA: Three years. I'm finally free again.\nLEO: 你要是现在走，就再也别回来。"}
	segs := []SpeechSeg{
		{StartUs: Second, EndUs: 3 * Second, Text: "Three years, I'm finally, sorry again."},
		{StartUs: 5 * Second, EndUs: 7 * Second, Text: "你要是现在走就再也别回来"},
	}
	lines, matched := heardOf(p, segs)
	if len(matched) != 2 || !strings.Contains(matched[0].Text(), "sorry") || strings.Contains(matched[0].Text(), "free") || !strings.Contains(matched[0].Issue(), "free") || matched[1].Issue() != "" {
		t.Fatalf("%+v", matched)
	}
	if last := lines[len(lines)-1]; last.S != 5*Second || last.E != 7*Second || last.Text() != "你要是现在走，就再也别回来。" {
		t.Fatalf("%+v", last)
	}
	p.Script = "完全无关的另一份剧本，讲的是海边日落。"
	if _, matched = heardOf(p, segs); matched != nil {
		t.Fatal("对不上的剧本不该拿来用")
	}
}

// 图片太多被拒时逐级拼图、缩小，每一格是什么都写在说明里。
func TestSqueezePictures(t *testing.T) {
	pic := func(w, h int) cutjob.AgentImage {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{200, 40, 40, 255}), image.Point{}, draw.Src)
		var b bytes.Buffer
		_ = jpeg.Encode(&b, img, nil)
		return cutjob.AgentImage{MIME: "image/jpeg", Data: b.Bytes()}
	}
	build := func() cutjob.AgentRequest {
		req := cutjob.AgentRequest{Overview: &cutjob.AgentResult{Text: "概览", Images: []cutjob.AgentImage{pic(1440, 800)}}}
		for range 7 {
			req.Rounds = append(req.Rounds, cutjob.AgentRound{Results: []cutjob.AgentResult{{Text: "画面", Images: []cutjob.AgentImage{pic(640, 360)}}, {Text: "文字"}}})
		}
		return req
	}
	req := build()
	squeezePictures(&req, 0)
	if req.Images() != 8 {
		t.Fatal(req.Images())
	}
	size := 1 << 30
	for level := 1; level < len(pictureSteps); level++ {
		req = build()
		squeezePictures(&req, level)
		if n := req.Images(); n == 0 || n > pictureSteps[level].sheets {
			t.Fatal(level, n)
		}
		last := req.Rounds[6].Results[0]
		cfg, format, err := image.DecodeConfig(bytes.NewReader(last.Images[0].Data))
		if err != nil || format != "jpeg" || max(cfg.Width, cfg.Height) > pictureSteps[level].edge {
			t.Fatal(level, cfg, format, err)
		}
		if !strings.Contains(req.Overview.Text, "标着 1 ") || !strings.Contains(last.Text, "拼图") || req.Rounds[0].Results[1].Text != "文字" {
			t.Fatal(req.Overview.Text, last.Text)
		}
		total := 0
		for _, r := range req.Rounds {
			for _, v := range r.Results {
				for _, img := range v.Images {
					total += len(img.Data)
				}
			}
		}
		if total >= size {
			t.Fatal("没有变小", level, total, size)
		}
		size = total
	}
	if got := noted(`{"ok":true}`, "在第 1 格"); got != `{"ok":true,"pictureNote":"在第 1 格"}` || noted("{}", "x") != `{"pictureNote":"x"}` {
		t.Fatal(got)
	}
	s := &agentSession{}
	n := 0
	for s.squeeze() {
		n++
	}
	if n != len(pictureSteps)-1 {
		t.Fatal(n)
	}
}

// 粗剪规划带上本机听到的台词，配音仍然只念剧本。
func TestRoughCutGetsTranscript(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 20, 20)
	e.updateAnalysis(p.ID, "ma", func(a *MediaAnalysis) {
		a.Speech = []SpeechSeg{{StartUs: Second, EndUs: 2 * Second, Text: "大家好"}}
		a.mark("speech")
	})
	p, _ = e.GetProject(p.ID)
	heard := e.transcriptFor(p, 30000)
	if !strings.Contains(heard, "ma") || !strings.Contains(heard, "1.00-2.00 大家好") {
		t.Fatal(heard)
	}
	if left := e.unheard(p); len(left) != 1 || left[0].ID != "mb" {
		t.Fatalf("%+v", left)
	}
	raw, _ := json.Marshal(map[string]string{"已保存剧本": "剧本正文", "本轮粗剪建议": "快一点", "素材里说的话（素材内秒数，只是素材）": heard})
	if got := cutjob.RoughScript(string(raw)); got != "剧本正文" {
		t.Fatal(got)
	}
}
