#!/usr/bin/env bash
# 花花画布：把画布引擎及其运行时放进安装包暂存目录（HC-05）。
# Windows 版安装包由 build-installer.ps1 调用同名的 stage-huahua-canvas.ps1；
# 在 Linux 上交叉打 Windows 安装包（build-installer-linux.sh）时调用本脚本。两份脚本产出相同的布局：
#
#   <app>/tools/yingce-engine/
#     yingce-engine.exe                 services/yingce-engine 现编（纯 Go，CGO_ENABLED=0）
#     plugin-packages/*.yingce-plugin   plugins/huahua-canvas-packages 里的官方模型插件包（不含上游支付插件）
#     agent-runtime/pi/                 agent-runtime.mjs + package.json + package-lock.json + node_modules（npm ci）
#     node/node.exe (+ LICENSE)         内置 Node，画布 Agent 运行时用（要求 ≥ 22.19）
#   <app>/third_party/open-ai-canvas/   LICENSE、NOTICE、VERSION、UPSTREAM_COMMIT（许可证要求原样随安装包分发）
#
# 用法：packaging/stage-huahua-canvas.sh <暂存的安装目录>
# 环境变量：
#   HUAHUA_NODE_WIN_EXE   已有的 Windows node.exe（不设则从 nodejs.org 下载 HUAHUA_NODE_VERSION 并按官方 SHASUMS256 校验）
#   HUAHUA_NODE_VERSION   默认 22.24.0
#   HUAHUA_ENGINE_EXE     已编好的 yingce-engine.exe（不设则现编）
set -euo pipefail

app="${1:?用法：stage-huahua-canvas.sh <暂存的安装目录>}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
eng="$app/tools/yingce-engine"
node_version="${HUAHUA_NODE_VERSION:-22.24.0}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

rm -rf "$eng"
mkdir -p "$eng/plugin-packages" "$eng/agent-runtime/pi" "$eng/node"

echo ">> [花花画布] 引擎 yingce-engine.exe"
if [[ -n "${HUAHUA_ENGINE_EXE:-}" ]]; then
  cp -f "$HUAHUA_ENGINE_EXE" "$eng/yingce-engine.exe"
else
  OUT_DIR="$eng" "$root/services/yingce-engine/build-huahua.sh" windows
fi
head -c 2 "$eng/yingce-engine.exe" | grep -q "MZ" || { echo "yingce-engine.exe 不是 Windows 可执行文件" >&2; exit 1; }

echo ">> [花花画布] 官方插件包"
# 模型协议插件全部带上（127 个合计 1.3 MB，站长可能随时接入）。上游支付插件不带（HC-19）：每个包含 6 个平台的
# 可执行文件，共 85 MB，而花花的充值统一走工具箱账本，画布里的支付接口已关闭。
find "$root/plugins/huahua-canvas-packages" -maxdepth 1 -name '*.yingce-plugin' ! -name 'official-payment-*' -exec cp -f {} "$eng/plugin-packages/" \;
plugin_count=$(find "$eng/plugin-packages" -maxdepth 1 -name '*.yingce-plugin' | wc -l)
(( plugin_count >= 100 )) || { echo "官方插件包只有 $plugin_count 个（应 ≥ 100）" >&2; exit 1; }

echo ">> [花花画布] Agent 运行时（npm ci）"
src_pi="$root/services/yingce-engine/agent-runtime/pi"
cp -f "$src_pi/agent-runtime.mjs" "$src_pi/package.json" "$src_pi/package-lock.json" "$eng/agent-runtime/pi/"
(cd "$eng/agent-runtime/pi" && npm ci --omit=dev --no-audit --no-fund --ignore-scripts --no-bin-links)
# 源码映射和类型声明运行时不会读，去掉（HC-19）
find "$eng/agent-runtime/pi/node_modules" -type f \( -name '*.map' -o -name '*.d.ts' -o -name '*.d.mts' -o -name '*.d.cts' \) -delete
test -d "$eng/agent-runtime/pi/node_modules/@earendil-works/pi-coding-agent" || { echo "Agent 运行时依赖不完整" >&2; exit 1; }

echo ">> [花花画布] 内置 Node（Windows x64）"
if [[ -n "${HUAHUA_NODE_WIN_EXE:-}" ]]; then
  cp -f "$HUAHUA_NODE_WIN_EXE" "$eng/node/node.exe"
else
  base="https://nodejs.org/dist/v$node_version"
  zip="node-v$node_version-win-x64.zip"
  curl -fsSL --retry 3 -o "$work/$zip" "$base/$zip"
  curl -fsSL --retry 3 -o "$work/SHASUMS256.txt" "$base/SHASUMS256.txt"
  (cd "$work" && grep " $zip\$" SHASUMS256.txt | sha256sum -c -)
  unzip -q -o "$work/$zip" "node-v$node_version-win-x64/node.exe" "node-v$node_version-win-x64/LICENSE" -d "$work"
  cp -f "$work/node-v$node_version-win-x64/node.exe" "$work/node-v$node_version-win-x64/LICENSE" "$eng/node/"
fi
head -c 2 "$eng/node/node.exe" | grep -q "MZ" || { echo "node.exe 不是 Windows 可执行文件" >&2; exit 1; }

echo ">> [花花画布] 开源许可"
mkdir -p "$app/third_party/open-ai-canvas"
for f in LICENSE NOTICE VERSION UPSTREAM_COMMIT; do
  cp -f "$root/third_party/open-ai-canvas/$f" "$app/third_party/open-ai-canvas/$f"
  cmp -s "$root/third_party/open-ai-canvas/$f" "$app/third_party/open-ai-canvas/$f"
done

echo "完成：$eng（插件包 $plugin_count 个，$(du -sh "$eng" | cut -f1)）"
