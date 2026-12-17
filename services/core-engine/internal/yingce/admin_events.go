package yingce

import ac "huahua-toolbox/core-engine/internal/admincontract"

// TaskEvents reads the retained tasks, without prompts, model labels or result URLs.
func (tm *TaskManager) TaskEvents(userID, taskID string) []ac.Event {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	var out []ac.Event
	for _, t := range tm.tasks {
		if t != nil && ((userID != "" && t.UserID == userID) || (taskID != "" && t.ID == taskID)) {
			out = append(out, ac.New("task.created", t.ID, t.CreatedAt, t.Status, ac.Links{UserID: ac.ID(t.UserID), TaskID: ac.ID(t.ID), ChannelID: ac.ID(t.ChannelID)}))
		}
	}
	return out
}
