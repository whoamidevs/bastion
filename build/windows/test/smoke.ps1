# Installs the built Bastion, drives its window over the DevTools protocol,
# updates it while it is open, and uninstalls it. With the test server of
# ubuntu.ps1 running, Bastion also logs in to it. Run by CI on Windows.
$ErrorActionPreference = 'Stop'
$root = Resolve-Path "$PSScriptRoot/../../.."
$setup = (Get-ChildItem "$root/build/bin/Bastion-Terminal-Setup-*.exe" | Select-Object -First 1).FullName
$dir = "$env:LOCALAPPDATA\Programs\Bastion Terminal"
$exe = "$dir\BastionTerminal.exe"
$lnk = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Bastion Terminal.lnk"
$desk = [Environment]::GetFolderPath('Desktop') + '\Bastion Terminal.lnk'
$reg = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\BastionTerminal'
$shots = "$root/build/bin/shots"
New-Item -ItemType Directory -Force $shots | Out-Null
$started = Get-Date
$tmp = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { $env:TEMP }
$serverFile = "$tmp\bastion-server.json"
$server = $null
if (((wsl -l -q) -replace "`0", '') -contains 'bastion-test') {
  & "$PSScriptRoot/ubuntu.ps1" -Start
  $server = Get-Content $serverFile -Raw | ConvertFrom-Json
}

function Check($ok, $what) { if ($ok) { "ok   $what" } else { throw "FAIL $what" } }
function Setup($file, $arg) {
  $p = Start-Process $file -ArgumentList $arg -PassThru
  if (-not $p.WaitForExit(180000)) { throw "$file hangs" }
  return $p.ExitCode
}

Check ((Setup $setup '/S') -eq 0) 'silent install'
Check (Test-Path "$env:LOCALAPPDATA\Bastion Terminal\WebView2\EBWebView") 'the installer prepared the first start'
Check (-not (Get-Process BastionTerminal -ErrorAction Ignore)) 'and left nothing running'
Check (Test-Path $exe) 'program file'
# What Windows' own antivirus says about the installer and what it installed.
$mp = "$env:ProgramFiles\Windows Defender\MpCmdRun.exe"
if (Test-Path $mp) {
  $st = Get-MpComputerStatus -ErrorAction Ignore
  "     Windows Defender: service on: $($st.AMServiceEnabled), signatures of $($st.AntivirusSignatureLastUpdated)"
  foreach ($target in $setup, $dir) {
    $out = & $mp -Scan -ScanType 3 -File $target -DisableRemediation 2>&1
    if ($LASTEXITCODE) { $out | ForEach-Object { "     $_" } }
    if ($st.AMServiceEnabled) { Check ($LASTEXITCODE -eq 0) "Windows Defender finds nothing in $(Split-Path $target -Leaf)" }
  }
}
Check (Test-Path $lnk) 'Start menu shortcut'
Check (Test-Path "$dir\tor\lyrebird.exe") 'Tor is installed'
Check (Test-Path $desk) 'desktop shortcut'
Check (Test-Path $reg) 'listed in installed apps'
"     version $((Get-ItemProperty $reg).DisplayVersion), size $([math]::Round((Get-Item $exe).Length / 1MB, 1)) MB"

# Demo is never connected to: its screens are opened empty.
New-Item -ItemType Directory -Force "$env:APPDATA\Bastion Terminal" | Out-Null
@'
version: 1
servers:
  - id: demo
    name: Demo
    host: 192.0.2.10
    port: 22
    user: root
    route: direct
'@ | Set-Content -Encoding utf8 "$env:APPDATA\Bastion Terminal\inventory.yaml"
if ($server) {
  @"
  - id: ubuntu
    name: Ubuntu
    host: 127.0.0.1
    port: 2222
    user: root
    route: direct
    ask_password: true
  - id: onion
    name: Onion
    host: $($server.onion)
    port: 22
    user: root
    route: tor
    key_file: '$($server.key)'
"@ | Add-Content -Encoding utf8 "$env:APPDATA\Bastion Terminal\inventory.yaml"
}
function Now { [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() }
function Memory {
  $all = Get-Process BastionTerminal, msedgewebview2, tor, lyrebird -ErrorAction Ignore
  "     memory: Bastion $([math]::Round((($all | Where-Object Name -eq BastionTerminal | Measure-Object WorkingSet64 -Sum).Sum) / 1MB)) MB, its browser part $([math]::Round((($all | Where-Object Name -eq msedgewebview2 | Measure-Object WorkingSet64 -Sum).Sum) / 1MB)) MB, Tor $([math]::Round((($all | Where-Object Name -in tor, lyrebird | Measure-Object WorkingSet64 -Sum).Sum) / 1MB)) MB"
}

# Wails clears WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS; the policy does the same.
# HKLM, because the runner is elevated and WebView2 then ignores HKCU.
$pol = 'HKLM:\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments'
New-Item -Force $pol | Out-Null
Set-ItemProperty $pol 'BastionTerminal.exe' '--remote-debugging-port=9222'
$t0 = Now
$app = Start-Process $exe -PassThru
while (-not $app.MainWindowHandle -and (Now) - $t0 -lt 60000) { Start-Sleep -Milliseconds 50; $app.Refresh() }
"     start: the window is on screen $([math]::Round(((Now) - $t0) / 1000, 1)) s after the launch"
node "$root/build/windows/test/drive.mjs" $shots first $(if ($server) { $serverFile } else { '' }) $t0
$driven = $LASTEXITCODE
Memory
# The whole screen too: it shows the title bar, and error boxes if there are any.
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$b = [Windows.Forms.Screen]::PrimaryScreen.Bounds
$bmp = [Drawing.Bitmap]::new($b.Width, $b.Height)
[Drawing.Graphics]::FromImage($bmp).CopyFromScreen(0, 0, 0, 0, $bmp.Size)
$bmp.Save("$shots/desktop.png")
if ($driven) {
  $app.Refresh()
  "     app exited: $($app.HasExited) $(if ($app.HasExited) { $app.ExitCode })"
  Get-CimInstance Win32_Process -Filter "Name='msedgewebview2.exe'" | Select-Object -First 1 | ForEach-Object { "     $($_.CommandLine)" }
  if ($server) {
    foreach ($port in 2222, 2223) { "     port ${port} answers: $((Test-NetConnection 127.0.0.1 -Port $port -WarningAction SilentlyContinue).TcpTestSucceeded)" }
    Get-ChildItem "$tmp\sshd-*.err", "$tmp\tor.err" | ForEach-Object { "     --- $($_.Name)"; Get-Content $_ -Tail 12 | ForEach-Object { "     $_" } }
    "     $((wsl -l -v) -replace "`0", '' -join ' ')"
  }
  throw 'FAIL the window does not work'
}

Add-Type 'using System; using System.Runtime.InteropServices; public struct RECT { public int L, T, R, B; } public static class W { [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r); }'
$app.Refresh()
$r = [RECT]::new()
[void][W]::GetWindowRect($app.MainWindowHandle, [ref]$r)
# A maximised window hangs over the edges by its 8 px frame.
Check ($r.T -ge -12 -and $r.L -ge -12) "the title bar is on the screen ($($r.L),$($r.T) - $($r.R),$($r.B))"

$second = Start-Process $exe -PassThru
Check ($second.WaitForExit(15000)) 'a second start hands over to the open window'
$app.Refresh()
Check (-not $app.HasExited) 'the first window stays'
Check (Test-Path "$env:LOCALAPPDATA\Bastion Terminal\WebView2") 'WebView2 data is in the local profile'

Check (@(Get-Process tor -ErrorAction Ignore).Count -eq 1) 'one Tor runs'
Check (-not (Get-Process tor, lyrebird -ErrorAction Ignore | Where-Object { $_.MainWindowHandle -ne 0 })) 'Tor shows no window of its own'
if ($server) { Check ([bool](cmdkey /list | Select-String 'bastion')) 'the password is kept in Windows Credential Manager' }
Check ((Setup $setup '/S') -eq 0) 'update while the app is open'
Check ($app.WaitForExit(5000)) 'the open app was closed'
Check (Test-Path $exe) 'program file after the update'
Check (-not (Get-Process tor, lyrebird -ErrorAction Ignore)) 'Tor ended with the app'

# Bastion updates itself: a stand-in for GitHub offers this installer as 99.0.0.
$feedDir = "$tmp\bastion-feed"
New-Item -ItemType Directory -Force $feedDir | Out-Null
Copy-Item $setup "$feedDir\Bastion-Terminal-Setup-99.0.0.exe"
$feed = Start-Process node -ArgumentList "`"$root/build/test/feed.mjs`" `"$feedDir`" 99.0.0 8123" -PassThru -NoNewWindow
$env:BASTION_UPDATE_URL = 'http://127.0.0.1:8123/latest'
Remove-Item $desk
$app = Start-Process $exe -PassThru
node "$root/build/windows/test/drive.mjs" $shots update
if ($LASTEXITCODE) { throw 'FAIL the update is not offered' }
# The installer shows its progress by itself: a picture of it.
for ($i = 0; $i -lt 40 -and -not (Get-Process 'Bastion-Terminal-Setup-99.0.0' -ErrorAction Ignore | Where-Object MainWindowHandle); $i++) { Start-Sleep -Milliseconds 250 }
$b = [Windows.Forms.Screen]::PrimaryScreen.Bounds
$bmp = [Drawing.Bitmap]::new($b.Width, $b.Height)
[Drawing.Graphics]::FromImage($bmp).CopyFromScreen(0, 0, 0, 0, $bmp.Size)
$bmp.Save("$shots/update-installing.png")
Check ($app.WaitForExit(60000)) 'the old version closed for the update'
$app = $null
for ($i = 0; $i -lt 240 -and -not $app; $i++) { Start-Sleep -Milliseconds 500; $app = Get-Process BastionTerminal -ErrorAction Ignore | Select-Object -First 1 }
Check ([bool]$app) 'the new version opened by itself, without questions'
node "$root/build/windows/test/drive.mjs" $shots updated
if ($LASTEXITCODE) { throw 'FAIL the updated app does not work' }
Check (-not (Get-Process 'Bastion-Terminal-Setup-99.0.0' -ErrorAction Ignore)) 'the installer ended'
Check (-not (Test-Path $desk)) 'a desktop shortcut that was deleted stays deleted'
[void]$app.CloseMainWindow()
Check ($app.WaitForExit(15000)) 'the updated app closes'
Stop-Process $feed
Remove-Item Env:BASTION_UPDATE_URL

if ($server) {
  # The updated app, started again: the server's key and the password are still known.
  $t0 = Now
  $app = Start-Process $exe -PassThru
  while (-not $app.MainWindowHandle -and (Now) - $t0 -lt 60000) { Start-Sleep -Milliseconds 50; $app.Refresh() }
  "     second start: the window is on screen $([math]::Round(((Now) - $t0) / 1000, 1)) s after the launch"
  node "$root/build/windows/test/drive.mjs" $shots again $serverFile $t0
  if ($LASTEXITCODE) { throw 'FAIL the updated app does not log in' }
  Memory
  [void]$app.CloseMainWindow()
  Check ($app.WaitForExit(15000)) 'closing the window ends the app'
  Start-Sleep 2
  Check (-not (Get-Process BastionTerminal, tor, lyrebird -ErrorAction Ignore)) 'nothing is left running'
}

# _?= keeps the uninstaller in place, so that its exit can be waited for.
Check ((Setup "$dir\uninstall.exe" "/S _?=$dir") -eq 0) 'uninstall'
Check (-not (Test-Path $exe)) 'program file removed'
Check (-not (Test-Path "$dir\tor")) 'Tor removed'
Check (-not (Test-Path $lnk)) 'Start menu shortcut removed'
Check (-not (Test-Path $desk)) 'desktop shortcut removed'
Check (-not (Test-Path $reg)) 'gone from installed apps'
Check (Test-Path "$env:APPDATA\Bastion Terminal\inventory.yaml") 'server list kept'

# Windows writes a record whenever a program crashes or hangs.
$crashes = Get-WinEvent -FilterHashtable @{ LogName = 'Application'; StartTime = $started } -ErrorAction Ignore |
  Where-Object { $_.ProviderName -in 'Application Error', 'Application Hang', 'Windows Error Reporting' -and $_.Message -match 'Bastion|tor\.exe|lyrebird|msedgewebview2' }
$crashes | ForEach-Object { "     $($_.ProviderName): $(($_.Message -split "`n")[0])" }
Check (-not $crashes) 'Windows recorded no crash or hang'
