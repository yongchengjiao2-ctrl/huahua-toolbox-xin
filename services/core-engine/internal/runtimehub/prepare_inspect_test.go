package runtimehub

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetupReuseCompatibleModel(t *testing.T) {
	root := t.TempDir()
	py := filepath.Join(root, "python.exe")
	if err := os.WriteFile(py, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	st := &ComponentStatus{Source: SourceCommonDir, ActivePath: root, Status: StatusLinkedExisting,
		Preflight: &TTSPreflightReport{Complete: true, IntegrityVerified: true, PythonPath: py}}
	if err := checkInstalled(st, ComponentTTS1); err != nil {
		t.Fatal(err)
	}
	st.Preflight.Complete = false
	if checkInstalled(st, ComponentTTS1) == nil {
		t.Fatal("incomplete model accepted")
	}
	st.Preflight.Complete = true
	st.Preflight.IntegrityVerified = false
	if checkInstalled(st, ComponentTTS2) == nil {
		t.Fatal("failed integrity accepted")
	}
	st.Preflight = nil
	st.ActivePath = "http://127.0.0.1:1234"
	if checkInstalled(st, ComponentTTS2) == nil {
		t.Fatal("open port counted as installation")
	}
}

func TestLegacySetupPack(t *testing.T) {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	for _, key := range []string{ComponentHuahuaEdit, ComponentRoughcut} {
		root := filepath.Join(base, "花花的工具箱", "tools", key)
		for _, rel := range requiredFiles[key] {
			if legacySetupPack(key) != "" {
				t.Fatal("incomplete pack accepted")
			}
			path := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if legacySetupPack(key) != root {
			t.Fatal("legacy pack not detected", key)
		}
	}
}
