package membership

type ApplicationUsage struct {
	Settlements int   `json:"settlements"`
	Micros      int64 `json:"micros"`
}

// ApplicationUsage counts final personal and team settlements once. Older records
// without an origin stay unassigned rather than inferring an app from a shared scene.
func (e *Engine) ApplicationUsage(userID string) map[string]ApplicationUsage {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]ApplicationUsage{}
	for _, r := range e.data.Reservations {
		if r == nil || r.AppID == "" || r.Status != ReservationSettled || (userID != "" && r.UserID != userID) {
			continue
		}
		u := out[r.AppID]
		u.Settlements++
		u.Micros += r.SettledMicros
		out[r.AppID] = u
	}
	return out
}
