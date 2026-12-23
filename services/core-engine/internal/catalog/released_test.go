package catalog

import "testing"

// 旧库没有这张表：从发布记录补齐；灰度过、全量过的算，只预览过的不算。
func TestReleasedHashesBackfill(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	step := func(e ReleaseEvent) {
		t.Helper()
		last, err := r.ReleaseHistory()
		if err != nil {
			t.Fatal(err)
		}
		if len(last) > 0 {
			e.Seq = last[0].Seq
		}
		e.Revision, _, _ = r.Published("cut")
		if err := r.AppendRelease(e); err != nil {
			t.Fatal(err)
		}
	}
	step(ReleaseEvent{Action: "full", Stable: []string{"first"}, Candidate: []string{"first"}})
	step(ReleaseEvent{Action: "pilot", Stable: []string{"first"}, Candidate: []string{"first", "pilot"}, Tester: "u"})
	step(ReleaseEvent{Action: "rollback", Stable: []string{"first"}})
	step(ReleaseEvent{Action: "preview", Stable: []string{"first"}, Candidate: []string{"draft"}})
	step(ReleaseEvent{Action: "full", Stable: []string{"second"}, Candidate: []string{"second"}})
	want := map[string]bool{"first": true, "pilot": true, "second": true, "draft": false, "": false, "none": false}
	check := func(when string) {
		t.Helper()
		for h, ok := range want {
			if got, err := r.WasReleased(h); err != nil || got != ok {
				t.Fatal(when, h, got, err)
			}
		}
	}
	check("新库")
	if _, err := r.db.Exec("DROP TABLE released_hashes"); err != nil {
		t.Fatal(err)
	}
	r.Close()
	if r, err = OpenRegistry(dir); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	check("旧库升级")
	if err := r.SwapRelease("cut", 1, []string{"never"}); err != ErrConflict {
		t.Fatal(err)
	}
	if ok, _ := r.WasReleased("never"); ok {
		t.Fatal("没换成功也记上了")
	}
}
