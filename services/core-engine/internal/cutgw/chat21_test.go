package cutgw

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestChat21PromptAndGuard(t *testing.T) {
	in := cutjob.Input{Sources: []cutjob.Source{{ID: "v", Kind: "video", Duration: 4000000}}, Clips: []cutjob.Clip{{ID: "c", Kind: "video", Duration: 4000000}}}
	for _, tc := range []struct {
		cmd  string
		want error
	}{
		{"为我增加一个背景音乐", ErrAgentAudio},
		{"为我增加 5 条音效 从本地音效库中", ErrAgentLibrary},
		{"给选中的片段调整音量", ErrAgentTarget},
		{"为我增加一个背景音乐字幕", nil},
		{"把音量调低", nil},
		{"增加背景音乐的音量", nil},
	} {
		b, _ := json.Marshal(agentTurn{Instruction: tc.cmd, Script: "PRIVATE_HISTORY"})
		in.Script = string(b)
		if got := CheckAgentTurn(in); got != tc.want {
			t.Fatalf("%q: %v", tc.cmd, got)
		}
	}
	in.Sources = append(in.Sources, cutjob.Source{ID: "aud", Kind: "audio", Duration: 3000000})
	in.Script = "为我增加 5 条音效 从本地音效库中"
	if CheckAgentTurn(in) != ErrAgentLibrary {
		t.Fatal("library request leaked to upstream")
	}
	in.Script = "添加已导入的音效"
	if CheckAgentTurn(in) != nil {
		t.Fatal("explicit imported source unavailable")
	}
	body := string(frozenChat(FrozenStep{FeatureID: "cut.agent"}, FrozenTarget{Protocol: "chat"}, in, []string{"PRIVATE_HISTORY"}))
	if strings.Contains(body, "PRIVATE_HISTORY") || !strings.Contains(body, "独立素材") || !strings.Contains(body, "unsupported") {
		t.Fatal("prompt or capability guide")
	}
}

func TestChat21ActionIssues(t *testing.T) {
	in := cutjob.Input{Script: "调整", Sources: []cutjob.Source{{ID: "v", Kind: "video", Duration: 4000000}}, Clips: []cutjob.Clip{{ID: "c", Kind: "video", Duration: 4000000}}}
	for _, tc := range []struct {
		args string
		want error
	}{
		{`{"actions":[{"kind":"music","mediaId":"v","durationUs":1000000}]}`, ErrAgentAudio},
		{`{"actions":[{"kind":"sfx","mediaId":"fake","durationUs":1000000}]}`, ErrAgentAudio},
		{`{"actions":[{"kind":"trim","clipId":"missing","atUs":1}]}`, ErrAgentTarget},
		{`{"actions":[{"kind":"subtitle","clipId":"c","text":"abc"}]}`, ErrAgentTarget},
		{`{"actions":[{"kind":"split","clipId":"c","atUs":4000000}]}`, ErrAgentTime},
		{`{"actions":[{"kind":"split","clipId":"c","atUs":1},{"kind":"split","clipId":"c","atUs":2}]}`, ErrAgentTime},
		{`{"actions":[{"kind":"crop","clipId":"c"}]}`, ErrAgentUnsupported},
		{`{"actions":[{"kind":"delete","clipId":"c"}]}`, ErrAgentConflict},
		{`{"actions":[],"reason":"unsupported"}`, ErrAgentUnsupported},
		{`{"actions":[],"reason":"target"}`, ErrAgentTarget},
		{`{"actions":[],"reason":"time"}`, ErrAgentTime},
		{`{"actions":[],"reason":"audio"}`, ErrAgentAudio},
		{`{"actions":[],"reason":"PRIVATE"}`, ErrFrozenResponse},
		{`{"actions":[{"kind":"split","clipId":"c","atUs":1}],"reason":"target"}`, ErrAgentAction},
		{`{"actions":[{"kind":"trim","clipId":"c","atUs":1,"url":"PRIVATE"}]}`, ErrFrozenResponse},
	} {
		edit, err := agentEdit(tc.args, "edit_timeline", in, "", "")
		if err != tc.want || len(edit.Actions) > 0 {
			t.Errorf("%s got %v", tc.args, err)
		}
		if strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("raw response leak")
		}
	}
	in.Sources = append(in.Sources, cutjob.Source{ID: "aud", Kind: "audio", Duration: 3000000})
	for _, tc := range []struct {
		id   string
		us   int
		want error
	}{
		{"v", 1, ErrAgentTarget}, {"aud", 3000001, ErrAgentTime}, {"aud", 3000000, nil},
	} {
		args := fmt.Sprintf(`{"actions":[{"kind":"sfx","mediaId":%q,"durationUs":%d}]}`, tc.id, tc.us)
		if _, err := agentEdit(args, "edit_timeline", in, "", ""); err != tc.want {
			t.Error(err)
		}
	}
	if agentActionError(make([]cutjob.Action, 65), in) != ErrAgentLimit {
		t.Fatal("action cap")
	}
}

func TestChat21StreamRollback(t *testing.T) {
	in := cutjob.Input{Script: "分割片段", Clips: []cutjob.Clip{{ID: "c", Kind: "video", Duration: 4000000}}}
	rec := httptest.NewRecorder()
	ctx, stream := cutjob.NewStream(context.Background(), rec, "task")
	args := `{"actions":[{"kind":"split","clipId":"c","atUs":2000000},{"kind":"split","clipId":"c","atUs":3000000}]}`
	data := fmt.Sprintf(`data: {"choices":[{"delta":{"tool_calls":[{"type":"function","function":{"name":"edit_timeline","arguments":%q}}]},"finish_reason":"tool_calls"}]}`, args) + "\n\ndata: [DONE]\n\n"
	_, err := readAgentStream(ctx, strings.NewReader(data), in, "", "")
	if err != ErrAgentTime || !stream.End(nil, err) || !strings.Contains(rec.Body.String(), `"error"`) || strings.Contains(rec.Body.String(), `"final"`) {
		t.Fatal("partial edit finalized or wrong error", err)
	}
}
