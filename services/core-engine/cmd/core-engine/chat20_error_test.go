package main

import (
	"encoding/json"
	"errors"
	"huahua-toolbox/core-engine/internal/cutgw"
	"net/http/httptest"
	"testing"
)

func TestChat20ErrorCodes(t *testing.T) {
	for _, v := range []struct {
		err    error
		status int
		code   string
	}{
		{cutgw.ErrAgentEmpty, 422, "agent_no_action"},
		{cutgw.ErrAgentScenes, 422, "agent_shots_required"},
		{cutgw.ErrAgentAction, 422, "agent_invalid_action"},
		{cutgw.ErrAgentBody, 502, "agent_empty_body"},
		{cutgw.ErrAgentTool, 502, "agent_invalid_tool"},
		{cutgw.ErrAgentFormat, 502, "agent_invalid_response"},
		{cutgw.ErrAgentStream, 502, "agent_invalid_stream"},
	} {
		w := httptest.NewRecorder()
		var data map[string]string
		if !writeAgentError(w, v.err) || w.Code != v.status || json.Unmarshal(w.Body.Bytes(), &data) != nil || data["code"] != v.code || data["error"] != v.err.Error() || len(data) != 2 {
			t.Fatal(v.code)
		}
	}
	w := httptest.NewRecorder()
	if writeAgentError(w, errors.New("provider-private")) || w.Body.Len() != 0 {
		t.Fatal("leaked arbitrary upstream text")
	}
}
