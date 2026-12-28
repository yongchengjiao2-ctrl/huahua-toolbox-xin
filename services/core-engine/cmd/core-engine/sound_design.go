package main

import (
	"encoding/json"

	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/soundgw"
)

// addSoundReceipts 把声音设计的单并入剪辑现有的积分明细。
func addSoundReceipts(g *cutgw.Gateway, s *soundgw.Service) {
	if g == nil || s == nil {
		return
	}
	tasks := g.UserTasks
	g.UserTasks = func(uid string) []json.RawMessage {
		rows := s.Receipts(uid)
		if tasks != nil {
			rows = append(rows, tasks(uid)...)
		}
		return rows
	}
}
