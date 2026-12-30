#!/usr/bin/env bash
set -euo pipefail

APP_VERSION="${1:-6.9.35}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

STAGE_ROOT="$ROOT/build/stage"
STAGE_APP="$STAGE_ROOT/app"
STAGE_X64="$STAGE_APP/x64"
DIST_DIR="$ROOT/build/dist"
CS_BUILD_TMP="$ROOT/build/cs-cross"

ICON_PATH="$ROOT/assets/huahua.ico"
BRAND_DIR="$ROOT/apps/workspace-ui/public/brand"
BRAND_ABOUT_PNG="$BRAND_DIR/huahua-about-512.png"
BRAND_LOGO_PNG="$BRAND_DIR/huahua-icon-128.png"
BRAND_WAVE_PNG="$BRAND_DIR/huahua-wave-256.png"
WV_VENDOR_DIR="$ROOT/vendor/webview2"
VLC_VENDOR_DIR="$ROOT/vendor/libvlc"

for req_asset in "$ICON_PATH" "$BRAND_ABOUT_PNG" "$BRAND_LOGO_PNG" "$BRAND_WAVE_PNG"; do
  if [[ ! -f "$req_asset" ]]; then
    echo "ERROR: Missing required brand asset: $req_asset" >&2
    exit 1
  fi
done

rm -rf "$STAGE_ROOT" "$CS_BUILD_TMP" "$DIST_DIR"
mkdir -p "$STAGE_APP" "$STAGE_X64" "$DIST_DIR" "$CS_BUILD_TMP"

echo "=== [1/5] Cross-compiling Go core-engine ($APP_VERSION) for Windows x64 + Linux amd64 ==="
(
  cd "$ROOT/services/core-engine"
  export CGO_ENABLED=0
  GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.buildVersion=$APP_VERSION" -o "$STAGE_APP/core-engine.exe" ./cmd/core-engine
  GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$APP_VERSION" -o "$STAGE_APP/cut-engine.exe" ./cmd/cut-engine
  cp -f "$STAGE_APP/core-engine.exe" "$DIST_DIR/core-engine-windows-amd64.exe"
  GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.buildVersion=$APP_VERSION" -o "$DIST_DIR/core-engine-linux-amd64" ./cmd/core-engine
)

echo "=== [2/5] Cross-compiling .NET Framework 4.8 Windows x64 executables ==="
# 2a. HuahuaToolbox.exe (Single unified desktop client; 花花画布 & 花花剪辑 open as independent child windows inside HuahuaToolbox.exe)
dotnet build "$ROOT/apps/desktop-shell/HuahuaToolboxV6.csproj" -c Release -p:TreatWarningsAsErrors=true --nologo
cp -f "$ROOT/apps/desktop-shell/bin/Release/net48/HuahuaToolbox.exe" "$STAGE_APP/HuahuaToolbox.exe"

# Standalone HuahuaCut and renderer
(cd "$ROOT/packages/huahua-ui" && npm ci --no-fund --no-audit)
(cd "$ROOT/apps/huahua-cut-ui" && npm ci --no-fund --no-audit && npm run build)
cp -a "$ROOT/apps/huahua-cut-ui/dist" "$STAGE_APP/cut-ui"
dotnet build "$ROOT/apps/huahua-cut/HuahuaCut.csproj" -c Release -p:Version="$APP_VERSION" -p:TreatWarningsAsErrors=true --nologo
cp -f "$ROOT/apps/huahua-cut/bin/Release/net48/HuahuaCut.exe" "$STAGE_APP/"
cp -f "$ROOT/apps/huahua-cut/bin/Release/net48/HuahuaCut.exe.config" "$STAGE_APP/"
# 2b. HuahuaFilm.exe
dotnet build "$ROOT/apps/huahua-film/HuahuaFilm.csproj" -c Release --nologo
cp -f "$ROOT/apps/huahua-film/bin/Release/net48/HuahuaFilm.exe" "$STAGE_APP/HuahuaFilm.exe"
cp -f "$ROOT/apps/huahua-film/bin/Release/net48/HuahuaFilm.exe.config" "$STAGE_APP/HuahuaFilm.exe.config"

# Helper function to compile standalone single-file C# 5.0 net48 executables via MSBuild
build_single_net48() {
  local name="$1"
  local src_file="$2"
  local out_exe="$3"
  local extra_items="${4:-}"
  local proj_dir="$CS_BUILD_TMP/$name"
  mkdir -p "$proj_dir"
  cp -f "$src_file" "$proj_dir/Program.cs"
  cat > "$proj_dir/$name.csproj" <<EOF
<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <OutputType>WinExe</OutputType>
    <TargetFramework>net48</TargetFramework>
    <UseWindowsForms>true</UseWindowsForms>
    <LangVersion>5</LangVersion>
    <TreatWarningsAsErrors>true</TreatWarningsAsErrors>
    <GenerateAssemblyInfo>false</GenerateAssemblyInfo>
    <PlatformTarget>x64</PlatformTarget>
    <AssemblyName>$name</AssemblyName>
    <ApplicationIcon>$ICON_PATH</ApplicationIcon>
  </PropertyGroup>
  <ItemGroup>
    $extra_items
  </ItemGroup>
</Project>
EOF
  dotnet build "$proj_dir/$name.csproj" -c Release --nologo
  cp -f "$proj_dir/bin/Release/net48/$name.exe" "$out_exe"
}

# 2c. HuahuaAdmin.exe + dist/HuahuaAdmin-x64.exe (Webmaster console, no user desktop shortcut)
build_single_net48 "HuahuaAdmin" \
  "$ROOT/packaging/installer-src/AdminConsoleProgram.cs" \
  "$STAGE_APP/HuahuaAdmin.exe" \
  '<Reference Include="System.Security" /><Reference Include="System.Web.Extensions" />'
cp -f "$STAGE_APP/HuahuaAdmin.exe" "$DIST_DIR/HuahuaAdmin-x64.exe"

# 2d. 花花画布.exe（HC-05）：独立启动器，等同 HuahuaToolbox.exe --canvas
build_single_net48 "HuahuaCanvasLauncher" \
  "$ROOT/packaging/installer-src/YingceLauncherProgram.cs" \
  "$STAGE_APP/花花画布.exe"

# Copy managed LibVLCSharp + WebView2 bindings and native WebView2Loader
for vlc_dll in LibVLCSharp.dll LibVLCSharp.WinForms.dll System.Memory.dll System.Buffers.dll System.Numerics.Vectors.dll System.Runtime.CompilerServices.Unsafe.dll; do
  cp -f "$VLC_VENDOR_DIR/$vlc_dll" "$STAGE_APP/$vlc_dll"
done
cp -f "$WV_VENDOR_DIR/Microsoft.Web.WebView2.Core.dll" "$STAGE_APP/Microsoft.Web.WebView2.Core.dll"
cp -f "$WV_VENDOR_DIR/Microsoft.Web.WebView2.WinForms.dll" "$STAGE_APP/Microsoft.Web.WebView2.WinForms.dll"
cp -f "$WV_VENDOR_DIR/WebView2Loader.dll" "$STAGE_APP/WebView2Loader.dll"
cp -f "$WV_VENDOR_DIR/WebView2Loader.dll" "$STAGE_X64/WebView2Loader.dll"

echo "=== [3/5] Cross-compiling Uninstall.exe (with embedded brand PNGs) ==="
build_single_net48 "Uninstall" \
  "$ROOT/packaging/installer-src/UninstallProgram.cs" \
  "$STAGE_APP/Uninstall.exe" \
  "<EmbeddedResource Include=\"$BRAND_LOGO_PNG\" LogicalName=\"HuahuaLogo.png\" /><EmbeddedResource Include=\"$BRAND_WAVE_PNG\" LogicalName=\"HuahuaWave.png\" />"

echo "=== [4/5] Staging UI, website, admin, plugins, tools & generating managed-files.sha256 ==="
if ! grep -Fq '/api/v1/updater/download/pause' "$ROOT/apps/workspace-web/app.js"; then
  mkdir -p "$STAGE_ROOT/workspace-ui"
  cp -a "$ROOT/apps/workspace-ui/"{src,public,package.json,package-lock.json,tsconfig.json,vite.config.ts,index.html} "$STAGE_ROOT/workspace-ui/"
  (cd "$STAGE_ROOT/workspace-ui" && npm ci --no-fund --no-audit && npm run build)
  cp -an "$ROOT/apps/workspace-web/yingce-canvas/assets/." "$STAGE_ROOT/workspace-web/yingce-canvas/assets/"
  cp -a "$STAGE_ROOT/workspace-web" "$STAGE_APP/ui"
else
  cp -a "$ROOT/apps/workspace-web" "$STAGE_APP/ui"
fi

rm -rf "$STAGE_APP/ui/m12_boot_cat.js" "$STAGE_APP/ui/m12_studio_ui.css" "$STAGE_APP/ui/splash-preview.html"

# 花花画布大资源（HC-19）：默认全部随安装包带上。设了 HUAHUA_CANVAS_RESOURCE_URL 才打精简包，
# 大文件改为首次使用时从该地址下载；地址上文件不齐时直接报错，不会打出缺文件的包。
if [[ -n "${HUAHUA_CANVAS_RESOURCE_URL:-}" ]]; then
  node "$ROOT/packaging/canvas-resources.mjs" slim "$STAGE_APP/ui/yingce-canvas" "$HUAHUA_CANVAS_RESOURCE_URL"
fi

cp -a "$ROOT/apps/website" "$STAGE_APP/website"
# 新版站长后台（UI-06）：构建到 apps/webmaster-admin/next/，随旧版目录一起打包；/admin/ 默认打开新版，?legacy=1 打开旧版
(cd "$ROOT/apps/webmaster-admin-ui" && npm ci --no-fund --no-audit && npm run build)
test -f "$ROOT/apps/webmaster-admin/next/index.html" || { echo "新版站长后台构建缺失: apps/webmaster-admin/next/index.html" >&2; exit 1; }
cp -a "$ROOT/apps/webmaster-admin" "$STAGE_APP/admin"
cp -a "$ROOT/config" "$STAGE_APP/config"
cp -a "$ROOT/plugins" "$STAGE_APP/plugins"
# 花花画布官方插件包由 stage-huahua-canvas.sh 放进 tools/yingce-engine/plugin-packages，这里不重复带
rm -rf "$STAGE_APP/plugins/huahua-canvas-packages"
cp -f "$ICON_PATH" "$STAGE_APP/huahua.ico"

mkdir -p "$STAGE_APP/tools"
for tool_sub in \
  831-extension \
  huahua-film \
  tts-patches \
  jianying-draft-library \
  seedance-combat-prompt \
  bgm-recommender \
  ai-manga-assistant \
  video-editing-skills \
  curated-skills; do
  cp -a "$ROOT/tools/$tool_sub" "$STAGE_APP/tools/$tool_sub"
done
# 花花画布引擎（HC-05）：现编 yingce-engine.exe + 官方插件包 + Agent 运行时 + 内置 Node + 上游许可证
"$ROOT/packaging/stage-huahua-canvas.sh" "$STAGE_APP"
# 主流视频下载用的下载组件（官方 yt-dlp.exe，由发布流程放到 tools/yt-dlp/）
if [[ -f "$ROOT/tools/yt-dlp/yt-dlp.exe" ]]; then
  mkdir -p "$STAGE_APP/tools/yt-dlp"
  cp -f "$ROOT/tools/yt-dlp/yt-dlp.exe" "$STAGE_APP/tools/yt-dlp/yt-dlp.exe"
fi
if [[ -d "$ROOT/build/tiktok-drama-downloader/dist/win-unpacked" ]]; then
  mkdir -p "$STAGE_APP/tools/tiktok-drama-downloader"
  cp -a "$ROOT/build/tiktok-drama-downloader/dist/win-unpacked/." "$STAGE_APP/tools/tiktok-drama-downloader/"
elif [[ -d "$ROOT/tools/tiktok-drama-downloader" ]]; then
  cp -a "$ROOT/tools/tiktok-drama-downloader" "$STAGE_APP/tools/tiktok-drama-downloader"
fi
# Do not redistribute optional third-party installers from older unpacked payloads.
downloader="$STAGE_APP/tools/tiktok-drama-downloader"
if [[ -d "$downloader" ]]; then
  if [[ -d "$downloader/tools/proxy-clients" ]]; then
    find "$downloader/tools/proxy-clients" -type f -iname '*.exe' -delete
  fi
  if [[ -f "$STAGE_APP/tools/yt-dlp/yt-dlp.exe" && -f "$downloader/runtime/yt-dlp/yt-dlp.exe" ]] && cmp -s "$STAGE_APP/tools/yt-dlp/yt-dlp.exe" "$downloader/runtime/yt-dlp/yt-dlp.exe"; then
    rm -f "$downloader/runtime/yt-dlp/yt-dlp.exe"
  fi
fi


# Validate staged assets, generate managed-files.sha256, payload.zip, and HuahuaToolbox-Green-Win64.zip
python3 - "$STAGE_APP" "$STAGE_ROOT/payload.zip" "$DIST_DIR/HuahuaToolbox-Green-Win64.zip" <<'PY'
import hashlib, os, re, sys, zipfile

stage_app, payload_zip, green_zip = sys.argv[1], sys.argv[2], sys.argv[3]

# Hard guards matching build-installer.ps1
if list(f for r, _, fs in os.walk(stage_app) for f in fs if f.endswith(".runtimeconfig.json")):
    raise SystemExit("ERROR: Unexpected .runtimeconfig.json found in net48 stage!")
if list(f for r, _, fs in os.walk(stage_app) for f in fs if f.lower() in ("libvlc.dll", "libvlccore.dll")):
    raise SystemExit("ERROR: Native libvlc DLLs must not be bundled!")

idx_html = open(os.path.join(stage_app, "ui", "index.html"), encoding="utf-8").read()
if "<title>花花工具箱</title>" not in idx_html or "6.0" in idx_html:
    raise SystemExit("ERROR: ui/index.html title check failed!")

required_rels = [
    "core-engine.exe",
    "HuahuaToolbox.exe", "HuahuaCut.exe", "cut-engine.exe", "cut-ui/index.html", "cut-ui/splash/dots.html",
    "HuahuaFilm.exe",
    "HuahuaFilm.exe.config",
    "HuahuaAdmin.exe",
    "LibVLCSharp.dll",
    "LibVLCSharp.WinForms.dll",
    "System.Memory.dll",
    "System.Buffers.dll",
    "System.Numerics.Vectors.dll",
    "System.Runtime.CompilerServices.Unsafe.dll",
    "Uninstall.exe",
    "tools/831-extension/manifest.json",
    "tools/huahua-film/sources.json",
    "tools/huahua-film/index.html",
    "tools/huahua-film/film.js",
    "tools/huahua-film/film-ui.js",
    "tools/huahua-film/film.css",
    "花花画布.exe",
    "tools/yingce-engine/yingce-engine.exe",
    "tools/yingce-engine/agent-runtime/pi/agent-runtime.mjs",
    "tools/yingce-engine/agent-runtime/pi/node_modules/@earendil-works/pi-coding-agent/package.json",
    "tools/yingce-engine/node/node.exe",
    "third_party/open-ai-canvas/LICENSE",
    "third_party/open-ai-canvas/NOTICE",
    "ui/yingce-canvas/index.html",
    "ui/yingce-canvas/LICENSE",
    "ui/yingce-canvas/NOTICE",
    "tools/tts-patches/webui.py",
    "tools/jianying-draft-library/library.py",
    "tools/seedance-combat-prompt/SKILL.md",
    "tools/bgm-recommender/SKILL.md",
    "tools/ai-manga-assistant/manifest.json",
    "ui/index.html",
    "ui/app.js",
    "ui/app.css",
    "ui/m8.js",
    "ui/m8.css",
    "ui/m10_overseas.js",
    "ui/m10_overseas.css",
    "ui/brand/huahua-about-512.png",
    "ui/brand/huahua.ico",
]
for rel in required_rels:
    if not os.path.isfile(os.path.join(stage_app, rel)):
        raise SystemExit(f"ERROR: Missing required staged file: {rel}")

plugin_count = sum(
    1 for r, _, fs in os.walk(os.path.join(stage_app, "plugins", "yingce-core"))
    for f in fs if f == "manifest.json"
)
if plugin_count < 100:
    raise SystemExit(f"ERROR: Expected >= 100 yingce plugins, got {plugin_count}")
canvas_plugins = [f for f in os.listdir(os.path.join(stage_app, "tools", "yingce-engine", "plugin-packages")) if f.endswith(".yingce-plugin")]
if len(canvas_plugins) < 100:
    raise SystemExit(f"ERROR: Expected >= 100 huahua-canvas plugin packages, got {len(canvas_plugins)}")
if any(os.path.islink(os.path.join(r, n)) for r, ds, fs in os.walk(stage_app) for n in ds + fs):
    raise SystemExit("ERROR: Symlinks must not be staged")

# Build managed-files.sha256
entries = []
for root, _, files in os.walk(stage_app):
    for fn in files:
        if fn in ("managed-files.sha256", "previous-managed-files.sha256"):
            continue
        full = os.path.join(root, fn)
        rel = os.path.relpath(full, stage_app).replace("\\", "/")
        entries.append((rel, full))
entries.sort(key=lambda x: x[0])

lines = []
for rel, full in entries:
    h = hashlib.sha256(open(full, "rb").read()).hexdigest().lower()
    lines.append(f"{h}  {rel}")

manifest_path = os.path.join(stage_app, "managed-files.sha256")
with open(manifest_path, "wb") as f:
    f.write(("\r\n".join(lines) + "\r\n").encode("utf-8"))

# Create payload.zip (files at archive root, identical to ZipFile.CreateFromDirectory($stageApp, $payloadZip, Optimal, $false))
with zipfile.ZipFile(payload_zip, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    for rel, full in entries:
        zf.write(full, arcname=rel)
    zf.write(manifest_path, arcname="managed-files.sha256")

# Create HuahuaToolbox-Green-Win64.zip (portable green archive under HuahuaToolbox/ directory)
with zipfile.ZipFile(green_zip, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    for rel, full in entries:
        zf.write(full, arcname=f"HuahuaToolbox/{rel}")
    zf.write(manifest_path, arcname="HuahuaToolbox/managed-files.sha256")

print(f"Staged {len(entries)} managed files and {plugin_count} yingce plugins.")
PY

echo "=== [5/5] Cross-compiling single-file installer HuahuaToolbox-Setup-x64.exe ($APP_VERSION) ==="
build_single_net48 "HuahuaToolbox-Setup-x64" \
  "$ROOT/packaging/installer-src/SetupProgram.cs" \
  "$DIST_DIR/HuahuaToolbox-Setup-x64.exe" \
  "<Reference Include=\"System.IO.Compression\" /><Reference Include=\"System.IO.Compression.FileSystem\" /><EmbeddedResource Include=\"$STAGE_ROOT/payload.zip\" LogicalName=\"HuahuaPayload.zip\" /><EmbeddedResource Include=\"$BRAND_ABOUT_PNG\" LogicalName=\"HuahuaAbout.png\" /><EmbeddedResource Include=\"$BRAND_LOGO_PNG\" LogicalName=\"HuahuaLogo.png\" /><EmbeddedResource Include=\"$BRAND_WAVE_PNG\" LogicalName=\"HuahuaWave.png\" />"

echo "=== Release v$APP_VERSION Build Artifacts Ready in $DIST_DIR ==="
sha256sum "$DIST_DIR/HuahuaToolbox-Setup-x64.exe" "$DIST_DIR/HuahuaToolbox-Green-Win64.zip" "$DIST_DIR/HuahuaAdmin-x64.exe"
ls -lh "$DIST_DIR/HuahuaToolbox-Setup-x64.exe" "$DIST_DIR/HuahuaToolbox-Green-Win64.zip" "$DIST_DIR/HuahuaAdmin-x64.exe"
