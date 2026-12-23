package cut

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func captionsOf(p *Project, track string) []*Clip {
	for i := len(p.Tracks) - 1; i >= 0; i-- {
		if p.Tracks[i].Name == track {
			return p.Tracks[i].Clips
		}
	}
	return nil
}

func applyResult(t *testing.T, e *Engine, p *Project, r cutjob.Result) (*Project, error) {
	t.Helper()
	err := e.commitPublished(cutjob.Output{Task: newID("task"), Project: p.ID, Rev: p.Rev, Result: r})
	now, _ := e.GetProject(p.ID)
	return now, err
}

func TestASRSentenceCaptions(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 20)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"})})
	if err != nil {
		t.Fatal(err)
	}
	type cue struct {
		a, b float64
		text string
	}
	check := func(got []*Clip, want ...cue) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%d 条，应为 %d 条", len(got), len(want))
		}
		for i, w := range want {
			c := got[i]
			if a, b := float64(c.StartUs)/1e6, float64(c.EndUs())/1e6; c.Text != w.text || a < w.a-.002 || a > w.a+.002 || b < w.b-.002 || b > w.b+.002 {
				t.Errorf("第 %d 条 %.3f–%.3f %s，应为 %+v", i+1, a, b, c.Text, w)
			}
		}
	}
	// 云端现有的带时间格式（秒），时间线时间；一段里有两句就拆成两条
	text := `{"transcript":"三年了。我回来了！你好","segmentsSeconds":[{"start":1,"end":3,"text":"三年了。我回来了！"},{"start":5,"end":6.5,"text":"你好"}]}`
	now, err := applyResult(t, e, p, cutjob.Result{Feature: "cut.asr", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	check(captionsOf(now, "字幕"), cue{1, 1.889, "三年了。"}, cue{1.889, 3, "我回来了！"}, cue{5, 6.5, "你好"})
	if h := e.HistoryInfo(p.ID); h["undoLabel"] != "识别字幕" {
		t.Fatal(h)
	}
	// 再识别一次：不覆盖用户可能改过的字幕，另放一条轨道
	twice, err := applyResult(t, e, now, cutjob.Result{Feature: "cut.asr", Segments: []cutjob.Segment{{Start: Second, End: 2 * Second, Text: "新"}}})
	if err != nil || len(captionsOf(twice, "字幕")) != 1 || len(twice.Tracks) != len(now.Tracks)+1 {
		t.Fatal("应另建字幕轨", err)
	}

	// 素材时间：裁剪、2 倍速、重复使用、倒放都要换算
	q := withMedia(t, e, 20)
	q, res, err := e.Do(q.ID, Actor{Kind: "ui"}, "", []Op{
		op("add_clip", map[string]any{"mediaId": "ma", "inUs": 4 * Second, "durationUs": 6 * Second}),  // 素材 4–10 → 0–6
		op("add_clip", map[string]any{"mediaId": "ma", "inUs": 2 * Second, "durationUs": 10 * Second}), // 素材 2–12，2 倍速 → 6–11
		op("add_clip", map[string]any{"mediaId": "ma", "inUs": 5 * Second, "durationUs": 4 * Second}),  // 素材 5–9，倒放 → 11–15
	})
	if err != nil {
		t.Fatal(err)
	}
	q, _, err = e.Do(q.ID, Actor{Kind: "ui"}, "", []Op{
		op("set_clip", map[string]any{"clipId": res[1].ClipIDs[0], "patch": map[string]any{"speed": 2}}),
		op("set_clip", map[string]any{"clipId": res[2].ClipIDs[0], "patch": map[string]any{"reversed": true}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	q, err = applyResult(t, e, q, cutjob.Result{Feature: "cut.asr", Text: "x", Segments: []cutjob.Segment{
		{MediaID: "ma", Start: 6 * Second, End: 8 * Second, Text: "台词"},
		{MediaID: "ma", Start: 11 * Second, End: 12 * Second, Text: "后面"}, // 只有第二次用到
		{MediaID: "ma", Start: 0, End: 2 * Second, Text: "裁掉了"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	check(captionsOf(q, "字幕"), cue{2, 4, "台词"}, cue{8, 9, "台词"}, cue{10.5, 11, "后面"}, cue{12, 14, "台词"})
	if captionsOf(q, "字幕")[1].LinkedTo != res[1].ClipIDs[0] {
		t.Fatal("字幕没有关联到片段")
	}

	// 云端没给时间：按句拆开，只排在有人声的区间，并说明是估算
	r := withMedia(t, e, 20)
	r, res, _ = e.Do(r.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 4 * Second}), op("add_solid", map[string]any{"durationUs": 4 * Second}), op("add_clip", map[string]any{"mediaId": "ma", "durationUs": 4 * Second})})
	r, err = applyResult(t, e, r, cutjob.Result{Feature: "cut.asr", Text: "一二三四。五六七八。九十甲乙。丙丁戊己。"})
	if err != nil {
		t.Fatal(err)
	}
	check(captionsOf(r, "字幕"), cue{0, 2, "一二三四。"}, cue{2, 4, "五六七八。"}, cue{8, 10, "九十甲乙。"}, cue{10, 12, "丙丁戊己。"})
	if h := e.HistoryInfo(r.ID); !strings.Contains(h["undoLabel"].(string), "估算") {
		t.Fatal(h)
	}
}

func TestCaptionSentences(t *testing.T) {
	for in, want := range map[string]string{
		"你好。再见": "你好。|再见",
		"真的？！他说：“走吧。”然后走了……":     "真的？！|他说：“走吧。”|然后走了……",
		"Price is 3.5 yuan. OK?": "Price is 3.5 yuan.|OK?",
		"第一行\n第二行":               "第一行|第二行",
		"没有标点":                   "没有标点",
	} {
		if got := strings.Join(captionSentences(in), "|"); got != want {
			t.Errorf("%q → %s", in, got)
		}
	}
}

func TestTranslateKeepsTiming(t *testing.T) {
	e := testEngine(t)
	p := withMedia(t, e, 20)
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "ma"}), op("set_project", map[string]any{"script": "剧本"}),
		op("set_captions", map[string]any{"cues": []CaptionCue{{StartUs: Second, DurationUs: Second, Text: "你好"}, {StartUs: 5 * Second, DurationUs: 2 * Second, Text: "再见\n朋友"}}})})
	if err != nil {
		t.Fatal(err)
	}
	in, err := e.publishedInput(context.Background(), p, []string{"cut.translate"})
	if err != nil || in.Script != "1. 你好\n2. 再见 朋友\n" {
		t.Fatalf("送去翻译的应是字幕 %q %v", in.Script, err)
	}
	for _, out := range []string{"1. Hello\n2. Goodbye, friend", "Hello\n\nGoodbye, friend\n", "2. Goodbye, friend\n1. Hello"} {
		now, err := applyResult(t, e, p, cutjob.Result{Feature: "cut.translate", Text: out})
		if err != nil {
			t.Fatal(err)
		}
		src, dst := captionsOf(now, "字幕"), captionsOf(now, "译文字幕")
		if len(src) != 2 || len(dst) != 2 || dst[0].Text != "Hello" || dst[1].Text != "Goodbye, friend" {
			t.Fatal(out, len(src), len(dst))
		}
		for i := range src {
			if src[i].StartUs != dst[i].StartUs || src[i].DurationUs != dst[i].DurationUs {
				t.Fatal("时间变了")
			}
		}
		p, _, _ = e.Undo(p.ID, Actor{Kind: "ui"})
	}
	rev := p.Rev
	for _, bad := range []string{"Hello", "1. Hello\n译注：略", "1. a\n2. \n"} {
		if now, err := applyResult(t, e, p, cutjob.Result{Feature: "cut.translate", Text: bad}); err == nil || now.Rev != rev {
			t.Fatalf("%q 对不上却写入了", bad)
		}
	}
}

func TestVisionNotesAndTitle(t *testing.T) {
	e := testEngine(t)
	p, _ := e.CreateProject("笔记", "16:9")
	dir := t.TempDir()
	var ms []*Media
	for _, id := range []string{"m1", "m12"} {
		path := filepath.Join(dir, id+".jpg")
		if err := os.WriteFile(path, []byte(id), 0o644); err != nil {
			t.Fatal(err)
		}
		ms = append(ms, &Media{ID: id, Name: "图" + id, Path: path, Kind: "image"})
	}
	p, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, ms)
	if err != nil {
		t.Fatal(err)
	}
	p, err = applyResult(t, e, p, cutjob.Result{Feature: "cut.vision", Text: "素材 m1：海边\n傍晚\n素材 m12：夜市"})
	if err != nil {
		t.Fatal(err)
	}
	a, b := p.FindMedia("m1"), p.FindMedia("m12")
	if !strings.Contains(a.SceneNote(), "海边") || !strings.Contains(a.SceneNote(), "傍晚") || strings.Contains(a.SceneNote(), "夜市") || !strings.Contains(b.SceneNote(), "夜市") {
		t.Fatalf("%q %q", a.SceneNote(), b.SceneNote())
	}
	for _, tr := range p.Tracks {
		if len(tr.Clips) > 0 {
			t.Fatal("画面描述写到了时间线上")
		}
	}
	// 文件换过，笔记作废
	if err := os.WriteFile(b.Path, []byte("另一张图"), 0o644); err != nil || b.SceneNote() != "" {
		t.Fatal("旧笔记仍有效", err)
	}
	p, err = applyResult(t, e, p, cutjob.Result{Feature: "cut.vision", Text: `[{"mediaId":"m12","startUs":1200000,"desc":"霓虹灯"}]`})
	if err != nil || p.FindMedia("m12").SceneNote() != "图m12 霓虹灯 1.2s" {
		t.Fatalf("%q %v", p.FindMedia("m12").SceneNote(), err)
	}
	p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("note_media", map[string]any{"mediaId": "m1", "text": strings.Repeat("长", 900)})})
	if err != nil || len([]rune(p.FindMedia("m1").SceneNote())) != 800 {
		t.Fatal("笔记上限 800 字", err)
	}
	p, _, _ = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("add_clip", map[string]any{"mediaId": "m1", "durationUs": 30 * Second})})
	p, err = applyResult(t, e, p, cutjob.Result{Feature: "cut.title", Text: "归来"})
	if err != nil {
		t.Fatal(err)
	}
	if c := captionsOf(p, "文本"); len(c) != 1 || c[0].DurationUs != 3*Second || c[0].Text != "归来" {
		t.Fatal("标题应为一条 3 秒")
	}
}
