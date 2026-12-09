# Release notes for the v0.0.1 prototype

The repository is a squashed single-commit prototype (`v0.0.1`), created
2026-12-08 by owner decision ("delete all branches, keep only `main`,
squash everything into one commit, version 0.0.1 as a prototype"). All
previous branches, tags (`v0.1.0` included), and the multi-commit history
were removed; `main` carries exactly one commit with the complete code
tree (Go sources, generated code, schemas, tests, docs, CI).

## What the prototype means

- The tree is the code base produced during v0.2.0 development plus the
  docs-hygiene commits; it is a local development baseline, not a stable
  library release and not API-stability-promised.
- Nothing in the tree is built or vendored; there are no binaries, dist
  archives, or screenshots kept in the repository.
- `go test ./...`, `go vet ./...`, gofmt, and the zero-trace scan are the
  local gates to run before any change is proposed.

## Cutting a real release (owner only)

Agents never create tags or GitHub releases. If the owner decides to
publish:

1. `git checkout main && git pull && go test ./... && go vet ./...`
2. `git tag v0.0.1 && git push origin main v0.0.1` (pushing the tag runs
   `.github/workflows/release.yml`, builds 6 dist binaries, and creates
   GitHub Release `GTG v0.0.1`; binaries are attached to the release, never
   committed to the tree).
3. `git tag v0.0.1-rc.1 && git push origin v0.0.1-rc.1` for a prerelease.

Until then there is no tag, no release, and no published module version.

## History note

The pre-squash history (base v0.1.0, branches `next*`,
`release-v0.2.0-candidate`) is recoverable only from local clones/bundles
made before the squash (see STATE.md 2026-12-08) or from dangling objects
retained by GitHub for a limited time. It is intentionally not part of the
published repository.
