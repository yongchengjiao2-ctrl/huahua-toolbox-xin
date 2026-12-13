package creation

import (
	"path/filepath"
	"testing"
)

func TestVSRInstallBaseUsesChosenFolder(t *testing.T) {
	s := &Service{stateDir: t.TempDir()}
	root := t.TempDir()

	got, err := vsrInstallBase(s, root)
	if err != nil || got != filepath.Join(root, "HuahuaComponents") {
		t.Fatalf("got %q, %v", got, err)
	}
	// 已经选到 HuahuaComponents 本身时不再重复嵌套
	got, err = vsrInstallBase(s, filepath.Join(root, "HuahuaComponents"))
	if err != nil || got != filepath.Join(root, "HuahuaComponents") {
		t.Fatalf("nested: got %q, %v", got, err)
	}
	if got, _ := vsrInstallBase(s, ""); got != vsrComponentsBase(s) {
		t.Fatalf("empty should fall back to default, got %q", got)
	}
	if _, err := vsrInstallBase(s, "relative/dir"); err == nil {
		t.Fatal("relative path should be rejected")
	}
}
