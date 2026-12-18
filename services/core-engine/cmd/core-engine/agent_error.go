package main

import (
	"huahua-toolbox/core-engine/internal/cutgw"
	"net/http"
)

// Return only stable, locally defined messages, never upstream bodies.
func writeAgentError(w http.ResponseWriter, err error) bool {
	var code string
	status := http.StatusUnprocessableEntity
	switch err {
	case cutgw.ErrAgentEmpty:
		code = "agent_no_action"
	case cutgw.ErrAgentAction:
		code = "agent_invalid_action"
	case cutgw.ErrAgentScenes:
		code = "agent_shots_required"
	case cutgw.ErrAgentFormat:
		code = "agent_invalid_response"
		status = 502
	case cutgw.ErrAgentStream:
		code = "agent_invalid_stream"
		status = 502
	case cutgw.ErrAgentTool:
		code = "agent_invalid_tool"
		status = 502
	case cutgw.ErrAgentBody:
		code = "agent_empty_body"
		status = 502
	default:
		return false
	}
	writeJSON(w, status, map[string]string{"code": code, "error": err.Error()})
	return true
}
