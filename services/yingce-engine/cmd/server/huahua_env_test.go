package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHuahuaEnvCompat(t *testing.T) {
	root := t.TempDir()
	exeDir := filepath.Join(root, "tools", "yingce-engine")
	legacy := filepath.Join(root, "plugins", "yingce-core")
	upstream := filepath.Join(root, "plugins", "huahua-canvas-packages")
	pi := filepath.Join(exeDir, "agent-runtime", "pi")
	nodeDir := filepath.Join(exeDir, "node")
	for _, dir := range []string{exeDir, filepath.Join(legacy, "a6api"), upstream, pi, nodeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	nodeName := "node"
	if runtime.GOOS == "windows" {
		nodeName = "node.exe"
	}
	for _, file := range []string{
		filepath.Join(legacy, "a6api", "manifest.json"),
		filepath.Join(upstream, "a6api.yingce-plugin"),
		filepath.Join(pi, "agent-runtime.mjs"),
		filepath.Join(nodeDir, nodeName),
	} {
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	env := map[string]string{"CANVAS_OFFICIAL_PLUGIN_DIR": legacy, "PATH": "/usr/bin"}
	getenv := func(k string) string { return env[k] }
	setenv := func(k, v string) error { env[k] = v; return nil }
	noNode := func(string) (string, error) { return "", errors.New("not found") }

	notes := applyHuahuaEnvCompat(exeDir, getenv, setenv, noNode)
	if env["CANVAS_OFFICIAL_PLUGIN_DIR"] != upstream {
		t.Fatalf("plugin dir = %q, want %q (notes %v)", env["CANVAS_OFFICIAL_PLUGIN_DIR"], upstream, notes)
	}
	if env["CANVAS_PI_RUNTIME_DIR"] != pi {
		t.Fatalf("pi dir = %q, want %q", env["CANVAS_PI_RUNTIME_DIR"], pi)
	}
	if want := nodeDir + string(os.PathListSeparator) + "/usr/bin"; env["PATH"] != want {
		t.Fatalf("PATH = %q, want %q", env["PATH"], want)
	}

	// 调用方已正确设置的值不被覆盖；PATH 里已有 node 时不改 PATH。
	env = map[string]string{"CANVAS_OFFICIAL_PLUGIN_DIR": upstream, "CANVAS_PI_RUNTIME_DIR": "/custom/pi", "PATH": "/usr/bin"}
	hasNode := func(string) (string, error) { return "/usr/bin/node", nil }
	if notes := applyHuahuaEnvCompat(exeDir, getenv, setenv, hasNode); len(notes) != 0 {
		t.Fatalf("expected no changes, got %v", notes)
	}
	if env["CANVAS_OFFICIAL_PLUGIN_DIR"] != upstream || env["CANVAS_PI_RUNTIME_DIR"] != "/custom/pi" || env["PATH"] != "/usr/bin" {
		t.Fatalf("env changed: %v", env)
	}
}

func TestHuahuaEnvCompatRejectsInternalPackageStore(t *testing.T) {
	root := t.TempDir()
	exeDir := filepath.Join(root, "tools", "yingce-engine")
	dataDir := filepath.Join(root, "data", "yingce-canvas-engine")
	store := filepath.Join(dataDir, "plugin-packages")
	official := filepath.Join(exeDir, "plugin-packages")
	for _, dir := range []string{store, official} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{filepath.Join(store, "0354a91a.yingce-plugin"), filepath.Join(official, "a6api.yingce-plugin")} {
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"CANVAS_OFFICIAL_PLUGIN_DIR": store, "CANVAS_BACKEND_DATA_DIR": dataDir, "CANVAS_PI_RUNTIME_DIR": "/x"}
	applyHuahuaEnvCompat(exeDir, func(k string) string { return env[k] }, func(k, v string) error { env[k] = v; return nil }, func(string) (string, error) { return "node", nil })
	if env["CANVAS_OFFICIAL_PLUGIN_DIR"] != official {
		t.Fatalf("plugin dir = %q, want %q", env["CANVAS_OFFICIAL_PLUGIN_DIR"], official)
	}
}

func TestHuahuaExitWithParentEnabled(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{}, false},
		{map[string]string{"HUAHUA_YINGCE_SSO_SECRET": "s"}, true},
		{map[string]string{"HUAHUA_YINGCE_SSO_SECRET": "s", "HUAHUA_YINGCE_EXIT_WITH_PARENT": "0"}, false},
		{map[string]string{"HUAHUA_YINGCE_EXIT_WITH_PARENT": "1"}, true},
	}
	for _, c := range cases {
		if got := huahuaExitWithParentEnabled(func(k string) string { return c.env[k] }); got != c.want {
			t.Fatalf("env %v: got %v want %v", c.env, got, c.want)
		}
	}
}
