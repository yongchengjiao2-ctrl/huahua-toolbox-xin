package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func hc05Touch(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func hc05ExeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// 安装包布局：tools/yingce-engine/{yingce-engine, plugin-packages/, agent-runtime/pi/, node/}
func TestHC05EngineLayoutInstallPackage(t *testing.T) {
	root := t.TempDir()
	engDir := filepath.Join(root, "tools", "yingce-engine")
	bin := filepath.Join(engDir, hc05ExeName("yingce-engine"))
	hc05Touch(t, bin)
	hc05Touch(t, filepath.Join(engDir, "plugin-packages", "openai-image.yingce-plugin"))
	hc05Touch(t, filepath.Join(engDir, "agent-runtime", "pi", "agent-runtime.mjs"))
	hc05Touch(t, filepath.Join(engDir, "node", hc05ExeName("node")))

	got := resolveYingceEngineLayout(bin)
	if got.OfficialPluginDir != filepath.Join(engDir, "plugin-packages") {
		t.Fatalf("plugin dir = %q", got.OfficialPluginDir)
	}
	if got.PiRuntimeDir != filepath.Join(engDir, "agent-runtime", "pi") {
		t.Fatalf("pi dir = %q", got.PiRuntimeDir)
	}
	if got.NodeDir != filepath.Join(engDir, "node") {
		t.Fatalf("node dir = %q", got.NodeDir)
	}
}

// 源码树布局：插件在 plugins/huahua-canvas-packages（不是旧格式的 plugins/yingce-core），
// Agent 运行时在 services/yingce-engine/agent-runtime/pi，Node 用 PATH 里的。
func TestHC05EngineLayoutSourceTree(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "tools", "yingce-engine", hc05ExeName("yingce-engine"))
	hc05Touch(t, bin)
	hc05Touch(t, filepath.Join(root, "plugins", "yingce-core", "x", "manifest.json"))
	hc05Touch(t, filepath.Join(root, "plugins", "huahua-canvas-packages", "kling.yingce-plugin"))
	hc05Touch(t, filepath.Join(root, "services", "yingce-engine", "agent-runtime", "pi", "agent-runtime.mjs"))

	got := resolveYingceEngineLayout(bin)
	if got.OfficialPluginDir != filepath.Join(root, "plugins", "huahua-canvas-packages") {
		t.Fatalf("plugin dir = %q", got.OfficialPluginDir)
	}
	if got.PiRuntimeDir != filepath.Join(root, "services", "yingce-engine", "agent-runtime", "pi") {
		t.Fatalf("pi dir = %q", got.PiRuntimeDir)
	}
	if got.NodeDir != "" {
		t.Fatalf("node dir should be empty, got %q", got.NodeDir)
	}
}

// 找不到 *.yingce-plugin 时不传 CANVAS_OFFICIAL_PLUGIN_DIR，也不再兜底到 <数据目录>/plugin-packages。
func TestHC05EngineLayoutNoPluginsNoFallbackToDataDir(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin", hc05ExeName("yingce-engine"))
	hc05Touch(t, bin)
	hc05Touch(t, filepath.Join(root, "bin", "plugin-packages", "README.md")) // 目录在但没有插件包
	wd, _ := os.Getwd()
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()

	got := resolveYingceEngineLayout(bin)
	if got.OfficialPluginDir != "" || got.PiRuntimeDir != "" || got.NodeDir != "" {
		t.Fatalf("expected empty layout, got %+v", got)
	}
	env := yingceEngineEnv([]string{"PATH=/usr/bin"}, got)
	for _, kv := range env {
		if strings.HasPrefix(kv, "CANVAS_OFFICIAL_PLUGIN_DIR=") || strings.HasPrefix(kv, "CANVAS_PI_RUNTIME_DIR=") {
			t.Fatalf("unexpected %s", kv)
		}
	}
}

func TestHC05EngineEnvPrependsNodeAndOverrides(t *testing.T) {
	layout := yingceEngineLayout{OfficialPluginDir: "/opt/p", PiRuntimeDir: "/opt/pi", NodeDir: "/opt/node"}
	base := []string{"HOME=/root", "PATH=/usr/bin" + string(os.PathListSeparator) + "/bin", "CANVAS_OFFICIAL_PLUGIN_DIR=/stale"}
	env := yingceEngineEnv(base, layout)
	last := map[string]string{}
	for _, kv := range env {
		i := strings.IndexByte(kv, '=')
		last[kv[:i]] = kv[i+1:] // exec.Cmd 对重复键取最后一个
	}
	if last["CANVAS_OFFICIAL_PLUGIN_DIR"] != "/opt/p" || last["CANVAS_PI_RUNTIME_DIR"] != "/opt/pi" {
		t.Fatalf("env = %v", last)
	}
	if want := "/opt/node" + string(os.PathListSeparator) + "/usr/bin" + string(os.PathListSeparator) + "/bin"; last["PATH"] != want {
		t.Fatalf("PATH = %q, want %q", last["PATH"], want)
	}
	if len(base) != 3 || base[2] != "CANVAS_OFFICIAL_PLUGIN_DIR=/stale" {
		t.Fatal("base env mutated")
	}
}
