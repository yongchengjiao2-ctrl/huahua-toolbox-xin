package yingce

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/membership"
)

// OperationsRows excludes prompts, outputs and credentials. Only retained terminal tasks are available.
func (tm *TaskManager) OperationsRows() []json.RawMessage {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	var rows []json.RawMessage
	for _, t := range tm.tasks {
		if t == nil || t.CompletedAt == nil {
			continue
		}
		state := "pending"
		switch {
		case t.SettledMicros > 0:
			state = "charged"
		case t.ReservedMicros > 0 && t.RefundedMicros >= t.ReservedMicros:
			state = "refunded"
		case t.ReservedMicros == 0:
			state = "uncharged"
		}
		model := t.ProducedModel
		if model == "" {
			model = t.SelectedModel
		}
		row, err := json.Marshal(map[string]any{"receiptId": "canvas:" + t.ID, "reservationId": t.ReservationID, "time": t.CompletedAt, "userId": t.UserID, "teamId": t.TeamID, "model": model, "channelId": t.ChannelID, "provider": t.ProviderID, "product": "canvas", "capability": t.Capability, "billingStatus": state, "points": float64(t.SettledMicros) / float64(membership.MicrocreditScale), "micros": t.SettledMicros, "success": t.Status == "succeeded", "attempted": t.UpstreamAttempt && t.Status != "cancelled", "byok": t.IsBYOK})
		if err == nil {
			rows = append(rows, row)
		}
	}
	return rows
}
