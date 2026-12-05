$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$uiDir = Join-Path $root "apps\workspace-ui"

if (-not (Get-Command npm -ErrorAction SilentlyContinue)) {
    throw "未检测到 Node.js / npm，请先安装 Node.js 20+ 后再构建前端工作台"
}

Push-Location $uiDir
try {
    if (-not (Test-Path (Join-Path $uiDir "node_modules"))) {
        Write-Host "=== [1/2] 安装前端依赖 (apps/workspace-ui) ===" -ForegroundColor Cyan
        npm install
        if ($LASTEXITCODE -ne 0) { throw "npm install 失败" }
    }
    Write-Host "=== [2/2] TypeScript 校验并构建工作台前端 -> apps/workspace-web ===" -ForegroundColor Cyan
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "前端构建失败" }
    Write-Host "✅ 花花工具箱新版工作台前端已输出至 apps/workspace-web" -ForegroundColor Green
} finally {
    Pop-Location
}
