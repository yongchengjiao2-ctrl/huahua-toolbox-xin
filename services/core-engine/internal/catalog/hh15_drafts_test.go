package catalog

import (
	"errors"
	"testing"
)

func TestHH15ConcurrentDrafts(t *testing.T) {
	r, err := OpenRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	rev := int64(0)
	position, hidden := 10, true
	in := FeatureEdit{AppID: "cut", FeatureID: "cut.tts", Name: "配音", Sort: &position, Hidden: &hidden, Revision: &rev}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { results <- r.SaveDraft(in) }()
	}
	first, second := <-results, <-results
	if first != nil && second == nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrConflict) {
		t.Fatal(first, second)
	}
	rows, err := r.Drafts(FeatureQuery{AppID: "cut"})
	if err != nil || len(rows) < 2 || rows[0].ID != "cut.copywrite" || rows[1].ID != "cut.tts" || rows[1].Revision != 1 {
		t.Fatal("unstable tie", err)
	}
	rev = 1
	in.Name = "新配音"
	if err := r.SaveDraft(in); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := r.db.QueryRow(`SELECT count(*) FROM feature_drafts WHERE feature_id='cut.tts'`).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}
