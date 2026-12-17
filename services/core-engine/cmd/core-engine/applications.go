package main

import (
	"encoding/json"
	"io"
	"net/http"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
)

const publicApplications = "/api/v1/catalog/applications"

func registerApplications(mux *http.ServeMux, registry *catalog.Registry, members *membership.Engine) {
	registerFeatures(mux, registry)
	list := func(w http.ResponseWriter, r *http.Request, public bool) {
		w.Header().Set("Cache-Control", "no-store")
		id := r.URL.Query().Get("appId")
		apps, err := registry.List(id, public)
		if err != nil {
			writeErr(w, 500, "读取应用失败")
			return
		}
		if id != "" && len(apps) == 0 {
			writeErr(w, 404, "应用不存在")
			return
		}
		if public {
			items := make([]map[string]any, 0, len(apps))
			for _, a := range apps {
				items = append(items, map[string]any{"appId": a.ID, "name": a.Name, "entry": a.Entry, "versions": a.Versions, "revision": a.Revision})
			}
			writeJSON(w, 200, map[string]any{"items": items})
			return
		}
		type item struct {
			catalog.Application
			Canvas []catalog.CanvasContract    `json:"canvasContracts,omitempty"`
			Usage  membership.ApplicationUsage `json:"usage"`
		}
		usage := members.ApplicationUsage("")
		items := make([]item, 0, len(apps))
		for _, a := range apps {
			row := item{Application: a, Usage: usage[a.ID]}
			if a.ID == "canvas" && a.Status == "development" {
				row.Canvas = catalog.CanvasContracts()
			}
			items = append(items, row)
		}
		writeJSON(w, 200, map[string]any{"items": items, "pointScale": membership.MicrocreditScale})
	}
	mux.HandleFunc(publicApplications, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持 GET")
			return
		}
		list(w, r, true)
	})
	mux.HandleFunc(adminaccess.Applications, func(w http.ResponseWriter, r *http.Request) {
		if !requireAdmin(w, r) {
			return
		}
		switch r.Method {
		case "GET":
			list(w, r, false)
		case "PUT":
			var in catalog.ApplicationEdit
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
				writeErr(w, 400, "应用参数无效")
				return
			}
			switch err := registry.Update(in); err {
			case nil:
				adminaccess.ApplicationDiff(r, in.ID, in.Revision)
				writeJSON(w, 200, map[string]any{"appId": in.ID, "revision": in.Revision + 1})
			case catalog.ErrInvalid:
				writeErr(w, 400, err.Error())
			case catalog.ErrConflict:
				writeErr(w, 409, err.Error())
			default:
				writeErr(w, 500, "保存应用失败")
			}
		default:
			writeErr(w, 405, "仅支持 GET 或 PUT")
		}
	})
}
