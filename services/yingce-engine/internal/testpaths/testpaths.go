// Package testpaths 只给单元测试用：在花花画布的目录布局和影策上游原布局下，
// 都能找到测试依赖的上游目录（官方插件包、Agent 服务、上游根目录文件）。
//
// 目录对照：
//
//	上游布局                        花花画布布局
//	backend/                        services/yingce-engine/
//	plugin-packages/                plugins/huahua-canvas-packages/
//	yingce-agent/                   services/yingce-engine-agent/
//	scripts/、docker-compose.*.yml  services/yingce-engine/testdata/upstream-root/（只放测试用到的几个文件）
//
// 每个目录都可以用环境变量直接指定；未设置时按"新布局 → 旧布局"顺序探测。
// 业务代码不得引用本包。
package testpaths

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	// EnvPluginDir 指定官方插件包目录（上游的 plugin-packages）。
	EnvPluginDir = "YINGCE_TEST_PLUGIN_DIR"
	// EnvAgentDir 指定 Agent 服务目录（上游的 yingce-agent）。
	EnvAgentDir = "YINGCE_TEST_AGENT_DIR"
	// EnvUpstreamRoot 指定放上游根目录文件（scripts/、docker-compose.deploy.yml）的目录。
	EnvUpstreamRoot = "YINGCE_TEST_UPSTREAM_ROOT"

	// officialPluginDirEnv 是业务代码读取官方插件目录的变量；业务代码在上游布局下
	// 会从工作目录往上找 plugin-packages，新布局下找不到，所以测试进程里替它设好。
	officialPluginDirEnv = "CANVAS_OFFICIAL_PLUGIN_DIR"
)

var (
	rootOnce sync.Once
	rootDir  string
)

// ModuleRoot 返回 yingce/backend 模块根目录（go.mod 所在目录）的绝对路径；找不到时返回空串。
func ModuleRoot() string {
	rootOnce.Do(func() {
		current, err := os.Getwd()
		if err != nil {
			return
		}
		for {
			if data, err := os.ReadFile(filepath.Join(current, "go.mod")); err == nil && isBackendModule(data) {
				rootDir = current
				return
			}
			parent := filepath.Dir(current)
			if parent == current {
				return
			}
			current = parent
		}
	})
	return rootDir
}

func isBackendModule(goMod []byte) bool {
	for _, line := range strings.Split(string(goMod), "\n") {
		if strings.TrimSpace(line) == "module yingce/backend" {
			return true
		}
	}
	return false
}

// resolve 依次返回：环境变量 → 各候选（相对模块根目录）中第一个存在的；
// 都不存在时返回第一个候选（让测试报出清楚的"文件不存在"）。
func resolve(envName string, wantDir bool, candidates ...string) string {
	if configured := os.Getenv(envName); configured != "" {
		if abs, err := filepath.Abs(configured); err == nil {
			return abs
		}
		return configured
	}
	root := ModuleRoot()
	if root == "" {
		root = "."
	}
	paths := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		paths = append(paths, filepath.Join(root, filepath.FromSlash(candidate)))
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.IsDir() == wantDir {
			return path
		}
	}
	return paths[0]
}

// PluginDir 返回官方插件包目录（上游 plugin-packages）。
func PluginDir() string {
	return resolve(EnvPluginDir, true,
		"../../plugins/huahua-canvas-packages", // 花花画布布局
		"../plugin-packages",                   // 上游布局
	)
}

// Plugin 返回官方插件包目录下的路径。
func Plugin(elem ...string) string {
	return filepath.Join(append([]string{PluginDir()}, elem...)...)
}

// AgentDir 返回 Agent 服务目录（上游 yingce-agent）。
func AgentDir() string {
	return resolve(EnvAgentDir, true,
		"../yingce-engine-agent", // 花花画布布局
		"../yingce-agent",        // 上游布局
	)
}

// UpstreamRoot 返回放上游根目录文件的目录。花花画布布局下是测试数据副本，上游布局下是仓库根。
func UpstreamRoot() string {
	return resolve(EnvUpstreamRoot, true,
		"testdata/upstream-root", // 花花画布布局
		"..",                     // 上游布局
	)
}

// UpstreamFile 返回上游根目录下的文件路径，如 UpstreamFile("scripts", "provider-catalog", "catalog.json")。
// 文件只在其中一个候选目录里时也能找到。
func UpstreamFile(elem ...string) string {
	rel := filepath.Join(elem...)
	if os.Getenv(EnvUpstreamRoot) != "" {
		return filepath.Join(UpstreamRoot(), rel)
	}
	return resolve(EnvUpstreamRoot, false,
		filepath.ToSlash(filepath.Join("testdata/upstream-root", rel)),
		filepath.ToSlash(filepath.Join("..", rel)),
	)
}

// SetupOfficialPluginEnv 在测试进程里设置 CANVAS_OFFICIAL_PLUGIN_DIR（已设置时不动），
// 让业务代码在新布局下也能找到官方插件目录，效果等同于上游布局下的向上查找。
// 在各包的 TestMain 里调用。
func SetupOfficialPluginEnv() {
	if os.Getenv(officialPluginDirEnv) != "" {
		return
	}
	dir := PluginDir()
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		_ = os.Setenv(officialPluginDirEnv, dir)
	}
}

// EnvOnline 设为 1 时运行依赖外网 DNS 的用例；默认跳过。
const EnvOnline = "YINGCE_TEST_ONLINE"

// RequireOnline 用于依赖外网 DNS 的上游用例（业务代码会真实解析渠道域名）：
// 默认跳过，设置 YINGCE_TEST_ONLINE=1 才运行。只加跳过，不改用例断言。
func RequireOnline(t testing.TB, hosts ...string) {
	t.Helper()
	if os.Getenv(EnvOnline) != "1" {
		t.Skipf("依赖外网 DNS（%s），默认跳过；设置 %s=1 运行", strings.Join(hosts, "、"), EnvOnline)
	}
}
