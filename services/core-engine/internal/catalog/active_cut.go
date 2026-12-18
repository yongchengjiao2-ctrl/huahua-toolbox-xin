package catalog

// WithRouteRemoval excludes both release transitions and wallet confirmations.
func (r *Registry) WithRouteRemoval(fn func() error) error {
	r.releaseMu.Lock()
	defer r.releaseMu.Unlock()
	return fn()
}

func (r *Registry) PendingCutHashes() ([]string, error) {
	rows, err := r.db.Query("SELECT DISTINCT config_hash FROM cut_executions WHERE state IN ('confirmed','queued','running','ready')")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, err
		}
		out = append(out, hash)
	}
	return out, rows.Err()
}
