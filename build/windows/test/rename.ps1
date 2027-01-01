# The app was called Bastion up to 0.3.1. Installs that version from its release,
# uses it, and puts the built one over it: servers and the page's storage have to
# come along. Then once more with a stand-in for the Bastion browser, which lives
# in the same folder: nothing of it may be touched. Run by CI on Windows.
$ErrorActionPreference = 'Stop'
$root = Resolve-Path "$PSScriptRoot/../../.."
$setup = (Get-ChildItem "$root/build/bin/Bastion-Terminal-Setup-*.exe" | Select-Object -First 1).FullName
$tmp = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { $env:TEMP }
$oldSetup = "$tmp\Bastion-Setup-0.3.1.exe"
$local = $env:LOCALAPPDATA
$oldDir = "$local\Programs\Bastion"
$dir = "$local\Programs\Bastion Terminal"
$menu = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs"
$desk = [Environment]::GetFolderPath('Desktop')
$oldReg = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\BastionBastion'

function Check($ok, $what) { if ($ok) { "ok   $what" } else { throw "FAIL $what" } }
function Setup($file, $arg) {
  $p = Start-Process $file -ArgumentList $arg -PassThru
  if (-not $p.WaitForExit(180000)) { throw "$file hangs" }
  return $p.ExitCode
}
function Storage {
  $out = node "$PSScriptRoot/storage.mjs" @args
  if ($LASTEXITCODE) { throw 'FAIL the page does not answer' }
  return $out | ConvertFrom-Json
}

foreach ($d in $oldDir, $dir, "$env:APPDATA\Bastion", "$env:APPDATA\Bastion Terminal", "$local\Bastion", "$local\Bastion Terminal") {
  if (Test-Path $d) { throw "$d exists: this test is for a clean machine" }
}
Invoke-WebRequest 'https://github.com/whoamidevs/bastion/releases/download/v0.3.1/Bastion-Setup-0.3.1.exe' -OutFile $oldSetup
Check ((Get-FileHash $oldSetup).Hash -eq 'fa14f264222b460deeb0d2f1c9381bbf52bddea4912234885d9d100ee9fee688') 'the installer of 0.3.1'
$pol = 'HKLM:\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments'
New-Item -Force $pol | Out-Null
foreach ($n in 'Bastion.exe', 'BastionTerminal.exe') { Set-ItemProperty $pol $n '--remote-debugging-port=9222' }

Check ((Setup $oldSetup '/S') -eq 0) 'Bastion 0.3.1 installs'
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
$app = Start-Process "$oldDir\Bastion.exe" -PassThru
$snippets = '[{"name":"disk","cmd":"df -h"}]'
$s = Storage set bastion.term.snippets $snippets
Check ($s.servers -eq 'Demo' -and $s.value -eq $snippets) 'it has a server and a saved command'
Start-Sleep 1

Check ((Setup $setup '/S') -eq 0) 'Bastion Terminal installs while Bastion is open'
Check ($app.WaitForExit(5000)) 'Bastion was closed'
Check (Test-Path "$dir\BastionTerminal.exe") 'it is in a folder of its own'
Check (-not (Test-Path $oldDir)) 'the folder of Bastion is gone'
Check (-not (Test-Path $oldReg)) 'Bastion is gone from installed apps'
Check (-not (Test-Path "$menu\Bastion.lnk") -and -not (Test-Path "$desk\Bastion.lnk")) 'its shortcuts are gone'
Check ((Test-Path "$menu\Bastion Terminal.lnk") -and (Test-Path "$desk\Bastion Terminal.lnk")) 'the new ones are there'
$app = Start-Process "$dir\BastionTerminal.exe" -PassThru
$s = Storage get bastion.term.snippets
Check ($s.servers -eq 'Demo') 'the server came along'
Check ($s.value -eq $snippets) 'the saved command came along'
[void]$app.CloseMainWindow()
Check ($app.WaitForExit(15000)) 'the app closes'
Start-Sleep 2

Check ((Setup "$dir\uninstall.exe" "/S _?=$dir") -eq 0) 'uninstall'
foreach ($d in $dir, "$env:APPDATA\Bastion", "$env:APPDATA\Bastion Terminal", "$local\Bastion", "$local\Bastion Terminal") {
  if (Test-Path $d) { Remove-Item -Recurse -Force $d }
}

# The browser: its uninstaller is unins000.exe, its data is in Bastion\data.
Check ((Setup $oldSetup '/S') -eq 0) 'Bastion 0.3.1 installs again'
New-Item -ItemType Directory -Force "$local\Bastion\data" | Out-Null
'browser' | Set-Content "$local\Bastion\data\profile.txt"
'browser' | Set-Content "$oldDir\unins000.exe"
'browser' | Set-Content "$oldDir\bastion.exe"
$torHash = (Get-FileHash "$oldDir\tor\tor.exe").Hash
Check ((Setup $setup '/S') -eq 0) 'Bastion Terminal installs next to the browser'
Check ((Get-Content "$oldDir\bastion.exe") -eq 'browser') 'the program of the browser is untouched'
Check ((Get-FileHash "$oldDir\tor\tor.exe").Hash -eq $torHash) 'its Tor too'
Check ((Test-Path "$menu\Bastion.lnk") -and (Test-Path "$desk\Bastion.lnk")) 'its shortcuts stay'
Check (-not (Test-Path "$oldDir\uninstall.exe") -and -not (Test-Path $oldReg)) 'the uninstaller that would erase its data is gone'
Check ((Setup "$dir\uninstall.exe" "/S _?=$dir") -eq 0) 'uninstall'
Check ((Get-Content "$local\Bastion\data\profile.txt") -eq 'browser') 'the data of the browser is untouched'

foreach ($d in $oldDir, $dir, "$env:APPDATA\Bastion", "$env:APPDATA\Bastion Terminal", "$local\Bastion", "$local\Bastion Terminal", "$menu\Bastion.lnk", "$desk\Bastion.lnk") {
  if (Test-Path $d) { Remove-Item -Recurse -Force $d }
}
