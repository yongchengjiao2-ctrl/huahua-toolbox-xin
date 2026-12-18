package main

import (
	"encoding/json"
	"errors"
	"huahua-toolbox/core-engine/internal/cutgw"
	"net/http/httptest"
	"testing"
)

func TestChat21SafeErrors(t *testing.T) {
	for err, code := range map[error]string{
		cutgw.ErrAgentAudio:       "agent_audio_required",
		cutgw.ErrAgentLibrary:     "agent_local_audio",
		cutgw.ErrAgentTarget:      "agent_target_required",
		cutgw.ErrAgentTime:        "agent_time_range",
		cutgw.ErrAgentUnsupported: "agent_unsupported",
		cutgw.ErrAgentConflict:    "agent_instruction_conflict",
		cutgw.ErrAgentLimit:       "agent_action_limit",
	} {
		w := httptest.NewRecorder()
		var data map[string]string
		if !writeAgentError(w, err) || w.Code != 422 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 2 || data["code"] != code || data["error"] != err.Error() {
			t.Fatal(code)
		}
	}
	w := httptest.NewRecorder()
	if writeAgentError(w, errors.New("private")) || w.Body.Len() > 0 {
		t.Fatal("provider text disclosed")
	}
}
