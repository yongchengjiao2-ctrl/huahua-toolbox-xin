package configdraft

import (
	"context"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/cutjob"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/pricing"
	"sync"
	"testing"
	"time"
)

func TestHH29Recovery(t *testing.T) {
	const uid = "fixture"
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var w *membership.Engine
	var r *catalog.Registry
	var s Service
	open := func() {
		var err error
		w, err = membership.NewEngine(dir)
		must(err)
		r, err = catalog.OpenRegistry(dir)
		must(err)
		s = Service{Prices: pricing.Service{Members: w, Registry: r}}
	}
	open()
	_, err := w.AdminGrantUserCredits(uid, 20, 0, "fixture", "test")
	must(err)
	hold := func(key string) string {
		v, err := w.ConfirmCut(uid, key, key, key, 1000000, func(membership.PricingAccount, time.Time) (membership.CutTaskBinding, error) {
			return membership.CutTaskBinding{FeatureID: "cut.title", ProjectID: key, ConfigHash: "hash", PriceJSON: "{}", RequestDigest: key, Final: 1000000}, nil
		})
		must(err)
		if key != "gap" {
			must(r.RegisterCut(v.TaskID, uid, key, v.FeatureID, v.ConfigHash, v.Final))
		}
		return v.TaskID
	}
	start := func(key string) string {
		id := hold(key)
		must(r.QueueCut(id, uid, 2))
		_, done, err := r.StartCut(context.Background(), id, uid)
		must(err)
		t.Cleanup(done)
		must(r.CutStep(id, uid, "step_done", "first", "", 1))
		return id
	}
	ready := func(key string) string {
		id := start(key)
		must(r.CutStep(id, uid, "step_done", "second", "", 2))
		must(r.FinishCut(id, uid, "ready", "", "digest", []byte("fixture")))
		return id
	}
	gap := hold("gap")
	partial := start("partial")
	must(r.FinishCut(partial, uid, "failed", "failure", "", nil))
	interrupted := start("interrupted")
	pending := ready("pending")
	applied := ready("delivered")
	must(r.AckCut(applied, uid, "delivered", "digest", 1))
	cancel := hold("cancel")
	must(r.CancelCut(cancel, uid))
	// Simulate process loss between the wallet commit and user event.
	original, err := w.FinalizeCut(uid, cancel, "cancelled")
	must(err)
	r.Close()
	open()
	defer r.Close()
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Acknowledge(uid, cutjob.Ack{Task: applied, Project: "delivered", Digest: "digest", Rev: 1}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	now := time.Now()
	s.RecoverCuts(now, true)
	if !w.ExecutableCut(uid, pending) || !w.ExecutableCut(uid, gap) {
		t.Fatal("grace period lost")
	}
	timeout := start("timeout")
	s.RecoverCuts(now.Add(31*time.Minute), false)
	if !w.ExecutableCut(uid, pending) {
		t.Fatal("client recovery window")
	}
	s.RecoverCuts(now.Add(25*time.Hour), false)
	if s.Acknowledge(uid, cutjob.Ack{Task: pending, Project: "pending", Digest: "digest", Rev: 1}) == nil {
		t.Fatal("expired receipt")
	}
	s.RecoverCuts(now.Add(26*time.Hour), false)
	for id, outcome := range map[string]string{gap: "timed_out", partial: "failed", interrupted: "interrupted", pending: "expired", applied: "applied", cancel: "cancelled", timeout: "timed_out"} {
		v, _ := w.CutTask(uid, id)
		b := v.Settlement
		if b.Outcome != outcome || b.Charged+b.Released != v.Final || b.LedgerID == "" || (id == cancel && b.LedgerID != original.LedgerID) {
			t.Fatal(id, outcome, b)
		}
		events, err := r.CutEvents(uid, v.ProjectID, 0)
		must(err)
		n := 0
		for _, e := range events {
			if e.Bill != nil {
				n++
				if e.Bill.Ledger != b.LedgerID {
					t.Fatal("wrong ledger")
				}
			}
		}
		if n != 1 {
			t.Fatal("duplicate projection", events)
		}
	}
	reviews, err := r.CutReviews()
	must(err)
	if len(reviews[pending]) != 2 || len(reviews[partial]) != 1 || len(reviews[interrupted]) != 1 {
		t.Fatal(reviews)
	}
	u, _, _, _, report := w.BillingState(uid)
	if u.ReservedMicros != 0 || u.TotalAvailableMicros() != 19000000 || len(report.Issues) > 0 {
		t.Fatal(u.ReservedMicros, u.TotalAvailableMicros(), report.Issues)
	}
}
