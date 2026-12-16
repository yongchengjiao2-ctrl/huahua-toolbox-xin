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
	if _, err := m.bindPersonal("relative/path", true); err == nil {
		t.Fatal("relative folder")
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
	empty := t.TempDir()
	if _, err = m.bindPersonal(empty, true); err == nil {
		t.Fatal("empty library")
	}
	if m.Search("脚步", "local", 1, 10).Total != 1 {
		t.Fatal("failed change lost original library")
	}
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

func TestLXFolder(t *testing.T) {
	e := testEngine(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "demo.wav"), testWAV(.2), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.Music.setLXFolder(dir); err != nil {
		t.Fatal(err)
	}
	if err := e.Music.setLXFolder(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("accepted invalid folder")
	}
	if newMusicLib(e).Search("demo", "lx", 1, 10).Total != 1 {
		t.Fatal("download directory lost")
	}
	if err := e.Music.setLXFolder(""); err != nil || e.Music.lxFolder() != "" {
		t.Fatal(err)
	}
}
