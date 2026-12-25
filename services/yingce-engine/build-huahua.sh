#!/usr/bin/env bash
# 花花画布：纯 Go（CGO_ENABLED=0）交叉编译 yingce-engine，输出到仓库根目录的 tools/yingce-engine/。
#   tools/yingce-engine/yingce-engine      linux/amd64
#   tools/yingce-engine/yingce-engine.exe  windows/amd64
# 产物不入库（见根目录 .gitignore）。
# 用法：services/yingce-engine/build-huahua.sh [linux|windows|all]   默认 all
# 可选环境变量：OUT_DIR（输出目录）、BUILD_VERSION（默认取 third_party/open-ai-canvas/VERSION）
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
out="${OUT_DIR:-$repo/tools/yingce-engine}"
target="${1:-all}"

version="${BUILD_VERSION:-}"
if [[ -z "$version" && -f "$repo/third_party/open-ai-canvas/VERSION" ]]; then
  version="$(tr -d '\r\n' < "$repo/third_party/open-ai-canvas/VERSION")-huahua"
fi
version="${version:-dev}"
commit="$(git -C "$repo" rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
ldflags="-s -w -X yingce/backend/internal/buildinfo.Version=${version} -X yingce/backend/internal/buildinfo.Commit=${commit} -X yingce/backend/internal/buildinfo.BuildTime=${build_time}"

mkdir -p "$out"
build() {
  local goos="$1" name="$2"
  echo ">> GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 -> $out/$name"
  (cd "$here" && CGO_ENABLED=0 GOOS="$goos" GOARCH=amd64 \
    go build -trimpath -ldflags="$ldflags" -o "$out/$name" ./cmd/server)
}

case "$target" in
  linux)   build linux yingce-engine ;;
  windows) build windows yingce-engine.exe ;;
  all)     build linux yingce-engine; build windows yingce-engine.exe ;;
  *) echo "未知目标：$target（可选 linux|windows|all）" >&2; exit 2 ;;
esac
echo "完成：version=$version commit=$commit"
