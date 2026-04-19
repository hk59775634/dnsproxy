#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$ROOT/bin"
cd "$ROOT"
LDFLAGS="-s -w"
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$LDFLAGS" -o "$ROOT/bin/dnsproxy-linux-amd64" ./cmd/dnsproxy
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$LDFLAGS" -o "$ROOT/bin/dnsproxy-windows-amd64.exe" ./cmd/dnsproxy
echo "Built:"
ls -la "$ROOT/bin/"
