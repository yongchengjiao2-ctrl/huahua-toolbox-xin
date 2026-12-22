package siteadmin

import ac "huahua-toolbox/core-engine/internal/admincontract"

// DownloadEvents exposes neither network metadata nor local filenames.
func (s *Service) DownloadEvents(userID, releaseID string) []ac.Event {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	var out []ac.Event
	for _, d := range s.store.state.DownloadLogs {
		if (userID != "" && d.UserID == userID) || (releaseID != "" && d.ReleaseID == releaseID) {
			out = append(out, ac.New("download.recorded", d.ID, d.CreatedAt, "succeeded", ac.Links{UserID: ac.ID(d.UserID), ReleaseID: ac.ID(d.ReleaseID)}))
		}
	}
	return out
}
