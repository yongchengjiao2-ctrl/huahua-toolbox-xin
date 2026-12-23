package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// CutEvent is a complete, display-safe checkpoint. Sequence numbers come from
// the same transaction as the state transition. Never include request media.
type CutEvent struct {
	AudioUs int64    `json:"audioUs,omitempty"`
	Bill    *CutBill `json:"bill,omitempty"`
	Seq     int64    `json:"seq"`
	Task    string   `json:"taskId"`
	Project string   `json:"projectId"`
	Feature string   `json:"featureId"`
	Micros  int64    `json:"micros"`
	State   string   `json:"state"`
	Phase   string   `json:"phase"`
	Step    string   `json:"step,omitempty"`
	Done    int      `json:"done"`
	Total   int      `json:"total,omitempty"`
	Retries int      `json:"retries"`
	Started int64    `json:"startedAt,omitempty"`
	At      int64    `json:"at"`
	Elapsed int64    `json:"elapsedMs"`
	StepMS  int64    `json:"stepMs,omitempty"`
	Error   string   `json:"error,omitempty"`
	Digest  string   `json:"digest,omitempty"`
	Applied int64    `json:"appliedRevision,omitempty"`
	Turns   int      `json:"turns,omitempty"`
}

func appendCutEvent(tx *sql.Tx, uid string, e CutEvent) error {
	e.At = time.Now().UnixMilli()
	if e.Bill == nil && e.Started > 0 && e.State != "applied" && e.State != "expired" {
		e.Elapsed = max(0, e.At-e.Started)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO cut_events(task_id,user_id,project,body) VALUES(?,?,?,?)", e.Task, uid, e.Project, b)
	return err
}

func (r *Registry) RegisterCut(task, uid, project, feature, hash string, micros int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("INSERT INTO cut_executions(task_id,user_id,config_hash,state) VALUES(?,?,?,'confirmed') ON CONFLICT DO NOTHING", task, uid, hash)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 1 {
		err = appendCutEvent(tx, uid, CutEvent{Task: task, Project: project, Feature: feature, Micros: micros, State: "confirmed", Phase: "confirmed"})
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// A single SQLite connection serializes each compare-and-update. Cancellation
// cannot be overwritten by a late provider response.
func (r *Registry) transition(task, uid string, change func(*CutEvent) bool, output []byte) error {
	return r.transitionWith(task, uid, change, output, nil)
}

func (r *Registry) transitionWith(task, uid string, change func(*CutEvent) bool, output []byte, also func(*sql.Tx) error) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var b []byte
	var event CutEvent
	if err = tx.QueryRow("SELECT body FROM cut_events WHERE task_id=? AND user_id=? ORDER BY seq DESC LIMIT 1", task, uid).Scan(&b); err != nil {
		return ErrConflict
	}
	if json.Unmarshal(b, &event) != nil {
		return ErrConflict
	}
	old := event.State
	if !change(&event) {
		return ErrConflict
	}
	res, err := tx.Exec("UPDATE cut_executions SET state=?,output=?,applied_revision=?,updated_at=CURRENT_TIMESTAMP WHERE task_id=? AND user_id=? AND state=?", event.State, output, event.Applied, task, uid, old)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	if err = appendCutEvent(tx, uid, event); err != nil {
		return err
	}
	if also != nil {
		if err = also(tx); err != nil {
			return err
		}
	}
	if event.Turns > 0 && !unfinished(event.State) {
		if _, err = tx.Exec("DELETE FROM cut_turns WHERE task_id=?", task); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Registry) QueueCut(task, uid string, total int) error {
	return r.transition(task, uid, func(e *CutEvent) bool {
		if e.State != "confirmed" {
			return false
		}
		e.Phase, e.State, e.Total, e.Started = "queued", "queued", total, time.Now().UnixMilli()
		return true
	}, nil)
}

func (r *Registry) StartCut(ctx context.Context, task, uid string) (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	r.cutCancels.Store(task, cancel)
	var state string
	if err := r.db.QueryRow("SELECT state FROM cut_executions WHERE task_id=? AND user_id=?", task, uid).Scan(&state); err != nil || state != "queued" {
		cancel()
		r.cutCancels.Delete(task)
		return nil, nil, ErrConflict
	}
	release := func() { cancel(); r.cutCancels.Delete(task) }
	select {
	case r.cutSlots <- struct{}{}:
	case <-ctx.Done():
		release()
		return nil, nil, ctx.Err()
	}
	done := func() { <-r.cutSlots; release() }
	err := r.transition(task, uid, func(e *CutEvent) bool {
		if e.State != "queued" {
			return false
		}
		e.State, e.Phase = "running", "running"
		return true
	}, nil)
	if err != nil {
		done()
		return nil, nil, err
	}
	return ctx, done, nil
}

func (r *Registry) CutStep(task, uid, phase, step, msg string, ms int64) error {
	return r.transition(task, uid, func(e *CutEvent) bool {
		if e.State != "running" {
			return false
		}
		e.Phase, e.Step, e.StepMS = phase, step, ms
		if phase != "retry" {
			e.Error = msg
		}
		if phase == "retry" {
			e.Retries++
		}
		if phase == "step_done" {
			e.Done++
		}
		return true
	}, nil)
}

func (r *Registry) FinishCut(task, uid, state, msg, digest string, output []byte) error {
	return r.FinishCutMeasured(task, uid, state, msg, digest, output, 0)
}

// Persist provider-measured duration with the encrypted result, before
// delivery acknowledgement can discard the audio or recovery can run.
func (r *Registry) FinishCutMeasured(task, uid, state, msg, digest string, output []byte, audioUs int64) error {
	return r.transition(task, uid, func(e *CutEvent) bool {
		if e.State != "running" && e.State != "queued" {
			return false
		}
		e.AudioUs = audioUs
		e.State, e.Phase, e.Error, e.Digest = state, state, msg, digest
		return true
	}, output)
}

func (r *Registry) CancelCut(task, uid string) error { return r.StopCut(task, uid, "用户取消") }

// StopCut ends an unfinished task with a public reason. The caller reconciles
// the wallet afterwards, exactly as for a cancellation by the user.
func (r *Registry) StopCut(task, uid, reason string) error {
	err := r.transition(task, uid, func(e *CutEvent) bool {
		// A plan of the multi-turn agent is delivered by executing it. Until
		// then it can still be given up.
		if e.State != "running" && e.State != "queued" && e.State != "confirmed" && !(e.State == "ready" && e.Turns > 0) {
			return false
		}
		e.State, e.Phase, e.Error = "cancelled", "cancelled", reason
		return true
	}, nil)
	if err == nil {
		if fn, ok := r.cutCancels.Load(task); ok {
			fn.(context.CancelFunc)()
		}
	}
	return err
}

func (r *Registry) AckCut(task, uid, project, digest string, rev int64) error {
	replay := false
	err := r.transition(task, uid, func(e *CutEvent) bool {
		if e.Digest != digest || e.Project != project || digest == "" {
			return false
		}
		if e.State == "applied" && e.Applied == rev {
			replay = true
			return false
		}
		if e.State != "ready" || time.Since(time.UnixMilli(e.At)) >= 24*time.Hour {
			return false
		}
		e.State, e.Phase, e.Applied = "applied", "applied", rev
		return true
	}, nil)
	if replay {
		return nil
	}
	return err
}

func (r *Registry) CutEvents(uid, project string, after int64) ([]CutEvent, error) {
	query := "SELECT seq,body FROM cut_events WHERE seq>?"
	args := []any{after}
	if uid != "" {
		query += " AND user_id=? AND project=?"
		args = append(args, uid, project)
	}
	rows, err := r.db.Query(query+" ORDER BY seq LIMIT 200", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CutEvent{}
	for rows.Next() {
		var b []byte
		var seq int64
		var e CutEvent
		if err = rows.Scan(&seq, &b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &e); err != nil {
			return nil, err
		}
		e.Seq = seq
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *Registry) cleanCutResults() {
	timer := time.NewTicker(time.Hour)
	defer timer.Stop()
	for {
		r.expireCutResults()
		select {
		case <-r.cutStop:
			return
		case <-timer.C:
		}
	}
}

func (r *Registry) expireCutResults() {
	rows, err := r.db.Query("SELECT task_id,user_id FROM cut_executions WHERE state='ready' AND updated_at<=datetime('now','-24 hours')")
	if err != nil {
		return
	}
	var ids [][2]string
	for rows.Next() {
		var pair [2]string
		if rows.Scan(&pair[0], &pair[1]) == nil {
			ids = append(ids, pair)
		}
	}
	rows.Close()
	for _, pair := range ids {
		_ = r.transition(pair[0], pair[1], func(e *CutEvent) bool {
			if e.State != "ready" {
				return false
			}
			e.State, e.Phase, e.Error = "expired", "expired", "结果缓存已过期"
			return true
		}, nil)
	}

}

// UpgradeCutResults wraps HH-27 previews before the HTTP endpoints are served.
// Old applied output is discarded. An upgrade never replays a provider request.
func (r *Registry) UpgradeCutResults(protect func(string, string, []byte) ([]byte, error)) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for {
		var e CutEvent
		var uid string
		var raw []byte
		var expired bool
		err = tx.QueryRow(`SELECT task_id,user_id,state,output,COALESCE(applied_revision,0),updated_at<=datetime('now','-24 hours')
 FROM cut_executions c WHERE state IN ('ready','applied') AND NOT EXISTS
 (SELECT 1 FROM cut_events WHERE task_id=c.task_id) LIMIT 1`).Scan(&e.Task, &uid, &e.State, &raw, &e.Applied, &expired)
		if err == sql.ErrNoRows {
			break
		}
		if err != nil {
			return err
		}
		var out cutjob.Output
		var sealed []byte
		if json.Unmarshal(raw, &out) != nil || out.Task != e.Task || out.Project == "" {
			e.State = "expired"
		} else {
			e.Project, e.Feature, e.Digest = out.Project, out.Result.Feature, cutjob.Hash(out)
			if e.State == "ready" {
				if expired {
					e.State = "expired"
				} else {
					sealed, err = protect(e.Task, uid, raw)
					if err != nil {
						return err
					}
				}
			}
		}
		e.Phase = e.State
		if _, err = tx.Exec("UPDATE cut_executions SET output=?,state=? WHERE task_id=?", sealed, e.State, e.Task); err != nil {
			return err
		}
		if err = appendCutEvent(tx, uid, e); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LatestCutEvents reads one checkpoint per task from a single SQLite snapshot.
func (r *Registry) LatestCutEvents() ([]CutEvent, error) {
	rows, err := r.db.Query("SELECT body FROM cut_events WHERE seq IN (SELECT MAX(seq) FROM cut_events GROUP BY task_id)")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CutEvent
	for rows.Next() {
		var raw []byte
		var e CutEvent
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
