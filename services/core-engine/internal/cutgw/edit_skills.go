package cutgw

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
)

//go:embed edit_skills.json
var defaultEditSkills []byte

type editSkill struct {
	Description string               `json:"description,omitempty"`
	Selected    *bool                `json:"selected,omitempty"`
	Inputs      *catalog.PlanInputs  `json:"inputs,omitempty"`
	Pricing     *catalog.PlanPricing `json:"pricing,omitempty"`

	skillMetadata
	FeatureID   string   `json:"featureId"`
	SkillID     string   `json:"skillId,omitempty"`
	ServiceIDs  []string `json:"serviceIds,omitempty"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Summary     string   `json:"summary"`
	ChannelID   string   `json:"channelId"`
	ChannelName string   `json:"channelName"`
	Prompt      string   `json:"prompt"`
	SoundMode   string   `json:"soundMode"`
	Points      *float64 `json:"pointsPerMinute"`
	Edit        *float64 `json:"editPoints"`
	Enabled     bool     `json:"enabled"`
	// Tools is the server-enforced whitelist of a cut.agent plan. Empty means
	// a Skill from before the field existed, see cutjob.EffectiveTools.
	Tools   []string     `json:"tools,omitempty"`
	License string       `json:"license,omitempty"`
	Source  *skillSource `json:"source,omitempty"`
}

// skillSource records where adapted third-party text came from.
type skillSource struct {
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"`
	Revision string `json:"revision,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
}

// validGrant rejects unknown names instead of dropping them, so a typo in an
// integration never silently narrows or widens what a Skill can do.
func (v *editSkill) validGrant() error {
	if len(v.Tools) == 0 {
		v.Tools = nil
	} else if v.FeatureID != agentFeature || v.Layer != layerPlan {
		return errors.New("只有对话改片 Skill 可以设置可用工具")
	} else if bad := cutjob.UnknownTools(v.Tools); len(bad) > 0 {
		return fmt.Errorf("没有名为 %s 的工具", strings.Join(bad, "、"))
	} else {
		v.Tools = cutjob.EffectiveTools(v.Tools)
	}
	v.License = strings.TrimSpace(v.License)
	if len(v.License) > 64 {
		return errors.New("许可名称过长")
	}
	if s := v.Source; s != nil {
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" || len(s.Name) > 180 || len(s.URL) > 512 || len(s.Revision) > 64 || len(s.SHA256) > 64 || s.URL != "" && !strings.HasPrefix(s.URL, "https://") {
			return errors.New("请检查 Skill 来源的名称、网址和版本")
		}
	}
	return nil
}

type editSkillSet struct {
	// AgentSeed records which generation of presets this catalogue received.
	AgentSeed int `json:"agentSeed,omitempty"`

	Rules      []editSkill         `json:"rules"`
	Rev        int64               `json:"rev"`
	Skills     []editSkill         `json:"skills"`
	Categories map[string][]string `json:"categories,omitempty"`
}

const (
	roughFeature = "cut.copywrite"
	agentFeature = "cut.agent"
)

func (set *editSkillSet) normalizeFeatures() {
	for _, items := range [][]editSkill{set.Rules, set.Skills} {
		for i := range items {
			// Old bulk editors clone a record and change only id. Keep id
			// authoritative and expose the same key as skillId for usage joins.
			if items[i].ID == "" {
				items[i].ID = items[i].SkillID
			}
			items[i].SkillID = items[i].ID
			if items[i].Description == "" {
				items[i].Description = items[i].Summary
			}
			if items[i].FeatureID == "" {
				items[i].FeatureID = roughFeature
			}
		}
	}
}

func (data channelFile) editCatalog() (*editSkillSet, error) {
	set, err := data.readSkillSet()
	if err == nil {
		set.normalizeFeatures()
		err = set.seedAgents()
	}
	return set, err
}

func (data channelFile) readSkillSet() (*editSkillSet, error) {
	// Compilation and admin reads see the working copy. The 6.9.16
	// public endpoint keeps the last legacy catalog, including on rollback.
	if data.SkillDraft != nil {
		return data.SkillDraft, nil
	}
	if data.SkillSet != nil && data.SkillSet.Rules != nil {
		return data.SkillSet, nil
	}
	var defaults editSkillSet
	if err := json.Unmarshal(defaultEditSkills, &defaults); err != nil {
		return nil, err
	}
	set := data.SkillSet
	if set == nil {
		set = &defaults
	}
	set.migrate(defaults.Skills)
	return set, nil
}

func (g *Gateway) editSkills(w http.ResponseWriter, r *http.Request, admin bool) {
	w.Header().Set("Cache-Control", "no-store")
	var request struct {
		editSkillSet
		Skill *editSkill `json:"skill"`
		// AddPresets completes a catalogue from an earlier version.
		AddPresets bool `json:"addPresets"`
	}
	in := &request.editSkillSet
	if r.Method != "GET" {
		if !admin || r.Method != "PUT" {
			apiError(w, 405, "method", "不支持该操作")
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1500000))
		dec.DisallowUnknownFields()
		if dec.Decode(&request) != nil || dec.Decode(new(any)) != io.EOF || request.AddPresets && (in.Skills != nil || request.Skill != nil) || !request.AddPresets && (in.Skills == nil) == (request.Skill == nil) || request.Skill != nil && in.Rules != nil {
			apiError(w, 400, "invalid", "请检查方法数量和字段")
			return
		}
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	path := filepath.Join(filepath.Dir(g.store.path), "channels.json")
	data, err := readChannels(path)
	if err != nil {
		apiError(w, 500, "read", "渠道数据不可用")
		return
	}
	if !admin {
		data.SkillDraft = nil
	}
	set, err := data.editCatalog()
	if err != nil {
		apiError(w, 500, "read", "内置目录异常")
		return
	}
	if admin && r.Method == http.MethodGet && r.URL.Query().Get("baseline") != "" {
		g.promptBaseline(w, r, data, set)
		return
	}
	channels := map[string]string{}
	for _, c := range data.Items {
		channels[c.ID] = c.Name
	}
	if r.Method == "PUT" {
		if in.Rev != set.Rev {
			apiError(w, 409, "revision", "目录已更新，请刷新后重试")
			return
		}
		in.AgentSeed = set.AgentSeed
		if request.AddPresets {
			if err := in.addPresets(set); err != nil {
				apiError(w, 400, "preset", err.Error())
				return
			}
		}
		if request.Skill != nil {
			if request.Skill.ID == "" {
				request.Skill.ID = request.Skill.SkillID
			}
			in.upsert(set, *request.Skill)
		}
		if in.Categories == nil {
			in.Categories = set.Categories
		}
		if err := in.syncOptions(set); err != nil {
			apiError(w, 400, "options", err.Error())
			return
		}
		in.normalizeFeatures()
		if in.Rules == nil {
			in.Rules = set.Rules
		}
		if len(in.Skills)+len(in.Rules) > maxSkills+64 || len(in.Skills) > maxSkills {
			apiError(w, 400, "size", "目录条数超限")
			return
		}
		if err := in.checkAgentLimit(set); err != nil {
			apiError(w, 400, "size", err.Error())
			return
		}
		for i := range in.Rules {
			v := &in.Rules[i]
			v.Name = strings.TrimSpace(v.Name)
			if (v.Layer != layerCommon && v.Layer != layerSoftware) || !routeID.MatchString(v.ID) || v.Name == "" || len(v.Name) > 180 || len(v.Summary) > 600 || strings.TrimSpace(v.Prompt) == "" || len([]rune(v.Prompt)) > 8000 || len(v.ServiceIDs) > 0 || v.ChannelID != "" {
				apiError(w, 400, "rule", "请检查内部规则的层级、名称与正文，服务只能绑定用户方案")
				return
			}
			v.Enabled = true
			v.Category = "自由"
			v.ChannelName = ""
		}
		seen := map[string]bool{}
		routes := g.store.Routes()
		for i := range in.Skills {
			v := &in.Skills[i]
			if v.Layer == "" {
				v.Layer = layerPlan
			}
			if v.FeatureID != roughFeature && v.Category == "" {
				v.Category = "自由"
			}
			if v.Layer != layerPlan {
				apiError(w, 400, "layer", "内部规则不能作为用户方案")
				return
			}
			v.Name = strings.TrimSpace(v.Name)
			v.ChannelName = ""
			if !routeID.MatchString(v.ID) || seen[v.ID] || v.Name == "" || len(v.Name) > 180 || len(v.Summary) > 600 || strings.TrimSpace(v.Prompt) == "" || len([]rune(v.Prompt)) > 8000 || v.ChannelID != "" && channels[v.ChannelID] == "" {
				apiError(w, 400, "invalid", "请检查渠道、名称、说明和执行要求")
				return
			}
			seen[v.ID] = true
			// Preserve legacy associations on untouched records so operators can
			// copy them to a new feature before repairing the original. They
			// never select a workflow target or enter another feature's prices.
			unchanged := request.Skill != nil && request.Skill.ID != v.ID
			if len(v.ServiceIDs) > 0 && !unchanged {
				_, valid := skillServices(v.ServiceIDs, routes, false)
				for _, r := range routes {
					if slices.Contains(v.ServiceIDs, r.ID) && catalog.CutFeatureID(defaultStr(r.Capability, defaultCap(r.Kind)), r.Mode) != v.FeatureID {
						valid = false
					}
				}
				if !valid {
					apiError(w, 400, "services", "请选择与 Skill 功能一致的 API，每项能力只能关联一个 API")
					return
				}
			}
			if !validCategory(v.Category) {
				apiError(w, 400, "category", "不支持的分类")
				return
			}
			switch v.SoundMode {
			case "", "lx", "cloud", "local":
			default:
				apiError(w, 400, "sound", "不支持的声音来源")
				return
			}
			for _, n := range []*float64{v.Points, v.Edit} {
				if n != nil && (*n < 0 || *n > 1000000) {
					apiError(w, 400, "price", "价格超出范围")
					return
				}
			}
		}
		if err := in.validateLayers(set); err != nil {
			apiError(w, 400, "reference", err.Error())
			return
		}
		raw, err := json.Marshal(in)
		if err != nil || len(raw) > 1400000 {
			apiError(w, 400, "size", "目录过大，请减少内容")
			return
		}
		in.Rev++
		// Older admin integrations have no draft flag. Once editing starts
		// in the release center, never implicitly promote a mixed working copy.
		presets, err := agentPresets()
		if err != nil {
			apiError(w, 500, "read", "内置目录异常")
			return
		}
		scoped := slices.ContainsFunc(in.all(), func(v editSkill) bool { return v.FeatureID != roughFeature && !untouchedPreset(v, presets) })
		if scoped || in.Categories != nil || slices.ContainsFunc(in.Skills, func(v editSkill) bool { return v.Selected != nil || v.Pricing != nil || v.Inputs != nil }) || data.SkillDraft != nil || r.URL.Query().Get("draft") == "1" || len(data.Workflows) > 0 {
			data.SkillDraft = in
		} else {
			data.SkillSet = in
		}
		if saveChannels(path, data) != nil {
			apiError(w, 500, "save", "保存失败")
			return
		}
		adminaccess.RevisionDiff(r, set.Rev, in.Rev)
		set = in
	}
	if id := r.URL.Query().Get("check"); admin && r.Method == "GET" && id != "" {
		checks, err := g.checkSkill(data, set, id)
		if err != nil {
			apiError(w, 404, "check", err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"items": checks, "rev": set.Rev})
		return
	}
	if id := r.URL.Query().Get("preview"); admin && r.Method == "GET" && id != "" {
		steps, err := set.preview(id)
		if err != nil {
			apiError(w, 400, "preview", err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"steps": steps, "rev": set.Rev})
		return
	}
	items := []any{}
	routes := g.store.Routes()
	for _, v := range set.Skills {
		if !admin && (!v.Enabled || v.FeatureID != roughFeature) {
			continue
		}
		v.ChannelName = channels[v.ChannelID]
		if admin {
			items = append(items, v)
			continue
		}
		reason := editReadiness(v, routes, g.legacyLocked() || g.opt.Preview)
		// Public clients receive only the plan's own text, never expanded rules.
		items = append(items, map[string]any{"featureId": v.FeatureID, "skillId": v.ID, "id": v.ID, "name": v.Name, "summary": v.Summary, "category": v.Category, "channelId": v.ChannelID, "channelName": v.ChannelName, "prompt": v.Prompt, "soundMode": v.SoundMode, "enabled": v.Enabled, "pointsPerMinute": v.Points, "editPoints": v.Edit, "ready": reason == "", "reason": reason})
	}
	result := map[string]any{"skills": items, "billingLocked": g.legacyLocked() || g.opt.Preview, "rev": set.Rev}
	if admin && r.Method == http.MethodPut {
		feature := ""
		if request.Skill != nil {
			feature = request.Skill.FeatureID
		}
		result["notice"] = draftNotice(feature)
	}
	if admin {
		result["readOnly"] = g.MCPOnly()
		result["rules"] = set.Rules
		result["categories"] = set.Categories
		result["channels"] = channels
		var defaults editSkillSet
		if json.Unmarshal(defaultEditSkills, &defaults) == nil {
			ids := []string{}
			for _, v := range defaults.Skills {
				ids = append(ids, v.ID)
			}
			presets, _ := agentPresets()
			for _, v := range presets {
				ids = append(ids, v.ID)
			}
			result["builtinIds"] = ids
		}
	}
	writeJSON(w, 200, result)
}

// The existing gateway selects defaults independently for each stage. Refuse
// ambiguous catalogs instead of using a different supplier from the Skill.
func editReadiness(v editSkill, routes []Route, locked bool) string {
	if locked {
		return "站长还没有开放收费功能，未上传素材"
	}
	bindings, ok := skillServices(v.ServiceIDs, routes, true)
	if !ok {
		return "关联 API 未上线或与默认服务不一致"
	}
	if v.ChannelID == "" && len(bindings) == 0 {
		return "请先为 Skill 绑定渠道"
	}
	if v.Points == nil {
		return "成片尚未定价"
	}
	// Match the client's first visible service or its explicit default per capability.
	// An unrelated agent, title or translation model must not block a rough cut.
	for _, stage := range []struct{ cap, kind, name string }{{"copywrite", KindChat, "粗剪剧本"}, {"vision", KindChat, "画面理解"}, {"asr", KindTranscription, "语音识别"}} {
		var selected *Route
		for i := range routes {
			r := &routes[i]
			if r.CredentialBlocked || !r.Enabled || r.Kind != stage.kind || defaultStr(r.Capability, defaultCap(r.Kind)) != stage.cap || (r.Provider == "a6" && !r.HasKey) {
				continue
			}
			if selected == nil || r.Default {
				selected = r
			}
		}
		if selected == nil {
			return "缺少" + stage.name + "模型"
		}
		if id := bindings[stage.cap]; (id != "" && selected.ID != id) || (id == "" && (v.ChannelID == "" || selected.ChannelID != v.ChannelID)) {
			return stage.name + "默认模型与所选渠道不一致"
		}
		if !selected.HasKey {
			return stage.name + "未配置凭据"
		}
	}
	return ""
}

func skillServices(ids []string, routes []Route, live bool) (map[string]string, bool) {
	out := map[string]string{}
	for _, id := range ids {
		found := false
		for _, r := range routes {
			if id == "" || r.ID != id {
				continue
			}
			cap := defaultStr(r.Capability, defaultCap(r.Kind))
			if r.Kind == KindSFX {
				cap += "." + r.Mode
			}
			if out[cap] != "" || live && (!r.Enabled || !r.HasKey || !r.Default) {
				return nil, false
			}
			out[cap] = id
			found = true
			break
		}
		if !found {
			return nil, false
		}
	}
	return out, true
}
