# Releases

GTG is a Go library. Releases are annotated git tags, consumed with
`go get github.com/i-execute/GTG@v0.0.1`. The repository ships no
binaries and no binary-release workflow.

## Cutting a release

1. `git checkout main && git pull`
2. Full gate: `sh scripts/restore-tests.sh`, then `go test -p 1 ./...`,
   `go vet -p 1 ./...`, the race and purego suites; finish with
   `sh scripts/strip-tests.sh`.
3. `git tag -a vX.Y.Z && git push origin main vX.Y.Z`

Schema snapshots are refreshed by the scheduled workflows, which open
pull requests; lock-file review is part of the API review
(`docs/api.md`).
