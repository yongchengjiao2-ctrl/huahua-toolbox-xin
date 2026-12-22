param([switch]$Prepare)
$ErrorActionPreference='Stop'
$root=(Resolve-Path (Join-Path $PSScriptRoot '../../../../../..')).Path
Set-Location -LiteralPath (Join-Path $root 'services/core-engine')
$env:GOENV='off';$env:GOWORK='off';$env:GOTOOLCHAIN='local'
$env:GOMODCACHE=go env GOMODCACHE
$env:GOPROXY='off';$env:GOSUMDB='off';$env:GOFLAGS='-mod=readonly -buildvcs=false'
$env:PLAYWRIGHT_BROWSERS_PATH=Join-Path $env:LOCALAPPDATA 'ms-playwright'
foreach($name in [Environment]::GetEnvironmentVariables().Keys){
 if($name -match '^(HH\d+_|HUAHUA_|OPENAI_|ANTHROPIC_|AWS_|AZURE_|GOOGLE_|GEMINI_|DEEPSEEK_|OLLAMA_|VOLC_|DASHSCOPE_|CODEX_)|(_KEY|_SECRET|_TOKEN|_PASSWORD)$'){[Environment]::SetEnvironmentVariable($name,$null,'Process')}
}
$env:PATH=(@((Split-Path (Get-Command go.exe).Source),(Split-Path (Get-Command python.exe).Source),"$env:SystemRoot\System32",$env:SystemRoot) -join ';')
$env:HTTP_PROXY=$env:HTTPS_PROXY=$env:ALL_PROXY='http://127.0.0.1:1'
$env:NO_PROXY='127.0.0.1,localhost,::1'
$env:HH62_BROWSER=if($Prepare){'prepare'}else{'final'}
$work=Join-Path $root ('build\hh62\'+$env:HH62_BROWSER+'-'+[IO.Path]::GetRandomFileName())
$env:HH62_OUTPUT=Join-Path $work 'evidence'
$env:GOCACHE=Join-Path $root 'build\hh62\cache'
$tmp=Join-Path $work 'sandbox'
$null=New-Item -ItemType Directory -Path $tmp,$env:HH62_OUTPUT -Force
$env:TEMP=$env:TMP=$env:APPDATA=$env:LOCALAPPDATA=$env:HOME=$env:USERPROFILE=$tmp
$env:HUAHUA_CUT_BILLING='0';$env:HUAHUA_LAN_DISCOVERY_PORT='0'
Write-Host "Evidence $env:HH62_OUTPUT"
go test ./cmd/core-engine -run '^TestHH62Browser$' -count=1 -timeout 5m -v
exit $LASTEXITCODE
