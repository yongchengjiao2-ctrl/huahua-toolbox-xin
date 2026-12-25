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
#   GO_TEST_FLAGS              追加给 go test 的参数，默认 "-count=1 -timeout 60m"（internal/app 单包约 10 分钟，超过 go test 默认超时）
#
# 退出码：全部通过为 0，否则为 1。
set -u -o pipefail

cd "$(dirname "$0")"

packages=("$@")
if [ ${#packages[@]} -eq 0 ]; then
	packages=(./...)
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
echo "按外网依赖默认跳过的用例：$(grep -c 'YINGCE_TEST_ONLINE' "$log" || true) 处（设置 YINGCE_TEST_ONLINE=1 可启用）"

if [ "$status" -ne 0 ] || [ -n "$failed_tests" ] || [ -n "$failed_packages" ]; then
	echo "结果：失败"
	exit 1
fi
echo "结果：全部通过"
