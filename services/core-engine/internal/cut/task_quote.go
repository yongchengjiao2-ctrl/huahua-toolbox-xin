package cut

import (
	"encoding/json"

	"net/http"
	"net/url"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/cutjob"
)

// Only metadata and the project fingerprint leave the desktop. No script,
// filenames, media paths or cloud credentials are sent to the web UI.
func (s *Server) taskQuote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID string `json:"projectId"`
		Hash      string `json:"hash"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.E.GetProject(in.ProjectID)
	if err != nil {
		fail(w, 400, err)
		return
	}
	h := s.E.AI
	h.mu.Lock()
	var features []string
	if c := h.releaseLocked(); c.managed() {
		for _, plan := range c.data.Plans {
			if plan.Hash == in.Hash {
				for _, rate := range plan.Rates {
					features = append(features, rate.FeatureID)
				}
			}
		}
	}
	h.mu.Unlock()
	input, err := s.E.publishedInput(r.Context(), p, features)
	if err != nil {
		fail(w, 400, err)
		return
	}
	client, _ := url.ParseQuery(clientQuery)
	payload := map[string]any{
		"projectId": p.ID, "projectRev": p.Rev, "inputHash": cutjob.Hash(input),
		"hash": in.Hash, "characters": utf8.RuneCountInString(p.Script), "images": len(input.Frames), "durationUs": input.Duration(),
		"client": map[string]any{"version": cutClientVersion, "schema": 1, "features": client["feature"]},
	}
	var out json.RawMessage
	err = s.E.AI.cloudJSON(r.Context(), "POST", gwPrefix+"/task-quotes", payload, &out, nil)
	reply(w, out, err)
}

func (s *Server) taskConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		QuoteID   string `json:"quoteId"`
		RequestID string `json:"requestId"`
		Digest    string `json:"requestDigest"`
		Accepted  *int64 `json:"acceptedMicros"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var out json.RawMessage
	err := s.E.AI.cloudJSON(r.Context(), "POST", gwPrefix+"/task-confirmations", in, &out, nil)
	reply(w, out, err)
}
