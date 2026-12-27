package collab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// HC-20：默认房间的旧名字改成花花画布；用户改过的名字保留。
func TestDefaultRoomLegacyName(t *testing.T) {
	const legacy, current = "影策·第一集多人协同分镜主画布", "花花画布·第一集多人协同分镜主画布"
	dir := t.TempDir()
	h, err := NewHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.rooms["room-main-studio"].state.Name; got != current {
		t.Fatalf("new room name = %q", got)
	}
	file := filepath.Join(dir, "collab_rooms", "room-main-studio.json")
	if err := h.saveRoomSnapshot(&h.rooms["room-main-studio"].state); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for stored, want := range map[string]string{legacy: current, "我的影策画布": "我的影策画布"} {
		if err := os.WriteFile(file, []byte(strings.Replace(string(raw), current, stored, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		h2, err := NewHub(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := h2.rooms["room-main-studio"].state.Name; got != want {
			t.Fatalf("%q → %q, want %q", stored, got, want)
		}
	}
}
