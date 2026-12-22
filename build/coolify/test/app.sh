#!/usr/bin/env bash
# Builds Bastion on this Linux machine.
set -euo pipefail
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
(cd frontend && npm ci --no-audit --no-fund)
mkdir -p frontend/dist && touch frontend/dist/.gitkeep
go build -tags webkit2_41 ./...
