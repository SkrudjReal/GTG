# tests-archive

All tests and test fixtures of GTG arch-v2, kept out of the main tree to keep
the committed source lean. Restoring them makes the tree fully testable again.

## Restore

From a clean clone of arch-v2:

    git fetch origin tests-archive
    git archive origin/tests-archive | tar -x
    go test -p 1 ./...

Or run `scripts/restore-tests.sh` from the arch-v2 worktree, which performs the
same steps and verifies with `go vet ./...`.

## Strip

`scripts/strip-tests.sh` removes exactly these files (see tests-manifest.txt)
from the worktree. schema/testdata stays in the main tree on purpose: it is
embedded at runtime by schema/builtin.go and is not test material.

## Contents

- every *_test.go file at its original path
- core/testdata, runtime/testdata (test fixtures)
- tests-manifest.txt: exact file list used by strip-tests.sh
