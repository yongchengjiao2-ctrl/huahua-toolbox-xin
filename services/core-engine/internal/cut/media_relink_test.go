package cut

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverMovedFileEvidence(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "new", "Music")
	old := filepath.Join(tmp, "old", "Music", "scene", "sample.wav")
	file := filepath.Join(root, "scene", "sample.wav")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("real"), 0600); err != nil {
		t.Fatal(err)
	}
	if movedMediaCandidate(root, old) != file {
		t.Fatal("relative path missing")
	}
	for _, pair := range [][2]string{{root, file}, {root, "sample.wav"}, {"Music", old}, {filepath.Join(tmp, "else"), old}, {root, filepath.Join(tmp, "old", "Other", "sample.wav")}} {
		if s := movedMediaCandidate(pair[0], pair[1]); s != "" {
			t.Fatalf("unexpected match: %q", s)
		}
	}
	sample := Media{Path: old, Kind: "audio", HasAudio: true, DurationUs: 2 * Second, Stamp: "4:0"}
	probed := sample
	called := 0
	probe := func(ctx context.Context, p string) (*Media, error) {
		if p != file {
			t.Fatalf("unexpected probe: %q", p)
		}
		called++
		return &probed, nil
	}
	ctx := context.Background()
	result, ok := verifiedMovedFile(ctx, root, file, &sample, probe)
	if !ok || result.path != file || result.stamp == "" || called != 1 {
		t.Fatal("verified same track not accepted")
	}
	bad := sample
	bad.Stamp = "2:0"
	if _, ok := verifiedMovedFile(ctx, root, file, &bad, probe); ok || called != 1 {
		t.Fatal("wrong size accepted")
	}
	if _, ok := verifiedMovedFile(ctx, filepath.Join(tmp, "old"), file, &sample, probe); ok || called != 1 {
		t.Fatal("unrelated root")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, ok := verifiedMovedFile(canceled, root, file, &sample, probe); ok || called != 1 {
		t.Fatal("ignored cancellation")
	}
	for _, change := range []func(*Media){
		func(m *Media) { m.DurationUs += 25001 },
		func(m *Media) { m.Width++ },
		func(m *Media) { m.HasAudio = false },
		func(m *Media) { m.Kind = "video" },
	} {
		probed = sample
		change(&probed)
		if _, ok := verifiedMovedFile(ctx, root, file, &sample, probe); ok {
			t.Fatal("accepted a different recording")
		}
	}
	if err := os.Symlink(filepath.Dir(file), filepath.Join(root, "redirect")); err == nil {
		if _, ok := verifiedMovedFile(ctx, root, filepath.Join(root, "redirect", "sample.wav"), &sample, probe); ok {
			t.Fatal("followed linked subdirectory")
		}
	}
}

func TestRecoverMediaProtectsNewerProject(t *testing.T) {
	e, p := twoDialogClips(t)
	var changed *RevisionConflict
	if _, err := e.RecoverMedia(context.Background(), p.ID, p.Rev+1); !errors.As(err, &changed) || changed.Rev != p.Rev {
		t.Fatalf("stale revision not rejected: %v", err)
	}
}
