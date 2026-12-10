#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
git fetch origin tests-archive
git archive origin/tests-archive | tar -x
go vet ./... >/dev/null 2>&1
printf 'restore-tests: tests and fixtures restored from tests-archive, vet clean\n'
printf 'restore-tests: run go test -p 1 ./... to verify\n'
