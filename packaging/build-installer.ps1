param(
    [string]$AppVersion = "6.9.34",
    # Optional offline ffprobe kit. Pair with the existing packaged ffmpeg, without shipping another copy.
    [string]$CutProbeDir,
    [string]$YtDlpPath,
    [string]$YtDlpSha256,
    [string]$PreviousSetup,
    # Pass the exact previous public installer plus version to build a verified update sidecar.
    [string]$DeltaBaseSetup,
    [string]$DeltaBaseVersion,
    # 花花画布 Agent 运行时内置的 node.exe（≥ 22.19）；不传则用 PATH 里的 node
    [string]$NodeExe,
    # 已从源码编好的 yingce-engine.exe（发版工作流先单独编译并校验）；不传则由 stage-huahua-canvas.ps1 现编
    [string]$YingceEngineExe
)
$ErrorActionPreference = "Stop"
if ($DeltaBaseSetup -or $DeltaBaseVersion) {
    if (-not $DeltaBaseSetup -or $DeltaBaseVersion -notmatch '^[0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8}$' -or $DeltaBaseVersion -eq $AppVersion) {
        throw "请同时指定旧版完整安装包 -DeltaBaseSetup 和对应的版本号 -DeltaBaseVersion"
    }
    $DeltaBaseSetup = (Get-Item -LiteralPath $DeltaBaseSetup -ErrorAction Stop).FullName
}
$root = Split-Path -Parent $PSScriptRoot

# Reproduce the 6.9.34 offline tools from the verified prior installer on a clean checkout:
# ./packaging/build-installer.ps1 -PreviousSetup C:\releases\HuahuaToolbox-Setup-6.9.21-x64.exe
$includeYtDlp = $PSBoundParameters.ContainsKey('YtDlpPath') -or $PSBoundParameters.ContainsKey('YtDlpSha256')
if ($PSBoundParameters.ContainsKey('PreviousSetup')) {
    if ($includeYtDlp) { throw "PreviousSetup already supplies yt-dlp" }
    $previous = Get-Item -LiteralPath $PreviousSetup -ErrorAction Stop
    if ($previous -isnot [IO.FileInfo] -or $previous.PSDrive.DisplayRoot -or $previous.FullName.StartsWith('\')) {
        throw "Expected a local 6.9.21 installer"
    }
    $bytes = [IO.File]::ReadAllBytes($previous.FullName)
    if ((Get-FileHash -InputStream ([IO.MemoryStream]::new($bytes))).Hash -ne '7D8EAAFC986DA546C35502B76BBFE794E0BE866BEB23878ACA096A3EDA2323AF') {
        throw "6.9.21 installer checksum mismatch"
    }
    Add-Type -AssemblyName System.IO.Compression
    $stream = [Reflection.Assembly]::Load($bytes).GetManifestResourceStream('HuahuaPayload.zip')
    $archive = [IO.Compression.ZipArchive]::new($stream, [IO.Compression.ZipArchiveMode]::Read)
    $inputs = Join-Path $root 'build\verified-6.9.21'
    $YtDlpSha256 = '4ECF269CF8D492DF9A1E5C8B52658A2B531BB18CB7739045229707FA3D8C76B6'
    $expected = @{
        'tools/yt-dlp/yt-dlp.exe' = $YtDlpSha256
    }
    try {
        New-Item -ItemType Directory -Path $inputs -Force | Out-Null
        foreach ($name in $expected.Keys) {
            $entry = $archive.GetEntry($name)
            if (!$entry) { throw "Missing tool: $name" }
            $target = Join-Path $inputs $entry.Name
            [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $target, $true)
            if ((Get-FileHash -LiteralPath $target).Hash -ne $expected[$name]) { throw "Tool checksum mismatch: $name" }
        }
    } finally { $archive.Dispose() }
    $ytSource = Get-Item -LiteralPath (Join-Path $inputs 'yt-dlp.exe')
    $includeYtDlp = $true
} elseif ($includeYtDlp) {
    if ([string]::IsNullOrWhiteSpace($YtDlpPath) -or $YtDlpSha256 -notmatch '^[0-9a-fA-F]{64}$') {
        throw "请同时指定 -YtDlpPath 和 -YtDlpSha256（64 位十六进制）"
    }
    if ($YtDlpPath -match '^[\\/]{2}') { throw "yt-dlp 仅允许本地文件" }
    $ytSource = Get-Item -LiteralPath $YtDlpPath -ErrorAction Stop
    if ($ytSource -isnot [System.IO.FileInfo] -or $ytSource.Extension -ne '.exe' -or
        ($ytSource.Attributes -band [IO.FileAttributes]::ReparsePoint) -or
        $ytSource.FullName -match '^[\\/]{2}' -or $ytSource.PSDrive.DisplayRoot -match '^[\\/]{2}') {
        throw "请提供本地普通 yt-dlp 可执行文件"
    }
    if ((Get-FileHash -LiteralPath $ytSource.FullName -Algorithm SHA256).Hash -ne $YtDlpSha256) {
        throw "yt-dlp SHA-256 校验失败"
    }
}

function Resolve-PortableGoExe {
    if ($env:HUAHUA_GO_EXE -and (Test-Path $env:HUAHUA_GO_EXE)) { return $env:HUAHUA_GO_EXE }
    $cmd = Get-Command go -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $found = Get-PSDrive -PSProvider FileSystem | ForEach-Object {
        Get-Item (Join-Path $_.Root "*\.local\tools\go\bin\go.exe") -ErrorAction SilentlyContinue
    } | Select-Object -First 1 -ExpandProperty FullName
    if ($found) { return $found }
    throw "未找到 Go 编译器，请配置 PATH 或设置环境变量 HUAHUA_GO_EXE"
}

function Resolve-DotnetExe {
    $cmd = Get-Command dotnet -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $fallback = "C:\Program Files\dotnet\dotnet.exe"
    if (Test-Path $fallback) { return $fallback }
    throw "未找到 dotnet SDK，用于编译独立版花花影视 HuahuaFilm.csproj (.NET Framework 4.8)"
}

$goExe = Resolve-PortableGoExe
$dotnetExe = Resolve-DotnetExe
$fwDir = Join-Path $env:WINDIR "Microsoft.NET\Framework64\v4.0.30319"
$csc = Join-Path $fwDir "csc.exe"
if (-not (Test-Path $csc)) {
    throw "未找到 Windows 原生 .NET Framework 4.8 C# 编译器: $csc"
}

$stageApp = Join-Path $root "build\stage\app"
$stageX64Dir = Join-Path $stageApp "x64"
$stageRoot = Join-Path $root "build\stage"
$distDir = Join-Path $root "build\dist"
$iconPath = Join-Path $root "assets\huahua.ico"
$brandDir = Join-Path $root "apps\workspace-ui\public\brand"
$brandAboutPng = Join-Path $brandDir "huahua-about-512.png"
$brandLogoPng = Join-Path $brandDir "huahua-icon-128.png"
$brandWavePng = Join-Path $brandDir "huahua-wave-256.png"
$wvVendorDir = Join-Path $root "vendor\webview2"
$vlcVendorDir = Join-Path $root "vendor\libvlc"

if (-not (Test-Path $iconPath)) {
    throw "缺少应用图标资源: $iconPath"
}
foreach ($brandAsset in @($brandAboutPng, $brandLogoPng, $brandWavePng)) {
    if (-not (Test-Path $brandAsset)) {
        throw "缺少 M33E 金渐层品牌图资源: $brandAsset"
    }
}

# Remove any legacy build/shell-test or stage folders cleanly
if (Test-Path (Join-Path $root "build\shell-test")) {
    Remove-Item (Join-Path $root "build\shell-test") -Recurse -Force -ErrorAction SilentlyContinue
}
if (Test-Path $stageRoot) { Remove-Item $stageRoot -Recurse -Force }
New-Item -ItemType Directory -Force -Path $stageApp, $stageX64Dir, $distDir | Out-Null

Write-Host "=== [1/5] 编译 Go 纯静态本机/云端双模微内核 core-engine (Windows x64 + Linux amd64) ===" -ForegroundColor Cyan
Push-Location (Join-Path $root "services\core-engine")
$savedGoOS = $env:GOOS
$savedGoArch = $env:GOARCH
try {
    $env:GOCACHE = Join-Path $root ".cache\go-build"
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $stageCoreExe = Join-Path $stageApp "core-engine.exe"
    & $goExe build -trimpath -ldflags="-s -w -X main.buildVersion=$AppVersion" -o $stageCoreExe .\cmd\core-engine
    if ($LASTEXITCODE -ne 0) { throw "core-engine (windows/amd64) 编译失败" }

    # 同步刷新 build/dist 下的 Windows/Linux 服务端纯静态二进制，确保云端与桌面微内核版本 100% 一致
    $distWinEngine = Join-Path $distDir "core-engine-windows-amd64.exe"
    Copy-Item $stageCoreExe $distWinEngine -Force

    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    $distLinuxEngine = Join-Path $distDir "core-engine-linux-amd64"
    & $goExe build -trimpath -ldflags="-s -w -X main.buildVersion=$AppVersion" -o $distLinuxEngine .\cmd\core-engine
    if ($LASTEXITCODE -ne 0) { throw "core-engine (linux/amd64) 交叉编译失败" }
} finally {
    $env:GOOS = $savedGoOS
    $env:GOARCH = $savedGoArch
    Pop-Location
}

Write-Host "=== [2/5] 编译双 .NET Framework 4.8 免依赖原生客户端 (HuahuaToolbox.exe + HuahuaFilm.exe) ===" -ForegroundColor Cyan
$shellDir = Join-Path $root "apps\desktop-shell"
$requiredShellFiles = @(
    "ArcadeHost.cs",
    "Browser831Host.cs",
    "CodexEditHost.cs",
    "Direct831LanBridge.cs",
    "LeaveReminderHost.cs",
    "LoginRememberStore831.cs",
    "MangaAssistantHost.cs",
    "MangaCredentialStore.cs",
    "MangaPromptInsertion.cs",
    "NasRemoteHost.cs",
    "NativeAppsLauncher.cs",
    "NativeFileDialogs.cs",
    "PetAgentHost.cs",
    "PetSpriteOverlay.cs",
    "Program.cs",
    "ReviewNativePlayerHost.cs",
    "ScriptViewerHost.cs",
    "SelfUpdaterHost.cs",
    "TtsHost.cs",
    "VsrHost.cs"
)
foreach ($reqCs in $requiredShellFiles) {
    if (-not (Test-Path (Join-Path $shellDir $reqCs))) {
        throw "桌面壳 C# 源码缺失关键文件: apps\desktop-shell\$reqCs"
    }
}
$shellSrcFiles = @(Get-ChildItem -Path $shellDir -Filter "*.cs" -File | Sort-Object Name | ForEach-Object { $_.FullName })
if ($shellSrcFiles.Count -lt 20) {
    throw "桌面壳 C# 源码数量异常（期望 20 个文件，实际: $($shellSrcFiles.Count)）"
}
$shellExe = Join-Path $stageApp "HuahuaToolbox.exe"

# Use the same project target as Linux packaging to embed the complete film client.
& $dotnetExe build (Join-Path $shellDir "HuahuaToolboxV6.csproj") -c Release -p:TreatWarningsAsErrors=true --nologo
if ($LASTEXITCODE -ne 0) { throw "桌面客户端编译失败" }
Copy-Item (Join-Path $shellDir "bin\Release\net48\HuahuaToolbox.exe") $shellExe -Force

# 花花画布独立启动器（HC-05）：双击「花花画布.exe」= HuahuaToolbox.exe --canvas，直接打开花花画布大窗
$canvasLauncherSrc = Join-Path $root "packaging\installer-src\YingceLauncherProgram.cs"
# 文件名「花花画布.exe」用码点拼出：本脚本无 BOM，Windows PowerShell 5.1 会把字面中文读错
$canvasLauncherName = (-join [char[]](0x82B1, 0x82B1, 0x753B, 0x5E03)) + ".exe"
$canvasLauncherExe = Join-Path $stageApp $canvasLauncherName
& $csc /nologo /langversion:5 /warn:4 /warnaserror+ /target:winexe /platform:x64 /optimize+ `
    /win32icon:"$iconPath" `
    /out:"$canvasLauncherExe" `
    /r:System.dll /r:System.Windows.Forms.dll `
    "$canvasLauncherSrc"
if ($LASTEXITCODE -ne 0) { throw "花花画布.exe 启动器编译失败" }

# Build standalone HuahuaAdmin.exe (+ dist\HuahuaAdmin-x64.exe) webmaster desktop direct-login console
$adminConsoleSrc = Join-Path $root "packaging\installer-src\AdminConsoleProgram.cs"
if (Test-Path $adminConsoleSrc) {
    $adminConsoleExe = Join-Path $stageApp "HuahuaAdmin.exe"
    & $csc /nologo /langversion:5 /warn:4 /warnaserror+ /target:winexe /platform:x64 /optimize+ `
        /win32icon:"$iconPath" `
        /out:"$adminConsoleExe" `
        /r:System.dll /r:System.Core.dll /r:System.Drawing.dll /r:System.Security.dll /r:System.Windows.Forms.dll /r:"$(Join-Path $fwDir 'System.Web.Extensions.dll')" `
        "$adminConsoleSrc"
    if ($LASTEXITCODE -ne 0) { throw "站长直登桌面工具 HuahuaAdmin.exe 编译失败" }
    Copy-Item $adminConsoleExe (Join-Path $distDir "HuahuaAdmin-x64.exe") -Force
}

Push-Location "$root/services/core-engine"
try {
 go build -trimpath -ldflags "-s -w -X main.version=$AppVersion" -o "$stageApp/cut-engine.exe" ./cmd/cut-engine
 if ($LASTEXITCODE) { throw "cut-engine build failed" }
} finally { Pop-Location }
Push-Location "$root/packages/huahua-ui"
try {
    npm.cmd ci --no-fund --no-audit
    if ($LASTEXITCODE) { throw "Shared UI dependencies failed" }
} finally { Pop-Location }
Push-Location "$root/apps/huahua-cut-ui"
try {
 npm.cmd ci --no-fund --no-audit
 if ($LASTEXITCODE) { throw "cut-ui dependencies failed" }
 npm.cmd run build
 if ($LASTEXITCODE) { throw "cut-ui build failed" }
 Copy-Item ./dist "$stageApp/cut-ui" -Recurse -Force
} finally { Pop-Location }
dotnet build "$root/apps/huahua-cut/HuahuaCut.csproj" -c Release -p:Version=$AppVersion
if ($LASTEXITCODE) { throw "HuahuaCut build failed" }
Copy-Item "$root/apps/huahua-cut/bin/Release/net48/HuahuaCut.exe*" $stageApp -Force
# Build independent original HuahuaFilm.exe (.NET Framework 4.8)
$filmProj = Join-Path $root "apps\huahua-film\HuahuaFilm.csproj"
& $dotnetExe build "$filmProj" -c Release --nologo
if ($LASTEXITCODE -ne 0) { throw "独立花花影视 HuahuaFilm.csproj 编译失败" }

$filmExeSrc = Join-Path $root "apps\huahua-film\bin\Release\net48\HuahuaFilm.exe"
if (-not (Test-Path $filmExeSrc)) {
    throw "未找到编译后的独立花花影视程序: $filmExeSrc"
}
Copy-Item $filmExeSrc (Join-Path $stageApp "HuahuaFilm.exe") -Force
Copy-Item "$filmExeSrc.config" (Join-Path $stageApp "HuahuaFilm.exe.config") -Force

# Copy LibVLCSharp managed bindings ONLY (strictly NEVER copy 279MB native libvlc/ binaries!)
foreach ($vlcDll in @("LibVLCSharp.dll", "LibVLCSharp.WinForms.dll", "System.Memory.dll", "System.Buffers.dll", "System.Numerics.Vectors.dll", "System.Runtime.CompilerServices.Unsafe.dll")) {
    $srcDll = Join-Path $vlcVendorDir $vlcDll
    if (-not (Test-Path $srcDll)) { throw "缺少 LibVLCSharp 托管绑定: $srcDll" }
    Copy-Item $srcDll (Join-Path $stageApp $vlcDll) -Force
}

# Copy WebView2 managed interop + dual-path native loader (root + x64\) for 100% compatibility
Copy-Item (Join-Path $wvVendorDir "Microsoft.Web.WebView2.Core.dll") (Join-Path $stageApp "Microsoft.Web.WebView2.Core.dll") -Force
Copy-Item (Join-Path $wvVendorDir "Microsoft.Web.WebView2.WinForms.dll") (Join-Path $stageApp "Microsoft.Web.WebView2.WinForms.dll") -Force
Copy-Item (Join-Path $wvVendorDir "WebView2Loader.dll") (Join-Path $stageApp "WebView2Loader.dll") -Force
Copy-Item (Join-Path $wvVendorDir "WebView2Loader.dll") (Join-Path $stageX64Dir "WebView2Loader.dll") -Force

$leakedRuntimeConfigs = @(Get-ChildItem -Path $stageApp -Filter "*.runtimeconfig.json" -Recurse)
if ($leakedRuntimeConfigs.Count -gt 0) {
    throw "发现非预期的外部 .NET 运行时依赖配置: $($leakedRuntimeConfigs.FullName -join ', ')"
}
$leakedNativeLibVlc = @(Get-ChildItem -Path $stageApp -Include "libvlc.dll", "libvlccore.dll" -Recurse -File)
if ((Test-Path (Join-Path $stageApp "libvlc")) -or $leakedNativeLibVlc.Count -gt 0) {
    throw "严禁将 279MB 原生 libvlc 运行库打入轻量通用安装包！"
}

Write-Host "=== [3/5] 编译独立受管卸载程序 Uninstall.exe (v4.0.30319 + 嵌入金渐层品牌图) ===" -ForegroundColor Cyan
$uninstallSrc = Join-Path $root "packaging\installer-src\UninstallProgram.cs"
$uninstallExe = Join-Path $stageApp "Uninstall.exe"

& $csc /nologo /target:winexe /platform:x64 /optimize+ `
    /win32icon:"$iconPath" `
    /out:"$uninstallExe" `
    /r:System.dll /r:System.Drawing.dll /r:System.Windows.Forms.dll `
    /res:"$brandLogoPng,HuahuaLogo.png" `
    /res:"$brandWavePng,HuahuaWave.png" `
    "$uninstallSrc"
if ($LASTEXITCODE -ne 0) { throw "Uninstall.exe 编译失败" }

Write-Host "=== [4/5] 归档官方暖焦前端 (apps/workspace-web)/金渐层官网/原版轻量工具插件/100+ 影策插件并生成 managed-files.sha256 ===" -ForegroundColor Cyan
# Both destinations are created under the fresh stage. Avoid serializing thousands of asset copies.
function Copy-WorkspaceAssets([string]$source, [string]$destination) {
    if (-not (Test-Path -LiteralPath $source -PathType Container)) { throw "Missing assets: $source" }
    & robocopy.exe $source $destination /E /MT:8 /R:1 /W:1 /XJ /NFL /NDL /NJH /NJS /NP
    if ($LASTEXITCODE -ge 8) { throw "Failed to copy workspace assets: $source ($LASTEXITCODE)" }
}
# Always compile the current workspace sources in an isolated stage.
$workspaceProject = Join-Path $stageRoot 'workspace-ui'
$workspaceWebSrc = Join-Path $stageRoot 'workspace-web'
New-Item -ItemType Directory -Force -Path $workspaceProject | Out-Null
Copy-WorkspaceAssets (Join-Path $root 'apps\workspace-ui\public') (Join-Path $workspaceProject 'public')
foreach ($item in 'src','package.json','package-lock.json','tsconfig.json','vite.config.ts','index.html') {
    Copy-Item -LiteralPath (Join-Path $root "apps\workspace-ui\$item") -Destination $workspaceProject -Recurse -Force
}
Push-Location $workspaceProject
try {
    npm.cmd ci --no-audit --no-fund
    if ($LASTEXITCODE) { throw "工作台依赖安装失败" }
    npm.cmd run build
    if ($LASTEXITCODE) { throw "工作台编译失败" }
} finally { Pop-Location }
# Some canvas chunks exist only in workspace-web. Keep newly built files on collisions.
& robocopy.exe "$root\apps\workspace-web\yingce-canvas\assets" "$workspaceWebSrc\yingce-canvas\assets" /E /XC /XN /XO /MT:8 /R:1 /W:1 /XJ /NFL /NDL /NJH /NJS /NP
if ($LASTEXITCODE -ge 8) { throw "Failed to include canvas assets ($LASTEXITCODE)" }
Copy-WorkspaceAssets $workspaceWebSrc (Join-Path $stageApp "ui")
# 剥离未引用的历史试验资源（保留 brand/ 与 chunks/ 供暖焦官方前端完整运行）
foreach ($unusedUiItem in @("m12_boot_cat.js", "m12_studio_ui.css", "splash-preview.html")) {
    $unusedPath = Join-Path (Join-Path $stageApp "ui") $unusedUiItem
    if (Test-Path $unusedPath) { Remove-Item $unusedPath -Recurse -Force }
}

# 花花画布大资源（HC-19）：默认全部随安装包带上。设了 HUAHUA_CANVAS_RESOURCE_URL 才打精简包，
# 大文件改为首次使用时从该地址下载；地址上文件不齐时直接报错，不会打出缺文件的包。
if ($env:HUAHUA_CANVAS_RESOURCE_URL) {
    & node (Join-Path $root 'packaging\canvas-resources.mjs') slim (Join-Path $stageApp 'ui\yingce-canvas') $env:HUAHUA_CANVAS_RESOURCE_URL
    if ($LASTEXITCODE -ne 0) { throw "canvas-resources.mjs slim failed" }
}

# 构建期官方暖焦前端硬校验：确保所有约定入口/品牌图/分包完整，标题干净且零小组/旧版文案泄漏
$stagedUiDir = Join-Path $stageApp "ui"
$stagedIdxPath = Join-Path $stagedUiDir "index.html"
$stagedIdxText = Get-Content -Path $stagedIdxPath -Raw -Encoding UTF8
if ($stagedIdxText -notmatch "<title>花花工具箱</title>" -or $stagedIdxText -match "6\.0") {
    throw "打包熔断：ui\index.html 标题必须为 '花花工具箱' 且不得包含 '6.0'！"
}
$stagedChunksDir = Join-Path $stagedUiDir "chunks"
if (-not (Test-Path $stagedChunksDir) -or @(Get-ChildItem -Path $stagedChunksDir -Filter "*.js" -File).Count -lt 10) {
    throw "打包熔断：ui\chunks\ 分包目录缺失或异常为空！"
}
foreach ($splashRel in @("splash\dots.html", "splash\assets\dots2.jpg")) {
    if (-not (Test-Path (Join-Path $stagedUiDir $splashRel))) {
        throw "打包熔断：花花星点开屏动画资源缺失 ui\$splashRel ！"
    }
}
$uiJsFiles = @(Get-ChildItem -Path $stagedUiDir -Filter "*.js" -Recurse -File | Where-Object { $_.FullName -notlike "*\assets\*" -and $_.FullName -notlike "*\yingce-canvas\*" })
if ($uiJsFiles.Count -lt 3) {
    throw "打包熔断：ui\ 中 JS 产物数量异常 ($($uiJsFiles.Count))"
}
$groupLeakHits = @(Select-String -Path $uiJsFiles.FullName -Pattern "1组|2组|3组|4组|5组|6组|7组|8组|组长|副组长|资产统筹|v6\.0\.0|花花的工具箱")
if ($groupLeakHits.Count -gt 0) {
    $firstLeak = $groupLeakHits[0]
    throw "打包熔断：前端 JS 存在未清理的小组/旧品牌残留 ($($firstLeak.Filename):$($firstLeak.LineNumber))"
}
Copy-Item (Join-Path $root "apps\website") (Join-Path $stageApp "website") -Recurse -Force
if (-not (Test-Path (Join-Path $stageApp "website\index.html"))) {
    throw "官网前台资源缺失: website\index.html"
}
# 新版站长后台（UI-06）：构建到 apps\webmaster-admin\next\，随旧版目录一起打包；/admin/ 默认打开新版，?legacy=1 打开旧版
Push-Location "$root/apps/webmaster-admin-ui"
try {
    npm.cmd ci --no-fund --no-audit
    if ($LASTEXITCODE -ne 0) { throw "新版站长后台依赖安装失败" }
    npm.cmd run build
    if ($LASTEXITCODE -ne 0) { throw "新版站长后台构建失败" }
} finally {
    Pop-Location
}
if (-not (Test-Path (Join-Path $root "apps\webmaster-admin\next\index.html"))) {
    throw "新版站长后台构建缺失: apps\webmaster-admin\next\index.html"
}
Copy-Item (Join-Path $root "apps\webmaster-admin") (Join-Path $stageApp "admin") -Recurse -Force
if (-not (Test-Path (Join-Path $stageApp "admin\index.html"))) {
    throw "站长总控后台资源缺失: admin\index.html"
}
Copy-Item (Join-Path $root "config") (Join-Path $stageApp "config") -Recurse -Force
# plugins\huahua-canvas-packages（花花画布官方插件包，约 97 MB）不放这里：*.yingce-plugin 由 stage-huahua-canvas.ps1 放进 tools\yingce-engine\plugin-packages
$stagePluginsDir = Join-Path $stageApp "plugins"
New-Item -ItemType Directory -Force -Path $stagePluginsDir | Out-Null
Get-ChildItem -LiteralPath (Join-Path $root "plugins") -Force | Where-Object { $_.Name -ne "huahua-canvas-packages" } | ForEach-Object {
    Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $stagePluginsDir $_.Name) -Recurse -Force
}
Copy-Item $iconPath (Join-Path $stageApp "huahua.ico") -Force

# Copy lightweight original tool plugins, hosts, skills & TTS hot-patches
# (strictly NEVER bundle multi-GB runtimes: drama-roughcut, tts, tts2-runtime, yingce, lx-music, vsr-host, arcade, piik, libvlc native DLLs)
$stageToolsDir = Join-Path $stageApp "tools"
New-Item -ItemType Directory -Force -Path $stageToolsDir | Out-Null
foreach ($toolSub in @(
    "831-extension",
    "huahua-film",
    "tts-patches",
    "jianying-draft-library",
    "seedance-combat-prompt",
    "bgm-recommender",
    "ai-manga-assistant",
    "video-editing-skills",
    "curated-skills"
)) {
    $srcSub = Join-Path (Join-Path $root "tools") $toolSub
    if (-not (Test-Path $srcSub)) {
        throw "缺少原版轻量插件或补丁目录: $srcSub"
    }
    Copy-Item $srcSub (Join-Path $stageToolsDir $toolSub) -Recurse -Force
}
if ($includeYtDlp) {
    $ytDir = Join-Path $stageToolsDir "yt-dlp"
    New-Item -ItemType Directory -Force -Path $ytDir | Out-Null
    $ytTarget = Join-Path $ytDir "yt-dlp.exe"
    Copy-Item -LiteralPath $ytSource.FullName -Destination $ytTarget -Force
    if ((Get-FileHash -LiteralPath $ytTarget -Algorithm SHA256).Hash -ne $YtDlpSha256) {
        throw "暂存的 yt-dlp SHA-256 校验失败"
    }
}

# 花花画布引擎（HC-05）：从源码现编 yingce-engine.exe，并放入官方插件包、Agent 运行时、内置 Node 和上游许可证。
# 布局：tools\yingce-engine\{yingce-engine.exe, plugin-packages\, agent-runtime\pi\, node\node.exe}；third_party\open-ai-canvas\{LICENSE, NOTICE}
$stageCanvasArgs = @{ StageApp = $stageApp }
if ($NodeExe) { $stageCanvasArgs.NodeExe = $NodeExe }
if ($YingceEngineExe) { $stageCanvasArgs.EngineExe = $YingceEngineExe }
& (Join-Path $PSScriptRoot 'stage-huahua-canvas.ps1') @stageCanvasArgs

& (Join-Path $root 'scripts\build-downloader.ps1') -Destination (Join-Path $stageToolsDir 'tiktok-drama-downloader')

if ($CutProbeDir) {
    # FFprobe 7.1.1 essentials. Pin all imported files and ship the matching licence and build information.
    $probeRoot = (Resolve-Path -LiteralPath $CutProbeDir).Path
    $probeDest = Join-Path $stageToolsDir 'tiktok-drama-downloader\runtime\ffmpeg'
    $probeFiles = @{
        'ffprobe.exe' = '05E8FA639450F8191635192871AE37A3EC3E4638FA12F3B7D49C6522BA16A8ED'
        'LICENSE.txt' = '3972DC9744F6499F0F9B2DBF76696F2AE7AD8AF9B23DDE66D6AF86C9DFB36986'
        'SOURCE-OFFER.txt' = 'A0D6F9EBFC2133C0C20B6BD37A30E35225CC844D67B62112A22495A2E823825C'
    }
    foreach ($leaf in $probeFiles.Keys) {
        $probePath = Join-Path $probeRoot $leaf
        $destination = Join-Path $probeDest $leaf
        if ((Get-FileHash -LiteralPath $probePath -Algorithm SHA256).Hash -ne $probeFiles[$leaf]) { throw "Unexpected FFprobe kit file: $leaf" }
        Copy-Item -LiteralPath $probePath -Destination $destination -Force
        if ((Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash -ne $probeFiles[$leaf]) { throw "FFprobe verification failed: $leaf" }
    }
}

# Hard guard: strictly forbid multi-GB external runtime directories from leaking into the installer
foreach ($forbiddenHeavy in @("drama-roughcut", "tts", "tts2-runtime", "yingce", "lx-music", "vsr-host", "arcade", "piik", "libvlc")) {
    if ((Test-Path (Join-Path $stageToolsDir $forbiddenHeavy)) -or (Test-Path (Join-Path $stageApp $forbiddenHeavy))) {
        throw "打包熔断：严禁将多 GB 外置运行库目录 '$forbiddenHeavy' 打入通用安装包！"
    }
}

# Validate all critical staged artifacts exist before hashing
foreach ($reqRel in @(
    "core-engine.exe",
    "HuahuaToolbox.exe", "HuahuaCut.exe", "cut-engine.exe", "cut-ui/index.html", "cut-ui/splash/dots.html",
    "HuahuaFilm.exe",
    "HuahuaFilm.exe.config",
    "LibVLCSharp.dll",
    "LibVLCSharp.WinForms.dll",
    "System.Memory.dll",
    "System.Buffers.dll",
    "System.Numerics.Vectors.dll",
    "System.Runtime.CompilerServices.Unsafe.dll",
    "Uninstall.exe",
    "tools\831-extension\manifest.json",
    "tools\huahua-film\sources.json",
    "tools\huahua-film\index.html",
    "tools\huahua-film\film.js",
    "tools\huahua-film\film-ui.js",
    "tools\huahua-film\film.css",
    $canvasLauncherName,
    "tools\yingce-engine\yingce-engine.exe",
    "tools\yingce-engine\agent-runtime\pi\agent-runtime.mjs",
    "tools\yingce-engine\agent-runtime\pi\node_modules\@earendil-works\pi-coding-agent\package.json",
    "tools\yingce-engine\node\node.exe",
    "third_party\open-ai-canvas\LICENSE",
    "third_party\open-ai-canvas\NOTICE",
    "ui\yingce-canvas\index.html",
    "ui\yingce-canvas\LICENSE",
    "ui\yingce-canvas\NOTICE",
    "tools\tts-patches\webui.py",
    "tools\jianying-draft-library\library.py",
    "tools\seedance-combat-prompt\SKILL.md",
    "tools\bgm-recommender\SKILL.md",
    "tools\ai-manga-assistant\manifest.json",
    "ui\index.html",
    "ui\app.js",
    "ui\app.css",
    "ui\m8.js",
    "ui\m8.css",
    "ui\m10_overseas.js",
    "ui\m10_overseas.css",
    "ui\brand\huahua-about-512.png",
    "ui\brand\huahua.ico"
)) {
    $fullCheck = Join-Path $stageApp $reqRel
    if (-not (Test-Path $fullCheck)) {
        throw "关键发布文件缺失: $reqRel"
    }
}

$pluginManifestCount = @(Get-ChildItem -Path (Join-Path $stageApp "plugins\yingce-core") -Filter "manifest.json" -Recurse -File).Count
if ($pluginManifestCount -lt 100) {
    throw "内置影策插件清单数量不足 100 项 (当前: $pluginManifestCount)"
}
$canvasPluginCount = @(Get-ChildItem -Path (Join-Path $stageApp "tools\yingce-engine\plugin-packages") -Filter "*.yingce-plugin" -File).Count
if ($canvasPluginCount -lt 100) {
    throw "花花画布官方插件包数量不足 100 个 (当前: $canvasPluginCount)"
}

$manifestPath = Join-Path $stageApp "managed-files.sha256"
$stageFullPrefix = ([System.IO.Path]::GetFullPath($stageApp)).TrimEnd('\') + '\'
$managedFiles = Get-ChildItem -Path $stageApp -File -Recurse |
    Where-Object { $_.Name -notin @("managed-files.sha256", "previous-managed-files.sha256") } |
    ForEach-Object {
        $rel = $_.FullName.Substring($stageFullPrefix.Length).Replace('\', '/')
        [PSCustomObject]@{
            RelPath = $rel
            FullPath = $_.FullName
        }
    } |
    Sort-Object -Property RelPath

$manifestLines = New-Object System.Collections.Generic.List[string]
foreach ($item in $managedFiles) {
    # 唯一允许的 node_modules：花花画布 Agent 运行时（stage-huahua-canvas.ps1 用 npm ci 按 package-lock 装的依赖）
    $relForCheck = $item.RelPath
    $piRuntimePrefix = 'tools/yingce-engine/agent-runtime/pi/'
    if ($relForCheck.StartsWith($piRuntimePrefix + 'node_modules/')) {
        $relForCheck = $piRuntimePrefix + ($relForCheck.Substring($piRuntimePrefix.Length) -replace '(^|/)node_modules(?=/)', '$1deps')
    }
    if ($relForCheck -match '(^|/)(proxy-clients|\.local-data|\.git|node_modules|mcp-token|secrets\.env|\.env|clash[^/]*\.exe)(/|$)') {
        throw "Unexpected private or external file in installer: $($item.RelPath)"
    }
    $sha = (Get-FileHash -Path $item.FullPath -Algorithm SHA256).Hash.ToLowerInvariant()
    $manifestLines.Add("$sha  $($item.RelPath)")
}
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllLines($manifestPath, $manifestLines, $utf8NoBom)

$payloadZip = Join-Path $stageRoot "payload.zip"
if (Test-Path $payloadZip) { Remove-Item $payloadZip -Force }
Add-Type -AssemblyName System.IO.Compression.FileSystem
[System.IO.Compression.ZipFile]::CreateFromDirectory(
    $stageApp,
    $payloadZip,
    [System.IO.Compression.CompressionLevel]::Optimal,
    $false
)

Write-Host "=== [5/5] 生成单文件零外部依赖通用安装包 HuahuaToolbox-Setup-x64.exe (嵌入金渐层品牌向导图) ===" -ForegroundColor Cyan
if ($DeltaBaseSetup -and $DeltaBaseSetup -eq (Join-Path $distDir "HuahuaToolbox-Setup-x64.exe")) {
    throw "请先将旧安装包保存到独立的版本目录"
}
$legacySetupExe = Join-Path $distDir "HuahuaToolbox-Setup-6.0.0-x64.exe"
if (Test-Path $legacySetupExe) {
    Remove-Item $legacySetupExe -Force
}

$setupExe = Join-Path $distDir "HuahuaToolbox-Setup-x64.exe"
$setupSrc = Join-Path $root "packaging\installer-src\SetupProgram.cs"

& $csc /nologo /langversion:5 /warn:4 /warnaserror+ /target:winexe /platform:x64 /optimize+ `
    /win32icon:"$iconPath" `
    /out:"$setupExe" `
    /r:System.dll /r:System.Drawing.dll /r:System.Windows.Forms.dll /r:System.IO.Compression.dll /r:System.IO.Compression.FileSystem.dll `
    /res:"$payloadZip,HuahuaPayload.zip" `
    /res:"$brandAboutPng,HuahuaAbout.png" `
    /res:"$brandLogoPng,HuahuaLogo.png" `
    /res:"$brandWavePng,HuahuaWave.png" `
    "$setupSrc"
if ($LASTEXITCODE -ne 0) { throw "Setup.exe 安装包生成失败" }

$sizeMB = [math]::Round((Get-Item $setupExe).Length / 1MB, 2)
$hash = (Get-FileHash $setupExe -Algorithm SHA256).Hash
Write-Host "✅ 单文件通用安装包已生成: $setupExe ($sizeMB MB, 受管文件数: $($managedFiles.Count), 内置插件目录: $pluginManifestCount)" -ForegroundColor Green
Write-Host "   SHA-256: $hash" -ForegroundColor Green
foreach ($distBin in @("core-engine-linux-amd64", "core-engine-windows-amd64.exe")) {
    $binPath = Join-Path $distDir $distBin
    if (Test-Path $binPath) {
        $binItem = Get-Item $binPath
        $binSha = (Get-FileHash $binPath -Algorithm SHA256).Hash
        Write-Host "   已同步服务端二进制: $distBin ($($binItem.Length) bytes, SHA-256: $binSha)" -ForegroundColor Green
    }
}

if ($DeltaBaseSetup) {
    Push-Location (Join-Path $root "services\core-engine")
    try {
        & $goExe run ./cmd/release-delta $DeltaBaseVersion $DeltaBaseSetup $setupExe (Join-Path $distDir "release-deltas")
        if ($LASTEXITCODE -ne 0) { throw "差量包构建或校验失败" }
    } finally { Pop-Location }
}
