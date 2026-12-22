package catalog

import (
	"context"
	"encoding/json"
)

// WalkSkillAttempts scans immutable execution snapshots once, without an
// extra SQL query per order or decoding any user input or output media.
func (r *Registry) WalkSkillAttempts(ctx context.Context, applied map[string]string, visit func(task string, a Attempt) error) error {
	if len(applied) == 0 {
		return nil
	}
	rows, err := r.db.QueryContext(ctx, "SELECT task_id,body FROM cut_attempts ORDER BY task_id,attempt")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var task string
		var raw []byte
		if err := rows.Scan(&task, &raw); err != nil {
			return err
		}
		if applied[task] == "" {
			continue
		}
		var row struct {
			Attempt
			Simulated, Preview bool
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return err
		}
		if row.Simulated || row.Preview || row.Status != "success" || row.Finished == nil {
			continue
		}
		if err := visit(task, row.Attempt); err != nil {
			return err
		}
	}
	return rows.Err()
}
