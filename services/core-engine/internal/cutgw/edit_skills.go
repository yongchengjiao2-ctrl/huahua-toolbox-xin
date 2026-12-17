package cutgw

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
)

//go:embed edit_skills.json
var defaultEditSkills []byte

type editSkill struct {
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
}
type editSkillSet struct {
	Rev    int64       `json:"rev"`
	Skills []editSkill `json:"skills"`
}

func (data channelFile) editCatalog() (*editSkillSet, error) {
	if data.SkillSet != nil {
		return data.SkillSet, nil
	}
	var set editSkillSet
	err := json.Unmarshal(defaultEditSkills, &set)
	return &set, err
}

func (g *Gateway) editSkills(w http.ResponseWriter, r *http.Request, admin bool) {
	w.Header().Set("Cache-Control", "no-store")
	var in editSkillSet
	if r.Method != "GET" {
		if !admin || r.Method != "PUT" {
			apiError(w, 405, "method", "不支持该操作")
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1500000))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Skills == nil || len(in.Skills) > 256 {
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
	set, err := data.editCatalog()
	if err != nil {
		apiError(w, 500, "read", "内置目录异常")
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
		seen := map[string]bool{}
		for i := range in.Skills {
			v := &in.Skills[i]
			v.Name = strings.TrimSpace(v.Name)
			v.Prompt = strings.TrimSpace(v.Prompt)
			v.ChannelName = ""
			if !routeID.MatchString(v.ID) || seen[v.ID] || v.Name == "" || len(v.Name) > 180 || len(v.Summary) > 600 || v.Prompt == "" || len([]rune(v.Prompt)) > 8000 || v.ChannelID != "" && channels[v.ChannelID] == "" {
				apiError(w, 400, "invalid", "请检查渠道、名称、说明和执行要求")
				return
			}
			seen[v.ID] = true
			if len(v.ServiceIDs) > 0 {
				_, valid := skillServices(v.ServiceIDs, g.store.Routes(), false)
				if !valid {
					apiError(w, 400, "services", "请选择现有服务，每项能力只能关联一个 API")
					return
				}
			}
			switch v.Category {
			case "口播", "带货", "Vlog", "混剪", "短剧", "自由":
			default:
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
		raw, err := json.Marshal(in)
		if err != nil || len(raw) > 1400000 {
			apiError(w, 400, "size", "目录过大，请减少内容")
			return
		}
		in.Rev++
		data.SkillSet = &in
		if saveChannels(path, data) != nil {
			apiError(w, 500, "save", "保存失败")
			return
		}
		adminaccess.RevisionDiff(r, set.Rev, in.Rev)
		set = &in
	}
	items := []any{}
	routes := g.store.Routes()
	for _, v := range set.Skills {
		if !admin && !v.Enabled {
			continue
		}
		v.ChannelName = channels[v.ChannelID]
		if admin {
			items = append(items, v)
			continue
		}
		reason := editReadiness(v, routes, g.opt.Locked || g.opt.Preview)
		v.ServiceIDs = nil
		items = append(items, struct {
			editSkill
			Ready  bool   `json:"ready"`
			Reason string `json:"reason"`
		}{v, reason == "", reason})
	}
	result := map[string]any{"skills": items, "billingLocked": g.opt.Locked || g.opt.Preview, "rev": set.Rev}
	if admin {
		result["channels"] = channels
		var defaults editSkillSet
		if json.Unmarshal(defaultEditSkills, &defaults) == nil {
			ids := []string{}
			for _, v := range defaults.Skills {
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
		return "计费已锁定，未上传素材"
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
