package catalog

import "testing"

func TestHH13LegacyEntryMigration(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the first HH-13 seed, including an administrator's prior edit.
	if _, err = r.db.Exec(`DELETE FROM applications WHERE id='yingce-collab-canvas';
 UPDATE applications SET entry='yingce-collab-canvas',frontend='apps/workspace-ui/src/modules/canvas',owner='fixture',revision=3 WHERE id='canvas'`); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		r, err = OpenRegistry(dir)
		if err != nil {
			t.Fatal(err)
		}
		draft, err := r.List("canvas", false)
		if err != nil || len(draft) != 1 || draft[0].Entry != "canvas" || draft[0].Revision != 4 || draft[0].Owner != "fixture" || draft[0].Status != "development" {
			t.Fatal(draft, err)
		}
		legacy, err := r.List("yingce-collab-canvas", true)
		if err != nil || len(legacy) != 1 || legacy[0].Entry != "yingce-collab-canvas" || legacy[0].Frontend == draft[0].Frontend {
			t.Fatal(legacy, err)
		}
		if err = r.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
