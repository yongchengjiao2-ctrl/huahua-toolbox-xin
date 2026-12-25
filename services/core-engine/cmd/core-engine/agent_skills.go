package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
)

const agentTaskRows = 100

func registerAgentSkills(mux *http.ServeMux, s configdraft.Service) {
	version, features := cut.ClientProfile()
	client := configdraft.Client{Schema: configdraft.Schema, Version: version, Features: features}
	mux.HandleFunc(adminaccess.AgentSkills, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			writeErr(w, 405, "仅支持读取")
			return
		}
		skills, tasks, err := s.AgentSkills(r.Context(), client)
		if err != nil {
			writeErr(w, 503, "Agent Skill 数据暂时读取不了，请稍后刷新")
			return
		}
		added, err := s.Prices.Gateway.NewPresets()
		if err != nil {
			writeErr(w, 503, "Agent Skill 数据暂时读取不了，请稍后刷新")
			return
		}
		total := len(tasks)
		tasks = tasks[:min(total, agentTaskRows)]
		if currentPrincipal(r).Role != auth.RoleAdmin {
			// Delegated roles tune Skills. They have no access to accounts.
			for i := range tasks {
				tasks[i].User = ""
			}
		}
		writeJSON(w, 200, map[string]any{"items": skills, "tasks": tasks, "taskTotal": total, "tools": cutjob.Tools(), "licenses": cutgw.AgentLicenses(), "newPresets": added, "readOnly": s.Prices.Gateway.MCPOnly()})
	})
	mux.HandleFunc(adminaccess.AgentStop, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeErr(w, 405, "仅支持提交")
			return
		}
		if cutReadOnly(w, s.Prices) {
			return
		}
		var in struct {
			Task string `json:"taskId"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Task == "" {
			writeErr(w, 400, "任务编号无效")
			return
		}
		t, err := s.StopTask(in.Task)
		if errors.Is(err, configdraft.ErrNoTask) {
			writeErr(w, 409, err.Error())
			return
		}
		if err != nil && t.TaskID == "" {
			writeErr(w, 503, "任务记录暂时不可用，请稍后再试")
			return
		}
		adminaccess.WalletDiff(r, t.UserID, t.Settlement.LedgerID, t.TaskID, "cut_stop", 0, 0, false)
		out := map[string]any{"stopped": true, "releasedMicros": t.Settlement.Released, "settled": t.Settlement.LedgerID != ""}
		if t.Settlement.LedgerID == "" {
			out["notice"] = "任务已中止，积分退回还在核对，请到「积分账本」查看"
		}
		writeJSON(w, 200, out)
	})
}

// userTaskReceipts lists published tasks as one row each. Direct gateway calls
// have their own receipts; without these rows a user could not see what a
// Skill cost them. Everything comes from the confirmed task and its release.
func userTaskReceipts(s configdraft.Service, uid string) []json.RawMessage {
	if uid == "" {
		return nil
	}
	names := map[string]string{}
	var rows []json.RawMessage
	for _, o := range s.Prices.Members.CutOrders(uid, "") {
		t, ok := s.Prices.Members.CutTask(uid, o.Task)
		if !ok {
			continue
		}
		if _, seen := names[o.Hash]; !seen {
			names[o.Hash] = ""
			if snap, err := s.Load(o.Hash); err == nil {
				if d, err := snap.Internal(); err == nil {
					names[o.Hash] = d.Workflow.Plan.Name
				}
			}
		}
		at, state, status := o.At, "pending", "进行中"
		if o.Bill.LedgerID != "" {
			at = o.Bill.At
			switch {
			case o.Bill.Charged > 0 && o.Returned >= o.Bill.Charged, o.Bill.Charged == 0 && o.Bill.Released > 0:
				state, status = "refunded", "已退款"
			case o.Bill.Charged > 0:
				state, status = "charged", "已结算"
			default:
				state, status = "uncharged", "未扣费"
			}
		}
		row := map[string]any{
			"userId": uid, "time": at, "receiptId": "task:" + o.Task, "product": "cut", "capability": o.Feature, "payer": "personal",
			"micros": max(0, o.Bill.Charged-o.Returned), "reservedMicros": o.Price, "billingStatus": state, "status": status,
			"success": o.Bill.Outcome == "applied", "attempted": true, "simulated": false, "projectId": t.ProjectID,
		}
		if name := names[o.Hash]; name != "" {
			row["skillName"] = name
		}
		if raw, err := json.Marshal(row); err == nil {
			rows = append(rows, raw)
		}
	}
	return rows
}
