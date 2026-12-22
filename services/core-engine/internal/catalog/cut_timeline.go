package catalog

import "encoding/json"

// CutTimeline is scoped to one verified wallet binding. Do not expose client
// project identifiers or application digests in the finance view.
func (r *Registry) CutTimeline(task, uid string) ([]CutEvent, error) {
	rows, err := r.db.Query("SELECT seq,body FROM cut_events WHERE task_id=? AND user_id=? ORDER BY seq", task, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CutEvent{}
	for rows.Next() {
		var seq int64
		var b []byte
		var e CutEvent
		if err = rows.Scan(&seq, &b); err != nil {
			return nil, err
		}
		if json.Unmarshal(b, &e) != nil || e.Task != task {
			return nil, ErrConflict
		}
		e.Seq, e.Project, e.Digest = seq, "", ""
		out = append(out, e)
	}
	return out, rows.Err()
}
