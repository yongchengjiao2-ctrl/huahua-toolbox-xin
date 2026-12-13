param(
    [switch]$HeadlessWebOnly,
    [switch]$BuildOnly,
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

$goExe = Resolve-PortableGoExe
$binDir = Join-Path $root "build\bin"
$binX64Dir = Join-Path $binDir "x64"
New-Item -ItemType Directory -Force -Path $binDir, $binX64Dir | Out-Null

Write-Host "正在构建本机微内核 core-engine.exe ..." -ForegroundColor Cyan
Push-Location (Join-Path $root "services\core-engine")
try {
    $env:GOCACHE = Join-Path $root ".cache\go-build"
    $env:CGO_ENABLED = "0"
    & $goExe build -o (Join-Path $binDir "core-engine.exe") .\cmd\core-engine
    if ($LASTEXITCODE -ne 0) { throw "core-engine 编译失败" }
} finally {
    Pop-Location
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
$shellDir = Join-Path $root 'apps\desktop-shell'
& dotnet build (Join-Path $shellDir 'HuahuaToolboxV6.csproj') -c Release --nologo
if ($LASTEXITCODE) { throw 'Desktop shell and film build failed' }
Copy-Item "$shellDir\bin\Release\net48\*" $binDir -Recurse -Force -Exclude '*.pdb'
& (Join-Path $PSScriptRoot 'build-downloader.ps1') -Destination (Join-Path $binDir 'tools\tiktok-drama-downloader')
$outShellExe = Join-Path $binDir 'HuahuaToolbox.exe'
if ($BuildOnly) { return }
Start-Process -FilePath $outShellExe -WorkingDirectory $binDir
Write-Host "✅ 花花工具箱本机原生桌面端已启动！" -ForegroundColor Green
