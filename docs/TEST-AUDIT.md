# Test Audit (workflow-only corpus)

The release tree ships without test files. The needed corpus lives in
tests-archive and the CI workflow installs it before running the gate.

Corpus: 137 files green against the merged release tree (see
tests-archive/tests-manifest.txt). The gate is scripts/test-essential.sh.

Cut from the tree and the corpus (not needed for release):
- benchmark suites (core mtproto/ige/block_d/handshake/obfuscation, client codec, tl codec, vault)
- live integration suites (botapi, client, internal/bootstrap, runtime, schema)
- soak, telethon interop, cmd/gtg-live harness suites

Kept as helper: core/bench_support_test.go (shared sizing helpers).

Status: the merged tree passes the full essential suite (24 packages)
with the corpus installed.
