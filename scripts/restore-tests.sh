#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
if git rev-parse --verify -q refs/heads/tests >/dev/null; then
	git archive tests | tar -x
else
	git fetch origin tests
	git archive origin/tests | tar -x
fi
go vet ./... >/dev/null 2>&1
printf 'restore-tests: tests and fixtures restored from tests branch, vet clean\n'
printf 'restore-tests: run go test -p 1 ./... to verify\n'
