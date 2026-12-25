package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/pricing"
)

func registerDraftCompiler(mux *http.ServeMux, prices pricing.Service) {
	svc := configdraft.Service{Prices: prices}
	mux.HandleFunc(adminaccess.DraftCompile, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "POST" {
			writeErr(w, 405, "仅支持 POST")
			return
		}
		if cutReadOnly(w, prices) {
			return
		}
		var q configdraft.Request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		dec.DisallowUnknownFields()
		if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
			writeErr(w, 400, "请检查功能、方案、客户端能力与对比版本")
			return
		}
		out, err := svc.Preview(q)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, out)
	})
	mux.HandleFunc(adminaccess.DraftReferences, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持 GET")
			return
		}
		q := r.URL.Query()
		kind, id := q.Get("kind"), q.Get("id")
		if !slices.Contains([]string{"channel", "model", "skill"}, kind) || id == "" {
			writeErr(w, 400, "请选择渠道、模型或 Skill 并填写标识")
			return
		}
		if prices.Gateway == nil {
			writeErr(w, 503, "剪辑网关未启用")
			return
		}
		refs, err := prices.Gateway.DraftReferences()
		if err != nil {
			writeErr(w, 500, "引用读取失败")
			return
		}
		items := []cutgw.DraftReference{}
		for _, v := range refs {
			if kind == "channel" && v.ChannelID == id || kind == "model" && v.Model == id || kind == "skill" && slices.Contains(v.Skills, id) {
				items = append(items, v)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items, "readOnly": prices.Gateway.MCPOnly()})
	})
}
