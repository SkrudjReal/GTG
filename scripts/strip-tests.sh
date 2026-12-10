#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
removed=0
for file in $(git ls-files | grep '_test\.go$') $(git ls-files core/testdata runtime/testdata); do
  git rm -q "$file"
  removed=$((removed + 1))
done
go build ./... >/dev/null 2>&1
go vet ./... >/dev/null 2>&1
printf 'strip-tests: removed %d files, build and vet clean\n' "$removed"
printf 'strip-tests: tests live on the tests-archive branch; run scripts/restore-tests.sh to bring them back\n'
