param([Parameter(Mandatory)][string]$Destination, [string]$Installer = $env:HUAHUA_DOWNLOADER_SETUP)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$project = Join-Path $root 'apps\tiktok-drama-downloader'
$cache = Join-Path $root 'build\tiktok-drama-downloader'
$archive = Join-Path $cache 'payload-3.1.0.zip'
$payloadHash = 'E89FDC0A8FF98997FC6D4A5CABB6DBA993B9FC9750B907DCEA6376AB694855CD'
if (!(Test-Path $archive) -or (Get-FileHash $archive).Hash -ne $payloadHash) {
    if (!$Installer) {
        $Installer = Join-Path $cache 'dist\全能短剧视频下载器-Setup-3.1.0-x64.exe'
        if (!(Test-Path $Installer)) { $Installer = 'D:\花花工具箱重构\build\tiktok-drama-downloader\dist\全能短剧视频下载器-Setup-3.1.0-x64.exe' }
    }
    if (!(Test-Path -LiteralPath $Installer)) { throw 'Set HUAHUA_DOWNLOADER_SETUP to the 3.1.0 x64 installer.' }
    if ((Get-FileHash -LiteralPath $Installer).Hash -ne 'C40D5FABE46878DFFEE44A943D16D6FD06461B7F26F66EB11085CAD337416835') { throw 'Downloader installer SHA256 mismatch' }
    New-Item -ItemType Directory -Force $cache | Out-Null
    $assembly = [Reflection.Assembly]::LoadFile((Get-Item -LiteralPath $Installer).FullName)
    $stream = $assembly.GetManifestResourceStream('TikTokPayload.zip')
    try {
        if ((Get-FileHash -InputStream $stream).Hash -ne $payloadHash) { throw 'Downloader payload SHA256 mismatch' }
        $stream.Position = 0
        $output = [IO.File]::Create($archive)
        try { $stream.CopyTo($output) } finally { $output.Dispose() }
    } finally { $stream.Dispose() }
}
& dotnet build (Join-Path $project 'TikTokDramaDownloader.csproj') -c Release --nologo
if ($LASTEXITCODE) { throw 'Downloader build failed' }
Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [IO.Compression.ZipFile]::OpenRead($archive)
try {
    foreach ($entry in $zip.Entries) {
        if ($entry.FullName -notmatch '^(runtime|tools)[\\/]' -or !$entry.Name) { continue }
        $relative = $entry.FullName.Replace('\','/')
        if ($relative -match '^tools/proxy-clients/' -or $relative -match '\.(pdb|tmp|log)$') { continue }
        if ($relative -eq 'runtime/yt-dlp/yt-dlp.exe' -and (Test-Path -LiteralPath (Join-Path $Destination '..\yt-dlp\yt-dlp.exe') -PathType Leaf)) { continue }
        $target = Join-Path $Destination $entry.FullName
        New-Item -ItemType Directory -Force (Split-Path $target) | Out-Null
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $target, $true)
    }
} finally { $zip.Dispose() }
Copy-Item "$project\bin\Release\net48\*" $Destination -Exclude '*.pdb' -Recurse -Force
Copy-Item "$project\browser-extension", "$project\assets\app.ico" $Destination -Recurse -Force
Copy-Item "$root\vendor\webview2\WebView2Loader.dll", "$root\vendor\webview2\x64" $Destination -Recurse -Force
$test = Start-Process (Join-Path $Destination 'TikTokDramaDownloader.exe') -ArgumentList "--data-dir `"$cache\self-test`" --self-test" -WindowStyle Hidden -Wait -PassThru
if ($test.ExitCode) { throw "Downloader self-test failed: $cache\self-test\self-test-error.txt" }
