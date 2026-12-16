package cut

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPersonalBinding(t *testing.T) {
	e := testEngine(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "脚步.wav"), testWAV(.4), 0600); err != nil {
		t.Fatal(err)
	}
	m := e.Music
	m.loadPersonal()
	if _, err := m.bindPersonal("//example/shared", true); err == nil {
		t.Fatal("shared folder")
	}
	info, err := m.bindPersonal(dir, true)
	if err != nil || info.Count != 1 {
		t.Fatal(info, err)
	}
	items := m.Search("脚步", "音效", 1, 40).Items
	if len(items) != 1 {
		t.Fatal(items)
	}
	id := items[0].ID
	if err = m.updateNote(id, sfxNote{Tags: []string{"跑步同步"}}, false); err != nil {
		t.Fatal(err)
	}
	fresh := newMusicLib(e)
	if fresh.Search("跑步同步", "local", 1, 40).Total != 1 {
		t.Fatal("tag persistence")
	}
	if _, err = fresh.bindPersonal("", true); err != nil {
		t.Fatal(err)
	}
	if _, err = fresh.localPath(id, "", ""); err == nil {
		t.Fatal("stale id")
	}
}
