package cut

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestWorkspaceSaved(t *testing.T) {
	dir := t.TempDir()
	e, err := NewEngine(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(e.Workspace()); got != "{}" {
		t.Fatalf("没存过时应为空对象：%s", got)
	}
	want := `{"layout":{"dir":"row"},"tabs":["a","b"]}`
	if err := e.SaveWorkspace(json.RawMessage(want)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{``, `[]`, `null`, `{"layout":`, `{"x":"` + strings.Repeat("a", workspaceMax) + `"}`} {
		if e.SaveWorkspace(json.RawMessage(bad)) == nil {
			t.Fatalf("应拒绝：%.40s", bad)
		}
	}
	again, err := NewEngine(dir, "test") // 重开还在
	if err != nil {
		t.Fatal(err)
	}
	if got := string(again.Workspace()); got != want {
		t.Fatalf("重开后变成 %s", got)
	}
	if err := os.WriteFile(e.workspacePath(), []byte(`{"layout":`), 0o644); err != nil { // 断电写了一半
		t.Fatal(err)
	}
	if got := string(e.Workspace()); got != "{}" {
		t.Fatalf("坏文件应当没存过：%s", got)
	}
}
