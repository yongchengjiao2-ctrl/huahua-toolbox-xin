param(
    [switch]$HeadlessWebOnly,
    [int]$Port = 18660
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot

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

$binDir = Join-Path $root "build\bin"
$binX64Dir = Join-Path $binDir "x64"
New-Item -ItemType Directory -Force -Path $binDir, $binX64Dir | Out-Null

$prebuiltRootExe = Join-Path $root "core-engine.exe"
$targetCoreExe = Join-Path $binDir "core-engine.exe"
$needBuildCore = $true
$goExe = $null
try {
    $goExe = Resolve-PortableGoExe
} catch {
    if (Test-Path $prebuiltRootExe) {
        Copy-Item $prebuiltRootExe $targetCoreExe -Force
        $needBuildCore = $false
    } elseif (Test-Path $targetCoreExe) {
        $needBuildCore = $false
    } else {
        throw $_
    }
}

if ($needBuildCore) {
    Write-Host "正在构建本机微内核 core-engine.exe ..." -ForegroundColor Cyan
    Push-Location (Join-Path $root "services\core-engine")
    try {
        $env:GOCACHE = Join-Path $root ".cache\go-build"
        $env:CGO_ENABLED = "0"
        & $goExe build -o $targetCoreExe .\cmd\core-engine
        if ($LASTEXITCODE -ne 0) { throw "core-engine 编译失败" }
    } finally {
        Pop-Location
    }
} else {
    Write-Host "检测到预编译 core-engine.exe，免 Go 环境直接复用..." -ForegroundColor Green
}

if ($HeadlessWebOnly) {
    $webDir = Join-Path $root "apps\workspace-web"
    if (-not (Test-Path (Join-Path $webDir "index.html"))) { throw "未找到官方前端构建产物 apps\workspace-web\index.html，请先在 apps\workspace-ui 执行 npm run build" }
    $dataDir = Join-Path $root ".local-data"
    Write-Host "启动本机 Web/局域网协作服务 -> http://127.0.0.1:$Port" -ForegroundColor Green
    & (Join-Path $binDir "core-engine.exe") --addr "0.0.0.0:$Port" --data-dir $dataDir --web-dir $webDir
    exit 0
}

Write-Host "正在原生编译 (.NET Framework 4.8) 并启动桌面端 HuahuaToolbox.exe ..." -ForegroundColor Cyan
$fwDir = Join-Path $env:WINDIR "Microsoft.NET\Framework64\v4.0.30319"
$csc = Join-Path $fwDir "csc.exe"
$wvVendorDir = Join-Path $root "vendor\webview2"
$outShellExe = Join-Path $binDir "HuahuaToolbox.exe"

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
    "PetSpriteOverlay.cs",
    "Program.cs",
    "ReviewNativePlayerHost.cs",
    "ScriptViewerHost.cs",
    "SelfUpdaterHost.cs",
    "TtsHost.cs",
    "VsrHost.cs",
    "YingceHost.cs"
)
foreach ($reqCs in $requiredShellFiles) {
    if (-not (Test-Path (Join-Path $shellDir $reqCs))) {
        throw "桌面壳 C# 源码缺失关键文件: apps\desktop-shell\$reqCs"
    }
}
$shellSrcFiles = @(Get-ChildItem -Path $shellDir -Filter "*.cs" -File | Sort-Object Name | ForEach-Object { $_.FullName })
& $csc /nologo /langversion:5 /warn:4 /warnaserror+ /target:winexe /platform:x64 /optimize+ `
    /win32icon:"$(Join-Path $root 'assets\huahua.ico')" `
    /out:"$outShellExe" `
    /r:System.dll `
    /r:System.Core.dll `
    /r:System.Drawing.dll `
    /r:System.Windows.Forms.dll `
    /r:"$(Join-Path $fwDir 'System.Web.Extensions.dll')" `
    /r:"$(Join-Path $wvVendorDir 'Microsoft.Web.WebView2.Core.dll')" `
    /r:"$(Join-Path $wvVendorDir 'Microsoft.Web.WebView2.WinForms.dll')" `
    @shellSrcFiles
if ($LASTEXITCODE -ne 0) { throw "HuahuaToolbox 桌面壳编译失败" }

Copy-Item (Join-Path $wvVendorDir "Microsoft.Web.WebView2.Core.dll") (Join-Path $binDir "Microsoft.Web.WebView2.Core.dll") -Force
Copy-Item (Join-Path $wvVendorDir "Microsoft.Web.WebView2.WinForms.dll") (Join-Path $binDir "Microsoft.Web.WebView2.WinForms.dll") -Force
Copy-Item (Join-Path $wvVendorDir "WebView2Loader.dll") (Join-Path $binDir "WebView2Loader.dll") -Force
Copy-Item (Join-Path $wvVendorDir "WebView2Loader.dll") (Join-Path $binX64Dir "WebView2Loader.dll") -Force

Start-Process -FilePath $outShellExe -WorkingDirectory $binDir
Write-Host "✅ 花花工具箱本机原生桌面端已启动！" -ForegroundColor Green
