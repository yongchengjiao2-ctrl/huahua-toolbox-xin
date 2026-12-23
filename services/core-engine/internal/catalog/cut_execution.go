package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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

	// Sent is set right before the request leaves the server. Images counts the
	// pictures inside it. Quantity is in millionths of Unit, like a quote.
	Sent bool `json:",omitempty"`
	// Speech identifies the recognized audio of a multi-turn task.
	Speech   string `json:",omitempty"`
	SpeechUs int64  `json:",omitempty"`
	Images   int    `json:",omitempty"`
	Unit     string `json:",omitempty"`
	Quantity int64  `json:",omitempty"`
	// Tokens are what the provider reported, if it did.
	PromptTokens     int64 `json:",omitempty"`
	CompletionTokens int64 `json:",omitempty"`
}

// AttemptReceipt is the receipt number of one attempt in every report.
func AttemptReceipt(task string, number int) string { return fmt.Sprintf("task:%s:%d", task, number) }

// Called reports whether the provider was contacted. Attempts stored before
// the Sent field are recognized by their outcome. "started" is a request still
// in flight, or one whose answer was lost in a crash.
func (a Attempt) Called() bool {
	return a.Sent || a.HTTP != 0 || a.Status == "success" || a.Status == "started"
}

// WalkAttempts reads every stored attempt once, including failed ones: the
// site pays the provider for those too.
func (r *Registry) WalkAttempts(ctx context.Context, visit func(task string, a Attempt) error) error {
	rows, err := r.db.QueryContext(ctx, "SELECT task_id,body FROM cut_attempts ORDER BY task_id,attempt")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var task string
		var raw []byte
		var a Attempt
		if err := rows.Scan(&task, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		if err := visit(task, a); err != nil {
			return err
		}
	}
	return rows.Err()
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

func (r *Registry) CutResult(task, uid string) (string, []byte, error) {
	var state string
	var b []byte
	err := r.db.QueryRow("SELECT state,output FROM cut_executions WHERE task_id=? AND user_id=?", task, uid).Scan(&state, &b)
	if err == sql.ErrNoRows {
		return "", nil, ErrConflict
	}
	return state, b, err
}
