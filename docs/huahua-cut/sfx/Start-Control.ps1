param([ValidateSet('Admin','Preview','Start')][string]$Mode='Admin')
$ErrorActionPreference='Stop'
$root=Join-Path $env:LOCALAPPDATA 'HuahuaCutControl'
$bin=Join-Path $PSScriptRoot 'cut-control.exe'
$state=Join-Path $root 'control.json'
function Read-ControlState {
 try {
  $s=Get-Content -LiteralPath $state -Raw -Encoding utf8|ConvertFrom-Json
  if ($s.url -notmatch '^http://127\.0\.0\.1:[0-9]+$' -or $s.admin -notmatch '^[a-f0-9]{64}$' -or $s.user -notmatch '^[a-f0-9]{64}$') {return}
  if ((Get-Process -Id $s.pid -ErrorAction Stop).Path -ne $bin){return}
  $r=Invoke-RestMethod -Uri "$($s.url)/api/v1/cut/admin/connectors" -Headers @{Authorization="Bearer $($s.admin)"} -MaximumRedirection 0 -TimeoutSec 3
  if($r.preview -eq $true){return $s}
 } catch {}
}
$guard=New-Object Threading.Mutex($false,'Local\HuahuaCutControlStart')
try {
 if(!$guard.WaitOne(15000)){throw '后台启动超时'}
 $s=Read-ControlState
 if(!$s){
  New-Item -ItemType Directory -Force -Path $root|Out-Null
  $p=Start-Process -FilePath $bin -WorkingDirectory $PSScriptRoot -ArgumentList ('--data "' + $root + '"') -WindowStyle Hidden -PassThru
  for($i=0;$i -lt 60 -and !$s;$i++){
   Start-Sleep -Milliseconds 150
   if($p.HasExited){throw '后台服务启动失败'}
   $s=Read-ControlState
  }
 }
 if(!$s){throw '未取得模拟网关状态'}
} finally {
 $guard.ReleaseMutex()
 $guard.Dispose()
}
if($Mode -eq 'Admin'){
 Start-Process -FilePath "$($s.url)/admin-ui/#token=$($s.admin)"
} elseif($Mode -eq 'Preview'){
 $env:HUAHUA_CUT_DATA_DIR=Join-Path $root 'preview-editor'
 $env:HUAHUA_CUT_CLOUD_URL=$s.url
 $env:HUAHUA_CUT_CLOUD_TOKEN=$s.user
 $env:HUAHUA_CUT_PREVIEW='1'
 Start-Process -FilePath (Join-Path $PSScriptRoot 'HuahuaCut.exe') -WorkingDirectory $PSScriptRoot
} else {Write-Output $s.url}
