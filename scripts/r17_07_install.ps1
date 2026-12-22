# Run inside a fresh, disconnected Windows Sandbox. Never installs on the host.
[CmdletBinding()]
param(
 [Parameter(Mandatory)][ValidateSet('R331','R332')][string]$Case,
 [Parameter(Mandatory)][string]$NewPackage,
 [Parameter(Mandatory)][ValidatePattern('^[A-Fa-f0-9]{64}$')][string]$NewSHA256,
 [string]$OldPackage,
 [string]$OldSHA256,
 [switch]$CheckOnly
)
$ErrorActionPreference = 'Stop'
function Confirm-R17Package([string]$Path,[string]$Hash,[string]$Version) {
    if ($Path -notmatch '^[A-Za-z]:\\' -or $Path -notmatch '\.exe$' -or $Hash -notmatch '^[A-Fa-f0-9]{64}$') { throw 'Expected local installer and trusted SHA256' }
    $file = Get-Item -LiteralPath $Path
    if ($file.VersionInfo.FileVersion -ne "$Version.0" -or (Get-FileHash -LiteralPath $file.FullName).Hash -ne $Hash) { throw "Version or digest mismatch $Version" }
}
Confirm-R17Package $NewPackage $NewSHA256 '6.9.17'
if ($Case -eq 'R332') { Confirm-R17Package $OldPackage $OldSHA256 '6.9.16' }
if ($CheckOnly) { Write-Output 'Input metadata only. Installation not attempted.'; return }
if ([Environment]::UserName -ne 'WDAGUtilityAccount' -or $env:USERPROFILE -ne 'C:\Users\WDAGUtilityAccount') { throw 'Requires a new Windows Sandbox guest' }
if (Get-NetAdapter | Where-Object Status -eq 'Up') { throw 'Disable networking in the sandbox configuration' }
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\HuahuaToolboxV6'
if (Test-Path -LiteralPath $key) { throw 'Guest already has an installation' }
$root = (New-Item -ItemType Directory -Path ('C:\R17-' + [guid]::NewGuid())).FullName
$target = Join-Path $root 'app'
$env:HUAHUA_DATA_DIR = (New-Item -ItemType Directory -Path (Join-Path $root 'data')).FullName
$fixture = Join-Path $env:HUAHUA_DATA_DIR 'r17-fixture.json'
$marker = Join-Path $target 'r17-unmanaged.txt'
function Install-R17Fixture([string]$Package,[string]$Hash,[string]$Version) {
    $copy = Join-Path $root "setup-$Version.exe"
    Copy-Item -LiteralPath $Package -Destination $copy
    Confirm-R17Package $copy $Hash $Version
    $proc = Start-Process -FilePath $copy -ArgumentList @('--silent-dir',$target) -WorkingDirectory $root -WindowStyle Hidden -PassThru
    if (!$proc.WaitForExit(300000) -or $proc.ExitCode -ne 0) { throw "Setup failed $Version" }
    $shell = Join-Path $target 'HuahuaToolbox.exe'
    $reg = Get-ItemProperty -LiteralPath $key
    if ($reg.InstallLocation -ne $target -or $reg.DisplayVersion -ne $Version -or (Get-Item -LiteralPath $shell).VersionInfo.FileVersion -ne "$Version.0") { throw 'Installed version mismatch' }
    $seen = @{}
    foreach ($line in Get-Content -LiteralPath (Join-Path $target 'managed-files.sha256') -Encoding UTF8) {
        if (!$line.Trim()) { continue }
        if ($line -notmatch '^([a-f0-9]{64})\s+(.+)$') { throw 'Malformed manifest' }
        $digest = $Matches[1]
        $path = [IO.Path]::GetFullPath((Join-Path $target $Matches[2].Trim()))
        if (!$path.StartsWith($target+'\',[StringComparison]::OrdinalIgnoreCase) -or $seen.ContainsKey($path)) { throw 'Unsafe or duplicate manifest entry' }
        if ((Get-FileHash -LiteralPath $path).Hash -ne $digest) { throw "Mismatch $path" }
        $seen[$path] = $true
    }
    if (!$seen.ContainsKey($shell) -or !$seen.ContainsKey((Join-Path $target 'HuahuaCut.exe'))) { throw 'Incomplete managed payload' }
    Write-Output "$Case $Version verified $($seen.Count) files $Hash"
}
if ($Case -eq 'R332') {
    Install-R17Fixture $OldPackage $OldSHA256 '6.9.16'
    Set-Content -LiteralPath $fixture -Value '{"name":"R17 synthetic","clips":[]}'
    Set-Content -LiteralPath $marker -Value 'keep'
    $before = (Get-FileHash -LiteralPath $fixture).Hash
}
Install-R17Fixture $NewPackage $NewSHA256 '6.9.17'
if ($Case -eq 'R332' -and ((Get-FileHash -LiteralPath $fixture).Hash -ne $before -or (Get-Content -LiteralPath $marker) -ne 'keep')) { throw 'Upgrade damaged unmanaged data' }
$app = Start-Process -FilePath (Join-Path $target 'HuahuaToolbox.exe') -WorkingDirectory $target -WindowStyle Hidden -PassThru
$runtime = Join-Path $env:HUAHUA_DATA_DIR 'shell-runtime.json'
for ($i = 0; $i -lt 120 -and !(Test-Path -LiteralPath $runtime); $i++) {
    if ($app.HasExited) { throw 'Installed shell exited before handshake' }
    Start-Sleep -Milliseconds 500
}
$state = Get-Content -LiteralPath $runtime -Raw -Encoding UTF8 | ConvertFrom-Json
if ($state.origin -notmatch '^http://127\.0\.0\.1:\d+$' -or $state.enginePid -le 0) { throw 'Unexpected local origin or missing engine' }
$health = Invoke-RestMethod -Uri ($state.origin+'/api/v1/health') -MaximumRedirection 0 -TimeoutSec 8
if (!$health.ok -or $app.HasExited) { throw 'Installed engine not ready' }
Write-Output "$Case PASS installed 6.9.17 with local health check"

