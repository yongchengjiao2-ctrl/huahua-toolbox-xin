package membership

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestHH29AtomicPosting(t *testing.T) {
	dir := t.TempDir()
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.AdminGrantUserCredits("fixture", 20, 0, "test", "test"); err != nil {
		t.Fatal(err)
	}
	task, err := e.ConfirmCut("fixture", "req", "quote", "digest", 7000001, func(PricingAccount, time.Time) (CutTaskBinding, error) {
		return CutTaskBinding{FeatureID: "cut.title", ConfigHash: "hash", RequestDigest: "digest", PriceJSON: "{}", Final: 7000001}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.SettleReservation(task.ReservationID, 1); err == nil {
		t.Fatal("generic settlement bypass")
	}
	if _, _, err = e.RefundReservation(task.ReservationID, "test"); err == nil {
		t.Fatal("generic refund bypass")
	}
	if _, err = e.FinalizeCut("other", task.TaskID, "applied"); err == nil {
		t.Fatal("owner")
	}
	file := e.storageFile
	e.storageFile = filepath.Join(dir, "missing", "store")
	n := len(e.data.Ledgers)
	if _, err = e.FinalizeCut("fixture", task.TaskID, "failed"); err == nil || !e.ExecutableCut("fixture", task.TaskID) || len(e.data.Ledgers) != n {
		t.Fatal("partial wallet commit")
	}
	e.storageFile = file
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, err := e.FinalizeCut("fixture", task.TaskID, "applied")
			if err != nil || b.Charged != 7000001 || b.LedgerID == "" {
				t.Error(b, err)
			}
		}()
	}
	wg.Wait()
	e, err = NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.FinalizeCut("fixture", task.TaskID, "applied")
	if err != nil || len(e.data.Ledgers) != n+1 || b.LedgerID != e.data.Ledgers[n].ID {
		t.Fatal("duplicate", err)
	}
	if _, err = e.FinalizeCut("fixture", task.TaskID, "cancelled"); err == nil {
		t.Fatal("contradictory reversal")
	}
	u, _, _, _, report := e.BillingState("fixture")
	if u.ReservedMicros != 0 || u.TotalAvailableMicros() != 12999999 || len(report.Issues) > 0 {
		t.Fatal(u.TotalAvailableMicros(), report.Issues)
	}
}
