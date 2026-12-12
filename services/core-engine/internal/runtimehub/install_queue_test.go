package runtimehub

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConsumeInstallerQueueSkipsMissingSourcesAndRunsOnce(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(ManagerOptions{DataDir: dir, DisableCommonDirs: true, DefaultMirrors: map[string]string{"ffmpeg": ""}})
	if err != nil {
		t.Fatal(err)
	}
	q := filepath.Join(dir, InstallerQueueFile)
	if err := os.WriteFile(q, []byte(`{"components":["drama-roughcut","libvlc","bogus"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	started, skipped := m.ConsumeInstallerQueue(q)
	if len(started) != 0 {
		t.Fatalf("nothing has a download source, got started=%v", started)
	}
	if skipped["drama-roughcut"] == "" || skipped["libvlc"] == "" {
		t.Fatalf("expected skip reasons, got %v", skipped)
	}
	// second call is a no-op for the same queue file
	_, skipped2 := m.ConsumeInstallerQueue(q)
	if len(skipped2) != 0 {
		t.Fatalf("queue should be consumed once, got %v", skipped2)
	}
}
