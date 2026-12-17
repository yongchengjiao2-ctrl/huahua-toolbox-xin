# Run via pwsh -NoProfile -File in a separate process. Uses preinstalled tools and Go modules.
param([switch]$Browser)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../..')).Path
Set-Location -LiteralPath (Join-Path $root 'services/core-engine')
Get-ChildItem Env: | Where-Object Name -Match '^(HH\d+_|HUAHUA_|OPENAI_|ANTHROPIC_|AWS_|AZURE_|GOOGLE_|GEMINI_|DEEPSEEK_|OLLAMA_|VOLC_|DASHSCOPE_|CODEX_)|(_KEY|_SECRET|_TOKEN|_PASSWORD)$' | ForEach-Object {
    [Environment]::SetEnvironmentVariable($_.Name, $null, 'Process')
}
$env:HH35_RUN = '1'
$env:HUAHUA_CUT_BILLING = '0'
$env:HTTP_PROXY = $env:HTTPS_PROXY = $env:ALL_PROXY = 'http://127.0.0.1:1'
$env:NO_PROXY = 'localhost,127.0.0.1,::1'
$env:GOPROXY = 'off'
$env:GOCACHE = go env GOCACHE
$env:GOMODCACHE = go env GOMODCACHE
$env:GOPATH = go env GOPATH
if (!$env:PLAYWRIGHT_BROWSERS_PATH) {
    $env:PLAYWRIGHT_BROWSERS_PATH = Join-Path $env:LOCALAPPDATA 'ms-playwright'
}
$env:PATH = ($env:PATH.Split(';') | Where-Object {
    $_ -and !(Test-Path -LiteralPath (Join-Path $_ 'codex.exe')) -and !(Test-Path -LiteralPath (Join-Path $_ 'codex.cmd'))
}) -join ';'
if (Get-Command codex -ErrorAction SilentlyContinue) { throw 'Unexpected CLI on PATH' }
foreach ($tool in 'go','ffmpeg','ffprobe','python') {
    $null = Get-Command $tool
}
$work = Join-Path $root ('.hh35-' + [IO.Path]::GetRandomFileName())
$null = New-Item -ItemType Directory -Path $work
try {
    $env:TEMP = $env:TMP = $env:LOCALAPPDATA = $env:APPDATA = $env:USERPROFILE = $env:HOME = $work
    $env:CODEX_HOME = Join-Path $work 'isolated'
    if ($Browser) {
        foreach ($i in '05','06','12','15','16','17','18','30','34') {
            [Environment]::SetEnvironmentVariable(("HH"+$i+"_BROWSER"), '1', 'Process')
        }
        go test ./... -run '^TestHH' -count=1 -timeout 8m -v
    } else {
        go test ./... -count=1 -timeout 8m
    }
    $code = $LASTEXITCODE
} finally {
    $dir = Get-Item -LiteralPath $work -Force
    if ($dir.Parent.FullName -ne $root -or $dir.FullName -ne $work -or $dir.LinkType) { throw 'Unexpected test directory' }
    Remove-Item -LiteralPath $work -Recurse -Force
}
exit $code
