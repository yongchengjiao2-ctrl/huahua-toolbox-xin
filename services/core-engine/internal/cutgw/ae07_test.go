package cutgw

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Only text and JPEG pictures may reach a language model.
func onlyTextAndJPEG(t *testing.T, body []byte) {
	t.Helper()
	var v struct {
		Messages []struct {
			Content any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &v); err != nil || len(v.Messages) == 0 {
		t.Fatal(err)
	}
	for _, m := range v.Messages {
		parts, _ := m.Content.([]any)
		for _, p := range parts {
			part := p.(map[string]any)
			switch part["type"] {
			case "text":
			case "image_url":
				u := part["image_url"].(map[string]any)["url"].(string)
				raw, ok := strings.CutPrefix(u, "data:image/jpeg;base64,")
				data, err := base64.StdEncoding.DecodeString(raw)
				if !ok || err != nil {
					t.Fatal("不是 JPEG", u[:40])
				}
				if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
					t.Fatal(err)
				}
			default:
				t.Fatal("发出了别的内容", part["type"])
			}
		}
	}
	for _, bad := range []string{"input_audio", "video_url", "data:audio", "data:video", "image/png"} {
		if bytes.Contains(body, []byte(bad)) {
			t.Fatal(bad)
		}
	}
}

func agentFixture(t *testing.T, up http.HandlerFunc) (*Gateway, FrozenStep, FrozenTarget, []string) {
	t.Helper()
	e := newEnv(t)
	srv := httptest.NewTLSServer(up)
	t.Cleanup(srv.Close)
	e.gw.client = srv.Client()
	route, err := e.gw.store.Upsert(Route{ID: "agent", Kind: KindChat, Capability: "agent", BaseURL: srv.URL, Model: "m", Unit: UnitCall, Price: 1, Enabled: true, APIKey: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	step := FrozenStep{FeatureID: agentFeature, Prompt: "正文", Tools: []string{"get_project", "look_at_media", "get_frame"}}
	grant, err := step.AgentGrant(cutjob.AgentToolNames())
	if err != nil {
		t.Fatal(err)
	}
	return e.gw, step, FrozenTarget{Protocol: "chat", Route: route}, grant
}

func TestAgentSendsOnlyTextAndJPEG(t *testing.T) {
	var last []byte
	gw, step, target, grant := agentFixture(t, func(w http.ResponseWriter, r *http.Request) {
		last, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"好"}}]}`)
	})
	pic := cutjob.AgentImage{MIME: "image/png", Data: testPNG(t)}
	req := cutjob.AgentRequest{Task: "t", Seq: 2, Tools: grant, Input: cutjob.Input{Script: "剪"},
		Overview: &cutjob.AgentResult{Call: "overview", Text: "概览", Images: []cutjob.AgentImage{pic}},
		Rounds: []cutjob.AgentRound{{Calls: []cutjob.AgentCall{{ID: "c1_0", Name: "get_frame", Args: json.RawMessage(`{"at":1}`)}},
			Results: []cutjob.AgentResult{{Call: "c1_0", Text: `{"ok":true}`, Images: []cutjob.AgentImage{pic}}}}}}
	for _, mode := range []AgentMode{{}, {Plain: true}} {
		if _, _, _, _, err := gw.InvokeAgent(context.Background(), step, target, req, grant, nil, mode, &catalog.Attempt{}, func(cutjob.AgentDelta) {}); err != nil {
			t.Fatal(err)
		}
		if n := bytes.Count(last, []byte(`"image_url":{`)); n != 2 {
			t.Fatal("图片数量", n)
		}
		onlyTextAndJPEG(t, last)
	}
}

// A model which refuses tools is asked again in words, and its JSON drives the
// same whitelist.
func TestAgentWithoutToolCalling(t *testing.T) {
	answer := "```json\n{\"say\":\"我先看看\",\"calls\":[{\"name\":\"get_project\",\"args\":{}},{\"name\":\"export\",\"args\":{\"format\":\"mp4\"}}]}\n```"
	var bodies [][]byte
	gw, step, target, grant := agentFixture(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, b)
		if bytes.Contains(b, []byte(`"tools":`)) {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":{"message":"this model does not support function calling"}}`)
			return
		}
		raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
		_, _ = w.Write(raw)
	})
	req := cutjob.AgentRequest{Task: "t", Seq: 1, Tools: grant, Input: cutjob.Input{Script: "剪"}}
	ask := func(mode AgentMode) (cutjob.AgentTurn, AgentMemory, AgentMode, bool, error) {
		return gw.InvokeAgent(context.Background(), step, target, req, grant, nil, mode, &catalog.Attempt{}, func(d cutjob.AgentDelta) {
			if strings.Contains(d.Text, "{") {
				t.Fatal("把 JSON 显示给用户了", d.Text)
			}
		})
	}
	_, _, next, retry, _ := ask(AgentMode{Usage: true})
	if !retry || !next.Plain {
		t.Fatal("没有改用文字方式", next)
	}
	out, memory, _, _, err := ask(next)
	if err != nil || out.Text != "我先看看" || len(out.Calls) != 2 || !memory.Plain {
		t.Fatalf("%+v %v", out, err)
	}
	if out.Calls[0].Name != "get_project" || out.Calls[0].Problem != "" || out.Calls[1].Problem != cutjob.CallDenied {
		t.Fatalf("白名单没有生效 %+v", out.Calls)
	}
	if !bytes.Contains(bodies[len(bodies)-1], []byte("look_at_media")) {
		t.Fatal("没有把工具写给模型")
	}
	for text, want := range map[string]error{`{"say":"","calls":[{"name":"get_pro`: ErrAgentFormat, `{"calls":[]}`: ErrAgentFormat, "直接回答": nil, `{"calls":[{"tool":"get_project","arguments":"{}"}]}`: nil} {
		if _, _, err := plainReply(text); err != want {
			t.Fatal(text, err)
		}
	}
}

func TestSpeechMirror(t *testing.T) {
	e := newEnv(t)
	before := string(e.admin("GET", "/ai/catalog", nil, 200))
	e.admin("PUT", "/admin/speech", map[string]string{"mirror": "http://example.com"}, 400)
	e.admin("PUT", "/admin/speech", map[string]string{"mirror": "https://cdn.example.com/speech/"}, 200)
	if got := string(e.admin("GET", "/admin/speech", nil, 200)); !strings.Contains(got, `"mirror":"https://cdn.example.com/speech"`) || !strings.Contains(got, "sense-voice") {
		t.Fatal(got)
	}
	after := string(e.admin("GET", "/ai/catalog", nil, 200))
	if after == before || !strings.Contains(after, `"speechMirror":"https://cdn.example.com/speech"`) {
		t.Fatal(after)
	}
}

func TestModelProbe(t *testing.T) {
	e := newEnv(t)
	see, tools, stream := true, true, true
	e.gw.client = &http.Client{Transport: catalogTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.String() != "https://api.example.com/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer probe-key" {
			t.Error("请求不对", r.URL)
		}
		reply := func(code int, ctype, body string) (*http.Response, error) {
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {ctype}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		switch {
		case bytes.Contains(b, []byte("image_url")):
			onlyTextAndJPEG(t, b)
			if !see {
				return reply(200, "application/json", `{"choices":[{"message":{"content":"看不到"}}]}`)
			}
			var v struct {
				Messages []struct {
					Content []struct{ Image_url struct{ URL string } }
				}
			}
			_ = json.Unmarshal(b, &v)
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(v.Messages[0].Content[1].Image_url.URL, "data:image/jpeg;base64,"))
			img, err := jpeg.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Error(err)
			}
			r, g, b, _ := img.At(40, 40).RGBA()
			name := "红色"
			switch {
			case r > 0x8000 && g > 0x8000:
				name = "黄色"
			case g > r && g > b:
				name = "绿色"
			case b > r:
				name = "蓝色"
			}
			return reply(200, "application/json", `{"choices":[{"message":{"content":"`+name+`"}}]}`)
		case bytes.Contains(b, []byte(`"tools"`)):
			if !tools {
				return reply(400, "application/json", `{"error":"tools unsupported at https://secret.example sk-abc"}`)
			}
			return reply(200, "application/json", `{"choices":[{"message":{"tool_calls":[{"id":"1","type":"function","function":{"name":"report_length","arguments":"{\"seconds\":7}"}}]}}]}`)
		}
		if !stream {
			return reply(200, "application/json", `{"choices":[{"message":{"content":"1 2 3"}}]}`)
		}
		return reply(200, "text/event-stream; charset=utf-8", "data: {}\n\ndata: [DONE]\n\n")
	})}
	model := map[string]any{"id": "eye", "displayName": "小眼睛", "kind": "text", "protocol": "chat", "capability": "agent", "basePrice": 1, "multiplier": 1, "parameters": map[string]any{}, "isDefault": false}
	channel := map[string]any{"id": "main", "name": "我的", "baseUrl": "https://api.example.com/v1", "directory": "manual", "headers": map[string]any{}, "models": []any{model}, "rev": 0, "credential": "probe-key"}
	path := "/admin/channels/main/probe"
	e.admin("POST", path, map[string]string{"model": "eye"}, 404)
	e.admin("PUT", "/admin/channels", channel, 200)
	probe := func() (v modelProbe) {
		t.Helper()
		raw := e.admin("POST", path, map[string]string{"model": "eye"}, 200)
		if err := json.Unmarshal(raw, &v); err != nil || strings.Contains(string(raw), "secret.example") {
			t.Fatal(err, string(raw))
		}
		return
	}
	if v := probe(); !v.Vision.OK || !v.Tools.OK || !v.Stream.OK {
		t.Fatalf("%+v", v)
	}
	load := func() channelFile {
		d, err := readChannels(e.gw.store.path[:len(e.gw.store.path)-len("routes.json")] + "channels.json")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if err := load().blindModel("main", "eye"); err != nil {
		t.Fatal(err)
	}
	see, tools, stream = false, false, false
	if v := probe(); v.Vision.OK || !v.Vision.Known || v.Tools.OK || !v.Tools.Known || v.Stream.OK || !v.Stream.Known {
		t.Fatalf("%+v", v)
	}
	if err := load().blindModel("main", "eye"); err == nil || !strings.Contains(err.Error(), "小眼睛") {
		t.Fatal("不能看图的模型没有拦住", err)
	}
	if got := string(e.admin("GET", "/admin/channels", nil, 200)); !strings.Contains(got, `"main/eye"`) {
		t.Fatal("结果没有给后台")
	}
	// A new key may belong to another account: the old result no longer counts.
	channel["rev"], channel["credential"] = 1, "other-key"
	e.admin("PUT", "/admin/channels", channel, 200)
	if err := load().blindModel("main", "eye"); err != nil {
		t.Fatal("换了密钥，旧结果还在用", err)
	}
}
