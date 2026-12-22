package cut

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

//go:embed edit_skills.json
var starterSkills []byte

// Only fetch public metadata. A preview must never inherit the user's cloud token.
func (s *Server) editCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	base, source := "", "builtin"
	// A local preview marker is never a source of online plans for a signed-in desktop.
	managed := false
	if s.E != nil && s.E.AI != nil {
		h := s.E.AI
		h.mu.Lock()
		managed = h.requireRelease && h.CloudTok != ""
		h.mu.Unlock()
	}
	if exe, err := os.Executable(); err == nil && !managed {
		if _, err = os.Stat(filepath.Join(filepath.Dir(exe), "skill-preview.enabled")); err == nil {
			base, source = "http://127.0.0.1:19486", "preview"
		}
	}
	// Only an explicit local preview may replace the bundled local rules.
	// Public /edit-skills exposes drafts even before the first release.
	var data struct {
		Skills []json.RawMessage `json:"skills"`
	}
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(r.Context(), "GET", base+gwPrefix+"/edit-skills", nil)
	if err == nil && base != "" {
		if res, err := client.Do(req); err == nil {
			defer res.Body.Close()
			if res.StatusCode == 200 {
				b, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
				if err != nil || json.Unmarshal(b, &data) != nil {
					data.Skills = nil
				}
			}
		}
	}
	if data.Skills == nil {
		source = "builtin"
		if err := json.Unmarshal(starterSkills, &data); err != nil {
			reply(w, nil, err)
			return
		}
	}
	reply(w, map[string]any{"skills": data.Skills, "source": source, "billingLocked": true}, nil)
}
