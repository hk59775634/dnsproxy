#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$ROOT/data"
CN_URL="https://github.com/v2fly/geoip/releases/latest/download/cn.dat"
DLC_URL="https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat"
echo "Downloading cn.dat ..."
curl -fsSL -o "$ROOT/data/cn.dat" "$CN_URL"
echo "Downloading dlc.dat ..."
curl -fsSL -o "$ROOT/data/dlc.dat" "$DLC_URL"
echo "Done. Files in $ROOT/data/"
