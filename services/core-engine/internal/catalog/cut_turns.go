package catalog

import (
	"context"
	"database/sql"
	"time"
)

// A multi-turn task stays "running" between provider requests. Turns counts
// the requests started so far; it is zero for every single-request task.
// Answers are sealed by the caller and only live until the task ends.

const cutTurnTable = `CREATE TABLE IF NOT EXISTS cut_turns(
 task_id TEXT NOT NULL,key TEXT NOT NULL,user_id TEXT NOT NULL,body BLOB NOT NULL,PRIMARY KEY(task_id,key))`

// Idle returns the moment from which an unattended task may expire. A long
// multi-turn task never does as long as something happens.
func (e CutEvent) Idle() time.Time {
	if e.Turns > 0 {
		return time.UnixMilli(e.At)
	}
	return time.UnixMilli(e.Started)
}

func unfinished(state string) bool {
	return state == "confirmed" || state == "queued" || state == "running" || state == "ready"
}

func (r *Registry) CutTurn(task, uid, key string) ([]byte, bool, error) {
	var body []byte
	err := r.db.QueryRow("SELECT body FROM cut_turns WHERE task_id=? AND user_id=? AND key=?", task, uid, key).Scan(&body)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	return body, err == nil, err
}

// CutTurnKeys lists the stored answers of a task whose key starts with prefix.
func (r *Registry) CutTurnKeys(task, uid, prefix string) ([]string, error) {
	rows, err := r.db.Query("SELECT key FROM cut_turns WHERE task_id=? AND user_id=? AND substr(key,1,?)=?", task, uid, len(prefix), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, rows.Err()
}

// HoldCut admits one provider request of a task at a time and makes it
// abortable by a cancellation.
func (r *Registry) HoldCut(ctx context.Context, task string) (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	if _, busy := r.cutCancels.LoadOrStore(task, cancel); busy {
		cancel()
		return nil, nil, ErrConflict
	}
	release := func() { r.cutCancels.Delete(task); cancel() }
	select {
	case r.cutSlots <- struct{}{}:
	case <-ctx.Done():
		release()
		return nil, nil, ctx.Err()
	}
	return ctx, func() { <-r.cutSlots; release() }, nil
}

// StartTurn accepts the next turn, or the current one again after a failure.
func (r *Registry) StartTurn(task, uid string, seq int, step string) error {
	return r.transition(task, uid, func(e *CutEvent) bool {
		switch {
		case e.State == "confirmed" && seq == 1:
			e.State, e.Total, e.Started = "running", 1, time.Now().UnixMilli()
		case e.State == "running" && e.Turns > 0 && (seq == e.Turns || seq == e.Turns+1):
		default:
			return false
		}
		e.Turns, e.Phase, e.Step, e.StepMS, e.Error = seq, "turn_started", step, 0, ""
		return true
	}, nil)
}

// SaveTurn commits an answer together with the progress it represents, so a
// repeated request finds either both or neither.
func (r *Registry) SaveTurn(task, uid, key, step string, ms int64, body []byte) error {
	return r.transitionWith(task, uid, func(e *CutEvent) bool {
		if e.State != "running" || e.Turns == 0 {
			return false
		}
		e.Phase, e.Step, e.StepMS, e.Error = "turn_done", step, ms, ""
		return true
	}, nil, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO cut_turns(task_id,key,user_id,body) VALUES(?,?,?,?) ON CONFLICT DO NOTHING", task, key, uid, body)
		return err
	})
}

// ReadyPlan ends planning. Repeating the same report is not an error: the
// desktop uses it to learn whether the task may still be executed.
func (r *Registry) ReadyPlan(task, uid string, seq int, digest string) error {
	replay := false
	err := r.transition(task, uid, func(e *CutEvent) bool {
		if e.State == "ready" && e.Turns == seq && e.Digest == digest && time.Since(time.UnixMilli(e.At)) < 24*time.Hour {
			replay = true
			return false
		}
		if e.State != "running" || e.Turns != seq || digest == "" {
			return false
		}
		e.State, e.Phase, e.Digest, e.Done, e.Error = "ready", "ready", digest, e.Total, ""
		return true
	}, nil)
	if replay {
		return nil
	}
	return err
}
