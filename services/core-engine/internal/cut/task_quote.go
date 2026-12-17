package cut

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"unicode/utf8"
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
	raw, err := json.Marshal(p)
	if err != nil {
		fail(w, 400, err)
		return
	}
	duration := p.DurationUs()
	var sourceDuration int64
	images := 0
	for _, m := range p.Media {
		if m.Kind == "image" || m.Kind == "video" {
			images++
		}
		if m.DurationUs > 0 {
			if m.DurationUs > 60000000000-sourceDuration {
				sourceDuration = 60000000001
			} else {
				sourceDuration += m.DurationUs
			}
		}
	}
	if duration == 0 {
		duration = sourceDuration
	}
	client, _ := url.ParseQuery(clientQuery)
	payload := map[string]any{
		"projectId": p.ID, "projectRev": p.Rev, "inputHash": fmt.Sprintf("%x", sha256.Sum256(raw)),
		"hash": in.Hash, "characters": utf8.RuneCountInString(p.Script), "images": images, "durationUs": duration,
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
