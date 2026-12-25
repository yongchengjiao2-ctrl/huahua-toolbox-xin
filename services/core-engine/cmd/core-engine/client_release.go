package main

import (
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/pricing"
	"net/http"
	"strconv"
)

func registerClientRelease(mux *http.ServeMux, prices pricing.Service) {
	svc := configdraft.Service{Prices: prices}
	if !prices.Gateway.MCPOnly() {
		registerDeviceSync(mux, svc)
	} else {
		registerDeviceList(mux, svc, &syncPresence{devices: make(map[string]deviceStatus)})
	}
	mux.HandleFunc("/api/v1/cut/client-config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Method != "GET" {
			writeErr(w, 405, "只支持读取")
			return
		}
		u := currentPrincipal(r)
		if u == nil {
			writeErr(w, 401, "请登录")
			return
		}
		q := r.URL.Query()
		schema, _ := strconv.Atoi(q.Get("schema"))
		if q.Get("appId") != "cut" {
			writeErr(w, 400, "应用不匹配")
			return
		}
		if prices.Gateway.MCPOnly() {
			v := catalog.ClientRelease{Schema: configdraft.Schema, AppID: "cut", Restricted: true, Plans: []catalog.ClientPlan{}}
			v.Version = v.Digest()
			w.Header().Set("X-HH-Config-Sync", "1")
			writeJSON(w, 200, v)
			return
		}
		v, err := svc.ForUser("cut", u.ID, configdraft.Client{Schema: schema, Version: q.Get("version"), Features: q["feature"]})
		if err != nil {
			writeErr(w, 503, "配置暂不可用")
			return
		}
		tag := `"` + v.Version + `"`
		w.Header().Set("ETag", tag)
		w.Header().Set("X-HH-Config-Sync", "1")
		if r.Header.Get("If-None-Match") == tag {
			w.WriteHeader(304)
			return
		}
		if !v.Restricted && v.Revision > 0 {
			// Recording failure leaves approval blocked but never blocks configuration sync.
			prices.Registry.RecordPilot(v.Revision, u.ID, v.Version)
		}
		writeJSON(w, 200, v)
	})
}
