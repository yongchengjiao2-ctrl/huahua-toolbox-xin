#!/usr/bin/env bash
# 花花画布 HC-05：关闭工具箱后不留 yingce-engine 进程（Linux 验证）。
# 依次用三种方式结束 core-engine：关 stdin（桌面壳退出时的 --watch-stdin 路径）、SIGTERM、SIGKILL，
# 每次都检查 yingce-engine 是否跟着退出。默认关掉引擎侧的父进程监视（HUAHUA_YINGCE_EXIT_WITH_PARENT=0），
# 只验证 core-engine 这一侧；传 ENGINE_WATCH=1 则两侧都开。
# 用法：scripts/huahua-canvas-proc-check.sh <core-engine 可执行文件> <yingce-engine 可执行文件>
set -uo pipefail
core_bin="${1:?core-engine}"; eng_bin="${2:?yingce-engine}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
port="${PORT:-18791}"; fail=0
extra=(HUAHUA_YINGCE_EXIT_WITH_PARENT=0); [[ "${ENGINE_WATCH:-0}" == 1 ]] && extra=()
for how in stdin term kill9; do
  d="$work/$how"; mkdir -p "$d"; mkfifo "$d/in"
  sleep 100000 > "$d/in" & hold=$!
  env HUAHUA_YINGCE_ENGINE_BIN="$eng_bin" "${extra[@]}" "$core_bin" --mode local --watch-stdin --addr "127.0.0.1:$port" \
    --data-dir "$d/data" --web-dir "$root/apps/workspace-web" < "$d/in" > "$d/core.log" 2>&1 & core=$!
  code=000; for _ in $(seq 1 60); do code=$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/yingce-canvas/api/health"); [[ $code == 200 ]] && break; sleep 1; done
  eng=$(pgrep -P "$core" -x yingce-engine || true)
  [[ -z "$eng" ]] && { echo "[$how] 引擎没有拉起（health=$code）"; fail=1; kill -9 "$core" "$hold" 2>/dev/null; continue; }
  case $how in stdin) kill "$hold";; term) kill -TERM "$core";; kill9) kill -9 "$core";; esac
  for _ in $(seq 1 10); do kill -0 "$eng" 2>/dev/null || break; sleep 0.5; done
  if kill -0 "$eng" 2>/dev/null; then echo "[$how] ❌ core-engine 结束后 yingce-engine (pid $eng) 还在"; fail=1; kill -9 "$eng"
  else echo "[$how] ✅ core-engine 结束后 yingce-engine (pid $eng) 已退出"; fi
  kill "$hold" 2>/dev/null; kill -9 "$core" 2>/dev/null; wait 2>/dev/null
done
exit $fail
