package main

import (
	"encoding/json"
	"net/http"
	"strconv"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
)

func registerManualReviews(mux *http.ServeMux, users *auth.Service, members *membership.Engine) {
	mux.HandleFunc(adminaccess.Finance, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		f := membership.FinanceFilter{Page: max(1, min(page, 1000000)), Day: q.Get("day"), UserID: q.Get("user"), Number: q.Get("number"), Channel: q.Get("channel"), Kind: q.Get("kind")}
		if f.UserID != "" {
			if u, ok := users.FindUser(f.UserID); ok {
				f.UserID = u.ID
			}
		}
		writeJSON(w, 200, members.Finance(f))
	})
	mux.HandleFunc(adminaccess.ManualReviews, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		actor := currentPrincipal(r)
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("count") == "1" {
				writeJSON(w, 200, map[string]int{"pending": members.PendingReviewCount()})
				return
			}
			rows := members.ReviewQueue()
			pending := 0
			for _, row := range rows {
				if row.Review == nil {
					pending++
				}
			}

			writeJSON(w, 200, map[string]any{"pending": pending, "items": rows, "actorId": actor.ID, "actorName": actor.Username})
		case http.MethodPost:
			var in membership.ReviewRequest
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil {
				writeErr(w, 400, "核实参数格式错误，金额须为整数分")
				return
			}
			if in.Action == "direct" {
				u, ok := users.FindUser(in.UserID)
				if !ok || u.ID != in.UserID || u.Status != auth.StatusActive {
					writeErr(w, 400, "代充账户不存在或不可用")
					return
				}
			}
			result, err := members.ReviewManual(actor.ID, in)
			if err != nil {
				writeErr(w, 409, err.Error())
				return
			}
			o := result.Order
			var fen, points int64
			if !result.Replay && o.Status == "credited" {
				fen, points = o.AmountFen, o.GrantMicros/membership.MicrocreditScale
			}
			adminaccess.ReceiptDiff(r, o.UserID, o.ID, o.Status, fen, points)
			writeJSON(w, 200, result)
		default:
			writeErr(w, 405, "仅支持 GET 或 POST")
		}
	})
}
