package petagent

import "testing"

func TestHH35MediaPathIntent(t *testing.T) {
	const path = "C:\\demo\\.codex\\clips"
	for msg, want := range map[string]string{
		"帮我把 " + path + " 里的素材剪辑并导出剪映草稿": "edit_video_project",
		"用 Codex 剪辑 " + path:             "codex_ai_edit",
	} {
		calls, _ := new(Service).planSingleClauseToolCalls(msg, "")
		if len(calls) != 1 || calls[0].Name != want || calls[0].Arguments["path"] != path {
			t.Fatalf("want %s with original media path, got %+v", want, calls)
		}
	}
}
