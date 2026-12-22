param(
    [Parameter(Mandatory)][string]$Package,
    [string]$BaselineBuild,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$SHA256
)
$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot
$inputFile=Get-Item -LiteralPath $Package
if ($inputFile.VersionInfo.FileVersion -ne '6.9.17.0' -or (Get-FileHash -LiteralPath $inputFile.FullName).Hash -ne $SHA256) {throw 'Package mismatch'}
$temp=(New-Item -ItemType Directory -Path (Join-Path $env:TEMP ('hh07-engine-'+[guid]::NewGuid()))).FullName
$source=Join-Path $root 'packaging/installer-src/SetupProgram.cs'
$bytes=[IO.File]::ReadAllBytes($source)
if ([Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)) -ne '651BBDF3608502018510AC81E92B04D129B6EDF92B96AC372D17759F63EEA419') {throw 'Re-review installation side effects before using a different installer source'}
$code=[Text.Encoding]::UTF8.GetString($bytes)
# Keep InstallFromPayloadStream intact. Stop only these four platform hooks at entry.
foreach ($hook in 'StopProcessesInDirectory','ClearStaleWebView2HttpCache','WriteUninstallRegistry','CleanupObsoleteStandaloneShortcutsAndLaunchers') {
    $hits=[regex]::Matches($code,('private static void '+$hook+'\([^)]*\)\s*\{'))
    if($hits.Count -ne 1){throw "Missing or ambiguous hook $hook"}
    $code=$code.Insert($hits[0].Index+$hits[0].Length, (' if (R17Probe.Isolate("'+$hook+'")) return;'))
}
$testSource=Join-Path $temp 'SetupProgram.cs'
[IO.File]::WriteAllText($testSource,$code,[Text.Encoding]::UTF8)
$env:HH07_PROBE=Join-Path $temp 'Probe.exe'
$env:HH07_PACKAGE=$inputFile.FullName
$env:HH07_SHA=$SHA256
$env:GOPROXY='off'
$env:GOTOOLCHAIN='local'
$env:GOWORK='off'
$csc=Join-Path $env:WINDIR 'Microsoft.NET/Framework64/v4.0.30319/csc.exe'
& $csc /nologo /langversion:5 /target:exe /platform:x64 /optimize+ /main:HuahuaSetup.R17Probe "/out:$env:HH07_PROBE" /r:System.Drawing.dll /r:System.Windows.Forms.dll /r:System.IO.Compression.dll /r:System.IO.Compression.FileSystem.dll $testSource (Join-Path $PSScriptRoot 'r17_07_probe.cs')
if ($LASTEXITCODE){throw 'Probe build failed'}
if (!$BaselineBuild) {
    Push-Location $root
    try {
        $ErrorActionPreference='Stop'
        $base=(New-Item -ItemType Directory -Path (Join-Path $env:TEMP ('r1707-old-'+[guid]::NewGuid()))).FullName
        Write-Output $base
        git archive --format=zip "--output=$base\source.zip" f788fb54 -- apps/desktop-shell apps/huahua-film apps/huahua-cut apps/workspace-ui/public/brand/huahua-face-128.png tools/huahua-film assets/huahua.ico vendor/webview2 vendor/libvlc services/core-engine
        if($LASTEXITCODE){throw 'git archive failed'}
        [IO.Compression.ZipFile]::ExtractToDirectory("$base\source.zip",$base)
        Set-Location $base
        '<configuration><packageSources><clear/></packageSources></configuration>' | Set-Content NuGet.Config -Encoding utf8
        $env:DOTNET_CLI_TELEMETRY_OPTOUT='1'
        $env:DOTNET_CLI_WORKLOAD_UPDATE_NOTIFY_DISABLE='1'
        $env:GOPROXY='off'
        $env:GOWORK='off'
        $env:GOTOOLCHAIN='local'
        dotnet build apps/desktop-shell/HuahuaToolboxV6.csproj -c Release --nologo -p:NuGetAudit=false
        if($LASTEXITCODE){throw 'desktop shell failed'}
        dotnet build apps/huahua-cut/HuahuaCut.csproj -c Release --nologo -p:Version=6.9.16 -p:NuGetAudit=false
        if($LASTEXITCODE){throw 'cut shell failed'}
        Set-Location services/core-engine
        go build -trimpath -ldflags="-s -w -X main.buildVersion=6.9.16" -o "$base\core-engine.exe" ./cmd/core-engine
        if($LASTEXITCODE){throw 'core build failed'}
        go build -trimpath -ldflags="-s -w -X main.version=6.9.16" -o "$base\cut-engine.exe" ./cmd/cut-engine
        if($LASTEXITCODE){throw 'cut build failed'}
        Get-ChildItem $base -Filter '*.exe' | Select-Object Name,Length
        $BaselineBuild=$base
    } finally { Pop-Location }
}
$env:HH07_OLD=(Resolve-Path -LiteralPath $BaselineBuild).Path
Write-Host "Engine source 651BBDF3608502018510AC81E92B04D129B6EDF92B96AC372D17759F63EEA419"
Push-Location (Join-Path $root 'services/core-engine/internal/updater')
try {
    $replace=@{}
    $names='manager.go','mirror.go','types.go','http_handler.go'
    foreach ($name in $names) {
        $old=Join-Path $temp $name
        git show "f788fb54:services/core-engine/internal/updater/$name" | Set-Content $old -Encoding utf8
        if($LASTEXITCODE){throw "Baseline read failed $name"}
        $replace[(Join-Path $PWD $name)]=$old
    }
    $replace[(Join-Path $PWD 'r17_07_package_test.go')]=Join-Path $PSScriptRoot 'r17_07_package_test.go'
    $overlay=Join-Path $temp 'overlay.json'
    @{Replace=$replace} | ConvertTo-Json | Set-Content $overlay -Encoding utf8
    Write-Host "Probe evidence $temp"
    go test "-overlay=$overlay" -count=1 -timeout=12m -v @names r17_07_package_test.go | Tee-Object -FilePath (Join-Path $temp 'probe.txt')
    if($LASTEXITCODE -or !(Select-String -LiteralPath (Join-Path $temp 'probe.txt') -Pattern '^--- PASS: TestR1707Installer')){throw 'Installation probe did not pass'}
} finally {Pop-Location}

