package cutgw

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/membership"
)

const upKey = "sk-upstream-secret-123"

type env struct {
	t    *testing.T
	srv  *httptest.Server
	up   *httptest.Server
	mem  *membership.Engine
	gw   *Gateway
	dir  string
	fail int // 上游返回的错误码，0 = 正常
	wait chan struct{}
	last map[string]any
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, dir: t.TempDir()}
	e.up = httptest.NewServer(http.HandlerFunc(e.upstream))
	t.Cleanup(e.up.Close)
	mem, err := membership.NewEngine(filepath.Join(e.dir, "mem"))
	if err != nil {
		t.Fatal(err)
	}
	e.mem = mem
	if _, err := mem.AdminGrantUserCredits("alice", 10, 0, "test", "admin"); err != nil {
		t.Fatal(err)
	}
	st, err := NewStore(e.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	e.gw = New(st, RouteOptions{
		Billing: MembershipBilling{E: mem},
		ResolveUser: func(r *http.Request) (string, bool, bool) {
			switch r.Header.Get("Authorization") {
			case "Bearer alice":
				return "alice", false, true
			case "Bearer admin":
				return "admin", true, true
			case "Bearer poor":
				return "poor", false, true
			}
			return "", false, false
		},
	})
	mux := http.NewServeMux()
	e.gw.RegisterRoutes(mux)
	e.srv = httptest.NewServer(mux)
	t.Cleanup(e.srv.Close)
	for _, rt := range []Route{
		{ID: "copy.std", Name: "爆款文案", Capability: "copywrite", Kind: KindChat, Model: "up-chat", Price: 0.5, Unit: UnitCall, Enabled: true, Default: true},
		{ID: "tts.std", Name: "情感配音", Capability: "tts", Kind: KindSpeech, Model: "up-tts", Voice: "nova", Price: 1, Unit: UnitKChars, Enabled: true},
		{ID: "asr.pro", Name: "精准识别", Capability: "asr", Kind: KindTranscription, Model: "up-asr", Price: 0.3, Unit: UnitMinute, Enabled: true},
		{ID: "cover.std", Name: "AI 封面", Capability: "cover", Kind: KindImage, Model: "up-img", Price: 0.5, Unit: UnitImage, Enabled: true},
	} {
		rt.BaseURL, rt.APIKey = e.up.URL+"/v1", upKey
		e.admin("PUT", "/admin/routes", rt, 200)
	}
	return e
}

func (e *env) upstream(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+upKey {
		w.WriteHeader(401)
		return
	}
	if e.wait != nil {
		select {
		case <-e.wait:
		case <-r.Context().Done():
			return
		}
	}
	if e.fail != 0 {
		w.WriteHeader(e.fail)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key sk-upstream-secret-123 at https://x"}}`))
		return
	}
	switch r.URL.Path {
	case "/v1/chat/completions":
		_ = json.NewDecoder(r.Body).Decode(&e.last)
		if e.last["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"model":"up-chat","choices":[{"delta":{"content":"你好"}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		_, _ = io.WriteString(w, `{"id":"x","model":"up-chat","choices":[{"message":{"role":"assistant","content":"爆款！"}}]}`)
	case "/v1/audio/speech":
		_ = json.NewDecoder(r.Body).Decode(&e.last)
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("ID3fakeaudio"))
	case "/v1/audio/transcriptions":
		_ = r.ParseMultipartForm(1 << 20)
		e.last = map[string]any{"model": r.FormValue("model"), "response_format": r.FormValue("response_format")}
		_, _ = io.WriteString(w, `{"text":"大家好","duration":150,"segments":[{"start":0,"end":1.5,"text":"大家好"}]}`)
	case "/v1/images/generations":
		_ = json.NewDecoder(r.Body).Decode(&e.last)
		_, _ = io.WriteString(w, `{"data":[{"url":"https://img/1.png"},{"url":"https://img/2.png"}]}`)
	default:
		w.WriteHeader(404)
	}
}

func (e *env) do(method, path, user, ctype string, body io.Reader) (*http.Response, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+Prefix+path, body)
	if user != "" {
		req.Header.Set("Authorization", "Bearer "+user)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (e *env) post(path, user string, v any) (*http.Response, []byte) {
	b, _ := json.Marshal(v)
	return e.do("POST", path, user, "application/json", bytes.NewReader(b))
}

func (e *env) admin(method, path string, v any, want int) []byte {
	e.t.Helper()
	var body io.Reader
	if v != nil {
		b, _ := json.Marshal(v)
		body = bytes.NewReader(b)
	}
	resp, b := e.do(method, path, "admin", "application/json", body)
	if resp.StatusCode != want {
		e.t.Fatalf("%s %s = %d %s", method, path, resp.StatusCode, b)
	}
	return b
}

func (e *env) balance() float64 {
	st, _, _, _ := e.mem.GetState("alice")
	return points(st.TotalAvailableMicros())
}

func near(a, b float64) bool { return a-b < 1e-6 && b-a < 1e-6 }

func TestChatChargesPerCall(t *testing.T) {
	e := newEnv(t)
	start := e.balance()
	resp, b := e.post("/v1/chat/completions", "alice", map[string]any{"model": "copy.std", "messages": []any{map[string]any{"role": "user", "content": "写文案"}}})
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if e.last["model"] != "up-chat" {
		t.Fatalf("上游模型没替换: %v", e.last["model"])
	}
	if strings.Contains(string(b), "up-chat") || !strings.Contains(string(b), `"model":"copy.std"`) {
		t.Fatalf("返回里泄露上游模型: %s", b)
	}
	if got := e.balance(); !near(start-got, 0.5) {
		t.Fatalf("应扣 0.5，实扣 %v", start-got)
	}
	if resp.Header.Get("X-Huahua-Charged") != "0.5" || resp.Header.Get("X-Huahua-Balance") == "" {
		t.Fatalf("扣费头不对: %v", resp.Header)
	}

	// 不填 model → 默认服务；流式
	resp, b = e.post("/v1/chat/completions", "alice", map[string]any{"stream": true, "messages": []any{map[string]any{"role": "user", "content": "hi"}}})
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"model":"copy.std"`) || !strings.Contains(string(b), "[DONE]") {
		t.Fatalf("流式: %d %s", resp.StatusCode, b)
	}
	if got := e.balance(); !near(start-got, 1) {
		t.Fatalf("两次应扣 1，实扣 %v", start-got)
	}
}

func TestUpstreamFailureRefunds(t *testing.T) {
	e := newEnv(t)
	start := e.balance()
	for _, code := range []int{500, 401, 400} {
		e.fail = code
		resp, b := e.post("/v1/chat/completions", "alice", map[string]any{"messages": []any{map[string]any{"role": "user", "content": "x"}}})
		if resp.StatusCode == 200 {
			t.Fatalf("应失败")
		}
		if strings.Contains(string(b), upKey) || strings.Contains(string(b), e.up.URL) || strings.Contains(string(b), "https://x") {
			t.Fatalf("错误里泄露了 Key / 地址: %s", b)
		}
		if !strings.Contains(string(b), "积分已退回") {
			t.Fatalf("没提示退款: %s", b)
		}
	}
	if got := e.balance(); !near(got, start) {
		t.Fatalf("失败后余额应不变: %v → %v", start, got)
	}
}

func TestCancelRefunds(t *testing.T) {
	e := newEnv(t)
	start := e.balance()
	e.wait = make(chan struct{})
	defer close(e.wait)
	ctx, cancel := context.WithCancel(context.Background())
	b, _ := json.Marshal(map[string]any{"model": "tts.std", "input": "你好"})
	req, _ := http.NewRequestWithContext(ctx, "POST", e.srv.URL+Prefix+"/v1/audio/speech", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer alice")
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	if _, err := http.DefaultClient.Do(req); err == nil {
		t.Fatal("应被取消")
	}
	// 等网关处理完取消
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, _, _, _ := e.mem.GetState("alice")
		if st.ReservedMicros == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := e.balance(); !near(got, start) {
		t.Fatalf("取消后应全额退回: %v → %v", start, got)
	}
}

func TestInsufficientPoints(t *testing.T) {
	e := newEnv(t)
	resp, b := e.post("/v1/chat/completions", "poor", map[string]any{"messages": []any{map[string]any{"role": "user", "content": "x"}}})
	if resp.StatusCode != 402 || !strings.Contains(string(b), "insufficient_quota") {
		t.Fatalf("应 402: %d %s", resp.StatusCode, b)
	}
	if e.last != nil {
		t.Fatal("积分不足时不应调用上游")
	}
	if resp, _ := e.post("/v1/chat/completions", "", map[string]any{}); resp.StatusCode != 401 {
		t.Fatalf("未登录应 401: %d", resp.StatusCode)
	}
}

func TestSpeechByKChars(t *testing.T) {
	e := newEnv(t)
	start := e.balance()
	resp, b := e.post("/v1/audio/speech", "alice", map[string]any{"model": "tts.std", "input": strings.Repeat("字", 1500)})
	if resp.StatusCode != 200 || string(b) != "ID3fakeaudio" || resp.Header.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if e.last["voice"] != "nova" || e.last["model"] != "up-tts" {
		t.Fatalf("默认音色 / 模型没带上: %v", e.last)
	}
	if got := e.balance(); !near(start-got, 2) {
		t.Fatalf("1500 字应按 2 千字扣 2，实扣 %v", start-got)
	}
}

func TestTranscriptionByActualMinutes(t *testing.T) {
	e := newEnv(t)
	start := e.balance()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "a.wav")
	_, _ = fw.Write([]byte("RIFFfake"))
	_ = mw.WriteField("model", "asr.pro")
	_ = mw.WriteField("duration", "30") // 客户端说 30 秒，上游实际 150 秒
	_ = mw.Close()
	resp, b := e.do("POST", "/v1/audio/transcriptions", "alice", mw.FormDataContentType(), &buf)
	if resp.StatusCode != 200 || string(b) != `{"text":"大家好"}` {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if e.last["response_format"] != "verbose_json" || e.last["model"] != "up-asr" {
		t.Fatalf("上游参数: %v", e.last)
	}
	if got := e.balance(); !near(start-got, 0.9) {
		t.Fatalf("150 秒应按 3 分钟扣 0.9，实扣 %v", start-got)
	}
}

func TestImagesPerImage(t *testing.T) {
	e := newEnv(t)
	start := e.balance()
	resp, b := e.post("/v1/images/generations", "alice", map[string]any{"prompt": "猫", "n": 2})
	if resp.StatusCode != 200 || !strings.Contains(string(b), "img/2.png") {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if got := e.balance(); !near(start-got, 1) {
		t.Fatalf("2 张应扣 1，实扣 %v", start-got)
	}
}

func TestAdminAndCatalog(t *testing.T) {
	e := newEnv(t)
	if resp, _ := e.do("GET", "/admin/routes", "alice", "", nil); resp.StatusCode != 403 {
		t.Fatalf("普通用户不应能看后台: %d", resp.StatusCode)
	}
	b := e.admin("GET", "/admin/routes", nil, 200)
	if strings.Contains(string(b), upKey) || !strings.Contains(string(b), `"hasKey":true`) {
		t.Fatalf("后台列表不应返回 Key: %s", b)
	}
	raw, _ := os.ReadFile(filepath.Join(e.dir, "cut-gateway", "routes.json"))
	if strings.Contains(string(raw), upKey) || !strings.Contains(string(raw), "enc:") {
		t.Fatal("Key 应加密存盘")
	}
	// 改价不填 Key → 保留原 Key
	e.admin("PUT", "/admin/routes", Route{ID: "copy.std", Name: "爆款文案", Capability: "copywrite", Kind: KindChat, BaseURL: e.up.URL + "/v1", Model: "up-chat", Price: 2, Unit: UnitCall, Enabled: true}, 200)
	start := e.balance()
	if resp, b := e.post("/v1/chat/completions", "alice", map[string]any{"model": "copy.std", "messages": []any{map[string]any{"content": "x"}}}); resp.StatusCode != 200 {
		t.Fatalf("改价后调用失败: %s", b)
	}
	if got := e.balance(); !near(start-got, 2) {
		t.Fatalf("新价 2，实扣 %v", start-got)
	}

	resp, b := e.do("GET", "/ai/catalog", "", "", nil)
	if resp.StatusCode != 200 || strings.Contains(string(b), e.up.URL) || strings.Contains(string(b), "up-chat") {
		t.Fatalf("目录: %s", b)
	}
	var cat struct {
		Capabilities []struct {
			ID       string `json:"id"`
			Services []struct {
				ID    string  `json:"id"`
				Price float64 `json:"price"`
			} `json:"services"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(b, &cat)
	if len(cat.Capabilities) != 4 || cat.Capabilities[0].ID != "copywrite" || cat.Capabilities[0].Services[0].Price != 2 {
		t.Fatalf("目录内容: %s", b)
	}
	e.admin("DELETE", "/admin/routes/cover.std", nil, 200)
	if resp, _ := e.post("/v1/images/generations", "alice", map[string]any{"prompt": "x"}); resp.StatusCode != 404 {
		t.Fatalf("删除后应不可用: %d", resp.StatusCode)
	}
}

func TestVisionPerImage(t *testing.T) {
	e := newEnv(t)
	rt := Route{ID: "vision.std", Name: "镜头描述", Capability: "vision", Kind: KindChat, Model: "up-vl", Price: 0.05, Unit: UnitImage, Enabled: true,
		BaseURL: e.up.URL + "/v1", APIKey: upKey}
	e.admin("PUT", "/admin/routes", rt, 200)
	start := e.balance()
	img := map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64,AAAA"}}
	resp, b := e.post("/v1/chat/completions", "alice", map[string]any{"model": "vision.std", "messages": []any{
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "描述这些截图"}, img, img, img}}}})
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if e.last["model"] != "up-vl" {
		t.Fatalf("上游模型: %v", e.last["model"])
	}
	if got := e.balance(); !near(start-got, 0.15) {
		t.Fatalf("3 张应扣 0.15，实扣 %v", start-got)
	}
	var cat struct {
		Capabilities []struct {
			ID       string
			Services []struct{ ID string }
		}
	}
	_ = json.Unmarshal(e.admin("GET", "/ai/catalog", nil, 200), &cat)
	found := false
	for _, c := range cat.Capabilities {
		found = found || (c.ID == "vision" && len(c.Services) == 1 && c.Services[0].ID == "vision.std")
	}
	if !found {
		t.Fatalf("目录里没有画面理解: %+v", cat)
	}
}

// 对话改片按轮计费：同一个 X-Huahua-Turn 只扣第一次；换一轮再扣；不带轮次的每次都扣。
func TestAgentPerTurn(t *testing.T) {
	e := newEnv(t)
	rt := Route{ID: "agent.std", Name: "花花大脑", Capability: "agent", Kind: KindChat, Model: "up-agent", Price: 1, Unit: UnitCall, Enabled: true,
		BaseURL: e.up.URL + "/v1", APIKey: upKey}
	e.admin("PUT", "/admin/routes", rt, 200)
	send := func(turn string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"model": "agent.std", "messages": []any{map[string]any{"role": "user", "content": "第三段换成海边"}}})
		req, _ := http.NewRequest("POST", e.srv.URL+Prefix+"/v1/chat/completions", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer alice")
		req.Header.Set("Content-Type", "application/json")
		if turn != "" {
			req.Header.Set("X-Huahua-Turn", turn)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("状态 %d", resp.StatusCode)
		}
	}
	start := e.balance()
	for i := 0; i < 4; i++ {
		send("turn-1")
	}
	if got := start - e.balance(); !near(got, 1) {
		t.Fatalf("同一轮 4 次调用应只扣 1，实扣 %v", got)
	}
	send("turn-2")
	send("")
	if got := start - e.balance(); !near(got, 3) {
		t.Fatalf("新一轮和不带轮次的应各扣 1，累计 %v", got)
	}
	// 不指定服务的普通对话不会落到「对话改片」上
	if r, _, err := e.gw.Store().Resolve(KindChat, ""); err == nil && r.Capability == "agent" {
		t.Fatal("默认对话落到了对话改片")
	}
}
