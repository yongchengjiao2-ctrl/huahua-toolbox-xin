package cut

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"unicode/utf8"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/planquote"
	"slices"
)

// errEmptyTimeline is found before anything reaches the cloud: no hold exists.
var errEmptyTimeline = errors.New("时间线还是空的，先把素材放到时间线再发送。积分没有动")

// Only metadata and the project fingerprint leave the desktop. No script,
// filenames, media paths or cloud credentials are sent to the web UI.
func (s *Server) taskQuote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Agent          *agentTurn `json:"agent,omitempty"`
		SelectedExtras []string   `json:"selectedExtras,omitempty"`
		ProjectID      string     `json:"projectId"`
		Hash           string     `json:"hash"`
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
	var published catalog.ClientPlan
	if c := h.releaseLocked(); c.managed() {
		for _, plan := range c.data.Plans {
			if plan.Hash == in.Hash {
				published = plan
				for _, rate := range plan.Rates {
					features = append(features, rate.FeatureID)
				}
			}
		}
	}
	h.mu.Unlock()
	features, err = published.Pricing.SelectSteps(published.FeatureID, features, in.SelectedExtras)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if in.Agent != nil && in.Hash != in.Agent.Hash {
		fail(w, 409, errChanged)
		return
	}
	input, err := s.E.turnInput(r.Context(), p, features, in.Agent)
	if err != nil {
		fail(w, 400, err)
		return
	}
	client, _ := url.ParseQuery(clientQuery)
	sources, timeline := input.QuotedMaterialUs(published.FeatureID, published.Pricing != nil), input.TimelineUs()
	if v := published.Pricing; timeline == 0 && v != nil && v.Unit == "minute" && v.Basis == "output" {
		fail(w, 400, errEmptyTimeline)
		return
	}
	payload := map[string]any{
		"narrationCharacters": utf8.RuneCountInString(cutjob.RoughScript(input.Script)),
		"sourceDurationUs":    sources, "timelineDurationUs": timeline,
		"projectId": p.ID, "projectRev": p.Rev, "inputHash": cutjob.Hash(input),
		"hash": in.Hash, "characters": utf8.RuneCountInString(input.Script), "images": len(input.Frames), "durationUs": input.Duration(),
		"client": map[string]any{"version": cutClientVersion, "schema": 1, "features": client["feature"]},
	}
	if len(in.SelectedExtras) > 0 {
		payload["selectedExtras"] = in.SelectedExtras
	}
	if err := h.checkTurn(in.Agent); err != nil {
		fail(w, 409, err)
		return
	}
	var out json.RawMessage
	err = s.E.AI.cloudJSON(r.Context(), "POST", gwPrefix+"/task-quotes", payload, &out, nil)
	if err == nil {
		var quote planquote.TaskQuote
		dims := planquote.Dimensions{Characters: int64(utf8.RuneCountInString(input.Script)), DurationUs: input.Duration(), SourceDurationUs: sources, TimelineDurationUs: timeline, SelectedExtras: in.SelectedExtras}
		if json.Unmarshal(out, &quote) != nil || !h.matchesRuntime(quote) || published.Pricing != nil && planquote.Validate(published, dims, quote) != nil {
			fail(w, 409, errors.New("报价与已选套餐或加价项不一致，请刷新后重试"))
			return
		}
	}
	reply(w, out, err)
}

// Match the live account before exposing any discounted quote to the UI.
func (h *AIHub) matchesRuntime(q planquote.TaskQuote) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	cat := h.catalog
	if cat == nil || cat.RuntimeMode == "" {
		return !q.TestAccess
	}
	c := h.releaseLocked()
	if cat.BillingLocked || !c.managed() || !c.gatewayReady || c.offline || c.data.Restricted || h.cloudUser == nil || q.TestAccess != cat.TestAccess || q.RuntimeRev != cat.RuntimeRev {
		return false
	}
	if !q.TestAccess {
		return cat.RuntimeMode == "live"
	}
	if cat.RuntimeMode != "test" || q.RuntimeRev <= 0 || q.Final != 0 {
		return false
	}
	for _, line := range q.Lines {
		if line.Final != 0 {
			return false
		}
	}
	return true
}

// Only priced optional audio steps may be omitted from the published list.
func matchesQuoteSteps(plan catalog.ClientPlan, expected, actual []string) bool {
	var selected []string
	for _, id := range actual {
		if plan.Pricing.ExtraPoints(id) > 0 {
			selected = append(selected, id)
		}
	}
	active, err := plan.Pricing.SelectSteps(plan.FeatureID, expected, selected)
	return err == nil && slices.Equal(active, actual)
}

func (s *Server) taskConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Agent     *agentTurn `json:"agent,omitempty"`
		QuoteID   string     `json:"quoteId"`
		RequestID string     `json:"requestId"`
		Digest    string     `json:"requestDigest"`
		Accepted  *int64     `json:"acceptedMicros"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if t := in.Agent; t != nil {
		if err := s.E.AI.checkTurn(t); err != nil {
			fail(w, 409, err)
			return
		}
		p, err := s.E.GetProject(t.Project)
		if err != nil || p.Rev != t.Rev {
			fail(w, 409, errors.New("草稿已变更，请重新报价"))
			return
		}
		in.Agent = nil // never forward local user text during confirmation
	}
	var out json.RawMessage
	err := s.E.AI.cloudJSON(r.Context(), "POST", gwPrefix+"/task-confirmations", in, &out, nil)
	reply(w, out, err)
}
