package cut

import (
	"errors"
	"net/http"
	"strconv"
)

func (s *Server) registerAgent(api func(string, http.HandlerFunc)) {
	const runs = "/api/cut/agent/runs"
	api("GET "+runs, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		p, err := s.E.GetProject(r.URL.Query().Get("projectId"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		writeJSON(w, 200, map[string]any{"runs": s.E.ListAgents(p.ID)})
	})
	api("POST "+runs, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Task  string     `json:"taskId"`
			Agent *agentTurn `json:"agent"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Agent == nil {
			fail(w, 400, errors.New("缺少本次要求"))
			return
		}
		run, err := s.E.StartAgent(r.Context(), in.Task, *in.Agent)
		if err != nil {
			fail(w, 409, err)
			return
		}
		writeJSON(w, 200, run)
	})
	api("GET "+runs+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		v := s.E.agentSession(r.PathValue("id"))
		if v == nil {
			fail(w, 404, errAgentGone)
			return
		}
		v.mu.Lock()
		run := v.viewLocked()
		v.mu.Unlock()
		writeJSON(w, 200, run)
	})
	act := func(path string, do func(string) error) {
		api("POST "+runs+"/{id}/"+path, func(w http.ResponseWriter, r *http.Request) {
			if err := do(r.PathValue("id")); err != nil {
				fail(w, 409, err)
				return
			}
			writeJSON(w, 200, map[string]bool{"ok": true})
		})
	}
	act("stop", s.E.StopAgent)
	act("continue", s.E.ContinueAgent)
	api("GET "+runs+"/{id}/looks/{n}", func(w http.ResponseWriter, r *http.Request) {
		v := s.E.agentSession(r.PathValue("id"))
		n, err := strconv.Atoi(r.PathValue("n"))
		if v == nil || err != nil || n < 1 {
			fail(w, 404, errAgentGone)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, s.E.lookFile(v.ProjectID, v.ID, n))
	})
}
