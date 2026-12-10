#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
packages=$(go list ./... | grep -v '/tests-archive')
if [ "${1:-}" = "-race" ]; then
  go test -race -p 1 -count=1 $packages
else
  go test -p 1 -count=1 $packages
fi
