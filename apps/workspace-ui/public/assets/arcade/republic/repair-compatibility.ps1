param([Parameter(Mandatory=$true)][string]$GameRoot)
$ErrorActionPreference = 'Stop'
$GameRoot = [IO.Path]::GetFullPath($GameRoot).TrimEnd('\')
if ($GameRoot -notmatch '^[A-Za-z]:\\[\x21-\x7E]+$') { throw 'A local ASCII path without spaces is required.' }
$log = Join-Path $GameRoot 'compatibility-repair.log'
try {
    # Register only the exact component shipped in the verified game manifest.
    $dll = Join-Path $GameRoot 'Blowfish.dll'
    if ((Get-FileHash -LiteralPath $dll -Algorithm SHA256).Hash -ne '68E4896B1FC0E5828162FBEFE1BFB2CC7A1DD4AC34957B5B0194550E36FE7992') { throw 'Blowfish.dll verification failed.' }
    if ((Get-FileHash -LiteralPath (Join-Path $GameRoot 'Game.exe')).Hash -ne '0C82852AC4E4D7241BB0B65E7233FA77B74DF7E69C66C22A739B7CEAD70D9C21') { throw 'Game.exe verification failed.' }
    $registration = Join-Path $GameRoot 'gamepatch\reg.reg'
    if ((Get-FileHash -LiteralPath $registration).Hash -ne 'CB839495EA8EE3147EF248D6D84520B204A6FB552348ADF78AAF8CFC5B32677A') { throw 'Original installation registration verification failed.' }
    $registrationText = [IO.File]::ReadAllText($registration)
    $serialMatch = [regex]::Match($registrationText, '(?im)^"Serial"="([^"\r\n]+)"')
    if (-not $serialMatch.Success) { throw 'Original installation registration is incomplete.' }
    $backup = Join-Path $GameRoot ('compat-backup-' + [DateTime]::Now.ToString('yyyyMMdd-HHmmss-fff'))
    New-Item -ItemType Directory -Path $backup | Out-Null
    $saved = @()
    foreach ($view in @([Microsoft.Win32.RegistryView]::Registry32,[Microsoft.Win32.RegistryView]::Registry64)) {
        $base = [Microsoft.Win32.RegistryKey]::OpenBaseKey([Microsoft.Win32.RegistryHive]::LocalMachine,$view)
        $key = $base.OpenSubKey('SOFTWARE\Westwood\Red Alert 2')
        $values = @{}
        if($key){ foreach($name in $key.GetValueNames()){ $values[$name]=@{ Value=$key.GetValue($name); Kind=[string]$key.GetValueKind($name) } } }
        $saved += [pscustomobject]@{ View=[string]$view; KeyExisted=($null -ne $key); Values=$values }
        if($key){$key.Dispose()}; $base.Dispose()
    }
    $saved | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $backup 'install-registry.json') -Encoding UTF8
    $reg = Join-Path $env:WINDIR 'SysWOW64\reg.exe'
    foreach ($item in @(@('HKLM\SOFTWARE\Classes\CLSID\{1440AD10-6AA8-11D1-B6F9-00A024DDAFD1}','blowfish-class.reg'),@('HKLM\SOFTWARE\Classes\TypeLib\{E7F91750-8861-11D1-B707-00A024DDAFD1}','blowfish-typelib.reg'))) {
        $export = Start-Process -FilePath $reg -ArgumentList ('export "'+$item[0]+'" "'+(Join-Path $backup $item[1])+'" /y') -PassThru -Wait -WindowStyle Hidden
        ($item[0]+' export exit='+$export.ExitCode+' (1 means key was absent)') | Add-Content -LiteralPath (Join-Path $backup 'export.log')
    }
    foreach ($view in @([Microsoft.Win32.RegistryView]::Registry32,[Microsoft.Win32.RegistryView]::Registry64)) {
        $base = [Microsoft.Win32.RegistryKey]::OpenBaseKey([Microsoft.Win32.RegistryHive]::LocalMachine,$view)
        $key = $base.CreateSubKey('SOFTWARE\Westwood\Red Alert 2')
        $key.SetValue('InstallPath',$GameRoot+'\',[Microsoft.Win32.RegistryValueKind]::String)
        # Restore only this package's known installation fields, preserving an existing registration.
        if([string]::IsNullOrWhiteSpace($key.GetValue('Serial') -as [string])) { $key.SetValue('Serial',$serialMatch.Groups[1].Value,[Microsoft.Win32.RegistryValueKind]::String) }
        if($null -eq $key.GetValue('Name')) { $key.SetValue('Name','Red Alert 2',[Microsoft.Win32.RegistryValueKind]::String) }
        foreach($name in @('SKU','Version','BuddyInstalled')) {
            $match = [regex]::Match($registrationText, '(?im)^"'+$name+'"=dword:([0-9a-f]{8})')
            if($match.Success -and $null -eq $key.GetValue($name)) { $key.SetValue($name,[Convert]::ToInt32($match.Groups[1].Value,16),[Microsoft.Win32.RegistryValueKind]::DWord) }
        }
        $key.Dispose(); $base.Dispose()
    }
    $process = Start-Process -FilePath (Join-Path $env:WINDIR 'SysWOW64\regsvr32.exe') -ArgumentList ('/s "'+$dll+'"') -PassThru -Wait -WindowStyle Hidden
    if($process.ExitCode -ne 0){throw ('Blowfish registration failed: '+$process.ExitCode)}
    ('SUCCESS '+[DateTime]::Now.ToString('s')+' InstallPath repaired; 32-bit Blowfish registered. Backup: '+$backup) | Set-Content -LiteralPath $log -Encoding UTF8
    exit 0
} catch {
    $_ | Out-String | Set-Content -LiteralPath $log -Encoding UTF8
    exit 1
}
