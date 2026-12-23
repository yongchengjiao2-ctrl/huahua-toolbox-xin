package main

import (
	"encoding/json"
	"io"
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
		if !public && r.Method == http.MethodPut {
			var in catalog.FeatureEdit
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
				writeErr(w, 400, "草稿参数无效")
				return
			}
			switch err := registry.SaveDraft(in); err {
			case nil:
				adminaccess.ApplicationDiff(r, in.FeatureID, *in.Revision)
				writeJSON(w, 200, map[string]any{"featureId": in.FeatureID, "revision": *in.Revision + 1})
			case catalog.ErrFeatureEdit:
				writeErr(w, 400, err.Error())
			case catalog.ErrConflict:
				writeErr(w, 409, "草稿已更新，请刷新后重新编辑")
			default:
				writeErr(w, 500, "保存功能草稿失败")
			}
			return
		}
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
		if !public {
			drafts, err := registry.Drafts(q)
			if err != nil {
				writeErr(w, 500, "读取草稿失败")
				return
			}
			if len(drafts) == 0 && (q.FeatureID != "" || q.EntryID != "") {
				writeErr(w, 404, "未找到匹配的功能入口")
				return
			}
			type row struct {
				catalog.FeatureDraft
				PublishIssue string `json:"publishIssue,omitempty"`
			}
			items := make([]row, len(drafts))
			for i, d := range drafts {
				items[i] = row{d, catalog.PublishIssue(d.ID)}
			}
			writeJSON(w, 200, map[string]any{"appId": q.AppID, "items": items})
			return
		}
		items := catalog.Features(q, true)
		if len(items) == 0 && (q.FeatureID != "" || q.EntryID != "") {
			writeErr(w, 404, "未找到匹配的功能入口")
			return
		}
		writeJSON(w, 200, map[string]any{"appId": q.AppID, "items": items})
	}
	mux.HandleFunc(publicFeatures, list)
	mux.HandleFunc(adminaccess.Features, list)
}
