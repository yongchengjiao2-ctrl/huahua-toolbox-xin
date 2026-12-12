package creation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestVSRPinnedAssets(t *testing.T) {
	for _, variant := range vsrVariants {
		parts := vsrAssets(variant)
		if len(parts) == 0 {
			t.Fatal(variant)
		}
		for _, asset := range parts {
			if len(asset.SHA256) != 64 || asset.Size <= 0 || asset.Name == "" {
				t.Fatal(asset)
			}
		}
	}
	parts := vsrAssets("nvidia-cuda-11.8")
	if len(parts) != 3 || parts[0].Name != "vsr-v1.1.1-windows-nvidia-cuda-11.8.7z.001" || parts[2].Name != "vsr-v1.1.1-windows-nvidia-cuda-11.8.7z.003" {
		t.Fatal(parts)
	}
	if parts := vsrAssets("directml"); len(parts) != 1 || parts[0].Name != "vsr-v1.1.1-windows-directml.7z" {
		t.Fatal(parts)
	}
}

func TestVSRResourcesLayout(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "resources")
	py := filepath.Join(base, "Python", "python.exe")
	for _, path := range []string{filepath.Join(root, "gui.py"), py} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if found := findVSRAppRoot(base); found != root || findVSRPython(found) != py {
		t.Fatalf("root=%s python=%s", found, findVSRPython(found))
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
