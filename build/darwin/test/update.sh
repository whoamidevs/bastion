#!/bin/bash
# Opens the built "Bastion Terminal.app", lets it find a newer version on a local
# stand-in for GitHub, and updates it the way a person would: by pressing the
# button in its window. Needs package.sh to have run. Run by CI on macOS.
set -euo pipefail
cd "$(dirname "$0")/../../.."
v=$(node -p "require('./wails.json').info.productVersion")
new=99.0.0
work=$(cd "$(mktemp -d)" && pwd -P)
shots=$PWD/build/bin/shots
mkdir -p "$shots" "$work/Apps" "$work/feed" "$work/home"
app="$work/Apps/Bastion Terminal.app"
plist() { plutil -extract CFBundleShortVersionString raw -o - "$1/Contents/Info.plist"; }
pids() { pgrep -f "$app/Contents/MacOS/BastionTerminal" || true; }
ok() { echo "ok   $1"; }
fail() { echo "FAIL $1"; screencapture -x "$shots/failed.png" || true; cat "$work"/*.log; exit 1; }
until_() { local what=$1 n=$2; shift 2; for ((i = 0; i < n * 2; i++)); do if "$@"; then ok "$what"; return; fi; sleep 0.5; done; fail "$what"; }

ditto -x -k "build/bin/Bastion-Terminal-$v-macOS.zip" "$work/Apps"
# The "newer" version is the same program with another number in its bundle.
ditto "$app" "$work/new/Bastion Terminal.app"
plutil -replace CFBundleShortVersionString -string $new "$work/new/Bastion Terminal.app/Contents/Info.plist"
codesign --force --deep --sign - "$work/new/Bastion Terminal.app"
ditto -c -k --keepParent "$work/new/Bastion Terminal.app" "$work/feed/Bastion-Terminal-$new-macOS.zip"
node build/test/feed.mjs "$work/feed" $new 8123 > "$work/feed.log" 2>&1 & feed=$!
trap 'kill $feed $(pids) 2>/dev/null || true' EXIT

export BASTION_HOME=$work/home BASTION_UPDATE_URL=http://127.0.0.1:8123/latest
"$app/Contents/MacOS/BastionTerminal" > "$work/app.log" 2>&1 &
first=$!
until_ 'the app asked for a newer version' 40 grep -q 'GET /latest' "$work/feed.log"
sleep 3
screencapture -x "$shots/offer.png" || true

# «Обновить» is 202 points right of and 127 below the middle of the window: see
# offer.png. The download shows that the click reached it.
press() {
  osascript -l JavaScript build/darwin/test/click.js "$first" 202 127 || true
  sleep 1
  grep -q "GET /Bastion-Terminal-$new" "$work/feed.log"
}
until_ 'the button «Обновить» was pressed' 5 press
until_ 'the old version closed' 40 bash -c "! kill -0 $first 2>/dev/null"
[ "$(plist "$app")" = $new ] && ok 'the new version is in place' || fail "version $(plist "$app")"
codesign --verify --deep --strict "$app" && ok 'its signature holds'
running() { [ -n "$(pids)" ]; }
until_ 'the new version opened by itself' 20 running
clean() { [ "$(ls -A "$work/Apps")" = "Bastion Terminal.app" ]; }
until_ 'nothing is left behind' 5 clean
sleep 3
screencapture -x "$shots/updated.png" || true
running && ok 'and stays open' || fail 'the new version closed'
