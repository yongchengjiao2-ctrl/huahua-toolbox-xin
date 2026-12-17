package membership

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHH26AtomicFailure(t *testing.T) {
	e, err := NewEngine(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.AdminGrantUserCredits("fixture", 20, 0, "fixture", "test"); err != nil {
		t.Fatal(err)
	}
	before, _, rows, _ := e.GetState("fixture")
	save := e.storageFile
	e.storageFile = filepath.Join(t.TempDir(), "missing", "snapshot")
	hold := func() (CutTaskBinding, error) {
		return e.ConfirmCut("fixture", "request", "quote", "digest", 7000001, func(a PricingAccount, now time.Time) (CutTaskBinding, error) {
			return CutTaskBinding{RequestDigest: "digest", FeatureID: "cut.title", ConfigHash: "archive", PriceJSON: "{}", Final: 7000001}, nil
		})
	}
	if _, err = hold(); err == nil {
		t.Fatal("missing storage")
	}
	e.storageFile = save
	after, _, current, _ := e.GetState("fixture")
	if len(e.data.CutTasks) != 0 || len(e.data.Reservations) != 0 || len(rows) != len(current) || before.TotalAvailableMicros() != after.TotalAvailableMicros() || after.ReservedMicros != 0 {
		t.Fatal("partial write")
	}
	e.data.Users["fixture"].BillingPreference = BillingPrefTeamOnly
	if _, err = hold(); err != ErrCutPayer {
		t.Fatal("unexpected personal fallback", err)
	}
	e.data.Users["fixture"].BillingPreference = BillingPrefPersonalOnly
	if _, err = e.AdminGiftMonth("fixture", "test", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	task, err := hold()
	if err != nil {
		t.Fatal(err)
	}
	res := e.data.Reservations[task.ReservationID]
	if res == nil || res.ReservedMicros != 7000001 || res.AppID != "cut" || res.UserID != "fixture" {
		t.Fatal("second discount", res)
	}
	if _, ok := e.CutTask("another", task.TaskID); ok {
		t.Fatal("cross account")
	}
}
