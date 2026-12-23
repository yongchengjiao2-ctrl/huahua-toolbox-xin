// Package configdraft compiles a single feature/plan into a content-addressed
// server document. Compilation does not publish, reserve funds or call a model.
package configdraft

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/pricing"
)

const Schema = 1

type Service struct{ Prices pricing.Service }
type Client struct {
	Schema   int      `json:"schema"`
	Version  string   `json:"version"`
	Features []string `json:"features"`
}
type Request struct {
	AppID     string `json:"appId"`
	FeatureID string `json:"featureId"`
	PlanID    string `json:"planId"`
	Client    Client `json:"client"`
	Base      string `json:"base,omitempty"`
}

type Requirement struct {
	Schema     int      `json:"schema"`
	MinVersion string   `json:"minVersion"`
	Features   []string `json:"features"`
}

func version(v string) ([]int, error) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil, errors.New("版本格式应为 x.y.z")
	}
	var out []int
	for _, p := range parts {
		n, e := strconv.ParseUint(p, 10, 31)
		if e != nil || strconv.FormatUint(n, 10) != p {
			return nil, errors.New("版本格式应为 x.y.z")
		}
		out = append(out, int(n))
	}
	return out, nil
}
func (r Requirement) Check(c Client) error {
	min, err := version(r.MinVersion)
	if err != nil {
		return err
	}
	v, err := version(c.Version)
	if err != nil {
		return err
	}
	if c.Schema < r.Schema || slices.Compare(v, min) < 0 {
		return errors.New("客户端版本或配置协议过旧")
	}
	for _, f := range r.Features {
		if !slices.Contains(c.Features, f) {
			return fmt.Errorf("客户端缺少能力 %s", f)
		}
	}
	return nil
}

type Price struct {
	Rate   int64          `json:"rateMicros"`
	Config pricing.Config `json:"config"`
}
type Document struct {
	AppRevision int64                `json:"appRevision"`
	Feature     catalog.FeatureDraft `json:"feature"`
	Workflow    cutgw.FrozenWorkflow `json:"workflow"`
	Prices      map[string]Price     `json:"prices"`
	Requires    Requirement          `json:"requires"`
}

// Snapshot has no exported mutable state. Each access gets a detached copy.
type Snapshot struct{ raw string }

func (s Snapshot) Hash() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s.raw))) }
func (s Snapshot) Internal() (Document, error) {
	var d Document
	err := json.Unmarshal([]byte(s.raw), &d)
	return d, err
}
func (s Service) Load(hash string) (Snapshot, error) {
	raw, err := s.Prices.Registry.Compiled(hash)
	v := Snapshot{string(raw)}
	if err != nil || v.Hash() != hash {
		return Snapshot{}, errors.New("快照不存在或校验失败")
	}
	return v, nil
}

type PublicRate = catalog.PublicRate
type Public struct {
	VoiceID     string               `json:"voiceId,omitempty"`
	SkillID     string               `json:"skillId,omitempty"`
	Category    string               `json:"category,omitempty"`
	Description string               `json:"description,omitempty"`
	Selected    *bool                `json:"selected,omitempty"`
	Inputs      *catalog.PlanInputs  `json:"inputs,omitempty"`
	Pricing     *catalog.PlanPricing `json:"pricing,omitempty"`

	Hash      string       `json:"hash"`
	AppID     string       `json:"appId"`
	FeatureID string       `json:"featureId"`
	Name      string       `json:"name"`
	Sort      int          `json:"sort"`
	Hidden    bool         `json:"hidden"`
	Entries   []string     `json:"entries"`
	PlanID    string       `json:"planId"`
	PlanName  string       `json:"planName"`
	Summary   string       `json:"summary"`
	PlanSort  int          `json:"planSort"`
	Requires  Requirement  `json:"requires"`
	Rates     []PublicRate `json:"rates"`
}

func (s Snapshot) ClientView(c Client) (Public, error) {
	d, err := s.Internal()
	if err != nil {
		return Public{}, err
	}
	if err := d.Requires.Check(c); err != nil {
		return Public{}, err
	}
	f, w := d.Feature, d.Workflow
	out := Public{SkillID: w.SkillID, Description: w.Description, Category: w.Category, Selected: w.Selected, Inputs: w.Inputs, Pricing: w.Pricing, Hash: s.Hash(), AppID: f.AppID, FeatureID: f.ID, Name: f.Name, Sort: f.Sort, Hidden: f.Hidden, PlanID: w.Plan.ID, PlanName: w.Plan.Name, Summary: w.Summary, PlanSort: w.Sort, Requires: d.Requires}
	for _, e := range f.Entries {
		out.Entries = append(out.Entries, e.ID)
	}
	for _, step := range w.Steps {
		if f.ID == "cut.tts" && step.FeatureID == f.ID {
			out.VoiceID = step.Primary.Route.Voice
			if out.VoiceID == "" {
				out.VoiceID = "alloy"
			}
		}
		p := d.Prices[step.Primary.Route.ID]
		out.Rates = append(out.Rates, PublicRate{FeatureID: step.FeatureID, Unit: p.Config.Rule.Unit, Micros: p.Rate})
	}
	return out, nil
}

func (s Service) build(q Request) ([]byte, error) {
	if q.AppID != "cut" || q.FeatureID == "" || q.PlanID == "" || s.Prices.Gateway == nil {
		return nil, errors.New("需指定已接入的应用、AI 功能和方案")
	}
	reg := s.Prices.Registry
	apps, err := reg.List(q.AppID, true)
	if err != nil || len(apps) != 1 {
		return nil, errors.New("应用未启用")
	}
	features, err := reg.Drafts(catalog.FeatureQuery{AppID: q.AppID, FeatureID: q.FeatureID})
	if err != nil || len(features) != 1 || features[0].Category != "ai" {
		return nil, errors.New("功能不存在或不支持执行步骤")
	}
	w, err := s.Prices.Gateway.FreezeWorkflow(q.FeatureID, q.PlanID)
	if err != nil {
		return nil, err
	}
	d := Document{AppRevision: apps[0].Revision, Feature: features[0], Workflow: w, Requires: Requirement{Schema: Schema, MinVersion: w.MinClientVersion}, Prices: map[string]Price{}}
	if w.Pricing != nil || w.Inputs != nil || q.FeatureID == "cut.sfx.video" {
		v, err := version(d.Requires.MinVersion)
		if err != nil {
			return nil, err
		}
		if slices.Compare(v, []int{6, 9, 17}) < 0 {
			d.Requires.MinVersion = "6.9.17"
		}
	}
	if w.Pricing != nil {
		ids := make([]string, len(w.Steps))
		for i, step := range w.Steps {
			ids[i] = step.FeatureID
		}
		if _, err := w.Pricing.SelectSteps(q.FeatureID, ids, nil); err != nil {
			return nil, err
		}
	}
	configs := map[string]pricing.Config{}
	for _, step := range w.Steps {
		id := step.FeatureID
		if id == "cut.tts" && step.Backup != nil && !sameVoice(step.Primary.Route.Voice, step.Backup.Route.Voice) {
			return nil, errors.New("备用配音服务必须使用同一音色")
		}
		// Match TaskQuotes.calculate and Execute. Legacy-only routes stay
		// usable through their own API but cannot produce a task preview.
		switch id {
		case "cut.sfx.video":
			if q.FeatureID != id || len(w.Steps) != 1 || step.Primary.Route.Mode != "video" {
				return nil, fmt.Errorf("视频配声只支持单独的声音方案")
			}

		case "cut.vision", "cut.asr", "cut.copywrite", "cut.agent", "cut.title", "cut.translate", "cut.tts", "cut.sfx.text":
		default:
			if issue := catalog.PublishIssue(id); issue != "" {
				return nil, errors.New(issue)
			}
			return nil, fmt.Errorf("步骤 %s 暂无发布任务执行器", step.ID)
		}
		if !slices.Contains(d.Requires.Features, id) {
			d.Requires.Features = append(d.Requires.Features, id)
		}
		cfg, ok := configs[id]
		if !ok {
			cfg, err = s.Prices.Config(q.AppID, id)
			if err != nil {
				return nil, errors.New("功能价格或权限配置不可用")
			}
			configs[id] = cfg
		}
		for _, target := range []*cutgw.FrozenTarget{&step.Primary, step.Backup} {
			if target == nil {
				continue
			}
			r := target.Route
			frozen, rate, err := cfg.ForTarget(r.ID, step.PriceScheme(w.Plan))
			if err != nil || r.Unit != frozen.Rule.Unit {
				return nil, fmt.Errorf("步骤 %s 的服务 %s 无有效价格或单位冲突", step.ID, r.ID)
			}
			if prev, ok := d.Prices[r.ID]; ok && prev.Config.Schemes[0].ID != step.PriceScheme(w.Plan) {
				return nil, fmt.Errorf("同一服务 %s 在不同步骤绑定了不同计价方案", r.ID)
			}
			if target == step.Backup && d.Prices[step.Primary.Route.ID].Rate != rate {
				return nil, fmt.Errorf("步骤 %s 主备报价不同，无法沿用已确认的价格", step.ID)
			}
			d.Prices[r.ID] = Price{rate, frozen}
		}
	}
	if err := d.Requires.Check(q.Client); err != nil {
		return nil, err
	}
	return json.Marshal(d)
}

// Compare independently read gateway and registry data before archiving.
// Callers publishing a preview must compare its hash with a fresh compilation.
func (s Service) Compile(q Request) (Snapshot, error) {
	a, err := s.build(q)
	if err != nil {
		return Snapshot{}, err
	}
	b, err := s.build(q)
	if err != nil {
		return Snapshot{}, err
	}
	if !bytes.Equal(a, b) {
		return Snapshot{}, errors.New("编译期间配置已变化，请重新预览")
	}
	snap := Snapshot{string(a)}
	if err := s.Prices.Registry.StoreCompiled(q.AppID, q.FeatureID, q.PlanID, snap.Hash(), a); err != nil {
		return Snapshot{}, errors.New("无法保存编译快照")
	}
	return snap, nil
}

type Change struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}
type Preview struct {
	Public  Public            `json:"client"`
	Base    string            `json:"base"`
	Changes []Change          `json:"changes"`
	Fields  map[string]string `json:"fields"`
}

func fields(d Document) map[string]string {
	out := map[string]string{}
	put := func(k string, v any) { b, _ := json.Marshal(v); out[k] = string(b) }
	put("功能名称", d.Feature.Name)
	put("排序", d.Feature.Sort)
	put("隐藏", d.Feature.Hidden)
	put("功能版本", d.Feature.Revision)
	put("应用版本", d.AppRevision)
	put("客户端要求", d.Requires)
	put("方案", d.Workflow.Plan)
	put("方案排序", d.Workflow.Sort)
	put("说明", d.Workflow.Summary)
	put("分类", d.Workflow.Category)
	put("选中发布", d.Workflow.Selected)
	put("方案定价", d.Workflow.Pricing)
	put("输入配置", d.Workflow.Inputs)
	put("流程版本", d.Workflow.Revision)
	for i, step := range d.Workflow.Steps {
		prefix := fmt.Sprintf("步骤 %02d · ", i+1)
		put(prefix+"标识", step.ID)
		put(prefix+"功能", step.FeatureID)
		put(prefix+"失败策略", step.OnFailure)
		put(prefix+"模型来源", step.InheritFrom)
		put(prefix+"依赖", step.DependsOn)
		put(prefix+"Skill", step.Skills)
		put(prefix+"正文摘要", fmt.Sprintf("%x", sha256.Sum256([]byte(step.Prompt))))
		if step.FeatureID == "cut.agent" {
			put(prefix+"可用工具", cutjob.ToolLabels(step.AgentTools()))
		}
		for name, t := range map[string]*cutgw.FrozenTarget{"主服务": &step.Primary, "备选": step.Backup} {
			if t == nil {
				continue
			}
			r := t.Route
			k := prefix + name + " · "
			put(k+"路由", r.ID)
			if r.Kind == cutgw.KindSpeech {
				put(k+"音色", r.Voice)
			}
			put(k+"服务名称", r.Name)
			put(k+"供应商", r.BaseURL)
			put(k+"网关积分", r.Price)
			put(k+"渠道", r.ChannelID)
			put(k+"渠道版本", t.ChannelRevision)
			put(k+"账户", r.AccountID)
			put(k+"凭据版本", r.CredentialVersion)
			put(k+"模型", r.Model)
			put(k+"协议", t.Protocol)
			put(k+"参数", t.Parameters)
			p := d.Prices[r.ID]
			put(k+"单价（微积分）", p.Rate)
			put(k+"计价规则", p.Config.Rule)
		}
	}
	return out
}
func (s Service) Preview(q Request) (Preview, error) {
	var out Preview
	before := map[string]string{}
	base := q.Base
	if base == "" {
		h, err := s.Prices.Registry.LastCompiled(q.AppID, q.FeatureID, q.PlanID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, errors.New("无法读取对比版本")
		}
		base = h
	}
	if base != "" {
		old, err := s.Load(base)
		if err != nil {
			return out, err
		}
		doc, err := old.Internal()
		if err != nil || doc.Feature.AppID != q.AppID || doc.Feature.ID != q.FeatureID || doc.Workflow.Plan.ID != q.PlanID {
			return out, errors.New("对比版本与目标不一致")
		}
		before = fields(doc)
	}
	snap, err := s.Compile(q)
	if err != nil {
		return out, err
	}
	out.Public, err = snap.ClientView(q.Client)
	if err != nil {
		return out, err
	}
	doc, err := snap.Internal()
	if err != nil {
		return out, err
	}
	out.Base = base
	out.Fields = fields(doc)
	out.Changes = []Change{}
	for k, v := range out.Fields {
		if before[k] != v {
			out.Changes = append(out.Changes, Change{k, before[k], v})
		}
		delete(before, k)
	}
	for k, v := range before {
		out.Changes = append(out.Changes, Change{k, v, ""})
	}
	slices.SortFunc(out.Changes, func(a, b Change) int { return strings.Compare(a.Field, b.Field) })
	return out, nil
}
