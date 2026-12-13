package studio

import (
	"bytes"
	"context"
	"testing"
)

func TestDramaOwnerIsolation(t *testing.T) {
	cfg := Config{DataDir: t.TempDir(), Mode: "server"}
	s, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, b := s.Reports("a"), s.Reports("b")
	in := DramaRegistryItem{Title: "私人日报", Season: 1, TotalEpisodes: 10, OwnerUserID: "b"}
	first, err := s.UpsertDramaRegistry(Actor{UserID: "a", DisplayName: "same"}, in)
	if err != nil || first.OwnerUserID != "a" {
		t.Fatal(first, err)
	}
	if _, err = s.UpsertDramaRegistry(Actor{UserID: "b", DisplayName: "same", IsAdmin: true}, *first); err == nil {
		t.Fatal("foreign edit")
	}
	snap := RecordDramaSnapshotInput{Title: in.Title, Season: 1}
	d, _, err := a.RecordDramaSnapshot(snap)
	if err != nil {
		t.Fatal(err)
	}
	csv, err := b.ExportDramaMetricsCSV()
	if err != nil || bytes.Contains(csv, []byte(in.Title)) || len(b.ListDramaRegistry("", false))+len(b.ListUnifiedMyDramas()) != 0 {
		t.Fatal("leak", err)
	}
	if _, _, err = b.SearchAndCollectDramaMetrics(context.Background(), LiveDramaCollectRequest{DramaID: d.ID}); err == nil {
		t.Fatal("foreign fetch")
	}
	if _, err = s.UpsertDramaRegistry(Actor{UserID: "b"}, in); err != nil {
		t.Fatal(err)
	}
	other, created, err := b.RecordDramaSnapshot(snap)
	if err != nil || !created || other.ID == d.ID {
		t.Fatal("cross-user merge", err)
	}
	if _, _, err = a.DeleteDramaRegistry(first.ID, "", 1, true); err != nil {
		t.Fatal(err)
	}
	again, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Reports("a").ListDramaMetrics("", false)) != 0 || len(again.Reports("b").ListDramaMetrics("", false)) != 1 || len(again.Reports("b").ListDramaRegistry("", false)) != 1 {
		t.Fatal("cascade or persistence")
	}
	again.data.Dramas[other.ID].OwnerUserID = ""
	if len(again.Reports("b").ListDramaMetrics("", false))+len(again.Reports("").ListDramaMetrics("", false)) != 0 {
		t.Fatal("unowned rows exposed")
	}
}
