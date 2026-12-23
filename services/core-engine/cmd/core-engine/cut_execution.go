package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
)

func registerCutExecution(mux *http.ServeMux, s configdraft.Service) {
	registerCutProgress(mux, s)
	registerCutAgent(mux, s)
	for _, path := range []string{"task-input", "task-run", "task-result", "task-applied"} {
		mux.HandleFunc("/api/v1/cut/"+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			u := currentPrincipal(r)
			if u == nil {
				writeErr(w, 401, "请登录")
				return
			}
			if r.Method != "POST" {
				writeErr(w, 405, "仅支持提交")
				return
			}
			limit := int64(8192)
			if path == "task-run" {
				limit = 32 << 20
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
			dec.DisallowUnknownFields()
			decode := func(v any) bool { return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF }
			var err error
			var result any
			switch path {
			case "task-input":
				var id struct {
					Task string `json:"taskId"`
				}
				if !decode(&id) {
					err = configdraft.ErrTask
					break
				}
				t, ok := s.Prices.Members.CutTask(u.ID, id.Task)
				var p configdraft.TaskPrice
				if !ok || !s.TaskAllowed(t) || json.Unmarshal([]byte(t.PriceJSON), &p) != nil {
					err = configdraft.ErrTask
					break
				}
				var features []string
				for _, step := range p.Steps {
					features = append(features, step.FeatureID)
				}
				result = map[string]any{"projectId": t.ProjectID, "revision": t.ProjectRev, "features": features, "inputHash": p.Input.InputHash}
			case "task-run":
				var req cutjob.Request
				if !decode(&req) {
					err = configdraft.ErrTask
					break
				}
				ctx := context.WithoutCancel(r.Context())
				var stream *cutjob.Stream
				if cutjob.IsStream(r.Header.Get("Accept")) {
					if t, ok := s.Prices.Members.CutTask(u.ID, req.Task); ok && t.FeatureID == "cut.agent" {
						ctx, stream = cutjob.NewStream(ctx, w, req.Task)
					}
				}
				result, err = s.Execute(ctx, u.ID, req)
				if stream.End(result, err) {
					return
				}
			case "task-result":
				var id struct {
					Task string `json:"taskId"`
				}
				if !decode(&id) {
					err = configdraft.ErrTask
					break
				}
				result, err = s.Result(u.ID, id.Task)
			case "task-applied":
				var ack cutjob.Ack
				if !decode(&ack) {
					err = configdraft.ErrTask
					break
				}
				err = s.Acknowledge(u.ID, ack)
				if err == nil {
					task, ok := s.Prices.Members.CutTask(u.ID, ack.Task)
					if !ok || task.Settlement.Outcome != "applied" {
						err = configdraft.ErrTask
						break
					}
					result = map[string]any{"applied": true, "chargedMicros": task.Settlement.Charged, "releasedMicros": task.Settlement.Released, "audioUs": task.Settlement.AudioUs}
				}
			}
			if writeAgentError(w, err) {
				return
			}
			if err != nil {
				writeCutTaskError(w, err)
				return
			}
			writeJSON(w, 200, result)
		})
	}
}

func writeCutTaskError(w http.ResponseWriter, err error) {
	switch err {
	case configdraft.ErrBillingLocked:
		writeErr(w, 423, err.Error())
	case configdraft.ErrTask, configdraft.ErrStopped, configdraft.ErrRunning, configdraft.ErrRequote:
		writeErr(w, 409, err.Error())
	case cutgw.ErrFrozenRejected, cutgw.ErrFrozenResponse, cutgw.ErrFrozenUnavailable:
		writeErr(w, 502, err.Error())
	default:
		writeErr(w, 503, "任务记录暂不可用")
	}
}
