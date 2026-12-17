package main

import (
	"net/http"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
)

const publicFeatures = "/api/v1/catalog/features"

func registerFeatures(mux *http.ServeMux, registry *catalog.Registry) {
	list := func(w http.ResponseWriter, r *http.Request) {
		public := r.URL.Path == publicFeatures
		if !public && !requireAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			writeErr(w, 405, "仅支持 GET")
			return
		}
		v := r.URL.Query()
		q := catalog.FeatureQuery{AppID: v.Get("appId"), FeatureID: v.Get("featureId"), EntryID: v.Get("entryId"), Area: v.Get("area"), Capability: v.Get("capability"), Mode: v.Get("mode")}
		if q.AppID == "" {
			writeErr(w, 400, "请指定 appId")
			return
		}
		apps, err := registry.List(q.AppID, public)
		if err != nil {
			writeErr(w, 500, "读取应用失败")
			return
		}
		if len(apps) == 0 {
			writeErr(w, 404, "应用不存在")
			return
		}
		items := catalog.Features(q, public)
		if len(items) == 0 && (q.FeatureID != "" || q.EntryID != "") {
			writeErr(w, 404, "未找到匹配的功能入口")
			return
		}
		writeJSON(w, 200, map[string]any{"appId": q.AppID, "items": items})
	}
	mux.HandleFunc(publicFeatures, list)
	mux.HandleFunc(adminaccess.Features, list)
}
