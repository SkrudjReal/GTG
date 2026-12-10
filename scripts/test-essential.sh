#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
if [ "${1:-}" = "-race" ]; then
  go test -race -p 1 ./... -count=1
else
  go test -p 1 ./... -count=1
fi
