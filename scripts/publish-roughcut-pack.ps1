<#
.SYNOPSIS
  把「语音识别粗剪包」打包、分卷，并上传到本仓库 GitHub Releases 的 runtime-packs 版本里。
  客户端「一键下载」默认从这里下载：
  https://github.com/yongchengjiao2-ctrl/huahua-toolbox-xin/releases/download/runtime-packs/drama-roughcut.json

.USAGE
  1. 安装 GitHub CLI 并登录一次：  winget install GitHub.cli ;  gh auth login
  2. 运行：
     powershell -ExecutionPolicy Bypass -File scripts\publish-roughcut-pack.ps1 -PackDir "D:\drama-roughcut"
  PackDir 是粗剪包根目录，里面要有 roughcut.py、runtime\、models\。

.NOTES
  - GitHub 单个附件上限 2 GB，所以默认按 1900 MB 分卷。
  - runtime-packs 标记为「预发行」，不会被客户端的「检查更新」当成新版本。
  - 先传分卷、最后传清单 drama-roughcut.json，用户不会下到不完整的包。
#>
param(
  [Parameter(Mandatory = $true)][string]$PackDir,
  [string]$Repo = "yongchengjiao2-ctrl/huahua-toolbox-xin",
  [string]$Tag = "runtime-packs",
  [int]$PartSizeMB = 1900,
  [string]$WorkDir = (Join-Path $env:TEMP "huahua-roughcut-publish")
)
$ErrorActionPreference = "Stop"

$PackDir = (Resolve-Path $PackDir).Path
if (-not (Test-Path (Join-Path $PackDir "roughcut.py"))) {
  throw "所选文件夹里没有 roughcut.py：$PackDir"
}
if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
  throw "没有找到 GitHub CLI（gh）。先运行：winget install GitHub.cli ，再运行：gh auth login"
}
gh auth status 1>$null 2>$null
if ($LASTEXITCODE -ne 0) { throw "GitHub CLI 还没登录，请先运行：gh auth login" }

if (Test-Path $WorkDir) { Remove-Item -LiteralPath $WorkDir -Recurse -Force }
New-Item -ItemType Directory -Path $WorkDir | Out-Null
$zip = Join-Path $WorkDir "drama-roughcut.zip"

Write-Host "1/4 正在压缩 $PackDir ..."
Add-Type -AssemblyName System.IO.Compression.FileSystem
[System.IO.Compression.ZipFile]::CreateFromDirectory($PackDir, $zip, [System.IO.Compression.CompressionLevel]::Optimal, $false)
$zipInfo = Get-Item $zip
$zipSha = (Get-FileHash -Algorithm SHA256 $zip).Hash.ToLower()
Write-Host ("    压缩完成：{0:N1} MB" -f ($zipInfo.Length / 1MB))

Write-Host "2/4 正在分卷（每卷 $PartSizeMB MB）..."
$partSize = [int64]$PartSizeMB * 1MB
$parts = @()
$in = [System.IO.File]::OpenRead($zip)
try {
  $buf = New-Object byte[] (4MB)
  $index = 1
  while ($in.Position -lt $in.Length) {
    $name = "drama-roughcut.zip.{0:D3}" -f $index
    $path = Join-Path $WorkDir $name
    $out = [System.IO.File]::Create($path)
    try {
      $left = [Math]::Min($partSize, $in.Length - $in.Position)
      while ($left -gt 0) {
        $n = $in.Read($buf, 0, [int][Math]::Min($buf.Length, $left))
        if ($n -le 0) { throw "读取压缩包失败" }
        $out.Write($buf, 0, $n)
        $left -= $n
      }
    } finally { $out.Close() }
    $parts += [ordered]@{
      name   = $name
      size   = (Get-Item $path).Length
      sha256 = (Get-FileHash -Algorithm SHA256 $path).Hash.ToLower()
    }
    Write-Host "    $name"
    $index++
  }
} finally { $in.Close() }
Remove-Item -LiteralPath $zip -Force

$manifest = [ordered]@{
  name      = "drama-roughcut.zip"
  size      = $zipInfo.Length
  sha256    = $zipSha
  createdAt = (Get-Date).ToUniversalTime().ToString("o")
  parts     = $parts
}
$manifestPath = Join-Path $WorkDir "drama-roughcut.json"
[System.IO.File]::WriteAllText($manifestPath, ($manifest | ConvertTo-Json -Depth 5), (New-Object System.Text.UTF8Encoding($false)))

Write-Host "3/4 准备 GitHub Release：$Tag ..."
gh release view $Tag --repo $Repo 1>$null 2>$null
if ($LASTEXITCODE -ne 0) {
  gh release create $Tag --repo $Repo --prerelease --latest=false --title "运行组件包" --notes "花花工具箱运行组件（语音识别粗剪包等），客户端自动下载使用，不是新版本。"
  if ($LASTEXITCODE -ne 0) { throw "创建 Release 失败" }
}

Write-Host "4/4 正在上传（文件较大，请耐心等待）..."
foreach ($p in $parts) {
  gh release upload $Tag (Join-Path $WorkDir $p.name) --repo $Repo --clobber
  if ($LASTEXITCODE -ne 0) { throw "上传 $($p.name) 失败" }
}
gh release upload $Tag $manifestPath --repo $Repo --clobber
if ($LASTEXITCODE -ne 0) { throw "上传清单失败" }

# 上一版留下的多余分卷（这次分卷更少时）要删掉，避免混淆
$keep = @("drama-roughcut.json") + ($parts | ForEach-Object { $_.name })
$assets = gh release view $Tag --repo $Repo --json assets --jq ".assets[].name"
foreach ($a in $assets) {
  if ($a -like "drama-roughcut.zip.*" -and $keep -notcontains $a) {
    gh release delete-asset $Tag $a --repo $Repo --yes | Out-Null
  }
}

Write-Host ""
Write-Host "完成。客户端下载地址："
Write-Host "https://github.com/$Repo/releases/download/$Tag/drama-roughcut.json"
Remove-Item -LiteralPath $WorkDir -Recurse -Force
