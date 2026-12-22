package catalog

import (
	"errors"
	"testing"
)

func TestR1708SharedSQLite(t *testing.T) {
	dir := t.TempDir()
	open := func() *Registry {
		r, err := OpenRegistry(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		return r
	}
	a, b := open(), open()
	position, hidden := 10, true
	for rev := int64(0); rev < 50; rev++ {
		in := FeatureEdit{AppID: "cut", FeatureID: "cut.tts", Name: "fixture", Sort: &position, Hidden: &hidden, Revision: &rev}
		start := make(chan struct{})
		result := make(chan error, 2)
		for _, r := range []*Registry{a, b} {
			go func(r *Registry) { <-start; result <- r.SaveDraft(in) }(r)
		}
		close(start)
		first, second := <-result, <-result
		if first != nil {
			first, second = second, first
		}
		if first != nil || !errors.Is(second, ErrConflict) {
			t.Fatalf("rev=%d got %v / %v", rev, first, second)
		}
	}
	var count, maxRev int
	if err := b.db.QueryRow("SELECT COUNT(*),MAX(revision) FROM feature_drafts WHERE app_id='cut' AND feature_id='cut.tts'").Scan(&count, &maxRev); err != nil || count != 50 || maxRev != 50 {
		t.Fatal(count, maxRev, err)
	}
}
