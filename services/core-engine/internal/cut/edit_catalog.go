package cut

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed edit_skills.json
var starterSkills []byte

// Only fetch public metadata. A preview must never inherit the user's cloud token.
func (s *Server) editCatalog(w http.ResponseWriter, r *http.Request) {
	base, source := strings.TrimRight(s.E.AI.cloudBase(), "/"), "cloud"
	if exe, err := os.Executable(); err == nil {
		if _, err = os.Stat(filepath.Join(filepath.Dir(exe), "skill-preview.enabled")); err == nil {
			base, source = "http://127.0.0.1:19486", "preview"
		}
	}
	// A managed release supplies cloud plans via the authenticated catalog.
	// Local editing retains the bundled rules, never a second live cloud plan list.
	if source == "cloud" {
		h := s.E.AI
		h.mu.Lock()
		managed := h.releaseLocked().managed()
		h.mu.Unlock()
		if managed {
			base = ""
		}
	}
	var data struct {
		Locked *bool             `json:"billingLocked"`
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
	reply(w, map[string]any{"skills": data.Skills, "source": source, "billingLocked": source != "cloud" || data.Locked == nil || *data.Locked}, nil)
}
