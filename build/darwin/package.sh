#!/bin/bash
# Собирает «Bastion Terminal.app» для Apple Silicon и Intel и складывает его в архив
# build/bin/Bastion-Terminal-<версия>-macOS.zip — его скачивают люди и сам Bastion Terminal,
# когда обновляется (имя задано в internal/update). Запускается на Mac.
set -euo pipefail
cd "$(dirname "$0")/../.."
v=$(node -p "require('./wails.json').info.productVersion")
wails build -clean -platform darwin/universal -ldflags "-X main.Version=$v"
app="build/bin/Bastion Terminal.app"
# Подпись без сертификата Apple: без какой-либо подписи программа не
# запустится на Apple Silicon, а обновление сверяет по ней целость файлов.
codesign --force --deep --sign - "$app"
codesign --verify --deep --strict "$app"
lipo -archs "$app/Contents/MacOS/BastionTerminal"
ditto -c -k --keepParent "$app" "build/bin/Bastion-Terminal-$v-macOS.zip"
ls -l build/bin
