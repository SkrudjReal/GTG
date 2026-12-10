#!/bin/sh
set -eu
d=$(cd "$(dirname "$0")/.." && pwd)
out=${1:-$d/dist}
GTG_BLA_HARDEN="${GTG_BLA_HARDEN:-1}"
if ! command -v garble >/dev/null 2>&1; then
  echo "garble not found; install with: go install mvdan.cc/garble@latest" >&2
  exit 1
fi
mkdir -p "$out"
cd "$d"
garble -literals -tiny build -trimpath -o "$out/gtg-live" ./cmd/gtg-live
if [ -d cmd/gtg ]; then
  garble -literals -tiny build -trimpath -o "$out/gtg" ./cmd/gtg
fi
if [ "$GTG_BLA_HARDEN" != "0" ]; then
  sh "$d/scripts/harden-bla.sh" "$out"
fi
ls -la "$out"
