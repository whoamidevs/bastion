# Installs the built Bastion, drives its window over the DevTools protocol,
# updates it while it is open, and uninstalls it. Run by CI on Windows.
$ErrorActionPreference = 'Stop'
$root = Resolve-Path "$PSScriptRoot/../../.."
$setup = (Get-ChildItem "$root/build/bin/Bastion-Setup-*.exe" | Select-Object -First 1).FullName
$dir = "$env:LOCALAPPDATA\Programs\Bastion"
$exe = "$dir\Bastion.exe"
$lnk = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Bastion.lnk"
$desk = [Environment]::GetFolderPath('Desktop') + '\Bastion.lnk'
$reg = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\BastionBastion'
$shots = "$root/build/bin/shots"
New-Item -ItemType Directory -Force $shots | Out-Null

function Check($ok, $what) { if ($ok) { "ok   $what" } else { throw "FAIL $what" } }
function Setup($file, $arg) {
  $p = Start-Process $file -ArgumentList $arg -PassThru
  if (-not $p.WaitForExit(180000)) { throw "$file hangs" }
  return $p.ExitCode
}

Check ((Setup $setup '/S') -eq 0) 'silent install'
Check (Test-Path $exe) 'program file'
Check (Test-Path $lnk) 'Start menu shortcut'
Check (Test-Path "$dir\tor\lyrebird.exe") 'Tor is installed'
Check (Test-Path $desk) 'desktop shortcut'
Check (Test-Path $reg) 'listed in installed apps'
"     version $((Get-ItemProperty $reg).DisplayVersion), size $([math]::Round((Get-Item $exe).Length / 1MB, 1)) MB"

# A server that is never connected to, so that its screens can be opened.
New-Item -ItemType Directory -Force "$env:APPDATA\Bastion" | Out-Null
@'
version: 1
servers:
  - id: demo
    name: Demo
    host: 192.0.2.10
    port: 22
    user: root
    route: direct
'@ | Set-Content -Encoding utf8 "$env:APPDATA\Bastion\inventory.yaml"

# Wails clears WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS; the policy does the same.
# HKLM, because the runner is elevated and WebView2 then ignores HKCU.
$pol = 'HKLM:\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments'
New-Item -Force $pol | Out-Null
Set-ItemProperty $pol 'Bastion.exe' '--remote-debugging-port=9222'
$app = Start-Process $exe -PassThru
node "$root/build/windows/test/drive.mjs" $shots
$driven = $LASTEXITCODE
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
Check (Test-Path "$env:LOCALAPPDATA\Bastion\WebView2") 'WebView2 data is in the local profile'

Check (@(Get-Process tor -ErrorAction Ignore).Count -eq 1) 'one Tor runs'
Check ((Setup $setup '/S') -eq 0) 'update while the app is open'
Check ($app.WaitForExit(5000)) 'the open app was closed'
Check (Test-Path $exe) 'program file after the update'
Check (-not (Get-Process tor, lyrebird -ErrorAction Ignore)) 'Tor ended with the app'

# _?= keeps the uninstaller in place, so that its exit can be waited for.
Check ((Setup "$dir\uninstall.exe" "/S _?=$dir") -eq 0) 'uninstall'
Check (-not (Test-Path $exe)) 'program file removed'
Check (-not (Test-Path "$dir\tor")) 'Tor removed'
Check (-not (Test-Path $lnk)) 'Start menu shortcut removed'
Check (-not (Test-Path $desk)) 'desktop shortcut removed'
Check (-not (Test-Path $reg)) 'gone from installed apps'
Check (Test-Path "$env:APPDATA\Bastion\inventory.yaml") 'server list kept'
