package cutgw

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
)

// Pin the exact service and account, but follow credential rotations.
type StepTarget struct {
	RouteID    string `json:"routeId"`
	AccountID  string `json:"accountId"`
	Model      string `json:"model"`
	SupplierID string `json:"supplierId"`
}
type WorkflowStep struct {
	ID         string             `json:"id"`
	FeatureID  string             `json:"featureId"`
	SkillID    string             `json:"skillId"`
	Primary    StepTarget         `json:"primary"`
	Backup     *StepTarget        `json:"backup,omitempty"`
	Parameters map[string]float64 `json:"parameters"`
	OnFailure  string             `json:"onFailure"`
}
type Workflow struct {
	MinClientVersion string         `json:"minClientVersion,omitempty"`
	FeatureID        string         `json:"featureId"`
	PlanID           string         `json:"planId"`
	Revision         int64          `json:"revision"`
	Steps            []WorkflowStep `json:"steps"`
}

type ResolvedStep struct {
	Route      Route
	Parameters map[string]float64
	Prompt     string `json:"-"`
	Revision   int64
}

func workflowFeature(id string) bool {
	f := catalog.Features(catalog.FeatureQuery{AppID: "cut", FeatureID: id}, false)
	return len(f) == 1 && f[0].Category == "ai"
}
func (d channelFile) workflowIndex(feature, plan string) int {
	return slices.IndexFunc(d.Workflows, func(v Workflow) bool { return v.FeatureID == feature && v.PlanID == plan })
}

// Caller holds channelMu and store.mu, in that order, throughout selection.
func (g *Gateway) stepTarget(d channelFile, step WorkflowStep, t StepTarget, live bool) (ResolvedStep, string, error) {
	fail := func(msg string) (ResolvedStep, string, error) { return ResolvedStep{}, "", errors.New(msg) }
	idx := slices.IndexFunc(g.store.routes, func(r Route) bool { return r.ID == t.RouteID })
	if idx < 0 {
		return fail("步骤未绑定有效服务")
	}
	r := g.store.routes[idx]
	if r.UseChannelKey {
		c, ok := d.shared(r)
		if !ok {
			return fail("渠道账户不可用")
		}
		r.Account = c.Account
	}
	if t.Model == "" || t.Model != r.Model || t.AccountID != r.AccountID || t.SupplierID != r.BaseURL ||
		catalog.CutFeatureID(defaultStr(r.Capability, defaultCap(r.Kind)), r.Mode) != step.FeatureID {
		return fail("步骤的能力、模型、账户或供应商与路由不一致")
	}
	if err := d.validatePublication(r); err != nil {
		return fail(err.Error())
	}
	params := map[string]float64{}
	ranges := map[string]ParameterRange{}
	if r.Kind == KindChat {
		ranges = map[string]ParameterRange{"temperature": {0, 2}, "max_tokens": {1, 4096}}
	}
	for _, c := range d.Items {
		if c.ID != r.ChannelID || c.BaseURL != r.BaseURL {
			continue
		}
		for _, m := range c.Models {
			if m.ID == r.Model {
				ranges = m.Ranges
				for k, v := range m.Parameters {
					params[k] = v
				}
			}
		}
	}
	for k, v := range step.Parameters {
		limit, ok := ranges[k]
		if !ok || v < limit.Min || v > limit.Max || k == "max_tokens" && math.Trunc(v) != v {
			return fail("参数不受支持或超出模型范围")
		}
		params[k] = v
	}
	var key string
	if live {
		if !r.Enabled || r.Kind == KindSFX && !g.availableSFX(r) {
			return fail("绑定服务已停用或不可用")
		}
		sealed := r.APIKey
		if r.UseChannelKey {
			sealed = d.Keys[r.ChannelID]
		}
		var err error
		key, err = g.store.open(sealed)
		if err != nil || key == "" {
			return fail("绑定服务凭据不可用")
		}
	}
	r.APIKey = ""
	return ResolvedStep{Route: r, Parameters: params}, key, nil
}

func (flow Workflow) validate(g *Gateway, d channelFile, set *editSkillSet) error {
	if !workflowFeature(flow.FeatureID) || len(flow.Steps) == 0 || len(flow.Steps) > 32 {
		return errors.New("请选择 AI 功能并设置 1 至 32 个步骤")
	}
	if !slices.ContainsFunc(set.Skills, func(s editSkill) bool { return s.ID == flow.PlanID }) {
		return errors.New("用户方案不存在")
	}
	seen := map[string]bool{}
	hasMain := false
	for _, step := range flow.Steps {
		if !routeID.MatchString(step.ID) || seen[step.ID] {
			return errors.New("步骤 ID 无效或重复")
		}
		seen[step.ID] = true
		if step.FeatureID == flow.FeatureID {
			hasMain = true
		} else if flow.FeatureID != "cut.copywrite" || step.FeatureID != "cut.vision" && step.FeatureID != "cut.asr" {
			return errors.New("该功能不支持此步骤")
		}
		if step.SkillID != flow.PlanID && !slices.ContainsFunc(set.Rules, func(s editSkill) bool { return s.ID == step.SkillID }) {
			return errors.New("请选择本方案或内部规则作为步骤 Skill")
		}
		if _, _, err := g.stepTarget(d, step, step.Primary, false); err != nil {
			return err
		}
		switch step.OnFailure {
		case "stop":
			if step.Backup != nil {
				return errors.New("停止策略不能配置备选")
			}
		case "fallback":
			if step.Backup == nil || step.Backup.RouteID == step.Primary.RouteID {
				return errors.New("请选择不同的备选服务")
			}
			if _, _, err := g.stepTarget(d, step, *step.Backup, false); err != nil {
				return err
			}
		default:
			return errors.New("请选择失败策略")
		}
	}
	if !hasMain {
		return errors.New("缺少当前功能的执行步骤")
	}
	return nil
}

// WorkflowDraft returns an ordered, validated snapshot for server-side draft
// consumers. It neither unlocks execution nor changes the client catalogue.
func (g *Gateway) WorkflowDraft(feature, plan string) (Workflow, error) {
	channelMu.Lock()
	defer channelMu.Unlock()
	d := g.store.accountData()
	i := d.workflowIndex(feature, plan)
	if i < 0 {
		return Workflow{}, errors.New("未配置此功能方案")
	}
	set, err := d.editCatalog()
	if err != nil {
		return Workflow{}, err
	}
	g.store.mu.RLock()
	defer g.store.mu.RUnlock()
	flow := d.Workflows[i]
	if err := flow.validate(g, d, set); err != nil {
		return Workflow{}, err
	}
	return flow, nil
}

// ResolveWorkflowStep is the server-only execution boundary. Callers pass the
// exact failed primary ID for a single explicit retry. No default or alias lookup.
// The key is separate from the serializable route. This never contacts a provider.
func (g *Gateway) ResolveWorkflowStep(feature, plan, id, failedRouteID string) (ResolvedStep, string, error) {
	if g.opt.Locked || g.opt.Preview {
		return ResolvedStep{}, "", errors.New("计费锁定或预览模式禁止执行")
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	d := g.store.accountData()
	i := d.workflowIndex(feature, plan)
	if i < 0 {
		return ResolvedStep{}, "", errors.New("未配置此功能方案")
	}
	flow := d.Workflows[i]
	set, err := d.editCatalog()
	if err != nil || !slices.ContainsFunc(set.Skills, func(s editSkill) bool { return s.ID == plan && s.Enabled }) {
		return ResolvedStep{}, "", errors.New("用户方案不可用")
	}
	g.store.mu.RLock()
	defer g.store.mu.RUnlock()
	for _, step := range flow.Steps {
		if step.ID != id {
			continue
		}
		target := step.Primary
		if failedRouteID != "" {
			if step.OnFailure != "fallback" || step.Backup == nil || failedRouteID != target.RouteID {
				return ResolvedStep{}, "", errors.New("没有允许的备选服务")
			}
			target = *step.Backup
		}
		chain, err := set.preview(step.SkillID)
		if err != nil {
			return ResolvedStep{}, "", err
		}
		var prompts []string
		for _, v := range chain {
			prompts = append(prompts, v.Prompt)
		}
		result, key, err := g.stepTarget(d, step, target, true)
		if err != nil {
			return ResolvedStep{}, "", err
		}
		result.Revision = flow.Revision
		result.Prompt = strings.Join(prompts, "\n\n")
		return result, key, nil
	}
	return ResolvedStep{}, "", errors.New("未配置此步骤")
}

func (g *Gateway) workflows(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in Workflow
	switch r.Method {
	case "GET":
		in.FeatureID = r.URL.Query().Get("featureId")
	case "PUT":
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			apiError(w, 400, "workflow", "流程格式错误")
			return
		}
	default:
		apiError(w, 405, "method", "不支持该操作")
		return
	}
	if !workflowFeature(in.FeatureID) {
		apiError(w, 400, "feature", "请选择剪辑 AI 功能")
		return
	}
	channelMu.Lock()
	defer channelMu.Unlock()
	path := filepath.Join(filepath.Dir(g.store.path), "channels.json")
	d, err := readChannels(path)
	if err != nil {
		apiError(w, 500, "read", "流程读取失败")
		return
	}
	set, err := d.editCatalog()
	if err != nil {
		apiError(w, 500, "read", "方案读取失败")
		return
	}
	g.store.mu.RLock()
	defer g.store.mu.RUnlock()
	if r.Method == "GET" {
		items := []Workflow{}
		issues := map[string]string{}
		for _, f := range d.Workflows {
			if f.FeatureID != in.FeatureID {
				continue
			}
			items = append(items, f)
			if err := f.validate(g, d, set); err != nil {
				issues[f.PlanID] = err.Error()
			}
		}
		writeJSON(w, 200, map[string]any{"items": items, "issues": issues, "locked": g.opt.Locked || g.opt.Preview})
		return
	}
	i := d.workflowIndex(in.FeatureID, in.PlanID)
	if i < 0 && in.Revision != 0 || i >= 0 && in.Revision != d.Workflows[i].Revision {
		apiError(w, 409, "revision", "步骤已变更，请重新读取")
		return
	}
	if err := in.validate(g, d, set); err != nil {
		apiError(w, 400, "workflow", err.Error())
		return
	}
	in.Revision++
	if i < 0 {
		d.Workflows = append(d.Workflows, in)
	} else {
		d.Workflows[i] = in
	}
	if saveChannels(path, d) != nil {
		apiError(w, 500, "save", "保存流程失败")
		return
	}
	adminaccess.RevisionDiff(r, in.Revision-1, in.Revision)
	writeJSON(w, 200, in)
}
