# 花花画布：纯 Go（CGO_ENABLED=0）交叉编译 yingce-engine，输出到仓库根目录的 tools/yingce-engine/。
#   tools/yingce-engine/yingce-engine      linux/amd64
#   tools/yingce-engine/yingce-engine.exe  windows/amd64
# 产物不入库（见根目录 .gitignore）。
# 用法：pwsh services/yingce-engine/build-huahua.ps1 [-Target linux|windows|all] [-OutDir <目录>] [-Version <版本>]
param(
  [ValidateSet('linux', 'windows', 'all')]
  [string]$Target = 'all',
  [string]$OutDir = '',
  [string]$Version = $env:BUILD_VERSION
)
$ErrorActionPreference = 'Stop'

$here = $PSScriptRoot
$repo = (Resolve-Path (Join-Path $here '..\..')).Path
if (-not $OutDir) { $OutDir = Join-Path $repo 'tools\yingce-engine' }

if (-not $Version) {
  $versionFile = Join-Path $repo 'third_party\open-ai-canvas\VERSION'
  if (Test-Path $versionFile) { $Version = ((Get-Content -Raw $versionFile).Trim()) + '-huahua' } else { $Version = 'dev' }
}
$commit = 'unknown'
try { $commit = (git -C $repo rev-parse --short=12 HEAD 2>$null).Trim() } catch { }
if (-not $commit) { $commit = 'unknown' }
$buildTime = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$ldflags = "-s -w -X yingce/backend/internal/buildinfo.Version=$Version -X yingce/backend/internal/buildinfo.Commit=$commit -X yingce/backend/internal/buildinfo.BuildTime=$buildTime"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

function Invoke-EngineBuild([string]$goos, [string]$name) {
  $dest = Join-Path $OutDir $name
  Write-Host ">> GOOS=$goos GOARCH=amd64 CGO_ENABLED=0 -> $dest"
  $saved = @{ CGO_ENABLED = $env:CGO_ENABLED; GOOS = $env:GOOS; GOARCH = $env:GOARCH }
  try {
    $env:CGO_ENABLED = '0'; $env:GOOS = $goos; $env:GOARCH = 'amd64'
    Push-Location $here
    try {
      & go build -trimpath "-ldflags=$ldflags" -o $dest ./cmd/server
      if ($LASTEXITCODE -ne 0) { throw "go build 失败（GOOS=$goos），退出码 $LASTEXITCODE" }
    } finally { Pop-Location }
  } finally {
    $env:CGO_ENABLED = $saved.CGO_ENABLED; $env:GOOS = $saved.GOOS; $env:GOARCH = $saved.GOARCH
  }
}

switch ($Target) {
  'linux'   { Invoke-EngineBuild 'linux' 'yingce-engine' }
  'windows' { Invoke-EngineBuild 'windows' 'yingce-engine.exe' }
  'all'     { Invoke-EngineBuild 'linux' 'yingce-engine'; Invoke-EngineBuild 'windows' 'yingce-engine.exe' }
}
Write-Host "完成：version=$Version commit=$commit"
