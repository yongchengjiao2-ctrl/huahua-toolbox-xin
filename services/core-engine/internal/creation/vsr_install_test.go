package creation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPickVSRAssets_VolumesAndSingle(t *testing.T) {
	rels := []ghRelease{{TagName: "1.4.0", Assets: []ghAsset{
		{Name: "vsr-v1.4.0-windows-nvidia-cuda-11.8.7z.002"},
		{Name: "vsr-v1.4.0-windows-nvidia-cuda-11.8.7z.001"},
		{Name: "vsr-v1.4.0-windows-cpu.7z"},
		{Name: "vsr-v1.4.0-windows-directml.7z.sha256"},
	}}}
	tag, parts := pickVSRAssets(rels, "nvidia-cuda-11.8")
	if tag != "1.4.0" || len(parts) != 2 || parts[0].Name != "vsr-v1.4.0-windows-nvidia-cuda-11.8.7z.001" {
		t.Fatalf("volumes: %s %+v", tag, parts)
	}
	if _, parts := pickVSRAssets(rels, "cpu"); len(parts) != 1 {
		t.Fatalf("single: %+v", parts)
	}
	if _, parts := pickVSRAssets(rels, "directml"); len(parts) != 0 {
		t.Fatalf("sha256 must not match: %+v", parts)
	}
}

func TestVSRPreset_ProbeAndApply(t *testing.T) {
	data := t.TempDir()
	t.Setenv("HUAHUA_DATA_DIR", data)
	t.Setenv("LOCALAPPDATA", "")
	app := filepath.Join(data, "vsr", "Release")
	for _, d := range []string{"Python", "backend/models/big-lama", "config"} {
		if err := os.MkdirAll(filepath.Join(app, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(app, "gui.py"), []byte(""), 0o644)
	os.WriteFile(filepath.Join(app, "Python", "pythonw.exe"), []byte(""), 0o644)
	os.WriteFile(filepath.Join(app, "config", "config.json"), []byte(`{"Window":{"Width":1200},"Main":{"InpaintMode":"sttn-auto"}}`), 0o644)

	svc, err := NewService(Config{DataDir: t.TempDir(), Mode: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LinkVSRPath(filepath.Join(data, "vsr")); err != nil {
		t.Fatal(err)
	}
	probe := svc.ProbeVSRRuntime()
	if !probe.Available || probe.PythonPath == "" || probe.ComponentDir != app {
		t.Fatalf("probe: %+v", probe)
	}
	if _, err := svc.ApplyVSRPreset("2d-fine"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(app, "config", "config.json"))
	var doc map[string]map[string]any
	json.Unmarshal(raw, &doc)
	if doc["Main"]["InpaintMode"] != "lama" || doc["Window"]["Width"] != float64(1200) {
		t.Fatalf("config: %s", raw)
	}
	if cur := svc.CurrentVSRPreset(); cur != "2d-fine" {
		t.Fatalf("current=%q", cur)
	}
	if _, err := svc.ApplyVSRPreset("nope"); err == nil {
		t.Fatal("expected error")
	}
}
