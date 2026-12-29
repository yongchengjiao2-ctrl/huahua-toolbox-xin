#!/usr/bin/env bash
# HC-25 性能对照环境：在临时目录里构建并启动花花画布和上游原版（85e2cb91）。
#   env.sh build [huahua|upstream|all]   生产构建
#   env.sh start [huahua|upstream|all]   启动（花花 :18790，上游 :18891）
#   env.sh stop  [huahua|upstream|all]   只停自己启动的进程（按 pid 文件）
# 环境变量：PERF_HOME（工作目录，默认 /tmp/huahua-canvas-perf）；上游源码只从 UPSTREAM_REF 导出，不改动该分支。
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
home="${PERF_HOME:-/tmp/huahua-canvas-perf}"
ref="${UPSTREAM_REF:-origin/claude/upstream-open-ai-canvas}"
action="${1:-}"; target="${2:-all}"
mkdir -p "$home/logs" "$home/pids"

build_huahua() {
  mkdir -p "$home/hc/web"
  OUT_DIR="$home/hc" "$repo/services/yingce-engine/build-huahua.sh" linux
  # 引擎必须在 tools/yingce-engine/ 下才找得到官方插件目录（该文件不入库）
  mkdir -p "$repo/tools/yingce-engine" && cp "$home/hc/yingce-engine" "$repo/tools/yingce-engine/yingce-engine"
  (cd "$repo/services/core-engine" && CGO_ENABLED=0 go build -o "$home/hc/core-engine" ./cmd/core-engine)
  (cd "$repo/apps/huahua-canvas-ui" && bun install --frozen-lockfile && npx vite build)
  for f in "$repo"/apps/workspace-web/*; do
    [ "$(basename "$f")" = yingce-canvas ] || ln -sfn "$f" "$home/hc/web/"
  done
  ln -sfn "$repo/apps/huahua-canvas-ui/dist" "$home/hc/web/yingce-canvas"
}

build_upstream() {
  mkdir -p "$home/up/bin"
  # 前端构建会读取仓库根目录的 README / VERSION / CHANGELOG
  git -C "$repo" archive "$ref" web backend plugin-packages yingce-agent VERSION CHANGELOG.md README.md LICENSE | tar x -C "$home/up"
  (cd "$home/up/backend" && CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o "$home/up/bin/server" ./cmd/server)
  (cd "$home/up/web" && bun install --frozen-lockfile && npx vite build)
}

run() { # 名字 日志 命令...
  local name="$1"; shift
  if [ -f "$home/pids/$name" ] && kill -0 "$(cat "$home/pids/$name")" 2>/dev/null; then echo "$name 已在运行"; return; fi
  nohup "$@" >"$home/logs/$name.log" 2>&1 </dev/null &
  echo $! >"$home/pids/$name"
}
wait_http() { for _ in $(seq 120); do curl -fsS -o /dev/null "$1" 2>/dev/null && return; sleep 0.5; done; echo "启动超时：$1" >&2; exit 1; }

start_huahua() {
  HUAHUA_YINGCE_ENGINE_BIN="$repo/tools/yingce-engine/yingce-engine" run core-engine "$home/hc/core-engine" --mode local \
    --addr 127.0.0.1:18790 --data-dir "$home/hc/data" --web-dir "$home/hc/web" --admin-dir "$repo/apps/webmaster-admin"
  wait_http http://127.0.0.1:18790/yingce-canvas/api/features
}
start_upstream() {
  go build -o "$home/up/bin/gateway" "$here/upstream-gateway.go"
  mkdir -p "$home/up/data"
  (cd "$home/up/backend" && GIN_MODE=release CANVAS_BACKEND_ADDR=127.0.0.1:18890 CANVAS_BACKEND_DATA_DIR="$home/up/data" \
    CANVAS_DATABASE_DRIVER=sqlite CANVAS_REGISTRATION_ENABLED=true CANVAS_AUTO_MIGRATE=true \
    CANVAS_CORS_ORIGINS=http://127.0.0.1:18891 CANVAS_OFFICIAL_PLUGIN_DIR="$home/up/plugin-packages" \
    run upstream-server "$home/up/bin/server")
  run upstream-gateway "$home/up/bin/gateway" -addr 127.0.0.1:18891 -backend http://127.0.0.1:18890 -root "$home/up/web/dist"
  wait_http http://127.0.0.1:18891/api/auth/settings
}
stop_one() { [ -f "$home/pids/$1" ] || return 0; kill "$(cat "$home/pids/$1")" 2>/dev/null || true; rm -f "$home/pids/$1"; }
stop_huahua() { stop_one core-engine; }
stop_upstream() { stop_one upstream-gateway; stop_one upstream-server; }

case "$action" in build|start|stop) ;; *) sed -n 2,7p "$0"; exit 2 ;; esac
case "$target" in
  huahua|upstream) "${action}_${target}" ;;
  all) "${action}_huahua"; "${action}_upstream" ;;
  *) echo "未知目标：$target" >&2; exit 2 ;;
esac
echo "$action $target 完成"
