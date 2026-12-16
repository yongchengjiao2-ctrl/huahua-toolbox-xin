package cutgw

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var routeID = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,80}$`)
var timestamp = regexp.MustCompile(`targetUs=([0-9]+)`)

func allowedChat(rt Route, body map[string]any, msgs []any) bool {
	if stream, _ := body["stream"].(bool); stream {
		return false
	}
	if n, ok := body["n"]; ok && n != float64(1) {
		return false
	}
	for k := range body {
		switch k {
		case "messages", "model", "temperature", "top_p", "max_tokens", "stream", "tools", "tool_choice", "n", "response_format":
		default:
			return false
		}
	}
	if limit, ok := body["max_tokens"].(float64); !ok || limit <= 0 || limit > 4096 {
		body["max_tokens"] = 4096
	}
	for _, item := range msgs {
		msg, _ := item.(map[string]any)
		if msg == nil {
			return false
		}
		if msg["content"] == nil || msg["content"] == "" {
			continue
		}
		if _, ok := msg["content"].(string); ok {
			continue
		}
		parts, ok := msg["content"].([]any)
		if !ok {
			return false
		}
		for _, v := range parts {
			part, _ := v.(map[string]any)
			if part["type"] == "text" {
				continue
			}
			if rt.Capability != "vision" || part["type"] != "image_url" {
				return false
			}
			img, _ := part["image_url"].(map[string]any)
			url, _ := img["url"].(string)
			if !strings.HasPrefix(url, "data:image/") {
				return false
			}
		}
	}
	return rt.Capability != "vision" || rt.Unit == UnitImage && messagesImages(msgs) > 0
}
func validChatReply(b []byte) bool {
	var a struct {
		Choices []struct {
			Message struct {
				Content   string
				ToolCalls []json.RawMessage `json:"tool_calls"`
			}
		}
	}
	if json.Unmarshal(b, &a) != nil || len(a.Choices) == 0 {
		return false
	}
	m := a.Choices[0].Message
	return strings.TrimSpace(m.Content) != "" || len(m.ToolCalls) > 0
}
func previewResponse(rt Route, b []byte) *http.Response {
	text := "【本机计费演示】已通过花花网关，未请求外部推理。"
	if rt.Capability == "vision" {
		text = "[]"
		if m := timestamp.FindSubmatch(b); len(m) > 1 {
			text = `[{"targetUs":` + string(m[1]) + `,"query":"脚步","reason":"模拟事件，仅供计费测试"}]`
		}
	}
	out, _ := json.Marshal(map[string]any{"model": rt.ID, "choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": text}}}})
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(out))}
}
func (g *Gateway) usageFile() string {
	return filepath.Join(filepath.Dir(g.store.path), "connector-usage.jsonl")
}
func (g *Gateway) logUsage(rt Route, units float64, c *charge) {
	g.usageMu.Lock()
	defer g.usageMu.Unlock()
	f, err := os.OpenFile(g.usageFile(), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	amount := c.reserved
	if c.status == "已退款" {
		amount = 0
	}
	status := c.status
	if g.opt.Preview {
		status = "模拟 · " + status
	}
	_ = json.NewEncoder(f).Encode(map[string]any{"time": time.Now().UTC().Format(time.RFC3339), "route": rt.ID, "units": units, "points": points(amount), "status": status, "simulated": g.opt.Preview})
}
func (g *Gateway) usage() []json.RawMessage {
	g.usageMu.Lock()
	defer g.usageMu.Unlock()
	rows := []json.RawMessage{}
	f, err := os.Open(g.usageFile())
	if err != nil {
		return rows
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > 1<<20 {
		_, _ = f.Seek(-(1 << 20), io.SeekEnd)
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if json.Valid(sc.Bytes()) {
			rows = append(rows, json.RawMessage(bytes.Clone(sc.Bytes())))
		}
	}
	if len(rows) > 200 {
		rows = rows[len(rows)-200:]
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows
}
func (g *Gateway) connectors(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(msg string) { apiError(w, 400, "invalid_connector", msg) }
	r.Body = http.MaxBytesReader(w, r.Body, 32768)
	switch {
	case p == "/connectors/usage" && r.Method == "GET":
		writeJSON(w, 200, map[string]any{"items": g.usage()})
	case p == "/connectors" && r.Method == "GET":
		items := []Route{}
		for _, rt := range g.store.Routes() {
			if rt.Provider == "a6" {
				items = append(items, rt)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items, "site": a6Base, "preview": g.opt.Preview, "locked": g.opt.Locked})
	case p == "/connectors" && r.Method == "PUT":
		var a Route
		if json.NewDecoder(r.Body).Decode(&a) != nil || a.ID == "." || a.ID == ".." || !routeID.MatchString(a.ID) || !a6Name.MatchString(a.Model) || strings.TrimSpace(a.Name) == "" || len(a.Name) > 160 || strings.ContainsAny(a.APIKey, " \n\r\t") {
			fail("请检查模型、名称、ID 和密钥格式")
			return
		}
		if g.opt.Locked && (a.APIKey != "" || a.Enabled) {
			fail("免扣费阶段仅可保存停用且无密钥的草稿")
			return
		}
		if g.opt.Locked {
			a.Default = false
		}
		switch a.Capability {
		case "vision":
			a.Unit = UnitImage
		case "title", "copywrite", "translate", "agent":
			a.Unit = UnitCall
		default:
			fail("不支持的能力")
			return
		}
		a.BaseURL = a6Base
		a.Kind = KindChat
		a.Provider = "a6"
		a.HasKey = false
		a.Tags = nil
		if g.opt.Preview {
			a.Tags = []string{"模拟"}
		}
		if !g.opt.Preview && a.Enabled && a.APIKey == "" {
			found := false
			for _, old := range g.store.Routes() {
				if old.ID == a.ID && old.Provider == "a6" && old.HasKey {
					found = true
				}
			}
			if !found {
				fail("正式启用需要先录入后台密钥")
				return
			}
		}
		v, err := g.store.Upsert(a)
		if err != nil {
			fail(err.Error())
			return
		}
		writeJSON(w, 200, v)
	case p == "/connectors/check" && r.Method == "POST":
		var a struct{ ID string }
		if json.NewDecoder(r.Body).Decode(&a) != nil {
			fail("请求无效")
			return
		}
		var c a6Config
		if g.opt.Locked && a.ID != "" {
			fail("仅允许公开连接检测")
			return
		}
		if a.ID != "" {
			g.store.mu.RLock()
			for _, rt := range g.store.routes {
				if rt.ID == a.ID && rt.Provider == "a6" && rt.BaseURL == a6Base {
					c.Key, _ = g.store.open(rt.APIKey)
				}
			}
			g.store.mu.RUnlock()
			if c.Key == "" {
				fail("此连接未保存有效密钥")
				return
			}
		}
		client := a6Client()
		if g.opt.Client != nil {
			client.Transport = g.opt.Client.Transport
		}
		client.Timeout = 18 * time.Second
		result, err := a6Models(r.Context(), client, c)
		if err != nil {
			fail(err.Error())
			return
		}
		writeJSON(w, 200, result)
	case strings.HasPrefix(p, "/connectors/") && r.Method == "DELETE":
		id := strings.TrimPrefix(p, "/connectors/")
		for _, rt := range g.store.Routes() {
			if rt.ID == id && rt.Provider == "a6" {
				if err := g.store.Delete(id); err != nil {
					fail(err.Error())
					return
				}
				writeJSON(w, 200, map[string]bool{"ok": true})
				return
			}
		}
		fail("连接不存在")
	default:
		apiError(w, 404, "not_found", "没有这个接口")
	}
}
