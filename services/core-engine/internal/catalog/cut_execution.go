package catalog

import (
	"database/sql"
	"encoding/json"
	"time"
)

// Attempt retains server-only provenance, never input bytes or provider secrets.
type Attempt struct {
	Number                                                            int
	Step, Feature, Route, Channel, Model, Account, Supplier, Protocol string
	CredentialVersion                                                 int64
	Skills                                                            json.RawMessage
	Started                                                           time.Time
	Finished                                                          *time.Time
	Status                                                            string
	HTTP                                                              int
	ProviderID, ReportedModel, ResponseDigest                         string
}

func (r *Registry) ClaimCut(task, uid, hash string) (bool, error) {
	res, err := r.db.Exec("INSERT INTO cut_executions(task_id,user_id,config_hash,state) VALUES(?,?,?,'running') ON CONFLICT DO NOTHING", task, uid, hash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *Registry) SaveAttempt(task string, a Attempt) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("INSERT INTO cut_attempts VALUES(?,?,?) ON CONFLICT(task_id,attempt) DO UPDATE SET body=excluded.body", task, a.Number, b)
	return err
}

func (r *Registry) CutAttempts(task string) ([]Attempt, error) {
	rows, err := r.db.Query("SELECT body FROM cut_attempts WHERE task_id=? ORDER BY attempt", task)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Attempt
	for rows.Next() {
		var b []byte
		var a Attempt
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *Registry) FinishCut(task, state string, output []byte) error {
	_, err := r.db.Exec("UPDATE cut_executions SET state=?,output=?,updated_at=CURRENT_TIMESTAMP WHERE task_id=? AND state='running'", state, output, task)
	return err
}

func (r *Registry) CutResult(task, uid string) (string, []byte, error) {
	var state string
	var b []byte
	err := r.db.QueryRow("SELECT state,output FROM cut_executions WHERE task_id=? AND user_id=?", task, uid).Scan(&state, &b)
	if err == sql.ErrNoRows {
		return "", nil, ErrConflict
	}
	return state, b, err
}

func (r *Registry) AckCut(task, uid string, rev int64) error {
	res, err := r.db.Exec("UPDATE cut_executions SET state='applied',applied_revision=?,updated_at=CURRENT_TIMESTAMP WHERE task_id=? AND user_id=? AND (state='ready' OR (state='applied' AND applied_revision=?))", rev, task, uid, rev)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	return nil
}
