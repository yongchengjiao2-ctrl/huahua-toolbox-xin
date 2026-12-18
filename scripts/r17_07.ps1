param(
    [string]$UiModules,
    [string]$Evidence = (Join-Path $env:TEMP ("r17-07-" + [guid]::NewGuid()))
)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot
if (!$UiModules) { $UiModules = Join-Path $root 'apps/huahua-cut-ui/node_modules' }
$modules = (Resolve-Path -LiteralPath $UiModules).Path
$target = (New-Item -Type Directory -Path $Evidence).FullName
Write-Host "R17-07 evidence $target"
$build = New-Item -Type Directory -Path (Join-Path $target 'huahua-cut-ui')
$source = Join-Path $root 'apps/huahua-cut-ui'
foreach ($file in 'src','public','scripts','index.html','package.json','tsconfig.json','vite.config.ts') {
    Copy-Item -LiteralPath (Join-Path $source $file) -Destination $build.FullName -Recurse
}
Copy-Item -LiteralPath (Join-Path $root 'apps/huahua-splash') -Destination $target -Recurse
New-Item -ItemType Junction -Path (Join-Path $build.FullName 'node_modules') -Target $modules | Out-Null
Push-Location $build.FullName
try {
    node node_modules/vite/bin/vite.js build --configLoader runner
    if ($LASTEXITCODE) { throw 'UI build failed' }
    Set-Location (Join-Path $root 'services/core-engine')
    $env:GOPROXY = 'off'
    $env:HH49_UI = Join-Path $build.FullName 'dist'
    $env:R17_07_OUT = Join-Path $target 'screens'
    $env:R17_BROWSER = '1'
    $env:R17_SOUND_BROWSER = $build.FullName
    $env:R17_SOUND_SCREEN = Join-Path $target 'published-sound.png'
    $env:HUAHUA_CUT_CLOUD_URL = 'http://127.0.0.1:9'
    $env:HUAHUA_CUT_CLOUD_TOKEN = ''
    $failed = @()
    $groups = @{
        'cmd/core-engine'='R17Browser07|R1707Title|HH27Execution|R17PublishedSound'
        'internal/cutgw'='R17Channel|R17ChannelBrowser|SFXTeamTracks|SFXVideo|SFXMissingStemAndCap|R17RoughContracts|R17RoughSoundWorkflow'
        'internal/cut'='HH47DesktopRelease|ExtractScript|CreateProjectWithOptions|HH54RoughAnalysis|AnalysisLocal|StoryboardLocalMatchAndGenerate|HH55AgentBrowser|HH55AgentInput|SFXAcceptance|SoundVisionOnce|AutoSoundCues|HH50Browser|HH51AutoMusic|HH53VisionLocalPlacement|RoughCutCloud|HH49BatchLifecycle|R17Rough|SFXGatewayToTimeline|SFXCloudRecovery|R17SoundDesign|R1707IndependentAudio|MCPBatchOrdering|MCPProgressBeforeCommit|R17Dialog|R17Replay|R17PollReconnect|R1707Wizard|R185StreamBrowser'
    }
    foreach ($pkg in $groups.Keys) {
        $pattern = '^Test(' + $groups[$pkg] + ')$'
        $log = Join-Path $target (($pkg -replace '/','-')+'.log')
        go test "./$pkg" -count=1 -v -run $pattern -timeout 7m | Tee-Object -FilePath $log
        if ($LASTEXITCODE -or (Select-String -Path $log -Pattern '--- SKIP:')) { $failed += $pkg }
        foreach ($name in ($groups[$pkg] -split '\|')) {
            if (!(Select-String -Path $log -SimpleMatch "=== RUN   Test$name" | Where-Object { $_.Line.Trim() -eq "=== RUN   Test$name" })) { $failed += $name }
        }
    }
    if ($failed) { throw "Failed, skipped or missing: $failed" }
} finally { Pop-Location }

