# Installs, updates and uninstalls TuxShell for the current user, as a check of the installer.
# For CI: it leaves TuxShell's data behind.
param([Parameter(Mandatory)][string]$Setup, [Parameter(Mandatory)][string]$Version)
$ErrorActionPreference = 'Stop'

$dir = "$env:LOCALAPPDATA\Programs\TuxShell"
$exe = "$dir\TuxShell.exe"
$hosts = "$env:LOCALAPPDATA\TuxShell\hosts.db"
$link = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\TuxShell.lnk"
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\{F30F8AEE-BAEC-4153-8B0D-DC01820683F5}_is1'

function Check($ok, $what) {
  if (-not $ok) { throw $what }
  Write-Output "ok: $what"
}
function Install($log) {
  $p = Start-Process $Setup -ArgumentList '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', "/LOG=$log" -PassThru
  $null = $p.Handle # without it PowerShell loses the exit code
  if (-not $p.WaitForExit(120000)) { throw 'the installer hangs' }
  Check ($p.ExitCode -eq 0) "installer exit code $($p.ExitCode) is 0"
}

Install 'install.log'
Check (Test-Path $exe) 'the program is installed'
Check (Test-Path $link) 'it is in the Start menu'
Check ((Get-ItemProperty $key).DisplayVersion -eq $Version) "Windows lists version $Version"
Check ((Get-Item $exe).VersionInfo.ProductVersion -eq $Version) "the program has version $Version"

$app = Start-Process $exe -PassThru
Start-Sleep 15
Check (-not $app.HasExited) 'the installed program runs'
Check (Test-Path $hosts) 'its data is outside the program folder'

Install 'update.log'
Check ($app.WaitForExit(10000)) 'an update closes the running program'
Check (Test-Path $exe) 'the program is there after the update'

Start-Process "$dir\unins000.exe" -ArgumentList '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART' -Wait
for ($i = 0; $i -lt 60 -and (Test-Path $dir); $i++) { Start-Sleep -Milliseconds 500 }
Check (-not (Test-Path $dir)) 'uninstalling removes the program folder'
Check (-not (Test-Path $link)) 'and the Start menu entry'
Check (-not (Test-Path $key)) 'and the entry in Windows'' list'
Check (Test-Path $hosts) 'and keeps the hosts'
