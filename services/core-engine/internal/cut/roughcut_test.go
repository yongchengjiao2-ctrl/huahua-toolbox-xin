package cut

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShotsFromCuts(t *testing.T) {
	// 0.3 秒的碎镜头并掉；20 秒的长镜头切成 3 段
	shots := shotsFromCuts([]int64{2 * Second, 2*Second + 300_000, 6 * Second}, 26*Second)
	want := [][2]int64{{0, 2 * Second}, {2 * Second, 6 * Second}, {6 * Second, 6*Second + 20*Second/3}, {6*Second + 20*Second/3, 6*Second + 40*Second/3}, {6*Second + 40*Second/3, 26 * Second}}
	if len(shots) != len(want) {
		t.Fatalf("镜头数 %d: %+v", len(shots), shots)
	}
	for i, w := range want {
		if shots[i].InUs != w[0] || shots[i].OutUs != w[1] {
			t.Fatalf("第 %d 个镜头 %+v，应为 %v", i, shots[i], w)
		}
	}
}

func TestBeatGridClickTrack(t *testing.T) {
	const rate = 11025
	for _, bpm := range []float64{90, 120, 150} {
		pcm := make([]float64, rate*12)
		period := 60 / bpm
		for k := 0; float64(k)*period < 12; k++ {
			at := int((0.25 + float64(k)*period) * rate)
			for i := 0; i < 400 && at+i < len(pcm); i++ {
				pcm[at+i] = 0.8 * math.Exp(-float64(i)/80) * math.Sin(float64(i)*0.9)
			}
		}
		var raw bytes.Buffer
		for _, v := range pcm {
			_ = binary.Write(&raw, binary.LittleEndian, int16(v*32768))
		}
		energy, err := beatEnergy(&raw)
		if err != nil {
			t.Fatal(err)
		}
		beats, got := beatGrid(energy, rate)
		if math.Abs(got-bpm) > bpm*0.03 {
			t.Fatalf("%v BPM 测成 %v", bpm, got)
		}
		// 节拍落在点击上（±30ms）
		for _, b := range beats[:4] {
			off := math.Mod(float64(b)/1e6-0.25+period/2, period) - period/2
			if math.Abs(off) > 0.03 {
				t.Fatalf("%v BPM 节拍 %v 偏了 %.3fs", bpm, b, off)
			}
		}
	}
}

func TestSplitScriptAndCaptions(t *testing.T) {
	rows := SplitScript("今天带你逛遍老城区【街景全景】\n\n先来这家开了三十年的面馆【店门口特写】\n" +
		"一碗面只要十二块，汤是熬了一整夜的骨头汤。老板说每天凌晨三点就起来备料，三十年没变过。客人从小吃到大，现在带着孩子来吃。")
	if len(rows) < 4 || rows[0].Text != "今天带你逛遍老城区" || rows[0].Visual != "街景全景" || rows[1].Visual != "店门口特写" {
		t.Fatalf("分段: %+v %+v", rows[0], rows[1])
	}
	for _, r := range rows[2:] {
		if n := len([]rune(r.Text)); n > 40 || n == 0 {
			t.Fatalf("长句没拆开: %q", r.Text)
		}
		if r.DurUs < 1500*1000 || r.DurUs > 8*Second {
			t.Fatalf("时长 %v", r.DurUs)
		}
	}
	cues := captionChunks("一碗面只要十二块，汤是熬了一整夜的骨头汤", 10*Second, 4*Second)
	if len(cues) != 2 || cues[0].StartUs != 10*Second || cues[1].StartUs+cues[1].DurationUs != 14*Second || cues[0].Text != "一碗面只要十二块" {
		t.Fatalf("字幕: %+v", cues)
	}
	if r := lcsRatio(normText("先来这家开了三十年的面馆"), normText("先来这家开了30年的面馆，")); r < 0.8 {
		t.Fatalf("口误容忍度太低 %v", r)
	}
	if r := lcsRatio(normText("先来这家开了三十年的面馆"), normText("今天天气真不错我们出发吧")); r > 0.3 {
		t.Fatalf("不相干的句子 %v", r)
	}
}

// 本机分析（真 ffmpeg）：三段纯色视频切出 3 个镜头；点击音轨测出 120 BPM；暂停 / 继续。
func TestAnalysisLocal(t *testing.T) {
	e := openTestEngine(t)
	dir := t.TempDir()
	vid := filepath.Join(dir, "三段.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "color=c=red:s=160x284:r=25:d=2", "-f", "lavfi", "-i", "color=c=green:s=160x284:r=25:d=2",
		"-f", "lavfi", "-i", "color=c=blue:s=160x284:r=25:d=2", "-filter_complex", "[0][1][2]concat=n=3:v=1:a=0", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	click := filepath.Join(dir, "鼓点.wav")
	synth(t, e, click, "-f", "lavfi", "-i", "aevalsrc='if(lt(mod(t-0.1\\,0.5)\\,0.03)\\,sin(2*PI*1000*t)*0.8\\,0)':s=22050:d=10")
	img := filepath.Join(dir, "图.png")
	synth(t, e, img, "-f", "lavfi", "-i", "color=c=yellow:s=200x200", "-frames:v", "1")
	p, _ := e.CreateProject("分析", "9:16")
	e.AutoAnalyze = true
	_, added, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, []string{vid, click, img})
	if err != nil || len(added) != 3 {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st, err := e.WaitAnalysis(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]*MediaAnalysis{}
	for _, m := range st.Media {
		by[m.MediaID] = m
	}
	v := by[added[0].ID]
	if v.Status != "done" || len(v.Shots) != 3 || absI(v.Shots[1].InUs-2*Second) > 100_000 || absI(v.Shots[2].InUs-4*Second) > 100_000 {
		t.Fatalf("镜头: %+v", v)
	}
	if v.has("speech") || v.has("vision") || st.Cost != 0 {
		t.Fatalf("本机分析不应做云端步骤: %+v", v)
	}
	a := by[added[1].ID]
	if a.Status != "done" || math.Abs(a.BPM-120) > 3 || len(a.Beats) < 15 {
		t.Fatalf("节拍: bpm=%v beats=%d %+v", a.BPM, len(a.Beats), a.Error)
	}
	if im := by[added[2].ID]; im.Status != "done" || len(im.Shots) != 1 {
		t.Fatalf("图片: %+v", im)
	}

	// 持久化：新引擎读回来
	e2, err := openEngineAt(e.DataDir, "test")
	if err != nil {
		t.Fatal(err)
	}
	st2, _ := e2.Analysis(p.ID)
	if len(st2.Media) != 3 || len(st2.Media[0].Shots) != 3 {
		t.Fatalf("没存盘: %+v", st2.Media[0])
	}

	// 暂停 / 继续：重新排队后立刻暂停，状态变 paused；继续后跑完，已完成的步骤不重做
	e.updateAnalysis(p.ID, added[0].ID, func(m *MediaAnalysis) { m.Done = nil })
	if _, err := e.StartAnalysis(p.ID, []string{added[0].ID}, false); err != nil {
		t.Fatal(err)
	}
	st, _ = e.PauseAnalysis(p.ID)
	if !st.Paused {
		t.Fatalf("没暂停: %+v", st)
	}
	_, _ = e.WaitAnalysis(ctx, p.ID)
	st, _ = e.Analysis(p.ID)
	if st.Media[0].Status != "paused" && st.Media[0].Status != "done" {
		t.Fatalf("暂停后状态 %s", st.Media[0].Status)
	}
	if _, err := e.ResumeAnalysis(p.ID); err != nil {
		t.Fatal(err)
	}
	st, _ = e.WaitAnalysis(ctx, p.ID)
	if st.Media[0].Status != "done" || len(st.Media[0].Shots) != 3 || st.Paused {
		t.Fatalf("继续后: %+v", st.Media[0])
	}
	if _, err := e.StartAnalysis(p.ID, nil, true); err != ErrNeedLogin {
		t.Fatalf("未登录做云端分析应提示登录: %v", err)
	}
}

func waitPlanDone(t *testing.T, e *Engine, id string) *EditPlan {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		pl, _ := e.GetPlan(id)
		if pl.Status == "done" || pl.Status == "failed" {
			if pl.Status != "done" {
				for _, s := range pl.Steps {
					if s.Error != "" {
						t.Logf("步骤 %s: %s", s.Label, s.Error)
					}
				}
				t.Fatalf("计划失败: %s", pl.Error)
			}
			return pl
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("计划超时")
	return nil
}

// 本机规则（不登录）：口播段按台词对齐人声，空镜按画面描述关键词匹配，生成粗剪后时间线顺序、时长、字幕都对。
func TestStoryboardLocalMatchAndGenerate(t *testing.T) {
	e := testEngine(t)
	e.Settings.Pace = 50
	p, _ := e.CreateProject("老城区", "9:16")
	ms := []*Media{
		{ID: "talk", Name: "口播.mp4", Path: "/x/talk.mp4", Kind: "video", DurationUs: 20 * Second, HasAudio: true},
		{ID: "street", Name: "IMG_001.mp4", Path: "/x/a.mp4", Kind: "video", DurationUs: 12 * Second},
		{ID: "soup", Name: "汤锅.jpg", Path: "/x/soup.jpg", Kind: "image"},
	}
	if _, err := e.AddMedia(p.ID, Actor{Kind: "ui"}, ms); err != nil {
		t.Fatal(err)
	}
	e.updateAnalysis(p.ID, "talk", func(a *MediaAnalysis) {
		a.Shots = []Shot{{0, 20 * Second, "主播对镜头讲话", []string{"主播"}}}
		a.Speech = []SpeechSeg{{StartUs: 1 * Second, EndUs: 3 * Second, Text: "大家好，"}, {StartUs: 3 * Second, EndUs: 5500 * 1000, Text: "我是花花。"}, {StartUs: 9 * Second, EndUs: 12 * Second, Text: "这家面馆开了30年。"}}
		a.mark("shots")
		a.mark("speech")
	})
	e.updateAnalysis(p.ID, "street", func(a *MediaAnalysis) {
		a.Shots = []Shot{{0, 4 * Second, "老城区街道全景，行人走过", []string{"街道", "全景"}}, {4 * Second, 12 * Second, "面馆门口，招牌特写", []string{"面馆", "招牌"}}}
		a.mark("shots")
	})
	script := "大家好我是花花\n今天带你逛遍老城区【街道全景】\n先来这家面馆【招牌特写】\n这家面馆开了三十年\n汤是熬了一整夜的骨头汤【汤锅】"
	sb, err := e.BuildStoryboard(context.Background(), p.ID, BuildOptions{Script: script, Template: "vlog"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sb.Rows) != 5 {
		t.Fatalf("段落 %d", len(sb.Rows))
	}
	r := sb.Rows
	if r[0].Kind != "talk" || r[0].Pick.MediaID != "talk" || r[0].Pick.InUs != 850_000 || r[0].Pick.OutUs != 5700*1000 {
		t.Fatalf("口播段 1: %+v %+v", r[0], r[0].Pick)
	}
	if r[3].Kind != "talk" || r[3].Pick.InUs != 8850*1000 {
		t.Fatalf("口播段 4（三十年 vs 30年）: %+v %+v", r[3], r[3].Pick)
	}
	if r[1].Kind != "broll" || r[1].Pick.MediaID != "street" || r[1].Pick.OutUs > 4*Second {
		t.Fatalf("街道: %+v", r[1].Pick)
	}
	if r[2].Pick.MediaID != "street" || r[2].Pick.InUs < 4*Second {
		t.Fatalf("面馆: %+v", r[2].Pick)
	}
	if r[4].Pick.MediaID != "soup" {
		t.Fatalf("汤锅按文件名匹配: %+v", r[4].Pick)
	}
	if len(r[1].Alts) == 0 {
		t.Fatal("没有备选镜头")
	}
	for i, row := range r {
		if row.Kind != "broll" {
			continue
		}
		seen := map[string]bool{fmt.Sprint(row.Pick.MediaID, row.Pick.InUs): true}
		for _, a := range row.Alts {
			k := fmt.Sprint(a.MediaID, a.InUs)
			if seen[k] {
				t.Fatalf("第 %d 段备选重复: %+v / %+v", i, row.Pick, row.Alts)
			}
			seen[k] = true
		}
	}
	if p2, _ := e.GetProject(p.ID); p2.Script != script || p2.Template != "vlog" {
		t.Fatal("剧本没写回草稿")
	}

	// 手动换镜头并锁定，重新匹配保留
	r[1].Pick = &SBPick{MediaID: "soup", InUs: 0, OutUs: 2 * Second, Why: "手动"}
	r[1].Locked = true
	sb, err = e.SaveStoryboard(p.ID, sb)
	if err != nil {
		t.Fatal(err)
	}
	sb, err = e.RematchStoryboard(context.Background(), p.ID, nil, false)
	if err != nil || sb.Rows[1].Pick.MediaID != "soup" || sb.Rows[1].Pick.Why != "手动" {
		t.Fatalf("锁定的行被改了: %+v %v", sb.Rows[1].Pick, err)
	}

	plan, sb, err := e.GenerateRoughCut(context.Background(), p.ID, GenerateOptions{Cursors: 3})
	if err != nil {
		t.Fatal(err)
	}
	if sb.Voice || sb.Cost != 0 || strings.Contains(strings.Join(sb.Notes, "；"), "未登录") {
		t.Fatalf("本机粗剪不得开启云端旁白或要求登录: %+v", sb)
	}
	waitPlanDone(t, e, plan.ID)
	pr, _ := e.GetProject(p.ID)
	main := pr.MainTrack()
	if len(main.Clips) != 5 {
		t.Fatalf("主轨片段 %d", len(main.Clips))
	}
	at := int64(0)
	for i, c := range main.Clips {
		row := sb.Rows[i]
		if c.MediaID != row.Pick.MediaID || c.StartUs != at || c.DurationUs != row.DurUs {
			t.Fatalf("第 %d 段: clip %s@%d+%d，分镜 %s %d", i, c.MediaID, c.StartUs, c.DurationUs, row.Pick.MediaID, row.DurUs)
		}
		if c.Kind == "video" && c.InUs != row.Pick.InUs {
			t.Fatalf("第 %d 段入点 %d != %d", i, c.InUs, row.Pick.InUs)
		}
		at += c.DurationUs
	}
	var caps []*Clip
	for _, tr := range pr.Tracks {
		if tr.Kind == TrackText {
			caps = append(caps, tr.Clips...)
		}
	}
	if len(caps) < 5 || caps[0].StartUs != 0 {
		t.Fatalf("字幕 %d", len(caps))
	}
	// 整组一次撤销
	if _, _, err := e.Undo(p.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	if pr, _ := e.GetProject(p.ID); len(pr.MainTrack().Clips) != 0 {
		t.Fatal("粗剪没能一次撤销")
	}
	if sb, _ := e.GetStoryboard(p.ID); sb.Status != "done" || sb.PlanID != plan.ID {
		t.Fatalf("分镜状态 %s", sb.Status)
	}
}

// 云端：分析（人声按分钟、画面按张扣积分）→ AI 分段 + 匹配 → 空镜配音 → 粗剪。
func TestRoughCutCloud(t *testing.T) {
	ce := newCloudEnv(t)
	e := ce.e
	e.Settings.Pace = 50
	dir := t.TempDir()
	vid := filepath.Join(dir, "街拍.mp4")
	synth(t, e, vid, "-f", "lavfi", "-i", "color=c=red:s=160x284:r=25:d=3", "-f", "lavfi", "-i", "color=c=green:s=160x284:r=25:d=3",
		"-f", "lavfi", "-i", "color=c=blue:s=160x284:r=25:d=3", "-f", "lavfi", "-i", "sine=f=300:d=9",
		"-filter_complex", "[0][1][2]concat=n=3:v=1:a=0[v]", "-map", "[v]", "-map", "3:a", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-shortest")
	if _, _, _, err := e.ImportPaths(context.Background(), ce.p.ID, Actor{Kind: "ui"}, []string{vid}); err != nil {
		t.Fatal(err)
	}
	est, err := e.EstimateAnalysis(ce.p.ID, nil)
	if err != nil || est.Vision == nil || est.ASR == nil || est.Shots < 2 || est.Cost <= 0 {
		t.Fatalf("预估: %+v %v", est, err)
	}
	start := ce.balance()
	if _, err := e.StartAnalysis(ce.p.ID, nil, true); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	an, err := e.WaitAnalysis(ctx, ce.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := an.Media[0]
	if m.Status != "done" || len(m.Shots) != 3 || m.Shots[0].Desc == "" || len(m.Speech) != 2 {
		t.Fatalf("云端分析: %+v", m)
	}
	// 3 张 × 0.05 + 1 分钟 × 0.3
	if spent := start - ce.balance(); math.Abs(spent-0.45) > 1e-6 || math.Abs(an.Cost-0.45) > 1e-6 {
		t.Fatalf("应扣 0.45，实扣 %v（记录 %v）", spent, an.Cost)
	}
	// 再分析一次不重复扣费
	_, _ = e.StartAnalysis(ce.p.ID, nil, true)
	_, _ = e.WaitAnalysis(ctx, ce.p.ID)
	if spent := start - ce.balance(); math.Abs(spent-0.45) > 1e-6 {
		t.Fatalf("重复分析又扣了费: %v", spent)
	}

	sb, err := e.BuildStoryboard(ctx, ce.p.ID, BuildOptions{Script: "随便写的剧本，交给 AI 分段", Template: "vlog", UseAI: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(sb.Rows) != 3 || sb.Rows[1].Visual != "面馆门口招牌" || sb.Notes != nil {
		t.Fatalf("AI 分段: %+v %v", sb.Rows, sb.Notes)
	}
	for i, r := range sb.Rows {
		if r.Pick == nil || r.Pick.InUs < m.Shots[i].InUs || r.Pick.InUs >= m.Shots[i].OutUs || r.Pick.Why != "画面匹配" {
			t.Fatalf("第 %d 段 AI 匹配: %+v", i, r.Pick)
		}
	}
	// A cloud job must explicitly opt into narration.
	sb.Voice = true
	if _, err = e.SaveStoryboard(ce.p.ID, sb); err != nil {
		t.Fatal(err)
	}
	plan, sb, err := e.GenerateRoughCut(ctx, ce.p.ID, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	pr, _ := e.GetProject(ce.p.ID)
	var voice []*Clip
	for _, tr := range pr.Tracks {
		if tr.Name == "AI 配音" {
			voice = tr.Clips
		}
	}
	if len(voice) != 3 {
		t.Fatalf("配音片段 %d", len(voice))
	}
	main := pr.MainTrack().Clips
	for i, c := range main {
		if c.DurationUs != 3300*1000 || c.Volume != 0 {
			t.Fatalf("第 %d 段应按 3 秒配音 + 0.3 秒，且原声静音: %d vol=%v", i, c.DurationUs, c.Volume)
		}
		if absI(voice[i].StartUs-(c.StartUs+100_000)) > 1 {
			t.Fatalf("配音没对齐镜头 %d", i)
		}
	}
	// 再生成一次：台词没变，复用配音不再扣费
	before := ce.balance()
	plan, _, err = e.GenerateRoughCut(ctx, ce.p.ID, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	if ce.balance() != before {
		t.Fatalf("台词没变也重新配音了")
	}
}
