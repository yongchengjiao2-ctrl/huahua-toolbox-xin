$dir = Join-Path $env:RUNNER_TEMP '花花 Test'
$env:HUAHUA_DATA_DIR = Join-Path $dir 'profile'
$app = Join-Path $dir 'app'
$setup = Join-Path $env:RUNNER_TEMP 'setup.exe'
$url = "https://github.com/$env:GITHUB_REPOSITORY/releases/download/$env:TAG/HuahuaToolbox-Setup-x64.exe"
if ($env:LOCAL_SETUP) {
  $setup = (Resolve-Path -LiteralPath $env:LOCAL_SETUP -ErrorAction Stop).Path
} else {
  curl.exe -fL --retry 5 -o $setup $url
  if ($LASTEXITCODE) { throw 'download failed' }
}
if (!$env:SHA256 -or (Get-FileHash $setup).Hash -ne $env:SHA256) { throw 'installer checksum mismatch' }
foreach ($pass in 1,2) {
  $job = Start-Process -FilePath $setup -ArgumentList "--silent-dir `"$app`"" -Wait -PassThru -WindowStyle Hidden
  if ($job.ExitCode) { throw "install failed $($job.ExitCode)" }
}
$exe = Join-Path $app 'HuahuaToolbox.exe'
if ("v$((Get-Item $exe).VersionInfo.FileVersion -replace '\.0$','')" -ne $env:TAG) { throw 'wrong version' }
$data = New-Item -Force -ItemType Directory (Join-Path $dir 'profile/data')
$queue = Join-Path $data 'runtime-install-queue.json'
$engine = Join-Path $app 'core-engine.exe'
$root = Join-Path $dir 'runtime'
$keys = @($env:PACK)
if ($env:PACK -eq 'media') { $keys = @('ffmpeg','libvlc','lx-music','huahua-edit') }
Get-PSDrive -PSProvider FileSystem
foreach ($pass in 1,2) {
  @{components=$keys} | ConvertTo-Json | Set-Content $queue -Encoding utf8NoBOM
  & $engine --prepare-components $data.FullName $root | ForEach-Object { if ($_ -like 'ERROR*' -or ((++$n) % 150 -eq 1)) { Write-Host $_ } }
  if ($LASTEXITCODE -or (Test-Path $queue)) { throw "component verification failed $env:PACK" }
}
if ($env:PACK -ne 'media') {
  $py = Get-ChildItem $root -Filter python.exe -Recurse | Where-Object { $_.FullName -match '\\(venv|python|runtime)\\python.exe$' } | Select-Object -First 1
  if (!$py) { throw 'embedded python missing' }
  Set-Location $py.Directory.Parent.FullName
  if ($env:PACK -eq 'drama-roughcut') {
    & $py.FullName -s -c "import sys;sys.path[:0]=['vendor','funasr_vendor'];import onnxruntime,faster_whisper;print(onnxruntime.__version__)"
  } else {
    & $py.FullName -s -c "import sys;sys.path.insert(0,'packages');import torch,transformers,soundfile;print(torch.ones(2).sum())"
  }
  if ($LASTEXITCODE) { throw 'runtime import failed' }
}
