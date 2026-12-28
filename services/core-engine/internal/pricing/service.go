// Package pricing resolves server-owned feature prices. Draft previews never
// reserve funds. Settlement must use a published rule and trusted usage inputs.
package pricing

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/entitlement"
	"huahua-toolbox/core-engine/internal/membership"
)

const scale = membership.MicrocreditScale
const maxPrice = 1000000 * scale

var ErrInvalid = errors.New("请检查功能、价格、单位、套餐及方案或模型关联")
var ErrMissing = errors.New("账号不存在或已停用")

type Service struct {
	Registry *catalog.Registry
	Users    *auth.Service
	Members  *membership.Engine
	Access   *entitlement.Service
	Gateway  *cutgw.Gateway
	// SoundFeatures 按冻结单号给出声音设计的功能标识，只供后台账本显示。
	SoundFeatures func() map[string]string
}

type Config struct {
	Rule     catalog.PriceRule           `json:"rule"`
	ToolID   string                      `json:"toolId"`
	ToolTier string                      `json:"toolTier"`
	Free     bool                        `json:"free"`
	Plans    []membership.MembershipPlan `json:"plans"`
	Models   []cutgw.PriceSource         `json:"models"`
	Schemes  []cutgw.PriceScheme         `json:"schemes"`
	Scale    int64                       `json:"scale"`
}

func (s Service) Config(app, id string) (Config, error) {
	var c Config
	apps, err := s.Registry.List(app, false)
	if err != nil || len(apps) != 1 {
		return c, ErrInvalid
	}
	c.ToolID = apps[0].Entry
	source := id
	switch app {
	case "cut":
		features := catalog.Features(catalog.FeatureQuery{AppID: app, FeatureID: id}, false)
		tool, ok := s.Access.GetFeatureRule(c.ToolID)
		if !ok || len(features) != 1 {
			return c, ErrInvalid
		}
		c.ToolTier = string(tool.UnlockTier)
		c.Free = features[0].Billing != "gateway"
	case "canvas":
		source = catalog.CanvasPriceSource(id)
		if source == "" || apps[0].Status != "development" || c.ToolID != "canvas" {
			return c, ErrInvalid
		}
		c.ToolTier = "development"
	default:
		return c, ErrInvalid
	}
	c.Scale = scale
	c.Plans = s.Members.PricingPlans()
	c.Rule, err = s.Registry.PriceDraft(app, id)
	if err != nil {
		return c, err
	}
	if !c.Free {
		c.Models, c.Schemes, err = s.Gateway.PriceSources(source)
		if app == "canvas" {
			// Cut Skill schemes do not define canvas workflows.
			c.Schemes = nil
		}
		if err != nil {
			return c, err
		}
	}
	if c.Rule.Revision == 0 {
		c.Rule.Unit = cutgw.UnitCall
		if len(c.Models) > 0 {
			c.Rule.Unit = c.Models[0].Unit
		}
	}
	return c, nil
}

func (c Config) validRule(r catalog.PriceRule) bool {
	if c.Free || r.Revision < 0 || r.AppID != c.Rule.AppID || r.FeatureID != c.Rule.FeatureID {
		return false
	}
	switch r.Unit {
	case cutgw.UnitCall, cutgw.UnitMinute, cutgw.UnitKChars, cutgw.UnitImage:
	default:
		return false
	}
	valid := func(v int64) bool { return v >= 0 && v <= maxPrice }
	if r.Base != nil && !valid(*r.Base) {
		return false
	}
	if p := r.Promo; p != nil && (p.Price == nil || !valid(*p.Price) || p.Start.IsZero() || p.End.IsZero() || !p.Start.Before(p.End)) {
		return false
	}
	modelOK := func(id string) bool {
		return slices.ContainsFunc(c.Models, func(m cutgw.PriceSource) bool { return m.ID == id && m.Unit == r.Unit })
	}
	if len(c.Models) > 0 && !slices.ContainsFunc(c.Models, func(m cutgw.PriceSource) bool { return m.Unit == r.Unit }) {
		return false
	}
	for id, v := range r.Services {
		if !valid(v) || !modelOK(id) {
			return false
		}
	}
	for id, v := range r.Schemes {
		if !valid(v) || !slices.ContainsFunc(c.Schemes, func(p cutgw.PriceScheme) bool { return p.ID == id && slices.ContainsFunc(p.ServiceIDs, modelOK) }) {
			return false
		}
	}
	for id, v := range r.Members {
		if !valid(v) || !slices.ContainsFunc(c.Plans, func(p membership.MembershipPlan) bool { return p.ID != membership.TierFree && string(p.ID) == id }) {
			return false
		}
	}
	return true
}

func (s Service) Save(r catalog.PriceRule) error {
	c, err := s.Config(r.AppID, r.FeatureID)
	if err != nil {
		return err
	}
	if !c.validRule(r) {
		return ErrInvalid
	}
	return s.Registry.AppendPriceDraft(r)
}

// Selection contains identifiers and measured quantity only, never an amount or discount.
type Selection struct {
	AppID     string `json:"appId"`
	FeatureID string `json:"featureId"`
	ServiceID string `json:"serviceId"`
	SchemeID  string `json:"schemeId"`
	Quantity  int64  `json:"quantityMicros"`
}
type Step struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Micros int64  `json:"micros"`
}
type Quote struct {
	Selection
	UserID   string                     `json:"userId"`
	PlanID   membership.PlanTier        `json:"planId"`
	PlanName string                     `json:"planName"`
	Access   entitlement.AccessDecision `json:"access"`
	Revision int64                      `json:"revision"`
	Unit     string                     `json:"unit"`
	Steps    []Step                     `json:"steps"`
	Final    int64                      `json:"finalMicros"`
}

// Preview resolves the account from storage. Never accept caller-supplied role,
// membership, clock, model price or calculated total.
func (s Service) Preview(userID string, sel Selection) (Quote, error) {
	u, ok := s.Users.FindUser(userID)
	if !ok || u.ID != userID || u.Status != auth.StatusActive {
		return Quote{}, ErrMissing
	}
	c, err := s.Config(sel.AppID, sel.FeatureID)
	if err != nil {
		return Quote{}, err
	}
	now := time.Now()
	a := s.Members.PricingAccount(u.ID, now)
	if sel.AppID == "canvas" {
		access := entitlement.AccessDecision{FeatureID: c.ToolID, StatusLabel: "画布开发中，仅后台试算", ReasonCode: "development", HTTPStatus: 403}
		return Calculate(c, sel, a, access, u.ID, now)
	}
	access := s.Access.EvaluateAccess(entitlement.AccessEvalRequest{FeatureID: c.ToolID, User: entitlement.UserEntitlementState{
		UserID: u.ID, Role: string(u.Role), MembershipTier: string(a.Plan.ID), HasPaidMember: a.Paid, PaidTopupMicros: a.Topup, FirstMonthTrialActive: a.Trial}})
	return Calculate(c, sel, a, access, u.ID, now)
}

// Calculate takes server-resolved inputs. All monetary steps use integer
// microcredits; the final value already includes any applicable discount.
func Calculate(c Config, sel Selection, a membership.PricingAccount, access entitlement.AccessDecision, uid string, now time.Time) (Quote, error) {
	r := c.Rule
	q := Quote{Selection: sel, UserID: uid, PlanID: a.Plan.ID, PlanName: a.Plan.Name, Access: access, Revision: r.Revision, Unit: r.Unit}
	if sel.AppID == "canvas" && (access.Allowed || access.ReasonCode != "development" || len(c.Models) == 0) {
		return Quote{}, ErrInvalid
	}
	if uid == "" || r.AppID != sel.AppID || r.FeatureID != sel.FeatureID || access.FeatureID != c.ToolID || sel.Quantity <= 0 || sel.Quantity > 1000*scale {
		return Quote{}, ErrInvalid
	}
	if (r.Unit == cutgw.UnitCall || r.Unit == cutgw.UnitImage) && sel.Quantity%scale != 0 {
		return Quote{}, ErrInvalid
	}
	step := func(label, detail string, v int64) { q.Steps = append(q.Steps, Step{label, detail, v}) }
	step("工具权限", access.StatusLabel+" · "+access.ReasonCode, 0)
	if c.Free {
		if sel.ServiceID != "" || sel.SchemeID != "" {
			return Quote{}, ErrInvalid
		}
		step("免费项目", "无需冻结或扣费", 0)
		return q, nil
	}
	if !c.validRule(r) {
		return Quote{}, ErrInvalid
	}
	var model *cutgw.PriceSource
	for i, m := range c.Models {
		if m.ID == sel.ServiceID && m.Unit == r.Unit {
			model = &c.Models[i]
		}
	}
	if model == nil && (sel.ServiceID != "" || len(c.Models) > 0 || r.Base == nil) {
		return Quote{}, ErrInvalid
	}
	if sel.SchemeID != "" && !slices.ContainsFunc(c.Schemes, func(p cutgw.PriceScheme) bool {
		return p.ID == sel.SchemeID && slices.Contains(p.ServiceIDs, sel.ServiceID)
	}) {
		return Quote{}, ErrInvalid
	}
	var rate int64
	if r.Base != nil {
		rate = *r.Base
		step("功能基础价", "每"+r.Unit, rate)
	} else {
		rate = model.Micros
		step("网关基础价", model.ID+" / "+r.Unit, rate)
	}
	if v, ok := r.Services[sel.ServiceID]; ok {
		rate = v
		step("模型覆盖价", sel.ServiceID, rate)
	}
	if v, ok := r.Schemes[sel.SchemeID]; ok {
		rate = v
		step("方案覆盖价", sel.SchemeID, rate)
	}
	// Match gateway half-up unit rounding without overflowing the intermediate product.
	amount := func(v int64) int64 { return v/scale*sel.Quantity + (v%scale*sel.Quantity+scale/2)/scale }
	total := amount(rate)
	step("用量小计", fmt.Sprintf("%g %s", float64(sel.Quantity)/float64(scale), r.Unit), total)
	if a.NoPoints || total == 0 || (model != nil && model.Micros == 0) || (r.Base != nil && *r.Base == 0) {
		step("免费规则", "零价或免积分策略，不冻结", 0)
		return q, nil
	}
	best := total
	if v, ok := r.Members[string(a.Plan.ID)]; ok {
		best = min(total, amount(v))
		step("会员固定价", a.Plan.Name+"，不再叠加套餐折扣", best)
	} else {
		bps := a.Plan.DiscountBps
		if bps <= 0 || bps > 10000 {
			bps = 10000
		}
		best = membership.DiscountedMicros(total, bps)
		step("套餐折扣", fmt.Sprintf("%s × %g%%", a.Plan.Name, float64(bps)/100), best)
	}
	if p := r.Promo; p != nil {
		if !now.Before(p.Start) && now.Before(p.End) {
			candidate := amount(*p.Price)
			step("活动候选价", "与会员结果取低，不叠加", candidate)
			best = min(best, candidate)
		} else {
			step("活动未生效", "保留原报价", best)
		}
	}
	q.Final = best
	step("最终报价", "已包含全部优惠", best)
	return q, nil
}

// ForTarget retains only the selected model and scheme. The returned Config can
// be passed to Calculate with a trusted account and measured usage at quote time.
func (c Config) ForTarget(id, plan string) (Config, int64, error) {
	if c.Free || !c.validRule(c.Rule) {
		return Config{}, 0, ErrInvalid
	}
	i := slices.IndexFunc(c.Models, func(m cutgw.PriceSource) bool { return m.ID == id && m.Enabled && m.Unit == c.Rule.Unit })
	j := slices.IndexFunc(c.Schemes, func(s cutgw.PriceScheme) bool { return s.ID == plan && s.Enabled && slices.Contains(s.ServiceIDs, id) })
	if i < 0 || j < 0 {
		return Config{}, 0, ErrInvalid
	}
	m, s := c.Models[i], c.Schemes[j]
	s.ServiceIDs = []string{id}
	c.Models = []cutgw.PriceSource{m}
	c.Schemes = []cutgw.PriceScheme{s}
	rate := m.Micros
	if c.Rule.Base != nil {
		rate = *c.Rule.Base
	}
	service, hasService := c.Rule.Services[id]
	scheme, hasScheme := c.Rule.Schemes[plan]
	c.Rule.Services, c.Rule.Schemes = catalog.PriceAmounts{}, catalog.PriceAmounts{}
	if hasService {
		rate = service
		c.Rule.Services[id] = service
	}
	if hasScheme {
		rate = scheme
		c.Rule.Schemes[plan] = scheme
	}
	// A missing gateway price cannot silently turn a paid route into a free one.
	if m.Micros <= 0 && (c.Rule.Base == nil || *c.Rule.Base != 0) {
		return Config{}, 0, ErrInvalid
	}
	if c.Rule.Base != nil && *c.Rule.Base == 0 {
		rate = 0
	}
	return c, rate, nil
}
