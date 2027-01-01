package cut

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/speech"
)

// 测试素材：画面是测试图，说话的地方有声音、其余安静；识别结果直接写进素材分析，
// 和真识别走同一条缓存。这样能在没有识别模型的机器上核对选片、剪点和时间线。

type utterance struct {
	at   float64
	text string
	db   float64 // 相对正常音量
}

const sayRate = 0.2 // 每个字 0.2 秒

func (u utterance) words() (out []speech.Word) {
	t := int64(u.at * 1e6)
	for _, r := range u.text {
		if strings.ContainsRune("，。！？", r) {
			if len(out) > 0 {
				out[len(out)-1].T += string(r)
			}
			continue
		}
		if r == ' ' { // 空格当成停 1 秒
			t += Second
			continue
		}
		out = append(out, speech.Word{S: t, E: t + int64(sayRate*1e6), T: string(r)})
		t += int64(sayRate * 1e6)
	}
	return out
}

type clipSpec struct {
	name string
	dur  float64
	said []utterance
	mute bool
}

func filmMedia(t *testing.T, e *Engine, p *Project, specs ...clipSpec) *Project {
	t.Helper()
	dir := t.TempDir()
	files := make([]string, len(specs))
	done := make(chan struct{}, len(specs))
	for i, s := range specs {
		files[i] = filepath.Join(dir, s.name+".mp4")
		var on []string
		for _, u := range s.said {
			for _, w := range u.words() {
				gain := 0.3
				if u.db != 0 {
					gain *= dbGain(u.db)
				}
				on = append(on, fmt.Sprintf("%.4f*between(t,%.3f,%.3f)", gain, sec(w.S), sec(w.E)))
			}
		}
		level := "0"
		if len(on) > 0 {
			level = strings.Join(on, "+")
		}
		go func() {
			defer func() { done <- struct{}{} }()
			args := []string{"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=160x284:rate=30:duration=%.2f,hue=h=%d", s.dur, i*40)}
			if !s.mute {
				args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("aevalsrc='(%s)*sin(2*PI*440*t)':s=16000:d=%.2f", level, s.dur), "-c:a", "aac", "-shortest")
			}
			synth(t, e, files[i], append(args, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")...)
		}()
	}
	for range specs {
		<-done
	}
	p, media, _, err := e.ImportPaths(context.Background(), p.ID, Actor{Kind: "ui"}, files)
	if err != nil || len(media) != len(specs) {
		t.Fatal(len(media), err)
	}
	for i, s := range specs {
		if s.mute {
			continue
		}
		e.updateAnalysis(p.ID, media[i].ID, func(a *MediaAnalysis) {
			a.Speech = nil
			for _, u := range s.said {
				w := u.words()
				a.Speech = append(a.Speech, SpeechSeg{StartUs: w[0].S, EndUs: w[len(w)-1].E, Text: u.text, Words: w})
			}
			a.SpeechBy = e.Speech.Status().Engine
			a.mark("speech")
		})
	}
	p, _ = e.GetProject(p.ID)
	return p
}

const filmScript = "第一场 客厅 夜\n小美：你怎么现在才回来？\n第二场 厨房 夜\n阿杰：公司临时加班，我也没办法。\n第三场 门口 夜\n小美（转身）：那你今晚别进门。"

// 3 句剧本、7 条视频，导入顺序打乱，含重复、说错、空镜。好的那条：B2、A1、C1。
func sevenClips() []clipSpec {
	return []clipSpec{
		{name: "C1", dur: 5, said: []utterance{{at: 1.5, text: "那你今晚别进门。"}}},
		{name: "废片1", dur: 4, said: []utterance{{at: 1, text: "呃，重来。"}}},
		{name: "B1", dur: 8, said: []utterance{{at: 1, text: "公司临时加班，我 我也没"}, {at: 6, text: "不好意思忘词了"}}},
		{name: "A2", dur: 6, said: []utterance{{at: 1, text: "你怎么 现在才来？"}}},
		{name: "空镜_夜景", dur: 4, mute: true},
		{name: "B2", dur: 7, said: []utterance{{at: 2, text: "公司临时加班，我也没办法。"}}},
		{name: "A1", dur: 5, said: []utterance{{at: 1.2, text: "你怎么现在才回来？"}}},
	}
}

func filmProject(t *testing.T, script string, specs ...clipSpec) (*Engine, *Project) {
	t.Helper()
	e := openTestEngine(t)
	p, err := e.CreateProject("一键成片", "9:16")
	if err != nil {
		t.Fatal(err)
	}
	if script != "" {
		if p, _, err = e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{op("set_project", map[string]any{"script": script})}); err != nil {
			t.Fatal(err)
		}
	}
	return e, filmMedia(t, e, p, specs...)
}

// filmGateway 是假的工具箱服务：只管权限、价格和翻译。
func filmGateway(t *testing.T, e *Engine, status string, translate bool) *atomic.Int32 {
	t.Helper()
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, status)
			return
		}
		posts.Add(1)
		var q cutjob.DialogTurn
		if json.NewDecoder(r.Body).Decode(&q) != nil || !q.Translate || q.Script != "" || len(q.Clips) != 0 {
			t.Error("一键成片只能请求翻译")
		}
		if !translate {
			w.WriteHeader(503)
			io.WriteString(w, `{"error":"翻译服务繁忙"}`)
			return
		}
		var lines []cutjob.DialogLine
		for i, s := range q.Lines {
			lines = append(lines, cutjob.DialogLine{Index: i, EN: fmt.Sprintf("Line number %d", i+1), ZH: s})
		}
		b, _ := json.Marshal(map[string]any{"seq": 2, "type": "done", "result": map[string]any{"lines": lines}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"seq\":1,\"type\":\"start\"}\n\ndata: %s\n\n", b)
	}))
	t.Cleanup(srv.Close)
	raw, _ := json.Marshal(map[string]any{"mode": "remote", "url": srv.URL, "token": "stub-studio", "user": map[string]string{"username": "studio"}})
	if err := os.WriteFile(e.AI.toolboxSessionPath(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return &posts
}

const filmReady = `{"ready":true,"model":"fixture"}`

func filmSend(t *testing.T, e *Engine, p *Project, text string) *EditPlan {
	t.Helper()
	if _, err := e.SendDialog(p.ID, p.Rev, text, ChatContext{Translate: true}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		st, _ := e.GetChat(p.ID)
		if st == nil || st.Busy || len(st.Messages) == 0 {
			continue
		}
		msg := st.Messages[len(st.Messages)-1]
		if msg.Error != "" || msg.PlanID == "" {
			t.Fatalf("没有预览：%+v", msg)
		}
		plan, err := e.GetPlan(msg.PlanID)
		if err != nil || plan.Film == nil || plan.Status != "pending" {
			t.Fatalf("预览不对 %v %+v", err, plan)
		}
		if now, _ := e.GetProject(p.ID); !bytes.Equal(snapshot(now), snapshot(p)) {
			t.Fatal("预览改了时间线")
		}
		return plan
	}
	t.Fatal("超时")
	return nil
}

func filmApply(t *testing.T, e *Engine, plan *EditPlan) *Project {
	t.Helper()
	if err := e.approvePlan(plan.ID, 4, 5, true); err != nil {
		t.Fatal(err)
	}
	waitPlanDone(t, e, plan.ID)
	p, err := e.GetProject(plan.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// mainNames 主轨上依次是哪些素材。
func mainNames(p *Project) string {
	var out []string
	for _, c := range p.MainTrack().Clips {
		out = append(out, strings.TrimSuffix(p.FindMedia(c.MediaID).Name, ".mp4"))
	}
	return strings.Join(out, " ")
}

func wantMain(t *testing.T, p *Project, want string) {
	t.Helper()
	if got := mainNames(p); got != want {
		t.Fatalf("主轨是 %q，应为 %q", got, want)
	}
	at := int64(0)
	for _, c := range p.MainTrack().Clips {
		if d := c.StartUs - at; d > 1 || d < -1 {
			t.Fatalf("主轨有空隙或重叠：%d 处差 %d", c.StartUs, d)
		}
		at = c.EndUs()
	}
}

func stepOf(t *testing.T, plan *EditPlan, name string) filmStep {
	t.Helper()
	for _, s := range plan.Film.Steps {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("没有「%s」这一步：%+v", name, plan.Film.Steps)
	return filmStep{}
}

func countRole(p *Project, role string) (n int) {
	for _, t := range p.Tracks {
		if t.AudioRole == role {
			n += len(t.Clips)
		}
	}
	return n
}

func captionTexts(p *Project) (out []string) {
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if timedLabel(t, c) && !t.Hidden {
				out = append(out, strings.ReplaceAll(c.Text, "\n", ""))
			}
		}
	}
	return out
}

func TestFilmPicksBestTakesInScriptOrder(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	filmGateway(t, e, filmReady, true)
	plan := filmSend(t, e, p, "漫剧一键成片")
	f := plan.Film
	if f.Mode != "script" || len(f.Lines) != 3 || !strings.Contains(plan.Summary, "用了 3 句") {
		t.Fatalf("%+v %s", f, plan.Summary)
	}
	if len(f.Lines[0].Takes) < 2 || f.Lines[0].Why == "" || len(f.Unused) != 4 {
		t.Fatalf("备选、理由或没用的素材不对：%+v", f)
	}
	after := filmApply(t, e, plan)
	wantMain(t, after, "A1 B2 C1")
	for i, c := range after.MainTrack().Clips {
		w := map[string][2]float64{"A1.mp4": {1.2, 2.8}, "B2.mp4": {2, 4.2}, "C1.mp4": {1.5, 2.9}}[c.Name]
		if a, b := sec(c.InUs), sec(c.InUs+c.DurationUs); a > w[0] || a < w[0]-0.5 || b < w[1] || b > w[1]+0.6 {
			t.Errorf("第 %d 段剪点 %.2f–%.2f，台词在 %.2f–%.2f", i, a, b, w[0], w[1])
		}
		if c.Volume != 0 || c.Grade == nil {
			t.Error("原声没有分离或没有调色")
		}
	}
	if after.DurationUs() > 9*Second || countRole(after, "dialogue") != 3 || countRole(after, "music") == 0 {
		t.Errorf("时长 %.1f，原声 %d，配乐 %d", sec(after.DurationUs()), countRole(after, "dialogue"), countRole(after, "music"))
	}
	text := strings.Join(captionTexts(after), "|")
	for _, w := range []string{"你怎么现在才回来？", "公司临时加班，我也没办法。", "那你今晚别进门。", "Line number 3"} {
		if !strings.Contains(text, w) {
			t.Errorf("字幕缺 %q：%s", w, text)
		}
	}
	if err := e.UndoPlan(plan.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	if back, _ := e.GetProject(p.ID); timelineHash(back) != timelineHash(p) {
		t.Error("一次撤销没有回到原样")
	}
}

func TestFilmOneLongClipThreeReadings(t *testing.T) {
	line := "公司临时加班，我也没办法。"
	e, p := filmProject(t, "阿杰："+line, clipSpec{name: "长素材", dur: 64, said: []utterance{
		{at: 5, text: "公司临时 加班，我也没 办法。"}, {at: 25, text: line}, {at: 45, text: "公司临时加班，我也办法。"}, {at: 50, text: "不对，重来"},
	}})
	filmGateway(t, e, filmReady, true)
	plan := filmSend(t, e, p, "根据剧本一键成片")
	if n := len(plan.Film.Lines[0].Takes); n != 3 {
		t.Fatalf("应有 3 遍，得到 %d", n)
	}
	after := filmApply(t, e, plan)
	wantMain(t, after, "长素材")
	if c := after.MainTrack().Clips[0]; c.InUs < 24*Second || c.InUs+c.DurationUs > 29*Second {
		t.Fatalf("选了 %.1f 秒起的那遍", sec(c.InUs))
	}
}

func TestFilmMissingLineIsListed(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()[3:]...) // 没有 C1
	filmGateway(t, e, filmReady, true)
	plan := filmSend(t, e, p, "帮我一键成片")
	l := plan.Film.Lines[2]
	if l.Take != "" || l.Why == "" || !strings.Contains(plan.Summary, "缺 1 句") || stepOf(t, plan, "选片").State != "partial" {
		t.Fatalf("%+v %s", l, plan.Summary)
	}
	wantMain(t, filmApply(t, e, plan), "A1 B2")
}

func TestFilmSceneWithoutLinesUsesMatchingShot(t *testing.T) {
	script := "第一场 客厅 夜\n小美：你怎么现在才回来？\n第二场 街道 夜\n△ 雨中的街道，车流穿过。\n第三场 海边 日\n△ 海浪。\n第四场 门口\n小美：那你今晚别进门。"
	all := sevenClips()
	all[4].name = "空镜_雨中街道"
	e, p := filmProject(t, script, all...)
	filmGateway(t, e, filmReady, true)
	plan := filmSend(t, e, p, "一键成片")
	if s := plan.Film.Scenes; len(s) != 2 || s[0].Name == "" || s[1].Name != "" {
		t.Fatalf("空镜匹配不对：%+v", s)
	}
	wantMain(t, filmApply(t, e, plan), "A1 空镜_雨中街道 C1")
}

func TestFilmRepeatedScriptLineKeepsBoth(t *testing.T) {
	e, p := filmProject(t, "小美：快跑！\n阿杰：你先走，别管我。\n小美：快跑！",
		clipSpec{name: "一", dur: 4, said: []utterance{{at: 1, text: "快跑！"}}},
		clipSpec{name: "二", dur: 5, said: []utterance{{at: 1, text: "你先走，别管我。"}}},
		clipSpec{name: "三", dur: 4, said: []utterance{{at: 1, text: "快跑！"}}})
	filmGateway(t, e, filmReady, true)
	wantMain(t, filmApply(t, e, filmSend(t, e, p, "根据剧本自动剪辑")), "一 二 三")
}

func TestFilmWithoutScript(t *testing.T) {
	e, p := filmProject(t, "",
		clipSpec{name: "甲", dur: 8, said: []utterance{{at: 1, text: "你怎么 现在才回来？"}}},
		clipSpec{name: "乙", dur: 5, said: []utterance{{at: 1, text: "那你今晚别进门。"}}},
		clipSpec{name: "丙", dur: 5, said: []utterance{{at: 1, text: "你怎么现在才回来？"}}},
		clipSpec{name: "丁", dur: 4, said: []utterance{{at: 1, text: "呃，重来。"}}})
	filmGateway(t, e, filmReady, true)
	plan := filmSend(t, e, p, "漫剧一键成片")
	if plan.Film.Mode != "speech" || !strings.Contains(plan.Notice, "没有剧本") {
		t.Fatalf("%s %s", plan.Film.Mode, plan.Notice)
	}
	wantMain(t, filmApply(t, e, plan), "丙 乙")
}

func TestFilmWithoutRecognition(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	for _, m := range p.Media {
		e.updateAnalysis(p.ID, m.ID, func(a *MediaAnalysis) { a.Speech, a.Done, a.SpeechBy = nil, nil, "" })
	}
	filmGateway(t, e, filmReady, true)
	plan := filmSend(t, e, p, "漫剧一键成片")
	pick, cap := stepOf(t, plan, "选片"), stepOf(t, plan, "字幕")
	if plan.Film.Mode != "order" || pick.Fix != "speech" || !strings.Contains(pick.Note, "没有选片") || cap.Fix != "speech" {
		t.Fatalf("%+v", plan.Film)
	}
	after := filmApply(t, e, plan)
	wantMain(t, after, "C1 废片1 B1 A2 空镜_夜景 B2 A1")
	if countRole(after, "dialogue") == 0 || countRole(after, "music") == 0 || after.MainTrack().Clips[0].Grade == nil {
		t.Error("没有识别时，其余步骤也要做")
	}
}

func TestFilmTranslationFailureKeepsChinese(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	filmGateway(t, e, filmReady, false)
	plan := filmSend(t, e, p, "漫剧一键成片")
	if !strings.Contains(stepOf(t, plan, "字幕").Note, "英文没有加上") {
		t.Fatalf("%+v", stepOf(t, plan, "字幕"))
	}
	after := filmApply(t, e, plan)
	wantMain(t, after, "A1 B2 C1")
	if n := len(captionTexts(after)); n != 3 {
		t.Fatalf("应有 3 条中文字幕，得到 %d", n)
	}
}

func TestFilmWithoutMusicLibrary(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	filmGateway(t, e, filmReady, true)
	e.Music = nil
	plan := filmSend(t, e, p, "漫剧一键成片")
	if s := stepOf(t, plan, "音乐音效"); s.State != "skipped" || s.Note == "" {
		t.Fatalf("%+v", s)
	}
	after := filmApply(t, e, plan)
	if wantMain(t, after, "A1 B2 C1"); len(captionTexts(after)) != 6 || after.MainTrack().Clips[0].Grade == nil {
		t.Error("没有音乐库时，其余步骤也要做")
	}
}

func TestFilmTwiceReplacesOnlyItsOwn(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	filmGateway(t, e, filmReady, true)
	one := filmApply(t, e, filmSend(t, e, p, "漫剧一键成片"))
	// 用户自己加：主轨上第一段后面插一条空镜，再加一个标题
	var broll string
	for _, m := range one.Media {
		if strings.HasPrefix(m.Name, "空镜") {
			broll = m.ID
		}
	}
	shot := one.MainTrack().Clips[2]
	end := shot.EndUs()
	two, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", []Op{
		op("add_clip", map[string]any{"mediaId": broll, "trackId": one.MainTrack().ID, "startUs": end, "durationUs": 2 * Second}),
		op("add_text", map[string]any{"text": "我的标题", "startUs": 0, "durationUs": Second}),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantMain(t, two, "A1 B2 C1 空镜_夜景")
	plan := filmSend(t, e, two, "漫剧一键成片")
	after := filmApply(t, e, plan)
	wantMain(t, after, "A1 B2 C1 空镜_夜景")
	title := 0
	for _, tr := range after.Tracks {
		for _, c := range tr.Clips {
			if c.Text == "我的标题" {
				title++
			}
		}
	}
	if title != 1 || len(captionTexts(after)) != len(captionTexts(one)) || countRole(after, "dialogue") != 3 {
		t.Errorf("标题 %d，字幕 %d/%d，原声 %d", title, len(captionTexts(after)), len(captionTexts(one)), countRole(after, "dialogue"))
	}
	if a, b := countRole(one, "music"), countRole(after, "music"); b == 0 || b > a+1 || len(after.Tracks) != len(two.Tracks) {
		t.Errorf("配乐 %d → %d，轨道 %d → %d", a, b, len(two.Tracks), len(after.Tracks))
	}
	if err := e.UndoPlan(plan.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	if back, _ := e.GetProject(p.ID); timelineHash(back) != timelineHash(two) {
		t.Error("撤销没有回到再做一次之前")
	}
}

func TestFilmSwapTake(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	posts := filmGateway(t, e, filmReady, true)
	plan := filmSend(t, e, p, "漫剧一键成片")
	sent := posts.Load()
	var other string
	for _, o := range plan.Film.Lines[0].Takes {
		if o.ID != plan.Film.Lines[0].Take {
			other = o.ID
		}
	}
	h := NewServer(e, "fixture", "").Handler()
	swap := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/cut/plans/"+plan.ID+"/film", strings.NewReader(body))
		r.Header.Set("X-HuahuaCut-Token", "fixture")
		r.Header.Set("Authorization", "Bearer fixture")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := swap(fmt.Sprintf(`{"picks":{"0":%q}}`, other)); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	next, _ := e.GetPlan(plan.ID)
	if next.Status != "pending" || next.Film.Lines[0].Take != other || !strings.Contains(next.Film.Lines[0].Why, "你换成") {
		t.Fatalf("%+v", next.Film.Lines[0])
	}
	if posts.Load() != sent {
		t.Error("换一条不应该重新翻译")
	}
	if w := swap(`{"picks":{"2":"-"}}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	wantMain(t, filmApply(t, e, next), "A2 B2")
	if w := swap(`{"picks":{"0":""}}`); w.Code == 200 {
		t.Error("已经应用的预览不能再换")
	}
}

func TestFilmRawClipsOnMainAreReplacedAndKeepWorks(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	filmGateway(t, e, filmReady, true)
	var ops []Op
	for _, m := range p.Media {
		ops = append(ops, op("add_clip", map[string]any{"mediaId": m.ID}))
	}
	p, _, err := e.Do(p.ID, Actor{Kind: "ui"}, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	raw := mainNames(p)
	keep := filmSend(t, e, p, "漫剧一键成片\n画面：保留主轨")
	if keep.Film.Mode != "keep" {
		t.Fatal(keep.Film.Mode)
	}
	plan := filmSend(t, e, p, "漫剧一键成片")
	after := filmApply(t, e, plan)
	wantMain(t, after, "A1 B2 C1")
	if err := e.UndoPlan(plan.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
	p, _ = e.GetProject(p.ID)
	after = filmApply(t, e, filmSend(t, e, p, "漫剧一键成片\n画面：保留主轨"))
	if mainNames(after) != raw || !strings.Contains(strings.Join(captionTexts(after), ""), "那你今晚别进门。") {
		t.Fatalf("保留主轨：%s %v", mainNames(after), captionTexts(after))
	}
}

func TestFilmFollowsAdminSwitches(t *testing.T) {
	e, p := filmProject(t, filmScript, sevenClips()...)
	posts := filmGateway(t, e, `{"ready":true,"film":{"comic":{"bilingual":false,"music":false,"sfx":false,"grade":false}}}`, true)
	plan := filmSend(t, e, p, "漫剧一键成片")
	after := filmApply(t, e, plan)
	if posts.Load() != 0 || countRole(after, "music") != 0 || after.MainTrack().Clips[0].Grade != nil || len(captionTexts(after)) != 3 {
		t.Errorf("站长关掉的步骤还在做：请求 %d", posts.Load())
	}
}

func TestFilmRequestWords(t *testing.T) {
	for _, s := range []string{"漫剧一键成片", "根据剧本一键成片", "帮我一键成片", "根据剧本自动剪辑", "一键成片", "一键成片！", "请帮我按照剧本剪辑", "用剧本一键成片", "漫剧一键成片·中英双语", "按剧本剪片", "引用剧本剪辑", "短剧一键成片", "漫剧一键成片\n画面：保留主轨"} {
		if c := parseStudio(s); c == nil || !c.comic || c.problem != "" {
			t.Errorf("不认得 %q：%+v", s, c)
		}
	}
	for _, s := range []string{"不要一键成片", "一键成片吗？", "什么是一键成片", "电商一键成片", "自动剪辑视频", "删掉剧本", "“一键成片”是什么"} {
		if c := parseStudio(s); c != nil && c.comic {
			t.Errorf("误认 %q", s)
		}
	}
}
