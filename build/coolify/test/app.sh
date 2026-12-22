#!/usr/bin/env bash
# What Bastion needs to be built and opened on this Linux machine.
set -euo pipefail
sleep 20 # apt is busy in server.sh
for _ in $(seq 20); do
  sudo apt-get -o DPkg::Lock::Timeout=120 install -y -qq libgtk-3-dev libwebkit2gtk-4.1-dev xvfb dbus-x11 gnome-keyring >/dev/null && break
  sleep 5
done
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
(cd frontend && npm ci --no-audit --no-fund)
mkdir -p frontend/dist && touch frontend/dist/.gitkeep
go build -tags webkit2_41 ./...
