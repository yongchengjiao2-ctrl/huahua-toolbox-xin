package cut

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

// 假的第三方 OpenAI 兼容 API：内容里含「失败」返回 500，含「慢」时一直等到请求被取消。
func fakeUpstream(t *testing.T, calls *int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		body, _ := io.ReadAll(r.Body)
		s := string(body)
		agent := strings.Contains(s, "AI 剪辑助手") // 对话改片的提示词和工具结果里本来就有「慢」「失败」这些字
		if strings.Contains(s, "失败") && !agent {
			w.WriteHeader(500)
			return
		}
		if strings.Contains(s, "慢") && !agent {
			<-r.Context().Done()
			return
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			var a struct {
				Messages []struct{ Role, Content string }
			}
			_ = json.Unmarshal(body, &a)
			user := a.Messages[len(a.Messages)-1].Content
			out := "生成：" + user
			sys := a.Messages[0].Content
			if strings.Contains(sys, "AI 剪辑助手") {
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": fakeAgent(body)}}})
				return
			}
			switch {
			case strings.Contains(sys, "视频剪辑助理"): // 画面理解：按图片张数回描述，依次循环
				var items []string
				for i := 1; i <= strings.Count(s, `"type":"image_url"`); i++ {
					d := fakeShotDescs[int(atomic.AddInt32(&fakeShotSeq, 1)-1)%len(fakeShotDescs)]
					items = append(items, fmt.Sprintf(`{"i":%d,"desc":%q,"tags":["%s"]}`, i, d[0], d[1]))
				}
				out = "```json\n[" + strings.Join(items, ",") + "]\n```"
			case strings.Contains(sys, "分镜师"):
				out = `[{"text":"今天带你逛遍老城区","visual":"老城区街道全景","sec":3},{"text":"先来这家开了三十年的面馆","visual":"面馆门口招牌","sec":3},{"text":"汤是熬了一整夜的骨头汤","visual":"汤锅特写","sec":3}]`
			case strings.Contains(sys, "视频剪辑师"):
				out = `好的：[{"row":1,"best":"S1","alts":["S2"]},{"row":2,"best":"S2","alts":["S3"]},{"row":3,"best":"S3","alts":["S1"]}]`
			}
			if strings.Contains(a.Messages[0].Content, "字幕翻译") {
				var lines []string
				for _, l := range strings.Split(strings.TrimSpace(user), "\n") {
					n, txt, _ := strings.Cut(l, ". ")
					lines = append(lines, n+". EN "+txt)
				}
				out = strings.Join(lines, "\n")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "x", "choices": []any{map[string]any{"message": map[string]string{"content": out}}}})
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(testWAV(3))
		case "/v1/audio/transcriptions":
			_ = json.NewEncoder(w).Encode(map[string]any{"text": "a b", "duration": 3.0, "segments": []any{
				map[string]any{"start": 0.2, "end": 1.4, "text": "第一句"}, map[string]any{"start": 1.6, "end": 2.8, "text": "第二句"}},
				"words": []any{map[string]any{"word": "第一", "start": 0.3, "end": 0.8}, map[string]any{"word": "句", "start": 0.8, "end": 1.4},
					map[string]any{"word": "第二", "start": 2.0, "end": 2.4}, map[string]any{"word": "句", "start": 2.4, "end": 2.8}}})
		case "/v1/images/generations":
			img := image.NewRGBA(image.Rect(0, 0, 64, 96))
			var buf bytes.Buffer
			_ = png.Encode(&buf, img)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]string{"b64_json": base64.StdEncoding.EncodeToString(buf.Bytes())}}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeAgent 模拟会调用工具的对话模型：
// 闲聊直接回答；否则 find_shots 找「海边」→ 先交一份有错的计划 → 按错误改正 → 最后用文字回复。
func fakeAgent(body []byte) map[string]any {
	var a struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Tools []any `json:"tools"`
	}
	_ = json.Unmarshal(body, &a)
	last := a.Messages[len(a.Messages)-1]
	call := func(name string, args any) map[string]any {
		b, _ := json.Marshal(args)
		return map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
			"id": "call_" + name, "type": "function", "function": map[string]any{"name": name, "arguments": string(b)}}}}
	}
	text := func(s string) map[string]any { return map[string]any{"role": "assistant", "content": s} }
	if len(a.Tools) == 0 {
		return text("没有工具")
	}
	if last.Role == "user" {
		if strings.Contains(last.Content, "你好") {
			return text("你好，我能帮你换镜头、改字幕、调节奏。")
		}
		return call("find_shots", map[string]any{"query": "海边"})
	}
	// 主轨第 1、2 段的片段 ID（系统提示里的时间线概览）
	clips := regexp.MustCompile(`\n  \d+\. (c_[0-9a-z]+) `).FindAllStringSubmatch(a.Messages[0].Content, -1)
	media := ""
	for _, m := range a.Messages {
		if m.Role == "tool" && strings.Contains(m.Content, `"shots"`) {
			if mm := regexp.MustCompile(`"mediaId":"([^"]+)"`).FindStringSubmatch(m.Content); mm != nil {
				media = mm[1]
			}
			break
		}
	}
	switch {
	case strings.Contains(last.Content, `"shots"`):
		return call("propose_plan", map[string]any{"title": "换海边", "steps": []any{
			map[string]any{"label": "换镜头", "op": map[string]any{"type": "replace_clip", "args": map[string]any{"clipId": "nope", "mediaId": media}}}}})
	case strings.Contains(last.Content, `"ok":false`) && len(clips) >= 2:
		return call("propose_plan", map[string]any{"title": "第一段换成海边", "summary": "换镜头、第二段提速、加标题", "steps": []any{
			map[string]any{"label": "换镜头 1", "group": "镜头", "op": map[string]any{"type": "replace_clip", "args": map[string]any{"clipId": clips[0][1], "mediaId": media, "inUs": 0}}},
			map[string]any{"label": "提速 2", "group": "镜头", "op": map[string]any{"type": "set_clip", "args": map[string]any{"clipId": clips[1][1], "patch": map[string]any{"speed": 2}}}},
			map[string]any{"label": "标题", "group": "包装", "op": map[string]any{"type": "add_text", "args": map[string]any{"text": "海边的一天", "startUs": 0, "durationUs": 2000000}}},
		}})
	case strings.Contains(last.Content, `"planId"`):
		return text("计划好了：第一段换成海边镜头，第二段提速到 2 倍，开头加标题。确认后点「应用」。")
	}
	return text("我没看懂：" + clip(last.Content, 40))
}

var fakeShotSeq int32
var fakeShotDescs = [][2]string{{"老城区街道全景，行人走过", "街道"}, {"面馆门口，招牌特写", "面馆"}, {"汤锅特写，热气腾腾", "汤锅"}}

func testWAV(secs float64) []byte {
	const rate = 16000
	n := int(secs * rate)
	b := make([]byte, 44+n*2)
	le := func(o int, v uint32) { b[o], b[o+1], b[o+2], b[o+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24) }
	copy(b, "RIFF")
	le(4, uint32(36+n*2))
	copy(b[8:], "WAVEfmt ")
	le(16, 16)
	b[20], b[22] = 1, 1
	le(24, rate)
	le(28, rate*2)
	b[32], b[34] = 2, 16
	copy(b[36:], "data")
	le(40, uint32(n*2))
	for i := 0; i < n; i++ {
		v := int16(4000 * math.Sin(2*math.Pi*300*float64(i)/rate))
		b[44+i*2], b[45+i*2] = byte(v), byte(v>>8)
	}
	return b
}

type cloudEnv struct {
	e     *Engine
	mem   *membership.Engine
	p     *Project
	calls int32
}

func newCloudEnv(t *testing.T) *cloudEnv {
	t.Helper()
	ce := &cloudEnv{}
	up := fakeUpstream(t, &ce.calls)
	dir := t.TempDir()
	mem, err := membership.NewEngine(filepath.Join(dir, "mem"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.AdminGrantUserCredits("u1", 20, 0, "test", "admin"); err != nil {
		t.Fatal(err)
	}
	ce.mem = mem
	st, _ := cutgw.NewStore(dir, "")
	gw := cutgw.New(st, cutgw.RouteOptions{Billing: cutgw.MembershipBilling{E: mem}, ResolveUser: func(r *http.Request) (string, bool, bool) {
		return "u1", false, r.Header.Get("Authorization") == "Bearer tok-u1"
	}})
	for _, rt := range []cutgw.Route{
		{ID: "copy.std", Name: "爆款文案", Capability: "copywrite", Kind: cutgw.KindChat, Price: 0.5, Unit: cutgw.UnitCall},
		{ID: "title.std", Name: "标题", Capability: "title", Kind: cutgw.KindChat, Price: 0.2, Unit: cutgw.UnitCall},
		{ID: "translate.std", Name: "翻译", Capability: "translate", Kind: cutgw.KindChat, Price: 0.2, Unit: cutgw.UnitKChars},
		{ID: "tts.std", Name: "情感配音", Capability: "tts", Kind: cutgw.KindSpeech, Price: 1, Unit: cutgw.UnitKChars},
		{ID: "asr.pro", Name: "精准识别", Capability: "asr", Kind: cutgw.KindTranscription, Price: 0.3, Unit: cutgw.UnitMinute},
		{ID: "cover.std", Name: "AI 图片", Capability: "cover", Kind: cutgw.KindImage, Price: 0.5, Unit: cutgw.UnitImage},
		{ID: "vision.std", Name: "镜头描述", Capability: "vision", Kind: cutgw.KindChat, Price: 0.05, Unit: cutgw.UnitImage},
		{ID: "agent.std", Name: "花花大脑", Capability: "agent", Kind: cutgw.KindChat, Price: 1, Unit: cutgw.UnitCall},
	} {
		rt.BaseURL, rt.APIKey, rt.Model, rt.Enabled = up.URL+"/v1", "sk-x", "m", true
		if _, err := st.Upsert(rt); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	gw.RegisterRoutes(mux)
	cloud := httptest.NewServer(mux)
	t.Cleanup(cloud.Close)

	t.Setenv("HUAHUA_CUT_CLOUD_URL", cloud.URL)
	ce.e = openTestEngine(t)
	ce.e.AI.mu.Lock()
	ce.e.AI.CloudTok = "tok-u1"
	ce.e.AI.mu.Unlock()
	p, err := ce.e.CreateProject("云端", "9:16")
	if err != nil {
		t.Fatal(err)
	}
	ce.p = p
	// 等目录拉下来
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ce.e.AI.Catalog(false).Source == "cloud" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return ce
}

func (ce *cloudEnv) balance() float64 {
	st, _, _, _ := ce.mem.GetState("u1")
	return float64(st.TotalAvailableMicros()) / float64(membership.MicrocreditScale)
}

func (ce *cloudEnv) run(t *testing.T, capID string, input any) *AITask {
	t.Helper()
	b, _ := json.Marshal(input)
	tk, err := ce.e.AI.StartTask(ce.p.ID, capID, "", b)
	if err != nil {
		t.Fatalf("%s: %v", capID, err)
	}
	return ce.wait(t, tk.ID)
}

func (ce *cloudEnv) wait(t *testing.T, id string) *AITask {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		tk, _ := ce.e.AI.Task(id)
		if tk.Status != "running" && tk.Status != "queued" {
			return tk
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("任务超时")
	return nil
}

func TestCloudCatalogMerge(t *testing.T) {
	ce := newCloudEnv(t)
	cat := ce.e.AI.Catalog(false)
	if cat.Source != "cloud" {
		t.Fatalf("没有拉到云端目录: %s", cat.Source)
	}
	var tts, autocut *AICapability
	for i := range cat.Capabilities {
		switch cat.Capabilities[i].ID {
		case "tts":
			tts = &cat.Capabilities[i]
		case "autocut":
			autocut = &cat.Capabilities[i]
		}
	}
	if tts == nil || tts.Services[0].ID != "tts.std" || !tts.Services[0].Default || !tts.Services[0].Available || tts.Services[0].Price != 1 {
		t.Fatalf("配音应以云端服务为默认: %+v", tts)
	}
	for _, s := range tts.Services[1:] {
		if s.Skill == "" && s.Available {
			t.Fatalf("云端没开通的占位服务不应可用: %+v", s)
		}
	}
	if autocut == nil || autocut.Services[0].ID != "autocut.local" {
		t.Fatalf("本机服务应保留: %+v", autocut)
	}
	_ = ce.e.AI.CloudLogout()
	cat = ce.e.AI.Catalog(false)
	for _, c := range cat.Capabilities {
		if c.ID == "tts" && (c.Services[0].Available || c.Services[0].Reason != "需登录") {
			t.Fatalf("退出后应提示需登录: %+v", c.Services[0])
		}
	}
	if _, err := ce.e.AI.StartTask(ce.p.ID, "tts", "", json.RawMessage(`{"text":"x"}`)); err != ErrNeedLogin {
		t.Fatalf("未登录应报需登录: %v", err)
	}
}

func TestCloudGenerateEditPause(t *testing.T) {
	if !openTestEngine(t).FFmpeg.Available {
		t.Skip("需要 FFmpeg")
	}
	ce := newCloudEnv(t)
	start := ce.balance()

	// 配音：扣 1 积分，音频片段放在 2 秒处
	tk := ce.run(t, "tts", map[string]any{"text": "大家好", "atUs": 2 * Second})
	if tk.Status != "done" || tk.Cost != 1 || len(tk.Applied) != 1 {
		t.Fatalf("配音: %+v", tk)
	}
	p, _ := ce.e.GetProject(ce.p.ID)
	tr, _, c := p.FindClip(tk.Applied[0])
	if c == nil || tr.Kind != TrackAudio || c.StartUs != 2*Second || c.DurationUs < 2900*1000 {
		t.Fatalf("配音片段: %+v", c)
	}
	// 改文字重新生成：替换上一次的片段，再扣一次
	tk2, err := ce.e.AI.Rerun(tk.ID, json.RawMessage(`{"text":"改过的文字","atUs":0}`))
	if err != nil {
		t.Fatal(err)
	}
	tk2 = ce.wait(t, tk2.ID)
	p, _ = ce.e.GetProject(ce.p.ID)
	if _, _, old := p.FindClip(tk.Applied[0]); old != nil {
		t.Fatal("重新生成应替换旧片段")
	}
	if tk2.Cost != 2 || tk2.Runs != 2 || len(tk2.Applied) != 1 {
		t.Fatalf("重新生成: %+v", tk2)
	}
	audioID := tk2.Applied[0]

	// 识别字幕：两句，挂在配音片段上。配音从 0 秒就有声音，识别给的 0.2 秒偏晚，写入时提前到开口（9fc2e4c），结尾不变
	tk = ce.run(t, "asr", map[string]any{"clipIds": []string{audioID}})
	if tk.Status != "done" || len(tk.Applied) != 2 {
		t.Fatalf("识别字幕: %+v", tk)
	}
	p, _ = ce.e.GetProject(ce.p.ID)
	_, _, cap1 := p.FindClip(tk.Applied[0])
	if cap1 == nil || cap1.Kind != "caption" || cap1.Text != "第一句" || cap1.StartUs != 0 || cap1.EndUs() != 1400*1000 || cap1.LinkedTo != audioID {
		t.Fatalf("字幕: %+v", cap1)
	}

	// 翻译：新轨道「字幕 · 英语」，时间对齐
	tk = ce.run(t, "translate", map[string]any{"lang": "英语"})
	if tk.Status != "done" || len(tk.Applied) != 2 {
		t.Fatalf("翻译: %+v", tk)
	}
	p, _ = ce.e.GetProject(ce.p.ID)
	ttr, _, tc := p.FindClip(tk.Applied[1])
	if tc == nil || ttr.Name != "字幕 · 英语" || tc.Text != "EN 第二句" || tc.StartUs != 1600*1000 {
		t.Fatalf("译文: %+v %+v", ttr, tc)
	}

	// 标题、文案、图片
	if tk = ce.run(t, "title", map[string]any{}); tk.Status != "done" || len(tk.Applied) != 1 {
		t.Fatalf("标题: %+v", tk)
	}
	if tk = ce.run(t, "copywrite", map[string]any{"prompt": "口红"}); tk.Status != "done" || len(tk.Applied) != 0 || !strings.Contains(string(tk.Result), "口红") {
		t.Fatalf("文案: %+v", tk)
	}
	if tk = ce.run(t, "cover", map[string]any{"prompt": "海边"}); tk.Status != "done" || len(tk.Applied) != 1 {
		t.Fatalf("图片: %+v", tk)
	}
	spent := start - ce.balance()

	// 失败：积分退回
	if tk = ce.run(t, "copywrite", map[string]any{"prompt": "失败"}); tk.Status != "failed" || !strings.Contains(tk.Error, "积分已退回") || tk.Cost != 0 {
		t.Fatalf("失败任务: %+v", tk)
	}
	// 暂停：上游一直不返回，暂停后积分退回；改参数后继续
	b, _ := json.Marshal(map[string]any{"prompt": "慢"})
	tk, _ = ce.e.AI.StartTask(ce.p.ID, "copywrite", "", b)
	time.Sleep(300 * time.Millisecond)
	if tk, err = ce.e.AI.Pause(tk.ID); err != nil || tk.Status != "paused" {
		t.Fatalf("暂停: %v %+v", err, tk)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, _, _, _ := ce.mem.GetState("u1")
		if st.ReservedMicros == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := start - ce.balance(); math.Abs(got-spent) > 1e-6 {
		t.Fatalf("失败和暂停都应退回：之前花 %v，现在 %v", spent, got)
	}
	tk, _ = ce.e.AI.Rerun(tk.ID, json.RawMessage(`{"prompt":"快"}`))
	if tk = ce.wait(t, tk.ID); tk.Status != "done" || tk.Cost != 0.5 {
		t.Fatalf("继续: %+v", tk)
	}
	if n := len(ce.e.AI.Tasks(ce.p.ID)); n != 8 {
		t.Fatalf("任务数 %d", n)
	}
	// 撤销一步就能拿掉 AI 放进来的东西
	if _, _, err := ce.e.Undo(ce.p.ID, Actor{Kind: "ui"}); err != nil {
		t.Fatal(err)
	}
}

// 逐字字幕：登录云端后走云端识别（词级时间戳），不需要本机 Python
func TestWordSubsUseCloudASR(t *testing.T) {
	ce := newCloudEnv(t)
	ce.e.RegisterLocalServices()
	tk := ce.run(t, "tts", map[string]any{"text": "第一句第二句"})
	if tk.Status != "done" || len(tk.Applied) != 1 {
		t.Fatalf("配音: %+v", tk)
	}
	b, _ := json.Marshal(map[string]any{"clipIds": tk.Applied})
	st, err := ce.e.AI.StartTask(ce.p.ID, "roughcut", "rc.subs", b)
	if err != nil {
		t.Fatal(err)
	}
	st = ce.wait(t, st.ID)
	if st.Status != "done" {
		t.Fatalf("逐字字幕: %+v", st)
	}
	var res struct {
		PlanID string `json:"planId"`
		Cues   int    `json:"cues"`
	}
	_ = json.Unmarshal(st.Result, &res)
	if res.PlanID == "" {
		t.Fatalf("应生成字幕计划: %s", st.Result)
	}
	pl, err := ce.e.GetPlan(res.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	var a struct{ Cues []any }
	_ = json.Unmarshal(pl.Steps[0].Op.Args, &a)
	cues := a.Cues
	if len(cues) != 2 {
		t.Fatalf("按停顿应分成 2 条字幕，得到 %d", len(cues))
	}
}

func TestCloudLockedCatalog(t *testing.T) {
	locked := mergeCatalog(BuiltinCatalog(), &AICatalog{BillingLocked: true})
	if !locked.BillingLocked || len(locked.Capabilities) == 0 {
		t.Fatal("locked cloud must preserve the lock and local capabilities")
	}
	if mergeCatalog(BuiltinCatalog(), &AICatalog{}).BillingLocked {
		t.Fatal("explicit refresh must clear a prior lock")
	}
}

func TestCloudCatalogWatchRename(t *testing.T) {
	dir := t.TempDir()
	st, err := cutgw.NewStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	gw := cutgw.New(st, cutgw.RouteOptions{})
	srv := httptest.NewServer(gw)
	defer srv.Close()
	e := &Engine{cloudFixture: true, DataDir: dir, Hub: NewHub()}
	h := NewAIHub(e)
	h.CloudURL, h.CloudTok = srv.URL, "local-test"
	events, unsubscribe := e.Hub.Subscribe()
	defer unsubscribe()
	route := cutgw.Route{ID: "test.vision", Name: "画面理解", Capability: "vision", Kind: cutgw.KindChat, BaseURL: "https://example.invalid/v1", Model: "demo", Price: 1, Unit: cutgw.UnitImage, Enabled: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 2; i++ {
		if _, err := st.Upsert(route); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			go h.watchCatalog(ctx, 50*time.Millisecond)
		}
		select {
		case <-events:
		case <-time.After(3 * time.Second):
			t.Fatal("no catalog refresh")
		}
		found := false
		for _, cap := range h.Catalog(false).Capabilities {
			for _, svc := range cap.Services {
				if svc.ID == route.ID && svc.Name == route.Name && svc.Price == route.Price && svc.Available {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("client did not receive the updated service")
		}
		route.Name = "音乐音效画面分析"
		route.Price = 2
	}
}
