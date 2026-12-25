$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$setupExe = Join-Path $root "build\dist\HuahuaToolbox-Setup-x64.exe"
$stagePayloadZip = Join-Path $root "build\stage\payload.zip"

if (-not (Test-Path $setupExe)) {
    throw "未找到安装包 $setupExe，请先运行 .\packaging\build-installer.ps1"
}
if (-not (Test-Path $stagePayloadZip)) {
    throw "未找到构建载荷 $stagePayloadZip，请先运行 .\packaging\build-installer.ps1"
}

function Inspect-PeBinaryMetadata {
    param([Parameter(Mandatory = $true)][string]$FilePath)
    $bytes = [System.IO.File]::ReadAllBytes($FilePath)
    if ($bytes.Length -lt 256 -or $bytes[0] -ne 0x4D -or $bytes[1] -ne 0x5A) {
        throw "非法 PE 文件: $FilePath"
    }
    $peOffset = [BitConverter]::ToInt32($bytes, 0x3C)
    $peSig = [BitConverter]::ToUInt32($bytes, $peOffset)
    if ($peSig -ne 0x00004550) {
        throw "缺少 PE 签名: $FilePath"
    }
    $machine = [BitConverter]::ToUInt16($bytes, $peOffset + 4)
    $numSections = [BitConverter]::ToUInt16($bytes, $peOffset + 6)
    $optSize = [BitConverter]::ToUInt16($bytes, $peOffset + 20)
    $optOffset = $peOffset + 24
    $magic = [BitConverter]::ToUInt16($bytes, $optOffset)

    $dataDirOffset = if ($magic -eq 0x020B) { $optOffset + 112 } else { $optOffset + 96 }
    $importRva = [BitConverter]::ToUInt32($bytes, $dataDirOffset + 8)
    $clrRva = [BitConverter]::ToUInt32($bytes, $dataDirOffset + 112)

    $secTableOffset = $optOffset + $optSize
    $sections = @()
    for ($i = 0; $i -lt $numSections; $i++) {
        $sOff = $secTableOffset + ($i * 40)
        $sections += [PSCustomObject]@{
            VirtualSize     = [BitConverter]::ToUInt32($bytes, $sOff + 8)
            VirtualAddress  = [BitConverter]::ToUInt32($bytes, $sOff + 12)
            SizeOfRawData   = [BitConverter]::ToUInt32($bytes, $sOff + 16)
            PointerToRawData = [BitConverter]::ToUInt32($bytes, $sOff + 20)
        }
    }

    $rvaToOffset = {
        param([uint32]$Rva)
        foreach ($sec in $sections) {
            $span = [Math]::Max($sec.VirtualSize, $sec.SizeOfRawData)
            if ($Rva -ge $sec.VirtualAddress -and $Rva -lt ($sec.VirtualAddress + $span)) {
                return [int]($sec.PointerToRawData + ($Rva - $sec.VirtualAddress))
            }
        }
        return -1
    }

    $imports = New-Object System.Collections.Generic.List[string]
    if ($importRva -gt 0) {
        $impOff = & $rvaToOffset $importRva
        while ($impOff -ge 0 -and ($impOff + 20) -le $bytes.Length) {
            $nameRva = [BitConverter]::ToUInt32($bytes, $impOff + 12)
            $ftRva = [BitConverter]::ToUInt32($bytes, $impOff + 16)
            if ($nameRva -eq 0 -and $ftRva -eq 0) { break }
            if ($nameRva -gt 0) {
                $nameOff = & $rvaToOffset $nameRva
                if ($nameOff -ge 0) {
                    $end = $nameOff
                    while ($end -lt $bytes.Length -and $bytes[$end] -ne 0) { $end++ }
                    $dllName = [System.Text.Encoding]::ASCII.GetString($bytes, $nameOff, ($end - $nameOff))
                    $imports.Add($dllName)
                }
            }
            $impOff += 20
        }
    }

    $clrVersion = ""
    if ($clrRva -gt 0) {
        $clrOff = & $rvaToOffset $clrRva
        if ($clrOff -ge 0 -and ($clrOff + 16) -le $bytes.Length) {
            $metaRva = [BitConverter]::ToUInt32($bytes, $clrOff + 8)
            $metaOff = & $rvaToOffset $metaRva
            if ($metaOff -ge 0 -and ($metaOff + 20) -le $bytes.Length) {
                $bsjb = [BitConverter]::ToUInt32($bytes, $metaOff)
                if ($bsjb -eq 0x424A5342) {
                    $verLen = [BitConverter]::ToInt32($bytes, $metaOff + 12)
                    if ($verLen -gt 0 -and $verLen -lt 64) {
                        $clrVersion = [System.Text.Encoding]::ASCII.GetString($bytes, $metaOff + 16, $verLen).Trim([char]0)
                    }
                }
            }
        }
    }

    return [PSCustomObject]@{
        MachineHex = ("0x{0:X4}" -f $machine)
        MagicHex   = ("0x{0:X4}" -f $magic)
        IsManaged  = ($clrRva -gt 0)
        ClrVersion = $clrVersion
        Imports    = $imports.ToArray()
    }
}

$smokeRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("HuahuaM9Smoke_" + [Guid]::NewGuid().ToString("N").Substring(0, 8))
$corruptInstallDir = Join-Path $smokeRoot "corrupt-target"
$installDir = Join-Path $smokeRoot "clean-pc-install"
$cleanUserHome = Join-Path $smokeRoot "clean-user-profile"
$cleanAppData = Join-Path $cleanUserHome "AppData\Roaming"
$cleanLocalAppData = Join-Path $cleanUserHome "AppData\Local"
$cleanHuahuaDataDir = Join-Path $cleanLocalAppData "HuahuaToolboxV6"
$cleanNoWv2DataDir = Join-Path $cleanLocalAppData "HuahuaToolboxV6_NoWv2"
$regPath = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\HuahuaToolboxV6"

# Backup any pre-existing user Uninstall registry entry so smoke test leaves developer machine clean
$savedRegProps = $null
if (Test-Path $regPath) {
    $savedRegProps = Get-ItemProperty -Path $regPath
}

Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
Add-Type -AssemblyName System.Drawing

# Save host env vars before running isolated clean-PC child tests
$savedEnv = @{
    USERPROFILE           = $env:USERPROFILE
    APPDATA               = $env:APPDATA
    LOCALAPPDATA          = $env:LOCALAPPDATA
    HUAHUA_DATA_DIR       = $env:HUAHUA_DATA_DIR
    HUAHUA_PLUGINS_DIR    = $env:HUAHUA_PLUGINS_DIR
    HUAHUA_EXTRA_PLUGIN_DIR = $env:HUAHUA_EXTRA_PLUGIN_DIR
    YINGCE_PLUGIN_REPO_DIR  = $env:YINGCE_PLUGIN_REPO_DIR
}

try {
    New-Item -ItemType Directory -Force -Path $smokeRoot, $cleanUserHome, $cleanAppData, $cleanLocalAppData, $cleanHuahuaDataDir, $cleanNoWv2DataDir | Out-Null
    $sentinelUserDataFile = Join-Path $cleanHuahuaDataDir "m9_cleanpc_userdata_sentinel.txt"
    [System.IO.File]::WriteAllText($sentinelUserDataFile, "KEEP_USER_CANVAS_CHAT_LEDGER_SAFE")

    Write-Host "=== [Smoke 1/7] 验证损坏哈希载荷包自动熔断拒装 ===" -ForegroundColor Cyan
    $corruptZip = Join-Path $smokeRoot "corrupt-payload.zip"
    Copy-Item $stagePayloadZip $corruptZip -Force
    $zip = [System.IO.Compression.ZipFile]::Open($corruptZip, [System.IO.Compression.ZipArchiveMode]::Update)
    try {
        $cssEntry = $zip.Entries | Where-Object { $_.FullName.Replace('\', '/') -eq "ui/app.css" } | Select-Object -First 1
        if ($null -eq $cssEntry) { throw "payload.zip 缺少 ui/app.css" }
        $stream = $cssEntry.Open()
        try {
            $stream.Position = 0
            $stream.WriteByte(0x2F)
            $stream.WriteByte(0x2A)
        } finally {
            $stream.Dispose()
        }
    } finally {
        $zip.Dispose()
    }

    $badProc = Start-Process -FilePath $setupExe -ArgumentList @("--silent", "--install-dir", "`"$corruptInstallDir`"", "--payload-zip", "`"$corruptZip`"") -Wait -PassThru -NoNewWindow
    if ($badProc.ExitCode -eq 0) {
        throw "严重错误：哈希损坏的安装载荷未被 Setup.exe 拒绝！"
    }
    if (Test-Path $corruptInstallDir) {
        $leaked = @(Get-ChildItem $corruptInstallDir -Recurse -File)
        if ($leaked.Count -gt 0) {
            throw "严重错误：坏包熔断后仍在目标目录写入了文件！"
        }
    }
    Write-Host "  ✓ 坏包已被 Setup.exe 立即拦截中止 (ExitCode=$($badProc.ExitCode))，目标目录零污染" -ForegroundColor Green

    Write-Host "=== [Smoke 2/7] 纯净隔离用户环境静默安装 (--silent --install-dir) 与零外部运行时 PE/CLR 审计 ===" -ForegroundColor Cyan
    $cleanDesktop = Join-Path $cleanUserHome "Desktop"
    $cleanStartMenuPrograms = Join-Path $cleanAppData "Microsoft\Windows\Start Menu\Programs"
    New-Item -ItemType Directory -Force -Path $cleanDesktop, $cleanStartMenuPrograms | Out-Null

    $env:USERPROFILE = $cleanUserHome
    $env:APPDATA = $cleanAppData
    $env:LOCALAPPDATA = $cleanLocalAppData
    $env:HUAHUA_DATA_DIR = $cleanHuahuaDataDir
    $env:HUAHUA_PLUGINS_DIR = ""
    $env:HUAHUA_EXTRA_PLUGIN_DIR = ""
    $env:YINGCE_PLUGIN_REPO_DIR = ""

    $desktopDir = [Environment]::GetFolderPath([Environment+SpecialFolder]::DesktopDirectory)
    $desktopShortcutPath = if ($desktopDir) { Join-Path $desktopDir "花花工具箱.lnk" } else { "" }
    $hadPreexistingDesktopShortcut = ($desktopShortcutPath -and (Test-Path $desktopShortcutPath))
    $legacyDesktopLnk = if ($desktopDir) { Join-Path $desktopDir "花花的工具箱 v6.0.lnk" } else { "" }
    $legacyDesktopLnkExistedBefore = ($legacyDesktopLnk -and (Test-Path $legacyDesktopLnk))
    $programsDir = [Environment]::GetFolderPath([Environment+SpecialFolder]::Programs)
    $startMenuGroupDir = if ($programsDir) { Join-Path $programsDir "花花工具箱" } else { "" }
    $startMenuShortcutPath = if ($startMenuGroupDir) { Join-Path $startMenuGroupDir "花花工具箱.lnk" } else { "" }
    $installArgs = @("--silent", "--install-dir", $installDir)
    if (-not $hadPreexistingDesktopShortcut) {
        $installArgs += "--with-shortcuts"
    }

    $installOut = & $setupExe @installArgs 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0) {
        throw "首次静默安装失败: $installOut"
    }
    Write-Host "  $($installOut.Trim())"

    if (-not $desktopShortcutPath -or -not (Test-Path $desktopShortcutPath)) {
        throw "未创建预期桌面快捷方式: $desktopShortcutPath (desktopDir=$desktopDir)"
    }
    $wsh = New-Object -ComObject WScript.Shell
    $sc = $wsh.CreateShortcut($desktopShortcutPath)
    $expectedTarget = Join-Path $installDir "HuahuaToolbox.exe"
    if ($sc.TargetPath -ine $expectedTarget) {
        throw "桌面快捷方式目标路径不匹配: expected=$expectedTarget actual=$($sc.TargetPath)"
    }
    if (-not $startMenuShortcutPath -or -not (Test-Path $startMenuShortcutPath)) {
        throw "未创建预期开始菜单快捷方式: $startMenuShortcutPath"
    }
    if (-not $legacyDesktopLnkExistedBefore -and $legacyDesktopLnk -and (Test-Path $legacyDesktopLnk)) {
        throw "不应再创建旧版带 6.0 标注的快捷方式: $legacyDesktopLnk"
    }
    Write-Host "  ✓ 桌面与开始菜单快捷方式名称及目标路径校验通过: 花花工具箱.lnk -> HuahuaToolbox.exe (零 6.0 标注)" -ForegroundColor Green

    # Assert ZERO .NET 10 / Core runtimeconfig.json or deps.json!
    if (Test-Path (Join-Path $installDir "HuahuaToolbox.runtimeconfig.json")) {
        throw "致命跨机阻断残留：安装目录仍存在 HuahuaToolbox.runtimeconfig.json！"
    }
    $anyRuntimeCfg = @(Get-ChildItem -Path $installDir -Filter "*.runtimeconfig.json" -Recurse)
    if ($anyRuntimeCfg.Count -gt 0) {
        throw "安装目录存在外部 .NET 运行时依赖配置: $($anyRuntimeCfg.FullName -join ', ')"
    }
    foreach ($forbiddenHeavy in @("drama-roughcut", "tts", "tts2-runtime", "yingce", "lx-music", "vsr-host", "arcade", "piik", "libvlc")) {
        if ((Test-Path (Join-Path $installDir $forbiddenHeavy)) -or (Test-Path (Join-Path (Join-Path $installDir "tools") $forbiddenHeavy))) {
            throw "安装包体积违规：安装目录不应内置多 GB 外置目录 '$forbiddenHeavy'！"
        }
    }

    # Verify dual-path WebView2 DLLs, HuahuaFilm.exe, LibVLCSharp bindings, lightweight tool plugins & official Warm Focus UI bundle
    foreach ($reqFile in @(
        "Microsoft.Web.WebView2.Core.dll",
        "Microsoft.Web.WebView2.WinForms.dll",
        "WebView2Loader.dll",
        "x64\WebView2Loader.dll",
        "HuahuaFilm.exe",
        "HuahuaFilm.exe.config",
        "LibVLCSharp.dll",
        "LibVLCSharp.WinForms.dll",
        "System.Memory.dll",
        "System.Buffers.dll",
        "System.Numerics.Vectors.dll",
        "System.Runtime.CompilerServices.Unsafe.dll",
        "tools\831-extension\manifest.json",
        "tools\huahua-film\sources.json",
        "tools\huahua-film\index.html",
        "tools\huahua-film\film.js",
        "tools\huahua-film\film-ui.js",
        "tools\huahua-film\film.css",
        "tools\yingce-host\host-v3.cjs",
        "花花画布.exe",
        "tools\yingce-engine\yingce-engine.exe",
        "tools\yingce-engine\agent-runtime\pi\agent-runtime.mjs",
        "tools\yingce-engine\node\node.exe",
        "third_party\open-ai-canvas\LICENSE",
        "third_party\open-ai-canvas\NOTICE",
        "ui\yingce-canvas\index.html",
        "tools\tts-patches\webui.py",
        "tools\jianying-draft-library\library.py",
        "tools\seedance-combat-prompt\SKILL.md",
        "tools\bgm-recommender\SKILL.md",
        "tools\ai-manga-assistant\manifest.json",
        "ui\index.html",
        "ui\app.js",
        "ui\app.css",
        "ui\m8.js",
        "ui\m8.css",
        "ui\m10_overseas.js",
        "ui\m10_overseas.css",
        "ui\brand\huahua-about-512.png",
        "ui\brand\huahua.ico"
    )) {
        if (-not (Test-Path (Join-Path $installDir $reqFile))) {
            throw "安装目录缺少关键文件: $reqFile"
        }
    }
    # Load from bytes so the installer smoke test does not lock the executable.
    $shellAssembly = [Reflection.Assembly]::Load([IO.File]::ReadAllBytes((Join-Path $installDir "HuahuaToolbox.exe")))
    $embedded = $shellAssembly.GetManifestResourceNames()
    foreach ($entry in @("Root_HuahuaFilm.exe", "Root_System.Memory.dll", "Root_LibVLCSharp.dll", "Root_WebView2Loader.dll", "Page_index.html", "Page_film.js")) {
        if ($embedded -notcontains "FilmBundle_$entry") { throw "桌面主程序缺少内置影视资源 $entry" }
    }
    $installedChunksDir = Join-Path $installDir "ui\chunks"
    if (-not (Test-Path $installedChunksDir) -or @(Get-ChildItem -Path $installedChunksDir -Filter "*.js" -File).Count -lt 10) {
        throw "安装目录缺少官方暖焦前端分包目录 ui\chunks\"
    }
    $installedIdxHtml = Get-Content -Path (Join-Path $installDir "ui\index.html") -Raw -Encoding UTF8
    if ($installedIdxHtml -notmatch "<title>花花工具箱</title>" -or $installedIdxHtml -match "6\.0|花花的工具箱") {
        throw "安装目录 ui\index.html 品牌标题不合规"
    }
    $installedUiJs = @(Get-ChildItem -Path (Join-Path $installDir "ui") -Filter "*.js" -Recurse -File | Where-Object { $_.FullName -notlike "*\assets\*" })
    $uiLeakHits = @(Select-String -Path $installedUiJs.FullName -Pattern "1组|2组|3组|4组|5组|6组|7组|8组|组长|副组长|资产统筹|v6\.0\.0|花花的工具箱")
    if ($uiLeakHits.Count -gt 0) {
        throw "安装目录 ui\*.js 存在未清理的小组/旧版文案残留: $($uiLeakHits[0].Filename):$($uiLeakHits[0].LineNumber)"
    }

    # Verify PE/CLR v4.0.30319 metadata on Setup.exe, HuahuaToolbox.exe, HuahuaFilm.exe, and Uninstall.exe
    foreach ($bin in @($setupExe, (Join-Path $installDir "HuahuaToolbox.exe"), (Join-Path $installDir "HuahuaFilm.exe"), (Join-Path $installDir "Uninstall.exe"))) {
        $ver = [System.Diagnostics.FileVersionInfo]::GetVersionInfo($bin)
        if (-not $ver.FileVersion.StartsWith("6.0.0")) {
            throw "二进制版本元数据不匹配 ($bin): $($ver.FileVersion)"
        }
        $ico = [System.Drawing.Icon]::ExtractAssociatedIcon($bin)
        if ($null -eq $ico -or $ico.Width -le 0) {
            throw "二进制未成功嵌入应用图标: $bin"
        }
        $ico.Dispose()

        $peMeta = Inspect-PeBinaryMetadata -FilePath $bin
        if (-not $peMeta.IsManaged -or $peMeta.ClrVersion -ne "v4.0.30319") {
            throw "托管程序 CLR 元数据不是 Windows 10/11 原生内置 v4.0.30319 ($bin): ClrVersion=$($peMeta.ClrVersion)"
        }
    }

    # Verify core-engine.exe is 100% pure static native x64 PE importing ONLY Windows OS system DLLs
    $engineExePath = Join-Path $installDir "core-engine.exe"
    $enginePe = Inspect-PeBinaryMetadata -FilePath $engineExePath
    if ($enginePe.MachineHex -ne "0x8664" -or $enginePe.IsManaged) {
        throw "core-engine.exe PE 架构异常: $($enginePe | ConvertTo-Json -Compress)"
    }
    $allowedWinSysDlls = @(
        "kernel32.dll", "advapi32.dll", "ws2_32.dll", "ntdll.dll", "crypt32.dll",
        "secur32.dll", "userenv.dll", "winmm.dll", "iphlpapi.dll", "dnsapi.dll",
        "shell32.dll", "user32.dll", "ole32.dll", "bcrypt.dll", "powrprof.dll"
    )
    foreach ($imp in $enginePe.Imports) {
        if ($imp.ToLowerInvariant() -notin $allowedWinSysDlls) {
            throw "core-engine.exe 引入了非系统自带外部 DLL 依赖: $imp"
        }
    }

    if (-not (Test-Path $regPath)) {
        throw "安装后未写入注册表卸载项: $regPath"
    }
    $regDisplayName = (Get-ItemProperty -Path $regPath -Name "DisplayName").DisplayName
    if ($regDisplayName -ne "花花工具箱") {
        throw "注册表 DisplayName 应统一为 '花花工具箱'，实际为: $regDisplayName"
    }
    Write-Host "  ✓ PE/CLR 审计通过：Setup/HuahuaToolbox/HuahuaFilm/Uninstall 均为原生 v4.0.30319，无 runtimeconfig.json；注册表显示名='花花工具箱'；core-engine 仅依赖系统 DLL ($($enginePe.Imports -join ', '))" -ForegroundColor Green

    Write-Host "=== [Smoke 3/7] 全量核对安装目录文件与权威清单 managed-files.sha256 ===" -ForegroundColor Cyan
    $installedManifestPath = Join-Path $installDir "managed-files.sha256"
    $manifestLines = Get-Content -Path $installedManifestPath -Encoding UTF8 | Where-Object { $_.Trim().Length -gt 0 }
    if ($manifestLines.Count -lt 130) {
        throw "受管清单条目数偏少（应包含前端与 100+ 插件清单），实际: $($manifestLines.Count)"
    }
    foreach ($line in $manifestLines) {
        $expectedSha = $line.Substring(0, 64).ToLowerInvariant()
        $relPath = $line.Substring(64).Trim()
        $diskFile = Join-Path $installDir ($relPath.Replace('/', '\'))
        if (-not (Test-Path $diskFile)) {
            throw "受管清单声明的文件未释放: $relPath"
        }
        $actualSha = (Get-FileHash -Path $diskFile -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actualSha -ne $expectedSha) {
            throw "文件 SHA-256 不一致: $relPath 期望=$expectedSha 实际=$actualSha"
        }
    }
    Write-Host "  ✓ $($manifestLines.Count) 项受管程序与内置插件文件 SHA-256 100% 一致" -ForegroundColor Green

    Write-Host "=== [Smoke 4/7] 在全新隔离用户环境下真实启动已安装的 HuahuaToolbox.exe 桌面壳 ===" -ForegroundColor Cyan
    $installedShellExe = Join-Path $installDir "HuahuaToolbox.exe"
    $shellRuntimeJsonPath = Join-Path $cleanHuahuaDataDir "shell-runtime.json"
    if (Test-Path $shellRuntimeJsonPath) { Remove-Item $shellRuntimeJsonPath -Force }

    $shellProc = Start-Process -FilePath $installedShellExe -WorkingDirectory $installDir -PassThru
    $spawnedEnginePid = 0
    try {
        for ($w = 0; $w -lt 80; $w++) {
            if ($shellProc.HasExited) {
                throw "HuahuaToolbox.exe 启动后异常提前退出 (ExitCode=$($shellProc.ExitCode))！"
            }
            if (Test-Path $shellRuntimeJsonPath) { break }
            Start-Sleep -Milliseconds 150
        }
        if (-not (Test-Path $shellRuntimeJsonPath)) {
            throw "HuahuaToolbox.exe 未在超时时间内完成本机微内核握手并生成 shell-runtime.json"
        }

        $rtInfo = Get-Content -Path $shellRuntimeJsonPath -Raw -Encoding UTF8 | ConvertFrom-Json
        $spawnedEnginePid = [int]$rtInfo.enginePid
        $origin = "$($rtInfo.origin)"
        if ([string]::IsNullOrWhiteSpace($origin) -or $spawnedEnginePid -le 0) {
            throw "shell-runtime.json 握手字段不完整: $($rtInfo | ConvertTo-Json -Compress)"
        }

        $homeResp = Invoke-WebRequest -Uri "$origin/" -UseBasicParsing -TimeoutSec 5
        if ($homeResp.StatusCode -ne 200 -or $homeResp.Content -notmatch "<title>花花工具箱</title>") {
            throw "工作台首页 HTML 返回异常: StatusCode=$($homeResp.StatusCode)"
        }
        foreach ($uiAssetPath in @("/app.js", "/app.css", "/m8.js", "/m10_overseas.js", "/brand/huahua-about-512.png")) {
            $assetResp = Invoke-WebRequest -Uri "$origin$uiAssetPath" -UseBasicParsing -TimeoutSec 5
            if ($assetResp.StatusCode -ne 200 -or $assetResp.RawContentLength -le 0) {
                throw "官方暖焦前端静态资源返回异常: $uiAssetPath StatusCode=$($assetResp.StatusCode)"
            }
        }
        $health = Invoke-RestMethod -Uri "$origin/api/v1/health" -Method Get -TimeoutSec 5
        if (-not $health.ok -or $health.version -ne "6.0.0") {
            throw "健康探针返回异常: $($health | ConvertTo-Json -Compress)"
        }
        $cat = Invoke-RestMethod -Uri "$origin/api/v1/catalog/tools" -Method Get -TimeoutSec 5
        if ($cat.tools.Count -ne 45) {
            throw "工具注册数量不等于 45，实际为: $($cat.tools.Count)"
        }
        $hasOverseasTool = ($cat.tools | Where-Object { $_.id -eq "overseas-drama-ranking" } | Measure-Object).Count -gt 0
        if (-not $hasOverseasTool) {
            throw "工具目录未包含 overseas-drama-ranking (M10 海外剧榜单分析)"
        }
        $hasSkillHubTool = ($cat.tools | Where-Object { $_.id -eq "skill-hub" } | Measure-Object).Count -gt 0
        if (-not $hasSkillHubTool) {
            throw "工具目录未包含 skill-hub (M14 Skill 技能库与流程规范)"
        }
        $m10Analytics = Invoke-RestMethod -Uri "$origin/api/v1/overseas-ranking/analytics" -Method Get -TimeoutSec 5
        if (-not $m10Analytics.summary -or $m10Analytics.summary.totalShows -lt 1) {
            throw "M10 海外剧榜单四维分析返回异常"
        }
        $portalResp = Invoke-WebRequest -Uri "$origin/portal" -UseBasicParsing -TimeoutSec 5
        if ($portalResp.StatusCode -ne 200) {
            throw "M11 网页门户 /portal 返回异常: StatusCode=$($portalResp.StatusCode)"
        }
        $websiteResp = Invoke-WebRequest -Uri "$origin/website/" -UseBasicParsing -TimeoutSec 5
        if ($websiteResp.StatusCode -ne 200 -or $websiteResp.Content -notmatch "金渐层") {
            throw "M26 金渐层官网 /website/ 返回异常: StatusCode=$($websiteResp.StatusCode)"
        }
        $pubMatResp = Invoke-RestMethod -Uri "$origin/api/v1/entitlement/public-matrix" -Method Get -TimeoutSec 5
        if (-not $pubMatResp.ok -or $pubMatResp.totalFeatures -lt 45) {
            throw "M25 公开目录策略 /api/v1/entitlement/public-matrix 返回异常"
        }
        $dramaDash = Invoke-RestMethod -Uri "$origin/api/v1/drama-intel/dashboard" -Method Get -TimeoutSec 5
        if (-not $dramaDash.ok -or $dramaDash.brand -ne "花花工具箱") {
            throw "M32A 短剧情报大盘 /api/v1/drama-intel/dashboard 返回异常: $($dramaDash | ConvertTo-Json -Compress)"
        }
        $rtStatus = Invoke-RestMethod -Uri "$origin/api/v1/runtimes/status" -Method Get -TimeoutSec 5
        if (-not $rtStatus.ok -or -not $rtStatus.status.components.yingce -or -not $rtStatus.status.components.libvlc) {
            throw "M29 运行库状态 /api/v1/runtimes/status 缺少 yingce/libvlc 项"
        }
        $pluginsResp = Invoke-RestMethod -Uri "$origin/api/v1/yingce/plugins" -Method Get -TimeoutSec 5
        if ($pluginsResp.plugins.Count -lt 100) {
            throw "纯净隔离环境下内置影策插件不足 100 项，实际加载: $($pluginsResp.plugins.Count)"
        }
        $roomsResp = Invoke-RestMethod -Uri "$origin/api/v1/collab/rooms" -Method Get -TimeoutSec 5
        $mainRoom = $roomsResp.rooms | Select-Object -First 1
        if ($mainRoom.yingceBound.sourceRepoPath -match "^[A-Za-z]:\\") {
            throw "协作房间仍残留宿主机盘符路径: $($mainRoom.yingceBound.sourceRepoPath)"
        }
        # Wave 2 live micro-kernel route smoke checks (R5 / R6 / R7 / R8)
        $w2EditEnv = Invoke-RestMethod -Uri "$origin/api/v1/editing/tools/env" -Method Get -TimeoutSec 5
        if (-not $w2EditEnv.ok) { throw "Wave2 R5 /api/v1/editing/tools/env 返回异常" }
        $w2Combat = Invoke-RestMethod -Uri "$origin/api/v1/creation/skills/combat/library" -Method Get -TimeoutSec 5
        if (-not $w2Combat.available -or $w2Combat.fileCount -lt 20) { throw "Wave2 R6 战斗 Skill 库未随安装包就绪: $($w2Combat | ConvertTo-Json -Compress)" }
        $w2Bgm = Invoke-RestMethod -Uri "$origin/api/v1/creation/skills/bgm/library" -Method Get -TimeoutSec 5
        if (-not $w2Bgm.available -or $w2Bgm.fileCount -lt 30) { throw "Wave2 R6 BGM Skill 库未随安装包就绪: $($w2Bgm | ConvertTo-Json -Compress)" }
        $w2Manga = Invoke-RestMethod -Uri "$origin/api/v1/creation/manga/extension-status" -Method Get -TimeoutSec 5
        if (-not $w2Manga.available -or $w2Manga.fileCount -lt 20) { throw "Wave2 R6 AI 漫剧扩展未随安装包就绪: $($w2Manga | ConvertTo-Json -Compress)" }
        $w2Leave = Invoke-RestMethod -Uri "$origin/api/v1/studio/leave-reminder" -Method Get -TimeoutSec 5
        if ($w2Leave.config.autoShutdown -ne $false) { throw "Wave2 R7 下班提醒安全红线异常: autoShutdown 必须默认 false" }
        $w2Pets = Invoke-RestMethod -Uri "$origin/api/v1/ecosystem/pets/library?limit=5" -Method Get -TimeoutSec 5
        if (-not $w2Pets.characters) { throw "Wave2 R8 /api/v1/ecosystem/pets/library 返回异常" }
        $w2Arcade = Invoke-RestMethod -Uri "$origin/api/v1/ecosystem/arcade/catalog" -Method Get -TimeoutSec 5
        if (-not $w2Arcade.games) { throw "Wave2 R8 /api/v1/ecosystem/arcade/catalog 返回异常" }
        $w2Piik = Invoke-RestMethod -Uri "$origin/api/v1/ecosystem/piik/lan/status" -Method Get -TimeoutSec 5
        if (-not $w2Piik.ok) { throw "Wave2 R8 /api/v1/ecosystem/piik/lan/status 返回异常" }

        # Gracefully close HuahuaToolbox.exe and verify child core-engine.exe exits automatically (--watch-stdin)
        $null = $shellProc.CloseMainWindow()
        if (-not $shellProc.WaitForExit(4000)) {
            $shellProc.Kill()
            $shellProc.WaitForExit(2000)
        }
        for ($ew = 0; $ew -lt 30; $ew++) {
            $ep = Get-Process -Id $spawnedEnginePid -ErrorAction SilentlyContinue
            if ($null -eq $ep) { break }
            Start-Sleep -Milliseconds 100
        }
        if ($null -ne (Get-Process -Id $spawnedEnginePid -ErrorAction SilentlyContinue)) {
            throw "关闭 HuahuaToolbox.exe 后子进程 core-engine.exe (PID=$spawnedEnginePid) 未自动退出！"
        }
        Write-Host "  ✓ 实机启动 HuahuaToolbox.exe 验证通过：CLR=$($rtInfo.clrRuntimeVersion), 首页200 OK, 45项工具(含M10海外榜单BI、M14 Skill技能库 & M11门户), $($pluginsResp.plugins.Count)项内置插件, 机器码=$($rtInfo.machineId)，关闭窗口后微内核零残留退出！" -ForegroundColor Green
    } finally {
        if (-not $shellProc.HasExited) {
            try { $shellProc.Kill() } catch { }
        }
        $shellProc.Dispose()
        if ($spawnedEnginePid -gt 0) {
            $leftover = Get-Process -Id $spawnedEnginePid -ErrorAction SilentlyContinue
            if ($leftover) { try { $leftover.Kill() } catch { } }
        }
    }

    Write-Host "=== [Smoke 5/7] 模拟无 WebView2 精简版系统 (--simulate-no-webview2) 验证零崩溃双按钮兜底向导 ===" -ForegroundColor Cyan
    $env:HUAHUA_DATA_DIR = $cleanNoWv2DataDir
    $noWv2RuntimeJson = Join-Path $cleanNoWv2DataDir "shell-runtime.json"
    $noWv2Proc = Start-Process -FilePath $installedShellExe -ArgumentList "--simulate-no-webview2" -WorkingDirectory $installDir -PassThru
    $noWv2EnginePid = 0
    try {
        for ($w = 0; $w -lt 60; $w++) {
            if ($noWv2Proc.HasExited) {
                throw "缺失 WebView2 模拟模式下 HuahuaToolbox.exe 发生崩溃退出！"
            }
            if (Test-Path $noWv2RuntimeJson) { break }
            Start-Sleep -Milliseconds 150
        }
        if (-not (Test-Path $noWv2RuntimeJson)) {
            throw "缺失 WebView2 模拟模式下未生成 shell-runtime.json"
        }
        $noWv2Info = Get-Content -Path $noWv2RuntimeJson -Raw -Encoding UTF8 | ConvertFrom-Json
        $noWv2EnginePid = [int]$noWv2Info.enginePid
        if ($noWv2Info.webview2Available -ne $false) {
            throw "期望 webview2Available=false，实际: $($noWv2Info | ConvertTo-Json -Compress)"
        }
        $fallbackHealth = Invoke-RestMethod -Uri "$($noWv2Info.origin)/api/v1/health" -Method Get -TimeoutSec 5
        if (-not $fallbackHealth.ok) {
            throw "缺失 WebView2 兜底模式下本机微内核不可访问"
        }
        $null = $noWv2Proc.CloseMainWindow()
        if (-not $noWv2Proc.WaitForExit(4000)) {
            $noWv2Proc.Kill()
            $noWv2Proc.WaitForExit(2000)
        }
        Write-Host "  ✓ 精简版无 WebView2 系统兜底验证通过：窗口零崩溃保持守护，浏览器直连 $($noWv2Info.origin) 100% 可用！" -ForegroundColor Green
    } finally {
        $env:HUAHUA_DATA_DIR = $cleanHuahuaDataDir
        if (-not $noWv2Proc.HasExited) { try { $noWv2Proc.Kill() } catch { } }
        $noWv2Proc.Dispose()
        if ($noWv2EnginePid -gt 0) {
            $ep2 = Get-Process -Id $noWv2EnginePid -ErrorAction SilentlyContinue
            if ($ep2) { try { $ep2.Kill() } catch { } }
        }
    }

    Write-Host "=== [Smoke 6/7] 植入自定义文件 + 废弃旧文件 + 手工修改旧文件 -> 执行二次增量覆盖升级 ===" -ForegroundColor Cyan
    $customNoteFile = Join-Path $installDir "my-custom-notes.txt"
    $customDraftDir = Join-Path $installDir "custom-drafts"
    $customDraftFile = Join-Path $customDraftDir "ep01_user_script.json"
    New-Item -ItemType Directory -Force -Path $customDraftDir | Out-Null
    [System.IO.File]::WriteAllText($customNoteFile, "USER_OWNED_NOTE_DO_NOT_DELETE")
    [System.IO.File]::WriteAllText($customDraftFile, '{"episode":1,"safe":true}')

    $obsoleteUnmodified = Join-Path $installDir "legacy-v5-obsolete.txt"
    [System.IO.File]::WriteAllText($obsoleteUnmodified, "DEPRECATED_UNMODIFIED_V5_FILE")
    $obsoleteHash = (Get-FileHash -Path $obsoleteUnmodified -Algorithm SHA256).Hash.ToLowerInvariant()

    $obsoleteUserModified = Join-Path $installDir "legacy-v5-user-edited.cfg"
    [System.IO.File]::WriteAllText($obsoleteUserModified, "ORIGINAL_V5_TEMPLATE")
    $originalTemplateHash = (Get-FileHash -Path $obsoleteUserModified -Algorithm SHA256).Hash.ToLowerInvariant()
    [System.IO.File]::WriteAllText($obsoleteUserModified, "USER_HAND_EDITED_IMPORTANT_CONFIG=1")

    Add-Content -Path $installedManifestPath -Value "$obsoleteHash  legacy-v5-obsolete.txt" -Encoding UTF8
    Add-Content -Path $installedManifestPath -Value "$originalTemplateHash  legacy-v5-user-edited.cfg" -Encoding UTF8

    $beforeWriteTime = (Get-Item $engineExePath).LastWriteTimeUtc
    Start-Sleep -Milliseconds 150

    $upgradeOut = & $setupExe --silent --install-dir $installDir 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0) {
        throw "二次覆盖升级失败: $upgradeOut"
    }
    Write-Host "  $($upgradeOut.Trim())"

    $afterWriteTime = (Get-Item $engineExePath).LastWriteTimeUtc
    if ($afterWriteTime -ne $beforeWriteTime) {
        throw "增量跳过未生效：未变更的 core-engine.exe 被重复写盘"
    }
    if (-not (Test-Path (Join-Path $installDir "previous-managed-files.sha256"))) {
        throw "覆盖升级未自动备份 previous-managed-files.sha256"
    }
    if (Test-Path $obsoleteUnmodified) {
        throw "未修改的废弃旧文件 legacy-v5-obsolete.txt 未被自动清理"
    }
    if (-not (Test-Path $obsoleteUserModified)) {
        throw "被用户手工修改过的旧文件 legacy-v5-user-edited.cfg 被误删！"
    }
    if (-not (Test-Path $customNoteFile) -or -not (Test-Path $customDraftFile)) {
        throw "安装目录内非受管自定义文件被误删！"
    }
    Write-Host "  ✓ 秒级增量跳过、旧清单备份、废弃文件清理及手工修改文件保护全部验证通过" -ForegroundColor Green

    Write-Host "=== [Smoke 7/7] 执行静默卸载 (Uninstall.exe --silent) 并验证受管清理与用户数据保留 ===" -ForegroundColor Cyan
    $installedUninstaller = Join-Path $installDir "Uninstall.exe"
    $uninstProc = Start-Process -FilePath $installedUninstaller -ArgumentList "--silent" -Wait -PassThru -NoNewWindow
    if ($uninstProc.ExitCode -ne 0) {
        throw "静默卸载返回非零退出码: $($uninstProc.ExitCode)"
    }

    for ($w = 0; $w -lt 25; $w++) {
        if (-not (Test-Path $installedUninstaller)) { break }
        Start-Sleep -Milliseconds 100
    }

    foreach ($removedTarget in @(
        (Join-Path $installDir "HuahuaToolbox.exe"),
        (Join-Path $installDir "HuahuaFilm.exe"),
        (Join-Path $installDir "core-engine.exe"),
        (Join-Path $installDir "Uninstall.exe"),
        (Join-Path $installDir "managed-files.sha256"),
        (Join-Path $installDir "previous-managed-files.sha256"),
        (Join-Path $installDir "ui"),
        (Join-Path $installDir "website"),
        (Join-Path $installDir "plugins"),
        (Join-Path $installDir "tools"),
        (Join-Path $installDir "config"),
        (Join-Path $installDir "x64")
    )) {
        if (Test-Path $removedTarget) {
            throw "卸载后受管文件或目录残留: $removedTarget"
        }
    }
    if (-not $hadPreexistingDesktopShortcut -and $desktopShortcutPath -and (Test-Path $desktopShortcutPath)) {
        throw "卸载后桌面快捷方式残留: $desktopShortcutPath"
    }
    if ($startMenuGroupDir -and (Test-Path $startMenuGroupDir)) {
        throw "卸载后开始菜单快捷方式目录残留: $startMenuGroupDir"
    }

    if (Test-Path $regPath) {
        throw "卸载后注册表项未清理: $regPath"
    }

    if (-not (Test-Path $customNoteFile) -or ([System.IO.File]::ReadAllText($customNoteFile) -ne "USER_OWNED_NOTE_DO_NOT_DELETE")) {
        throw "卸载时误删或损坏了非受管自定义文件 my-custom-notes.txt！"
    }
    if (-not (Test-Path $customDraftFile)) {
        throw "卸载时误删了非受管自定义子目录文件 ep01_user_script.json！"
    }
    if (-not (Test-Path $obsoleteUserModified)) {
        throw "卸载时误删了用户手工修改的配置文件 legacy-v5-user-edited.cfg！"
    }
    if (-not (Test-Path $sentinelUserDataFile)) {
        throw "严重错误：静默卸载误删了用户个人资料目录 HuahuaToolboxV6！"
    }

    Write-Host "  ✓ 受管程序文件、注册表与自删除 Uninstall.exe 100% 干净移除，自定义文件与用户个人数据完好无损！" -ForegroundColor Green
    Write-Host "✅ M9 跨电脑零依赖安装包全生命周期 7 阶段实机冒烟校验全部通过！" -ForegroundColor Green
} finally {
    # Restore original environment variables
    foreach ($k in $savedEnv.Keys) {
        [Environment]::SetEnvironmentVariable($k, $savedEnv[$k], "Process")
    }
    if ($null -ne $savedRegProps) {
        $rk = New-Item -Path $regPath -Force
        foreach ($prop in $savedRegProps.PSObject.Properties) {
            if ($prop.Name -notlike "PS*") {
                Set-ItemProperty -Path $regPath -Name $prop.Name -Value $prop.Value
            }
        }
    }
    if (Test-Path $smokeRoot) {
        Remove-Item $smokeRoot -Recurse -Force -ErrorAction SilentlyContinue
    }
}
