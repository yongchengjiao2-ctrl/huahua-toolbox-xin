package catalog

import (
	"context"
	"encoding/json"
	"testing"

	"huahua-toolbox/core-engine/internal/cutjob"
)

func TestHH28Checkpoints(t *testing.T) {
	r, err := OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.RegisterCut("job", "user", "project", "cut.asr", "hash", 1000000); err != nil {
		t.Fatal(err)
	}
	if err = r.QueueCut("job", "user", 0); err != nil {
		t.Fatal(err)
	}
	ctx, done, err := r.StartCut(context.Background(), "job", "user")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if err = r.CancelCut("job", "wrong"); err == nil {
		t.Fatal("other user cancelled")
	}
	if err = r.CancelCut("job", "user"); err != nil || ctx.Err() == nil {
		t.Fatal("request still running")
	}
	if r.FinishCut("job", "user", "ready", "", "digest", []byte("late")) == nil {
		t.Fatal("late result")
	}
	events, err := r.CutEvents("user", "project", 0)
	if err != nil || len(events) != 4 || events[3].State != "cancelled" {
		t.Fatal(events, err)
	}
	raw, _ := json.Marshal(events)
	var decoded []map[string]any
	_ = json.Unmarshal(raw, &decoded)
	for _, e := range decoded {
		if _, exists := e["total"]; exists {
			t.Fatal("unknown total")
		}
	}
	out := cutjob.Output{Project: "project", Task: "previous", Result: cutjob.Result{Feature: "cut.asr", Text: "fixture"}}
	b, _ := json.Marshal(out)
	_, err = r.db.Exec("INSERT INTO cut_executions(task_id,user_id,config_hash,state,output) VALUES('previous','user','hash','ready',?)", b)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.UpgradeCutResults(func(task, uid string, plain []byte) ([]byte, error) {
		if task != out.Task || uid != "user" || string(plain) != string(b) {
			t.Fatal("wrong binding")
		}
		return []byte("sealed"), nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, data, _ := r.CutResult(out.Task, "user"); string(data) != "sealed" {
		t.Fatal("legacy cache")
	}
	if _, err = r.db.Exec("UPDATE cut_executions SET updated_at=datetime('now','-25 hours') WHERE task_id='previous'"); err != nil {
		t.Fatal(err)
	}
	r.expireCutResults()
	if state, data, _ := r.CutResult(out.Task, "user"); state != "expired" || len(data) > 0 {
		t.Fatal(state)
	}
	tail, err := r.CutEvents("user", "project", events[3].Seq)
	if err != nil || len(tail) != 2 || tail[1].Phase != "expired" {
		t.Fatal(tail, err)
	}
}
