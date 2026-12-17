package main

import (
	"encoding/json"
	"net/http"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/membership"
)

func registerWalletChanges(mux *http.ServeMux, users *auth.Service, members *membership.Engine) {
	mux.HandleFunc(adminaccess.WalletChanges, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		var in membership.WalletChange
		switch r.Method {
		case http.MethodGet:
			in.UserID = r.URL.Query().Get("userId")
		case http.MethodPost:
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil || in.Kind == "admin_grant" {
				writeErr(w, 400, "变动参数无效，请按微积分和人民币分提交整数")
				return
			}
		default:
			writeErr(w, 405, "仅支持 GET 或 POST")
			return
		}
		u, ok := users.FindUser(in.UserID)
		if !ok || u.ID != in.UserID {
			writeErr(w, 404, "账户不存在")
			return
		}
		if r.Method == http.MethodGet {
			writeJSON(w, 200, map[string]any{"sources": members.RefundSources(u.ID), "wallet": members.AdminWallet(u.ID)})
			return
		}
		record, replay, err := members.ChangeWallet(currentPrincipal(r).ID, in)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		delta := record.After.Subscription + record.After.Topup - record.Before.Subscription - record.Before.Topup
		adminaccess.WalletDiff(r, u.ID, record.LedgerID, record.OrderID, record.Kind, delta, record.RefundFen, replay)
		writeJSON(w, 200, map[string]any{"record": record, "replay": replay})
	})
}
