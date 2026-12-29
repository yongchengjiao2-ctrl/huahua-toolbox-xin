package yingce

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 画布 Agent 带图提问：网关把图片交给上游时，data URL 与外网地址原样，引擎签发的本机素材内联，其余本机地址不抓取。
func TestHC13ChatImagesReachUpstream(t *testing.T) {
	env := newHC06Env(t, "")
	var got map[string]any
	calls := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		got = nil
		_ = json.Unmarshal(raw, &got)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "看到了"}}}})
	}))
	defer up.Close()
	if _, err := env.ch.SaveChannel("local-admin", true, SaveChannelInput{
		Scope: ScopeSystem, Name: "HC13 文本上游", ProviderID: "openai-chat-completions", BaseURL: up.URL, DefaultModel: "gpt-4.1",
		ExecutionMode: "upstream", Enabled: true, Credentials: map[string]string{"apiKey": "sk-hc13"},
	}); err != nil {
		t.Fatal(err)
	}
	var foreignHits int
	foreign := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { foreignHits++ }))
	defer foreign.Close()
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/public/resources/gone/file" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("PNG-frame"))
	}))
	defer engine.Close()
	SetTrustedMediaHosts(strings.TrimPrefix(engine.URL, "http://"))
	defer SetTrustedMediaHosts()

	ask := func(urls ...string) (int, map[string]any) {
		parts := []any{map[string]any{"type": "text", "text": "图里有什么"}}
		for _, u := range urls {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": u, "detail": "high"}})
		}
		status, out, _ := env.call(http.MethodPost, "/v1/chat/completions", "local-admin", map[string]any{
			"model": "gpt-4.1", "messages": []any{map[string]any{"role": "user", "content": parts}},
			"tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "canvas_get_state"}}},
		})
		return status, out
	}
	status, out := ask("data:image/png;base64,QUJD", "https://cdn.example.com/a.png", engine.URL+"/api/public/resources/r1/file?signature=s", foreign.URL+"/api/public/resources/x/file")
	if status != http.StatusOK || calls != 1 {
		t.Fatalf("status=%d calls=%d %v", status, calls, out)
	}
	content := got["messages"].([]any)[0].(map[string]any)["content"].([]any)
	want := []string{"data:image/png;base64,QUJD", "https://cdn.example.com/a.png", "data:image/png;base64,UE5HLWZyYW1l", foreign.URL + "/api/public/resources/x/file"}
	for i, w := range want {
		image := content[i+1].(map[string]any)["image_url"].(map[string]any)
		if image["url"] != w || image["detail"] != "high" {
			t.Errorf("第 %d 张图：%v，应为 %s", i+1, image, w)
		}
	}
	if foreignHits != 0 {
		t.Error("没登记的本机地址不该被抓取")
	}
	if tools, _ := got["tools"].([]any); len(tools) != 1 {
		t.Errorf("tools 应原样转发：%v", got["tools"])
	}
	if status, _ := ask(engine.URL + "/api/public/resources/gone/file"); status != http.StatusBadRequest || calls != 1 {
		t.Errorf("本机素材读不到时应在扣费和调用上游之前报错：status=%d calls=%d", status, calls)
	}
}
