package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"huahua-toolbox/core-engine/internal/configdraft"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
)

const (
	agentTurnBytes = 64 << 20
	agentHeartbeat = 15 * time.Second
)

// agentWriter emits NDJSON. Nothing is written before the first record, so an
// early failure is an ordinary HTTP error. A lost reader does not stop the
// turn: its answer is stored and returned when the same number is repeated.
type agentWriter struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	started bool
	closed  bool
}

func (a *agentWriter) send(v cutjob.AgentRecord) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sendLocked(v)
}
func (a *agentWriter) sendLocked(v cutjob.AgentRecord) {
	if a.closed {
		return
	}
	if !a.started {
		h := a.w.Header()
		h.Set("Content-Type", cutjob.StreamType)
		h.Set("Cache-Control", "no-store, no-transform")
		h.Set("X-Accel-Buffering", "no")
		a.started = true
	}
	if json.NewEncoder(a.w).Encode(v) != nil {
		a.closed = true
		return
	}
	_ = http.NewResponseController(a.w).Flush()
}

// finish closes the stream. It reports false when no record was sent yet and
// the caller still owns the HTTP status.
func (a *agentWriter) finish(v cutjob.AgentRecord) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.started && v.Final == nil {
		a.closed = true
		return false
	}
	a.sendLocked(v)
	a.closed = true
	return true
}

func publicTaskError(err error) string {
	switch err {
	case configdraft.ErrBillingLocked, configdraft.ErrTask, configdraft.ErrStopped, configdraft.ErrRunning, configdraft.ErrRequote,
		cutgw.ErrFrozenRejected, cutgw.ErrFrozenResponse, cutgw.ErrFrozenUnavailable:
		return err.Error()
	}
	if cutgw.AgentCode(err) != "" {
		return err.Error()
	}
	return "任务记录暂不可用"
}

func taskErrorCode(err error) string {
	switch err {
	case configdraft.ErrRunning:
		return "agent_turn_running"
	case configdraft.ErrStopped:
		return "agent_stopped"
	case configdraft.ErrTask, configdraft.ErrBillingLocked:
		return "agent_task_ended"
	}
	return cutgw.AgentCode(err)
}

func registerCutAgent(mux *http.ServeMux, s configdraft.Service) {
	handle := func(path string, limit int64, run func(w http.ResponseWriter, ctx context.Context, uid string, decode func(any) bool)) {
		mux.HandleFunc("/api/v1/cut/"+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			u := currentPrincipal(r)
			if u == nil {
				writeErr(w, 401, "请登录")
				return
			}
			if r.Method != http.MethodPost {
				writeErr(w, 405, "仅支持提交")
				return
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
			dec.DisallowUnknownFields()
			run(w, context.WithoutCancel(r.Context()), u.ID, func(v any) bool { return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF })
		})
	}
	fail := func(w http.ResponseWriter, err error) {
		status := http.StatusServiceUnavailable
		switch err {
		case cutjob.ErrAgentRequest:
			writeErr(w, 400, err.Error())
			return
		case configdraft.ErrNoSpeech:
			writeJSON(w, 409, map[string]string{"code": "agent_no_speech", "error": err.Error()})
			return
		case configdraft.ErrSpeechLimit:
			writeJSON(w, 409, map[string]string{"code": "agent_speech_limit", "error": err.Error()})
			return
		case configdraft.ErrSpeechTries:
			writeJSON(w, 409, map[string]string{"code": "agent_speech_tries", "error": err.Error()})
			return
		case configdraft.ErrNoSound:
			writeJSON(w, 409, map[string]string{"code": "agent_no_sound", "error": err.Error()})
			return
		case configdraft.ErrSoundLimit:
			writeJSON(w, 409, map[string]string{"code": "agent_sound_limit", "error": err.Error()})
			return
		case configdraft.ErrSoundTries:
			writeJSON(w, 409, map[string]string{"code": "agent_sound_tries", "error": err.Error()})
			return
		case configdraft.ErrRunning, configdraft.ErrStopped, configdraft.ErrTask:
			status = http.StatusConflict
		case configdraft.ErrBillingLocked:
			status = http.StatusLocked
		default:
			if !writeAgentError(w, err) {
				writeCutTaskError(w, err)
			}
			return
		}
		writeJSON(w, status, map[string]string{"code": taskErrorCode(err), "error": err.Error()})
	}
	handle("agent-turn", agentTurnBytes, func(w http.ResponseWriter, ctx context.Context, uid string, decode func(any) bool) {
		var req cutjob.AgentRequest
		if !decode(&req) {
			writeErr(w, 400, cutjob.ErrAgentRequest.Error())
			return
		}
		out := &agentWriter{w: w}
		stop := make(chan struct{})
		var beat sync.WaitGroup
		beat.Add(1)
		go func() {
			defer beat.Done()
			tick := time.NewTicker(agentHeartbeat)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					out.send(cutjob.AgentRecord{Ping: true})
				}
			}
		}()
		turn, err := s.AgentTurn(ctx, uid, req, func(d cutjob.AgentDelta) { out.send(cutjob.AgentRecord{Delta: &d}) })
		close(stop)
		beat.Wait()
		if err == nil {
			out.finish(cutjob.AgentRecord{Final: &turn})
			return
		}
		if !out.finish(cutjob.AgentRecord{Error: publicTaskError(err), Code: taskErrorCode(err)}) {
			fail(w, err)
		}
	})
	handle("agent-plan", 8192, func(w http.ResponseWriter, _ context.Context, uid string, decode func(any) bool) {
		var in cutjob.AgentPlan
		if !decode(&in) {
			writeErr(w, 400, cutjob.ErrAgentRequest.Error())
			return
		}
		if err := s.AgentPlan(uid, in); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ready": true})
	})
	handle("agent-speech", 32<<20, func(w http.ResponseWriter, ctx context.Context, uid string, decode func(any) bool) {
		var in cutjob.AgentSpeech
		if !decode(&in) {
			writeErr(w, 400, cutjob.ErrAgentRequest.Error())
			return
		}
		out, err := s.AgentSpeech(ctx, uid, in)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, out)
	})
	handle("agent-sound", 16<<10, func(w http.ResponseWriter, ctx context.Context, uid string, decode func(any) bool) {
		var in cutjob.AgentSound
		if !decode(&in) {
			writeErr(w, 400, cutjob.ErrAgentRequest.Error())
			return
		}
		out, err := s.AgentSound(ctx, uid, in)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, out)
	})
}
