package yingce

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func hc13Turn(t *testing.T, messages string) *rehearsalAgentTurn {
	t.Helper()
	var payload map[string]any
	raw := `{"tools":[{"function":{"name":"canvas_get_state"}},{"function":{"name":"canvas_apply_ops"}},{"function":{"name":"model_list"}},{"function":{"name":"generate_media"}},{"function":{"name":"memory_update"}}],"messages":` + messages + `}`
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	turn, ok := parseRehearsalAgentTurn(payload)
	if !ok {
		t.Fatal("带 tools 的请求应识别为 Agent")
	}
	return turn
}

func TestHC13RehearsalAgentScript(t *testing.T) {
	if _, ok := parseRehearsalAgentTurn(map[string]any{"messages": []any{}}); ok {
		t.Fatal("没有 tools 的普通对话不该走 Agent 剧本")
	}
	user := `{"role":"user","content":[{"type":"text","text":"在画布上加一张便签，写「雨夜城门」"}]}`
	if call := hc13Turn(t, `[`+user+`]`).next(); call == nil || call.Name != "canvas_get_state" {
		t.Fatalf("写画布前应先读画布：%+v", call)
	}
	read := `{"role":"assistant","tool_calls":[{"id":"c1","function":{"name":"canvas_get_state","arguments":"{}"}}]},{"role":"tool","tool_call_id":"c1","content":"{\"canvasSnapshotHash\":\"0123456789abcdef0123\"}"}`
	call := hc13Turn(t, `[`+user+`,`+read+`]`).next()
	raw, _ := json.Marshal(call)
	if call == nil || call.Name != "canvas_apply_ops" || !strings.Contains(string(raw), "0123456789abcdef0123") || !strings.Contains(string(raw), "雨夜城门") {
		t.Fatalf("应带快照写入便签：%s", raw)
	}
	resumed := hc13Turn(t, `[`+user+`,`+read+`,{"role":"user","content":"用户已批准刚才等待审批的操作，已执行完成"}]`)
	if call := resumed.next(); call != nil {
		t.Fatalf("审批恢复后不该重复动手：%+v", call)
	}
	looked := hc13Turn(t, `[{"role":"user","content":"看看画布上有什么"},{"role":"assistant","tool_calls":[{"id":"c3","function":{"name":"canvas_get_state","arguments":"{}"}}]},{"role":"tool","tool_call_id":"c3","content":"{}"},{"role":"user","content":[{"type":"text","text":"上一步 canvas_inspect_image 读取到的画布素材画面，生成图片"},{"type":"image_url"}]}]`)
	if call := looked.next(); call != nil || looked.images != 1 || looked.prompt != "看看画布上有什么" {
		t.Fatalf("引擎补发的画面不是新要求：%+v prompt=%q", call, looked.prompt)
	}
	list := `{"role":"assistant","tool_calls":[{"id":"c2","function":{"name":"model_list","arguments":"{}"}}]},{"role":"tool","tool_call_id":"c2","content":"{\"models\":[{\"selection\":{\"channelId\":\"C\",\"channelModelKey\":\"gpt-image-1\"}}]}"}`
	call = hc13Turn(t, `[{"role":"user","content":"生成一张图"},`+list+`]`).next()
	if call == nil || call.Name != "generate_media" || call.Args["channelId"] != "C" || call.Args["channelModelKey"] != "gpt-image-1" {
		t.Fatalf("应按目录里的 selection 生成：%+v", call)
	}
}

func TestHC13RehearsalAgentStream(t *testing.T) {
	rec := httptest.NewRecorder()
	writeRehearsalAgentStep(rec, httptest.NewRequest("POST", "/", nil), []byte(`{}`), hc13Turn(t, `[{"role":"user","content":"记住我喜欢写实"}]`), "r", "gpt-4.1", true)
	body := rec.Body.String()
	if !strings.Contains(body, `"finish_reason":"tool_calls"`) || !strings.Contains(body, "memory_update") || !strings.Contains(body, `"usage"`) || !strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Fatalf("流式格式不对：%s", body)
	}
}
