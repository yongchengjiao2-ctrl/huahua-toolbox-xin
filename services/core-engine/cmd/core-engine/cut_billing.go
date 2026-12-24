package main

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/configdraft"
	"net/http"
	"sort"
	"strings"
)

func registerCutBilling(mux *http.ServeMux, s configdraft.Service) {
	mux.HandleFunc(adminaccess.CutBilling, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		reg, wallet := s.Prices.Registry, s.Prices.Members
		reviews, err := reg.CutReviews()
		if err != nil {
			writeErr(w, 503, "读取对账队列失败")
			return
		}
		switch r.Method {
		case "GET":
			tasks := wallet.CutBindings()
			issues := map[string]string{}
			for _, t := range tasks {
				issues[t.TaskID] = configdraft.CutIssue(t, reviews[t.TaskID])
			}
			rank := map[string]int{configdraft.CutIssueAnomaly: 2, configdraft.CutIssueCost: 1}
			sort.Slice(tasks, func(i, j int) bool {
				a, b := tasks[i], tasks[j]
				if x, y := rank[issues[a.TaskID]], rank[issues[b.TaskID]]; x != y {
					return x > y
				}
				return a.ConfirmedAt.After(b.ConfirmedAt)
			})
			rows := make([]any, 0, len(tasks))
			for _, t := range tasks {
				rows = append(rows, map[string]any{"userId": t.UserID, "taskId": t.TaskID, "featureId": t.FeatureID, "confirmedAt": t.ConfirmedAt, "reservationId": t.ReservationID, "runtimeMode": t.RuntimeMode, "runtimeRev": t.RuntimeRev, "testAccess": t.RuntimeMode == "test", "held": t.Final, "bill": t.Settlement, "reviews": reviews[t.TaskID], "issue": issues[t.TaskID]})
			}
			writeJSON(w, 200, map[string]any{"rows": rows})
		case "POST":
			if s.Prices.Gateway.MCPOnly() {
				writeErr(w, 403, "历史剪辑账单只读")
				return
			}
			var in struct{ UserID, TaskID, Action, Reason, Note string }
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if d.Decode(&in) != nil || (in.Action != "retry" && in.Action != "resolve") {
				writeErr(w, 400, "无效核对请求")
				return
			}
			open := false
			for _, v := range reviews[in.TaskID] {
				if v.Handled == 0 && v.Reason == in.Reason {
					open = true
				}
			}
			t, ok := wallet.CutTask(in.UserID, in.TaskID)
			if !ok || !open {
				writeErr(w, 409, "待核对记录不存在或已处理")
				return
			}
			if in.Action == "retry" {
				if s.ReconcileCut(t.UserID, t.TaskID) != nil {
					writeErr(w, 409, "自动核对失败，请检查原始记录及存储")
					return
				}
			} else {
				note := strings.TrimSpace(in.Note)
				if note == "" || len([]rune(note)) > 200 || t.Settlement.LedgerID == "" || s.ReconcileCut(t.UserID, t.TaskID) != nil {
					writeErr(w, 409, "须先完成结算并填写核对说明")
					return
				}
				if reg.ResolveCut(t.TaskID, t.UserID, in.Reason, currentPrincipal(r).ID, note) != nil {
					writeErr(w, 409, "核对记录未更新，请刷新")
					return
				}
			}
			updated, _ := wallet.CutTask(t.UserID, t.TaskID)
			adminaccess.WalletDiff(r, t.UserID, updated.Settlement.LedgerID, t.TaskID, "cut_"+in.Action, 0, 0, t.Settlement.LedgerID != "")
			writeJSON(w, 200, map[string]bool{"ok": true})
		default:
			writeErr(w, 405, "仅支持查询和核对")
		}
	})
}
