package main

// 花花画布引擎（yingce-engine）运行目录约定（HC-05）。
//
// 安装包布局（packaging/build-installer.ps1 生成）：
//
//	tools/yingce-engine/
//	  yingce-engine.exe
//	  plugin-packages/*.yingce-plugin   ← 官方模型插件（= 仓库 plugins/huahua-canvas-packages/*.yingce-plugin）
//	  agent-runtime/pi/                 ← agent-runtime.mjs + package.json + node_modules
//	  node/node.exe                     ← 内置 Node（≥ 22.19），画布 Agent 运行时用
//
// 源码树布局（开发时）：tools/yingce-engine/yingce-engine，插件在 plugins/huahua-canvas-packages，
// Agent 运行时在 services/yingce-engine/agent-runtime/pi，Node 用 PATH 里的。
//
// 引擎侧（services/yingce-engine/cmd/server/huahua_env.go）对这三项也有兜底；这里显式传入，
// 两边按同一份约定找，谁先找到都一样。

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// yingceEngineLayout 是 sidecar 传给引擎的目录。空字符串表示没找到，不传该变量（交给引擎自己的兜底）。
type yingceEngineLayout struct {
	OfficialPluginDir string // CANVAS_OFFICIAL_PLUGIN_DIR
	PiRuntimeDir      string // CANVAS_PI_RUNTIME_DIR
	NodeDir           string // 加到 PATH 最前面
}

func resolveYingceEngineLayout(binPath string) yingceEngineLayout {
	binDir := ""
	if strings.TrimSpace(binPath) != "" {
		binDir = filepath.Dir(binPath)
	}
	var layout yingceEngineLayout

	var pluginCands []string
	if binDir != "" {
		pluginCands = append(pluginCands,
			filepath.Join(binDir, "plugin-packages"),
			filepath.Join(binDir, "..", "..", "plugins", "huahua-canvas-packages"),
		)
	}
	pluginCands = append(pluginCands,
		filepath.Join(".", "plugins", "huahua-canvas-packages"),
		filepath.Join("..", "..", "plugins", "huahua-canvas-packages"),
		filepath.Join("..", "..", "..", "..", "plugins", "huahua-canvas-packages"),
	)
	for _, c := range pluginCands {
		if dirHasYingcePluginPackages(c) {
			layout.OfficialPluginDir = yingceAbsOr(c)
			break
		}
	}

	var piCands []string
	if binDir != "" {
		piCands = append(piCands,
			filepath.Join(binDir, "agent-runtime", "pi"),
			filepath.Join(binDir, "..", "..", "services", "yingce-engine", "agent-runtime", "pi"),
		)
	}
	for _, c := range piCands {
		if yingceFileExists(filepath.Join(c, "agent-runtime.mjs")) {
			layout.PiRuntimeDir = yingceAbsOr(c)
			break
		}
	}

	if binDir != "" {
		nodeName := "node"
		if runtime.GOOS == "windows" {
			nodeName = "node.exe"
		}
		for _, c := range []string{filepath.Join(binDir, "node"), filepath.Join(binDir, "node", "bin")} {
			if yingceFileExists(filepath.Join(c, nodeName)) {
				layout.NodeDir = yingceAbsOr(c)
				break
			}
		}
	}
	return layout
}

// yingceEngineEnv 在继承的环境变量上追加 sidecar 约定的变量。
// exec.Cmd 遇到重复的键以最后一个为准，所以追加即覆盖。
func yingceEngineEnv(base []string, layout yingceEngineLayout) []string {
	env := append([]string(nil), base...)
	if layout.OfficialPluginDir != "" {
		env = append(env, "CANVAS_OFFICIAL_PLUGIN_DIR="+layout.OfficialPluginDir)
	}
	if layout.PiRuntimeDir != "" {
		env = append(env, "CANVAS_PI_RUNTIME_DIR="+layout.PiRuntimeDir)
	}
	if layout.NodeDir != "" {
		pathKey, pathVal := "PATH", ""
		for _, kv := range base {
			if i := strings.IndexByte(kv, '='); i > 0 && strings.EqualFold(kv[:i], "PATH") {
				pathKey, pathVal = kv[:i], kv[i+1:]
			}
		}
		newPath := layout.NodeDir
		if pathVal != "" {
			newPath += string(os.PathListSeparator) + pathVal
		}
		env = append(env, pathKey+"="+newPath)
	}
	return env
}

func dirHasYingcePluginPackages(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".yingce-plugin") {
			return true
		}
	}
	return false
}

func yingceFileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func yingceAbsOr(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
