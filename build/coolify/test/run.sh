#!/usr/bin/env bash
# Opens Bastion with its own empty set of data and lets drive.mjs use it.
set -euo pipefail
export PATH="$PATH:$(go env GOPATH)/bin" BASTION_HOME=/tmp/bastion-home
mkdir -p "$BASTION_HOME" /tmp/shots
cat > "$BASTION_HOME/inventory.yaml" <<YAML
version: 1
servers:
  - {id: cooltest, name: cooltest, host: 127.0.0.1, port: 22, user: root, key_file: $HOME/bastion_test}
routes: []
YAML
cat > /tmp/session.sh <<'SH'
printf 'test\n' | gnome-keyring-daemon --unlock --components=secrets >/dev/null
wails dev -tags webkit2_41 -devserver localhost:34116 -loglevel error > /tmp/wails.log 2>&1 &
for _ in $(seq 120); do curl -sf -o /dev/null http://localhost:34116 && break; sleep 2; done
google-chrome --headless=new --no-sandbox --remote-debugging-port=9222 --user-data-dir=/tmp/chrome --window-size=1280,900 http://localhost:34116 > /tmp/chrome.log 2>&1 &
node build/coolify/test/drive.mjs /tmp/shots || { tail -30 /tmp/wails.log; exit 1; }
SH
xvfb-run -a dbus-run-session -- bash /tmp/session.sh 2> >(grep -vE 'dbus-daemon|xdg-desktop|dbind|pw.conf|^$' >&2)
