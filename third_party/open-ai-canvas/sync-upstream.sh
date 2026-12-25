#!/usr/bin/env bash
# 把 claude/upstream-open-ai-canvas 上两个快照之间的上游变化，按 MAPPING.md 的映射应用到本仓库。
# 用法：third_party/open-ai-canvas/sync-upstream.sh <旧上游快照> <新上游快照> [--check]
#   <旧/新上游快照>：claude/upstream-open-ai-canvas 分支上的提交（或上游原始提交号，只要本仓库已 fetch 到）
#   --check：只打印将要应用的变化统计，不改动工作区
# 原理：git diff 旧:上游目录 新:上游目录 | git apply -3 --directory=本仓库目录
#   - 只搬“上游变化的部分”，本仓库在新目录里做过的本地修改会保留；冲突时 -3 会留下冲突标记。
set -euo pipefail
OLD=${1:?缺少旧上游快照}; NEW=${2:?缺少新上游快照}; MODE=${3:-}
cd "$(git rev-parse --show-toplevel)"
MAP=(
  "backend:services/yingce-engine"
  "web:apps/huahua-canvas-ui"
  "yingce-agent:services/yingce-engine-agent"
  "plugin-packages:plugins/huahua-canvas-packages"
)
total=0
for m in "${MAP[@]}"; do
  src=${m%%:*}; dst=${m#*:}
  patch=$(git diff --binary --full-index "$OLD" "$NEW" -- "$src/")
  n=$(git diff --name-only "$OLD" "$NEW" -- "$src/" | wc -l)
  echo "[$src -> $dst] 变化文件数：$n"
  total=$((total + n))
  [ -z "$patch" ] && continue
  if [ "$MODE" = "--check" ]; then
    git diff --stat "$OLD" "$NEW" -- "$src/"
  else
    printf '%s\n' "$patch" | git apply -3 -p2 --directory="$dst"
  fi
done
for f in LICENSE NOTICE VERSION; do
  if ! git diff --quiet "$OLD" "$NEW" -- "$f"; then
    echo "[$f] 有变化"; total=$((total + 1))
    [ "$MODE" = "--check" ] || git show "$NEW:$f" > "third_party/open-ai-canvas/$f"
  fi
done
echo "合计变化文件数：$total"
