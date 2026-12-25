#!/usr/bin/env bash
# 花花画布前端 → 花花工具箱：构建后用产物替换工具箱里托管的两份静态包。
#
#   apps/workspace-ui/public/yingce-canvas/   workspace-ui 构建时整个 public/ 被带进产物（core-engine 在 /yingce-canvas/ 下托管）
#   apps/workspace-web/yingce-canvas/         已入库的工作台产物；packaging/build-installer.ps1 会把其中 assets/
#                                             “只补不覆盖”地并进安装包的 ui/yingce-canvas/assets
#
# 两份都换成同一次构建的完整产物，旧的来源不明的编译产物整目录删除，避免新旧 chunk 混在一起。
#
# 用法：apps/huahua-canvas-ui/scripts/publish-to-toolbox.sh [--skip-build] [--skip-typecheck]
#   --skip-build      直接使用现有 dist/（例如刚构建过）
#   --skip-typecheck  构建前不跑 tsc --noEmit
set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO_ROOT="$(cd "$APP_DIR/../.." && pwd)"
DIST="$APP_DIR/dist"
TARGETS=("$REPO_ROOT/apps/workspace-ui/public/yingce-canvas" "$REPO_ROOT/apps/workspace-web/yingce-canvas")

skip_build=0
skip_typecheck=0
for arg in "$@"; do
    case "$arg" in
        --skip-build) skip_build=1 ;;
        --skip-typecheck) skip_typecheck=1 ;;
        -h | --help)
            sed -n '2,14p' "$0"
            exit 0
            ;;
        *)
            echo "未知参数：$arg" >&2
            exit 2
            ;;
    esac
done

cd "$APP_DIR"

# 上游的灵感内容插件把下载缓存写到 apps/.local/cache（上游仓库根的 .local）。本脚本跑完后清掉自己新建的缓存目录。
cache_root="$REPO_ROOT/apps/.local"
cache_preexisting=0
[[ -e "$cache_root" ]] && cache_preexisting=1

if [[ $skip_build -eq 0 ]]; then
    if [[ ! -d node_modules ]]; then
        if command -v bun >/dev/null 2>&1; then
            bun install --frozen-lockfile
        else
            npm install --no-audit --no-fund
        fi
    fi
    if [[ $skip_typecheck -eq 0 ]]; then
        npx tsc --noEmit
    fi
    rm -rf "$DIST"
    npx vite build
fi

# 产物自检：必须是 /yingce-canvas/ 子路径构建，并带上许可证原文。
[[ -f "$DIST/index.html" ]] || { echo "缺少 $DIST/index.html，请先构建" >&2; exit 1; }
grep -q 'src="/yingce-canvas/assets/' "$DIST/index.html" || { echo "dist/index.html 不是 /yingce-canvas/ 子路径构建" >&2; exit 1; }
grep -q '<title>花花画布</title>' "$DIST/index.html" || { echo "dist/index.html 标题不是「花花画布」" >&2; exit 1; }
for file in LICENSE NOTICE favicon.ico brand/huahua-logo-128.png; do
    [[ -f "$DIST/$file" ]] || { echo "产物缺少 $file" >&2; exit 1; }
done
cmp -s "$DIST/LICENSE" "$REPO_ROOT/third_party/open-ai-canvas/LICENSE" || { echo "产物 LICENSE 与 third_party 原文不一致" >&2; exit 1; }
cmp -s "$DIST/NOTICE" "$REPO_ROOT/third_party/open-ai-canvas/NOTICE" || { echo "产物 NOTICE 与 third_party 原文不一致" >&2; exit 1; }

for target in "${TARGETS[@]}"; do
    rm -rf "$target"
    mkdir -p "$(dirname "$target")"
    cp -a "$DIST" "$target"
    echo "已发布：${target#"$REPO_ROOT/"}（$(find "$target" -type f | wc -l) 个文件，$(du -sh "$target" | cut -f1)）"
done

if [[ $cache_preexisting -eq 0 && -d "$cache_root" ]]; then
    rm -rf "$cache_root"
fi
