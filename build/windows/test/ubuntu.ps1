# A real Ubuntu 24.04 next to Windows (WSL 2) as the server Bastion is tested
# against: sshd with a password on 127.0.0.1:2222, a key-only sshd on 2223, and
# an onion address that leads to the key-only one. Run by CI.
#
#   ubuntu.ps1         installs it (slow: a download and apt)
#   ubuntu.ps1 -Start  starts the daemons; they live as long as the calling step
param([switch]$Start)
$ErrorActionPreference = 'Stop'
$tmp = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { $env:TEMP }
$name = 'bastion-test'
$tgz = "$tmp\ubuntu-base.tar.gz"

# The script goes in through stdin: no quoting by PowerShell or wsl.exe on the way.
# PowerShell ends what it pipes with CR LF; the last line makes that CR a comment.
function Sh($script) {
  $out = (($script -replace "`r", '') + "`n#") | wsl -d $name -u root -- bash -s
  if ($LASTEXITCODE) { throw "in Ubuntu: $script`n$out" }
  $out
}

if (-not $Start) {
curl.exe -sfL --retry 3 -o $tgz https://cdimage.ubuntu.com/ubuntu-base/releases/24.04/release/ubuntu-base-24.04.5-base-amd64.tar.gz
if ($LASTEXITCODE) { throw 'Ubuntu could not be downloaded' }
if ((Get-FileHash $tgz).Hash -ne 'E77B6F10C2590CEF872B33EE9F635A0E3FD1F57FB074C0E52B5C7F56147A0C86') { throw 'Ubuntu: wrong checksum' }
wsl --import $name "$tmp\$name" $tgz --version 2 | Out-Null
if ($LASTEXITCODE) { throw 'Ubuntu could not be started' }

Sh @'
set -e
export DEBIAN_FRONTEND=noninteractive
apt-get update -q >/dev/null
apt-get install -y -q --no-install-recommends openssh-server procps iproute2 tor >/dev/null 2>&1
ssh-keygen -A >/dev/null
mkdir -p /root/.ssh
echo root:secret | chpasswd
ssh-keygen -q -t ed25519 -N "" -f /root/client_key
cp /root/client_key.pub /root/.ssh/authorized_keys
printf 'SocksPort 0\nDataDirectory /root/tor\nHiddenServiceDir /root/hs\nHiddenServicePort 22 127.0.0.1:2223\nLog notice file /root/tor.log\n' > /root/torrc
'@ | Out-Null

# The private key, in a folder whose name needs both Unicode and quoting.
$keyDir = "$tmp\Ключи теста"
New-Item -ItemType Directory -Force $keyDir | Out-Null
$key = "$keyDir\id_ed25519"
[IO.File]::WriteAllText($key, ((Sh 'cat /root/client_key') -join "`n") + "`n")
Sh 'rm /root/client_key' | Out-Null
"Ubuntu is installed: $((Sh '. /etc/os-release; echo $PRETTY_NAME') -join '')"
return
}

$key = "$tmp\Ключи теста\id_ed25519"
Sh 'mkdir -p /run/sshd; hostname bastion-ubuntu' | Out-Null # both are gone when Ubuntu stops

# The daemons stay in the foreground: Ubuntu lives as long as they do.
function Daemon($log, $cmd) {
  Start-Process wsl -ArgumentList "-d $name -u root -- $cmd" -WindowStyle Hidden -RedirectStandardError "$tmp\$log.err" -RedirectStandardOutput "$tmp\$log.out"
}
Daemon sshd-password '/usr/sbin/sshd -D -e -p 2222 -o PermitRootLogin=yes -o PasswordAuthentication=yes'
Daemon sshd-key '/usr/sbin/sshd -D -e -p 2223 -o PermitRootLogin=prohibit-password -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no'
Daemon tor 'tor -f /root/torrc'

$onion = ''
for ($i = 0; $i -lt 60 -and -not $onion; $i++) {
  Start-Sleep 1
  $onion = (wsl -d $name -u root -- cat /root/hs/hostname 2>$null) -join ''
}
if ($onion -notmatch '^[a-z2-7]{56}\.onion$') { throw "no onion address: $onion`n$(Get-Content "$tmp\tor.err" -ErrorAction Ignore)" }
foreach ($port in 2222, 2223) {
  if (-not (Test-NetConnection 127.0.0.1 -Port $port -WarningAction SilentlyContinue).TcpTestSucceeded) { throw "sshd does not answer on $port`n$(Get-Content "$tmp\sshd-*.err")" }
}
$fps = Sh 'for f in /etc/ssh/ssh_host_*_key.pub; do ssh-keygen -lf $f; done' | ForEach-Object { ($_ -split ' ')[1] }
@{ onion = $onion; key = $key; fingerprints = @($fps); release = (Sh '. /etc/os-release; echo $PRETTY_NAME') -join '' } | ConvertTo-Json | Set-Content -Encoding utf8 "$tmp\bastion-server.json"
"Ubuntu is up: $((Sh 'uname -sr') -join ''), sshd on 2222 and 2223, onion ready"
