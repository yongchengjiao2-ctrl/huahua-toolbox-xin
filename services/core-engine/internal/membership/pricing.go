package membership

import (
	"strings"
	"time"
)

// DiscountedMicros keeps the wallet floor rounding while avoiding overflow of
// the intermediate product for large totals. Inputs are nonnegative, bps <= 10000.
func DiscountedMicros(base, bps int64) int64 {
	return base/10000*bps + base%10000*bps/10000
}

// PricingAccount is a server-side snapshot. Unlike TrialStatus or GetState, a
// preview never creates a wallet, starts a trial, writes a lease or expires lots.
type PricingAccount struct {
	Plan                  MembershipPlan
	Paid, Trial, NoPoints bool
	Topup                 int64
}

func (e *Engine) PricingAccount(id string, now time.Time) PricingAccount {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pricingAccountLocked(id, now)
}

func (e *Engine) pricingAccountLocked(id string, now time.Time) PricingAccount {
	a := PricingAccount{Plan: e.plans[TierFree], NoPoints: e.firstMonthFreeNoPoints}
	if e.data.Users[id] == nil {
		a.Trial = trialDays() > 0
		return a
	}
	u := *e.data.Users[id]
	expireTiers(&u, now)
	a.Trial = trialActiveAt(&u, now) || u.TrialStartedAt == nil && trialDays() > 0
	// Account-only preview: device-specific activation and offline leases are not portable.
	tier := u.CurrentTier
	if u.TierSourceLicenseCode != "" {
		tier = u.PaidTier
	}
	if p, ok := e.plans[tier]; ok {
		a.Plan = p
	}
	a.Paid = a.Plan.ID != TierFree
	for _, lot := range u.Lots {
		if lot != nil && lot.Bucket == BucketTopup && lot.RemainingMicros > 0 && strings.TrimSpace(lot.SourceLicenseCode) == "" && (lot.ExpiresAt == nil || now.Before(*lot.ExpiresAt)) {
			a.Topup += lot.RemainingMicros
		}
	}
	return a
}

// Include grandfathered tiers even if they are not currently sold.
func (e *Engine) PricingPlans() []MembershipPlan {
	e.mu.Lock()
	defer e.mu.Unlock()
	var plans []MembershipPlan
	for _, id := range []PlanTier{TierFree, TierProMonth, TierProYear, TierStudioPro} {
		if p, ok := e.plans[id]; ok {
			plans = append(plans, p)
		}
	}
	return plans
}
