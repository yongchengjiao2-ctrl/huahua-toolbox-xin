#!/usr/bin/env bash
# 花花画布：在纯 Go（CGO_ENABLED=0）下跑 yingce-engine 全部上游单测，最后打印失败清单。
#
# 用法：
#   ./test-huahua.sh                 # 跑全部包
#   ./test-huahua.sh ./internal/app  # 只跑指定包（参数原样交给 go test）
#
# 可选环境变量（未设置时按"花花画布布局 → 上游布局"自动探测，见 internal/testpaths）：
#   YINGCE_TEST_PLUGIN_DIR     官方插件包目录（上游 plugin-packages）
#   YINGCE_TEST_AGENT_DIR      Agent 服务目录（上游 yingce-agent）
#   YINGCE_TEST_UPSTREAM_ROOT  上游根目录文件（scripts/、docker-compose.deploy.yml）
#   YINGCE_TEST_ONLINE=1       连同依赖外网 DNS 的用例一起跑（默认跳过）
#   HUAHUA_TEST_GOTOOLCHAIN    跑测试用的 Go 工具链，默认 go1.25.0（与 go.mod、上游 Dockerfile 的 golang:1.25 一致；
#                              go1.27 的 encoding/json 错误字段带数组下标，会让 1 个上游断言失败）。
#                              设为 local 用本机 go；指定版本下载失败时自动退回本机 go。
#   HUAHUA_TEST_SKIP_NPM=1     不自动安装 agent-runtime/pi 的 node_modules（缺了它 Agent 端到端用例会失败）
#   GO_TEST_FLAGS              追加给 go test 的参数，默认 "-count=1 -timeout 60m"（internal/app 单包约 10 分钟，超过 go test 默认超时）
#
# 退出码：全部通过为 0，否则为 1。
set -u -o pipefail

cd "$(dirname "$0")"

packages=("$@")
if [ ${#packages[@]} -eq 0 ]; then
	packages=(./...)
fi

# Go 工具链
toolchain="${HUAHUA_TEST_GOTOOLCHAIN:-go1.25.0}"
if [ "$toolchain" != "local" ]; then
	if GOTOOLCHAIN="$toolchain" go version >/dev/null 2>&1; then
		export GOTOOLCHAIN="$toolchain"
	else
		echo "!! 无法使用 Go 工具链 $toolchain（未下载且无法下载），改用本机：$(go version)" >&2
	fi
fi
echo "== $(go version)"

# Agent 运行时依赖：上游 Agent 端到端用例会真实启动 node agent-runtime/pi/agent-runtime.mjs
if [ "${HUAHUA_TEST_SKIP_NPM:-}" != "1" ] && [ ! -d agent-runtime/pi/node_modules ]; then
	if command -v npm >/dev/null 2>&1; then
		echo "== npm ci（agent-runtime/pi）"
		(cd agent-runtime/pi && npm ci --no-audit --no-fund --loglevel=error) || echo "!! npm ci 失败，Agent 端到端用例会失败" >&2
	else
		echo "!! 未安装 npm，Agent 端到端用例会失败" >&2
	fi
fi

log_dir="${TMPDIR:-/tmp}"
log="$(mktemp "$log_dir/yingce-engine-test.XXXXXX")"

echo "== CGO_ENABLED=0 go test ${GO_TEST_FLAGS:--count=1 -timeout 60m} ${packages[*]}"
echo "== 完整日志：$log"
# shellcheck disable=SC2086
CGO_ENABLED=0 go test ${GO_TEST_FLAGS:--count=1 -timeout 60m} "${packages[@]}" 2>&1 | tee "$log"
status=${PIPESTATUS[0]}

failed_tests="$(grep -E '^\s*--- FAIL: ' "$log" | sed -E 's/^\s*--- FAIL: ([^ ]+).*/\1/' | sort -u)"
failed_packages="$(grep -E '^FAIL\s+yingce/' "$log" | awk '{print $2}' | sort -u)"
build_failed="$(grep -E '\[build failed\]|\[setup failed\]' "$log" | sort -u)"

echo
echo "================ 花花画布单测汇总 ================"
if [ -n "$failed_tests" ]; then
	echo "失败用例（$(echo "$failed_tests" | wc -l)）："
	echo "$failed_tests" | sed 's/^/  /'
else
	echo "失败用例：0"
fi
if [ -n "$failed_packages" ]; then
	echo "失败包（$(echo "$failed_packages" | wc -l)）："
	echo "$failed_packages" | sed 's/^/  /'
fi
if [ -n "$build_failed" ]; then
	echo "编译失败："
	echo "$build_failed" | sed 's/^/  /'
fi
if [ "${YINGCE_TEST_ONLINE:-}" != "1" ]; then
	echo "默认跳过的外网依赖用例（设置 YINGCE_TEST_ONLINE=1 运行）："
	grep -rn -B1 'testpaths.RequireOnline(' --include='*_test.go' . | grep -oE 'func Test[A-Za-z0-9_]+' | sed 's/^func /  /'
fi

if [ "$status" -ne 0 ] || [ -n "$failed_tests" ] || [ -n "$failed_packages" ]; then
	echo "结果：失败"
	exit 1
fi
echo "结果：全部通过"
