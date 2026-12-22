package membership

import (
	"testing"
	"time"
)

func TestHH16ReadOnlyAccount(t *testing.T) {
	e, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	e.PricingAccount("absent", now)
	if e.data.Users["absent"] != nil {
		t.Fatal("preview created wallet")
	}
	past := now.Add(-time.Hour)
	user := &UserMembershipState{UserID: "expired", CurrentTier: TierProMonth, PaidTier: TierProMonth, PaidTierExpiresAt: &past, TierExpiresAt: &past}
	e.data.Users["expired"] = user
	a := e.PricingAccount(user.UserID, now)
	if a.Paid || a.Plan.ID != TierFree || user.CurrentTier != TierProMonth || user.TrialStartedAt != nil {
		t.Fatal("preview changed state or used expired discount")
	}
}
