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

$goExe = Resolve-PortableGoExe
$nodeExe = if (Get-Command node -ErrorAction SilentlyContinue) {
    (Get-Command node).Source
} elseif (Test-Path "C:\Program Files\nodejs\node.exe") {
    "C:\Program Files\nodejs\node.exe"
} else {
    $null
}

Write-Host "=== [1/3] 运行 Go 微内核全量单元测试 (双模JWT/一机一码 + OfflineLease + --watch-stdin + 五渠道支付 + 45项工具 + M10海外榜单BI + M11美服门户 + M13B/M14/M15/M16/M17/M18全引擎 + 100+内置插件) ===" -ForegroundColor Cyan
Push-Location (Join-Path $root "services\core-engine")
try {
    $env:GOCACHE = Join-Path $root ".cache\go-build"
    $env:HUAHUA_LAN_DISCOVERY_PORT = "0"
    & $goExe test -count=1 ./... -v
    if ($LASTEXITCODE -ne 0) { throw "Go 单元测试未通过" }
} finally {
    Pop-Location
}

Write-Host "=== [2/3] 校验官方前端构建产物、官网与独立站长后台资源 (workspace-web + website + webmaster-admin) ===" -ForegroundColor Cyan
$wbDir = Join-Path $root "apps\workspace-web"
foreach ($reqRel in @("index.html", "app.js", "app.css", "m8.js", "m8.css", "m10_overseas.js", "m10_overseas.css", "brand\huahua-about-512.png", "brand\huahua.ico", "splash\dots.html", "splash\assets\dots2.jpg")) {
    if (-not (Test-Path (Join-Path $wbDir $reqRel))) {
        throw "官方前端构建产物缺少关键文件: apps\workspace-web\$reqRel"
    }
}
$wmDir = Join-Path $root "apps\webmaster-admin"
foreach ($reqAdminRel in @("index.html", "app.js", "styles.css")) {
    if (-not (Test-Path (Join-Path $wmDir $reqAdminRel))) {
        throw "独立站长后台缺少关键文件: apps\webmaster-admin\$reqAdminRel"
    }
}
if ($nodeExe) {
    foreach ($jsRel in @("app.js", "m8.js", "m10_overseas.js")) {
        $jsPath = Join-Path $wbDir $jsRel
        & $nodeExe --check $jsPath
        if ($LASTEXITCODE -ne 0) { throw "前端 $jsRel 语法校验未通过" }
    }
    & $nodeExe --check (Join-Path $root "apps\website\data.js")
    if ($LASTEXITCODE -ne 0) { throw "官网 website/data.js 语法校验未通过" }
    & $nodeExe --check (Join-Path $root "apps\website\app.js")
    if ($LASTEXITCODE -ne 0) { throw "官网 website/app.js 语法校验未通过" }
    & $nodeExe --check (Join-Path $root "apps\website\support-hub.js")
    if ($LASTEXITCODE -ne 0) { throw "官网 website/support-hub.js 语法校验未通过" }
    & $nodeExe --check (Join-Path $root "apps\webmaster-admin\app.js")
    if ($LASTEXITCODE -ne 0) { throw "独立站长后台 webmaster-admin/app.js 语法校验未通过" }
    Write-Host "  ✓ Node.js 前端、官网与独立站长后台语法校验全部通过 (workspace-web + website + webmaster-admin via $nodeExe)" -ForegroundColor Green
} else {
    Write-Host "  ⚠ 未检测到 Node.js，跳过 node --check" -ForegroundColor Yellow
}

Write-Host "=== [3/3] 原生编译验证 .NET Framework 4.8 (v4.0.30319) 桌面宿主壳 HuahuaToolbox.exe ===" -ForegroundColor Cyan
$fwDir = Join-Path $env:WINDIR "Microsoft.NET\Framework64\v4.0.30319"
$csc = Join-Path $fwDir "csc.exe"
$wvVendorDir = Join-Path $root "vendor\webview2"
$binDir = Join-Path $root "build\bin"
$binX64Dir = Join-Path $binDir "x64"
New-Item -ItemType Directory -Force -Path $binDir, $binX64Dir | Out-Null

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
    "PetAgentHost.cs",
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
if ($shellSrcFiles.Count -lt 20) {
    throw "桌面壳 C# 源码数量异常（期望 20 个文件，实际: $($shellSrcFiles.Count)）"
}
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
if ($LASTEXITCODE -ne 0) { throw "Desktop Shell (.NET Framework 4.8 / C# 5.0 /warn:4 /warnaserror+) 编译失败" }

Copy-Item (Join-Path $wvVendorDir "Microsoft.Web.WebView2.Core.dll") (Join-Path $binDir "Microsoft.Web.WebView2.Core.dll") -Force
Copy-Item (Join-Path $wvVendorDir "Microsoft.Web.WebView2.WinForms.dll") (Join-Path $binDir "Microsoft.Web.WebView2.WinForms.dll") -Force
Copy-Item (Join-Path $wvVendorDir "WebView2Loader.dll") (Join-Path $binDir "WebView2Loader.dll") -Force
Copy-Item (Join-Path $wvVendorDir "WebView2Loader.dll") (Join-Path $binX64Dir "WebView2Loader.dll") -Force

$shellBytes = [System.IO.File]::ReadAllBytes($outShellExe)
$shellAsm = [System.Reflection.Assembly]::ReflectionOnlyLoad($shellBytes)
if ($shellAsm.ImageRuntimeVersion -ne "v4.0.30319") {
    throw "HuahuaToolbox.exe CLR 运行时版本异常: $($shellAsm.ImageRuntimeVersion)"
}
Write-Host "  ✓ HuahuaToolbox.exe 原生 CLR 版本校验通过 ($($shellAsm.ImageRuntimeVersion)，免装外部 .NET 运行时)" -ForegroundColor Green

Write-Host "✅ 全量自动化单元测试、前端语法检查与 .NET Framework 4.8 桌面壳编译校验全部通过！" -ForegroundColor Green
