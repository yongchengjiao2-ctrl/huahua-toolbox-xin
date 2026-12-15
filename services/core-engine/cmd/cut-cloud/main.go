// cut-cloud 是花花剪辑 AI 网关的本地开发服务器：自带账号、积分和网关，用来联调花花剪辑客户端。
// 正式上线时不用它，而是在 core-engine（HUAHUA_MODE=server）里调用 cutgw.Mount，共用工具箱的账号和积分。
//
//	cut-cloud -addr 127.0.0.1:18700 -data ./cut-cloud-data -admin admin:admin123 -grant alice:100 -mock
//
// -mock 会挂一个假的第三方 API（/mock/v1/*）并自动录入示例服务（含画面理解和按关键词出计划的「对话改片」），
// 不需要真实 Key 就能走通「扣积分 → 生成 → 失败退款」。
//
// -routes my-api.json 把自己的 OpenAI 兼容 API（DeepSeek / 通义 / 硅基流动 / OpenAI …）录进网关，用真实模型测试。
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18700", "监听地址")
	data := flag.String("data", "cut-cloud-data", "数据目录")
	admin := flag.String("admin", "", "管理员 用户名:密码")
	grant := flag.String("grant", "", "给用户充积分 用户名:积分[,用户名:积分]（用户不存在时以密码 123456 创建）")
	mock := flag.Bool("mock", false, "挂一个假的第三方 API 并录入示例服务")
	routes := flag.String("routes", "", "接自己的 API 测试：读这个 JSON 文件把服务录进网关（格式见 myapi.go）")
	flag.Parse()

	authSvc, err := auth.NewService(*data, "server")
	must(err)
	mem, err := membership.NewEngine(*data)
	must(err)
	if u, p, ok := strings.Cut(*admin, ":"); ok {
		_, err := authSvc.EnsureBootstrapAdmin(u, p)
		must(err)
	}
	for _, it := range strings.Split(*grant, ",") {
		name, pts, ok := strings.Cut(strings.TrimSpace(it), ":")
		if !ok {
			continue
		}
		n, _ := strconv.ParseInt(pts, 10, 64)
		acc, found := authSvc.FindUser(name)
		if !found {
			acc, _, err = authSvc.Register(name, "123456", name)
			must(err)
		}
		mem.EnsureUserAccount(acc.ID, acc.DisplayName)
		_, err := mem.AdminGrantUserCredits(acc.ID, n, 0, "cut-cloud 开发充值", "cut-cloud")
		must(err)
	}

	mux := http.NewServeMux()
	mount := cutgw.Mount
	if *mock {
		mount = cutgw.MountDevelopment
	}
	gw, err := mount(mux, *data, authSvc, mem)
	must(err)

	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Username, Password string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&a)
		u, tok, err := authSvc.Login(a.Username, a.Password)
		if err != nil {
			writeJSON(w, 401, map[string]string{"error": err.Error()})
			return
		}
		mem.EnsureUserAccount(u.ID, u.DisplayName)
		writeJSON(w, 200, map[string]any{"user": u, "token": tok})
	})
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		_, u, err := authSvc.AuthenticateToken(auth.ExtractTokenFromRequest(r))
		if err != nil {
			writeJSON(w, 401, map[string]string{"error": "未登录"})
			return
		}
		writeJSON(w, 200, map[string]any{"user": u})
	})

	if *mock {
		base := "http://" + *addr + "/mock/v1"
		mountMock(mux)
		for i, mode := range []string{"text", "video", "separate"} {
			_, err := gw.Store().Upsert(cutgw.Route{ID: "sfx." + mode + ".v1", Name: []string{"文字音效", "视频拟音", "音效分轨"}[i] + "（模拟）", Kind: cutgw.KindSFX, Mode: mode, BaseURL: "https://mock.invalid", APIKey: "mock", Model: "mock-sfx", Price: float64(i + 1), Enabled: true, Default: i == 0})
			must(err)
		}
		for _, rt := range []cutgw.Route{
			{ID: "copy.std", Name: "爆款文案", Capability: "copywrite", Kind: cutgw.KindChat, Model: "mock-chat", Price: 0.5, Unit: cutgw.UnitCall, Tags: []string{"推荐"}, Default: true},
			{ID: "title.std", Name: "标题生成", Capability: "title", Kind: cutgw.KindChat, Model: "mock-chat", Price: 0.2, Unit: cutgw.UnitCall, Default: true},
			{ID: "translate.std", Name: "多语翻译", Capability: "translate", Kind: cutgw.KindChat, Model: "mock-chat", Price: 0.2, Unit: cutgw.UnitKChars, Default: true},
			{ID: "tts.std", Name: "情感配音", Capability: "tts", Kind: cutgw.KindSpeech, Model: "mock-tts", Price: 1, Unit: cutgw.UnitKChars, Tags: []string{"推荐"}, Default: true},
			{ID: "asr.pro", Name: "精准识别", Capability: "asr", Kind: cutgw.KindTranscription, Model: "mock-asr", Price: 0.3, Unit: cutgw.UnitMinute, Tags: []string{"推荐"}, Default: true},
			{ID: "cover.std", Name: "AI 封面", Capability: "cover", Kind: cutgw.KindImage, Model: "mock-img", Price: 0.5, Unit: cutgw.UnitImage, Default: true},
			{ID: "vision.std", Name: "镜头描述", Capability: "vision", Kind: cutgw.KindChat, Model: "mock-vl", Price: 0.05, Unit: cutgw.UnitImage, Tags: []string{"推荐"}, Default: true},
			{ID: "agent.std", Name: "花花大脑", Capability: "agent", Kind: cutgw.KindChat, Model: "mock-agent", Price: 1, Unit: cutgw.UnitCall, Tags: []string{"推荐"}, Default: true},
		} {
			rt.BaseURL, rt.APIKey, rt.Enabled = base, "sk-mock", true
			_, err := gw.Store().Upsert(rt)
			must(err)
		}
	}
	if *routes != "" {
		must(loadMyAPI(gw, *routes))
	}
	log.Printf("cut-cloud 监听 http://%s", *addr)
	must(http.ListenAndServe(*addr, mux))
}

// mountMock：假的 OpenAI 兼容第三方 API。提示词里含「失败」时返回 500，用来演示退款；含「慢」时等 5 秒，用来演示暂停。
func mountMock(mux *http.ServeMux) {
	slow := func(r *http.Request, text string) bool {
		if strings.Contains(text, "慢") {
			select {
			case <-time.After(5 * time.Second):
			case <-r.Context().Done():
				return false
			}
		}
		return true
	}
	mux.HandleFunc("POST /mock/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		var a struct {
			Messages []mockMsg `json:"messages"`
			Tools    []any     `json:"tools"`
		}
		_ = json.Unmarshal(body, &a)
		reply := func(msg any) {
			writeJSON(w, 200, map[string]any{"id": "mock", "model": "mock-chat", "choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": "stop"}}})
		}
		if len(a.Tools) > 0 { // 对话改片
			reply(mockAgent(a.Messages))
			return
		}
		if n := strings.Count(string(body), `"image_url"`); n > 0 { // 画面理解
			reply(map[string]any{"role": "assistant", "content": mockVision(n)})
			return
		}
		last := ""
		if n := len(a.Messages); n > 0 {
			last = a.Messages[n-1].text()
		}
		if strings.Contains(last, "失败") {
			w.WriteHeader(500)
			return
		}
		if !slow(r, last) {
			return
		}
		out := "【示例生成】" + strings.TrimSpace(last)
		writeJSON(w, 200, map[string]any{"id": "mock", "model": "mock-chat", "choices": []any{map[string]any{"index": 0, "message": map[string]string{"role": "assistant", "content": out}, "finish_reason": "stop"}}})
	})
	mux.HandleFunc("POST /mock/v1/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Input string }
		_ = json.NewDecoder(r.Body).Decode(&a)
		if strings.Contains(a.Input, "失败") {
			w.WriteHeader(500)
			return
		}
		if !slow(r, a.Input) {
			return
		}
		secs := math.Max(1, float64(len([]rune(a.Input)))*0.22)
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(toneWAV(secs))
	})
	mux.HandleFunc("POST /mock/v1/audio/transcriptions", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(32 << 20)
		segs := []map[string]any{}
		lines := []string{"大家好，欢迎来到花花剪辑", "今天教你一键生成字幕", "哪里不对点一下就能改"}
		for i, l := range lines {
			segs = append(segs, map[string]any{"id": i, "start": float64(i) * 2, "end": float64(i)*2 + 1.8, "text": l})
		}
		// 词级时间戳（逐字字幕用）：每两个字一个「词」，均匀铺在句子里
		words := []map[string]any{}
		for i, l := range lines {
			rs := []rune(l)
			n := (len(rs) + 1) / 2
			for k := 0; k < n; k++ {
				st := float64(i)*2 + 1.8*float64(k)/float64(n)
				words = append(words, map[string]any{"word": string(rs[k*2 : min(len(rs), k*2+2)]), "start": st, "end": st + 1.8/float64(n)})
			}
		}
		writeJSON(w, 200, map[string]any{"text": strings.Join(lines, "，"), "duration": 6.0, "segments": segs, "words": words})
	})
	mux.HandleFunc("POST /mock/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		var a struct{ Prompt string }
		_ = json.NewDecoder(r.Body).Decode(&a)
		if strings.Contains(a.Prompt, "失败") {
			w.WriteHeader(500)
			return
		}
		writeJSON(w, 200, map[string]any{"data": []any{map[string]string{"b64_json": gradientPNG(a.Prompt), "revised_prompt": a.Prompt}}})
	})
}

type mockMsg struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

func (m mockMsg) text() string {
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return s
	}
	var parts []struct{ Type, Text string }
	_ = json.Unmarshal(m.Content, &parts)
	var out []string
	for _, p := range parts {
		out = append(out, p.Text)
	}
	return strings.Join(out, " ")
}

var mockShotDescs = [][2]string{{"海边日落，海浪拍岸", "海边"}, {"城市街道，行人走过", "街道"}, {"人物近景，对着镜头说话", "人物"}, {"美食特写，热气腾腾", "美食"}, {"室内空镜，窗边阳光", "室内"}}

func mockVision(n int) string {
	var items []string
	for i := 1; i <= n; i++ {
		d := mockShotDescs[(i-1)%len(mockShotDescs)]
		items = append(items, fmt.Sprintf(`{"i":%d,"desc":%q,"tags":[%q]}`, i, d[0], d[1]))
	}
	return "[" + strings.Join(items, ",") + "]"
}

var (
	reMainClip = regexp.MustCompile(`\n  (\d+)\. (c_[0-9a-z]+) `)
	reNth      = regexp.MustCompile(`第\s*([0-9一二三四五六七八九十]+)\s*段`)
	reWantShot = regexp.MustCompile(`换成(.{1,8}?)的?(镜头|画面|素材)`)
	reMediaID  = regexp.MustCompile(`"mediaId":"([^"]+)","name":"[^"]*","kind":"[^"]*","inUs":(\d+)`)
)

// mockAgent：本地联调用的「对话改片」模型，按关键词出计划（真模型在后台录入）。
// 认得：第 N 段换成 X 的镜头、字幕改成黄色、节奏快一点 / 慢一点、开头加标题。
func mockAgent(msgs []mockMsg) map[string]any {
	call := func(name string, args any) map[string]any {
		b, _ := json.Marshal(args)
		return map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
			"id": "call_" + name, "type": "function", "function": map[string]any{"name": name, "arguments": string(b)}}}}
	}
	say := func(s string) map[string]any { return map[string]any{"role": "assistant", "content": s} }
	if len(msgs) < 2 {
		return say("（本地模拟模型）没有收到内容")
	}
	sys := msgs[0].text()
	userIdx := len(msgs) - 1
	for userIdx > 0 && msgs[userIdx].Role != "user" {
		userIdx--
	}
	user := msgs[userIdx].text()
	last := msgs[len(msgs)-1]
	if last.Role == "tool" {
		t := last.text()
		switch {
		case strings.Contains(t, `"planId"`):
			return say(mockSummary(user) + "确认后点「应用」，不满意可以直接说怎么改。")
		case strings.Contains(t, `"ok":false`):
			return say("（本地模拟模型）这一步做不了：" + t)
		}
	}
	// 主轨片段：概览里「主轨（磁吸）」那一节
	var main []string
	if i := strings.Index(sys, "主轨（磁吸）"); i >= 0 {
		sec := sys[i:]
		if j := strings.Index(sec[1:], "\n[轨道"); j >= 0 {
			sec = sec[:j+1]
		}
		for _, m := range reMainClip.FindAllStringSubmatch(sec, -1) {
			main = append(main, m[2])
		}
	}
	var caps []string
	if i := strings.Index(sys, "「字幕」文字"); i >= 0 {
		sec := sys[i:]
		if j := strings.Index(sec[1:], "\n[轨道"); j >= 0 {
			sec = sec[:j+1]
		}
		for _, m := range reMainClip.FindAllStringSubmatch(sec, -1) {
			caps = append(caps, m[2])
		}
	}
	nth := 0
	if m := reNth.FindStringSubmatch(user); m != nil {
		nth = cnNum(m[1])
	}
	var steps []any
	step := func(label, group, typ string, args any) {
		steps = append(steps, map[string]any{"label": label, "group": group, "op": map[string]any{"type": typ, "args": args}})
	}
	if m := reWantShot.FindStringSubmatch(user); m != nil && nth > 0 && nth <= len(main) {
		var shots string
		for _, x := range msgs[userIdx:] {
			if x.Role == "tool" && strings.Contains(x.text(), `"shots"`) {
				shots = x.text()
			}
		}
		if shots == "" {
			return call("find_shots", map[string]any{"query": m[1]})
		}
		if mm := reMediaID.FindStringSubmatch(shots); mm != nil {
			in, _ := strconv.ParseInt(mm[2], 10, 64)
			step(fmt.Sprintf("换镜头 %d", nth), "镜头", "replace_clip", map[string]any{"clipId": main[nth-1], "mediaId": mm[1], "inUs": in})
		}
	}
	if strings.Contains(user, "字幕") && (strings.Contains(user, "黄") || strings.Contains(user, "描边")) {
		for i, id := range caps {
			step(fmt.Sprintf("字幕 %d", i+1), "字幕", "set_clip", map[string]any{"clipId": id, "patch": map[string]any{"style": map[string]any{"color": "#FFD400", "stroke": "#000000", "strokeWidth": 0.16}}})
		}
	}
	if strings.Contains(user, "快一点") || strings.Contains(user, "慢一点") {
		sp := 1.3
		if strings.Contains(user, "慢一点") {
			sp = 0.8
		}
		for i, id := range main {
			step(fmt.Sprintf("节奏 %d", i+1), "镜头", "set_clip", map[string]any{"clipId": id, "patch": map[string]any{"speed": sp}})
		}
	}
	if strings.Contains(user, "标题") {
		step("开头标题", "包装", "add_text", map[string]any{"text": "今日份 Vlog", "startUs": 0, "durationUs": 2500000, "y": 0.55,
			"style": map[string]any{"size": 0.085, "bold": true, "color": "#FFFFFF", "stroke": "#FF5FA2", "strokeWidth": 0.14, "animation": "pop"}})
	}
	if len(steps) == 0 {
		return say("（本地模拟模型）我认得这几种说法：「第三段换成海边的镜头」「字幕改成黄色描边」「整体节奏快一点」「开头加个标题」。正式环境请在后台录入真实的对话模型。")
	}
	return call("propose_plan", map[string]any{"title": clipRunes(user, 10), "summary": mockSummary(user), "steps": steps})
}

func mockSummary(user string) string {
	var parts []string
	if m := reWantShot.FindStringSubmatch(user); m != nil {
		if n := reNth.FindStringSubmatch(user); n != nil {
			parts = append(parts, "第"+n[1]+"段换成"+m[1]+"的镜头")
		}
	}
	if strings.Contains(user, "字幕") {
		parts = append(parts, "字幕改成黄色黑描边")
	}
	if strings.Contains(user, "快一点") {
		parts = append(parts, "主轨提速到 1.3 倍")
	}
	if strings.Contains(user, "慢一点") {
		parts = append(parts, "主轨放慢到 0.8 倍")
	}
	if strings.Contains(user, "标题") {
		parts = append(parts, "开头加了标题")
	}
	return "计划好了：" + strings.Join(parts, "，") + "。"
}

func cnNum(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	d := map[rune]int{'一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	r := []rune(s)
	switch {
	case len(r) == 1 && r[0] == '十':
		return 10
	case len(r) == 1:
		return d[r[0]]
	case r[0] == '十':
		return 10 + d[r[1]]
	}
	return d[r[0]]*10 + d[r[len(r)-1]]
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func toneWAV(secs float64) []byte {
	const rate = 16000
	n := int(secs * rate)
	b := make([]byte, 44+n*2)
	copy(b, "RIFF")
	le32(b[4:], uint32(36+n*2))
	copy(b[8:], "WAVEfmt ")
	le32(b[16:], 16)
	b[20], b[22] = 1, 1
	le32(b[24:], rate)
	le32(b[28:], rate*2)
	b[32], b[34] = 2, 16
	copy(b[36:], "data")
	le32(b[40:], uint32(n*2))
	for i := 0; i < n; i++ {
		v := int16(3000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		b[44+i*2], b[45+i*2] = byte(v), byte(v>>8)
	}
	return b
}

func le32(b []byte, v uint32) { b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24) }

// gradientPNG：按提示词生成一张 540×960 渐变图（PNG，base64）。
func gradientPNG(prompt string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(prompt))
	seed := h.Sum32()
	c1 := color.RGBA{uint8(seed), uint8(seed >> 8), uint8(seed >> 16), 255}
	c2 := color.RGBA{255 - c1.R, 255 - c1.G/2, 200, 255}
	img := image.NewRGBA(image.Rect(0, 0, 540, 960))
	for y := 0; y < 960; y++ {
		for x := 0; x < 540; x++ {
			t := (float64(x)/540 + float64(y)/960) / 2
			mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-t) + float64(b)*t) }
			img.SetRGBA(x, y, color.RGBA{mix(c1.R, c2.R), mix(c1.G, c2.G), mix(c1.B, c2.B), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
