param([string]$DataDir = "$env:LOCALAPPDATA\HuahuaCut")
$ErrorActionPreference = 'Stop'
$state = Get-Content -LiteralPath "$DataDir/engine.json" -Raw -Encoding UTF8 | ConvertFrom-Json
if($state.url -notmatch '^http://127\.0\.0\.1:[0-9]+$' -or !$state.token){throw '请先打开本机花花剪辑'}
function Get-CutSoundStatus([string]$Path) {
 Invoke-RestMethod -Uri "$($state.url)/api/cut/$Path" -Headers @{'X-Cut-Token'=$state.token} -MaximumRedirection 0 -TimeoutSec 20
}
$listen = Get-CutSoundStatus 'sfx/listener'
$woosh = Get-CutSoundStatus 'sfx/woosh'
$library = Get-CutSoundStatus 'music?kind=%E9%9F%B3%E6%95%88&page=1&size=1'
[pscustomobject]@{LocalAPI=$state.url;Listener=$listen.available;Woosh=$woosh.available;LibraryItems=$library.total}
