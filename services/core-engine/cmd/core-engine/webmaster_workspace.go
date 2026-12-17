package main

import (
	"net/http"
	"net/url"
	"strings"

	ac "huahua-toolbox/core-engine/internal/admincontract"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/siteadmin"
	"huahua-toolbox/core-engine/internal/yingce"
)

const workspacePath = "/api/v1/webmaster/users/workspace"

type loginDetail struct {
	Surface string `json:"surface"`
	Machine string `json:"machineId,omitempty"`
	IP      string `json:"ip,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

func registerUserWorkspace(mux *http.ServeMux, requireAdmin func(http.ResponseWriter, *http.Request) (string, string, bool), users *auth.Service, members *membership.Engine, site *siteadmin.Service, tasks *yingce.TaskManager) {
	mux.HandleFunc(workspacePath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, _, ok := requireAdmin(w, r); !ok {
			return
		}
		if r.Method != "GET" {
			eventError(w, 405, "method_not_allowed", "仅支持 GET")
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		p, ok := ac.ParsePagination(q)
		invalid := func() {
			eventError(w, 400, "invalid_query", "请指定订单或任务号，或用户 ID 与有效分栏")
		}
		if err != nil || !ok {
			invalid()
			return
		}
		for k, vs := range q {
			if len(vs) != 1 || len(vs[0]) > 256 {
				invalid()
				return
			}
			switch k {
			case "lookup", "userId", "section", "page", "pageSize":
			default:
				invalid()
				return
			}
		}
		if q.Has("lookup") {
			number := strings.TrimSpace(q.Get("lookup"))
			if len(q) != 1 || number == "" {
				invalid()
				return
			}
			ids := members.AdminOrderOwners(number)
			for _, ev := range tasks.TaskEvents("", number) {
				ids = append(ids, string(ev.Links.UserID))
			}
			matched := map[string]bool{}
			missing := false
			for _, id := range ids {
				if u, found := users.FindUser(id); found && u.ID == id {
					matched[id] = true
				} else {
					missing = true
				}
			}
			writeJSON(w, 200, map[string]any{"owners": matched, "unlinked": missing})
			return
		}
		uid := q.Get("userId")
		if uid == "" {
			invalid()
			return
		}
		u, exists := users.FindUser(uid)
		if !exists || u.ID != uid {
			eventError(w, 404, "not_found", "未找到用户")
			return
		}
		switch q.Get("section") {
		case "wallet":
			writeJSON(w, 200, map[string]any{"wallet": members.AdminWallet(uid)})
		case "orders", "ledger":
			kind := "order.created"
			if q.Get("section") == "ledger" {
				kind = "ledger.posted"
			}
			page, details := members.AdminMoneyPage(uid, kind, p)
			writeJSON(w, 200, map[string]any{"page": page, "details": details})
		case "tasks":
			writeJSON(w, 200, map[string]any{"page": p.Events(tasks.TaskEvents(uid, ""))})
		case "logins":
			var events []ac.Event
			info := map[ac.ID]loginDetail{}
			for _, l := range site.LoginLogsSnapshot() {
				if l.UserID != uid {
					continue
				}
				state := "succeeded"
				detail := loginDetail{Surface: l.ClientSurface, Machine: l.MachineID, IP: l.IP}
				if !l.Success {
					state = "failed"
					detail.Reason = classifyLoginFailure(l.FailureReason)
				}
				ev := ac.New("login.recorded", l.ID, l.CreatedAt, state, ac.Links{UserID: ac.ID(uid)})
				events = append(events, ev)
				if ev.EventID != "" {
					info[ev.EventID] = detail
				}
			}
			page := p.Events(events)
			visible := map[ac.ID]loginDetail{}
			for _, e := range page.Items {
				if e.EventID != "" {
					visible[e.EventID] = info[e.EventID]
				}
			}
			writeJSON(w, 200, map[string]any{"page": page, "details": visible})
		default:
			invalid()
		}
	})
}
