#!/usr/bin/env bash
# 把上游两个提交之间的变化，按 MAPPING.md 的映射搬到本仓库。完整步骤见 docs/huahua-canvas/上游同步手册.md。
#
# 用法：third_party/open-ai-canvas/sync-upstream.sh <旧上游> <新上游> <模式>
#   <旧上游>/<新上游>：claude/upstream-open-ai-canvas 上的快照提交，或上游原始提交号（本仓库已 fetch 到即可）
#   --check     只统计上游改了哪些文件，不看花花的改动
#   --dry-run   只读试合并：列出冲突文件、双方都改过的文件和几项常见隐患。不碰工作区、暂存区、分支，
#               也不往仓库里写对象（中间结果在临时目录，结束即删）。以当前 HEAD 为花花一方，需要 git 2.38+
#   --apply     真正改动工作区。只有用户本人同意同步之后才能用；要求工作区干净、不在受保护分支上
# 必须写明模式。脚本不会提交、推送，也不会改动任何分支。
#
# 退出码：0 正常且没有冲突；1 有冲突（--apply 时已在文件里留下冲突标记）；2 用法或环境不对；3 有补丁没能应用
set -euo pipefail
shopt -s inherit_errexit   # $(...) 里的命令失败也要停下，不能带着算错的结果继续

die() { echo "$1" >&2; exit "${2:-2}"; }
[ $# -eq 3 ] || { sed -n '4,13p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2; }
MODE=$3
case "$MODE" in --check | --dry-run | --apply) ;; *) die "未知模式：$MODE（可选 --check、--dry-run、--apply）" ;; esac
cd "$(git rev-parse --show-toplevel)"
OLD=$(git rev-parse --verify --quiet "$1^{commit}") || die "本仓库里没有提交 $1，请先 git fetch"
NEW=$(git rev-parse --verify --quiet "$2^{commit}") || die "本仓库里没有提交 $2，请先 git fetch"

MAP=(
  "backend:services/yingce-engine"
  "web:apps/huahua-canvas-ui"
  "yingce-agent:services/yingce-engine-agent"
  "plugin-packages:plugins/huahua-canvas-packages"
)
ROOT_FILES=(LICENSE NOTICE VERSION)
ROOT_DST=third_party/open-ai-canvas
gitq() { git -c core.quotepath=off "$@"; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

count_changes() {
  local total=0 m src dst n f
  for m in "${MAP[@]}"; do
    src=${m%%:*}; dst=${m#*:}
    n=$(gitq diff --name-only "$OLD" "$NEW" -- "$src/" | wc -l)
    echo "[$src -> $dst] 变化文件数：$n"
    total=$((total + n))
    [ "$MODE" != "--check" ] || gitq diff --stat "$OLD" "$NEW" -- "$src/"
  done
  for f in "${ROOT_FILES[@]}"; do
    git diff --quiet "$OLD" "$NEW" -- "$f" || { echo "[$f] 有变化"; total=$((total + 1)); }
  done
  echo "合计变化文件数：$total"
}

# 用 HEAD 的树，把映射目录换成某个上游提交的内容，得到“如果这些目录全是上游原样”的提交。
mapped_commit() {
  local up=$1 m f tree
  export GIT_INDEX_FILE="$tmp/index"
  rm -f "$GIT_INDEX_FILE"
  git read-tree HEAD
  for m in "${MAP[@]}"; do
    git ls-files -z -- "${m#*:}" | git update-index -z --force-remove --stdin   # 稀疏检出时 git rm 会漏删
    git read-tree --prefix="${m#*:}/" "$up:${m%%:*}"
  done
  for f in "${ROOT_FILES[@]}"; do
    git update-index --add --cacheinfo "100644,$(git rev-parse "$up:$f"),$ROOT_DST/$f"
  done
  tree=$(git write-tree)
  unset GIT_INDEX_FILE
  shift
  git commit-tree "$tree" -m dry-run "$@"
}

schema_version() { git grep -hoE 'CurrentSchemaVersion int64 = [0-9]+' "$1" -- backend/internal/database 2>/dev/null | grep -oE '[0-9]+$' || echo '未找到'; }

dry_run() {
  local base ours theirs rc=0 conflicts n
  # 新对象全部写进临时目录，不进仓库
  GIT_ALTERNATE_OBJECT_DIRECTORIES="$(cd "$(git rev-parse --git-path objects)" && pwd)${GIT_ALTERNATE_OBJECT_DIRECTORIES:+:$GIT_ALTERNATE_OBJECT_DIRECTORIES}"
  export GIT_ALTERNATE_OBJECT_DIRECTORIES
  mkdir "$tmp/objects"
  export GIT_OBJECT_DIRECTORY="$tmp/objects"
  export GIT_AUTHOR_NAME=dry-run GIT_AUTHOR_EMAIL=dry-run@localhost GIT_COMMITTER_NAME=dry-run GIT_COMMITTER_EMAIL=dry-run@localhost
  base=$(mapped_commit "$OLD")
  theirs=$(mapped_commit "$NEW" -p "$base")
  ours=$(git commit-tree 'HEAD^{tree}' -m dry-run -p "$base")

  gitq merge-tree --write-tree --name-only --no-messages "$ours" "$theirs" > "$tmp/merge" || rc=$?
  [ "$rc" -le 1 ] || die "git merge-tree 失败（退出码 $rc），请确认 git 版本不低于 2.38：$(git --version)" 3
  conflicts=$(tail -n +2 "$tmp/merge" | sed '/^$/d')
  gitq diff --no-renames --name-only "$base" "$ours" | LC_ALL=C sort > "$tmp/ours"
  gitq diff --no-renames --name-only "$base" "$theirs" | LC_ALL=C sort > "$tmp/theirs"
  LC_ALL=C comm -12 "$tmp/ours" "$tmp/theirs" > "$tmp/both"
  printf '%s\n' "$conflicts" | sed '/^$/d' | LC_ALL=C sort > "$tmp/conflicts"

  echo
  echo "== 冲突文件（$(wc -l < "$tmp/conflicts") 个，要手工解决）"
  cat "$tmp/conflicts"
  LC_ALL=C comm -23 "$tmp/both" "$tmp/conflicts" > "$tmp/auto"
  echo
  echo "== 双方都改过、git 能自动合并的文件（$(wc -l < "$tmp/auto") 个，仍要人工看一遍）"
  cat "$tmp/auto"
  echo
  echo "== 常见隐患"
  echo "数据库结构版本：$(schema_version "$OLD") -> $(schema_version "$NEW")"
  echo "依赖清单变化：$(gitq diff --name-only "$OLD" "$NEW" -- backend/go.mod web/package.json backend/agent-runtime/pi/package.json yingce-agent/package.json | paste -sd' ' -)"
  echo "测试用的上游副本变化（services/yingce-engine/testdata/upstream-root，要手工更新）：$(gitq diff --name-only "$OLD" "$NEW" -- docker-compose.deploy.yml scripts/provider-catalog/catalog.json | paste -sd' ' -)"
  # 花花部署在 /yingce-canvas/ 下，直接请求 /api/… 会 404
  n=$(gitq diff -U0 "$OLD" "$NEW" -- web/src | grep -E '^\+[^+]' | grep -cE "fetch\\([\"'\`]/api/" || true)
  echo "前端新增的写死 /api/ 请求：$n 处（花花部署在子路径下，不为 0 就要补前缀）"
  [ ! -s "$tmp/conflicts" ] || return 1
}

apply_changes() {
  local branch m src dst rc failed=() skip f
  branch=$(git symbolic-ref --quiet --short HEAD) || die "当前不在分支上，请先建同步分支"
  case "$branch" in main | claude/huahua-canvas | claude/upstream-open-ai-canvas) die "不能直接在 $branch 上同步，请先从 claude/huahua-canvas 建一条同步分支" ;; esac
  [ -z "$(git status --porcelain --untracked-files=no)" ] || die "工作区有没提交的改动，请先提交或清理"
  for m in "${MAP[@]}"; do
    src=${m%%:*}; dst=${m#*:}
    # 花花已经删掉、上游又改动的文件没法打补丁，会连累整个目录；单独列出来由人决定
    skip=()
    while IFS= read -r -d '' f; do
      git cat-file -e "HEAD:$dst/${f#"$src"/}" 2>/dev/null || { skip+=(":(exclude,literal)$f"); echo "$dst/${f#"$src"/}" >> "$tmp/deleted"; }
    done < <(git diff -z --no-renames --name-only --diff-filter=MD "$OLD" "$NEW" -- "$src/")
    git diff --binary --full-index "$OLD" "$NEW" -- "$src/" ${skip[@]+"${skip[@]}"} > "$tmp/patch"
    [ -s "$tmp/patch" ] || continue
    rc=0
    git apply -3 -p2 --directory="$dst" "$tmp/patch" > "$tmp/log" 2>&1 || rc=$?
    # 有冲突时 git apply -3 也返回非 0。不能就此停下，否则后面的目录全被漏掉；
    # 但非 0 又没留下冲突标记，说明整个目录的补丁都没应用上。
    if [ "$rc" -ne 0 ] && [ -z "$(git ls-files --unmerged -- "$dst")" ]; then
      failed+=("$src -> $dst"); cat "$tmp/log" >&2
    fi
  done
  for f in "${ROOT_FILES[@]}"; do
    git diff --quiet "$OLD" "$NEW" -- "$f" || git show "$NEW:$f" > "$ROOT_DST/$f"
  done
  echo
  if [ "${#failed[@]}" -gt 0 ]; then
    printf '补丁没能应用：%s\n' "${failed[@]}" >&2
    echo "请先还原工作区（见手册“回滚”一节），查明原因再重来。" >&2
    return 3
  fi
  if [ -s "$tmp/deleted" ]; then
    echo "== 花花已删除、上游又改动的文件（$(wc -l < "$tmp/deleted") 个，已跳过；一般保持删除，除非花花又需要它）"
    cat "$tmp/deleted"
    echo
  fi
  gitq diff --name-only --diff-filter=U > "$tmp/conflicts"
  if [ -s "$tmp/conflicts" ]; then
    echo "== 冲突文件（$(wc -l < "$tmp/conflicts") 个，已留下冲突标记）"
    cat "$tmp/conflicts"
    return 1
  fi
  echo "全部应用，没有冲突标记。"
}

count_changes
case "$MODE" in
  --dry-run) dry_run ;;
  --apply) apply_changes ;;
esac
