package membership

import (
	"fmt"
	"sync"
	"testing"
)

func TestHH09ReplayAndRestart(t *testing.T) {
	dir := t.TempDir()
	e, err := NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	enabled, contact := true, "test@example.invalid"
	if _, err = e.UpdateCatalogConfig(CatalogUpdateInput{ManualEnabled: &enabled, AdminContact: &contact}, "test"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, err := e.CreateManualOrder("a", "pack_30", "web", "retry")
			if err != nil {
				t.Error(err)
				return
			}
			if _, err = e.ApplyManualAction("a", o.ID, "report"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	_, _, rows, orders := e.GetState("a")
	if len(orders) != 1 || orders[0].Status != "pending_review" || len(rows) != 0 {
		t.Fatal("concurrent replay")
	}
	first := orders[0]
	for i := 0; i < 21; i++ {
		if _, err = e.CreateManualOrder("a", "pack_30", "web", fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	e, err = NewEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, _, rows, orders = e.GetState("a")
	if len(orders) != 22 || len(rows) != 0 {
		t.Fatal("missing history or incorrect credit")
	}
	replay, err := e.ApplyManualAction("a", first.ID, "report")
	if err != nil || replay.ReportedAt == nil || !replay.ReportedAt.Equal(*first.ReportedAt) {
		t.Fatal("report changed after restart")
	}
	if _, err = e.CreateManualOrder("a", "pack_98", "web", "retry"); err == nil {
		t.Fatal("key reused for other product")
	}
	e.storageFile += "/unwritable" // the parent is a file
	if _, err = e.ApplyManualAction("a", orders[0].ID, "cancel"); err == nil {
		t.Fatal("expected persistence failure")
	}
	if o, _ := e.GetOrder(orders[0].ID); o.Status != "pending" {
		t.Fatal("unpersisted cancellation")
	}
}
