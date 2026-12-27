# 花花画布：把画布引擎及其运行时放进安装包暂存目录（HC-05）。build-installer.ps1 调用本脚本；
# 在 Linux 上交叉打包时用同名的 stage-huahua-canvas.sh，两份脚本产出相同的布局：
#
#   <app>\tools\yingce-engine\
#     yingce-engine.exe                 services\yingce-engine\build-huahua.ps1 现编（纯 Go，CGO_ENABLED=0）
#     plugin-packages\*.yingce-plugin   plugins\huahua-canvas-packages 里的官方模型插件包（不含上游支付插件）
#     agent-runtime\pi\                 agent-runtime.mjs + package.json + package-lock.json + node_modules（npm ci）
#     node\node.exe (+ LICENSE)         内置 Node，画布 Agent 运行时用（要求 ≥ 22.19）
#   <app>\third_party\open-ai-canvas\   LICENSE、NOTICE、VERSION、UPSTREAM_COMMIT（许可证要求原样随安装包分发）
#
# 用法：.\packaging\stage-huahua-canvas.ps1 -StageApp <暂存的安装目录> [-NodeExe <node.exe>] [-EngineExe <已编好的 yingce-engine.exe>]
#   -NodeExe 不传时用 PATH 里的 node（发版工作流由 actions/setup-node 提供 Node 22）。
param(
    [Parameter(Mandatory = $true)][string]$StageApp,
    [string]$NodeExe = '',
    [string]$EngineExe = '',
    [string]$NodeFileName = 'node.exe'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$eng = Join-Path $StageApp 'tools\yingce-engine'
if (Test-Path -LiteralPath $eng) { Remove-Item -LiteralPath $eng -Recurse -Force }
$pluginDest = Join-Path $eng 'plugin-packages'
$piDest = Join-Path $eng 'agent-runtime\pi'
$nodeDest = Join-Path $eng 'node'
New-Item -ItemType Directory -Force -Path $pluginDest, $piDest, $nodeDest | Out-Null

Write-Host '>> [花花画布] 引擎 yingce-engine.exe'
$engineDest = Join-Path $eng 'yingce-engine.exe'
if ($EngineExe) {
    Copy-Item -LiteralPath $EngineExe -Destination $engineDest -Force
} else {
    & (Join-Path $root 'services\yingce-engine\build-huahua.ps1') -Target windows -OutDir $eng
}
$mz = [IO.File]::ReadAllBytes($engineDest)[0..1]
if ($mz[0] -ne 0x4D -or $mz[1] -ne 0x5A) { throw 'yingce-engine.exe 不是 Windows 可执行文件' }

Write-Host '>> [花花画布] 官方插件包'
# 模型协议插件全部带上（127 个合计 1.3 MB，站长可能随时接入）。上游支付插件不带（HC-19）：每个包含 6 个平台的
# 可执行文件，共 85 MB，而花花的充值统一走工具箱账本，画布里的支付接口已关闭。
$plugins = @(Get-ChildItem -LiteralPath (Join-Path $root 'plugins\huahua-canvas-packages') -Filter '*.yingce-plugin' -File | Where-Object { $_.Name -notlike 'official-payment-*' })
foreach ($p in $plugins) { Copy-Item -LiteralPath $p.FullName -Destination $pluginDest -Force }
$pluginCount = @(Get-ChildItem -LiteralPath $pluginDest -Filter '*.yingce-plugin' -File).Count
if ($pluginCount -lt 100) { throw "官方插件包只有 $pluginCount 个（应 ≥ 100）" }

Write-Host '>> [花花画布] Agent 运行时（npm ci）'
$piSrc = Join-Path $root 'services\yingce-engine\agent-runtime\pi'
foreach ($f in 'agent-runtime.mjs', 'package.json', 'package-lock.json') {
    Copy-Item -LiteralPath (Join-Path $piSrc $f) -Destination $piDest -Force
}
$npm = if ($IsLinux -or $IsMacOS) { 'npm' } else { 'npm.cmd' }
Push-Location $piDest
try {
    & $npm ci --omit=dev --no-audit --no-fund --ignore-scripts --no-bin-links
    if ($LASTEXITCODE -ne 0) { throw "Agent 运行时依赖安装失败（npm ci 退出码 $LASTEXITCODE）" }
} finally { Pop-Location }
# 源码映射和类型声明运行时不会读，去掉（HC-19）
Get-ChildItem -LiteralPath (Join-Path $piDest 'node_modules') -Recurse -File -Force | Where-Object { $_.Name -match '\.(map|d\.ts|d\.mts|d\.cts)$' } | Remove-Item -Force
if (-not (Test-Path (Join-Path $piDest 'node_modules\@earendil-works\pi-coding-agent'))) { throw 'Agent 运行时依赖不完整' }

Write-Host '>> [花花画布] 内置 Node'
if (-not $NodeExe) {
    $cmd = Get-Command node -ErrorAction SilentlyContinue
    if (-not $cmd) { throw '未找到 Node（≥ 22.19），请安装或用 -NodeExe 指定 node.exe' }
    $NodeExe = $cmd.Source
}
$nodeVersion = (& $NodeExe --version).Trim().TrimStart('v')
if ([version]$nodeVersion -lt [version]'22.19.0') { throw "内置 Node 版本 $nodeVersion 过低（画布 Agent 运行时要求 ≥ 22.19）" }
Copy-Item -LiteralPath $NodeExe -Destination (Join-Path $nodeDest $NodeFileName) -Force
$nodeLicense = Join-Path (Split-Path -Parent $NodeExe) 'LICENSE'
if (-not (Test-Path $nodeLicense)) { $nodeLicense = Join-Path (Split-Path -Parent (Split-Path -Parent $NodeExe)) 'LICENSE' }
if (Test-Path $nodeLicense) { Copy-Item -LiteralPath $nodeLicense -Destination (Join-Path $nodeDest 'LICENSE') -Force }

Write-Host '>> [花花画布] 开源许可'
$licDest = Join-Path $StageApp 'third_party\open-ai-canvas'
New-Item -ItemType Directory -Force -Path $licDest | Out-Null
foreach ($f in 'LICENSE', 'NOTICE', 'VERSION', 'UPSTREAM_COMMIT') {
    $src = Join-Path $root "third_party\open-ai-canvas\$f"
    $dst = Join-Path $licDest $f
    Copy-Item -LiteralPath $src -Destination $dst -Force
    if ((Get-FileHash -LiteralPath $src).Hash -ne (Get-FileHash -LiteralPath $dst).Hash) { throw "许可证文件复制后不一致：$f" }
}

$sizeMB = [math]::Round(((Get-ChildItem -LiteralPath $eng -Recurse -File | Measure-Object -Property Length -Sum).Sum) / 1MB)
Write-Host "完成：$eng（插件包 $pluginCount 个，Node $nodeVersion，$sizeMB MB）"
