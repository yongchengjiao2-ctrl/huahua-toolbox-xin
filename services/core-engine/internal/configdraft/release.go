package configdraft

import (
	"errors"
	"slices"
	"sort"
	"time"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/entitlement"
)

var ErrRelease = errors.New("发布清单无效")

// Activate takes a complete reviewed manifest, including when rolling back.
func (s Service) Activate(app string, expected int64, hashes []string) error {
	if err := s.validateManifest(app, expected, hashes); err != nil {
		return err
	}
	return s.Prices.Registry.SwapRelease(app, expected, hashes)
}
func (s Service) validateManifest(app string, expected int64, hashes []string) error {
	if app != "cut" || expected < 0 {
		return ErrRelease
	}
	seen := map[[2]string]bool{}
	features := map[string]catalog.FeatureDraft{}
	for _, hash := range hashes {
		snap, err := s.Load(hash)
		if err != nil {
			return err
		}
		d, err := snap.Internal()
		f := d.Feature
		key := [2]string{f.ID, d.Workflow.Plan.ID}
		if d.Workflow.Selected != nil && !*d.Workflow.Selected || d.Workflow.Pricing.Validate() != nil || d.Workflow.Inputs.Validate() != nil {
			return ErrRelease
		}
		if err != nil || f.AppID != app || f.ID == "" || key[1] == "" || seen[key] || d.Requires.Schema != Schema || len(d.Workflow.Steps) == 0 {
			return ErrRelease
		}
		// Old stored manifests have no owner marker. Never consult today's
		// mutable Skill catalog to reinterpret one during rollback.
		if plan := d.Workflow.Plan; plan.FeatureID != "" {
			if plan.FeatureID != f.ID {
				return ErrRelease
			}
			for _, step := range d.Workflow.Steps {
				if len(step.Skills) == 0 {
					return ErrRelease
				}
				for _, skill := range step.Skills {
					if skill.FeatureID != step.FeatureID {
						return ErrRelease
					}
				}
			}
		}
		if prev, ok := features[f.ID]; ok && (prev.Revision != f.Revision || prev.Name != f.Name || prev.Hidden != f.Hidden || prev.Sort != f.Sort) {
			return ErrRelease
		}
		seen[key] = true
		features[f.ID] = f
	}
	return nil
}

func (s Service) ForUser(app, uid string, c Client) (catalog.ClientRelease, error) {
	out := catalog.ClientRelease{Schema: Schema, AppID: app, Plans: []catalog.ClientPlan{}}
	if app != "cut" {
		return out, ErrRelease
	}
	reg := s.Prices.Registry
	rev, hashes, err := reg.PublishedFor(uid)
	if err != nil {
		return out, err
	}
	return s.view(uid, c, rev, hashes)
}
func (s Service) view(uid string, c Client, rev int64, hashes []string) (catalog.ClientRelease, error) {
	app := "cut"
	reg := s.Prices.Registry
	out := catalog.ClientRelease{Schema: Schema, AppID: app, Plans: []catalog.ClientPlan{}}
	out.Revision = rev
	apps, err := reg.List(app, true)
	if err != nil {
		return out, err
	}
	u, ok := s.Prices.Users.FindUser(uid)
	allowed := false
	if ok && u.ID == uid && u.Status == auth.StatusActive && len(apps) == 1 {
		a := s.Prices.Members.PricingAccount(uid, time.Now())
		allowed = s.Prices.Access.EvaluateAccess(entitlement.AccessEvalRequest{FeatureID: apps[0].Entry, User: entitlement.UserEntitlementState{
			UserID: uid, Role: string(u.Role), MembershipTier: string(a.Plan.ID), HasPaidMember: a.Paid, PaidTopupMicros: a.Topup, FirstMonthTrialActive: a.Trial}}).Allowed
	}
	out.Restricted = !allowed
	if allowed && c.Schema == Schema {
		for _, hash := range hashes {
			snap, err := s.Load(hash)
			if err != nil {
				return out, err
			}
			p, err := snap.ClientView(c)
			if err != nil || p.AppID != app || p.Hidden || !slices.Contains(c.Features, p.FeatureID) {
				continue
			}
			// An old client's digest omits unknown fields. Serialize the original shape.
			if (Requirement{MinVersion: "6.9.17"}).Check(c) != nil {
				p.SkillID, p.Description, p.Category = "", "", ""
				p.Selected, p.Pricing, p.Inputs = nil, nil, nil
				p.VoiceID = ""
			}
			out.Plans = append(out.Plans, catalog.ClientPlan{VoiceID: p.VoiceID, SkillID: p.SkillID, Description: p.Description, Category: p.Category, Selected: p.Selected, Inputs: p.Inputs, Pricing: p.Pricing, Hash: p.Hash, FeatureID: p.FeatureID, Name: p.Name, Sort: p.Sort, PlanID: p.PlanID, PlanName: p.PlanName, Summary: p.Summary, PlanSort: p.PlanSort, Rates: p.Rates})
		}
	}
	sort.Slice(out.Plans, func(i, j int) bool {
		a, b := out.Plans[i], out.Plans[j]
		if a.Sort != b.Sort {
			return a.Sort < b.Sort
		}
		if a.FeatureID != b.FeatureID {
			return a.FeatureID < b.FeatureID
		}
		if a.PlanSort != b.PlanSort {
			return a.PlanSort < b.PlanSort
		}
		return a.PlanID < b.PlanID
	})
	out.Version = out.Digest()
	return out, nil
}
