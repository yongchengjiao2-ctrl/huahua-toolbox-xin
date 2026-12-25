package main

// 花花画布：sidecar 运行约定 → 上游读取方式的兼容层（只补默认值，不覆盖调用方已正确设置的值）。
//
// core-engine 的 yingce_canvas_sidecar.go 拉起本程序时传入的 CANVAS_* 变量名与上游一致，
// 但有三处目录约定和上游不同，这里在 main 之前补齐：
//  1. CANVAS_OFFICIAL_PLUGIN_DIR：sidecar 指向 plugins/yingce-core（旧版的"目录 + manifest.json"格式），
//     上游只认目录里的 *.yingce-plugin 包。若指定目录里没有任何 *.yingce-plugin，或者指向的是引擎自己的
//     <数据目录>/plugin-packages（sidecar 找不到 yingce-core 时的兜底值），
//     就改用能找到的上游插件目录（plugins/huahua-canvas-packages 或程序旁的 plugin-packages）。
//  2. CANVAS_PI_RUNTIME_DIR：上游默认只找 /app/backend/agent-runtime/pi（Docker 镜像路径）。
//     未设置时依次尝试程序旁的 agent-runtime/pi、源码树里的 services/yingce-engine/agent-runtime/pi。
//  3. Agent 运行时用 PATH 里的 `node` 启动。若 PATH 里没有 node，而程序旁带了 node/（安装包内置），
//     就把它加到 PATH 最前面。
//
// HUAHUA_YINGCE_SSO_SECRET 由花花对接补丁（HC-03）读取；HUAHUA_YINGCE_FAST_BOOT 上游没有对应开关，本程序忽略。

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func init() {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		exeDir = filepath.Dir(exe)
	}
	for _, note := range applyHuahuaEnvCompat(exeDir, os.Getenv, os.Setenv, exec.LookPath) {
		log.Printf("[huahua] %s", note)
	}
}

func applyHuahuaEnvCompat(exeDir string, getenv func(string) string, setenv func(string, string) error, lookPath func(string) (string, error)) []string {
	var notes []string

	// 1. 官方插件目录
	// 注意：<数据目录>/plugin-packages 是引擎自己的"已安装插件包"仓库（文件名是哈希），不是官方插件目录。
	// sidecar 找不到 plugins/yingce-core 时会把 CANVAS_OFFICIAL_PLUGIN_DIR 指到这里，必须改掉。
	configured := strings.TrimSpace(getenv("CANVAS_OFFICIAL_PLUGIN_DIR"))
	dataDir := strings.TrimSpace(getenv("CANVAS_BACKEND_DATA_DIR"))
	if dataDir == "" {
		dataDir = "data"
	}
	internalStore := absPath(filepath.Join(dataDir, "plugin-packages"))
	if configured == "" || absPath(configured) == internalStore || !hasPluginPackages(configured) {
		var candidates []string
		if configured != "" && absPath(configured) != internalStore {
			candidates = append(candidates, filepath.Join(configured, "..", "huahua-canvas-packages"))
		}
		if exeDir != "" {
			candidates = append(candidates,
				filepath.Join(exeDir, "plugin-packages"),
				filepath.Join(exeDir, "..", "..", "plugins", "huahua-canvas-packages"),
			)
		}
		for _, candidate := range candidates {
			if absPath(candidate) != internalStore && hasPluginPackages(candidate) {
				abs := absPath(candidate)
				if err := setenv("CANVAS_OFFICIAL_PLUGIN_DIR", abs); err == nil {
					if configured == "" {
						notes = append(notes, "CANVAS_OFFICIAL_PLUGIN_DIR 未设置，使用 "+abs)
					} else {
						notes = append(notes, "CANVAS_OFFICIAL_PLUGIN_DIR="+configured+" 不是官方插件目录，改用 "+abs)
					}
				}
				break
			}
		}
	}

	// 2. Agent 运行时目录
	if strings.TrimSpace(getenv("CANVAS_PI_RUNTIME_DIR")) == "" && exeDir != "" {
		for _, candidate := range []string{
			filepath.Join(exeDir, "agent-runtime", "pi"),
			filepath.Join(exeDir, "..", "..", "services", "yingce-engine", "agent-runtime", "pi"),
		} {
			if isFile(filepath.Join(candidate, "agent-runtime.mjs")) {
				abs := absPath(candidate)
				if err := setenv("CANVAS_PI_RUNTIME_DIR", abs); err == nil {
					notes = append(notes, "CANVAS_PI_RUNTIME_DIR 未设置，使用 "+abs)
				}
				break
			}
		}
	}

	// 3. 内置 Node
	if _, err := lookPath("node"); err != nil && exeDir != "" {
		nodeName := "node"
		if runtime.GOOS == "windows" {
			nodeName = "node.exe"
		}
		for _, dir := range []string{filepath.Join(exeDir, "node"), filepath.Join(exeDir, "node", "bin")} {
			if isFile(filepath.Join(dir, nodeName)) {
				abs := absPath(dir)
				path := getenv("PATH")
				if path != "" {
					path = abs + string(os.PathListSeparator) + path
				} else {
					path = abs
				}
				if err := setenv("PATH", path); err == nil {
					notes = append(notes, "PATH 中没有 node，使用内置 "+filepath.Join(abs, nodeName))
				}
				break
			}
		}
	}
	return notes
}

func hasPluginPackages(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".yingce-plugin") {
			return true
		}
	}
	return false
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func absPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}
