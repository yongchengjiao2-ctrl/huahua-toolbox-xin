package cutgw

import (
	"encoding/json"
	"net/http"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

// Admin-only, under channelMu. Neither the working copy nor any user input
// is used as a source of platform defaults.
func (g *Gateway) promptBaseline(w http.ResponseWriter, r *http.Request, d channelFile, set *editSkillSet) {
	q := r.URL.Query()
	id, feature, route := q.Get("baseline"), q.Get("featureId"), q.Get("routeId")
	chain, err := set.preview(id)
	if err != nil || len(chain) == 0 || chain[len(chain)-1].Layer != layerPlan || chain[len(chain)-1].FeatureID != feature {
		apiError(w, 400, "baseline", "未找到当前功能的 Skill")
		return
	}
	defaults, err := (channelFile{}).editCatalog()
	if err != nil {
		apiError(w, 500, "baseline", "内置模板读取失败")
		return
	}
	result := map[string]any{"rev": set.Rev, "steps": chain}
	for _, v := range defaults.Skills {
		if v.ID == id && v.FeatureID == feature {
			result["template"] = v.Prompt
			break
		}
	}
	// Select only saved steps that actually use the selected prompt.
	for _, flow := range d.Workflows {
		if flow.FeatureID != feature || flow.PlanID != id {
			continue
		}
		for _, s := range flow.Steps {
			if s.active() && s.FeatureID == feature && s.SkillID == id && (route == "" || route == s.Primary.RouteID) {
				route = s.Primary.RouteID
				result["bound"] = true
				result["stepId"] = s.ID
				result["stepPrompt"] = s.Prompt
				break
			}
		}
	}
	protocol := ""
	for _, v := range g.store.Routes() {
		if v.ID != route || catalog.CutFeatureID(defaultStr(v.Capability, defaultCap(v.Kind)), v.Mode) != feature {
			continue
		}
		if v.Kind == KindChat {
			protocol = "chat"
		}
		for _, ch := range d.Items {
			if ch.ID != v.ChannelID || ch.BaseURL != v.BaseURL {
				continue
			}
			for _, m := range ch.Models {
				if m.ID == v.Model && m.matchesRoute(v) {
					protocol = m.Protocol
				}
			}
		}
		break
	}
	result["protocol"] = protocol
	// Render the actual system suffix without submitting a request or including
	// endpoint, model, project data, credentials or admin-only target options.
	switch feature {
	case "cut.agent", "cut.vision", "cut.copywrite", "cut.translate", "cut.title":
		raw := frozenChat(FrozenStep{FeatureID: feature}, FrozenTarget{Protocol: protocol}, cutjob.Input{}, nil)
		// Vision's second message contains an array. Only decode the system message.
		var chat struct {
			Messages []json.RawMessage
			Tools    json.RawMessage
			Format   json.RawMessage `json:"response_format"`
		}
		if json.Unmarshal(raw, &chat) != nil || len(chat.Messages) == 0 {
			apiError(w, 500, "baseline", "无法生成输出约束")
			return
		}
		var sys struct{ Content string }
		if json.Unmarshal(chat.Messages[0], &sys) != nil {
			apiError(w, 500, "baseline", "无法读取输出约束")
			return
		}
		result["suffix"] = sys.Content
		result["tools"] = chat.Tools
		result["format"] = chat.Format
	}
	writeJSON(w, 200, result)
}
