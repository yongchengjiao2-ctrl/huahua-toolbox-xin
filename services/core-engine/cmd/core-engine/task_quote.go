package main

import (
	"encoding/json"
	"io"
	"net/http"

	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
)

func registerTaskQuotes(mux *http.ServeMux, prices pricing.Service) *configdraft.TaskQuotes {
	svc := &configdraft.TaskQuotes{Service: configdraft.Service{Prices: prices}}
	handle := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "POST" {
			writeErr(w, 405, "仅支持提交")
			return
		}
		u := currentPrincipal(r)
		if u == nil {
			writeErr(w, 401, "请登录")
			return
		}
		decode := func(v any) bool {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
			d.DisallowUnknownFields()
			return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
		}
		var err error
		if r.URL.Path == "/api/v1/cut/task-quotes" {
			var in configdraft.TaskInput
			if !decode(&in) {
				writeErr(w, 400, "报价参数无效")
				return
			}
			var q configdraft.TaskQuote
			q, err = svc.Quote(u.ID, in)
			if err == nil {
				writeJSON(w, 200, q)
				return
			}
		} else {
			var c configdraft.TaskConfirmation
			if !decode(&c) {
				writeErr(w, 400, "确认参数无效")
				return
			}
			var task membership.CutTaskBinding
			task, err = svc.Confirm(u.ID, c)
			if err == nil {
				writeJSON(w, 200, map[string]any{"taskId": task.TaskID, "reservationId": task.ReservationID, "confirmedMicros": task.Final, "confirmedAt": task.ConfirmedAt})
				return
			}
		}
		switch err {
		case configdraft.ErrQuoteInput, configdraft.ErrQuoteTimeline:
			writeErr(w, 400, err.Error())
		case configdraft.ErrBillingLocked:
			writeErr(w, 423, err.Error())
		case configdraft.ErrRequote, membership.ErrCutConflict, membership.ErrCutPayer:
			writeErr(w, 409, err.Error())
		case membership.ErrCutBalance:
			writeErr(w, 402, err.Error())
		case configdraft.ErrQuoteBusy:
			writeErr(w, 429, err.Error())
		default:
			writeErr(w, 503, "保存失败，请使用原请求重试")
		}
	}
	registerCutExecution(mux, svc.Service)
	mux.HandleFunc("/api/v1/cut/task-quotes", handle)
	mux.HandleFunc("/api/v1/cut/task-confirmations", handle)
	return svc
}
