package main

import (
	"encoding/json"
	"io"
	"net/http"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/pricing"
)

func registerPricing(mux *http.ServeMux, prices pricing.Service) {
	if prices.Gateway.MCPOnly() {
		// Do not register execution endpoints or replay pending settlements on startup.
		svc := configdraft.Service{Prices: prices}
		registerClientRelease(mux, prices)
		registerBusinessReport(mux, prices)
		registerCutBilling(mux, svc)
		registerCutOrders(mux, svc)
		prices.Gateway.UserTasks = func(uid string) []json.RawMessage { return userTaskReceipts(svc, uid) }
	} else {
		registerDraftCompiler(mux, prices)
		registerConfigRelease(mux, prices)
		registerClientRelease(mux, prices)
		svc := registerTaskQuotes(mux, prices)
		if prices.Gateway != nil && prices.Members != nil && prices.Registry != nil {
			registerBusinessReport(mux, prices)
			registerCutBilling(mux, svc.Service)
			registerCutOrders(mux, svc.Service)
			registerAgentSkills(mux, svc.Service)
			prices.Gateway.UserTasks = func(uid string) []json.RawMessage { return userTaskReceipts(svc.Service, uid) }
			svc.StartCutRecovery()
		}
	}
	handle := func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fail := func(err error) {
			switch err {
			case pricing.ErrInvalid:
				writeErr(w, 400, err.Error())
			case pricing.ErrMissing:
				writeErr(w, 404, err.Error())
			case catalog.ErrConflict:
				writeErr(w, 409, "计价草稿已变化，请重新读取")
			default:
				writeErr(w, 500, "计价数据不可用")
			}
		}
		decode := func(v any) bool {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
			d.DisallowUnknownFields()
			return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
		}
		if r.URL.Path == adminaccess.PricePreview {
			if r.Method != "POST" {
				writeErr(w, 405, "仅支持 POST")
				return
			}
			var in struct {
				pricing.Selection
				UserID string `json:"userId"`
			}
			if r.URL.RawQuery != "" || !decode(&in) {
				writeErr(w, 400, "仅限用户、功能、服务、方案与预览用量")
				return
			}
			quote, err := prices.Preview(in.UserID, in.Selection)
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, 200, map[string]any{"previewOnly": true, "quote": quote})
			return
		}
		switch r.Method {
		case "GET":
			q := r.URL.Query()
			c, err := prices.Config(q.Get("appId"), q.Get("featureId"))
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, 200, c)
		case "PUT":
			var in catalog.PriceRule
			if !decode(&in) {
				writeErr(w, 400, "价格草稿格式错误")
				return
			}
			if err := prices.Save(in); err != nil {
				fail(err)
				return
			}
			adminaccess.ApplicationDiff(r, in.FeatureID, in.Revision)
			writeJSON(w, 200, map[string]any{"revision": in.Revision + 1, "draft": true})
		default:
			writeErr(w, 405, "仅支持 GET 或 PUT")
		}
	}
	mux.HandleFunc(adminaccess.PriceRules, handle)
	mux.HandleFunc(adminaccess.PricePreview, handle)
}
