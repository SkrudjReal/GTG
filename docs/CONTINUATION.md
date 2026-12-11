# GTG arch-v2 — Continuation Prompt

## Goal-thesis (standing)

The library exists so that even after a process compromise (CVE, malicious
server) the attacker is forced to reverse the binary first — that buys the
user precious time. Honest wording only: obfuscation is a threshold for
mass analysis, never "impossible to crack"; a debugger with privileges is
the fundamental limit.

## State (2026-12-10, after obfuscation complete)

- GTG arch-v2 at 2d756b6 (pushed): merged MTProto 2 stream + test
  integration; tree ships without test files (-19,599 lines); essential
  suite green (24 packages).
- tests-archive at 5be793e (pushed): corpus of 137 needed green files
  (benches/live/soak cut per audit); restore-tests.sh installs it;
  ci.yml runs scripts/test-essential.sh[-race] as the gate.
- Obfuscation COMPLETE: garble -literals (no -tiny; GOGC=10
  GOMEMLIMIT=700MiB GOMAXPROCS=1 TMPDIR=/tmp; toolchain
  /home/user/sdk/go1.27.5 + GOTOOLCHAIN=local; garble v0.18.0 in
  /home/user/go/bin). Sizes: normal 13,783,491; obfuscated 36,106,467;
  + BLA (bla-agents@3.9.1, intensity=bankrupt, Node 22 in
  /home/user/sdk/node22/bin) 37,278,102. Strings stripped (see
  docs/SECURITY.md tables). Live smoke of the obfuscated+hardened
  binary: L1, L2, L5, L7 PASS (bot 9029278199, own chats).
- docs: GOAL.md (thesis), STATE.md (protocol), TEST-AUDIT.md (corpus
  audit), SECURITY.md (threat model + measurements), CONTINUATION.md.

## Next steps

1. Release readiness pass: build+vet clean on the pushed tree, tree free
   of leftovers, ci gate reproducible from a fresh clone
   (git clone + sh tests-archive/restore-tests.sh + sh
   scripts/test-essential.sh).
2. Owner report (<=900 chars): what landed, measurements, honest limits.

## Hard rules

Push arch-v2/tests-archive branches only (merge, never force; main/tags
untouched). No comments in code. i-execute authorship. Secrets never
printed or committed. No length probing of unknown constructors. Live
bot runs only in own chats, <=20 messages, delete own ones afterwards.
