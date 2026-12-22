package cutgw

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
)

type skillUsageItem struct {
	FeatureID string `json:"featureId"`
	SkillID   string `json:"skillId"`
	Users     int    `json:"users"`
	Calls     int    `json:"calls"`
}

// BindSkillUsage attaches existing settlement and attempt stores at startup.
// Never infer usage from the current draft, a quote or the client request.
func (g *Gateway) BindSkillUsage(reg *catalog.Registry, members *membership.Engine) {
	g.releases = reg
	g.store.pendingHashes = func() []string {
		var hashes []string
		if members != nil {
			for _, t := range members.CutBindings() {
				if t.Settlement.Outcome == "" {
					hashes = append(hashes, t.ConfigHash)
				}
			}
		}
		return hashes
	}
	g.skillUsage = func(ctx context.Context) ([]skillUsageItem, error) {
		result := []skillUsageItem{}
		if g.opt.Preview || g.opt.AllowMockSFX {
			return result, nil
		}
		applied := map[string]string{}
		for _, t := range members.CutBindings() {
			if t.RuntimeMode != "test" && t.Settlement.LedgerID != "" && t.Settlement.Outcome == "applied" && t.TaskID != "" && t.UserID != "" {
				applied[t.TaskID] = t.UserID
			}
		}
		type key struct{ feature, id string }
		type count struct {
			users map[string]bool
			calls int
		}
		totals := map[key]*count{}
		err := reg.WalkSkillAttempts(ctx, applied, func(task string, a catalog.Attempt) error {
			if strings.EqualFold(strings.TrimRight(a.Supplier, "/"), mockURL) || len(a.Skills) == 0 {
				return nil
			}
			var refs []SkillRef
			if err := json.Unmarshal(a.Skills, &refs); err != nil {
				return err
			}
			// Each successful step is a call, even when a plan is free. Repeated
			// references within the same dependency chain count only once.
			seen := map[key]bool{}
			for _, ref := range refs {
				k := key{defaultStr(strings.TrimSpace(ref.FeatureID), roughFeature), strings.TrimSpace(ref.ID)}
				if k.id == "" || seen[k] {
					continue
				}
				seen[k] = true
				c := totals[k]
				if c == nil {
					c = &count{users: map[string]bool{}}
					totals[k] = c
				}
				c.users[applied[task]] = true
				c.calls++
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for k, c := range totals {
			result = append(result, skillUsageItem{k.feature, k.id, len(c.users), c.calls})
		}
		sort.Slice(result, func(i, j int) bool {
			a, b := result[i], result[j]
			if a.Users != b.Users {
				return a.Users > b.Users
			}
			if a.Calls != b.Calls {
				return a.Calls > b.Calls
			}
			if a.FeatureID != b.FeatureID {
				return a.FeatureID < b.FeatureID
			}
			return a.SkillID < b.SkillID
		})
		return result, nil
	}
}

func (g *Gateway) serveSkillUsage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		apiError(w, 405, "method", "仅支持读取")
		return
	}
	if g.skillUsage == nil {
		apiError(w, 503, "skill_usage_unavailable", "Skill 统计未接入")
		return
	}
	items, err := g.skillUsage(r.Context())
	if err != nil {
		apiError(w, 503, "skill_usage_unavailable", "Skill 统计暂不可用")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
