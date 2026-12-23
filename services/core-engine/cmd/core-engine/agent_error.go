package main

import (
	"huahua-toolbox/core-engine/internal/cutgw"
	"net/http"
)

// Return only stable, locally defined messages, never upstream bodies.
func writeAgentError(w http.ResponseWriter, err error) bool {
	code := cutgw.AgentCode(err)
	if code == "" {
		return false
	}
	status := http.StatusUnprocessableEntity
	switch err {
	case cutgw.ErrAgentFormat, cutgw.ErrAgentStream, cutgw.ErrAgentTool, cutgw.ErrAgentBody:
		status = http.StatusBadGateway
	case cutgw.ErrAgentContext:
		status = http.StatusRequestEntityTooLarge
	}
	writeJSON(w, status, map[string]string{"code": code, "error": err.Error()})
	return true
}
