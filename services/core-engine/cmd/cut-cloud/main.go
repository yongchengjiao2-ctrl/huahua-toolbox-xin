// cut-cloud 是花花剪辑 AI 网关的本地开发服务器：自带账号、积分和网关，用来联调花花剪辑客户端。
// 正式上线时不用它，而是在 core-engine（HUAHUA_MODE=server）里调用 cutgw.Mount，共用工具箱的账号和积分。
//
//	cut-cloud -addr 127.0.0.1:18700 -data ./cut-cloud-data -admin admin:admin123 -grant alice:100 -mock
//
// -mock 会挂一个假的第三方 API（/mock/v1/*）并自动录入四条服务，不需要真实 Key 就能走通「扣积分 → 生成 → 失败退款」。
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
	gw, err := cutgw.Mount(mux, *data, authSvc, mem)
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
		for _, rt := range []cutgw.Route{
			{ID: "copy.std", Name: "爆款文案", Capability: "copywrite", Kind: cutgw.KindChat, Model: "mock-chat", Price: 0.5, Unit: cutgw.UnitCall, Tags: []string{"推荐"}, Default: true},
			{ID: "title.std", Name: "标题生成", Capability: "title", Kind: cutgw.KindChat, Model: "mock-chat", Price: 0.2, Unit: cutgw.UnitCall, Default: true},
			{ID: "translate.std", Name: "多语翻译", Capability: "translate", Kind: cutgw.KindChat, Model: "mock-chat", Price: 0.2, Unit: cutgw.UnitKChars, Default: true},
			{ID: "tts.std", Name: "情感配音", Capability: "tts", Kind: cutgw.KindSpeech, Model: "mock-tts", Price: 1, Unit: cutgw.UnitKChars, Tags: []string{"推荐"}, Default: true},
			{ID: "asr.pro", Name: "精准识别", Capability: "asr", Kind: cutgw.KindTranscription, Model: "mock-asr", Price: 0.3, Unit: cutgw.UnitMinute, Tags: []string{"推荐"}, Default: true},
			{ID: "cover.std", Name: "AI 封面", Capability: "cover", Kind: cutgw.KindImage, Model: "mock-img", Price: 0.5, Unit: cutgw.UnitImage, Default: true},
		} {
			rt.BaseURL, rt.APIKey, rt.Enabled = base, "sk-mock", true
			_, err := gw.Store().Upsert(rt)
			must(err)
		}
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
		var a struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&a)
		last := ""
		if n := len(a.Messages); n > 0 {
			last = a.Messages[n-1].Content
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
		writeJSON(w, 200, map[string]any{"text": strings.Join(lines, "，"), "duration": 6.0, "segments": segs})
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
