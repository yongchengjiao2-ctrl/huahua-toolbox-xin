package main

import (
	"encoding/json"
	"errors"
	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cut"
	"huahua-toolbox/core-engine/internal/pricing"
	"io"
	"net/http"
)

func registerConfigRelease(mux *http.ServeMux, prices pricing.Service) {
	svc := configdraft.Service{Prices: prices}
	version, features := cut.ClientProfile()
	client := configdraft.Client{Schema: 1, Version: version, Features: features}
	mux.HandleFunc(adminaccess.ConfigRelease, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !requireAdmin(w, r) {
			return
		}
		switch r.Method {
		case "GET":
			out, err := svc.Center(client)
			if err != nil {
				writeErr(w, 503, "发布记录读取失败")
				return
			}
			if feature := r.URL.Query().Get("featureId"); feature != "" {
				svc.CompareFeature(&out, feature)
			}
			writeJSON(w, 200, struct {
				configdraft.Center
				ReadOnly bool `json:"readOnly"`
			}{out, prices.Gateway.MCPOnly()})
		case "POST":
			if cutReadOnly(w, prices) {
				return
			}
			var q configdraft.ReleaseRequest
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
			dec.DisallowUnknownFields()
			if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
				writeErr(w, 400, "请核对发布请求")
				return
			}
			if err := svc.Release(q, currentPrincipal(r).ID, client); err != nil {
				if errors.Is(err, catalog.ErrConflict) {
					writeErr(w, 409, "发布记录已变化，请刷新")
					return
				}
				writeErr(w, 400, err.Error())
				return
			}
			if q.Action != "preview" {
				adminaccess.ApplicationDiff(r, "cut", q.Revision)
			}
			writeJSON(w, 200, map[string]bool{"ok": true})
		default:
			writeErr(w, 405, "仅支持查询和发布")
		}
	})
}
