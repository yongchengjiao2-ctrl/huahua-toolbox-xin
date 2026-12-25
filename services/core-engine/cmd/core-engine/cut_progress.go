package main

import (
	"encoding/json"
	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutjob"
	"log"
	"net/http"
	"strconv"
)

func registerCutProgress(mux *http.ServeMux, s configdraft.Service) {
	reg := s.Prices.Registry
	if g := s.Prices.Gateway; g != nil && g.Store() != nil {
		if err := reg.UpgradeCutResults(g.Store().ProtectResult); err != nil {
			log.Print("剪辑任务历史结果迁移未完成")
		}
	}
	progress := progressHandler(s)
	mux.HandleFunc("/api/v1/cut/task-progress", progress)
	mux.HandleFunc(adminaccess.CutProgress, progress)
	mux.HandleFunc("/api/v1/cut/task-cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "仅支持提交")
			return
		}
		u := currentPrincipal(r)
		if u == nil {
			writeErr(w, 401, "请登录")
			return
		}
		var in struct {
			Task   string `json:"taskId"`
			Reason string `json:"reason"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || in.Task == "" {
			writeErr(w, 400, "任务编号无效")
			return
		}
		reason, known := cutjob.AgentCancelReasons[in.Reason]
		if !known {
			reason = "用户取消"
		}
		if err := reg.StopCut(in.Task, u.ID, reason); err != nil {
			writeErr(w, 409, "任务无法取消")
			return
		}
		_ = s.ReconcileCut(u.ID, in.Task)
		writeJSON(w, 200, map[string]bool{"cancelled": true})
	})
}

// registerProgressList 只给站长后台看历史进度，不开放用户端查询和取消。
func registerProgressList(mux *http.ServeMux, s configdraft.Service) {
	mux.HandleFunc(adminaccess.CutProgress, progressHandler(s))
}

func progressHandler(s configdraft.Service) http.HandlerFunc {
	reg := s.Prices.Registry
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" {
			writeErr(w, 405, "仅支持读取")
			return
		}
		q := r.URL.Query()
		var uid, project string
		if r.URL.Path == adminaccess.CutProgress {
			if !requireAdmin(w, r) {
				return
			}
		} else {
			u := currentPrincipal(r)
			if u == nil || u.ID == "" {
				writeErr(w, 401, "请登录")
				return
			}
			uid, project = u.ID, q.Get("projectId")
			if project == "" {
				writeErr(w, 400, "需要工程编号")
				return
			}
		}
		var after int64
		if raw := q.Get("after"); raw != "" {
			var err error
			after, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || after < 0 {
				writeErr(w, 400, "进度游标无效")
				return
			}
		}
		events, err := reg.CutEvents(uid, project, after)
		if err != nil {
			writeErr(w, 503, "无法读取进度")
			return
		}
		for i := range events {
			if uid == "" {
				events[i].Project = ""
				events[i].Digest = ""
				events[i].Bill = nil
			}
			after = events[i].Seq
		}
		writeJSON(w, 200, map[string]any{"events": events, "cursor": after, "more": len(events) == 200, "readOnly": s.Prices.Gateway.MCPOnly()})
	}
}
