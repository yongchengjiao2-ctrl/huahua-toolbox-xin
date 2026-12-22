package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type CutBill struct {
	Ledger   string `json:"ledgerId"`
	Net      int64  `json:"chargedMicros"`
	Released int64  `json:"releasedMicros"`
	At       int64  `json:"at"`
}

// Repair a gap after a wallet commit and seed pre-event execution rows without
// overwriting their actual states. Never recreate missing delivery evidence.
func (r *Registry) CutCheckpoint(task, uid, hash, project, feature string, micros int64) (CutEvent, error) {
	var e CutEvent
	tx, err := r.db.Begin()
	if err != nil {
		return e, err
	}
	defer tx.Rollback()
	var state string
	var b []byte
	err = tx.QueryRow(`SELECT state,(SELECT body FROM cut_events WHERE task_id=c.task_id AND user_id=c.user_id ORDER BY seq DESC LIMIT 1)
 FROM cut_executions c WHERE task_id=? AND user_id=? AND config_hash=?`, task, uid, hash).Scan(&state, &b)
	if err == sql.ErrNoRows {
		if _, err = tx.Exec("INSERT INTO cut_executions(task_id,user_id,config_hash,state) VALUES(?,?,?,'confirmed')", task, uid, hash); err != nil {
			return e, err
		}
		state = "confirmed"
	} else if err != nil {
		return e, err
	}
	if len(b) == 0 {
		switch state {
		case "confirmed", "queued", "running", "failed", "cancelled", "expired":
		default:
			return e, ErrConflict
		}
		e = CutEvent{Task: task, Project: project, Feature: feature, Micros: micros, State: state, Phase: state}
		if err = appendCutEvent(tx, uid, e); err != nil {
			return e, err
		}
	} else if json.Unmarshal(b, &e) != nil || e.State != state || e.Task != task || e.Project != project {
		return e, ErrConflict
	}
	return e, tx.Commit()
}

func (r *Registry) StopStaleCut(task, uid, expected, outcome string) error {
	err := r.transition(task, uid, func(e *CutEvent) bool {
		if e.State != expected || e.Bill != nil {
			return false
		}
		switch expected {
		case "confirmed", "queued", "running", "ready":
		default:
			return false
		}
		e.State, e.Phase, e.Error = outcome, outcome, "已超时，未确认交付"
		if outcome == "interrupted" {
			e.Error = "服务重启，执行中断"
		}
		return true
	}, nil)
	if err == nil {
		if fn, ok := r.cutCancels.Load(task); ok {
			fn.(context.CancelFunc)()
		}
	}
	return err
}
func (r *Registry) PublishCutBill(task, uid, state string, b CutBill) error {
	replay := false
	err := r.transition(task, uid, func(e *CutEvent) bool {
		if e.State != state {
			return false
		}
		if e.Bill != nil {
			replay = *e.Bill == b
			return false
		}
		e.Bill = &b
		e.Phase = "released"
		if state == "applied" {
			e.Phase = "settled"
		}
		return true
	}, nil)
	if replay {
		return nil
	}
	return err
}

type CutReview struct {
	Reason  string `json:"reason"`
	Opened  int64  `json:"opened"`
	Handled int64  `json:"handled"`
	Actor   string `json:"actor"`
	Note    string `json:"note"`
}

func (r *Registry) FlagCut(task, uid, reason string) error {
	_, err := r.db.Exec("INSERT INTO cut_reconciliation(task_id,user_id,reason,opened) VALUES(?,?,?,?) ON CONFLICT DO NOTHING", task, uid, reason, time.Now().UnixMilli())
	return err
}
func (r *Registry) CutReviews() (map[string][]CutReview, error) {
	rows, err := r.db.Query("SELECT task_id,reason,opened,handled,actor,note FROM cut_reconciliation ORDER BY opened DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string][]CutReview{}
	for rows.Next() {
		var id string
		var v CutReview
		if err = rows.Scan(&id, &v.Reason, &v.Opened, &v.Handled, &v.Actor, &v.Note); err != nil {
			return nil, err
		}
		m[id] = append(m[id], v)
	}
	return m, rows.Err()
}
func (r *Registry) ResolveCut(task, uid, reason, actor, note string) error {
	res, err := r.db.Exec("UPDATE cut_reconciliation SET handled=?,actor=?,note=? WHERE task_id=? AND user_id=? AND reason=? AND handled=0", time.Now().UnixMilli(), actor, note, task, uid, reason)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	return nil
}
func (r *Registry) RunCutRecovery(recover func(time.Time, bool)) {
	recover(time.Now(), true)
	go func() {
		timer := time.NewTicker(time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-r.cutStop:
				return
			case now := <-timer.C:
				recover(now, false)
			}
		}
	}()
}
