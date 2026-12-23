# 花花剪辑 + 站长后台，本机一起启动（Windows）。
#   powershell -ExecutionPolicy Bypass -File scripts\start-agent-edit.ps1              构建并启动
#   powershell -ExecutionPolicy Bypass -File scripts\start-agent-edit.ps1 -SkipBuild   上次构建过，直接启动
# 数据和密码都放在 .local-data\agent-edit，不会动已安装的花花工具箱。
#   加 -WithSpeech 提前装好本机语音识别（约 200 MB）；-WithEnglish 再装英文增强（482 MB）
#   国内下载慢时先设环境变量 HUAHUA_SPEECH_MIRROR 为自己的下载地址
param([switch]$SkipBuild, [switch]$NoOpen, [switch]$WithSpeech, [switch]$WithEnglish)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$data = if ($env:HUAHUA_AGENT_DATA) { $env:HUAHUA_AGENT_DATA } else { Join-Path $root ".local-data\agent-edit" }
$adminPort = if ($env:HUAHUA_ADMIN_PORT) { [int]$env:HUAHUA_ADMIN_PORT } else { 18661 }
$cutPort = if ($env:HUAHUA_CUT_PORT) { [int]$env:HUAHUA_CUT_PORT } else { 18688 }

function Stop-WithReason([string]$why) { Write-Host ""; Write-Host "没有启动：$why" -ForegroundColor Red; exit 1 }
function Test-Tool([string]$name, [string]$hint) {
    if (-not (Get-Command $name -ErrorAction SilentlyContinue)) { Stop-WithReason "没找到 $name。$hint" }
}
function Test-Port([int]$port) {
    $client = New-Object System.Net.Sockets.TcpClient
    try { $client.Connect("127.0.0.1", $port); return $true } catch { return $false } finally { $client.Close() }
}
function Get-RandomHex([int]$bytes) {
    $buffer = New-Object byte[] $bytes
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($buffer) } finally { $rng.Dispose() }
    return -join ($buffer | ForEach-Object { $_.ToString("x2") })
}
function Invoke-Step([string]$folder, [scriptblock]$action, [string]$failed) {
    Push-Location $folder
    try { & $action; if ($LASTEXITCODE -ne 0) { Stop-WithReason $failed } } finally { Pop-Location }
}

Test-Tool "ffmpeg" "请先安装：winget install Gyan.FFmpeg，装好后重新打开 PowerShell"
Test-Tool "ffprobe" "它和 ffmpeg 一起安装"
if (-not $SkipBuild) {
    Test-Tool "go" "请先安装 Go 1.25 或更新版本：https://go.dev/dl/"
    Test-Tool "npm.cmd" "请先安装 Node.js 20 或更新版本：https://nodejs.org/"
    $nodeMajor = [int]((& node --version).TrimStart("v").Split(".")[0])
    if ($nodeMajor -lt 20) { Stop-WithReason "Node.js 版本太旧，需要 20 或更新" }
}
foreach ($port in @($adminPort, $cutPort)) {
    if (Test-Port $port) { Stop-WithReason "端口 $port 已被占用。可能上次没有关：回到那个窗口按 Ctrl+C 再试" }
}

$bin = Join-Path $data "bin"; $serverData = Join-Path $data "server"; $cutData = Join-Path $data "cut"
foreach ($dir in @($bin, $serverData, $cutData)) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
$coreExe = Join-Path $bin "core-engine.exe"; $cutExe = Join-Path $bin "cut-engine.exe"
$cutUI = Join-Path $root "apps\huahua-cut-ui\dist"
if (-not $SkipBuild) {
    Write-Host "[1/3] 构建剪辑界面和后台界面（第一次要几分钟）"
    # 两个界面共用 packages\huahua-ui 的源码，它的依赖也要装
    Invoke-Step (Join-Path $root "packages\huahua-ui") { npm.cmd ci --no-audit --no-fund --loglevel=error } "界面依赖没有装好，原因见上面"
    foreach ($ui in @("huahua-cut-ui", "webmaster-admin-ui")) {
        Invoke-Step (Join-Path $root "apps\$ui") { npm.cmd ci --no-audit --no-fund --loglevel=error } "界面 $ui 的依赖没有装好，原因见上面"
        Invoke-Step (Join-Path $root "apps\$ui") { npm.cmd run build } "界面 $ui 构建失败，原因见上面"
    }
    Write-Host "[2/3] 编译两个程序"
    $engine = Join-Path $root "services\core-engine"
    Invoke-Step $engine { go build -o $coreExe ./cmd/core-engine } "后台编译失败，原因见上面"
    Invoke-Step $engine { go build -o $cutExe ./cmd/cut-engine } "剪辑引擎编译失败，原因见上面"
}
if (-not ((Test-Path $coreExe) -and (Test-Path $cutExe) -and (Test-Path (Join-Path $cutUI "index.html")))) {
    Stop-WithReason "还没有构建过，请去掉 -SkipBuild 再运行"
}

if ($WithSpeech -or $WithEnglish) {
    Write-Host "安装本机语音识别（只下载一次，中断后再运行会接着下）"
    $speechArgs = @("speech", "install", "--data", $cutData)
    if ($WithEnglish) { $speechArgs += "--english" }
    & $cutExe @speechArgs
    if ($LASTEXITCODE -ne 0) { Write-Host "本机语音识别没有装好，不影响启动。之后可以在剪辑设置里下载，或导入离线包" -ForegroundColor Yellow }
}

# 第一次启动时生成密钥和管理员密码，之后一直用同一份（和 start-agent-edit.sh 通用）
$secretFile = Join-Path $data "secrets.env"
if (-not (Test-Path $secretFile)) {
    $lines = "HUAHUA_MASTER_KEY=$(Get-RandomHex 32)`nHUAHUA_ADMIN_USER=siteadmin`nHUAHUA_ADMIN_PASSWORD=Hh-$(Get-RandomHex 6)`n"
    [System.IO.File]::WriteAllText($secretFile, $lines)
}
foreach ($line in [System.IO.File]::ReadAllLines($secretFile)) {
    $pair = $line.Split("=", 2)
    if ($pair.Count -eq 2) { [Environment]::SetEnvironmentVariable($pair[0].Trim(), $pair[1].Trim(), "Process") }
}

Write-Host "[3/3] 启动"
$env:HUAHUA_CUT_BILLING = "1"
$env:HUAHUA_CUT_CLOUD_URL = "http://127.0.0.1:$adminPort"
$coreLog = Join-Path $data "后台.log"; $cutLog = Join-Path $data "剪辑.log"
$ready = Join-Path $cutData "engine.json"
if (Test-Path $ready) { Remove-Item -LiteralPath $ready }
$core = $null; $cut = $null
try {
    $coreArgs = "--mode server --addr 127.0.0.1:$adminPort --data-dir `"$serverData`" --web-dir apps/workspace-web --website-dir apps/website --admin-dir apps/webmaster-admin --plugins-dir plugins"
    $core = Start-Process -FilePath $coreExe -ArgumentList $coreArgs -WorkingDirectory $root -NoNewWindow -PassThru -RedirectStandardOutput $coreLog -RedirectStandardError "$coreLog.err"
    $cutArgs = "--data `"$cutData`" --addr 127.0.0.1:$cutPort --ui `"$cutUI`""
    $cut = Start-Process -FilePath $cutExe -ArgumentList $cutArgs -WorkingDirectory $root -NoNewWindow -PassThru -RedirectStandardOutput $cutLog -RedirectStandardError "$cutLog.err"
    for ($i = 0; $i -lt 120; $i++) {
        if ($core.HasExited) { Stop-WithReason "后台没有启动成功，原因见 $coreLog.err" }
        if ($cut.HasExited) { Stop-WithReason "剪辑引擎没有启动成功，原因见 $cutLog.err" }
        if ((Test-Path $ready) -and (Test-Port $adminPort)) { break }
        Start-Sleep -Milliseconds 500
    }
    if (-not (Test-Path $ready)) { Stop-WithReason "等了一分钟还没有就绪，原因见 $coreLog.err 和 $cutLog.err" }
    $adminURL = "http://127.0.0.1:$adminPort/admin/"
    $token = [System.IO.File]::ReadAllText((Join-Path $cutData "mcp-token")).Trim()
    $cutURL = "http://127.0.0.1:$cutPort/?token=$token"
    Write-Host @"

启动好了，这个窗口不要关。

  站长后台  $adminURL
  账号      $env:HUAHUA_ADMIN_USER
  初始密码  $env:HUAHUA_ADMIN_PASSWORD    （在后台改过密码的，以改过的为准）

  花花剪辑  $cutURL

剪辑端右上角头像登录，用同一个账号密码。
数据在 $data
要关闭：回到这个窗口按 Ctrl+C。
"@
    if (-not $NoOpen) { Start-Process $adminURL; Start-Process $cutURL }
    while (-not $core.HasExited -and -not $cut.HasExited) { Start-Sleep -Seconds 1 }
    Stop-WithReason "有一个程序自己退出了，原因见 $coreLog.err 和 $cutLog.err"
}
finally {
    foreach ($process in @($cut, $core)) {
        if ($process -and -not $process.HasExited) { Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue }
    }
    Write-Host "已关闭"
}
