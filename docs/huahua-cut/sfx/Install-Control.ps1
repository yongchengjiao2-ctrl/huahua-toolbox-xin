param([Parameter(Mandatory)][string]$Build,[Parameter(Mandatory)][string]$Model,[string]$WooshRoot)
$ErrorActionPreference='Stop'
$Build=(Resolve-Path $Build).Path
if(!(Test-Path "$Build/cut-control.exe")){throw '请先编译 cut-control'}
$desktop=[Environment]::GetFolderPath('DesktopDirectory')
$shell=New-Object -ComObject WScript.Shell
$entries=@{'花花模型管控'='Admin';'花花剪辑 · 免扣费联调'='Preview'}
foreach($name in $entries.Keys){
 $path=Join-Path $desktop "$name.lnk"
 if((Test-Path $path) -and $shell.CreateShortcut($path).Arguments -notlike '*HuahuaCut*Start-Control.ps1*'){throw "存在其他快捷方式 $name"}
}
$dest=& "$PSScriptRoot/Install-SoundBuild.ps1" -Build $Build -Model $Model -WooshRoot $WooshRoot
Copy-Item -LiteralPath "$Build/cut-control.exe","$PSScriptRoot/Start-Control.ps1" -Destination $dest
foreach($name in $entries.Keys){
 $link=$shell.CreateShortcut((Join-Path $desktop "$name.lnk"))
 $link.TargetPath=(Get-Command powershell.exe).Source
 $link.Arguments='-NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File "'+$dest+'\Start-Control.ps1" -Mode '+$entries[$name]
 $link.WorkingDirectory=$dest
 $link.IconLocation="$dest\HuahuaCut.exe,0"
 $link.Save()
}
Write-Output $dest
