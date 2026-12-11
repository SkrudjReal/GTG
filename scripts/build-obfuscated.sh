#!/bin/sh
set -eu
d=$(cd "$(dirname "$0")/.." && pwd)
out=${1:-$d/dist}
GTG_BLA_HARDEN="${GTG_BLA_HARDEN:-1}"
if ! command -v garble >/dev/null 2>&1; then
  echo "garble not found; install with: go install mvdan.cc/garble@v0.18.0" >&2
  exit 1
fi
mkdir -p "$out"
cd "$d"
CGO_ENABLED=0 GOTOOLCHAIN=local GOGC=10 GOMEMLIMIT=700MiB GOMAXPROCS="${GOMAXPROCS:-1}" garble -literals build -trimpath -ldflags='-s -w' -o "$out/gtg-live" ./cmd/gtg-live
if [ -d cmd/gtg ]; then
  CGO_ENABLED=0 GOTOOLCHAIN=local GOGC=10 GOMEMLIMIT=700MiB GOMAXPROCS="${GOMAXPROCS:-1}" garble -literals build -trimpath -ldflags='-s -w' -o "$out/gtg" ./cmd/gtg
fi
if [ "$GTG_BLA_HARDEN" != "0" ]; then
  sh "$d/scripts/harden-bla.sh" "$out"
fi
ls -la "$out"
