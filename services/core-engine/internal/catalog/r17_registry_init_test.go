package catalog

import (
	"sync"
	"testing"
)

func TestR17RegistryColdOpen(t *testing.T) {
	dir := t.TempDir()
	start := make(chan struct{})
	var group sync.WaitGroup
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			r, err := OpenRegistry(dir)
			if err != nil {
				t.Error(err)
				return
			}
			defer r.Close()
			rows, err := r.List("", false)
			if err != nil || len(rows) != len(defaults()) {
				t.Errorf("incomplete catalog: %d, %v", len(rows), err)
			}
		}()
	}
	close(start)
	group.Wait()
}

func TestR17RegistrySeedRollback(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// Fail after the first missing default would have been restored.
	if _, err = r.db.Exec(`UPDATE applications SET owner='fixture',revision=9 WHERE id='canvas';
 DELETE FROM applications WHERE id IN ('toolbox','cut');
 CREATE TRIGGER reject_seed BEFORE INSERT ON applications WHEN NEW.id='cut'
 BEGIN SELECT RAISE(ABORT,'seed test'); END;`); err != nil {
		t.Fatal(err)
	}
	if failed, err := OpenRegistry(dir); err == nil {
		failed.Close()
		t.Fatal("unexpected successful initialization")
	}
	if rows, err := r.List("toolbox", false); err != nil || len(rows) != 0 {
		t.Fatal("partial seed persisted", rows, err)
	}
	if _, err = r.db.Exec("DROP TRIGGER reject_seed"); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	for _, id := range []string{"canvas", "cut", "toolbox"} {
		rows, err := again.List(id, false)
		if err != nil || len(rows) != 1 {
			t.Fatal(id, err)
		}
		if id == "canvas" && (rows[0].Revision != 9 || rows[0].Owner != "fixture") {
			t.Fatal("lost persistent edit")
		}
	}
	var integrity string
	if err := again.db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatal(integrity, err)
	}
}
