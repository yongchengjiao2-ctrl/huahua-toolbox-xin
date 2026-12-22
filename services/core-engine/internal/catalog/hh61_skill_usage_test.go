package catalog

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestHH61StoredAttempts(t *testing.T) {
	dir := t.TempDir()
	reg, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i, flags := range []struct{ Simulated, Preview bool }{{true, false}, {false, true}, {false, false}} {
		data, err := json.Marshal(struct {
			Attempt
			Simulated, Preview bool
		}{
			Attempt{Number: i + 1, Finished: &now, Status: "success", Skills: json.RawMessage(`[{"id":"history"}]`)},
			flags.Simulated, flags.Preview})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = reg.db.Exec("INSERT INTO cut_attempts VALUES(?,?,?)", "task", i+1, data); err != nil {
			t.Fatal(err)
		}
	}
	if err = reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	seen := 0
	applied := map[string]string{"task": "user"}
	err = reg.WalkSkillAttempts(context.Background(), applied, func(task string, a Attempt) error {
		if task != "task" || a.Number != 3 {
			t.Fatal("unexpected simulated or preview attempt", task, a.Number)
		}
		seen++
		return nil
	})
	if err != nil || seen != 1 {
		t.Fatal(err, seen)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = reg.WalkSkillAttempts(ctx, applied, func(string, Attempt) error { return nil }); err == nil {
		t.Fatal("cancelled read reported as complete")
	}
}
