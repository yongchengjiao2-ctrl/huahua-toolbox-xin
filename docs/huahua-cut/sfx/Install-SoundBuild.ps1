param(
 [Parameter(Mandatory)][string]$Build,
 [Parameter(Mandatory)][string]$Model,
 [string]$WooshRoot,
 [string]$LxMusicExe,
 [switch]$BundleLX,
 [string]$Python = (Get-Command python.exe).Source
)
$ErrorActionPreference = 'Stop'
$source = (Resolve-Path "$PSScriptRoot/../../../services/core-engine/internal/cut").Path
$Build = (Resolve-Path $Build).Path
foreach($item in 'cut-ui/index.html','HuahuaCut.exe','HuahuaCut.exe.config','cut-engine.exe','Microsoft.Web.WebView2.Core.dll','Microsoft.Web.WebView2.WinForms.dll','WebView2Loader.dll'){
 if(!(Test-Path "$Build/$item" -PathType Leaf)){throw "缺少 $item"}
}
& $Python -B -c "import numpy, onnxruntime as ort,sys; ort.InferenceSession(sys.argv[1],providers=['CPUExecutionProvider'])" $Model
if($LASTEXITCODE){throw '听音环境不可用'}
Get-Command ffmpeg.exe,ffprobe.exe | Out-Null
$root = Join-Path $env:LOCALAPPDATA 'Programs/HuahuaCut'
$dest = Join-Path $root ('sound-' + (Get-Date -Format yyyyMMdd-HHmmss))
$desktop = [Environment]::GetFolderPath('DesktopDirectory')
$shortcut = Join-Path $desktop '花花剪辑.lnk'
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut($shortcut)
if((Test-Path $shortcut) -and !$link.TargetPath.StartsWith("$root\sound-",[StringComparison]::OrdinalIgnoreCase)){
 throw '桌面已有其他版本的同名快捷方式，保留原文件'
}
New-Item -ItemType Directory -Path $dest | Out-Null
foreach($file in 'HuahuaCut.exe','HuahuaCut.exe.config','cut-engine.exe','Microsoft.Web.WebView2.Core.dll','Microsoft.Web.WebView2.WinForms.dll','WebView2Loader.dll'){
 Copy-Item -LiteralPath "$Build/$file" -Destination $dest
}
Copy-Item -LiteralPath "$Build/cut-ui" -Destination $dest -Recurse
$tools = "$dest/sound-tools"
New-Item -ItemType Directory -Path "$tools/model","$tools/listener","$tools/woosh" -Force | Out-Null
Copy-Item -LiteralPath $Model -Destination "$tools/model/yamnet.onnx"
Copy-Item -LiteralPath "$source/listener/listen.py","$source/listener/labels.py" -Destination "$tools/listener"
Copy-Item -LiteralPath "$source/woosh/run.py" -Destination "$tools/woosh"
[IO.File]::WriteAllText("$tools/python.txt",(Resolve-Path $Python).Path)
if($WooshRoot){[IO.File]::WriteAllText("$tools/woosh-root.txt",(Resolve-Path $WooshRoot).Path)}
if($LxMusicExe){
 $file=Get-Item -LiteralPath $LxMusicExe
 if($file.Name -ne 'lx-music-desktop.exe' -or $file.PSIsContainer){throw '请选择洛雪客户端程序'}
 if($BundleLX){
   # Patch only the new private copy. Leave the toolbox installation intact.
   $player=Join-Path $dest 'lx-music'
   New-Item -ItemType Directory -Path $player | Out-Null
   Get-ChildItem -LiteralPath $file.DirectoryName | Where-Object { $_.Name -notin 'portable','LxDatas','userData' } | Copy-Item -Destination $player -Recurse
   $download=Join-Path $player 'huahua-download.cjs'
   $js=[IO.File]::ReadAllText($download)
   $hook=[IO.File]::ReadAllText("$PSScriptRoot/lx-folder.cjs")
   $pattern="defaultPath:path.join(app.getPath('downloads'),"
   if(!$js.Contains($pattern)){throw '当前洛雪版本不支持指定默认保存位置'}
   [IO.File]::WriteAllText($download,$js.Replace($pattern,'defaultPath:path.join(cutDownloads(app),') + [Environment]::NewLine + $hook)
   $file=Get-Item -LiteralPath (Join-Path $player 'lx-music-desktop.exe')
 }
 [IO.File]::WriteAllText("$dest/runtime-links.json",(@{'lx-music'=$file.FullName}|ConvertTo-Json))
}
$link.TargetPath = "$dest\HuahuaCut.exe"
$link.WorkingDirectory = $dest
$link.IconLocation = "$dest\HuahuaCut.exe,0"
$link.Save()
Write-Output $dest
