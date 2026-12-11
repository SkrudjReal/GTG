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

## Post-build binary hardening (BLA, enabled by default in `build-dist`)

Release builds (`scripts/build-dist.sh`, `scripts/build-dist.ps1`, and `.github/workflows/release.yml`) compile binaries with `garble -literals` (identifier and literal obfuscation, see `docs/SECURITY.md`), then `-trimpath -ldflags='-s -w'`, and apply post-build Counter-REA binary hardening via [bla-agents](https://github.com/qybaihe/bla) (`scripts/harden-bla.sh` / `scripts/harden-bla.ps1`) **by default** before writing `dist/SHA256SUMS`. The `-tiny` garble flag is never used: it breaks live behavior and weakens debugging value without helping the threat model.

- **Zero impact on the Go library**: `go.mod` and all Go packages remain pure-Go with no Node.js or cgo dependency. Hardening runs strictly on compiled release binaries in `dist/` and never modifies Go source files.
- **Prerequisite**: Node.js `>=22.23.4` (or `>=24`).
- **Controls**:
  - `GTG_BLA_HARDEN=0` (or `scripts/build-dist.ps1 -NoHarden`): skip BLA post-build hardening.
  - `GTG_BLA_INTENSITY`: `stealth | balanced | maximum | bankrupt` (default: `bankrupt`).
  - `GTG_BLA_VERSION`: pinned `bla-agents` npm version (default: `3.9.1`).
  - `GTG_BLA_VERIFY=0` (or `-NoVerify`): skip post-protect `bla verify`.
  - `GTG_BLA_DRY_RUN=1` (or `-DryRun`): preview targets without modifying files.
- **Security boundary**: BLA raises automated reverse-engineering cost on distributed binaries (including Go `buildinfo` and native ELF/PE sections), but does **not** provide white-box cryptographic secrecy. Keep bot tokens, `API_HASH`, signing keys, and user secrets outside binaries (in encrypted vaults or server-side environments).

## History note

The pre-squash history (base v0.1.0, branches `next*`,
`release-v0.2.0-candidate`) is recoverable only from local clones/bundles
made before the squash (see STATE.md 2026-12-08) or from dangling objects
retained by GitHub for a limited time. It is intentionally not part of the
published repository.
